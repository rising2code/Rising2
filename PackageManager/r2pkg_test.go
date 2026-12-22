package r2pkg

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ---------- Generated content: no real game files ----------

var ctx = context.Background()

func random(seed int64, n int) string {
	b := make([]byte, n)
	rand.New(rand.NewSource(seed)).Read(b)
	return string(b)
}

func everyByte() string {
	b := make([]byte, 256)
	for i := range b {
		b[i] = byte(i)
	}
	return string(b)
}

const (
	textCRLF   = "sel /sys/servers/gameserver\r\n\t.addlevel 0 \"home:data/levels/x/x.n2\"\r\n"
	textLF     = "line 1\nline 2\n"
	textMixed  = "windows\r\nunix\nold mac\rno newline at the end"
	textHebrew = "\xEF\xBB\xBFשלום עולם\r\n" // with a UTF-8 BOM
	textCtrlZ  = "before\x1Aafter\x00zero\r\n"
)

type files map[string]string

type env struct {
	*testing.T
	m     *Manager
	store DirStore
}

func newEnv(t *testing.T) *env {
	s := DirStore(t.TempDir())
	return &env{t, &Manager{Base: t.TempDir(), Store: s}, s}
}

func (e *env) must(err error) {
	e.Helper()
	if err != nil {
		e.Fatal(err)
	}
}

func (e *env) fails(err error, part string) {
	e.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		e.Fatalf("want an error with %q, got: %v", part, err)
	}
}

func ver(s string) Version {
	v, err := ParseVersion(s)
	if err != nil {
		panic(err)
	}
	return v
}

func pver(s string) *Version { v := ver(s); return &v }

func writeTree(t testing.TB, dir string, f files) {
	t.Helper()
	for p, c := range f {
		name := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// pack packs a version and adds the manual part, like an author would.
func (e *env) pack(name, v, manual string, f files) {
	e.Helper()
	dir := e.TempDir()
	writeTree(e, dir, f)
	man, err := Pack(e.store, dir, name, ver(v))
	e.must(err)
	b, err := os.ReadFile(man)
	e.must(err)
	e.must(os.WriteFile(man, append(b, "\n"+manual...), 0o644))
}

func (e *env) publish(name, v, manual string, f files) {
	e.Helper()
	e.pack(name, v, manual, f)
	e.must(Publish(ctx, e.store, nil, name, ver(v)))
}

func readTree(t testing.TB, dir string) files {
	t.Helper()
	out := files{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) || err == nil && d.IsDir() {
			return nil
		}
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// disk checks that $root holds exactly these bytes.
func (e *env) disk(want files) {
	e.Helper()
	got := readTree(e, e.m.Root())
	for p, c := range want {
		if g, ok := got[p]; !ok {
			e.Errorf("%s is missing", p)
		} else if g != c {
			e.Errorf("%s: %d bytes on disk differ from the %d expected", p, len(g), len(c))
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			e.Errorf("%s shouldn't be there", p)
		}
	}
	if e.Failed() {
		e.FailNow()
	}
}

func (e *env) edit(p, content string) { e.Helper(); writeTree(e, e.m.Root(), files{p: content}) }

func (e *env) installed(want string) {
	e.Helper()
	l, err := e.m.Installed()
	e.must(err)
	var got []string
	for _, x := range l {
		got = append(got, x.Name+"@"+x.Version.String())
	}
	if s := strings.Join(got, " "); s != want {
		e.Fatalf("installed: %q, want %q", s, want)
	}
}

func (e *env) states(want map[string]State) {
	e.Helper()
	r, err := e.m.VerifyAll(KeepIgnored)
	e.must(err)
	got := map[string]State{}
	for _, f := range r.Files {
		got[f.Path] = f.State
	}
	for p, s := range want {
		if got[p] != s {
			e.Errorf("%s is %q, want %q", p, got[p], s)
		}
	}
}

func (e *env) clean() {
	e.Helper()
	r, err := e.m.VerifyAll(KeepIgnored)
	e.must(err)
	if !r.Clean() {
		e.Fatalf("not clean: %+v", r.Dirty())
	}
}

// asks checks that f refuses, lists exactly these files and changes nothing.
func (e *env) asks(f func(OnDirty) error, want ...string) {
	e.Helper()
	before := readTree(e, e.m.Base)
	var d *DirtyError
	if err := f(Ask); !errors.As(err, &d) {
		e.Fatalf("want a DirtyError, got: %v", err)
	}
	var got []string
	for _, x := range d.Files {
		got = append(got, x.Path)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		e.Fatalf("asks about %q, want %q", got, want)
	}
	after := readTree(e, e.m.Base)
	if len(before) != len(after) {
		e.Fatalf("Ask changed something: %d files before, %d after", len(before), len(after))
	}
	for p, c := range before {
		if after[p] != c {
			e.Fatalf("Ask changed %s", p)
		}
	}
}

func (e *env) stashed() files {
	e.Helper()
	out := files{}
	for p, c := range readTree(e, filepath.Join(e.m.Base, stashName)) {
		_, rest, _ := strings.Cut(p, "/") // without the date
		out[rest] = c
	}
	return out
}

// ---------- Byte equality ----------

func TestEveryByteSurvives(t *testing.T) {
	e := newEnv(t)
	want := files{
		"bin/gameserver.tcl":         textCRLF,
		"bin/lf.tcl":                 textLF,
		"bin/mixed.txt":              textMixed,
		"bin/hebrew.txt":             textHebrew,
		"bin/ctrlz.txt":              textCtrlZ,
		"bin/win32/Rising2.exe":      "MZ" + random(1, 300_000),
		"data/textures/every.dds":    strings.Repeat(everyByte(), 5),
		"data/textures/big.dds":      random(2, 3_000_000),
		"data/textures/zeros.dds":    strings.Repeat("\x00", 100_000),
		"data/screenshots/.keep":     "",
		"data/levels/שלב/a b (1).n2": "NOB0" + random(3, 999),
		"root file.txt":              "x",
	}
	e.publish("ALL", "1.0.0", "", want)
	e.must(e.m.Download(ctx, "ALL", nil, Ask))
	e.disk(want)
	e.clean()
	if left := readTree(t, e.m.state("tmp")); len(left) != 0 {
		t.Errorf("tmp isn't empty")
	}
}

func TestPackIsRepeatable(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, files{"b.txt": textCRLF, "a/x.bin": random(1, 5000)})
	var got []files
	for range 2 {
		s := DirStore(t.TempDir())
		if _, err := Pack(s, src, "P", ver("1.0.0")); err != nil {
			t.Fatal(err)
		}
		got = append(got, readTree(t, string(s)))
	}
	for p := range got[0] {
		if got[0][p] != got[1][p] {
			t.Errorf("%s differs between two runs", p)
		}
	}
	if len(got[0]) != 2 {
		t.Errorf("unexpected files: %v", sortedKeys(got[0]))
	}
}

// ---------- Layers ----------

const (
	dds = "data/textures/wall.dds"
	exe = "bin/win32/Rising2.exe"
	cfg = "bin/settings.n2"
)

func (e *env) base() {
	e.Helper()
	e.publish("COMMON", "1.0.0", "", files{dds: random(10, 5000), "bin/startup.tcl": textCRLF})
	e.publish("EXES", "1.0.0", "dependsOn:\n  - name: COMMON\n    minVersion: 1.0.0\n    maxVersion: 1.9.9\n",
		files{exe: "MZ" + random(11, 5000)})
	e.publish("CUSTOM", "1.0.0", "", files{dds: random(12, 6000), "data/textures/new.dds": random(13, 100)})
}

func TestLayersShadowUpdatePop(t *testing.T) {
	e := newEnv(t)
	e.base()
	e.must(e.m.DownloadTree(ctx, "EXES", nil, Ask))
	e.must(e.m.Download(ctx, "CUSTOM", nil, Ask))
	e.installed("COMMON@1.0.0 EXES@1.0.0 CUSTOM@1.0.0")
	e.clean()

	r, err := e.m.Verify("COMMON", KeepIgnored)
	e.must(err)
	if !r.Clean() || r.Count(Shadowed) != 1 || r.Count(OK) != 1 {
		t.Fatalf("COMMON: %+v", r.Files)
	}

	// An update below doesn't touch the mod's file, and removes files it dropped.
	e.publish("COMMON", "1.1.0", "", files{dds: random(20, 5000), "bin/other.tcl": textLF})
	e.must(e.m.Update(ctx, "COMMON", Ask))
	e.installed("COMMON@1.1.0 EXES@1.0.0 CUSTOM@1.0.0")
	e.disk(files{dds: random(12, 6000), "data/textures/new.dds": random(13, 100),
		exe: "MZ" + random(11, 5000), "bin/other.tcl": textLF})
	e.clean()

	// Pop always asks first, even if nothing would be lost, and Top only looks.
	e.asks(func(d OnDirty) error { return e.m.Pop(ctx, d, KeepIgnored) })
	top, would, err := e.m.Top(KeepIgnored)
	e.must(err)
	if top.Name != "CUSTOM" || would.Count(Changed) != 1 || would.Count(Deleted) != 1 {
		t.Fatalf("top: %s, %+v", top.Name, would)
	}

	// Pop brings back the installed (updated) version from a layer that isn't the next one.
	e.must(e.m.Pop(ctx, Discard, KeepIgnored))
	e.disk(files{dds: random(20, 5000), exe: "MZ" + random(11, 5000), "bin/other.tcl": textLF})
	e.installed("COMMON@1.1.0 EXES@1.0.0")
	e.clean()

	e.fails(e.m.Delete(ctx, "COMMON", Ask, KeepIgnored), "EXES needs COMMON")
	e.must(e.m.Pop(ctx, Discard, KeepIgnored))
	e.must(e.m.Pop(ctx, Discard, KeepIgnored))
	e.disk(files{})
	e.fails(e.m.Pop(ctx, Discard, KeepIgnored), "nothing is installed")
}

func TestFailedDownloadChangesNothing(t *testing.T) {
	e := newEnv(t)
	e.base()
	e.must(e.m.Download(ctx, "COMMON", nil, Ask))
	e.must(e.m.Download(ctx, "CUSTOM", nil, Ask))
	want := readTree(t, e.m.Root())

	// Damage the zip pop needs: flip one byte, then cut it short, then remove it.
	z := e.store.file(zipPath("COMMON", ver("1.0.0")))
	good, err := os.ReadFile(z)
	e.must(err)
	bad := slices.Clone(good)
	bad[len(bad)/2] ^= 1
	for _, b := range [][]byte{bad, good[:len(good)-5], append(slices.Clone(good), 0)} {
		e.must(os.WriteFile(z, b, 0o644))
		e.fails(e.m.Pop(ctx, Discard, KeepIgnored), "sha3")
		e.disk(want)
		e.installed("COMMON@1.0.0 CUSTOM@1.0.0")
	}
	e.must(os.Remove(z))
	if err := e.m.Pop(ctx, Discard, KeepIgnored); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	e.disk(want)
	e.must(os.WriteFile(z, good, 0o644))
	e.must(e.m.Pop(ctx, Discard, KeepIgnored))
	e.clean()
}

func TestChangedManifestIsRefused(t *testing.T) {
	e := newEnv(t)
	e.base()
	man := e.store.file(manifestPath("COMMON", ver("1.0.0")))
	b, err := os.ReadFile(man)
	e.must(err)
	e.must(os.WriteFile(man, append(b, "# edited\n"...), 0o644))
	e.fails(e.m.Download(ctx, "COMMON", nil, Ask), "sha3")
	e.must(Publish(ctx, e.store, nil, "COMMON", ver("1.0.0"))) // publish again after editing
	e.must(e.m.Download(ctx, "COMMON", nil, Ask))
}

// ---------- Verify, reset, stash ----------

func TestDirtyFiles(t *testing.T) {
	e := newEnv(t)
	e.publish("P", "1.0.0", `
hint:
  - text: "Backup"
    path: "bin/*.bak"
ignore:
  - text: "Logs"
    path: "*.l??"
remove:
  - text: "Breaks the game"
    path: "bin/bad?.tcl"
`, files{"bin/a.tcl": textCRLF, "bin/b.bin": random(1, 100), "bin/c.txt": textLF, dds: random(2, 100)})
	e.must(e.m.Download(ctx, "P", nil, Ask))

	e.edit("bin/a.tcl", textLF)                                          // other size
	e.edit("bin/b.bin", random(9, 100))                                  // same size, other bytes
	e.edit("bin/c.txt", "")                                              // emptied counts as modified
	e.must(os.Remove(e.m.onDisk(dds)))                                   // missing
	e.edit("bin/x.bak", "backup")                                        // addition with a hint
	e.edit("data/levels/france/eiffel/eiffel - Copy.n2", "NOB0\x00\x01") // blocks joining
	e.edit("bin/bad1.tcl", "bad")
	e.edit("RisingEagle.l00", "log")
	e.states(map[string]State{"bin/a.tcl": Modified, "bin/b.bin": Modified, "bin/c.txt": Modified, dds: Missing,
		"bin/x.bak": Addition, "data/levels/france/eiffel/eiffel - Copy.n2": Addition,
		"bin/bad1.tcl": Removable, "RisingEagle.l00": Ignored})
	r, err := e.m.VerifyAll(KeepIgnored)
	e.must(err)
	if !strings.HasSuffix(r.Files[0].Path, "Copy.n2") {
		t.Errorf("extra level files should be first, got %s", r.Files[0].Path)
	}

	e.asks(func(d OnDirty) error { return e.m.Reset(ctx, `BIN\a.tcl`, "", false, d) }, "bin/a.tcl")
	e.must(e.m.Reset(ctx, "bin/a.tcl", "P", false, Discard))
	e.states(map[string]State{"bin/a.tcl": OK, "bin/b.bin": Modified})

	all := func(d OnDirty) error { return e.m.ResetAll(ctx, d, KeepIgnored) }
	e.asks(all, "bin/b.bin", "bin/bad1.tcl", "bin/c.txt", "bin/x.bak", "data/levels/france/eiffel/eiffel - Copy.n2")
	e.must(all(StashAll))
	e.clean()
	e.disk(files{"bin/a.tcl": textCRLF, "bin/b.bin": random(1, 100), "bin/c.txt": textLF, dds: random(2, 100),
		"RisingEagle.l00": "log"})
	got := e.stashed()
	if empty, ok := got["bin/c.txt"]; len(got) != 5 || got["bin/b.bin"] != random(9, 100) || got["bin/x.bak"] != "backup" ||
		got["bin/bad1.tcl"] != "bad" || !ok || empty != "" {
		t.Fatalf("stash: %q", sortedKeys(got))
	}
	e.must(e.m.ClearStash())
	if len(e.stashed()) != 0 {
		t.Fatal("stash isn't empty")
	}

	// StashUnknown keeps only changed and added files.
	e.edit("bin/a.tcl", "mine")
	e.edit("bin/x.txt", "extra")
	e.edit("bin/bad1.tcl", "bad")
	e.must(all(StashUnknown))
	if got := e.stashed(); len(got) != 2 || got["bin/a.tcl"] != "mine" || got["bin/x.txt"] != "extra" {
		t.Fatalf("stash: %q", sortedKeys(got))
	}
	if s, err := e.m.Stashes(); err != nil || len(s) != 1 || s[0].Files != 2 || s[0].SizeBytes != 9 {
		t.Fatalf("%+v %v", s, err)
	}
	e.clean()
}

const settingsRules = "ignore:\n  - text: \"Settings\"\n    path: \"bin/settings.n2\"\n  - text: \"Shots\"\n    path: \"shots/*\"\n"

// publishOnce marks every file of the version onlyIfNotExist.
func (e *env) publishOnce(name, v, manual string, f files) {
	e.Helper()
	e.pack(name, v, manual, f)
	man := e.store.file(manifestPath(name, ver(v)))
	b, err := os.ReadFile(man)
	e.must(err)
	b = bytes.ReplaceAll(b, []byte(" }\n    path:"), []byte(", onlyIfNotExist: true }\n    path:"))
	e.must(os.WriteFile(man, b, 0o644))
	e.must(Publish(ctx, e.store, nil, name, ver(v)))
}

func TestOnlyIfNotExist(t *testing.T) {
	e := newEnv(t)
	e.publishOnce("SETTINGS", "1.0.0", settingsRules, files{cfg: "default 1"})
	e.publishOnce("SETTINGS", "1.1.0", settingsRules, files{cfg: "default 2"})
	e.must(e.m.Download(ctx, "SETTINGS", pver("1.0.0"), Ask))
	var last *Result
	e.m.Changed = func(r *Result) { last = r }
	e.must(e.m.Update(ctx, "SETTINGS", Ask)) // even an untouched file stays
	e.disk(files{cfg: "default 1"})
	if last.Count(Kept) != 1 || len(last.Files) != 1 || len(last.Layers) != 1 {
		t.Fatalf("%+v", last)
	}
	e.edit(cfg, "mine")
	e.must(e.m.Download(ctx, "SETTINGS", nil, Ask))
	e.disk(files{cfg: "mine"})
	e.must(os.Remove(e.m.onDisk(cfg)))
	e.must(e.m.Download(ctx, "SETTINGS", nil, Ask)) // missing: installed
	e.disk(files{cfg: "default 2"})

	e.edit(cfg, "mine")
	reset := func(d OnDirty) error { return e.m.Reset(ctx, cfg, "", false, d) }
	e.asks(reset, cfg)
	e.must(reset(Discard)) // asked for by name
	e.disk(files{cfg: "default 2"})

	// The file of a mod that leaves doesn't count as existing.
	e.publish("MOD", "1.0.0", "", files{cfg: "mod"})
	e.must(e.m.Download(ctx, "MOD", nil, Ask))
	e.disk(files{cfg: "mod"})
	e.must(e.m.Pop(ctx, Discard, KeepIgnored))
	e.disk(files{cfg: "default 2"})
}

// Ignore is for verify, resetAll and delete. Updates replace an ignored file like any other.
func TestUpdateReplacesIgnoredFiles(t *testing.T) {
	e := newEnv(t)
	for v, c := range map[string]string{"1.0.0": "one", "1.1.0": "two", "1.2.0": "three"} {
		e.publish("P", v, settingsRules, files{cfg: c})
	}
	e.must(e.m.Download(ctx, "P", pver("1.0.0"), Ask))
	e.must(e.m.Download(ctx, "P", pver("1.1.0"), Ask))
	e.disk(files{cfg: "two"})
	e.edit(cfg, "mine")
	up := func(d OnDirty) error { return e.m.Update(ctx, "P", d) }
	e.asks(up, cfg)
	e.must(up(StashAll))
	e.disk(files{cfg: "three"})
	if e.stashed()[cfg] != "mine" {
		t.Fatal("not stashed")
	}
}

func TestIgnoredScopes(t *testing.T) {
	const shot = "shots/1.bmp"
	setup := func() *env {
		e := newEnv(t)
		e.publish("P", "1.0.0", settingsRules, files{cfg: "default", "a.txt": "a"})
		e.must(e.m.Download(ctx, "P", nil, Ask))
		e.edit(cfg, "mine")
		e.edit(shot, "picture")
		e.clean()
		return e
	}
	count := func(e *env, ig IgnoredScope, want int) {
		t.Helper()
		if r, err := e.m.VerifyAll(ig); err != nil || len(r.Dirty()) != want {
			t.Fatalf("scope %d: %+v %v", ig, r.Dirty(), err)
		}
	}
	for _, c := range []struct {
		ig                 IgnoredScope
		dirty              int
		reset, deleted     files
		left, leftFromPkgs int
	}{
		{KeepIgnored, 0, files{cfg: "mine", shot: "picture", "a.txt": "a"}, files{cfg: "mine", shot: "picture"}, 2, 1},
		{DownloadedIgnored, 1, files{cfg: "default", shot: "picture", "a.txt": "a"}, files{shot: "picture"}, 1, 0},
		{AllIgnored, 2, files{cfg: "default", "a.txt": "a"}, files{}, 0, 0},
	} {
		for what, f := range map[string]func(e *env) error{
			"reset":  func(e *env) error { return e.m.ResetAll(ctx, StashAll, c.ig) },
			"delete": func(e *env) error { return e.m.Delete(ctx, "P", StashAll, c.ig) },
			"pop":    func(e *env) error { return e.m.Pop(ctx, StashAll, c.ig) },
		} {
			e := setup()
			count(e, c.ig, c.dirty)
			var last *Result
			e.m.Changed = func(r *Result) { last = r }
			e.must(f(e))
			if what == "reset" {
				e.disk(c.reset)
			} else {
				e.disk(c.deleted)
			}
			if last.IgnoredLeft != c.left || last.DownloadedIgnoredLeft != c.leftFromPkgs || len(e.stashed()) != c.dirty {
				t.Fatalf("%s, scope %d: %+v, stash %v", what, c.ig, last, e.stashed())
			}
		}
	}

	// A missing ignored file isn't restored either, unless asked.
	e := setup()
	e.must(os.Remove(e.m.onDisk(cfg)))
	e.must(e.m.ResetAll(ctx, Ask, KeepIgnored))
	e.disk(files{shot: "picture", "a.txt": "a"})
	e.must(e.m.ResetAll(ctx, Ask, DownloadedIgnored))
	e.disk(files{cfg: "default", shot: "picture", "a.txt": "a"})
}

func TestResultSaysWhy(t *testing.T) {
	e := newEnv(t)
	e.base()
	e.must(e.m.Download(ctx, "COMMON", nil, Ask))
	e.edit("bin/startup.tcl", "mine")
	e.publish("COMMON", "1.1.0", "", files{dds: "new", "bin/startup.tcl": "new too", "add.txt": ""})
	var last *Result
	e.m.Changed = func(r *Result) { last = r }
	e.must(e.m.Update(ctx, "COMMON", Discard))
	want := []FileChange{
		{"add.txt", Added, "(none)", "COMMON 1.1.0"},
		{"bin/startup.tcl", Changed, "COMMON 1.0.0, changed by hand", "COMMON 1.1.0"},
		{dds, Changed, "COMMON 1.0.0", "COMMON 1.1.0"},
	}
	if !slices.Equal(last.Files, want) {
		t.Fatalf("%+v", last.Files)
	}
	e.must(e.m.Update(ctx, "COMMON", Ask))
	if len(last.Files)+len(last.Layers) != 0 {
		t.Fatalf("nothing to update, but: %+v", last)
	}
}

// Files in no package's list still say which package's rule covers them.
func TestResultNamesTheRule(t *testing.T) {
	e := newEnv(t)
	e.publish("P", "1.0.0", settingsRules+"remove:\n  - text: \"Bad\"\n    path: \"bad*\"\n", files{cfg: "default", "a.txt": "a"})
	e.publish("TOP", "2.0.0", "ignore:\n  - text: \"Mine\"\n    path: \"top.txt\"\n", files{"b.txt": "b"})
	e.must(e.m.Download(ctx, "P", nil, Ask))
	e.must(e.m.Download(ctx, "TOP", nil, Ask))
	want := []FileChange{
		{"a.txt", Changed, "P 1.0.0, changed by hand", "P 1.0.0"},
		{"bad1", Deleted, "no exact pkg, removable in P 1.0.0", "(none)"},
		{cfg, Changed, "P 1.0.0, changed by hand, ignored in P 1.0.0", "P 1.0.0"},
		{"extra", Deleted, "no exact pkg", "(none)"},
		{"shots/1", Deleted, "no exact pkg, ignored in P 1.0.0", "(none)"},
		{"top.txt", Deleted, "no exact pkg, ignored in TOP 2.0.0", "(none)"},
	}
	for _, f := range want {
		e.edit(f.Path, "mine")
	}
	var last *Result
	e.m.Changed = func(r *Result) { last = r }
	e.must(e.m.ResetAll(ctx, Discard, AllIgnored))
	if !slices.Equal(last.Files, want) {
		t.Fatalf("resetAll: %+v", last.Files)
	}

	for _, f := range want {
		e.edit(f.Path, "mine")
	}
	e.must(e.m.Clear(Discard))
	for _, f := range want { // clear gives the same reasons
		if !slices.Contains(last.Files, FileChange{f.Path, Deleted, f.From, "(none)"}) {
			t.Errorf("clear: %s: %+v", f.Path, last.Files)
		}
	}
	if len(last.Files) != len(want)+1 { // and b.txt
		t.Errorf("clear: %+v", last.Files)
	}
}

func TestInfoAndTypos(t *testing.T) {
	e := newEnv(t)
	e.base()
	e.must(e.m.Download(ctx, "COMMON", nil, Ask))
	e.edit("notes.txt", "abc")
	for typed, want := range map[string]string{"bin/startpu.tcl": "bin/startup.tcl", "startup.tcl": "bin/startup.tcl",
		"note.txt": "notes.txt", "something/else.exe": ""} {
		if i, err := e.m.Info(typed); err != nil || i.OnDisk != nil || i.DidYouMean != want {
			t.Errorf("%s: %+v %v", typed, i, err)
		}
	}
	i, err := e.m.Info("notes.txt")
	e.must(err)
	if i.Owner != "" || *i.OnDisk != (Props{"352441c2", 3}) || i.SHA3 != sha3Hex([]byte("abc")) {
		t.Errorf("%+v", i)
	}
	if _, err := e.m.Info("../outside.txt"); err == nil {
		t.Error("a path outside the game folder was accepted")
	}
	e.fails(e.m.Download(ctx, "EXS", nil, Ask), "did you mean EXES?")
	e.fails(e.m.Delete(ctx, "common", Ask, KeepIgnored), "did you mean COMMON?")
}

func TestUpdateAsksBeforeOverwriting(t *testing.T) {
	e := newEnv(t)
	e.publish("P", "1.0.0", "", files{"a.txt": "one", "gone.txt": "dropped later"})
	e.publish("P", "2.0.0", "", files{"a.txt": "two", "new.txt": "new"})
	e.must(e.m.Download(ctx, "P", pver("1.0.0"), Ask))
	e.edit("a.txt", "edited")
	e.edit("gone.txt", "edited too")
	e.edit("new.txt", "in the way")
	up := func(d OnDirty) error { return e.m.Update(ctx, "P", d) }
	e.asks(up, "a.txt", "gone.txt", "new.txt")
	e.fails(e.m.Reset(ctx, "a.txt", "", true, Discard), "use update")
	e.must(up(StashAll))
	e.disk(files{"a.txt": "two", "new.txt": "new"})
	if s := e.stashed(); s["a.txt"] != "edited" || s["gone.txt"] != "edited too" || s["new.txt"] != "in the way" {
		t.Fatalf("stash: %v", s)
	}
	e.must(e.m.Download(ctx, "P", pver("1.0.0"), Ask)) // and back down
	e.disk(files{"a.txt": "one", "gone.txt": "dropped later"})
}

func TestClear(t *testing.T) {
	e := newEnv(t)
	rules := "ignore:\n  - text: \"Settings\"\n    path: \"bin/settings.n2\"\n"
	e.publish("P", "1.0.0", rules, files{cfg: "default", "a.bin": everyByte()})
	e.must(e.m.Download(ctx, "P", nil, Ask))
	clear := func(d OnDirty) error { return e.m.Clear(d) }
	e.asks(clear) // always asks, even with nothing to lose
	e.edit(cfg, "mine")
	e.edit("data/screenshots/s0.bmp", random(4, 50))
	e.asks(clear, cfg, "data/screenshots/s0.bmp")
	e.must(clear(StashAll))
	e.disk(files{})
	e.installed("")
	if entries, _ := os.ReadDir(e.m.Root()); len(entries) != 0 {
		t.Error("$root still has folders")
	}
	b, err := os.ReadFile(e.m.state("installed.yaml"))
	e.must(err)
	if !strings.Contains(string(b), "layers: []") {
		t.Errorf("installed.yaml:\n%s", b)
	}
	if s := e.stashed(); len(s) != 2 || s[cfg] != "mine" {
		t.Errorf("stash: %v", sortedKeys(s))
	}
	e.must(e.m.Download(ctx, "P", nil, Ask))
	e.clean()
}

func TestInterruptedInstallCanBeRepeated(t *testing.T) {
	e := newEnv(t)
	e.publish("P", "1.0.0", "", files{"a.bin": random(1, 50), "b.bin": random(2, 50)})
	e.publish("P", "2.0.0", "", files{"a.bin": random(3, 50), "b.bin": random(4, 50)})
	e.must(e.m.Download(ctx, "P", pver("1.0.0"), Ask))
	e.edit("a.bin", random(3, 50)) // as if version 2 was written only halfway
	e.must(e.m.Update(ctx, "P", Ask))
	e.disk(files{"a.bin": random(3, 50), "b.bin": random(4, 50)})
	e.clean()
}

func TestFolderInTheWay(t *testing.T) {
	e := newEnv(t)
	e.publish("P", "1.0.0", "", files{"data/x.bin": "x"})
	e.edit("data", "a file where a folder must go")
	e.fails(e.m.Download(ctx, "P", nil, Discard), "must be a folder")
	e.disk(files{"data": "a file where a folder must go"})
	e.must(os.Remove(e.m.onDisk("data")))
	e.edit("data/x.bin/y", "a folder where a file must go")
	e.fails(e.m.Download(ctx, "P", nil, Discard), "must be a file")

	// Between versions a file may become a folder, and back.
	e = newEnv(t)
	e.publish("Q", "1.0.0", "", files{"data": "file"})
	e.publish("Q", "2.0.0", "", files{"data/x.bin": "x"})
	e.must(e.m.Download(ctx, "Q", pver("1.0.0"), Ask))
	e.must(e.m.Update(ctx, "Q", Ask))
	e.disk(files{"data/x.bin": "x"})
	e.must(e.m.Download(ctx, "Q", pver("1.0.0"), Ask))
	e.disk(files{"data": "file"})
}

func TestReadOnlyAndCaseChange(t *testing.T) {
	e := newEnv(t)
	e.publish("P", "1.0.0", "", files{"Bin/A.txt": "one"})
	e.publish("P", "2.0.0", "", files{"Bin/a.txt": "one"})
	e.publish("P", "3.0.0", "", files{"Bin/a.txt": "three"})
	e.must(e.m.Download(ctx, "P", pver("1.0.0"), Ask))
	e.must(e.m.Download(ctx, "P", pver("2.0.0"), Ask))
	r, err := e.m.VerifyAll(KeepIgnored)
	e.must(err)
	if !r.Clean() || len(r.Files) != 1 {
		t.Fatalf("%+v", r.Files)
	}
	e.must(os.Chmod(e.m.onDisk("Bin/a.txt"), 0o444))
	e.must(e.m.Update(ctx, "P", Ask))
	b, err := os.ReadFile(e.m.onDisk("Bin/a.txt"))
	e.must(err)
	if string(b) != "three" {
		t.Fatalf("got %q", b)
	}
}

// ---------- Dependencies ----------

func dep(lines ...string) string {
	s := "dependsOn:\n"
	for _, l := range lines {
		f := strings.Fields(l)
		s += "  - name: " + f[0] + "\n"
		if len(f) > 1 && f[1] != "-" {
			s += "    minVersion: " + f[1] + "\n"
		}
		if len(f) > 2 {
			s += "    maxVersion: " + f[2] + "\n"
		}
	}
	return s
}

func one(name string) files { return files{name + ".bin": random(int64(len(name)), 20) + name} }

func TestDependencies(t *testing.T) {
	e := newEnv(t)
	for _, v := range []string{"1.0.0", "1.9.0", "1.10.0", "2.0.0"} {
		e.publish("BASE", v, "", files{"base.txt": v})
	}
	e.publish("MID", "1.0.0", dep("BASE 1.0.0 1.99.0"), one("MID"))
	e.publish("TOP", "1.0.0", dep("MID", "BASE - 1.10.0"), one("TOP"))
	e.fails(e.m.Download(ctx, "TOP", nil, Ask), "isn't installed")
	e.disk(files{})
	e.must(e.m.DownloadTree(ctx, "TOP", nil, Ask))
	e.installed("BASE@1.10.0 MID@1.0.0 TOP@1.0.0") // 1.10 is above 1.9
	r, err := e.m.VerifyTree("TOP", KeepIgnored)
	e.must(err)
	if !r.Clean() || len(r.Files) != 3 {
		t.Fatalf("%+v", r.Files)
	}
	e.fails(e.m.Update(ctx, "BASE", Ask), "BASE 2.0.0 can't be installed")
	e.installed("BASE@1.10.0 MID@1.0.0 TOP@1.0.0")

	// A new version needs another package: it goes below the one that needs it.
	e.publish("EXTRA", "1.0.0", "", one("EXTRA"))
	e.publish("MID", "1.1.0", dep("BASE", "EXTRA"), one("MID"))
	e.must(e.m.Update(ctx, "MID", Ask))
	e.installed("BASE@1.10.0 EXTRA@1.0.0 MID@1.1.0 TOP@1.0.0")

	// Nothing fits both.
	e.publish("NEW", "1.0.0", dep("BASE 2.0.0"), one("NEW"))
	e.fails(e.m.DownloadTree(ctx, "NEW", nil, Ask), "no version of BASE fits")
	e.clean()

	// An installed dependency that is too old moves up, in place.
	e2 := &env{t, &Manager{Base: t.TempDir(), Store: e.store}, e.store}
	e2.must(e2.m.Download(ctx, "BASE", pver("1.0.0"), Ask))
	e2.must(e2.m.Download(ctx, "EXTRA", nil, Ask))
	e2.must(e2.m.DownloadTree(ctx, "NEW", nil, Ask))
	e2.installed("BASE@2.0.0 EXTRA@1.0.0 NEW@1.0.0")
	e2.clean()
}

func TestCircle(t *testing.T) {
	e := newEnv(t)
	e.publish("A", "1.0.0", "", one("A"))
	e.publish("B", "1.0.0", dep("A"), one("B"))
	e.publish("A", "2.0.0", dep("B"), one("A"))
	e.fails(e.m.DownloadTree(ctx, "A", nil, Ask), "circle")
	e.fails(e.m.DownloadTree(ctx, "B", nil, Ask), "circle") // A 2.0.0 also needs B
}

func TestSplitPackage(t *testing.T) {
	e := newEnv(t)
	all := files{"data/textures/a.dds": random(1, 50), "data/textures/b.dds": random(2, 50)}
	e.publish("TEX", "1.0.0", "", all)
	e.must(e.m.Download(ctx, "TEX", nil, Ask))
	e.publish("TEX-B", "1.0.0", "", files{"data/textures/b.dds": random(2, 50)})
	e.publish("TEX", "1.1.0", dep("TEX-B"), files{"data/textures/a.dds": random(1, 50)})
	e.must(e.m.Update(ctx, "TEX", Ask))
	e.disk(all)
	e.installed("TEX-B@1.0.0 TEX@1.1.0")
	e.clean()
}

// ---------- Publishing ----------

func TestPublish(t *testing.T) {
	e := newEnv(t)
	remote := DirStore(t.TempDir())
	e.pack("P", "1.0.0", "", files{"a.txt": textCRLF, "b.bin": everyByte()})
	if _, err := getIndex(ctx, e.store); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("pack must not touch Packages.yaml")
	}
	_, err := Pack(e.store, t.TempDir(), "P", ver("1.0.0"))
	e.fails(err, "already exists")
	e.publish("LOCAL-TEST", "1.0.0", "", one("L"))
	e.must(Publish(ctx, e.store, remote, "P", ver("1.0.0")))
	x, err := getIndex(ctx, remote)
	e.must(err)
	if len(x.Packages) != 1 || x.Packages[0].Name != "P" {
		t.Fatalf("local packages leaked: %+v", x)
	}
	e.fails(Publish(ctx, e.store, remote, "P", ver("1.0.0")), "can't be replaced")
	e.pack("NEEDS", "1.0.0", dep("LOCAL-TEST"), one("N"))
	e.fails(Publish(ctx, e.store, remote, "NEEDS", ver("1.0.0")), "isn't published there")

	e.pack("GUI", "1.0.0", "", one("G"))
	gui := e.store.file(manifestPath("GUI", ver("1.0.0")))
	g, err := os.ReadFile(gui)
	e.must(err)
	e.must(os.WriteFile(gui, append(g, "\nguiText: \"Extra fun packs\"\n"...), 0o644))
	e.must(Publish(ctx, e.store, nil, "GUI", ver("1.0.0")))
	x, err = getIndex(ctx, e.store)
	e.must(err)
	if x.Package("GUI").GuiText != "Extra fun packs" {
		t.Fatalf("guiText isn't in Packages.yaml: %+v", x.Package("GUI"))
	}
	if b, _ := os.ReadFile(e.store.file(indexPath)); strings.Count(string(b), "guiText") != 1 {
		t.Fatalf("guiText is optional, packages without it shouldn't get one:\n%s", b)
	}

	e.pack("TYPO", "1.0.0", "ignores:\n  - path: \"x\"\n", one("T"))
	e.fails(Publish(ctx, e.store, nil, "TYPO", ver("1.0.0")), "ignores")
	e.pack("TYPO2", "1.0.0", "", one("T"))
	man := e.store.file(manifestPath("TYPO2", ver("1.0.0")))
	b, err := os.ReadFile(man)
	e.must(err)
	e.must(os.WriteFile(man, bytes.Replace(b, []byte(" }\n"), []byte(", onlyIfNotExists: true }\n"), 1), 0o644))
	e.fails(Publish(ctx, e.store, nil, "TYPO2", ver("1.0.0")), "onlyIfNotExists")
	e.pack("GREEDY", "1.0.0", "remove:\n  - path: \"**/x.txt\"\n", one("G"))
	e.fails(Publish(ctx, e.store, nil, "GREEDY", ver("1.0.0")), "too much")

	// The players' side gets the same bytes from the remote store.
	m := &env{t, &Manager{Base: t.TempDir(), Store: remote}, remote}
	m.must(m.m.Download(ctx, "P", nil, Ask))
	m.disk(files{"a.txt": textCRLF, "b.bin": everyByte()})
}

func TestZipMustMatchManifest(t *testing.T) {
	m := &Manifest{Name: "P", Files: []File{{FileProps{Props: Props{"00000000", 0}}, "ok.txt"}}}
	for name, entries := range map[string][]string{
		"extra": {"ok.txt", "../evil.exe"}, "twice": {"ok.txt", "ok.txt"}, "missing": {}, "other": {"OK.txt"},
	} {
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		for _, n := range entries {
			w.Create(n)
		}
		w.Close()
		z, _ := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		if checkZipList(z, m) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPathsAndRules(t *testing.T) {
	for _, p := range []string{"", "/abs", "../x", "a/../b", "a//b", "./a", "C:/x", "a\\b", "a:b", "a*", "nul", "a/COM1.txt", "dot.", "space ", "a\x01"} {
		if checkPath(p) == nil {
			t.Errorf("path %q accepted", p)
		}
	}
	for _, c := range []struct {
		rule, path string
		want       bool
	}{
		{"RisingEagle.l??", "RisingEagle.l00", true}, {"RisingEagle.l??", "RisingEagle.log", true},
		{"RisingEagle.l*", "risingeagle.LOG", true}, {"*.l00", "bin/x.l00", false},
		{"**/x.txt", "x.txt", true}, {"**/x.txt", "a/b/x.txt", true}, {"a/**", "a/b/c", true}, {"a/**", "a", false},
		{"a/**/z.n2", "a/z.n2", true}, {"a/**/z.n2", "a/b/c/z.n2", true}, {"a/*/z.n2", "a/b/c/z.n2", false},
		{"a.b", "aXb", false}, {"שלב*.txt", "שלב 1.txt", true},
	} {
		r := Rule{Path: c.rule}
		if err := r.compile(false); err != nil {
			t.Fatal(err)
		}
		if r.re.MatchString(c.path) != c.want {
			t.Errorf("%q on %q: want %v", c.rule, c.path, c.want)
		}
	}
	for _, p := range []string{"../*", "a/x**", "/x", ""} {
		if (&Rule{Path: p}).compile(false) == nil {
			t.Errorf("rule %q accepted", p)
		}
	}
	for _, p := range []string{"*", "**", "*/x", "**/x"} {
		if (&Rule{Path: p}).compile(true) == nil {
			t.Errorf("remove rule %q accepted", p)
		}
	}
}

func TestYAMLRoundTrip(t *testing.T) {
	x := &Index{Packages: []IndexPackage{{Name: "A-1", GuiText: "Extra: \"fun\"", Description: "say \"hi\" \\ שלום\t#x: y",
		Versions: []IndexVersion{{ver("1.10.0"), strings.Repeat("ab", 48)}, {ver("1.9.0"), strings.Repeat("0", 96)}}}}}
	got, err := parseIndex(formatIndex(x))
	if err != nil {
		t.Fatal(err)
	}
	if got.Packages[0].Description != x.Packages[0].Description || got.Packages[0].GuiText != x.Packages[0].GuiText || got.Packages[0].Latest() != ver("1.10.0") {
		t.Fatalf("%+v", got)
	}
	if _, err := parseIndex([]byte("schemaVersion: 2\n")); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatal(err)
	}
}

// ---------- HTTP ----------

func TestHTTPStore(t *testing.T) {
	e := newEnv(t)
	want := files{"a.txt": textMixed, "b.bin": random(5, 2_000_000)}
	e.publish("P", "1.0.0", "", want)
	cut := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, err := e.store.Get(ctx, strings.TrimPrefix(r.URL.Path, "/repo/"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		if cut && strings.HasSuffix(r.URL.Path, ".zip") {
			io.CopyN(w, f, 1_000_000)
			panic(http.ErrAbortHandler) // the connection drops
		}
		io.Copy(w, f)
	}))
	defer srv.Close()
	var err error
	e.m.Store, err = OpenStore(srv.URL + "/repo/")
	e.must(err)
	cut = true
	e.fails(e.m.Download(ctx, "P", nil, Ask), "download")
	e.disk(files{})
	e.installed("")
	cut = false
	var last int64
	e.m.Progress = func(_ string, done, _ int64) { last = done }
	e.must(e.m.Download(ctx, "P", nil, Ask))
	e.disk(want)
	if last < 2_000_000 {
		t.Errorf("progress stopped at %d", last)
	}
	if _, err := e.m.Store.Get(ctx, "nothing"); !errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	}
	if _, err := OpenStore("http://example.com/x"); err == nil {
		t.Error("plain http accepted")
	}
}

func TestBigDownloadWarns(t *testing.T) {
	e := newEnv(t)
	var got []string
	e.m.Warn = func(s string) { got = append(got, s) }
	p := File{FileProps{Props: Props{"00000000", 1}}, "a"}
	big := layer{&Manifest{Name: "BIG", Zip: ZipInfo{SizeBytes: 101 << 20}, Files: []File{p}}, nil}
	if _, err := e.m.fetchFiles(ctx, []layer{big}, []owned{{0, "BIG", p}}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0], "101 MB") {
		t.Fatalf("warnings: %q", got)
	}
}
