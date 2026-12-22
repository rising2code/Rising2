package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	r2pkg "rising2packagemanager"
)

// The base folder is where the exe is; for a test that is Go's temporary build folder.
func TestCommands(t *testing.T) {
	base, err := r2pkg.ExeFolder()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, r2pkg.RootName)
	if _, err := os.Stat(root); err == nil {
		t.Fatalf("%s already exists, not touching it", root)
	}
	defer func() {
		for _, d := range []string{r2pkg.RootName, ".r2pkg", "stash"} {
			os.RemoveAll(filepath.Join(base, d))
		}
	}()
	store, src := t.TempDir(), t.TempDir()
	t.Setenv("R2PKG_STORE", store)
	t.Setenv("R2PKG_LOCAL_STORE", store)
	const text = "a\r\nb\n"
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	do := func(input string, args ...string) error {
		t.Helper()
		in := filepath.Join(t.TempDir(), "in")
		os.WriteFile(in, []byte(input), 0o644)
		f, err := os.Open(in)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		old := os.Stdin
		os.Stdin = f
		defer func() { os.Stdin = old }()
		return run(context.Background(), args)
	}
	ok := func(input string, args ...string) {
		t.Helper()
		if err := do(input, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	file := filepath.Join(root, "a.txt")
	content := func(want string) {
		t.Helper()
		if b, _ := os.ReadFile(file); string(b) != want {
			t.Fatalf("a.txt is %q, want %q", b, want)
		}
	}

	ok("", "pack", src, "P", "1.0.0")
	ok("", "publish", "P", "1.0.0")
	ok("", "downloadManifest")
	ok("", "downloadPkgManifest", "P")
	ok("", "download", "P", "latest")
	content(text)
	ok("", "verifyAll")
	ok("", "installed")
	os.WriteFile(file, []byte("edited"), 0o644)
	if err := do("", "verify", "P"); !errors.Is(err, errNotClean) {
		t.Fatal(err)
	}
	for _, answer := range []string{"c\n", "", "what?\n"} { // no clear answer = cancel
		if do(answer, "resetAll") == nil {
			t.Fatalf("answer %q should cancel", answer)
		}
		content("edited")
	}
	ok("s\n", "reset", "a.txt")
	content(text)
	if got, _ := filepath.Glob(filepath.Join(base, "stash", "*", "a.txt")); len(got) != 1 {
		t.Fatalf("stash: %v", got)
	}
	if do("", "clearStash") == nil {
		t.Fatal("clearStash must ask")
	}
	if got, _ := filepath.Glob(filepath.Join(base, "stash", "*", "a.txt")); len(got) != 1 {
		t.Fatal("the stash is gone without a yes")
	}
	ok("d\n", "clearStash")

	// Both ignored options work in the same commands, and nowhere else.
	for _, opt := range []string{"--ignored", "--with-downloaded-ignored"} {
		for _, c := range [][]string{{"verify", "P"}, {"verifyTree", "P"}, {"verifyAll"}, {"resetAll"}, {"top"}} {
			ok("", append(c, opt)...)
		}
		ok("y\n", "pop", opt)
		ok("", "download", "P")
		ok("", "delete", "P", opt)
		ok("", "download", "P")
		for _, c := range [][]string{{"download", "P"}, {"downloadTree", "P"}, {"update", "P"}, {"reset", "a.txt"}, {"clear"}, {"clearStash"}, {"installed"}} {
			if err := do("", append(c, opt)...); !errors.Is(err, errUsage) || !strings.Contains(err.Error(), ignoredOptions) {
				t.Errorf("%v %s: %v", c, opt, err)
			}
		}
	}
	ok("", "clearStash") // already empty
	ok("", "top")
	os.WriteFile(file, []byte("edited"), 0o644)
	if do("", "pop", "--yes") == nil || do("y\n", "pop") == nil { // --yes is not for lost files
		t.Fatal("pop must ask about the edited file")
	}
	content("edited")
	ok("a\n", "pop")
	content("")
	ok("", "download", "P")
	ok("", "pop", "--yes")
	content("")
	ok("", "download", "P")
	ok("", "resetAll", "--ignored")
	ok("", "clearStash", "--yes")
	if do("s\n", "clear") == nil { // nothing to stash, so only y confirms
		t.Fatal("clear needs a y")
	}
	ok("y\n", "clear")
	content("")
	for _, bad := range [][]string{{"nope"}, {"pop", "x"}, {"download"}, {"clear", "--force"}, {"pop", "--s3"},
		{"update", "P", "--ignored"}, {"resetAll", "--yes"}, {"resetAll", "--dirty=stash"}, {"top", "--ignored", "--with-downloaded-ignored"}} {
		if err := do("", bad...); !errors.Is(err, errUsage) {
			t.Errorf("%v: %v", bad, err)
		}
	}
}
