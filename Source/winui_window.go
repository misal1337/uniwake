//go:build windows && amd64

package main

// The Windows window: a native Win32 window drawn by the app itself (winui_*.go), over a DWM
// backdrop (Mica, Acrylic or Solid). The title bar is ours too: the caption buttons are drawn by
// the app but reported to Windows as caption buttons (so Snap layouts show on Maximise), and the
// rest of the bar and the header drag the window, as a normal caption does.

import (
	"os"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pRegisterClassEx     = user32.NewProc("RegisterClassExW")
	pCreateWindowEx      = user32.NewProc("CreateWindowExW")
	pDefWindowProc       = user32.NewProc("DefWindowProcW")
	pGetMessage          = user32.NewProc("GetMessageW")
	pTranslateMessage    = user32.NewProc("TranslateMessage")
	pDispatchMessage     = user32.NewProc("DispatchMessageW")
	pPostQuitMessage     = user32.NewProc("PostQuitMessage")
	pPostMessage         = user32.NewProc("PostMessageW")
	pShowWindow          = user32.NewProc("ShowWindow")
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	pIsIconic            = user32.NewProc("IsIconic")
	pIsZoomed            = user32.NewProc("IsZoomed")
	pGetClientRect       = user32.NewProc("GetClientRect")
	pSetWindowPos        = user32.NewProc("SetWindowPos")
	pGetDpiForWindow     = user32.NewProc("GetDpiForWindow")
	pAdjustWindowRectDpi = user32.NewProc("AdjustWindowRectExForDpi")
	pLoadCursor          = user32.NewProc("LoadCursorW")
	pSetCursor           = user32.NewProc("SetCursor")
	pLoadImage           = user32.NewProc("LoadImageW")
	pGetCursorPos        = user32.NewProc("GetCursorPos")
	pScreenToClient      = user32.NewProc("ScreenToClient")
	pMonitorFromPoint    = user32.NewProc("MonitorFromPoint")
	pGetMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	pGetSystemMetricsDpi = user32.NewProc("GetSystemMetricsForDpi")
	pSetWindowCompAttr   = user32.NewProc("SetWindowCompositionAttribute")
	pInvalidateRect      = user32.NewProc("InvalidateRect")
	pBeginPaint          = user32.NewProc("BeginPaint")
	pEndPaint            = user32.NewProc("EndPaint")
	pSetTimer            = user32.NewProc("SetTimer")
	pKillTimer           = user32.NewProc("KillTimer")
	pSetCapture          = user32.NewProc("SetCapture")
	pReleaseCapture      = user32.NewProc("ReleaseCapture")
	pTrackMouseEvent     = user32.NewProc("TrackMouseEvent")
	pGetKeyState         = user32.NewProc("GetKeyState")
	pOpenClipboard       = user32.NewProc("OpenClipboard")
	pCloseClipboard      = user32.NewProc("CloseClipboard")
	pEmptyClipboard      = user32.NewProc("EmptyClipboard")
	pGetClipboardData    = user32.NewProc("GetClipboardData")
	pSetClipboardData    = user32.NewProc("SetClipboardData")
	pDwmSetWindowAttr    = dwmapi.NewProc("DwmSetWindowAttribute")
	pDwmExtendFrame      = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
	pCoInitializeEx      = ole32.NewProc("CoInitializeEx")
	pGetModuleHandle     = kernel32.NewProc("GetModuleHandleW")
	pGlobalAlloc         = kernel32.NewProc("GlobalAlloc")
	pGlobalLock          = kernel32.NewProc("GlobalLock")
	pGlobalUnlock        = kernel32.NewProc("GlobalUnlock")
	pGetStockObject      = gdi32.NewProc("GetStockObject")
)

const (
	wmDestroy        = 0x0002
	wmSize           = 0x0005
	wmActivate       = 0x0006
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmEraseBkgnd     = 0x0014
	wmSettingChange  = 0x001A
	wmSetCursor      = 0x0020
	wmGetMinMaxInfo  = 0x0024
	wmNCCalcSize     = 0x0083
	wmNCHitTest      = 0x0084
	wmNCMouseMove    = 0x00A0
	wmNCLButtonDown  = 0x00A1
	wmNCLButtonUp    = 0x00A2
	wmNCLButtonDbl   = 0x00A3
	wmKeyDown        = 0x0100
	wmChar           = 0x0102
	wmSysKeyDown     = 0x0104
	wmTimer          = 0x0113
	wmMouseMove      = 0x0200
	wmLButtonDown    = 0x0201
	wmLButtonUp      = 0x0202
	wmLButtonDbl     = 0x0203
	wmMouseWheel     = 0x020A
	wmCaptureChanged = 0x0215
	wmNCMouseLeave   = 0x02A2
	wmMouseLeave     = 0x02A3
	wmDPIChanged     = 0x02E0
	wmApp            = 0x8000
	wmAppRun         = wmApp + 1 // run queued work on the window thread (uiDo)
	wmAppShow        = wmApp + 2 // another start of the app: bring this window forward
	wmAppLook        = wmApp + 3 // the appearance setting changed
	wmAppReady       = wmApp + 4 // the first frame is drawn: show the window (it starts cloaked)

	htClient    = 1
	htCaption   = 2
	htMinButton = 8
	htMaxButton = 9
	htTop       = 12
	htTopLeft   = 13
	htTopRight  = 14
	htClose     = 20

	// WS_OVERLAPPEDWINDOW without WS_SYSMENU: with it, DWM paints its own caption buttons into the
	// extended frame behind ours. The min/max box flags stay for the taskbar, Snap and Win+arrows.
	wsWindow = 0x00C70000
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
type paintStruct struct {
	hdc         uintptr
	erase       int32
	paint       rect32
	restore     int32
	incUpdate   int32
	rgbReserved [32]byte
}
type trackMouse struct {
	size  uint32
	flags uint32
	hwnd  uintptr
	hover uint32
}

// at turns an address that Windows handed us (not Go memory) into a pointer.
func at(addr uintptr) unsafe.Pointer { return unsafe.Add(unsafe.Pointer(nil), addr) }

var (
	winMu   sync.Mutex
	winHwnd uintptr
	procPtr = windows.NewCallback(wndProc)

	runMu    sync.Mutex
	runQueue []func()
)

// nativeWindowSupported: the app's own window works on every Windows 10/11 (Direct2D and
// DirectWrite are part of Windows). UNIWAKE_BROWSER_WINDOW forces the browser window instead.
func nativeWindowSupported() bool { return os.Getenv("UNIWAKE_BROWSER_WINDOW") == "" }

func postToWindow(msg uint32) {
	winMu.Lock()
	h := winHwnd
	winMu.Unlock()
	if h != 0 {
		pPostMessage.Call(h, uintptr(msg), 0, 0)
	}
}

// uiDo runs f on the window thread (from any goroutine).
func uiDo(f func()) {
	runMu.Lock()
	runQueue = append(runQueue, f)
	runMu.Unlock()
	postToWindow(wmAppRun)
}

func notifyLookChanged()  { postToWindow(wmAppLook) }
func showExistingWindow() { postToWindow(wmAppShow) }

// windowOp is used by the core (the update installer closes the window).
func windowOp(op string) bool {
	switch op {
	case "close":
		postToWindow(wmClose)
	case "min", "max":
		uiDo(func() {
			if op == "min" {
				pShowWindow.Call(u.hwnd, 6)
			} else {
				u.toggleMax()
			}
		})
	default:
		return false
	}
	return true
}

// runNativeWindow shows the window and runs its message loop until it closes.
func runNativeWindow(s *server) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED

	u = newUI(s)
	if !u.g.init() {
		return windows.ERROR_NOT_SUPPORTED
	}
	u.loadState()

	inst, _, _ := pGetModuleHandle.Call(0)
	cls, _ := windows.UTF16PtrFromString("UniwakeWindow")
	u.cursors[0], _, _ = pLoadCursor.Call(0, 32512) // arrow
	u.cursors[1], _, _ = pLoadCursor.Call(0, 32513) // I-beam
	icons := loadAppIcons(inst)
	black, _, _ := pGetStockObject.Call(4) // BLACK_BRUSH: alpha 0 where the frame is extended
	wc := wndClassEx{style: 0x0008, proc: procPtr, inst: inst, cursor: u.cursors[0], className: cls, icon: icons[0], iconSm: icons[1], background: black}
	wc.size = uint32(unsafe.Sizeof(wc))
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))

	title, _ := windows.UTF16PtrFromString("Uniwake")
	const cwDefault = 0x80000000
	h, _, err := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), wsWindow,
		cwDefault, cwDefault, 100, 100, 0, 0, inst, 0)
	if h == 0 {
		return err
	}
	u.hwnd = h
	winMu.Lock()
	winHwnd = h
	winMu.Unlock()
	u.updateDPI()
	placeWindow(h)
	applyLook(h)
	// Cloaked until the first frame is on screen, so the backdrop never shows bare.
	setCloak(h, true)
	pShowWindow.Call(h, 5) // SW_SHOW
	pSetForegroundWindow.Call(h)
	pSetTimer.Call(h, timerState, 1000, 0)
	u.start()

	var m msg32
	for {
		ret, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	winMu.Lock()
	winHwnd = 0
	winMu.Unlock()
	return nil
}

func loadAppIcons(inst uintptr) [2]uintptr {
	var out [2]uintptr
	name, _ := windows.UTF16PtrFromString("APP")
	for i, sz := range []uintptr{32, 16} {
		const imageIcon = 1
		h, _, _ := pLoadImage.Call(inst, uintptr(unsafe.Pointer(name)), imageIcon, sz, sz, 0)
		if h == 0 {
			h, _, _ = pLoadImage.Call(inst, 1, imageIcon, sz, sz, 0)
		}
		out[i] = h
	}
	return out
}

// placeWindow sizes the window for its DPI and centres it on the monitor under the pointer.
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
	pAdjustWindowRectDpi.Call(uintptr(unsafe.Pointer(&r)), wsWindow, 0, 0, dpi)
	w, hh := r.right-r.left, r.bottom-r.top
	workH := mi.work.bottom - mi.work.top
	if hh > workH-20 {
		hh = workH - 20
	}
	x := mi.work.left + (mi.work.right-mi.work.left-w)/2
	y := mi.work.top + (workH-hh)/2
	pSetWindowPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(hh), 0x0004) // SWP_NOZORDER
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

// backdropOf is the backdrop to use: the saved choice, Acrylic by default.
func backdropOf(c Config) string {
	switch c.Backdrop {
	case "mica", "aero": // "aero" was an earlier option
		return "mica"
	case "none":
		return "none"
	}
	return "acrylic"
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
	ap := accentPolicy{} // clear any accent an earlier version set: it blocks the system backdrop
	cd := compData{attrib: 19, data: uintptr(unsafe.Pointer(&ap)), size: unsafe.Sizeof(ap)}
	pSetWindowCompAttr.Call(h, uintptr(unsafe.Pointer(&cd)))
	setBackdrop := func(v int32) { pDwmSetWindowAttr.Call(h, dwmaBackdrop, uintptr(unsafe.Pointer(&v)), 4) }
	extend := func(m int32) {
		margins := [4]int32{m, m, m, m}
		pDwmExtendFrame.Call(h, uintptr(unsafe.Pointer(&margins)))
	}
	switch backdropOf(c) {
	case "mica":
		extend(-1)
		setBackdrop(2) // DWMSBT_MAINWINDOW
	case "acrylic":
		extend(-1)
		setBackdrop(3) // DWMSBT_TRANSIENTWINDOW
	default:
		setBackdrop(1)
		extend(-1) // the page is opaque anyway; keeping the frame extended keeps the caption seamless
	}
	pSetWindowPos.Call(h, 0, 0, 0, 0, 0, 0x0001|0x0002|0x0004|0x0010|0x0020) // redraw the frame
}

// setCloak hides or shows the window through DWM without unmapping it (it keeps its taskbar
// button and focus).
func setCloak(hwnd uintptr, on bool) {
	const dwmaCloak = 13
	v := int32(0)
	if on {
		v = 1
	}
	pDwmSetWindowAttr.Call(hwnd, dwmaCloak, uintptr(unsafe.Pointer(&v)), 4)
	u.cloaked = on
}

func lParamXY(l uintptr) (int32, int32) { return int32(int16(l)), int32(int16(l >> 16)) }

func wndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	if u == nil || u.hwnd == 0 {
		r, _, _ := pDefWindowProc.Call(hwnd, message, wParam, lParam)
		return r
	}
	if u.menu != nil { // the … menu closes when the window moves, sizes or loses the focus
		switch message {
		case wmNCLButtonDown, wmNCLButtonDbl, wmEnterSizeMove, wmMove, wmSize, wmDPIChanged, wmMouseWheel, wmClose:
			u.closeMenu()
		case wmActivate:
			if wParam&0xFFFF == 0 {
				u.closeMenu()
			}
		}
	}
	switch message {
	case wmNCCalcSize:
		// The client area runs up into the title bar (the app draws it); Windows keeps the side
		// and bottom borders for resizing. Maximised, the top border stays off-screen.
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
	case wmNCHitTest:
		r, _, _ := pDefWindowProc.Call(hwnd, message, wParam, lParam)
		if r != htClient {
			return r
		}
		p := point32{}
		p.x, p.y = lParamXY(lParam)
		pScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&p)))
		return uintptr(u.hitTestNC(float32(p.x), float32(p.y)))
	case wmNCMouseMove:
		if c := int(wParam); c != u.ncHover {
			u.ncHover = c
			if !u.ncTracking {
				tm := trackMouse{flags: 0x2 | 0x10, hwnd: hwnd} // TME_LEAVE | TME_NONCLIENT
				tm.size = uint32(unsafe.Sizeof(tm))
				pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tm)))
				u.ncTracking = true
			}
			u.setHover("")
			u.invalidate()
		}
		if c := int(wParam); c == htMinButton || c == htMaxButton || c == htClose {
			return 0
		}
	case wmNCMouseLeave:
		u.ncTracking = false
		if u.ncHover != 0 || u.ncPressed != 0 {
			u.ncHover, u.ncPressed = 0, 0
			u.invalidate()
		}
	case wmNCLButtonDown, wmNCLButtonDbl:
		if c := int(wParam); c == htMinButton || c == htMaxButton || c == htClose {
			u.ncPressed = c
			u.invalidate()
			return 0
		}
	case wmNCLButtonUp:
		if c := int(wParam); c == htMinButton || c == htMaxButton || c == htClose {
			pressed := u.ncPressed
			u.ncPressed = 0
			u.invalidate()
			if pressed == c {
				switch c {
				case htMinButton:
					pShowWindow.Call(hwnd, 6)
				case htMaxButton:
					u.toggleMax()
				case htClose:
					pPostMessage.Call(hwnd, wmClose, 0, 0)
				}
			}
			return 0
		}
	case wmSetCursor:
		if lParam&0xFFFF == htClient {
			pSetCursor.Call(u.cursors[u.cursor])
			return 1
		}
	case wmMouseMove:
		x, y := lParamXY(lParam)
		u.mouseMove(float32(x), float32(y), wParam)
		if !u.tracking {
			tm := trackMouse{flags: 0x2, hwnd: hwnd} // TME_LEAVE
			tm.size = uint32(unsafe.Sizeof(tm))
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tm)))
			u.tracking = true
		}
		if u.ncHover != 0 {
			u.ncHover = 0
			u.invalidate()
		}
		return 0
	case wmMouseLeave:
		u.tracking = false
		u.mouseLeave()
		return 0
	case wmLButtonDown, wmLButtonDbl:
		x, y := lParamXY(lParam)
		pSetCapture.Call(hwnd)
		u.mouseDown(float32(x), float32(y), message == wmLButtonDbl)
		return 0
	case wmLButtonUp:
		x, y := lParamXY(lParam)
		pReleaseCapture.Call()
		u.mouseUp(float32(x), float32(y))
		return 0
	case wmCaptureChanged:
		u.dragging = ""
	case wmMouseWheel:
		p := point32{}
		p.x, p.y = lParamXY(lParam)
		pScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&p)))
		u.wheel(float32(p.x), float32(p.y), float32(int16(wParam>>16)))
		return 0
	case wmKeyDown, wmSysKeyDown:
		if u.keyDown(int(wParam)) {
			return 0
		}
	case wmChar:
		u.char(rune(wParam))
		return 0
	case wmTimer:
		u.timer(wParam)
		return 0
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		u.paint(hdc)
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		// shown once a frame at its fitted size is drawn
		if u.cloaked && !u.readyPosted && u.fitted && !u.fitPending {
			u.readyPosted = true
			pPostMessage.Call(hwnd, wmAppReady, 0, 0)
		}
		return 0
	case wmSize:
		var r rect32
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		u.g.resize(int(r.right), int(r.bottom))
		u.invalidate()
		return 0
	case wmGetMinMaxInfo:
		dpi, _, _ := pGetDpiForWindow.Call(hwnd)
		if dpi == 0 {
			dpi = 96
		}
		mmi := (*[10]int32)(at(lParam)) // ptMinTrackSize is at index 6, 7
		mmi[6] = int32(380 * int(dpi) / 96)
		mmi[7] = int32(200 * int(dpi) / 96)
		return 0
	case wmSizing:
		u.limitSizing(wParam, (*rect32)(at(lParam)))
		return 1
	case wmEnterSizeMove:
		u.sizing = true
	case wmExitSizeMove:
		u.endSizing()
	case wmMove:
		u.moveFlyouts()
	case wmAppFlyouts:
		u.syncFlyouts()
		return 0
	case wmAppFit:
		u.fitWindow()
		return 0
	case wmDPIChanged:
		u.updateDPI()
		sug := (*rect32)(at(lParam))
		pSetWindowPos.Call(hwnd, 0, uintptr(sug.left), uintptr(sug.top), uintptr(sug.right-sug.left), uintptr(sug.bottom-sug.top), 0x0004|0x0010)
		return 0
	case wmSettingChange:
		applyLook(hwnd) // Windows' light/dark setting or accent may have changed
		u.invalidate()
	case wmActivate:
		u.active = wParam&0xFFFF != 0
		u.invalidate()
	case wmAppRun:
		runMu.Lock()
		q := runQueue
		runQueue = nil
		runMu.Unlock()
		for _, f := range q {
			f()
		}
		u.invalidate()
		return 0
	case wmAppLook:
		applyLook(hwnd)
		u.loadState()
		u.invalidate()
		return 0
	case wmAppShow:
		if r, _, _ := pIsIconic.Call(hwnd); r != 0 {
			pShowWindow.Call(hwnd, 9) // SW_RESTORE
		}
		pSetForegroundWindow.Call(hwnd)
		return 0
	case wmAppReady:
		if u.cloaked {
			setCloak(hwnd, false)
			pSetForegroundWindow.Call(hwnd)
		}
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

// ---- clipboard ----

func clipboardSet(s string) {
	if r, _, _ := pOpenClipboard.Call(u.hwnd); r == 0 {
		return
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	w, _ := windows.UTF16FromString(s)
	h, _, _ := pGlobalAlloc.Call(2, uintptr(len(w)*2)) // GMEM_MOVEABLE
	if h == 0 {
		return
	}
	p, _, _ := pGlobalLock.Call(h)
	copy(unsafe.Slice((*uint16)(at(p)), len(w)), w)
	pGlobalUnlock.Call(h)
	pSetClipboardData.Call(13, h) // CF_UNICODETEXT
}

func clipboardGet() string {
	if r, _, _ := pOpenClipboard.Call(u.hwnd); r == 0 {
		return ""
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipboardData.Call(13)
	if h == 0 {
		return ""
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		return ""
	}
	defer pGlobalUnlock.Call(h)
	return windows.UTF16PtrToString((*uint16)(at(p)))
}

func keyHeld(vk int) bool {
	r, _, _ := pGetKeyState.Call(uintptr(vk))
	return int16(r) < 0
}
