package main

import (
	"embed"
	"encoding/json"
	"net/url"
	"path"
	"strings"
)

// The page and everything it loads come from inside the exe. The UI lives at a private
// address, and serve_windows.go answers every request to it with asset(). Nothing
// listens on a port. URLs match the folders here: uiHost + "ui/style.css" is ui/style.css.
//
// Everything in ui/ goes into the exe, so a new file there needs no change here.
//
//go:embed ui data winres/icon.ico
var assets embed.FS

// .localhost names never leave this computer.
const uiHost = "http://rising2.localhost/"

// Sent with every page: it may only load what is inside the exe, so the launcher never depends on
// a CDN or any other site. Anything that needs the internet (links, server status) goes through Go.
const uiPolicy = "default-src 'self' 'unsafe-inline'"

// Not taken from the system: on Windows that is the registry, which other programs change.
var mimeTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".json": "application/json", ".txt": "text/plain; charset=utf-8",
	".png": "image/png", ".jpg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".svg": "image/svg+xml", ".ico": "image/x-icon", ".woff2": "font/woff2",
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": "audio/ogg", ".mp4": "video/mp4", ".webm": "video/webm",
}

// asset finds what a URL of the UI points to. ui/settings.js is not a file: it hands the
// saved settings to the page, which needs them before the first paint.
func asset(uri string, settings map[string]string) (body []byte, mime string, ok bool) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, "", false
	}
	name := strings.TrimPrefix(u.Path, "/")
	mime = mimeTypes[strings.ToLower(path.Ext(name))]
	if mime == "" {
		mime = "application/octet-stream"
	}
	if name == "ui/settings.js" {
		saved, _ := json.Marshal(settings)
		return []byte("window.__settings = " + string(saved) + ";"), mime, true
	}
	body, err = assets.ReadFile(name)
	return body, mime, err == nil
}
