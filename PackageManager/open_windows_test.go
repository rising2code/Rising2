package r2pkg

import (
	"os"
	"os/exec"
	"testing"
)

// A file in use must stop the update before anything changes.
func TestFileInUse(t *testing.T) {
	e := newEnv(t)
	self, err := os.ReadFile(os.Args[0]) // any real exe
	e.must(err)
	e.publish("P", "1.0.0", "", files{"a.txt": "one", exe: string(self)})
	e.publish("P", "2.0.0", "", files{"a.txt": "two", exe: "MZ new"})
	e.must(e.m.Download(ctx, "P", pver("1.0.0"), Ask))
	want := files{"a.txt": "one", exe: string(self)}

	f, err := os.Open(e.m.onDisk("a.txt"))
	e.must(err)
	e.fails(e.m.Update(ctx, "P", Discard), "is the game running")
	f.Close()
	e.disk(want)

	cmd := exec.Command(e.m.onDisk(exe), "-test.run=^TestHelperWaits$")
	cmd.Env = append(os.Environ(), "R2PKG_HELPER=1")
	in, err := cmd.StdinPipe()
	e.must(err)
	e.must(cmd.Start())
	e.fails(e.m.Update(ctx, "P", Discard), "is the game running")
	in.Close()
	cmd.Wait()
	e.disk(want)
	e.must(e.m.Update(ctx, "P", Discard))
	e.disk(files{"a.txt": "two", exe: "MZ new"})
}

// TestHelperWaits plays the running game for TestFileInUse, until its input closes.
func TestHelperWaits(t *testing.T) {
	if os.Getenv("R2PKG_HELPER") == "1" {
		os.Stdin.Read(make([]byte, 1))
	}
}
