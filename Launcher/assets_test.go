package main

import (
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"strings"
	"testing"
)

func TestAsset(t *testing.T) {
	for uri, mime := range map[string]string{
		"ui/index.html": "text/html; charset=utf-8", "ui/app.js?v=1": "text/javascript; charset=utf-8",
		"ui/bg001.png": "image/png", "winres/icon.ico": "image/x-icon",
	} {
		if b, m, ok := asset(uiHost+uri, nil); !ok || len(b) == 0 || m != mime {
			t.Errorf("%s: ok=%v, %d bytes, %q", uri, ok, len(b), m)
		}
	}
	for _, uri := range []string{"", "ui", "ui/nope.js", "main_windows.go", "ui/../go.mod"} {
		if _, _, ok := asset(uiHost+uri, nil); ok {
			t.Errorf("%q should not be found", uri)
		}
	}
	b, _, _ := asset(uiHost+"ui/settings.js", map[string]string{"exe": `C:\a "b"`})
	if got := string(b); got != `window.__settings = {"exe":"C:\\a \"b\""};` {
		t.Error(got)
	}
}

// Every file the UI mentions must be in the exe, never on another site (uiPolicy blocks those):
// a missing one only shows up as a blank spot.
func TestUILinks(t *testing.T) {
	refs := map[string]*regexp.Regexp{
		".html": regexp.MustCompile(`(?:src|href)="([^"#]+)"`),
		".css":  regexp.MustCompile(`(?:url\(|@import )["']?([^"')]+)`),
		".js":   regexp.MustCompile(`"((?:apps|icons)/[^"]+)"`), // APPS in app.js
	}
	n := 0
	fs.WalkDir(assets, "ui", func(p string, _ fs.DirEntry, _ error) error {
		re := refs[path.Ext(p)]
		if re == nil {
			return nil
		}
		src, _ := assets.ReadFile(p)
		base, _ := url.Parse(uiHost + p)
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			u, err := base.Parse(m[1])
			if err != nil || !strings.HasPrefix(u.String(), uiHost) {
				t.Errorf("%s: %q is outside the exe", p, m[1])
				continue
			}
			n++
			if _, _, ok := asset(u.String(), nil); !ok {
				t.Errorf("%s: %q is not in the exe", p, m[1])
			}
		}
		return nil
	})
	if n < 8 {
		t.Errorf("only %d links found, the patterns no longer match", n)
	}
}
