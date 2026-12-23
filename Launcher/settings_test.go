package main

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), SettingsFile)
	s := LoadSettings(path)
	if s.Err != nil || len(s.Values) != 0 {
		t.Fatalf("missing file should mean defaults: %v %v", s.Values, s.Err)
	}
	want := map[string]string{
		"lang": "he", "zoom": "1.1", "ip": "", "exe": `C:\משחקים\Rising Eagle\RisingEagle.exe`,
		"domains": "gpcm.reagspy.com\n# note: x\n\ngpsp.reagspy.com\n",
	}
	if err := s.Update(want); err != nil {
		t.Fatal(err)
	}
	// The window and the page save separately, without dropping each other's keys.
	want["window_x"] = "-1080"
	if err := s.Update(map[string]string{"window_x": "-1080"}); err != nil {
		t.Fatal(err)
	}
	if n, ok := s.Int("window_x"); n != -1080 || !ok {
		t.Fatal(n, ok)
	}
	if _, ok := s.Int("window_y"); ok {
		t.Fatal("missing number reported as ok")
	}
	if got := LoadSettings(path); got.Err != nil || !maps.Equal(got.Values, want) {
		t.Fatalf("got %q (%v)\nwant %q", got.Values, got.Err, want)
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Fatalf("temp file left behind: %v", files)
	}
}

func TestSettingsHandEdited(t *testing.T) {
	path := filepath.Join(t.TempDir(), SettingsFile)
	os.WriteFile(path, []byte("zoom: 1.25\r\nlang: en\r\n"), 0o644)
	if s := LoadSettings(path); s.Err != nil || s.Values["zoom"] != "1.25" || s.Values["lang"] != "en" {
		t.Fatalf("%v %v", s.Values, s.Err)
	}

	// A broken file is reported and never overwritten.
	broken := "lang: [en\n"
	os.WriteFile(path, []byte(broken), 0o644)
	s := LoadSettings(path)
	if s.Err == nil || s.Values == nil {
		t.Fatal("broken file not reported")
	}
	if s.Update(map[string]string{"lang": "he"}) == nil {
		t.Fatal("saved over a broken file")
	}
	if b, _ := os.ReadFile(path); string(b) != broken {
		t.Fatalf("file changed: %q", b)
	}
}
