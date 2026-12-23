package main

// The few raw Win32 calls the launcher needs. Nothing else lives here.

import (
	"path/filepath"
	"runtime"
	"strconv"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")

	procShowWindow           = user32.NewProc("ShowWindow")
	procReleaseCapture       = user32.NewProc("ReleaseCapture")
	procPostMessage          = user32.NewProc("PostMessageW")
	procMessageBox           = user32.NewProc("MessageBoxW")
	procSetWindowLongPtr     = user32.NewProc("SetWindowLongPtrW")
	procSetWindowPos         = user32.NewProc("SetWindowPos")
	procSetWindowRgn         = user32.NewProc("SetWindowRgn")
	procCallWindowProc       = user32.NewProc("CallWindowProcW")
	procGetDpiForWindow      = user32.NewProc("GetDpiForWindow") // Win10 1607+
	procGetWindowRect        = user32.NewProc("GetWindowRect")
	procMonitorFromRect      = user32.NewProc("MonitorFromRect")
	procSystemParametersInfo = user32.NewProc("SystemParametersInfoW")
	procCreateRectRgn        = gdi32.NewProc("CreateRectRgn")
	procCreateRoundRectRgn   = gdi32.NewProc("CreateRoundRectRgn")
	procCombineRgn           = gdi32.NewProc("CombineRgn")
	procDeleteObject         = gdi32.NewProc("DeleteObject")
	procShellExecuteEx       = shell32.NewProc("ShellExecuteExW")
	procGetOpenFileName      = comdlg32.NewProc("GetOpenFileNameW")
	procGetSaveFileName      = comdlg32.NewProc("GetSaveFileNameW")
)

const (
	swMinimize      = 6
	wmNCLButtonDown = 0xA1
	mbYesNo         = 0x4
	mbIconError     = 0x10
	idYes           = 6
)

func u16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

func messageBox(text, title string, flags uintptr) int {
	r, _, _ := procMessageBox.Call(0, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(title))), flags)
	return int(r)
}

func openURL(u string) {
	_ = windows.ShellExecute(0, u16("open"), u16(u), nil, nil, windows.SW_SHOWNORMAL)
}

func windowDPI(hwnd uintptr) uintptr {
	if procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(hwnd); d != 0 {
			return d
		}
	}
	return 96
}

var (
	origWndProc uintptr
	cornerR     uintptr
	onMoved     func() // the user finished moving or resizing the window
)

type rect struct{ L, T, R, B int32 }

func windowRect(hwnd uintptr) (r rect) {
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r
}

// makeFrameless drops the native title bar (the HTML draws its own XP one) but keeps a
// resizable frame, puts the window where it was last time and rounds the top corners like
// XP Luna. Moves and resizes are saved; saveFailed hears about it if that doesn't work.
func makeFrameless(hwnd uintptr, settings *Settings, saveFailed func(error)) {
	const (
		wsPopup, wsVisible, wsClipChildren = 0x80000000, 0x10000000, 0x02000000
		wsSysMenu, wsMinimizeBox           = 0x00080000, 0x00020000
		wsThickFrame                       = 0x00040000 // lets Windows resize it
		gwlStyle, gwlpWndProc              = -16, -4
	)
	style, wndProc := gwlStyle, gwlpWndProc
	origWndProc, _, _ = procSetWindowLongPtr.Call(hwnd, uintptr(wndProc), windows.NewCallback(framelessProc))
	procSetWindowLongPtr.Call(hwnd, uintptr(style), wsPopup|wsVisible|wsClipChildren|wsSysMenu|wsMinimizeBox|wsThickFrame)

	placeWindow(hwnd, settings)
	last := windowRect(hwnd)
	onMoved = func() {
		r := windowRect(hwnd)
		if r == last { // only a click on the title bar
			return
		}
		last = r
		dpi := int32(windowDPI(hwnd))
		num := func(n int32) string { return strconv.Itoa(int(n)) }
		err := settings.Update(map[string]string{
			"window_x": num(r.L), "window_y": num(r.T), // screen pixels
			"window_w": num((r.R - r.L) * 96 / dpi), "window_h": num((r.B - r.T) * 96 / dpi), // 96-DPI pixels
		})
		if err != nil {
			saveFailed(err)
		}
	}
}

// placeWindow restores the saved position and size. Without them, or if that spot is no
// longer on any screen (monitor unplugged), the window is centered on the main screen.
func placeWindow(hwnd uintptr, settings *Settings) {
	const noSize, noZOrder, frameChanged, showWindow = 0x1, 0x4, 0x20, 0x40
	w, h := winW, winH
	if sw, ok := settings.Int("window_w"); ok {
		w = max(minW, sw)
	}
	if sh, ok := settings.Int("window_h"); ok {
		h = max(minH, sh)
	}
	x, okX := settings.Int("window_x")
	y, okY := settings.Int("window_y")
	restore := okX && okY && titleOnScreen(x, y, w)
	if restore {
		// Go to the right monitor first: its DPI decides the size.
		procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), 0, 0, noSize|noZOrder)
	}
	dpi := int(windowDPI(hwnd))
	cornerR = uintptr(16 * dpi / 96)
	w, h = w*dpi/96, h*dpi/96
	if !restore {
		var work rect
		procSystemParametersInfo.Call(0x30 /*SPI_GETWORKAREA*/, 0, uintptr(unsafe.Pointer(&work)), 0)
		workW, workH := int(work.R-work.L), int(work.B-work.T)
		w, h = min(w, workW), min(h, workH)
		x, y = int(work.L)+(workW-w)/2, int(work.T)+(workH-h)/2
	}
	procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), noZOrder|frameChanged|showWindow)
}

// titleOnScreen tells if enough of the title bar would be on some monitor to grab it.
func titleOnScreen(x, y, w int) bool {
	r := rect{int32(x + 100), int32(y + 10), int32(x + w - 100), int32(y + 20)}
	mon, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), 0 /*MONITOR_DEFAULTTONULL*/)
	return mon != 0
}

// framelessProc sits in front of go-webview2's window procedure.
func framelessProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case 0x0083: // WM_NCCALCSIZE: no frame area, the page fills the whole window
		if wp != 0 {
			return 0
		}
	case 0x0005: // WM_SIZE: re-cut the rounded corners for the new size
		setRoundedRegion(hwnd, lp&0xFFFF, (lp>>16)&0xFFFF)
	case 0x0232: // WM_EXITSIZEMOVE
		onMoved()
	}
	r, _, _ := procCallWindowProc.Call(origWndProc, hwnd, msg, wp, lp)
	return r
}

func setRoundedRegion(hwnd, w, h uintptr) {
	if w == 0 || h == 0 {
		return
	}
	rgn, _, _ := procCreateRoundRectRgn.Call(0, 0, w+1, h+1, cornerR, cornerR)
	bottom, _, _ := procCreateRectRgn.Call(0, h/2, w, h)
	procCombineRgn.Call(rgn, rgn, bottom, 2 /*RGN_OR*/)
	procDeleteObject.Call(bottom)
	procSetWindowRgn.Call(hwnd, rgn, 1) // the window now owns rgn
}

type shellExecuteInfo struct {
	cbSize        uint32
	fMask         uint32
	hwnd          uintptr
	verb          *uint16
	file          *uint16
	params        *uint16
	dir           *uint16
	show          int32
	instApp       uintptr
	idList        uintptr
	class         *uint16
	keyClass      uintptr
	hotKey        uint32
	iconOrMonitor uintptr
	process       windows.Handle
}

// runAsAdmin starts exe elevated (UAC prompt), waits, and returns its exit code.
// A declined prompt returns windows.ERROR_CANCELLED.
func runAsAdmin(exe, params string) (uint32, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	defer windows.CoUninitialize()

	info := shellExecuteInfo{
		fMask:  0x40 | 0x100, // NOCLOSEPROCESS | NOASYNC
		verb:   u16("runas"),
		file:   u16(exe),
		params: u16(params),
		dir:    u16(filepath.Dir(exe)),
		show:   0, // SW_HIDE
	}
	info.cbSize = uint32(unsafe.Sizeof(info))
	if r, _, err := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		return 0, err
	}
	defer windows.CloseHandle(info.process)
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	err := windows.GetExitCodeProcess(info.process, &code)
	return code, err
}

type openFileName struct {
	structSize    uint32
	owner         uintptr
	instance      uintptr
	filter        *uint16
	customFilter  *uint16
	maxCustFilter uint32
	filterIndex   uint32
	file          *uint16
	maxFile       uint32
	fileTitle     *uint16
	maxFileTitle  uint32
	initialDir    *uint16
	title         *uint16
	flags         uint32
	fileOffset    uint16
	fileExtension uint16
	defExt        *uint16
	custData      uintptr
	hook          uintptr
	templateName  *uint16
	reserved      uintptr
	reserved2     uint32
	flagsEx       uint32
}

// exeDialog shows the classic "Open" or "Save As" dialog for an exe. "" = cancelled.
func exeDialog(owner uintptr, current, title string, save bool) string {
	filter := utf16.Encode([]rune("Programs\x00*.exe;*.exe.*\x00All files\x00*.*\x00\x00"))
	proc, flags := procGetOpenFileName, uint32(0x1000) // FILEMUSTEXIST
	if save {
		proc, flags = procGetSaveFileName, 0x2|0x4 // OVERWRITEPROMPT|HIDEREADONLY
	}
	buf := make([]uint16, 1024)
	copy(buf[:len(buf)-1], utf16.Encode([]rune(current)))

	ofn := openFileName{
		owner:   owner,
		filter:  &filter[0],
		file:    &buf[0],
		maxFile: uint32(len(buf)),
		title:   u16(title),
		flags:   flags | 0x800 | 0x8 | 0x80000, // PATHMUSTEXIST|NOCHANGEDIR|EXPLORER
		defExt:  u16("exe"),
	}
	if current != "" {
		ofn.initialDir = u16(filepath.Dir(current))
	}
	ofn.structSize = uint32(unsafe.Sizeof(ofn))
	if r, _, _ := proc.Call(uintptr(unsafe.Pointer(&ofn))); r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}
