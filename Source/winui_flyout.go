//go:build windows && amd64

package main

// Flyouts: the small windows above the main one (the menus, the message at the bottom, tooltips).
// Each is a popup window of its own with the backdrop chosen in Appearance, so it looks like the app:
// Mica, Acrylic (blurring whatever is behind it, our own window included) or Solid. The menus are in
// winui_menu.go; the message and the tooltip are here. They only show text: clicks go through them.

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmNCActivateMsg = 0x0086
	wmNCHitTestMsg  = 0x0084
	wmNCCalcSizeMsg = 0x0083
	wmAppFlyouts    = wmApp + 6
)

var (
	flyProcPtr    = windows.NewCallback(flyProc)
	flyClass      *uint16
	pUpdateWindow = user32.NewProc("UpdateWindow")
)

// flyText is what the message or the tooltip shows and where (client pixels of the main window).
type flyText struct {
	text       string
	font       fontSpec
	color      rgba
	center     bool
	x, y, w, h int32
	padX, padY float32
	corner     int32 // DWM's: 2 round, 3 small
	dark       bool
	backdrop   string
}

type flyWindow struct {
	hwnd      uintptr
	want, now flyText
}

// newFlyout creates a hidden popup owned by the main window, dressed in the app's backdrop.
func (u *ui) newFlyout(class **uint16, name string, proc uintptr, x, y, w, h, corner int32) uintptr {
	if *class == nil {
		inst, _, _ := pGetModuleHandle.Call(0)
		black, _, _ := pGetStockObject.Call(4) // alpha 0 where the frame is extended, as the main window's
		*class, _ = windows.UTF16PtrFromString(name)
		wc := wndClassEx{proc: proc, inst: inst, cursor: u.cursors[0], className: *class, background: black}
		wc.size = uint32(unsafe.Sizeof(wc))
		pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	}
	// A caption, though none shows (WM_NCCALCSIZE): without one Windows ignores flyoutActive.
	const wsPopupCaption, exToolWindow, exNoActivate = 0x80000000 | 0x00C00000, 0x00000080, 0x08000000
	hw, _, _ := pCreateWindowEx.Call(exToolWindow|exNoActivate, uintptr(unsafe.Pointer(*class)), 0, wsPopupCaption,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), u.hwnd, 0, 0, 0)
	if hw == 0 {
		return 0
	}
	pSetWindowPos.Call(hw, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0x0004|0x0010|0x0020) // the frame anew, without the caption
	dark := int32(0)
	if u.dark {
		dark = 1
	}
	pDwmSetWindowAttr.Call(hw, 20, uintptr(unsafe.Pointer(&dark)), 4)
	pDwmSetWindowAttr.Call(hw, 33, uintptr(unsafe.Pointer(&corner)), 4) // with Windows' own border and shadow
	margins := [4]int32{-1, -1, -1, -1}
	pDwmExtendFrame.Call(hw, uintptr(unsafe.Pointer(&margins)))
	kind := map[string]int32{"mica": 2, "acrylic": 3, "none": 1}[backdropOf(loadConfigCached())]
	pDwmSetWindowAttr.Call(hw, 38, uintptr(unsafe.Pointer(&kind)), 4)
	return hw
}

// showFlyout shows it without taking the focus. Windows draws the backdrop of an inactive window as a
// plain colour, and a flyout never is the active window, so it is told that it is (flyoutActive).
func showFlyout(hw uintptr) {
	pShowWindow.Call(hw, 4) // SW_SHOWNOACTIVATE
	flyoutActive(hw)
	pUpdateWindow.Call(hw)
}

func flyoutActive(hw uintptr) uintptr {
	r, _, _ := pDefWindowProc.Call(hw, wmNCActivateMsg, 1, ^uintptr(0))
	return r
}

// onFlyout draws with the flyouts' own render target (the drawing helpers work on u.g, so it stands in
// for the window's meanwhile), over the backdrop with the same tint as the window.
func (u *ui) onFlyout(hdc uintptr, w, h int, draw func()) {
	if u.mg.d2d == 0 && !u.mg.init() {
		return
	}
	u.mg.setScale(u.g.scale)
	u.mg.resize(w, h)
	saved := u.g
	u.g = u.mg
	defer func() { u.mg, u.g = u.g, saved }()
	if !u.g.begin(u.p.page) {
		return
	}
	draw()
	u.g.end(hdc)
}

// checkFlyouts runs after each frame: when the message or the tooltip should change, it asks for that
// (a window can't well be made while another is being painted).
func (u *ui) checkFlyouts() {
	if u.toastW.want != u.toastW.now || u.tipW.want != u.tipW.now {
		pPostMessage.Call(u.hwnd, wmAppFlyouts, 0, 0)
	}
}

func (u *ui) syncFlyouts() {
	for _, f := range []*flyWindow{&u.toastW, &u.tipW} {
		if f.want == f.now {
			continue
		}
		o, n := f.now, f.want
		f.now = n
		if f.hwnd != 0 && (n.text == "" || o.dark != n.dark || o.backdrop != n.backdrop || o.corner != n.corner) {
			hw := f.hwnd
			f.hwnd = 0
			pDestroyWindow.Call(hw)
		}
		if n.text == "" {
			continue
		}
		if f.hwnd != 0 {
			u.placeFlyout(f)
			pInvalidateRect.Call(f.hwnd, 0, 0)
			continue
		}
		p := point32{n.x, n.y}
		pClientToScreen.Call(u.hwnd, uintptr(unsafe.Pointer(&p)))
		if f.hwnd = u.newFlyout(&flyClass, "UniwakeFlyout", flyProcPtr, p.x, p.y, n.w, n.h, n.corner); f.hwnd != 0 {
			showFlyout(f.hwnd)
		}
	}
}

func (u *ui) placeFlyout(f *flyWindow) {
	if f.hwnd == 0 {
		return
	}
	p := point32{f.now.x, f.now.y}
	pClientToScreen.Call(u.hwnd, uintptr(unsafe.Pointer(&p)))
	pSetWindowPos.Call(f.hwnd, 0, uintptr(p.x), uintptr(p.y), uintptr(f.now.w), uintptr(f.now.h), 0x0004|0x0010) // no z-order, no activation
}

// moveFlyouts keeps them in place when the main window moves.
func (u *ui) moveFlyouts() {
	u.placeFlyout(&u.toastW)
	u.placeFlyout(&u.tipW)
}

func flyProc(hwnd, message, wParam, lParam uintptr) uintptr {
	switch message {
	case wmNCCalcSizeMsg:
		return 0 // all of it is ours
	case wmNCActivateMsg:
		return flyoutActive(hwnd)
	case wmNCHitTestMsg:
		return ^uintptr(0) // HTTRANSPARENT: the main window gets the mouse
	case wmMouseActivate:
		return 3 // MA_NOACTIVATE
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if u != nil {
			for _, f := range []*flyWindow{&u.toastW, &u.tipW} {
				// While it is being created f.hwnd isn't set yet; showFlyout paints it after that.
				if f.hwnd != hwnd {
					continue
				}
				t := f.now
				u.onFlyout(hdc, int(t.w), int(t.h), func() {
					o := textOpts{wrap: true}
					if t.center {
						o.align = 1
					}
					u.g.text(t.text, t.font, t.padX, t.padY, float32(t.w)-2*t.padX+u.d(1), float32(t.h)-2*t.padY+u.d(2), t.color, o)
				})
			}
		}
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}
