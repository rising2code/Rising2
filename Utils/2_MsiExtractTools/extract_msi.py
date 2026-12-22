#!/usr/bin/env python3
"""
extract_msi.py - unpack an .msi into its final install layout + one combined .reg file.

No third-party dependencies: talks to Windows' own msi.dll through ctypes and
setupapi.dll to open cabinets.
Windows only.

Output (default: <msi name>_extracted next to the .msi):
    <out>/files/<placeholder>/...   every file, at the path it would be installed to
    <out>/registry.reg              all registry the MSI writes (Registry, Class,
                                    ProgId, Extension, Verb, AppId, Environment tables)

Well-known install roots become placeholder folders, e.g.
    ProgramFilesFolder  -> program_files_placeholder
    SystemFolder        -> system32_placeholder
The same placeholders are used inside registry values that point at files/folders.

Dates: an MSI stores a single date per file (last modified). It is applied to the
created, modified and accessed times. Folders have no stored date, so they get the
oldest (created) and newest (modified) date of the files inside them.

Usage:
    python extract_msi.py setup.msi [-o OUTDIR] [--wow64] [--force]
"""
import argparse
import ctypes
import os
import re
import shutil
import sys
import tempfile
import time
from ctypes import wintypes

# --------------------------------------------------------------------------- msi.dll

if os.name != "nt":
    sys.exit("extract_msi.py needs Windows (it uses msi.dll).")

_msi = ctypes.windll.msi
MSIHANDLE = wintypes.ULONG
_UINT = ctypes.c_uint

_msi.MsiOpenDatabaseW.argtypes = [wintypes.LPCWSTR, wintypes.LPCWSTR, ctypes.POINTER(MSIHANDLE)]
_msi.MsiDatabaseOpenViewW.argtypes = [MSIHANDLE, wintypes.LPCWSTR, ctypes.POINTER(MSIHANDLE)]
_msi.MsiViewExecute.argtypes = [MSIHANDLE, MSIHANDLE]
_msi.MsiViewFetch.argtypes = [MSIHANDLE, ctypes.POINTER(MSIHANDLE)]
_msi.MsiViewGetColumnInfo.argtypes = [MSIHANDLE, ctypes.c_int, ctypes.POINTER(MSIHANDLE)]
_msi.MsiRecordGetFieldCount.argtypes = [MSIHANDLE]
_msi.MsiRecordIsNull.argtypes = [MSIHANDLE, _UINT]
_msi.MsiRecordGetStringW.argtypes = [MSIHANDLE, _UINT, wintypes.LPWSTR, ctypes.POINTER(wintypes.DWORD)]
_msi.MsiRecordReadStream.argtypes = [MSIHANDLE, _UINT, ctypes.c_char_p, ctypes.POINTER(wintypes.DWORD)]
_msi.MsiCloseHandle.argtypes = [MSIHANDLE]
_msi.MsiDatabaseIsTablePersistentW.argtypes = [MSIHANDLE, wintypes.LPCWSTR]
_msi.MsiGetSummaryInformationW.argtypes = [MSIHANDLE, wintypes.LPCWSTR, _UINT, ctypes.POINTER(MSIHANDLE)]
_msi.MsiSummaryInfoGetPropertyW.argtypes = [
    MSIHANDLE, _UINT, ctypes.POINTER(_UINT), ctypes.POINTER(ctypes.c_int),
    ctypes.c_void_p, wintypes.LPWSTR, ctypes.POINTER(wintypes.DWORD)]

ERROR_MORE_DATA = 234
ERROR_NO_MORE_ITEMS = 259
MSICOLINFO_NAMES = 0
MSICONDITION_TRUE = 1
VT_I4, VT_LPSTR = 3, 30


def _check(rc, what):
    if rc != 0:
        raise OSError(f"{what} failed (error {rc})")


class MsiDb:
    def __init__(self, path):
        self.h = MSIHANDLE()
        # MSIDBOPEN_READONLY == (LPCWSTR)0
        _check(_msi.MsiOpenDatabaseW(path, None, ctypes.byref(self.h)), f"open {path}")

    def close(self):
        _msi.MsiCloseHandle(self.h)

    def has_table(self, name):
        return _msi.MsiDatabaseIsTablePersistentW(self.h, name) == MSICONDITION_TRUE

    @staticmethod
    def _rec_str(rec, i):
        if _msi.MsiRecordIsNull(rec, i):
            return None
        size = wintypes.DWORD(0)
        buf = ctypes.create_unicode_buffer(1)
        rc = _msi.MsiRecordGetStringW(rec, i, buf, ctypes.byref(size))
        if rc == ERROR_MORE_DATA or size.value:
            size.value += 1
            buf = ctypes.create_unicode_buffer(size.value)
            rc = _msi.MsiRecordGetStringW(rec, i, buf, ctypes.byref(size))
        _check(rc, "MsiRecordGetString")
        return buf.value

    def rows(self, table):
        """All rows of a table as dicts (column name -> str or None). [] if table missing."""
        if not self.has_table(table):
            return []
        view = MSIHANDLE()
        _check(_msi.MsiDatabaseOpenViewW(self.h, f"SELECT * FROM `{table}`", ctypes.byref(view)), f"view {table}")
        try:
            _check(_msi.MsiViewExecute(view, 0), f"execute {table}")
            info = MSIHANDLE()
            _check(_msi.MsiViewGetColumnInfo(view, MSICOLINFO_NAMES, ctypes.byref(info)), "column info")
            cols = [self._rec_str(info, i + 1) for i in range(_msi.MsiRecordGetFieldCount(info))]
            _msi.MsiCloseHandle(info)
            out = []
            while True:
                rec = MSIHANDLE()
                rc = _msi.MsiViewFetch(view, ctypes.byref(rec))
                if rc == ERROR_NO_MORE_ITEMS:
                    break
                _check(rc, f"fetch {table}")
                out.append({c: self._rec_str(rec, i + 1) for i, c in enumerate(cols)})
                _msi.MsiCloseHandle(rec)
            return out
        finally:
            _msi.MsiCloseHandle(view)

    def save_stream(self, name, dest):
        """Write an embedded stream (from _Streams) to a file. Returns False if not found."""
        view = MSIHANDLE()
        q = "SELECT `Data` FROM `_Streams` WHERE `Name` = '%s'" % name.replace("'", "''")
        _check(_msi.MsiDatabaseOpenViewW(self.h, q, ctypes.byref(view)), "view _Streams")
        try:
            _check(_msi.MsiViewExecute(view, 0), "execute _Streams")
            rec = MSIHANDLE()
            if _msi.MsiViewFetch(view, ctypes.byref(rec)) != 0:
                return False
            buf = ctypes.create_string_buffer(1 << 20)
            with open(dest, "wb") as f:
                while True:
                    n = wintypes.DWORD(len(buf))
                    _check(_msi.MsiRecordReadStream(rec, 1, buf, ctypes.byref(n)), "read stream")
                    if not n.value:
                        break
                    f.write(buf.raw[:n.value])
            _msi.MsiCloseHandle(rec)
            return True
        finally:
            _msi.MsiCloseHandle(view)

    def summary(self, pid):
        si = MSIHANDLE()
        _check(_msi.MsiGetSummaryInformationW(self.h, None, 0, ctypes.byref(si)), "summary info")
        try:
            dtype, ival, size = _UINT(), ctypes.c_int(), wintypes.DWORD(0)
            buf = ctypes.create_unicode_buffer(1)
            rc = _msi.MsiSummaryInfoGetPropertyW(si, pid, ctypes.byref(dtype), ctypes.byref(ival), None, buf, ctypes.byref(size))
            if rc == ERROR_MORE_DATA:
                size.value += 1
                buf = ctypes.create_unicode_buffer(size.value)
                rc = _msi.MsiSummaryInfoGetPropertyW(si, pid, ctypes.byref(dtype), ctypes.byref(ival), None, buf, ctypes.byref(size))
            _check(rc, "summary property")
            return ival.value if dtype.value == VT_I4 else buf.value
        finally:
            _msi.MsiCloseHandle(si)


def _progress(label, done, total, end=False):
    pct = 100 * done // total if total else 100
    sys.stdout.write(f"\r{label} {done} / {total}  ({pct}%)   " + ("\n" if end else ""))
    sys.stdout.flush()


# --------------------------------------------------------------------------- dates

_k32 = ctypes.WinDLL("kernel32", use_last_error=True)
_k32.CreateFileW.argtypes = [wintypes.LPCWSTR, wintypes.DWORD, wintypes.DWORD, ctypes.c_void_p,
                             wintypes.DWORD, wintypes.DWORD, wintypes.HANDLE]
_k32.CreateFileW.restype = wintypes.HANDLE
_k32.SetFileTime.argtypes = [wintypes.HANDLE] + [ctypes.POINTER(wintypes.FILETIME)] * 3
_k32.CloseHandle.argtypes = [wintypes.HANDLE]
_k32.TzSpecificLocalTimeToSystemTimeEx.argtypes = [ctypes.c_void_p] * 3
_k32.SystemTimeToFileTime.argtypes = [ctypes.c_void_p, ctypes.POINTER(wintypes.FILETIME)]
_EPOCH_DIFF = 116444736000000000  # 1601 -> 1970 in 100 ns units


def _local_to_filetime(y, mo, d, h, mi, sec):
    """Local wall-clock time -> FILETIME int, with the daylight-saving rules of that year."""
    local = (wintypes.WORD * 8)(y, mo, 0, d, h, mi, sec, 0)
    utc = (wintypes.WORD * 8)()
    ft = wintypes.FILETIME()
    if (not _k32.TzSpecificLocalTimeToSystemTimeEx(None, local, utc)
            or not _k32.SystemTimeToFileTime(utc, ctypes.byref(ft))):
        return None  # invalid date in the cabinet
    return ft.dwHighDateTime << 32 | ft.dwLowDateTime


# --------------------------------------------------------------------------- cabinets

class _FileInCabinet(ctypes.Structure):
    if ctypes.sizeof(ctypes.c_void_p) == 4:
        _pack_ = 1  # setupapi.h packs its structures on 32-bit only
    _fields_ = [("NameInCabinet", wintypes.LPCWSTR), ("FileSize", wintypes.DWORD),
                ("Win32Error", wintypes.DWORD), ("DosDate", wintypes.WORD), ("DosTime", wintypes.WORD),
                ("DosAttribs", wintypes.WORD), ("FullTargetName", wintypes.WCHAR * 260)]


_setup = ctypes.WinDLL("setupapi", use_last_error=True)
_CabCallback = ctypes.WINFUNCTYPE(_UINT, ctypes.c_void_p, _UINT, ctypes.c_size_t, ctypes.c_size_t)
_setup.SetupIterateCabinetW.argtypes = [wintypes.LPCWSTR, wintypes.DWORD, _CabCallback, ctypes.c_void_p]


def extract_cab(cab_file, dest_dir, expected):
    """Unpack a cabinet. Returns ({name in cabinet: (path, FILETIME int or None)}, error or None).

    Files get numbered names on disk: names in a cabinet are case-sensitive, so
    'FileList.py' and 'filelist.py' may both exist and must not overwrite each other.
    """
    found, last_print = {}, [0.0]

    def on_event(_ctx, code, p1, _p2):
        if code != 0x11:  # everything but SPFILENOTIFY_FILEINCABINET: carry on
            return 0
        info = _FileInCabinet.from_address(p1)
        path = os.path.join(dest_dir, str(len(found)))
        d, t = info.DosDate, info.DosTime
        found[info.NameInCabinet] = (path, _local_to_filetime(
            (d >> 9) + 1980, d >> 5 & 15, d & 31, t >> 11, t >> 5 & 63, (t & 31) * 2))
        info.FullTargetName = path
        if time.monotonic() - last_print[0] > 0.5:
            last_print[0] = time.monotonic()
            _progress("    unpacked", len(found), expected)
        return 1  # FILEOP_DOIT

    ok = _setup.SetupIterateCabinetW(cab_file, 0, _CabCallback(on_event), None)
    error = None if ok else ctypes.FormatError(ctypes.get_last_error())
    _progress("    unpacked", len(found), expected, end=True)
    return found, error


def set_dates(path, created, modified):
    """Set created / modified / accessed on a file or folder. Returns False on failure."""
    # FILE_WRITE_ATTRIBUTES, share all, OPEN_EXISTING, BACKUP_SEMANTICS (needed for folders)
    h = _k32.CreateFileW(path, 0x100, 7, None, 3, 0x02000000, None)
    if h == wintypes.HANDLE(-1).value:
        return False
    c, m = (wintypes.FILETIME(t & 0xFFFFFFFF, t >> 32) for t in (created, modified))
    ok = _k32.SetFileTime(h, ctypes.byref(c), ctypes.byref(m), ctypes.byref(m))
    _k32.CloseHandle(h)
    return bool(ok)


def restore_dates(files_root, dates):
    """dates: {path: FILETIME int}. Files first, then folders bottom-up. Returns failure count."""
    failed = sum(not set_dates(p, t, t) for p, t in dates.items())
    if not dates:
        return failed
    newest_all = max(dates.values())
    span = {}
    for folder, subdirs, names in os.walk(files_root, topdown=False):
        ts = [dates[p] for p in (os.path.join(folder, n) for n in names) if p in dates]
        lo = ts + [span[os.path.join(folder, d)][0] for d in subdirs]
        hi = ts + [span[os.path.join(folder, d)][1] for d in subdirs]
        span[folder] = (min(lo, default=newest_all), max(hi, default=newest_all))
        failed += not set_dates(folder, *span[folder])
    return failed


# --------------------------------------------------------------------------- placeholders

# Standard Windows Installer folder properties -> placeholder folder names.
PLACEHOLDERS = {
    "TARGETDIR": "target_dir_placeholder",
    "ProgramFilesFolder": "program_files_placeholder",
    "ProgramFiles64Folder": "program_files64_placeholder",
    "ProgramFiles6432Folder": "program_files6432_placeholder",
    "CommonFilesFolder": "common_files_placeholder",
    "CommonFiles64Folder": "common_files64_placeholder",
    "CommonFiles6432Folder": "common_files6432_placeholder",
    "WindowsFolder": "windows_placeholder",
    "SystemFolder": "system32_placeholder",
    "System64Folder": "system64_placeholder",
    "System16Folder": "system16_placeholder",
    "System6432Folder": "system6432_placeholder",
    "WindowsVolume": "windows_volume_placeholder",
    "FontsFolder": "fonts_placeholder",
    "TempFolder": "temp_placeholder",
    "AppDataFolder": "appdata_placeholder",
    "LocalAppDataFolder": "local_appdata_placeholder",
    "CommonAppDataFolder": "common_appdata_placeholder",
    "PersonalFolder": "my_documents_placeholder",
    "DesktopFolder": "desktop_placeholder",
    "ProgramMenuFolder": "program_menu_placeholder",
    "StartMenuFolder": "start_menu_placeholder",
    "StartupFolder": "startup_placeholder",
    "SendToFolder": "send_to_placeholder",
    "FavoritesFolder": "favorites_placeholder",
    "TemplateFolder": "templates_placeholder",
    "NetHoodFolder": "nethood_placeholder",
    "PrintHoodFolder": "printhood_placeholder",
    "RecentFolder": "recent_placeholder",
    "MyPicturesFolder": "my_pictures_placeholder",
    "AdminToolsFolder": "admin_tools_placeholder",
    "ProgramFilesFolder64": "program_files64_placeholder",
}


def long_name(part):
    """'SHORT~1|Long Name' -> 'Long Name'."""
    return part.split("|", 1)[1] if "|" in part else part


def safe_component(name):
    # Keep names valid on Windows without changing normal ones.
    name = re.sub(r'[<>:"/\\|?*\x00-\x1f]', "_", name).rstrip(" .")
    return name or "_"


# --------------------------------------------------------------------------- the package

class Package:
    def __init__(self, msi_path, wow64=False):
        self.path = os.path.abspath(msi_path)
        self.db = MsiDb(self.path)
        self.wow64 = wow64
        self.props = {r["Property"]: r["Value"] or "" for r in self.db.rows("Property")}
        self.dirs = {r["Directory"]: r for r in self.db.rows("Directory")}
        self.comps = {r["Component"]: r for r in self.db.rows("Component")}
        self.files = {r["File"]: r for r in self.db.rows("File")}
        self.media = sorted(self.db.rows("Media"), key=lambda r: int(r["LastSequence"] or 0))
        try:
            self.word_count = int(self.db.summary(15) or 0)  # PID_WORDCOUNT
        except Exception:
            self.word_count = 0
        try:
            self.template = self.db.summary(7) or ""  # PID_TEMPLATE e.g. "x64;1033"
        except Exception:
            self.template = ""
        self._dir_cache = {}
        self.unresolved = set()
        # Directories redirected by "set directory/property" custom actions
        # (type 35 / 51, e.g. TARGETDIR = [ProgramFilesFolder]\[ProductName]).
        self.dir_overrides = {}
        for ca in self.db.rows("CustomAction"):
            if int(ca["Type"] or 0) & 0x3F in (35, 51) and ca["Source"] in self.dirs and ca["Target"]:
                self.dir_overrides.setdefault(ca["Source"], ca["Target"])

    # ---- directory resolution (relative, placeholder-rooted, '\'-separated, no trailing '\')
    def dir_path(self, key):
        if key in self._dir_cache:
            return self._dir_cache[key]
        self._dir_cache[key] = PLACEHOLDERS.get(key, key)  # cycle guard
        row = self.dirs.get(key)
        override = self.dir_overrides.get(key)
        if override:
            resolved = self.fmt(override).rstrip("\\")
            if resolved and "[" not in resolved:
                path = "\\".join(safe_component(p) for p in resolved.split("\\") if p)
                self._dir_cache[key] = path
                return path
        if key in PLACEHOLDERS or row is None:
            path = PLACEHOLDERS.get(key, f"{key}_placeholder")
        else:
            parent = row["Directory_Parent"]
            target = (row["DefaultDir"] or ".").split(":", 1)[0]
            name = long_name(target)
            if not parent or parent == key:  # a root other than TARGETDIR
                path = f"{key}_placeholder"
            else:
                base = self.dir_path(parent)
                path = base if name == "." else base + "\\" + safe_component(name)
        self._dir_cache[key] = path
        return path

    def source_subdir(self, key, seen=None):
        """Relative source path of a directory (for uncompressed files next to the MSI)."""
        seen = seen or set()
        row = self.dirs.get(key)
        if row is None or key in seen:
            return ""
        seen.add(key)
        parent = row["Directory_Parent"]
        dd = row["DefaultDir"] or "."
        src = dd.split(":", 1)[1] if ":" in dd else dd
        short_names = bool(self.word_count & 1)
        name = src.split("|", 1)[0] if short_names else long_name(src)
        if not parent or parent == key:
            return ""
        base = self.source_subdir(parent, seen)
        if name in (".", "SourceDir", "SOURCEDIR"):
            return base
        return os.path.join(base, name) if base else name

    def file_name(self, f):
        return safe_component(long_name(f["FileName"]))

    def file_path(self, fkey):
        f = self.files.get(fkey)
        if not f:
            return None
        comp = self.comps.get(f["Component_"])
        if not comp:
            return None
        return self.dir_path(comp["Directory_"]) + "\\" + self.file_name(f)

    def comp_is_64(self, comp_key):
        comp = self.comps.get(comp_key)
        return bool(comp and int(comp["Attributes"] or 0) & 0x100)

    # ---- formatted strings ([Property], [#File], [$Comp], [%ENV], [\x], [~])
    def fmt(self, s):
        if s is None:
            return None
        def repl(m):
            tok = m.group(1)
            if tok == "~":
                return "[~]"  # kept: meaningful in multi-string values / Environment
            if tok.startswith("\\") and len(tok) == 2:
                return tok[1]
            if tok.startswith("%"):
                return "%" + tok[1:] + "%"
            if tok[:1] in "#!":
                p = self.file_path(tok[1:])
                if p:
                    return p
            elif tok.startswith("$"):
                comp = self.comps.get(tok[1:])
                if comp:
                    return self.dir_path(comp["Directory_"]) + "\\"
            elif tok in self.dirs or tok in PLACEHOLDERS:
                return self.dir_path(tok) + "\\"
            elif tok in self.props:
                return self.fmt(self.props[tok]) if "[" in self.props[tok] else self.props[tok]
            self.unresolved.add(tok)
            return "[" + tok + "]"
        # innermost-first so nested [[...]] style tokens resolve
        prev = None
        while prev != s:
            prev = s
            s = re.sub(r"\[([^\[\]]+)\]", repl, s)
            if s == prev or "[" not in s:
                break
            # stop if only unresolved / literal tokens remain
            if all(t in self.unresolved or t == "~" for t in re.findall(r"\[([^\[\]]+)\]", s)):
                break
        return s

    # ======================================================================= files
    def extract_files(self, files_root, work):
        compressed_default = bool(self.word_count & 2)
        # sequence -> file key
        by_seq = sorted(self.files.values(), key=lambda f: int(f["Sequence"] or 0))
        staged = {}  # file key -> path on disk of extracted data
        stored = {}  # file key -> date recorded in the cabinet
        dates = {}   # final path -> date to apply

        # 1) cabinets
        for i, m in enumerate(self.media):
            cab = m.get("Cabinet")
            if not cab:
                continue
            cab_dir = os.path.join(work, str(i))
            os.makedirs(cab_dir)
            if cab.startswith("#"):
                cab_file = os.path.join(work, f"cab{i}.cab")
                print(f"  reading embedded cabinet {cab} ...", flush=True)
                if not self.db.save_stream(cab[1:], cab_file):
                    print(f"  ! embedded cabinet {cab} not found", file=sys.stderr)
                    continue
            else:
                cab_file = os.path.join(os.path.dirname(self.path), cab)
                if not os.path.isfile(cab_file):
                    print(f"  ! external cabinet missing: {cab_file}", file=sys.stderr)
                    continue
            first = int(self.media[i - 1]["LastSequence"] or 0) if i else 0
            last = int(m["LastSequence"] or 0)
            expected = sum(1 for f in by_seq if first < int(f["Sequence"] or 0) <= last) or len(by_seq)
            print(f"  expanding cabinet {cab} ({expected} files)", flush=True)
            found, error = extract_cab(cab_file, cab_dir, expected)
            if error:
                print(f"  ! unpacking {cab} failed: {error}", file=sys.stderr)
            lower = {n.lower(): v for n, v in found.items()}
            for f in by_seq:
                hit = found.get(f["File"]) or lower.get(f["File"].lower())
                if hit and f["File"] not in staged and os.path.isfile(hit[0]):
                    staged[f["File"]], stored[f["File"]] = hit

        # 2) uncompressed files lying next to the MSI
        msi_dir = os.path.dirname(self.path)
        for f in by_seq:
            if f["File"] in staged:
                continue
            attrs = int(f["Attributes"] or 0)
            compressed = (attrs & 0x4000) or (compressed_default and not attrs & 0x2000)
            if compressed:
                continue
            comp = self.comps.get(f["Component_"])
            if not comp:
                continue
            fn = f["FileName"]
            name = fn.split("|", 1)[0] if self.word_count & 1 else long_name(fn)
            src = os.path.join(msi_dir, self.source_subdir(comp["Directory_"]), name)
            if os.path.isfile(src):
                staged[f["File"]] = src

        # 3) place them
        placed, missing, dupes = 0, [], []
        taken = {}
        print(f"  placing files into folders ({len(staged)} files)", flush=True)
        for n_done, f in enumerate(by_seq, 1):
            if n_done % 250 == 0:
                _progress("    placed", n_done, len(by_seq))
            src = staged.get(f["File"])
            rel = self.file_path(f["File"])
            if rel is None:
                missing.append(f["File"] + " (no component)")
                continue
            if src is None:
                missing.append(f"{f['File']} -> {rel}")
                continue
            key = rel.lower()
            if key in taken:
                dupes.append(f"{rel} (File {f['File']}, first was {taken[key]})")
                rel = rel + f".dup_{f['File']}"
            taken[key] = f["File"]
            dest = os.path.join(files_root, *rel.split("\\"))
            os.makedirs(os.path.dirname(dest), exist_ok=True)
            dates[dest] = stored.get(f["File"]) or os.stat(src).st_mtime_ns // 100 + _EPOCH_DIFF
            if src.startswith(work + os.sep):
                shutil.move(src, dest)  # temp copy from the cab: move is much faster
                staged[f["File"]] = dest
            else:
                shutil.copy2(src, dest)
            placed += 1
            if os.path.getsize(dest) != int(f["FileSize"]):
                missing.append(f"{rel} (size {os.path.getsize(dest)}, should be {f['FileSize']})")

        _progress("    placed", len(by_seq), len(by_seq), end=True)

        # 4) DuplicateFile table
        for d in self.db.rows("DuplicateFile"):
            src_rel = self.file_path(d["File_"])
            if not src_rel:
                continue
            src = os.path.join(files_root, *src_rel.split("\\"))
            if not os.path.isfile(src):
                continue
            ddir = d["DestFolder"] or self.comps.get(d["Component_"], {}).get("Directory_")
            dname = safe_component(long_name(d["DestName"])) if d["DestName"] else os.path.basename(src)
            dest = os.path.join(files_root, *self.dir_path(ddir).split("\\"), dname)
            os.makedirs(os.path.dirname(dest), exist_ok=True)
            if not os.path.exists(dest):
                shutil.copy2(src, dest)
                dates[dest] = dates.get(src) or os.stat(src).st_mtime_ns // 100 + _EPOCH_DIFF
                placed += 1

        # 5) CreateFolder table (empty folders the installer creates)
        for c in self.db.rows("CreateFolder"):
            os.makedirs(os.path.join(files_root, *self.dir_path(c["Directory_"]).split("\\")), exist_ok=True)

        # 6) original dates, last so nothing touches the files or folders afterwards
        print("  restoring original dates ...", flush=True)
        failed = restore_dates(files_root, dates)
        if failed:
            print(f"  ! could not set the dates of {failed} files/folders", file=sys.stderr)

        return placed, missing, dupes

    # ======================================================================= registry
    def _root(self, root):
        root = int(root)
        if root == -1:
            return "HKEY_LOCAL_MACHINE" if self.props.get("ALLUSERS") in ("1", "2") else "HKEY_CURRENT_USER"
        return {0: "HKEY_CLASSES_ROOT", 1: "HKEY_CURRENT_USER", 2: "HKEY_LOCAL_MACHINE", 3: "HKEY_USERS"}[root]

    def _key(self, root_name, key, comp_key):
        key = key.strip("\\")
        if (self.wow64 and root_name == "HKEY_LOCAL_MACHINE" and not self.comp_is_64(comp_key)
                and key.lower().startswith("software\\") and not key.lower().startswith("software\\wow6432node")
                and not key.lower().startswith("software\\classes")):
            key = "SOFTWARE\\WOW6432Node\\" + key[len("software\\"):]
        return root_name + "\\" + key

    def build_registry(self):
        """Returns ordered {full_key: [(name or None, typed_value), ...]} plus comment lines."""
        reg, comments = {}, []

        def add(full_key, name=None, value=None):
            vals = reg.setdefault(full_key, [])
            if value is not None:
                vals[:] = [v for v in vals if (v[0] or "").lower() != (name or "").lower()]
                vals.append((name, value))

        # --- Registry table
        for r in self.db.rows("Registry"):
            full = self._key(self._root(r["Root"]), self.fmt(r["Key"]), r["Component_"])
            name, raw = r["Name"], r["Value"]
            if raw is None and name in ("+", "-", "*"):
                add(full)
                continue
            if raw is None:
                add(full)
                continue
            add(full, self.fmt(name) if name else None, self._typed(raw))

        # --- advertised COM / shell tables
        ext_file = {}
        for c in self.db.rows("Class"):
            clsid = c["CLSID"]
            k = f"HKEY_CLASSES_ROOT\\CLSID\\{clsid}"
            if c["Description"]:
                add(k, None, ("sz", self.fmt(c["Description"])))
            if c["AppId_"]:
                add(k, "AppID", ("sz", c["AppId_"]))
            if c["ProgId_Default"]:
                add(k + "\\ProgID", None, ("sz", c["ProgId_Default"]))
            comp = self.comps.get(c["Component_"])
            server = None
            if comp and comp.get("KeyPath") in self.files:
                server = self.file_path(comp["KeyPath"])
            if c.get("Argument") and server:
                server = f"\"{server}\" {self.fmt(c['Argument'])}"
            if server:
                add(k + "\\" + c["Context"], None, ("sz", server))
            if c.get("DefInprocHandler"):
                h = c["DefInprocHandler"]
                add(k + "\\InprocHandler32", None, ("sz", {"1": "ole2.dll", "2": "ole32.dll", "3": "ole32.dll"}.get(h, h)))
        progids = self.db.rows("ProgId")
        for p in progids:
            k = f"HKEY_CLASSES_ROOT\\{p['ProgId']}"
            add(k, None, ("sz", self.fmt(p["Description"] or "")) if p["Description"] else None)
            if p["Class_"]:
                add(k + "\\CLSID", None, ("sz", p["Class_"]))
            if p["ProgId_Parent"]:
                add(f"HKEY_CLASSES_ROOT\\{p['ProgId_Parent']}\\CurVer", None, ("sz", p["ProgId"]))
            if p.get("Icon_"):
                idx = p.get("IconIndex") or "0"
                add(k + "\\DefaultIcon", None, ("sz", f"icon_placeholder\\{p['Icon_']},{idx}"))
        for e in self.db.rows("Extension"):
            k = f"HKEY_CLASSES_ROOT\\.{e['Extension']}"
            if e["ProgId_"]:
                add(k, None, ("sz", e["ProgId_"]))
            if e["MIME_"]:
                add(k, "Content Type", ("sz", e["MIME_"]))
            comp = self.comps.get(e["Component_"])
            if comp and comp.get("KeyPath") in self.files:
                ext_file[e["Extension"]] = (self.file_path(comp["KeyPath"]), e["ProgId_"])
        for m in self.db.rows("MIME"):
            add(f"HKEY_CLASSES_ROOT\\MIME\\Database\\Content Type\\{m['ContentType']}", "Extension", ("sz", "." + m["Extension_"]))
            if m.get("CLSID"):
                add(f"HKEY_CLASSES_ROOT\\MIME\\Database\\Content Type\\{m['ContentType']}", "CLSID", ("sz", m["CLSID"]))
        for v in self.db.rows("Verb"):
            exe, progid = ext_file.get(v["Extension_"], (None, None))
            base = f"HKEY_CLASSES_ROOT\\{progid}" if progid else f"HKEY_CLASSES_ROOT\\.{v['Extension_']}"
            k = f"{base}\\shell\\{v['Verb']}"
            if v["Command"]:
                add(k, None, ("sz", self.fmt(v["Command"])))
            if exe:
                cmd = f"\"{exe}\"" + (f" {self.fmt(v['Argument'])}" if v["Argument"] else "")
                add(k + "\\command", None, ("sz", cmd))
        for a in self.db.rows("AppId"):
            k = f"HKEY_CLASSES_ROOT\\AppID\\{a['AppId']}"
            add(k)
            for col, nm in (("RemoteServerName", "RemoteServerName"), ("LocalService", "LocalService"),
                            ("ServiceParameters", "ServiceParameters"), ("DllSurrogate", "DllSurrogate")):
                if a.get(col):
                    add(k, nm, ("sz", self.fmt(a[col])))
            if a.get("ActivateAtStorage") == "1":
                add(k, "ActivateAtStorage", ("sz", "Y"))
            if a.get("RunAsInteractiveUser") == "1":
                add(k, "RunAs", ("sz", "Interactive User"))

        # --- Environment table
        for e in self.db.rows("Environment"):
            raw_name = e["Name"]
            flags = ""
            while raw_name and raw_name[0] in "=+-!*":
                flags += raw_name[0]
                raw_name = raw_name[1:]
            system = "*" in flags
            k = ("HKEY_LOCAL_MACHINE\\SYSTEM\\CurrentControlSet\\Control\\Session Manager\\Environment"
                 if system else "HKEY_CURRENT_USER\\Environment")
            val = self.fmt(e["Value"]) if e["Value"] else None
            if val is None or "-" in flags and "+" not in flags and "=" not in flags:
                continue
            if "[~]" in val:
                comments.append(f"; Environment: {raw_name} is appended/prepended by the MSI: "
                                f"{val.replace('[~]', '%' + raw_name + '%')}  (not written, would overwrite)")
                continue
            add(k, raw_name, ("expand_sz", val) if "%" in val else ("sz", val))

        return reg, comments

    def _typed(self, raw):
        if raw.startswith("#x") or raw.startswith("#X"):
            hx = raw[2:]
            if len(hx) % 2:
                hx = "0" + hx
            return ("binary", bytes.fromhex(hx))
        if raw.startswith("#%"):
            return ("expand_sz", self.fmt(raw[2:]))
        if raw.startswith("##"):
            return ("sz", self.fmt(raw[1:]))
        if raw.startswith("#"):
            try:
                n = int(self.fmt(raw[1:]).strip(), 0)
                return ("dword", n & 0xFFFFFFFF)
            except ValueError:
                return ("sz", self.fmt(raw[1:]))
        if "[~]" in raw:
            parts = [p for p in self.fmt(raw).split("[~]")]
            parts = [p for p in parts if p != ""]
            return ("multi_sz", parts)
        return ("sz", self.fmt(raw))


# --------------------------------------------------------------------------- .reg writer

def _reg_str(s):
    return '"' + s.replace("\\", "\\\\").replace('"', '\\"') + '"'


def _reg_hex(tag, data):
    hx = ",".join(f"{b:02x}" for b in data)
    prefix = f"hex{tag}:"
    # wrap like regedit does (~80 cols) for readability
    out, line = [], prefix
    for i, chunk in enumerate(hx.split(",") if hx else []):
        piece = chunk + ","
        if len(line) + len(piece) > 76:
            out.append(line + "\\")
            line = "  "
        line += piece
    out.append(line.rstrip(","))
    return "\r\n".join(out)


def format_value(name, typed):
    lhs = "@" if not name else _reg_str(name)
    kind, v = typed
    if kind == "sz":
        rhs = _reg_str(v or "")
    elif kind == "dword":
        rhs = f"dword:{v:08x}"
    elif kind == "binary":
        rhs = _reg_hex("", v)
    elif kind == "expand_sz":
        rhs = _reg_hex("(2)", ((v or "") + "\0").encode("utf-16-le"))
    elif kind == "multi_sz":
        rhs = _reg_hex("(7)", ("\0".join(v) + "\0\0").encode("utf-16-le"))
    else:
        raise ValueError(kind)
    return f"{lhs}={rhs}"


def write_reg(path, reg, comments, header):
    lines = ["Windows Registry Editor Version 5.00", ""]
    lines += ["; " + h for h in header] + [""]
    if comments:
        lines += comments + [""]
    for key, vals in reg.items():
        lines.append(f"[{key}]")
        for name, typed in vals:
            lines.append(format_value(name, typed))
        lines.append("")
    with open(path, "w", encoding="utf-16", newline="") as f:  # UTF-16LE + BOM, like regedit
        f.write("\r\n".join(lines) + "\r\n")


# --------------------------------------------------------------------------- main

def main():
    ap = argparse.ArgumentParser(description="Extract an MSI into its install layout plus a combined .reg file.")
    ap.add_argument("msi")
    ap.add_argument("-o", "--out", help="output folder (default: <msi>_extracted next to the msi)")
    ap.add_argument("--wow64", action="store_true",
                    help="put HKLM\\SOFTWARE keys of 32-bit components under SOFTWARE\\WOW6432Node "
                         "(where they really land on 64-bit Windows)")
    ap.add_argument("--force", action="store_true", help="delete the output folder first if it exists")
    a = ap.parse_args()

    msi = os.path.abspath(a.msi)
    if not os.path.isfile(msi):
        sys.exit(f"not found: {msi}")
    out = os.path.abspath(a.out or os.path.splitext(msi)[0] + "_extracted")
    if os.path.exists(out):
        if not a.force:
            sys.exit(f"output exists: {out}  (use --force to replace it)")
        import stat
        def _unlock(func, path, _):
            os.chmod(path, stat.S_IWRITE)  # cab files are often read-only
            func(path)
        shutil.rmtree(out, onerror=_unlock)
    files_root = os.path.join(out, "files")
    os.makedirs(files_root)

    pkg = Package(msi, wow64=a.wow64)
    name = pkg.props.get("ProductName", "?")
    ver = pkg.props.get("ProductVersion", "?")
    print(f"{name} {ver}  [{pkg.template}]")
    print(f"  {len(pkg.files)} files, {len(pkg.comps)} components, {len(pkg.media)} media entries")

    # same drive as the output, so placing a file is an instant rename
    work = tempfile.mkdtemp(prefix="_tmp", dir=out)
    try:
        placed, missing, dupes = pkg.extract_files(files_root, work)
    finally:
        shutil.rmtree(work, ignore_errors=True)

    print("  building registry.reg ...", flush=True)
    reg, comments = pkg.build_registry()
    header = [f"Extracted from {os.path.basename(msi)}",
              f"{name} {ver}  ProductCode {pkg.props.get('ProductCode', '?')}",
              "Paths use the same *_placeholder roots as the files/ folder."]
    write_reg(os.path.join(out, "registry.reg"), reg, comments, header)

    print(f"  files placed : {placed}")
    print(f"  registry keys: {len(reg)}  ({sum(len(v) for v in reg.values())} values)")
    if dupes:
        print(f"  ! {len(dupes)} files share a target path (kept as .dup_<FileKey>):")
        for d in dupes[:20]:
            print("     ", d)
    if missing:
        print(f"  ! {len(missing)} files are missing or damaged:")
        for m in missing[:20]:
            print("     ", m)
    unres = sorted(t for t in pkg.unresolved if not t.startswith("\\"))
    if unres:
        print(f"  ! unresolved [properties] left as-is (set at install time): {', '.join(unres[:30])}")
    print(f"  -> {out}")
    pkg.db.close()
    return 1 if missing else 0


if __name__ == "__main__":
    sys.exit(main())
