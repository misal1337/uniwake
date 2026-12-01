//go:build windows && amd64

package main

// The window's height follows its contents: as tall as the device list (up to ten devices), so
// there's no empty space. The list scrolls only when
//   - there are more than ten devices,
//   - the screen is too small for the window (it never grows past the monitor's work area), or
//   - the user drags the window shorter (remembered until they drag it back to full height).
// It can't be dragged taller than its contents. An open dialog that needs more room makes the
// window taller while it's open.

import "unsafe"

var (
	pMonitorFromWindow = user32.NewProc("MonitorFromWindow")
	pGetWindowRect     = user32.NewProc("GetWindowRect")
)

const (
	wmAppFit        = wmApp + 5
	wmEnterSizeMove = 0x0231
	wmExitSizeMove  = 0x0232
	wmSizing        = 0x0214
)

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// fitTarget is the client height the window should have, in device pixels (before the
// monitor's limit).
func (u *ui) fitTarget() float32 {
	h := u.wantH
	if u.userCap > 0 {
		if c := u.d(u.userCap); c < h {
			h = c
		}
	}
	if u.dialog != "" && u.dlgWantH > h {
		h = u.dlgWantH
	}
	if m := u.d(200); h < m {
		h = m
	}
	return h
}

// checkFit runs after each frame and asks for a resize when the height is off.
func (u *ui) checkFit() {
	if u.sizing || u.fitPending || u.wantH == 0 {
		return
	}
	if z, _, _ := pIsZoomed.Call(u.hwnd); z != 0 {
		return
	}
	if i, _, _ := pIsIconic.Call(u.hwnd); i != 0 {
		return
	}
	if !u.fitted || absf(u.fitTarget()-float32(u.g.h)) > 1 {
		u.fitPending = true
		pPostMessage.Call(u.hwnd, wmAppFit, 0, 0)
	}
}

func (u *ui) workArea() rect32 {
	mon, _, _ := pMonitorFromWindow.Call(u.hwnd, 2) // MONITOR_DEFAULTTONEAREST
	mi := monitorInfo{}
	mi.size = uint32(unsafe.Sizeof(mi))
	pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	return mi.work
}

// ncHeight is the window's height minus its client height (the bottom border).
func (u *ui) ncHeight() int32 {
	var wr, cr rect32
	pGetWindowRect.Call(u.hwnd, uintptr(unsafe.Pointer(&wr)))
	pGetClientRect.Call(u.hwnd, uintptr(unsafe.Pointer(&cr)))
	return (wr.bottom - wr.top) - cr.bottom
}

// fitWindow resizes the window to fitTarget, keeping its top edge (centring it the first time),
// within the monitor's work area.
func (u *ui) fitWindow() {
	u.fitPending = false
	if z, _, _ := pIsZoomed.Call(u.hwnd); z != 0 {
		return
	}
	var wr rect32
	pGetWindowRect.Call(u.hwnd, uintptr(unsafe.Pointer(&wr)))
	work := u.workArea()
	h := int32(u.fitTarget()+.5) + u.ncHeight()
	if maxH := work.bottom - work.top; h > maxH {
		h = maxH
	}
	if h == wr.bottom-wr.top && u.fitted {
		return
	}
	y := wr.top
	if !u.fitted {
		y = work.top + (work.bottom-work.top-h)/2
	} else {
		if y+h > work.bottom {
			y = work.bottom - h
		}
		if y < work.top {
			y = work.top
		}
	}
	u.fitted = true
	pSetWindowPos.Call(u.hwnd, 0, uintptr(wr.left), uintptr(y), uintptr(wr.right-wr.left), uintptr(h), 0x0004|0x0010) // no z-order, no activate
	u.invalidate()
}

// limitSizing keeps a user's drag from making the window taller than its contents.
func (u *ui) limitSizing(edge uintptr, r *rect32) {
	if u.wantH == 0 {
		return
	}
	want := u.wantH
	if u.dialog != "" && u.dlgWantH > want {
		want = u.dlgWantH
	}
	maxH := int32(want+.5) + u.ncHeight()
	if r.bottom-r.top <= maxH {
		return
	}
	switch edge {
	case 3, 4, 5: // the top edge or a top corner is being dragged
		r.top = r.bottom - maxH
	default:
		r.bottom = r.top + maxH
	}
}

// endSizing remembers a height the user made the window shorter to (or forgets it when they
// dragged it back to full height).
func (u *ui) endSizing() {
	u.sizing = false
	if u.dialog == "" {
		if ch := float32(u.g.h); ch < u.wantH-1 {
			u.userCap = ch / u.g.scale
		} else {
			u.userCap = 0
		}
	}
	u.invalidate()
}
