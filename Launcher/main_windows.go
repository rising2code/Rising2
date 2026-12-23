package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

const (
	appTitle      = "Rising2 Launcher"
	winW, winH    = 912, 648 // in 96-DPI pixels
	minW, minH    = 720, 470
	webview2Page  = "https://developer.microsoft.com/microsoft-edge/webview2/"
	createNoWindw = 0x08000000
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--elevated" {
		os.Exit(elevatedChild(os.Args[2]))
	}

	if v, _ := webviewloader.GetInstalledVersion(); v == "" {
		unsupported()
		return
	}

	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Rising2_Launcher", "WebView2")
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     hasArg("--debug"),
		AutoFocus: true,
		DataPath:  dataDir,
		WindowOptions: webview2.WindowOptions{
			Title: appTitle, Width: winW, Height: winH, IconId: 1, Center: true,
		},
	})
	if w == nil {
		unsupported()
		return
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	dpi := windowDPI(hwnd)
	w.SetSize(int(minW*dpi/96), int(minH*dpi/96), webview2.HintMin) // before makeFrameless: it touches the style
	exe, _ := os.Executable()
	settings := LoadSettings(filepath.Join(filepath.Dir(exe), SettingsFile))
	makeFrameless(hwnd, settings, func(err error) {
		b, _ := json.Marshal(AsMsg(err))
		w.Dispatch(func() { w.Eval("window.__settingsFailed && window.__settingsFailed(" + string(b) + ")") })
	})
	bindBridge(w, hwnd, settings)
	enableFileDrop(w) // best effort: without it, typing or Browse… still work
	if !serveUI(w, settings) {
		unsupported()
		return
	}
	w.Navigate(uiHost + "ui/index.html")
	w.Run()
}

func hasArg(a string) bool {
	for _, x := range os.Args[1:] {
		if x == a {
			return true
		}
	}
	return false
}

func unsupported() {
	msg := "Rising2 Launcher can't start.\n\n" +
		"It needs the Microsoft Edge WebView2 Runtime, which is built into Windows 10 and 11.\n\n" +
		"Windows 7 / 8.1 are NOT supported. The last WebView2 Runtime for them was version 109 (early 2023). " +
		"If you install it yourself the launcher may work, but that is untested and at your own risk.\n\n" +
		"Open the WebView2 download page?"
	if messageBox(msg, appTitle, mbYesNo|mbIconError) == idYes {
		openURL(webview2Page)
	}
}

// ---------- JS bridge ----------
//
// go-webview2 runs bound functions on the UI thread, so a slow action (download, UAC
// prompt) would freeze the window. JS calls __rpc(id, method, args); window ops run
// right away, everything else in a goroutine that answers via window.__rpcDone.

type handler func(args json.RawMessage) (any, error)

// Hit-test codes the page may send with win.drag: caption (move) or an edge (resize).
var dragCodes = map[string]uintptr{
	"move": 2, "l": 10, "r": 11, "t": 12, "tl": 13, "tr": 14, "b": 15, "bl": 16, "br": 17,
}

func bindBridge(w webview2.WebView, hwnd uintptr, settings *Settings) {
	// The page covers the whole window, so it tells us when the mouse goes down on the
	// title bar or an edge, and Windows takes over the move/resize from there.
	winOps := map[string]func(json.RawMessage){
		"win.minimize": func(json.RawMessage) { procShowWindow.Call(hwnd, swMinimize) },
		"win.close":    func(json.RawMessage) { w.Terminate() },
		"win.drag": func(args json.RawMessage) {
			var where string
			_ = json.Unmarshal(args, &where)
			if code, ok := dragCodes[where]; ok {
				procReleaseCapture.Call()
				procPostMessage.Call(hwnd, wmNCLButtonDown, code, 0)
			}
		},
	}
	h := handlers(w, hwnd, settings)

	w.Bind("__rpc", func(id int, method string, args json.RawMessage) {
		if op, ok := winOps[method]; ok {
			op(args)
			return
		}
		answer := func() {
			var res any
			var err error
			if f, ok := h[method]; ok {
				res, err = f(args)
			} else {
				err = M("err.system", "detail", "unknown method "+method)
			}
			payload := map[string]any{"ok": err == nil, "value": res}
			if err != nil {
				payload["value"] = AsMsg(err)
			}
			b, _ := json.Marshal(payload)
			w.Dispatch(func() { w.Eval(fmt.Sprintf("window.__rpcDone(%d,%s)", id, b)) })
		}
		// Settings are saved right here, in order, so a save sent just before win.close is not lost.
		if method == "settings.save" {
			answer()
			return
		}
		go answer()
	})
}

func handlers(w webview2.WebView, hwnd uintptr, settings *Settings) map[string]handler {
	hostsPath := filepath.Join(os.Getenv("SystemRoot"), "System32", "drivers", "etc", "hosts")

	dialog := func(current, title string, save bool) string {
		done := make(chan string, 1)
		w.Dispatch(func() { done <- exeDialog(hwnd, current, title, save) }) // dialogs belong on the UI thread
		return <-done
	}

	return map[string]handler{
		"app.boot": func(json.RawMessage) (any, error) {
			info := map[string]string{}
			entries, _ := assets.ReadDir("data/info")
			for _, e := range entries {
				b, _ := assets.ReadFile("data/info/" + e.Name())
				info[e.Name()] = string(b)
			}
			domains, _ := assets.ReadFile("data/hosts-domains.txt")
			ver, _ := webviewloader.GetInstalledVersion()
			var settingsErr any
			if settings.Err != nil {
				settingsErr = AsMsg(settings.Err)
			}
			return map[string]any{
				"version": Version, "elevated": windows.GetCurrentProcessToken().IsElevated(),
				"hostsPath": hostsPath, "domains": strings.Fields(string(domains)),
				"info": info, "webview": ver, "settingsErr": settingsErr,
			}, nil
		},

		"settings.save": func(args json.RawMessage) (any, error) {
			var changes map[string]string
			if err := json.Unmarshal(args, &changes); err != nil {
				return nil, err
			}
			return nil, settings.Update(changes)
		},

		"hosts.status": func(json.RawMessage) (any, error) {
			b, err := os.ReadFile(hostsPath)
			if err != nil {
				return nil, err
			}
			return OurHostsLines(string(b)), nil
		},

		"hosts.apply": func(args json.RawMessage) (any, error) {
			var req HostsRequest
			if err := json.Unmarshal(args, &req); err != nil {
				return nil, err
			}
			req.Path = hostsPath
			msg, err := privileged("hosts", req, func() (Msg, error) { return ApplyHosts(req) })
			if err == nil {
				flushDNS()
			}
			return msg, err
		},

		"dup.create": func(args json.RawMessage) (any, error) {
			var req DupRequest
			if err := json.Unmarshal(args, &req); err != nil {
				return nil, err
			}
			var err error
			if req.Exe, err = typedExe(req.Exe); err != nil {
				return nil, err
			}
			return privileged("dup", req, func() (Msg, error) { return CreateDups(req) })
		},

		"exe.pick": func(args json.RawMessage) (any, error) {
			var current string
			_ = json.Unmarshal(args, &current)
			return dialog(current, "Choose an exe of the game", false), nil
		},

		"exe.inspect": func(args json.RawMessage) (any, error) {
			var path string
			_ = json.Unmarshal(args, &path)
			path, err := typedExe(path)
			if err != nil {
				return nil, err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			info, err := InspectExe(b)
			info.Path = path
			return info, err
		},

		// Asks where to save, then writes the patched copy. A cancelled dialog answers null.
		"exe.save": func(args json.RawMessage) (any, error) {
			var req ExeRequest
			if err := json.Unmarshal(args, &req); err != nil {
				return nil, err
			}
			req.Out = dialog(ModdedName(req.Exe), "Save the patched exe as", true)
			if req.Out == "" {
				return nil, nil
			}
			return privileged("exe", req, func() (Msg, error) { return SaveExe(req) })
		},

		"links.fetch": func(json.RawMessage) (any, error) {
			text, err := FetchLinks(context.Background())
			if err != nil {
				b, _ := assets.ReadFile("data/links.txt")
				return map[string]any{"text": string(b), "online": false, "error": err.Error()}, nil
			}
			return map[string]any{"text": text, "online": true}, nil
		},

		"open.url": func(args json.RawMessage) (any, error) {
			var u string
			_ = json.Unmarshal(args, &u)
			if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
				return nil, M("err.system", "detail", "only web links can be opened")
			}
			openURL(u)
			return nil, nil
		},
	}
}

// typedExe cleans a path the user typed or pasted (quotes, spaces) and follows a shortcut.
func typedExe(path string) (string, error) {
	path = strings.Trim(strings.TrimSpace(path), `"`)
	if !IsLnk(path) {
		return path, nil
	}
	target, err := ResolveLnk(path)
	if err != nil {
		return "", M("err.lnk", "name", filepath.Base(path))
	}
	return target, nil
}

func flushDNS() {
	cmd := exec.Command("ipconfig", "/flushdns")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindw}
	_ = cmd.Run()
}

// ---------- Elevation ----------
//
// Try the action as the normal user first. Only if Windows says "access denied" do we
// re-run this exe as admin (one UAC prompt) for that single action.

type elevatedJob struct {
	Kind  string          `json:"kind"`
	Req   json.RawMessage `json:"req"`
	Msg   *Msg            `json:"msg,omitempty"`
	Error *Msg            `json:"error,omitempty"`
}

func privileged(kind string, req any, direct func() (Msg, error)) (Msg, error) {
	msg, err := direct()
	if err == nil || !errors.Is(err, fs.ErrPermission) || windows.GetCurrentProcessToken().IsElevated() {
		return msg, err
	}

	raw, _ := json.Marshal(req)
	job, _ := json.Marshal(elevatedJob{Kind: kind, Req: raw})
	f, err := os.CreateTemp("", "rising2-job-*.json")
	if err != nil {
		return Msg{}, err
	}
	jobPath := f.Name()
	defer os.Remove(jobPath)
	defer os.Remove(jobPath + ".out")
	f.Write(job)
	f.Close()

	exe, _ := os.Executable()
	code, err := runAsAdmin(exe, `--elevated "`+jobPath+`"`)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return Msg{}, M("err.uacDeclined")
	}
	if err != nil {
		return Msg{}, err
	}
	var out elevatedJob
	b, rerr := os.ReadFile(jobPath + ".out")
	if rerr != nil || json.Unmarshal(b, &out) != nil || (out.Msg == nil && out.Error == nil) {
		return Msg{}, M("err.helper", "code", code)
	}
	if out.Error != nil {
		return Msg{}, *out.Error
	}
	return *out.Msg, nil
}

func elevatedChild(jobPath string) int {
	var job elevatedJob
	b, err := os.ReadFile(jobPath)
	if err == nil {
		err = json.Unmarshal(b, &job)
	}
	if err == nil {
		switch job.Kind {
		case "hosts":
			var r HostsRequest
			if err = json.Unmarshal(job.Req, &r); err == nil {
				var m Msg
				m, err = ApplyHosts(r)
				job.Msg = &m
			}
		case "dup":
			var r DupRequest
			if err = json.Unmarshal(job.Req, &r); err == nil {
				var m Msg
				m, err = CreateDups(r)
				job.Msg = &m
			}
		case "exe":
			var r ExeRequest
			if err = json.Unmarshal(job.Req, &r); err == nil {
				var m Msg
				m, err = SaveExe(r)
				job.Msg = &m
			}
		default:
			err = fmt.Errorf("unknown job %q", job.Kind)
		}
	}
	if err != nil {
		m := AsMsg(err)
		job.Msg, job.Error = nil, &m
	}
	job.Req = nil
	out, _ := json.Marshal(job)
	if os.WriteFile(jobPath+".out", out, 0o644) != nil || err != nil {
		return 1
	}
	return 0
}
