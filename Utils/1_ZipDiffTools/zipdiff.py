"""Diff two archives (A, B) and extract the differences.

    out/B-A/       files new in B, plus B's version of files that changed
    out/A-B/       files only in A, plus A's version of files that changed
    out/report.txt list of added / removed / changed paths

.zip is read with Python's zipfile. Any other format (.7z, .rar, .tar, ...)
goes through 7-Zip's 7z.exe if it is found (PATH, Program Files, or the
SEVENZIP environment variable). Files are compared by CRC32 + size taken from
the archive index, so nothing is extracted just to compare.

Paths are matched case-insensitively with / and \\ treated alike (Windows
semantics). Directory entries are ignored.
"""
import argparse
import os
import shutil
import subprocess
import sys
import tempfile
import zipfile
import zlib


# ---------------------------------------------------------------- 7-Zip ---

def find_7z():
    cands = [os.environ.get("SEVENZIP"), shutil.which("7z"), shutil.which("7za")]
    for base in (os.environ.get("ProgramFiles"), os.environ.get("ProgramFiles(x86)"),
                 os.environ.get("ProgramW6432")):
        if base:
            cands.append(os.path.join(base, "7-Zip", "7z.exe"))
    for c in cands:
        if c and os.path.isfile(c):
            return c
    return None


def run7z(exe, args):
    p = subprocess.run([exe] + args, capture_output=True)
    if p.returncode not in (0, 1):  # 1 = warning
        msg = (p.stderr or p.stdout).decode("utf-8", "replace").strip()
        raise SystemExit(f"7z failed ({p.returncode}): {msg}")
    return p.stdout.decode("utf-8", "replace")


# ------------------------------------------------------------ archives ----

class Entry:
    __slots__ = ("name", "size", "crc")

    def __init__(self, name, size, crc):
        self.name, self.size, self.crc = name, size, crc


def key(name):
    return name.replace("\\", "/").strip("/").casefold()


class ZipArchive:
    def __init__(self, path):
        self.path = path
        self.zf = zipfile.ZipFile(path)

    def entries(self):
        out = {}
        for i in self.zf.infolist():
            if i.is_dir():
                continue
            if i.flag_bits & 0x1:
                raise SystemExit(f"{self.path}: encrypted entry {i.filename} not supported")
            out[key(i.filename)] = Entry(i.filename, i.file_size, i.CRC)
        return out

    def extract(self, names, dest):
        for n in names:
            self.zf.extract(n, dest)  # zipfile sanitises ../ and drive letters

    def read(self, name):
        return self.zf.read(name)


class SevenZipArchive:
    def __init__(self, path, exe):
        self.path, self.exe = path, exe

    def entries(self):
        txt = run7z(self.exe, ["l", "-slt", "-sccUTF-8", "--", self.path])
        # Skip the archive header block; file blocks start after the "----------" line.
        txt = txt.replace("\r", "").split("\n----------\n", 1)[-1]
        out = {}
        for block in txt.split("\n\n"):
            f = {}
            for line in block.split("\n"):
                k, sep, v = line.partition(" = ")
                if sep:
                    f[k] = v
            if "Path" not in f or f.get("Folder") == "+" or "D" in f.get("Attributes", "")[:1]:
                continue
            crc = int(f["CRC"], 16) if f.get("CRC") else None
            size = int(f["Size"]) if f.get("Size") else None
            out[key(f["Path"])] = Entry(f["Path"], size, crc)
        return out

    def extract(self, names, dest):
        if not names:
            return
        fd, lst = tempfile.mkstemp(suffix=".txt")
        with os.fdopen(fd, "w", encoding="utf-8") as fh:
            fh.write("\n".join(names))
        try:
            run7z(self.exe, ["x", "-y", "-scsUTF-8", "-sccUTF-8", f"-o{dest}", f"-i@{lst}", "--", self.path])
        finally:
            os.remove(lst)

    def read(self, name):
        p = subprocess.run([self.exe, "e", "-so", "--", self.path, name], capture_output=True)
        return p.stdout


def open_archive(path, force7z):
    if not os.path.isfile(path):
        raise SystemExit(f"Not a file: {path}")
    if not force7z and zipfile.is_zipfile(path):
        return ZipArchive(path)
    exe = find_7z()
    if not exe:
        raise SystemExit(f"{path}: not a zip and 7-Zip (7z.exe) was not found. "
                         "Set SEVENZIP=C:\\path\\to\\7z.exe")
    return SevenZipArchive(path, exe)


# ---------------------------------------------------------------- diff ----

def same(ea, eb, a, b):
    if ea.size is not None and eb.size is not None and ea.size != eb.size:
        return False
    if ea.crc is not None and eb.crc is not None:
        return ea.crc == eb.crc
    # No CRC in index (some formats): compare content.
    return zlib.crc32(a.read(ea.name)) == zlib.crc32(b.read(eb.name))


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("A", help="old archive")
    ap.add_argument("B", help="new archive")
    ap.add_argument("-o", "--out", help="output folder (default: <B>_diff next to B)")
    ap.add_argument("--only-new", action="store_true",
                    help="do not include changed files, only paths that exist in one side")
    ap.add_argument("--7z", dest="force7z", action="store_true", help="read .zip files through 7-Zip too")
    ap.add_argument("--list", action="store_true", help="only print the report, extract nothing")
    args = ap.parse_args()
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")

    a, b = open_archive(args.A, args.force7z), open_archive(args.B, args.force7z)
    ea, eb = a.entries(), b.entries()

    added = sorted(k for k in eb if k not in ea)
    removed = sorted(k for k in ea if k not in eb)
    changed = sorted(k for k in ea if k in eb and not same(ea[k], eb[k], a, b))

    lines = [f"A: {os.path.abspath(args.A)}  ({len(ea)} files)",
             f"B: {os.path.abspath(args.B)}  ({len(eb)} files)",
             f"Added (B only): {len(added)}   Removed (A only): {len(removed)}   Changed: {len(changed)}", ""]
    for title, ks, src in (("ADDED", added, eb), ("REMOVED", removed, ea), ("CHANGED", changed, eb)):
        lines.append(f"[{title}] {len(ks)}")
        lines += [f"  {src[k].name}" for k in ks]
        lines.append("")
    report = "\n".join(lines)

    if args.list:
        print(report)
        return

    out = args.out or os.path.splitext(os.path.abspath(args.B))[0] + "_diff"
    if os.path.exists(out) and os.listdir(out):
        raise SystemExit(f"Output folder exists and is not empty: {out}")
    ba, ab = os.path.join(out, "B-A"), os.path.join(out, "A-B")
    os.makedirs(ba, exist_ok=True)
    os.makedirs(ab, exist_ok=True)

    extra = [] if args.only_new else changed
    b.extract([eb[k].name for k in added + extra], ba)
    a.extract([ea[k].name for k in removed + extra], ab)

    with open(os.path.join(out, "report.txt"), "w", encoding="utf-8") as fh:
        fh.write(report)
    print(report)
    print(f"Output: {out}")


if __name__ == "__main__":
    main()
