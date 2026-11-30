//go:build windows && amd64

package main

// The Windows window: our own Win32 window hosting a WebView2 with a transparent background, so a
// DWM backdrop (Mica or Acrylic) shows through the page. WebView2 is started
// straight from the Evergreen runtime's EmbeddedBrowserWebView.dll, which is what Microsoft's
// WebView2Loader.dll does, so no extra DLL ships with the app. Without the runtime, the app falls
// back to the browser app window (window.go).

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pRegisterClassEx      = user32.NewProc("RegisterClassExW")
	pCreateWindowEx       = user32.NewProc("CreateWindowExW")
	pDefWindowProc        = user32.NewProc("DefWindowProcW")
	pGetMessage           = user32.NewProc("GetMessageW")
	pTranslateMessage     = user32.NewProc("TranslateMessage")
	pDispatchMessage      = user32.NewProc("DispatchMessageW")
	pPostQuitMessage      = user32.NewProc("PostQuitMessage")
	pPostMessage          = user32.NewProc("PostMessageW")
	pShowWindow           = user32.NewProc("ShowWindow")
	pSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	pIsIconic             = user32.NewProc("IsIconic")
	pGetClientRect        = user32.NewProc("GetClientRect")
	pSetWindowPos         = user32.NewProc("SetWindowPos")
	pGetDpiForWindow      = user32.NewProc("GetDpiForWindow")
	pAdjustWindowRectDpi  = user32.NewProc("AdjustWindowRectExForDpi")
	pLoadCursor           = user32.NewProc("LoadCursorW")
	pLoadImage            = user32.NewProc("LoadImageW")
	pSendMessage          = user32.NewProc("SendMessageW")
	pGetCursorPos         = user32.NewProc("GetCursorPos")
	pMonitorFromPoint     = user32.NewProc("MonitorFromPoint")
	pGetMonitorInfo       = user32.NewProc("GetMonitorInfoW")
	pGetSystemMetricsDpi  = user32.NewProc("GetSystemMetricsForDpi")
	pSetWindowCompAttr    = user32.NewProc("SetWindowCompositionAttribute")
	pIsZoomed             = user32.NewProc("IsZoomed")
	pReleaseCapture       = user32.NewProc("ReleaseCapture")
	pGetWindowRect        = user32.NewProc("GetWindowRect")
	pDwmSetWindowAttr     = dwmapi.NewProc("DwmSetWindowAttribute")
	pDwmExtendFrame       = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
	pCoInitializeEx       = ole32.NewProc("CoInitializeEx")
	pGetModuleHandle      = kernel32.NewProc("GetModuleHandleW")
	pGetStockObject       = windows.NewLazySystemDLL("gdi32.dll").NewProc("GetStockObject")
	webviewCreateInternal *windows.LazyProc
)

const (
	wmDestroy       = 0x0002
	wmSize          = 0x0005
	wmActivate      = 0x0006
	wmClose         = 0x0010
	wmGetMinMaxInfo = 0x0024
	wmMove          = 0x0003
	wmSettingChange = 0x001A
	wmDPIChanged    = 0x02E0
	wmApp           = 0x8000
	wmAppLook       = wmApp + 1 // the appearance setting changed
	wmAppShow       = wmApp + 2 // another start of the app: bring this window forward
	wmAppMin        = wmApp + 3
	wmAppMax        = wmApp + 4 // maximise or restore
	wmAppClose      = wmApp + 5
	wmAppDrag       = wmApp + 6
	wmAppSizeTop    = wmApp + 7
	wmNCCalcSize    = 0x0083
)

type rect32 struct{ left, top, right, bottom int32 }
type point32 struct{ x, y int32 }
type msg32 struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point32
	private uint32
}
type wndClassEx struct {
	size       uint32
	style      uint32
	proc       uintptr
	clsExtra   int32
	wndExtra   int32
	inst       uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}
type monitorInfo struct {
	size    uint32
	monitor rect32
	work    rect32
	flags   uint32
}

// at turns an address that Windows handed us (not Go memory) into a pointer.
func at(addr uintptr) unsafe.Pointer { return unsafe.Add(unsafe.Pointer(nil), addr) }

// webviewDLL finds the installed Evergreen WebView2 runtime.
func webviewDLL() string {
	const guid = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	for _, k := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + guid},
		{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\` + guid},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + guid},
	} {
		key, err := registry.OpenKey(k.root, k.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		pv, _, e1 := key.GetStringValue("pv")
		loc, _, e2 := key.GetStringValue("location")
		key.Close()
		if e1 != nil || e2 != nil || pv == "" || pv == "0.0.0.0" {
			continue
		}
		dll := filepath.Join(loc, pv, "EBWebView", "x64", "EmbeddedBrowserWebView.dll")
		if _, err := os.Stat(dll); err == nil {
			return dll
		}
	}
	return ""
}

// ---- minimal COM: completion handlers implemented in Go ----

// handler is a COM object with IUnknown and one Invoke method. It lives in a global, so Go's
// (non-moving) collector keeps it while WebView2 holds the pointer.
type handler struct {
	vtbl *[4]uintptr
}

var (
	unknownQI = windows.NewCallback(func(this, iid, out uintptr) uintptr {
		*(*uintptr)(at(out)) = this
		return 0
	})
	unknownAddRef  = windows.NewCallback(func(this uintptr) uintptr { return 1 })
	unknownRelease = windows.NewCallback(func(this uintptr) uintptr { return 1 })
)

func newHandler(invoke func(this, hr, obj uintptr) uintptr) *handler {
	return &handler{vtbl: &[4]uintptr{unknownQI, unknownAddRef, unknownRelease, windows.NewCallback(invoke)}}
}

// comCall calls method idx of a COM interface pointer.
func comCall(obj uintptr, idx int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(at(obj))
	fn := *(*uintptr)(at(vtbl + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

// ---- the window ----

type nativeWin struct {
	hwnd       uintptr
	controller uintptr
	webview    uintptr
	url        string
	envDone    *handler
	ctlDone    *handler
}

var (
	nw       nativeWin
	nwMu     sync.Mutex
	nwHwnd   uintptr
	procPtr  = windows.NewCallback(wndProc)
	appIcons [2]uintptr
)

// nativeWindowSupported says whether the app can make its own window (WebView2 is installed).
func nativeWindowSupported() bool {
	return os.Getenv("UNIWAKE_BROWSER_WINDOW") == "" && webviewDLL() != ""
}

// postToWindow asks the window thread to do something; any goroutine can call it.
func postToWindow(msg uint32) {
	nwMu.Lock()
	h := nwHwnd
	nwMu.Unlock()
	if h != 0 {
		pPostMessage.Call(h, uintptr(msg), 0, 0)
	}
}

// runNativeWindow shows the window and runs its message loop until it closes.
func runNativeWindow(url string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED

	dll := webviewDLL()
	mod := windows.NewLazyDLL(dll)
	webviewCreateInternal = mod.NewProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err := webviewCreateInternal.Find(); err != nil {
		return err
	}
	// A transparent page background, so the window's backdrop shows through.
	os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "0")
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--disable-features=msSmartScreenProtection,Translate --disable-background-networking")

	inst, _, _ := pGetModuleHandle.Call(0)
	cls, _ := windows.UTF16PtrFromString("UniwakeWindow")
	cursor, _, _ := pLoadCursor.Call(0, 32512)
	appIcons = loadAppIcons(inst)
	// A black (alpha 0) background: where the frame is extended, DWM shows the backdrop through it.
	black, _, _ := pGetStockObject.Call(4) // BLACK_BRUSH
	wc := wndClassEx{proc: procPtr, inst: inst, cursor: cursor, className: cls, icon: appIcons[0], iconSm: appIcons[1], background: black}
	wc.size = uint32(unsafe.Sizeof(wc))
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))

	title, _ := windows.UTF16PtrFromString("Uniwake")
	// WS_OVERLAPPEDWINDOW without WS_SYSMENU: with it, DWM paints its own caption buttons into the
	// extended (Mica) frame, behind and offset from the page's, so each button showed twice. The
	// min/max box flags stay for the taskbar, Snap and Win+arrow keys.
	const wsOverlappedWindow = 0x00C70000
	const cwDefault = 0x80000000
	h, _, err := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), wsOverlappedWindow,
		cwDefault, cwDefault, 100, 100, 0, 0, inst, 0)
	if h == 0 {
		return err
	}
	nw = nativeWin{hwnd: h, url: url}
	nwMu.Lock()
	nwHwnd = h
	nwMu.Unlock()
	placeWindow(h)
	applyLook(h)
	pShowWindow.Call(h, 5) // SW_SHOW
	pSetForegroundWindow.Call(h)

	// WebView2: environment, then a controller in our window, then the page.
	nw.ctlDone = newHandler(func(this, hr, controller uintptr) uintptr {
		if hr != 0 || controller == 0 {
			return 0
		}
		comCall(controller, 1) // AddRef: we keep it
		nw.controller = controller
		// A fully transparent page background (ICoreWebView2Controller2.put_DefaultBackgroundColor,
		// whose COREWEBVIEW2_COLOR {A,R,G,B} goes by value as 4 bytes), so the backdrop shows.
		iid := windows.GUID{Data1: 0xC979903E, Data2: 0xD4CA, Data3: 0x4228, Data4: [8]byte{0x92, 0xEB, 0x47, 0xEE, 0x3F, 0xA9, 0x6E, 0xAB}}
		var ctl2 uintptr
		if comCall(controller, 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&ctl2))) == 0 && ctl2 != 0 {
			comCall(ctl2, 27, 0)
			comCall(ctl2, 2) // Release
		}
		var wv uintptr
		comCall(controller, 25, uintptr(unsafe.Pointer(&wv))) // get_CoreWebView2
		nw.webview = wv
		var settings uintptr
		comCall(wv, 3, uintptr(unsafe.Pointer(&settings))) // get_Settings
		if settings != 0 {
			comCall(settings, 10, 0) // put_IsStatusBarEnabled(false)
			comCall(settings, 12, 0) // put_AreDevToolsEnabled(false)
			comCall(settings, 14, 0) // put_AreDefaultContextMenusEnabled(false)
			comCall(settings, 18, 0) // put_IsZoomControlEnabled(false)
		}
		resizeWebView()
		comCall(controller, 4, 1) // put_IsVisible(true)
		tellPagePosition()
		u, _ := windows.UTF16PtrFromString(nw.url)
		comCall(wv, 5, uintptr(unsafe.Pointer(u))) // Navigate
		comCall(controller, 12, 0)                 // MoveFocus(programmatic)
		return 0
	})
	nw.envDone = newHandler(func(this, hr, env uintptr) uintptr {
		if hr != 0 || env == 0 {
			return 0
		}
		comCall(env, 3, nw.hwnd, uintptr(unsafe.Pointer(nw.ctlDone))) // CreateCoreWebView2Controller
		return 0
	})
	data, _ := windows.UTF16PtrFromString(filepath.Join(cacheDir(), "webview"))
	r, _, _ := webviewCreateInternal.Call(1, 0, uintptr(unsafe.Pointer(data)), 0, uintptr(unsafe.Pointer(nw.envDone)))
	if r != 0 {
		return syscall.Errno(r)
	}

	var m msg32
	for {
		ret, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	nwMu.Lock()
	nwHwnd = 0
	nwMu.Unlock()
	return nil
}

func loadAppIcons(inst uintptr) [2]uintptr {
	var out [2]uintptr
	name, _ := windows.UTF16PtrFromString("APP")
	for i, sz := range []uintptr{32, 16} {
		const imageIcon, lrDefaultColor = 1, 0
		h, _, _ := pLoadImage.Call(inst, uintptr(unsafe.Pointer(name)), imageIcon, sz, sz, lrDefaultColor)
		if h == 0 {
			h, _, _ = pLoadImage.Call(inst, 1, imageIcon, sz, sz, lrDefaultColor)
		}
		out[i] = h
	}
	return out
}

// placeWindow sizes the window for its DPI (winW × winH dips of page) and centres it on the
// monitor under the pointer.
func placeWindow(h uintptr) {
	var pt point32
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	mon, _, _ := pMonitorFromPoint.Call(uintptr(uint32(pt.x))|uintptr(uint32(pt.y))<<32, 2)
	mi := monitorInfo{}
	mi.size = uint32(unsafe.Sizeof(mi))
	pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	dpi, _, _ := pGetDpiForWindow.Call(h)
	if dpi == 0 {
		dpi = 96
	}
	r := rect32{0, 0, int32(winW * int(dpi) / 96), int32(winH * int(dpi) / 96)}
	pAdjustWindowRectDpi.Call(uintptr(unsafe.Pointer(&r)), 0x00C70000, 0, 0, dpi)
	w, hh := r.right-r.left, r.bottom-r.top
	workH := mi.work.bottom - mi.work.top
	if hh > workH-20 {
		hh = workH - 20
	}
	x := mi.work.left + (mi.work.right-mi.work.left-w)/2
	y := mi.work.top + (workH-hh)/2
	pSetWindowPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(hh), 0x0004) // SWP_NOZORDER
}

func resizeWebView() {
	if nw.controller == 0 {
		return
	}
	var r rect32
	pGetClientRect.Call(nw.hwnd, uintptr(unsafe.Pointer(&r)))
	comCall(nw.controller, 6, uintptr(unsafe.Pointer(&r))) // put_Bounds (a RECT goes by reference on x64)
}

// applyLook sets the title bar's theme and the window's backdrop from the settings.
func applyLook(h uintptr) {
	c := loadConfig()
	dark := int32(0)
	if effectiveDark(c.Theme) {
		dark = 1
	}
	const dwmaDarkMode, dwmaBackdrop, dwmaCorner = 20, 38, 33
	pDwmSetWindowAttr.Call(h, dwmaDarkMode, uintptr(unsafe.Pointer(&dark)), 4)
	corner := int32(2) // round
	pDwmSetWindowAttr.Call(h, dwmaCorner, uintptr(unsafe.Pointer(&corner)), 4)

	type accentPolicy struct{ state, flags, color, anim uint32 }
	type compData struct {
		attrib uint32
		data   uintptr
		size   uintptr
	}
	setAccent := func(state, flags, color uint32) {
		ap := accentPolicy{state: state, flags: flags, color: color}
		cd := compData{attrib: 19, data: uintptr(unsafe.Pointer(&ap)), size: unsafe.Sizeof(ap)} // WCA_ACCENT_POLICY
		pSetWindowCompAttr.Call(h, uintptr(unsafe.Pointer(&cd)))
	}
	setBackdrop := func(v int32) { pDwmSetWindowAttr.Call(h, dwmaBackdrop, uintptr(unsafe.Pointer(&v)), 4) }
	extend := func(m int32) {
		margins := [4]int32{m, m, m, m}
		pDwmExtendFrame.Call(h, uintptr(unsafe.Pointer(&margins)))
	}
	// Always clear what the other choices set first: an accent left on blocks the system backdrop.
	setAccent(0, 0, 0)
	switch c.Backdrop {
	case "", "mica", "aero": // "aero" was an earlier option: it shows as Mica now
		extend(-1)
		setBackdrop(2) // DWMSBT_MAINWINDOW
	case "acrylic":
		extend(-1)
		setBackdrop(3) // DWMSBT_TRANSIENTWINDOW
	default: // "none": an ordinary solid window; the page paints its own background
		setBackdrop(1)
		extend(0)
	}
	// Windows redraws the caption in the new colours only when the frame changes.
	pSetWindowPos.Call(h, 0, 0, 0, 0, 0, 0x0001|0x0002|0x0004|0x0010|0x0020)
}

func wndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	switch message {
	case wmNCCalcSize:
		// The page runs up into the title bar (its own caption and buttons), so the backdrop and the
		// page's tint cover the whole window. Keep Windows' side and bottom borders for resizing; when
		// maximised, keep the top border off-screen as Windows does.
		if wParam == 0 {
			break
		}
		r := (*rect32)(at(lParam))
		top := r.top
		pDefWindowProc.Call(hwnd, message, wParam, lParam)
		r.top = top
		if z, _, _ := pIsZoomed.Call(hwnd); z != 0 {
			dpi, _, _ := pGetDpiForWindow.Call(hwnd)
			fy, _, _ := pGetSystemMetricsDpi.Call(33, dpi)  // SM_CYFRAME
			pad, _, _ := pGetSystemMetricsDpi.Call(92, dpi) // SM_CXPADDEDBORDER
			r.top += int32(fy + pad)
		}
		return 0
	case wmSize:
		resizeWebView()
		tellPagePosition()
		return 0
	case wmMove:
		if nw.controller != 0 {
			comCall(nw.controller, 23) // NotifyParentWindowPositionChanged
		}
		tellPagePosition()
	case wmActivate:
		// WA_ACTIVE only (Alt+Tab, taskbar). On WA_CLICKACTIVE the click itself focuses the page; moving
		// focus as well would swallow that first click.
		if wParam&0xFFFF == 1 && nw.controller != 0 {
			comCall(nw.controller, 12, 0) // MoveFocus: keyboard goes to the page
		}
	case wmGetMinMaxInfo:
		dpi, _, _ := pGetDpiForWindow.Call(hwnd)
		if dpi == 0 {
			dpi = 96
		}
		mm := (*[5]point32)(at(lParam))
		mm[3] = point32{int32(380 * dpi / 96), int32(420 * dpi / 96)} // ptMinTrackSize
		return 0
	case wmDPIChanged:
		sug := (*rect32)(at(lParam))
		pSetWindowPos.Call(hwnd, 0, uintptr(sug.left), uintptr(sug.top), uintptr(sug.right-sug.left), uintptr(sug.bottom-sug.top), 0x0004|0x0010)
		return 0
	case wmSettingChange:
		applyLook(hwnd) // Windows' light/dark setting may have changed
	case wmAppLook:
		applyLook(hwnd)
		return 0
	case wmAppMin:
		pShowWindow.Call(hwnd, 6) // SW_MINIMIZE
		return 0
	case wmAppMax:
		if z, _, _ := pIsZoomed.Call(hwnd); z != 0 {
			pShowWindow.Call(hwnd, 9) // SW_RESTORE
		} else {
			pShowWindow.Call(hwnd, 3) // SW_MAXIMIZE
		}
		return 0
	case wmAppClose:
		pPostMessage.Call(hwnd, wmClose, 0, 0)
		return 0
	case wmAppDrag, wmAppSizeTop:
		// The page asks to move (or size) the window while its mouse button is down: hand the drag
		// to Windows, as a press on the caption (or top border) would.
		hit := uintptr(2) // HTCAPTION
		if message == wmAppSizeTop {
			hit = 12 // HTTOP
		}
		var pt point32
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		pReleaseCapture.Call()
		pSendMessage.Call(hwnd, 0x00A1, hit, uintptr(uint16(pt.x))|uintptr(uint16(pt.y))<<16) // WM_NCLBUTTONDOWN
		return 0
	case wmAppShow:
		if r, _, _ := pIsIconic.Call(hwnd); r != 0 {
			pShowWindow.Call(hwnd, 9) // SW_RESTORE
		}
		pSetForegroundWindow.Call(hwnd)
		return 0
	case wmClose:
		if nw.controller != 0 {
			comCall(nw.controller, 24) // Close
			nw.controller = 0
		}
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

// effectiveDark resolves the theme setting ("", "system", "light", "dark") to dark or not.
func effectiveDark(theme string) bool {
	switch theme {
	case "dark":
		return true
	case "light":
		return false
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && v == 0
}

func notifyLookChanged() { postToWindow(wmAppLook) }

// windowOp carries out a caption button or drag from the page.
func windowOp(op string) bool {
	m := map[string]uint32{"min": wmAppMin, "max": wmAppMax, "close": wmAppClose, "drag": wmAppDrag, "size-top": wmAppSizeTop}[op]
	if m == 0 {
		return false
	}
	postToWindow(m)
	return true
}

var scriptDone = newHandler(func(this, hr, result uintptr) uintptr { return 0 })

// tellPagePosition tells the page whether the window is maximised (for the caption button's icon).
func tellPagePosition() {
	if nw.webview == 0 {
		return
	}
	var r rect32
	pGetWindowRect.Call(nw.hwnd, uintptr(unsafe.Pointer(&r)))
	z, _, _ := pIsZoomed.Call(nw.hwnd)
	js := fmt.Sprintf("window.__wnd&&__wnd(%d,%d,%t)", r.left, r.top, z != 0)
	p, _ := windows.UTF16PtrFromString(js)
	comCall(nw.webview, 29, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(scriptDone))) // ExecuteScript
}
func showExistingWindow() { postToWindow(wmAppShow) }
