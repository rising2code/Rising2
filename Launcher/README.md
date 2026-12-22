# Rising2 Launcher

Pre-launcher for **Rising Eagle PC (2008)**, run by the Rising2 fan community.
It replaces [REExtraUtils](https://github.com/yonixw/REExtraUtils) and keeps all of its tools:

1. **Hosts / Redirect**: points the old GameSpy domains to this PC or to the fan server. Writes the same
   `# RisingEagle Game` marker as REExtraUtils, so redirects made by the old tool get cleaned up too.
2. **Duplicate client**: copies `RisingEagle.exe` to `_DUPNN.exe` with its own `.lNN` / `storage.dNN`.
3. **Undocumented info**: exe arguments, F11/server admin commands, Tcl console notes. The notes are the
   original RTF files in `data/info/`: edit them in WordPad, and colors, bold and highlights show in the launcher.
4. **Suggested links**: fetches `links.txt` from the latest REExtraUtils release, and falls back to a built-in copy.

![Rising2 Launcher: Hosts / Redirect page](screenshot.png)

Windows 10/11 only (it uses the WebView2 runtime that ships with Windows).
On Windows 7/8.1 it shows a "not supported" message and exits.

## How it is built

| Part | Where |
|---|---|
| Window, JS↔Go bridge, UAC helper | `main_windows.go` |
| Raw Win32 calls (frameless window, UAC, file dialog) | `win32_windows.go` |
| The actual work (hosts, duplicates, links), no Windows calls | `actions.go` + `actions_test.go` |
| UI (XP look, Matrix title bar, ripples) | `ui/` |
| Texts and default domain list | `data/` |
| Exe icon + manifest | `winres/` |

**Admin rights:** the launcher runs as a normal user. If Windows refuses a write (the hosts file, or a game
folder under Program Files), it re-runs itself as admin for that one action (`--elevated <job.json>`). That
shows a single UAC prompt, and the temp job files are deleted afterwards.

## Build

Needs only Docker:

```powershell
.\build.ps1
```

This runs the tests and writes `dist/Rising2_Launcher.exe` (~7 MB, no installer, no runtime to ship).

**Version:** Go has no version file (like `package.json`), so `build.ps1` takes the version from git
(`git describe`) and stamps it into the exe: the short commit hash (`ef7cbc3`), `v0.2.0` when the commit has a
tag (`git tag v0.2.0`), or `v0.2.0-3-gef7cbc3` for 3 commits after it. `+dirty` is added if the repo had
uncommitted changes. A plain `docker build --output dist .` also works, but the app then shows `dev`.

## Working on the UI

Open `ui/index.html` through any local web server (for example `python -m http.server` inside `ui/`). Without
the Go side, `app.js` uses a small mock backend, so pages and animations can be tweaked in a browser.
Run the exe with `--debug` to get DevTools (F12) inside the real window.

## Updating the links

Publish a plain-text `links.txt` (not RTF) on the latest REExtraUtils release. A line starting with `#` is a
heading, and URLs become clickable. `data/links.txt` is the offline copy built into the exe.
