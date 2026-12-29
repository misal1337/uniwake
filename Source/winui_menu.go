//go:build windows && amd64

package main

// The monitor button's list of ways to connect (openWays) is the same kind of popup, below the button.
//
// A row's … menu is a small popup window of its own, so it can open beside the … button, outside
// the app window, instead of covering the PCs. It opens to the right of the button, or to its left
// when the screen ends there (the app pushed against the right edge). It never takes the focus:
// the main window keeps the keyboard (Up/Down/Tab, Enter/Space, Esc), and a click anywhere else,
// moving the window or switching to another app closes it.

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pClientToScreen = user32.NewProc("ClientToScreen")
	pDestroyWindow  = user32.NewProc("DestroyWindow")
	menuProcPtr     = windows.NewCallback(menuProc)
	menuClass       *uint16
)

const (
	wmMove          = 0x0003
	wmMouseActivate = 0x0021
)

type menuItem struct {
	label  string // "" is a separator
	danger bool
	act    func()
	hint   string // smaller, on the right
}

type menuState struct {
	id         string // the button it belongs to
	hwnd       uintptr
	items      []menuItem
	hover, key int // the item under the mouse, the one chosen with the keyboard; -1: none
	tracking   bool
	w, h       int // pixels
}

// menuItems is what the … menu offers for a device (nil when it's gone from the list).
func (u *ui) menuItems(id string) []menuItem {
	i := -1
	for k, d := range u.st.Devices {
		if d.ID == id {
			i = k
		}
	}
	if i < 0 {
		return nil
	}
	d := u.st.Devices[i]
	list := append([]uiDevice{}, u.st.Devices...)
	groups := make([]string, len(list))
	for k, o := range list {
		groups[k] = o.group()
	}
	var items []menuItem
	move := func(label string, step int, whole bool) {
		order := moveOrder(groups, i, step, whole)
		if order == nil {
			return
		}
		items = append(items, menuItem{label: label, act: func() {
			moved := make([]uiDevice, len(order))
			for k, from := range order {
				moved[k] = list[from]
			}
			u.saveDevices(moved, nil)
		}})
	}
	move("Move up", -1, false)
	move("Move down", 1, false)
	move("Move "+d.group()+" group up", -1, true)
	move("Move "+d.group()+" group down", 1, true)
	if u.st.RDP {
		label := "Set up Remote Desktop…"
		if d.RDP != "" {
			label = "Edit Remote Desktop details…"
		}
		items = append(items, menuItem{label: label, act: func() { u.openRDP(d.ID) }})
	}
	items = append(items, menuItem{label: "Copy MAC address", act: func() {
		clipboardSet(d.MAC)
		u.showToast("Copied "+d.MAC, false)
	}})
	items = append(items, menuItem{})
	items = append(items, menuItem{label: "Remove from this list", danger: true, act: func() {
		list = append(list[:i], list[i+1:]...)
		u.saveDevices(list, nil)
		u.showToast(d.Name+" removed. Add it back with Add devices.", false)
	}})
	return items
}

// menuRows gives each item's top and height in the popup (dips scaled to pixels).
func (u *ui) menuRows(items []menuItem) (tops, hs []float32, total float32) {
	y := u.d(4)
	for _, it := range items {
		h := u.d(32)
		if it.label == "" {
			h = u.d(9)
		}
		tops, hs = append(tops, y), append(hs, h)
		y += h
	}
	return tops, hs, y + u.d(4)
}

// openMenu opens the menu for a device beside its … button (bx, by, bw, bh: the button in the
// window's client pixels). A second click on the same button closes it.
func (u *ui) openMenu(id string, bx, by, bw, bh float32) {
	u.popup("more/"+id, u.menuItems(id), u.d(232), false, bx, by, bw, bh)
}

// openWays asks which way to connect to a PC that has several, below its monitor button.
func (u *ui) openWays(d uiDevice, bx, by, bw, bh float32) {
	var items []menuItem
	w := u.d(200)
	for k, way := range d.RDPWays {
		items = append(items, menuItem{label: way.Label, hint: way.Address, act: func() { u.rdpConnect(d, k) }})
		lw, _ := u.g.measure(way.Label, fBody, 10000, false)
		hw, _ := u.g.measure(way.Address, fSmall, 10000, false)
		w = max(w, lw+hw+u.d(16+24+16+8))
	}
	u.popup("rdp/"+d.ID, items, min(w, u.d(440)), true, bx, by, bw, bh)
	if u.menu != nil && u.focusVisible { // opened with the keyboard
		u.menu.key = 0
	}
}

// popup opens a menu of the given width beside (or below) a button; a second click closes it.
func (u *ui) popup(id string, items []menuItem, width float32, below bool, bx, by, bw, bh float32) {
	if u.menu != nil && u.menu.id == id {
		u.closeMenu()
		return
	}
	u.closeMenu()
	if len(items) == 0 {
		return
	}
	if u.mg.d2d == 0 && !u.mg.init() {
		return
	}
	_, _, mh := u.menuRows(items)
	m := &menuState{id: id, items: items, hover: -1, key: -1, w: int(width + .5), h: int(mh + .5)}

	// Where: right of the button, top level with it; left of it when the screen ends first.
	right := point32{int32(bx + bw), int32(by)}
	left := point32{int32(bx), int32(by)}
	pClientToScreen.Call(u.hwnd, uintptr(unsafe.Pointer(&right)))
	pClientToScreen.Call(u.hwnd, uintptr(unsafe.Pointer(&left)))
	mon, _, _ := pMonitorFromPoint.Call(uintptr(uint32(right.x))|uintptr(uint32(right.y))<<32, 2)
	mi := monitorInfo{}
	mi.size = uint32(unsafe.Sizeof(mi))
	pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	wa := mi.work
	gap := int32(u.d(8) + .5) // clears the row's card edge (6 dips past the button)
	w, h := int32(m.w), int32(m.h)
	x := right.x + gap
	if x+w > wa.right {
		x = left.x - gap - w
	}
	x = max(wa.left, min(x, wa.right-w))
	y := right.y
	if below { // its left edge under the button's; above the button when the screen ends first
		x = max(wa.left, min(left.x, wa.right-w))
		y = left.y + int32(bh+u.d(4)+.5)
		if y+h > wa.bottom {
			y = left.y - int32(u.d(4)+.5) - h
		}
	}
	y = max(wa.top, min(y, wa.bottom-h))

	if menuClass == nil {
		inst, _, _ := pGetModuleHandle.Call(0)
		menuClass, _ = windows.UTF16PtrFromString("UniwakeMenu")
		wc := wndClassEx{proc: menuProcPtr, inst: inst, cursor: u.cursors[0], className: menuClass}
		wc.size = uint32(unsafe.Sizeof(wc))
		pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	}
	u.menu = m
	const wsPopup, exToolWindow, exNoActivate = 0x80000000, 0x00000080, 0x08000000
	hw, _, _ := pCreateWindowEx.Call(exToolWindow|exNoActivate, uintptr(unsafe.Pointer(menuClass)), 0, wsPopup,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), u.hwnd, 0, 0, 0)
	if hw == 0 {
		u.menu = nil
		return
	}
	m.hwnd = hw
	dark := int32(0)
	if u.dark {
		dark = 1
	}
	corner := int32(3) // small round corners, with Windows' own border and shadow, like its menus
	pDwmSetWindowAttr.Call(hw, 20, uintptr(unsafe.Pointer(&dark)), 4)
	pDwmSetWindowAttr.Call(hw, 33, uintptr(unsafe.Pointer(&corner)), 4)
	pShowWindow.Call(hw, 4) // SW_SHOWNOACTIVATE
	u.setHover("")
	u.invalidate()
}

func (u *ui) closeMenu() {
	m := u.menu
	if m == nil {
		return
	}
	u.menu = nil
	if m.hwnd != 0 {
		pDestroyWindow.Call(m.hwnd)
	}
	u.invalidate()
}

// menuRun closes the menu and does what item k says.
func (u *ui) menuRun(k int) {
	m := u.menu
	if m == nil || k < 0 || k >= len(m.items) || m.items[k].act == nil {
		return
	}
	act := m.items[k].act
	u.closeMenu()
	act()
	u.invalidate()
}

// menuKey handles a key while the menu is open (the main window has the keyboard).
func (u *ui) menuKey(vk int) {
	m := u.menu
	step := 0
	switch vk {
	case vkDown:
		step = 1
	case vkUp:
		step = -1
	case vkTab:
		step = 1
		if keyHeld(vkShift) {
			step = -1
		}
	case vkEnter, vkSpace:
		u.menuRun(m.key)
		return
	case vkEscape:
		u.closeMenu()
		return
	default:
		return
	}
	n := len(m.items)
	k := m.key
	if k < 0 && step < 0 {
		k = n
	}
	for i := 0; i < n; i++ {
		k = (k + step + n) % n
		if m.items[k].label != "" {
			break
		}
	}
	m.key = k
	pInvalidateRect.Call(m.hwnd, 0, 0)
}

func (u *ui) menuItemAt(y float32) int {
	m := u.menu
	tops, hs, _ := u.menuRows(m.items)
	for k, it := range m.items {
		if it.label != "" && y >= tops[k] && y < tops[k]+hs[k] {
			return k
		}
	}
	return -1
}

// paintMenu draws the popup with its own render target (the drawing helpers work on u.g, so it
// stands in for the window's while the menu is drawn).
func (u *ui) paintMenu(hdc uintptr) {
	m := u.menu
	u.mg.setScale(u.g.scale)
	u.mg.resize(m.w, m.h)
	saved := u.g
	u.g = u.mg
	defer func() { u.mg, u.g = u.g, saved }()
	p := u.p
	g := &u.g
	if !g.begin(p.dialog) {
		return
	}
	W := float32(m.w)
	tops, hs, _ := u.menuRows(m.items)
	for k, it := range m.items {
		y, h := tops[k], hs[k]
		if it.label == "" {
			g.fillRect(u.d(4), y+u.d(4), W-u.d(8), u.d(1), p.divider)
			continue
		}
		if k == m.hover || k == m.key {
			g.fillRound(u.d(4), y, W-u.d(8), h, u.d(4), p.subtleHover)
		}
		c := p.text
		if it.danger {
			c = p.bad
		}
		lw := W - u.d(24)
		if it.hint != "" { // the address gives way (…) before the name does
			nw, _ := g.measure(it.label, fBody, 10000, false)
			aw, _ := g.measure(it.hint, fSmall, 10000, false)
			nw = min(nw+u.d(2), W-u.d(32))
			aw = min(aw+u.d(2), W-u.d(32+24)-nw)
			if aw > 0 {
				g.text(it.hint, fSmall, W-u.d(16)-aw, y, aw, h, p.text2, textOpts{vcenter: true, ellipsis: true})
			}
			lw = nw
		}
		g.text(it.label, fBody, u.d(16), y, lw, h, c, textOpts{vcenter: true, ellipsis: true})
	}
	g.end(hdc)
}

func menuProc(hwnd, message, wParam, lParam uintptr) uintptr {
	if u == nil || u.menu == nil || u.menu.hwnd != hwnd {
		r, _, _ := pDefWindowProc.Call(hwnd, message, wParam, lParam)
		return r
	}
	m := u.menu
	switch message {
	case wmMouseActivate:
		return 3 // MA_NOACTIVATE: the main window keeps the focus
	case wmMouseMove:
		_, y := lParamXY(lParam)
		if k := u.menuItemAt(float32(y)); k != m.hover {
			m.hover, m.key = k, -1
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		if !m.tracking {
			tm := trackMouse{flags: 0x2, hwnd: hwnd} // TME_LEAVE
			tm.size = uint32(unsafe.Sizeof(tm))
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tm)))
			m.tracking = true
		}
		return 0
	case wmMouseLeave:
		m.tracking, m.hover = false, -1
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmLButtonDown, wmLButtonDbl:
		return 0
	case wmLButtonUp:
		_, y := lParamXY(lParam)
		u.menuRun(u.menuItemAt(float32(y)))
		return 0
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		u.paintMenu(hdc)
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}
