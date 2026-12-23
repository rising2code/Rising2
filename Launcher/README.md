# Rising2 Launcher

Pre-launcher for **Rising Eagle PC (2008)**, run by the Rising2 fan community.
It replaces [REExtraUtils](https://github.com/yonixw/REExtraUtils) and keeps all of its tools:

1. **Hosts / Redirect**: points the old GameSpy domains to this PC or to the fan server. Writes the same
   `# RisingEagle Game` marker as REExtraUtils, so redirects made by the old tool get cleaned up too.
2. **Duplicate client**: copies `RisingEagle.exe` to `_DUPNN.exe` with its own `.lNN` / `storage.dNN`.
3. **EXE Patch**: saves a patched copy (`X_modded.exe`) of the client, the unofficial server or the official server.
   Works only on the three original files, recognized by their SHA3-384. [What each patch does and why](docs/exe-patches.md).
4. **Undocumented info**: exe arguments, F11/server admin commands, Tcl console notes. The notes are the
   original RTF files in `data/info/`: edit them in WordPad, and colors, bold and highlights show in the launcher.
5. **Suggested links**: fetches `links.txt` from the latest REExtraUtils release, and falls back to a built-in copy.

![Rising2 Launcher: Hosts / Redirect page](screenshot.png)

Windows 10/11 only (it uses the WebView2 runtime that ships with Windows).
On Windows 7/8.1 it shows a "not supported" message and exits.

## How it is built

| Part | Where |
|---|---|
| Window, JS↔Go bridge, UAC helper | `main_windows.go` |
| Raw Win32 calls (frameless window, UAC, file dialog) | `win32_windows.go` |
| The actual work (hosts, duplicates, links), no Windows calls | `actions.go` + `actions_test.go` |
| EXE patches (hashes, offsets), no Windows calls | `exepatch.go` + `exepatch_test.go` |
| Saved settings (YAML file next to the exe) | `settings.go` + `settings_test.go` |
| UI (XP look, Matrix title bar, ripples) | `ui/`, one folder per app in `ui/apps/` |
| Serving the UI from inside the exe | `assets.go` + `assets_test.go`, `serve_windows.go` |
| Texts and default domain list | `data/` |
| Exe icon + manifest | `winres/` |

**Settings** (language, text size, last page, server IP, domains, game path, window position and
size) are saved in `r2_saved_settings.yaml` next to the exe. Delete the file to reset. If it can't be read, the launcher says so in
the Terminal app and leaves it alone.

**Admin rights:** the launcher runs as a normal user. If Windows refuses a write (the hosts file, or a game
folder under Program Files), it re-runs itself as admin for that one action (`--elevated <job.json>`). That
shows a single UAC prompt, and the temp job files are deleted afterwards.

## Build

Needs only Docker:

```powershell
.\build.ps1
```

This runs the tests and writes `dist/Rising2_Launcher.exe` (~10 MB, no installer, no runtime to ship).

**Version:** Go has no version file (like `package.json`), so `build.ps1` takes the version from git
(`git describe`) and stamps it into the exe: the short commit hash (`ef7cbc3`), `v0.2.0` when the commit has a
tag (`git tag v0.2.0`), or `v0.2.0-3-gef7cbc3` for 3 commits after it. `+dirty` is added if the repo had
uncommitted changes. A plain `docker build --output dist .` also works, but the app then shows `dev`.

## Working on the UI

The UI is a normal website inside the exe. The window opens `http://rising2.localhost/ui/index.html`, and the
launcher answers every request to that address from its own files. No port is opened and there is no size limit.
Anything you put in `ui/` is built in, and pages load it by its relative path.

**No CDN:** pages can't load anything from the internet, not even fonts or `fetch()`. The launcher blocks it
(`uiPolicy` in `assets.go`), and the build fails if a page points to a file outside the exe. For online data, such as
server status, add a method in Go and call it from the page. The fonts are ones that come with Windows.

**Adding an app:** create `ui/apps/<name>/index.html` (copy one of the samples) and add a line to `APPS` in
`ui/app.js` (its icon goes in `ui/icons/`). The page opens in an iframe the first time its icon is clicked. Language, text size, ripples and
`data-url` links work inside it, and `parent.launcher` gives it `call` (Go), `log`, `run`, `t`, `store` and
`addStrings`.

**Linking apps:** any element with `data-app="app-servers"` opens that app. To open something inside it, add
`data-msg='{...}'` (JSON), or call `parent.launcher.open("app-servers", {...})`. The other app gets the message in
its own `function onOpen(msg)`. See the button in `ui/apps/packages/`, which adds a row in `ui/apps/servers/`.

To preview in a browser, run `python -m http.server` in this folder and open `http://localhost:8000/ui/`. Without
the Go side, `app.js` uses a small mock backend, so pages and animations can be tweaked in a browser.
Run the exe with `--debug` to get DevTools (F12) inside the real window.

## Updating the links

Publish a plain-text `links.txt` (not RTF) on the latest REExtraUtils release. A line starting with `#` is a
heading, and URLs become clickable. `data/links.txt` is the offline copy built into the exe.
