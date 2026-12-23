package main

// Serves the UI from inside the exe: WebView2 asks us before it fetches anything from
// uiHost, and we answer with asset(). This has no size limit, unlike SetHtml (2 MB).
// Raw COM calls, like filedrop_windows.go (slots from WebView2.h).

import (
	"runtime"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

var procSHCreateMemStream = windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHCreateMemStream")

// serveUI must run before the first Navigate.
func serveUI(w webview2.WebView, settings *Settings) bool {
	chromium, core := webviewCore(w)
	if core == nil {
		return false
	}
	defer comRelease(core)
	env := unsafe.Pointer(chromium.Environment())

	chromium.WebResourceRequestedCallback = func(req *edge.ICoreWebView2WebResourceRequest, args *edge.ICoreWebView2WebResourceRequestedEventArgs) {
		defer comRelease(unsafe.Pointer(req))
		var p *uint16
		if comCall(unsafe.Pointer(req), 3, ptr(&p)) != 0 || p == nil { // get_Uri
			return
		}
		uri := windows.UTF16PtrToString(p)
		windows.CoTaskMemFree(unsafe.Pointer(p))

		status, reason := uintptr(200), "OK"
		body, mime, ok := asset(uri, settings.Values)
		if !ok { // answer anyway, or WebView2 would look for a real server
			status, reason, body, mime = 404, "Not Found", []byte("not found"), "text/plain"
		}
		var stream uintptr // stays 0 for an empty file
		if len(body) > 0 {
			stream, _, _ = procSHCreateMemStream.Call(uintptr(unsafe.Pointer(&body[0])), uintptr(len(body))) // copies body
			if stream == 0 {
				return
			}
			defer comRelease(*(*unsafe.Pointer)(unsafe.Pointer(&stream)))
		}
		// no-store: a newer exe must never show files cached from an older one.
		headers, _ := windows.UTF16PtrFromString("Content-Type: " + mime + "\r\nCache-Control: no-store\r\nContent-Security-Policy: " + uiPolicy)
		reasonPtr, _ := windows.UTF16PtrFromString(reason)
		var resp unsafe.Pointer
		hr := comCall(env, 4, stream, status, ptr(reasonPtr), ptr(headers), ptr(&resp)) // CreateWebResourceResponse
		runtime.KeepAlive(reasonPtr)
		runtime.KeepAlive(headers)
		if hr != 0 || resp == nil {
			return
		}
		defer comRelease(resp)
		comCall(unsafe.Pointer(args), 5, uintptr(resp)) // put_Response
	}
	filter, _ := windows.UTF16PtrFromString(uiHost + "*")
	hr := comCall(core, 57, ptr(filter), edge.COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL) // AddWebResourceRequestedFilter
	runtime.KeepAlive(filter)
	return hr == 0
}
