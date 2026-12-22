"""Runs r2pkg step by step, snapshots the folders after each step, writes an HTML timeline."""
import difflib, hashlib, html, os, random, re, shutil, subprocess, sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
SOURCE, REMOTE, TARGET = HERE / "source", HERE / "remote", HERE / "target"
EXE = "r2pkg.exe" if os.name == "nt" else "r2pkg"
DATA = "Rising2-data/"
JUDGE, NEW = "<b class=judge>[!]</b>", "<b class=new>[+]</b>"


def fake(seed, size=2000):
    """Fake binary content: always the same bytes for the same seed."""
    return random.Random(seed).randbytes(size)


def human(n):
    return f"{n / 1024:.1f} KB" if n >= 1024 else f"{n} B"


def is_text(b):
    return b"\0" not in b and all(c >= 32 or c in b"\r\n\t" for c in b)


def tidy(s):
    """No absolute paths in the report."""
    for d in (SOURCE, REMOTE, TARGET):
        s = s.replace(str(d), d.name).replace(d.as_posix(), d.name)
    return s


class Run:
    def __init__(self):
        for d in (SOURCE, REMOTE, TARGET):  # our own scratch folders
            if d.exists():
                shutil.rmtree(d)
            d.mkdir()
        shutil.copy(HERE.parent / "dist" / EXE, TARGET / EXE)
        self.origin = {}  # content hash -> where it comes from
        self.steps = []
        self.chapter = ""
        self.last = {d.name: self.snap(d) for d in (SOURCE, REMOTE, TARGET)}

    # ---------- content ----------

    def label(self, content, name):
        names = self.origin.setdefault(hashlib.md5(content).hexdigest(), [])
        if name not in names:
            names.append(name)

    def describe(self, path, b):
        """Short text after a file name in the tree: content and where it comes from."""
        if path.endswith(EXE):
            return ""
        if path.endswith("installed.yaml"):
            return "layers: " + (self.layers(b) or "(none)")
        if path.endswith((".yaml", ".zip")):
            return human(len(b))
        what = "empty" if not b else f'"{b.decode("utf-8").splitlines()[0]}"' if is_text(b) else human(len(b))
        names = self.origin.get(hashlib.md5(b).hexdigest(), []) if b else []
        return what + (f"  [{' = '.join(names)}]" if names else "")

    @staticmethod
    def layers(b):
        t = b.decode("utf-8")
        return " < ".join(" ".join(x) for x in re.findall(r"- name: (\S+)\s+version: (\S+)", t))

    @staticmethod
    def snap(root):
        out = {}
        for p in sorted(root.rglob("*")):
            rel = p.relative_to(root).as_posix()
            out[rel] = None if p.is_dir() else p.read_bytes()
        return out

    # ---------- actions ----------

    def cli(self, *args, answer=None, code=0, says=()):
        env = dict(os.environ, R2PKG_STORE=str(REMOTE), R2PKG_LOCAL_STORE=str(REMOTE))
        r = subprocess.run([str(TARGET / EXE), *args], input=(answer + "\n" if answer else "").encode(),
                           stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env, timeout=60)
        out = tidy(r.stdout.decode("utf-8")).replace("\r\n", "\n")
        shown = " ".join(f'"{a}"' if " " in a else a for a in map(tidy, args))
        fails = []
        asked = "[c]ancel? " in out  # the program prints an empty line after reading the answer
        if asked:
            out = out.replace("[c]ancel? ", f"[c]ancel? {answer or ''}", 1)
        if asked != bool(answer):
            fails.append("it asked, but no question was expected" if asked else "it was expected to ask, but didn't")
        if r.returncode != code:
            fails.append(f"exit code {r.returncode}, expected {code}")
        for s in [says] if isinstance(says, str) else says:
            if s not in out:
                fails.append(f"the output should contain: {s}")
        return {"cmd": "r2pkg " + shown, "out": out.strip("\n"), "code": r.returncode, "fails": fails}

    def hand(self, text, fn):
        fn()
        return {"cmd": text, "hand": True, "out": "", "fails": []}

    def write(self, path, content, who="by hand"):
        """A change in the game folder made outside r2pkg."""
        p = TARGET / DATA / path
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_bytes(content)
        if content:
            self.label(content, who)

    def remove(self, path):
        (TARGET / DATA / path).unlink()

    def source(self, pkg, ver, files):
        for path, content in files.items():
            p = SOURCE / pkg / ver / path
            p.parent.mkdir(parents=True, exist_ok=True)
            p.write_bytes(content)
            if content:
                self.label(content, f"{pkg} {ver}")

    def rules(self, pkg, ver, text="", gui="", once=()):
        """The author adds the manual part to a packed manifest. once: paths to mark onlyIfNotExist."""
        p = REMOTE / "pkgs" / pkg / ver / "manifest.yaml"
        t = p.read_bytes().decode()
        for old, new in [('guiText: ""', f'guiText: "{gui}"')] * bool(gui) + [
                (f' }}\n    path: "{o}"', f', onlyIfNotExist: true }}\n    path: "{o}"') for o in once]:
            assert t.count(old) == 1, (pkg, ver, old)
            t = t.replace(old, new)
        p.write_bytes((t + ("\n" + text if text else "")).encode())

    # ---------- steps ----------

    def step(self, title, expect, *actions, data="", stash="", remote=None, layers=None, has=None):
        """actions are functions returning cli()/hand() results. data, stash and remote list the
        exact changes expected ("+ added; - deleted; ~ changed"); anything else is a failure."""
        results = [a() for a in actions]
        before = self.last
        now = {d.name: self.snap(d) for d in (SOURCE, REMOTE, TARGET)}
        fails = [f for r in results for f in r["fails"]]

        def compare(what, want, got):
            want = {" ".join(w.split()) for w in want.split(";") if w.strip()}
            for x in sorted(want - got):
                fails.append(f"{what}: expected, but didn't happen: {x}")
            for x in sorted(got - want):
                fails.append(f"{what}: happened, but wasn't expected: {x}")

        diff = {n: self.diff(before[n], now[n]) for n in now}
        files = {n: {(m, p) for p, m in d.items() if now[n].get(p, before[n].get(p)) is not None} for n, d in diff.items()}
        t = files["target"]
        compare("game folder", data, {f"{m} {p[len(DATA):]}" for m, p in t if p.startswith(DATA)})
        compare("stash", stash, {f"{m} {p.split('/', 2)[2]}" for m, p in t if p.startswith("stash/")})
        if remote is None:
            remote = ""
        compare("remote", remote, {f"{m} {p}" for m, p in files["remote"]})
        old, new = (self.layers(x["target"].get(".r2pkg/installed.yaml") or b"") for x in (before, now))
        if new != (old if layers is None else layers):
            fails.append(f"layers are: {new or '(none)'}, expected: {(old if layers is None else layers) or '(none)'}")
        for p, want in (has or {}).items():
            b = now["target"].get(DATA + p)
            got = self.origin.get(hashlib.md5(b).hexdigest(), []) if b is not None else ["(missing)"]
            if want not in got:
                fails.append(f"{p} is {' = '.join(got) or 'unknown'}, expected {want}")
        self.steps.append(dict(chapter=self.chapter, title=title, expect=expect, results=results, fails=fails,
                               before=before, now=now, diff=diff,
                               origin={k: list(v) for k, v in self.origin.items()}))
        self.last = now
        print(("ok  " if not fails else "FAIL"), len(self.steps), title)
        for f in fails:
            print("       -", f)

    def judge(self, text, *files):
        """Tags the last step [!]: worth the reader's judgement. files get the tag in the tree too."""
        for f in files:
            assert any(DATA + f in self.steps[-1][x]["target"] for x in ("before", "now")), f
        self.steps[-1].update(judge=text, look={DATA + f for f in files})

    def new(self, text):
        """Tags the last step [+]: new, or another result than in the previous batch."""
        self.steps[-1]["new"] = text

    @staticmethod
    def diff(a, b):
        out = {p: "+" for p in b if p not in a}
        out.update({p: "-" for p in a if p not in b})
        out.update({p: "~" for p in b if p in a and a[p] != b[p]})
        return out

    # ---------- HTML ----------

    def tree(self, name, before, now, diff, look=()):
        every = {**before, **now}
        kids = {}
        for p in every:
            kids.setdefault(p.rpartition("/")[0], []).append(p)
        cls = {"+": "add", "-": "del", "~": "mod"}
        lines = [f"<b>{name}/</b>"]

        def walk(parent, indent):
            items = sorted(kids.get(parent, []), key=lambda p: (every[p] is not None, p.lower()))
            for i, p in enumerate(items):
                end = i == len(items) - 1
                m, b = diff.get(p, ""), every[p]
                text = html.escape(p.rpartition("/")[2]) + ("/" if b is None else "")
                if m == "-":
                    text = f"<s>{text}</s>"
                if b is not None:
                    note = self.describe(p, b)
                    if m == "~" and before[p] is not None:
                        old = self.describe(p, before[p])
                        note += f"   (was {old})" if old != note else "   (content changed)"
                    if note:
                        text += f'  <i>{html.escape(note)}</i>'
                if p in look:
                    text += f"  {JUDGE}"
                line = f'{m or " "} {indent}{"└── " if end else "├── "}{text}'
                lines.append(f'<span class="{cls[m]}">{line}</span>' if m else line)
                if b is None:
                    walk(p, indent + ("    " if end else "│   "))

        walk("", "")
        if len(lines) == 1:
            lines.append("  (empty)")
        return "<pre class=tree>" + "\n".join(lines) + "</pre>"

    def text_changes(self, s):
        out = []
        for root in ("remote", "target"):
            for p, m in sorted(s["diff"][root].items()):
                a, b = s["before"][root].get(p) or b"", s["now"][root].get(p) or b""
                if not p.endswith(".yaml") or "/manifests/" in p or m == "-":
                    continue
                rows = []
                for l in list(difflib.unified_diff(a.decode().splitlines(), b.decode().splitlines(), lineterm="", n=2))[2:]:
                    c = {"+": "add", "-": "del"}.get(l[:1], "")
                    l = re.sub(r"([0-9a-f]{12})[0-9a-f]{84}", r"\1...", html.escape(l))
                    rows.append(f'<span class="{c}">{l}</span>' if c else l)
                out.append(f"<details><summary>{root}/{html.escape(p)}: what changed inside</summary><pre>" + "\n".join(rows) + "</pre></details>")
        return "".join(out)

    @staticmethod
    def show_output(out):
        return re.sub(r"(?m)^You chose .*$", r"<b class=chose>\g<0></b>", html.escape(out, quote=False)) or "(no output)"

    def write_html(self, file, title, intro):
        bad = sum(bool(s["fails"]) for s in self.steps)
        nav, body, lists, chapter = [], [], {"judge": [], "new": []}, None
        for i, s in enumerate(self.steps, 1):
            self.origin = s["origin"]  # only versions that existed at that step
            if s["chapter"] != chapter:
                chapter = s["chapter"]
                nav.append(f"<h3>{html.escape(chapter)}</h3>")
                body.append(f"<h2>{html.escape(chapter)}</h2>")
            state = "bad" if s["fails"] else "good"
            tags, note = "", ""
            for kind, tag, label in (("judge", JUDGE, "Please judge:"), ("new", NEW, "Since the previous batch:")):
                if s.get(kind):
                    text = html.escape(s[kind])
                    tags += tag + " "
                    note += f'<p class="note {kind}-note">{tag} <b>{label}</b> {text}</p>'
                    lists[kind].append(f'<li>{tag} <a href="#s{i}">Step {i}, {html.escape(s["title"])}</a><br>{text}</li>')
            nav.append(f'<a href="#s{i}" class={state}>{i}. {tags}{html.escape(s["title"])}</a>')
            cmds = ""
            for r in s["results"]:
                kind = "By hand" if r.get("hand") else "Command"
                cmds += f'<div class=cmd><span>{kind}</span><code>{html.escape(r["cmd"])}</code></div>'
                if r["out"] or not r.get("hand"):
                    code = f'\n<i>exit code {r["code"]}</i>' if r.get("code") else ""
                    cmds += f'<pre class=out>{self.show_output(r["out"])}{code}</pre>'
            trees = []
            for name in ("source", "remote", "target"):
                d = s["diff"][name]
                if name == "source" and not d:
                    continue
                t = self.tree(name, s["before"][name], s["now"][name], d, s.get("look", ()) if name == "target" else ())
                n = {m: sum(1 for p, x in d.items() if x == m and s["now"][name].get(p, s["before"][name].get(p)) is not None) for m in "+-~"}
                counts = ", ".join(f"{n[m]} {w}" for m, w in (("+", "added"), ("-", "deleted"), ("~", "changed")) if n[m]) or "no change"
                show = bool(d) or name == "target" and s["now"]["target"].keys() - {EXE}
                trees.append(f'<details class=box {"open" if show else ""}><summary><b>{name}</b> · {counts}</summary>{t}</details>')
            check = "".join(f"<li>{html.escape(f)}</li>" for f in s["fails"])
            check = f"<ul class=fails>{check}</ul>" if check else ""
            body.append(f'<section id=s{i} class={state}><h4><a href="#s{i}">{i}</a> {tags}{html.escape(s["title"])}'
                        f'<em>{"as expected" if not s["fails"] else "NOT as expected"}</em></h4>'
                        f'<p><b>Expected:</b> {html.escape(s["expect"])}</p>{note}{check}{cmds}<div class=trees>{"".join(trees)}</div>{self.text_changes(s)}</section>')
        verdict = f"{len(self.steps) - bad} of {len(self.steps)} steps went as expected" + (f", {bad} did not" if bad else "")
        boxes = "".join(f'<details open class="note {k}-note"><summary>{tag} <b>{len(lists[k])} {what}</b></summary><ul>{"".join(lists[k])}</ul></details>'
                        for k, tag, what in (("judge", JUDGE, "important cases, please judge these"), ("new", NEW, "new or different since the previous batch")) if lists[k])
        page = f"""<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{html.escape(title)}</title><style>
:root {{ color-scheme: light; --line: #d5dae1; --dim: #5b6675 }}
* {{ box-sizing: border-box }}
body {{ margin: 0; font: 15px/1.5 "Segoe UI", system-ui, sans-serif; color: #1c2430; background: #f4f6f8 }}
nav {{ position: fixed; inset: 0 auto 0 0; width: 300px; overflow: auto; padding: 16px; background: #fff; border-right: 1px solid var(--line); font-size: 13px }}
nav a {{ display: block; padding: 2px 6px; color: inherit; text-decoration: none; border-radius: 4px }}
nav a:hover {{ background: #eef1f5 }} nav a.bad {{ background: #ffd9d9; font-weight: 600 }}
nav h3 {{ margin: 16px 0 4px; font-size: 13px }}
main {{ margin-left: 300px; padding: 24px 32px; max-width: 1500px }}
h1 {{ margin: 0 0 8px; font-size: 26px }} h2 {{ margin: 40px 0 12px; font-size: 21px }}
section {{ background: #fff; border: 1px solid var(--line); border-radius: 8px; padding: 14px 18px; margin: 0 0 18px; scroll-margin-top: 12px }}
section.bad {{ border: 2px solid #c62828 }}
h4 {{ margin: 0; font-size: 17px }} h4 a {{ color: var(--dim); text-decoration: none; margin-right: 6px }}
h4 em {{ float: right; font: 600 12px/22px "Segoe UI", sans-serif; color: #1b6b33 }} .bad h4 em {{ color: #b71c1c }}
section p {{ margin: 6px 0 10px }} .fails {{ color: #b71c1c; margin: 0 0 10px }}
pre, code {{ font-family: Consolas, "DejaVu Sans Mono", monospace; font-size: 13px }}
pre {{ margin: 0; line-height: 1.4; overflow-x: auto }}
.cmd {{ margin-top: 8px }} .cmd span {{ display: inline-block; width: 70px; font-size: 12px; color: var(--dim) }}
.cmd code {{ font-weight: 700 }}
.out {{ margin: 4px 0 0 70px; padding: 6px 10px; background: #263040; color: #e9edf3; border-radius: 6px }} .out i {{ color: #ffd38a }}
.trees {{ display: flex; flex-wrap: wrap; gap: 12px; margin-top: 12px; align-items: flex-start }}
.box {{ border: 1px solid var(--line); border-radius: 6px; padding: 8px 12px; flex: 1 1 440px; min-width: 0 }}
.box:not([open]) {{ flex: 0 1 auto }}
summary {{ cursor: pointer; font-size: 13px; color: var(--dim) }} summary b {{ color: #1c2430 }}
.tree {{ margin-top: 6px }} i {{ color: var(--dim); font-style: normal }}
.add {{ background: #d9f5df }} .del {{ background: #ffdcdc }} .mod {{ background: #fff3bf }}
.key span {{ padding: 2px 8px; border-radius: 4px; margin-right: 6px }}
section > details:not(.box) {{ margin-top: 8px }} section > details pre {{ margin-top: 4px; padding: 6px 10px; background: #f7f8fa }}
@media (max-width: 900px) {{ nav {{ position: static; width: auto; max-height: 40vh }} main {{ margin: 0; padding: 16px }} .out {{ margin-left: 0 }} }}
.judge, .new {{ color: #fff; padding: 0 4px; border-radius: 3px; font: 700 12px/1.4 Consolas, monospace; white-space: nowrap }}
.judge {{ background: #1557c0 }} .new {{ background: #1b7f3b }} .chose {{ color: #8fe3ff }}
.note {{ padding: 8px 12px; margin: 10px 0; border-left: 4px solid }} .judge-note {{ background: #eef4ff; border-color: #1557c0 }} .new-note {{ background: #eefaf1; border-color: #1b7f3b }}
.note ul {{ list-style: none; margin: 8px 0 0; padding: 0 }} .note li {{ margin: 8px 0 }} .note li a {{ color: inherit; font-weight: 600 }}
</style></head><body><nav><b>{html.escape(title)}</b>{"".join(nav)}</nav><main>
<h1>{html.escape(title)}</h1><p><b>{verdict}.</b></p>{intro}{boxes}
<p class=key><span class=add>+ added</span><span class=del>- deleted</span><span class=mod>~ changed</span>{JUDGE} please judge &nbsp; {NEW} new or different</p>
{"".join(body)}</main></body></html>"""
        file.write_text(page, encoding="utf-8", newline="\n")
        print(verdict)
        return bad
