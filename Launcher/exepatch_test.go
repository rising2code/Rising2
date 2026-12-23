package main

import (
	"bytes"
	"crypto/sha3"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// fakeExes stands in for the game's exes, which are not in the repo: files with only the bytes
// that matter, at the real offsets, accepted as the originals during the test.
func fakeExes(t *testing.T) (files [][]byte) {
	old := exeTypes
	t.Cleanup(func() { exeTypes = old })
	exeTypes = nil
	for _, typ := range old {
		b := make([]byte, 0x600000)
		for _, sites := range typ.sites {
			for _, s := range sites {
				copy(b[s.at:], s.from)
			}
		}
		copy(b[0x100000:], authHTTPS+"gpcm.gamespy.com\x00http://gamespy.net/sake\x00")
		sum := sha3.Sum384(b)
		typ.hash = hex.EncodeToString(sum[:])
		exeTypes = append(exeTypes, typ)
		files = append(files, b)
	}
	return files
}

func TestExePatches(t *testing.T) {
	for i, src := range fakeExes(t) {
		typ := exeTypes[i]
		info, err := InspectExe(src)
		if err != nil || info.Type != typ.id || len(info.Patches) != len(typ.sites)+2 {
			t.Fatalf("%s: %+v %v", typ.id, info, err)
		}
		for id, sites := range typ.sites {
			out, err := PatchExe(src, ExeRequest{Patches: []string{id}})
			if err != nil {
				t.Fatal(err)
			}
			want := bytes.Clone(src)
			for _, s := range sites {
				if len(s.from) != len(s.to) {
					t.Errorf("%s %s: lengths differ at %#x", typ.id, id, s.at)
				}
				copy(want[s.at:], s.to)
			}
			if !bytes.Equal(out, want) || bytes.Equal(out, src) {
				t.Errorf("%s %s: wrong bytes", typ.id, id)
			}
		}
		out, err := PatchExe(src, ExeRequest{Patches: []string{"domain", "http"}, Domain: " Rising2.net"})
		text := "http://%s.auth.pubsvs.rising2.net/AuthService/AuthService.asmx\x00\x00gpcm.rising2.net\x00http://gamespy.net/sake\x00"
		if err != nil || len(out) != len(src) || !bytes.HasPrefix(out[0x100000:], []byte(text)) {
			t.Errorf("%s: wrong text %q %v", typ.id, out[0x100000:0x100090], err)
		}
	}
}

func TestExeRejects(t *testing.T) {
	src := fakeExes(t)[0]
	for _, d := range []string{"", "short.net", "toolong12.net", "rising2_net", "nodotsatall", "rising..net", ".ising2.net"} {
		if _, err := PatchExe(src, ExeRequest{Patches: []string{"domain"}, Domain: d}); AsMsg(err).Code != "err.exeDomain" {
			t.Errorf("domain %q: %v", d, err)
		}
	}
	patched, _ := PatchExe(src, ExeRequest{Patches: []string{"crc"}})
	for _, b := range [][]byte{nil, []byte("MZ"), patched, append(bytes.Clone(src), 0)} {
		if _, err := InspectExe(b); AsMsg(err).Code != "err.notOriginal" {
			t.Errorf("inspected a file that isn't an original: %v", err)
		}
		if _, err := PatchExe(b, ExeRequest{}); AsMsg(err).Code != "err.notOriginal" {
			t.Errorf("patched a file that isn't an original: %v", err)
		}
	}
}

func TestSaveExe(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "RisingEagle.exe.original")
	src := fakeExes(t)[0]
	os.WriteFile(exe, src, 0o644)
	for in, want := range map[string]string{
		exe: "RisingEagle_modded.exe", "A.EXE": "A_modded.exe", "my.game": "my.game_modded.exe", "x.exe_DUP00.exe": "x.exe_DUP00_modded.exe",
	} {
		if got := filepath.Base(ModdedName(in)); got != want {
			t.Errorf("ModdedName(%s) = %s", in, got)
		}
	}
	if _, err := SaveExe(ExeRequest{Exe: exe, Out: exe}); AsMsg(err).Code != "err.sameExe" {
		t.Errorf("saved over the source: %v", err)
	}
	if m, err := SaveExe(ExeRequest{Exe: exe, Out: ModdedName(exe), Patches: []string{"crc"}}); err != nil || m.Code != "patch.done" {
		t.Fatal(m, err)
	}
	if b, _ := os.ReadFile(exe); !bytes.Equal(b, src) {
		t.Error("the source changed")
	}
}

// With R2_EXES pointing to a folder that has the originals and the community's 2018 versions, this
// checks that the offsets are right and that our patches make exactly the 2018 files.
func TestRealExes(t *testing.T) {
	dir := os.Getenv("R2_EXES")
	if dir == "" {
		t.Skip("R2_EXES is not set")
	}
	for i, name := range []string{"RisingEagle.exe", "DedicatedServer.exe", "Official_DedicatedServer_131.exe"} {
		orig, err := os.ReadFile(filepath.Join(dir, name+".original"))
		if err != nil {
			t.Fatal(err)
		}
		v2018, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if info, err := InspectExe(orig); err != nil || info.Type != exeTypes[i].id {
			t.Fatalf("%s: %+v %v", name, info, err)
		}
		if _, err := InspectExe(v2018); err == nil {
			t.Errorf("%s: accepted the 2018 file", name)
		}
		for id, sites := range exeTypes[i].sites {
			for _, s := range sites {
				if !bytes.HasPrefix(orig[s.at:], []byte(s.from)) {
					t.Errorf("%s %s: unexpected bytes at %#x", name, id, s.at)
				}
			}
		}
		got, err := PatchExe(orig, ExeRequest{Patches: []string{"noupdate", "domain", "http", "nosign"}, Domain: "reagspy.com"})
		if err != nil || !bytes.Equal(got, v2018) {
			t.Errorf("%s: not the 2018 file (%v)", name, err)
		}
	}
}
