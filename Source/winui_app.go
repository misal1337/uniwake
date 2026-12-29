//go:build windows && amd64

package main

// The window's contents, drawn immediate-mode: every frame draws everything and registers what can
// be clicked (hits); input is matched against the last frame's hits. The data and actions come from
// the same API handlers the web page uses, called in-process (no network), so the Windows window and
// the page behave the same.

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"
)

var u *ui

const (
	timerState = 1
	timerAnim  = 2
	timerTip   = 3
	timerCaret = 4
)

type hit struct {
	id         string
	x, y, w, h float32
	click      func()
	field      *field
	tip        string
	drag       bool        // drags the window (the header)
	scroll     *scrollArea // the wheel scrolls this
	block      bool        // a dialog's scrim: nothing under it
}

func (h *hit) has(x, y float32) bool { return x >= h.x && y >= h.y && x < h.x+h.w && y < h.y+h.h }

// field is a text box's contents and caret.
type field struct {
	text          []rune
	caret, anchor int // rune indexes
	scrollX       float32
	password      bool
	mono          bool
	placeholder   string
	max           int
	onEnter       func()
	date          bool // YYYY-MM-DD: Up/Down change the day
}

func (f *field) String() string { return string(f.text) }
func (f *field) set(s string) {
	f.text = []rune(s)
	f.caret, f.anchor, f.scrollX = len(f.text), len(f.text), 0
}
func (f *field) display() string {
	if f.password {
		return strings.Repeat("●", len(f.text))
	}
	return string(f.text)
}
func (f *field) sel() (int, int) {
	a, b := f.anchor, f.caret
	if a > b {
		a, b = b, a
	}
	return a, b
}
func (f *field) insert(s string) {
	a, b := f.sel()
	r := []rune(s)
	if f.max > 0 && len(f.text)-(b-a)+len(r) > f.max {
		r = r[:max(0, f.max-(len(f.text)-(b-a)))]
	}
	t := append([]rune{}, f.text[:a]...)
	t = append(t, r...)
	t = append(t, f.text[b:]...)
	f.text = t
	f.caret = a + len(r)
	f.anchor = f.caret
}

// u16 converts a rune index of the shown text to a UTF-16 index, and back.
func u16Index(rs []rune, i int) int { return len(utf16.Encode(rs[:min(i, len(rs))])) }
func runeIndex(rs []rune, i16 int) int {
	n := 0
	for k, r := range rs {
		if n >= i16 {
			return k
		}
		n += len(utf16.Encode([]rune{r}))
	}
	return len(rs)
}

// scrollArea is a scrolling region: off is how far it is scrolled, in device pixels.
type scrollArea struct {
	off, content float32
	x, y, w, h   float32 // the viewport, from the last frame
}

func (a *scrollArea) clamp() {
	m := a.content - a.h
	if m < 0 {
		m = 0
	}
	if a.off > m {
		a.off = m
	}
	if a.off < 0 {
		a.off = 0
	}
}

type palette struct {
	page, bg, card, cardStroke, rowHover, text, text2, text3, ctl, ctlHover, ctlPress, ctlStroke,
	ctlStrokeBottom, accent, onAccent, good, warn, bad, divider, dialog, scrim, field, fieldFocus,
	subtleHover rgba
}

// uiState is the core's state, as the page gets it.
type uiDevice struct {
	ID          string   `json:"id"`
	Console     string   `json:"console"`
	ConsoleName string   `json:"consoleName"`
	Site        string   `json:"site"`
	MAC         string   `json:"mac"`
	Name        string   `json:"name"`
	Img         string   `json:"img"`
	Known       bool     `json:"known"`
	Found       bool     `json:"found"`
	Online      bool     `json:"online"`
	Waking      bool     `json:"waking"`
	CanWake     bool     `json:"canWake"`
	IP          string   `json:"ip"`
	Error       string   `json:"error"`
	NetVer      string   `json:"networkVersion"`
	RDP         string   `json:"rdp"`
	RDPWays     []wayRef `json:"rdpWays"`
	Uptime      int64    `json:"uptime"`
	LastSeen    int64    `json:"lastSeen"`
	Connected   *bool    `json:"consoleConnected"`
}
type uiLimit struct {
	Sites   int  `json:"sites"`
	Every   int  `json:"every"`
	Limited bool `json:"limited"`
}
type uiState struct {
	Version      string             `json:"version"`
	RDP          bool               `json:"rdp"`
	Theme        string             `json:"theme"`
	Backdrop     string             `json:"backdrop"`
	Key          KeyInfo            `json:"key"`
	Unauthorized bool               `json:"unauthorized"`
	Error        string             `json:"error"`
	Devices      []uiDevice         `json:"devices"`
	AccentLight  string             `json:"accentLight"`
	AccentDark   string             `json:"accentDark"`
	Limits       map[string]uiLimit `json:"limits"`
	ConsoleLimit int                `json:"consoleLimit"`
}

type ui struct {
	s       *server
	handler http.Handler
	hwnd    uintptr
	g       gfx
	mg      gfx // the popup menus' window (winui_menu.go)
	cursors [2]uintptr
	cursor  int

	cloaked, readyPosted, tracking, ncTracking, active bool
	ncHover, ncPressed                                 int

	st      uiState
	stRaw   []byte
	loaded  bool
	dark    bool
	p       palette
	pics    map[string]image.Image
	picBusy map[string]bool

	hits         []hit
	focusables   []string
	hover        string
	pressed      string
	dragging     string // a text box being drag-selected
	thumb        *scrollArea
	thumbGrab    float32
	mx, my       float32
	focus        string
	focusVisible bool
	caretOn      bool
	caretTimer   bool
	fields       map[string]*field
	areas        map[string]*scrollArea

	dialog   string // "", "add", "key", "look", "upd", "rdp", "rdpbak", "info"
	menu     *menuState
	toastW   flyWindow // the message at the bottom and the tooltip (winui_flyout.go)
	tipW     flyWindow
	toast    string
	toastBad bool
	toastAt  time.Time
	tip      string
	tipShown bool

	busyWake map[string]bool
	wakeErr  map[string]string
	rdpBusy  map[string]bool // Remote Desktop being started

	animating, animOn bool
	spin              float32

	// The window's height follows its contents (fitWindow).
	wantH, dlgWantH float32 // client heights the list and an open dialog would like
	tenRows         float32 // the list's height at ten devices
	fitPending      bool
	fitted          bool    // the first fit (which also centres the window) is done
	sizing          bool    // the user is moving or sizing the window
	userCap         float32 // a height (dips) the user made the window shorter to; 0 = none

	add addState
	key keyState
	upd updState
	rdp rdpState
	bak rdpBackupState
}

func newUI(s *server) *ui {
	return &ui{
		s: s, handler: s.handler(),
		pics: map[string]image.Image{}, picBusy: map[string]bool{},
		fields: map[string]*field{}, areas: map[string]*scrollArea{},
		busyWake: map[string]bool{}, wakeErr: map[string]string{}, rdpBusy: map[string]bool{},
		caretOn: true, active: true,
	}
}

// start runs once the window exists: the first-run key prompt, as the page does.
func (u *ui) start() {
	if !u.st.Key.Set {
		u.openKey()
		return
	}
	// For previews and screenshots: UNIWAKE_OPEN opens a dialog (or the menu) at start.
	first := ""
	if len(u.st.Devices) > 0 {
		first = u.st.Devices[0].ID
	}
	switch os.Getenv("UNIWAKE_OPEN") {
	case "key":
		u.openKey()
	case "look", "info":
		u.openDialog(os.Getenv("UNIWAKE_OPEN"))
	case "add":
		u.openAdd()
	case "upd":
		u.checkUpdates()
	case "rdp":
		if first != "" {
			u.openRDP(first)
		}
	case "rdpbak":
		u.openRDPBackup()
	case "menu":
		if first != "" { // once the rows are drawn, from the first row's … button
			time.AfterFunc(1500*time.Millisecond, func() {
				uiDo(func() {
					if h := u.hitByID("more/" + first); h != nil {
						u.openMenu(first, h.x, h.y, h.w, h.h)
					}
				})
			})
		}
	}
}

func (u *ui) d(v float32) float32 { return v * u.g.scale }

func (u *ui) invalidate() {
	if u.hwnd != 0 {
		pInvalidateRect.Call(u.hwnd, 0, 0)
	}
}

func (u *ui) updateDPI() {
	dpi, _, _ := pGetDpiForWindow.Call(u.hwnd)
	if dpi == 0 {
		dpi = 96
	}
	u.g.setScale(float32(dpi) / 96)
}

func (u *ui) toggleMax() {
	if z, _, _ := pIsZoomed.Call(u.hwnd); z != 0 {
		pShowWindow.Call(u.hwnd, 9)
	} else {
		pShowWindow.Call(u.hwnd, 3)
	}
}

// ---- the core, in-process ----

type apiError struct {
	msg          string
	unauthorized bool
}

func (e *apiError) Error() string { return e.msg }

func isUnauthorized(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.unauthorized
}

// call runs one of the page's API calls in this process. in == nil makes a GET.
func (u *ui) call(path string, in any, out any) ([]byte, error) {
	method := "GET"
	var body io.Reader
	if in != nil {
		method = "POST"
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, "http://"+u.s.addr+"/t/"+u.s.token+"/api/"+path, body)
	req.Host = u.s.addr
	req.Header.Set("X-Uniwake", "1")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	u.handler.ServeHTTP(rec, req)
	data := rec.Body.Bytes()
	if rec.Code != http.StatusOK {
		var e struct {
			Error        string `json:"error"`
			Unauthorized bool   `json:"unauthorized"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = http.StatusText(rec.Code)
		}
		return nil, &apiError{e.Error, e.Unauthorized}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return nil, err
		}
	}
	return data, nil
}

// async runs work off the window thread and then done on it.
func (u *ui) async(work func() error, done func(error)) {
	go func() {
		err := work()
		uiDo(func() { done(err) })
	}()
}

func (u *ui) loadState() {
	data, err := u.call("state", nil, nil)
	if err != nil {
		return
	}
	if u.loaded && bytes.Equal(data, u.stRaw) {
		return
	}
	var st uiState
	if json.Unmarshal(data, &st) != nil {
		return
	}
	u.st, u.stRaw, u.loaded = st, data, true
	u.dark = effectiveDark(st.Theme)
	u.invalidate()
}

func (u *ui) showToast(msg string, bad bool) {
	u.toast, u.toastBad, u.toastAt = msg, bad, time.Now()
	u.invalidate()
}

// picture returns a device picture once it has loaded (nil until then).
func (u *ui) picture(img string) image.Image {
	if img == "" {
		return nil
	}
	if p, ok := u.pics[img]; ok {
		return p
	}
	if !u.picBusy[img] {
		u.picBusy[img] = true
		go func() {
			data, err := u.call("icon?p="+url.QueryEscape(img), nil, nil)
			var pic image.Image
			if err == nil {
				pic, _, _ = image.Decode(bytes.NewReader(data))
			}
			uiDo(func() { u.pics[img] = pic })
		}()
	}
	return nil
}

// ---- palette (the page's Windows 11 colours) ----

func (u *ui) palette() palette {
	bd := backdropOf(loadConfigCached())
	var p palette
	if u.dark {
		p = palette{
			bg: hexColor("202020", 1), card: hexColor("2b2b2b", 1), cardStroke: rgba{0, 0, 0, .1},
			rowHover: gray(255, .03), text: gray(255, 1), text2: gray(255, .786), text3: gray(255, .545),
			ctl: gray(255, .0605), ctlHover: gray(255, .0837), ctlPress: gray(255, .0326),
			ctlStroke: gray(255, .0698), ctlStrokeBottom: gray(255, .093),
			accent: hexColor("60cdff", 1), onAccent: gray(0, 1), good: hexColor("6ccb5f", 1),
			warn: hexColor("fce100", 1), bad: hexColor("ff99a4", 1), divider: gray(255, .0837),
			dialog: hexColor("2b2b2b", 1), scrim: gray(0, .5), field: gray(255, .0605), fieldFocus: gray(30, .7),
			subtleHover: gray(255, .0837),
		}
		if a := u.st.AccentDark; len(a) == 7 {
			p.accent = hexColor(a[1:], 1)
		}
	} else {
		p = palette{
			bg: hexColor("f3f3f3", 1), card: hexColor("fbfbfb", 1), cardStroke: gray(0, .0578),
			rowHover: gray(0, .0241), text: gray(0, .894), text2: gray(0, .62), text3: gray(0, .447),
			ctl: gray(255, .7), ctlHover: gray(249, .5), ctlPress: gray(249, .3),
			ctlStroke: gray(0, .0578), ctlStrokeBottom: gray(0, .1622),
			accent: hexColor("005fb8", 1), onAccent: gray(255, 1), good: hexColor("0f7b0f", 1),
			warn: hexColor("9d5d00", 1), bad: hexColor("c42b1c", 1), divider: gray(0, .0803),
			dialog: hexColor("f9f9f9", 1), scrim: gray(0, .3), field: gray(255, .7), fieldFocus: gray(255, 1),
			subtleHover: gray(0, .0373),
		}
		if a := u.st.AccentLight; len(a) == 7 {
			p.accent = hexColor(a[1:], 1)
		}
	}
	switch bd {
	case "mica":
		p.page = rgba{}
		if u.dark {
			p.card = gray(255, .0512)
		} else {
			p.card = gray(255, .7)
		}
	case "acrylic":
		if u.dark {
			p.page = gray(0, .38)
			p.card = gray(255, .07)
		} else {
			p.page = gray(255, .52)
			p.card = gray(255, .7)
		}
	default:
		p.page = p.bg
	}
	return p
}

// loadConfigCached reads the settings at most once per frame.
var cfgCache struct {
	at time.Time
	c  Config
}

func loadConfigCached() Config {
	if time.Since(cfgCache.at) > 300*time.Millisecond {
		cfgCache.c, cfgCache.at = loadConfig(), time.Now()
	}
	return cfgCache.c
}

// ---- hits, focus ----

func (u *ui) addHit(h hit) {
	if !u.g.dry {
		u.hits = append(u.hits, h)
	}
}

func (u *ui) focusable(id string) {
	if !u.g.dry {
		u.focusables = append(u.focusables, id)
	}
}

// block starts a dialog's layer: nothing drawn before it can be clicked or focused.
func (u *ui) block() {
	top := u.d(32)
	u.addHit(hit{id: "#block", x: 0, y: top, w: float32(u.g.w), h: float32(u.g.h) - top, block: true})
	u.focusables = nil
}

func (u *ui) hitAt(x, y float32) *hit {
	for i := len(u.hits) - 1; i >= 0; i-- {
		if u.hits[i].has(x, y) {
			return &u.hits[i]
		}
	}
	return nil
}

func (u *ui) hitByID(id string) *hit {
	for i := len(u.hits) - 1; i >= 0; i-- {
		if u.hits[i].id == id {
			return &u.hits[i]
		}
	}
	return nil
}

// hitTestNC tells Windows what the point is: caption buttons, caption (drag), top border or client.
func (u *ui) hitTestNC(x, y float32) int {
	w := float32(u.g.w)
	z, _, _ := pIsZoomed.Call(u.hwnd)
	if z == 0 && y < u.d(5) {
		switch {
		case x < u.d(10):
			return htTopLeft
		case x > w-u.d(10):
			return htTopRight
		}
		return htTop
	}
	if y < u.d(32) {
		switch {
		case x >= w-u.d(46):
			return htClose
		case x >= w-u.d(92):
			return htMaxButton
		case x >= w-u.d(138):
			return htMinButton
		}
		if h := u.hitAt(x, y); h == nil || h.drag || h.block {
			return htCaption
		}
		return htClient
	}
	if h := u.hitAt(x, y); h != nil && h.drag {
		return htCaption
	}
	return htClient
}

func (u *ui) setHover(id string) {
	if id == u.hover {
		return
	}
	u.hover, u.tipShown, u.tip = id, false, ""
	pKillTimer.Call(u.hwnd, timerTip)
	if h := u.hitByID(id); h != nil && h.tip != "" {
		u.tip = h.tip
		pSetTimer.Call(u.hwnd, timerTip, 600, 0)
	}
	u.invalidate()
}

// ---- mouse ----

func (u *ui) mouseMove(x, y float32, buttons uintptr) {
	u.mx, u.my = x, y
	if u.thumb != nil {
		a := u.thumb
		if a.content > a.h {
			th := a.h * a.h / a.content
			a.off = (y - u.thumbGrab - a.y) / (a.h - th) * (a.content - a.h)
			a.clamp()
		}
		u.invalidate()
		return
	}
	if u.dragging != "" && buttons&1 != 0 {
		if h := u.hitByID(u.dragging); h != nil && h.field != nil {
			h.field.caret = u.fieldIndexAt(h, x)
			u.invalidate()
		}
		return
	}
	h := u.hitAt(x, y)
	id := ""
	cur := 0
	if h != nil && !h.block {
		id = h.id
		if h.field != nil {
			cur = 1
		}
	}
	if cur != u.cursor {
		u.cursor = cur
		pSetCursor.Call(u.cursors[cur])
	}
	u.setHover(id)
}

func (u *ui) mouseLeave() {
	u.setHover("")
}

func (u *ui) mouseDown(x, y float32, double bool) {
	u.focusVisible = false
	u.toast = ""       // a click puts the message away
	if u.menu != nil { // a click anywhere else closes the … menu (and does nothing more)
		u.closeMenu()
		return
	}
	// a scroll bar's thumb
	for _, a := range u.areas {
		if a.content > a.h && a.w > 0 && x >= a.x+a.w-u.d(12) && x < a.x+a.w && y >= a.y && y < a.y+a.h {
			th := a.h * a.h / a.content
			ty := a.y + a.off/(a.content-a.h)*(a.h-th)
			if y >= ty && y < ty+th {
				u.thumb, u.thumbGrab = a, y-ty
			} else { // a click on the track jumps a page
				if y < ty {
					a.off -= a.h * .9
				} else {
					a.off += a.h * .9
				}
				a.clamp()
			}
			u.invalidate()
			return
		}
	}
	h := u.hitAt(x, y)
	if h == nil || h.block {
		u.blur()
		u.invalidate()
		return
	}
	if h.field != nil {
		f := h.field
		if u.focus != h.id {
			u.focus = h.id
		}
		if double {
			f.anchor, f.caret = 0, len(f.text)
		} else {
			f.caret = u.fieldIndexAt(h, x)
			if !keyHeld(0x10) {
				f.anchor = f.caret
			}
			u.dragging = h.id
		}
		u.caretOn = true
		u.invalidate()
		return
	}
	u.pressed = h.id
	if h.click != nil {
		u.blur()
	}
	u.invalidate()
}

func (u *ui) mouseUp(x, y float32) {
	u.thumb = nil
	u.dragging = ""
	id := u.pressed
	u.pressed = ""
	if id == "" {
		return
	}
	if h := u.hitAt(x, y); h != nil && h.id == id && h.click != nil {
		h.click()
	}
	u.invalidate()
}

func (u *ui) wheel(x, y, delta float32) {
	for i := len(u.hits) - 1; i >= 0; i-- {
		h := &u.hits[i]
		if !h.has(x, y) {
			continue
		}
		if h.scroll != nil {
			h.scroll.off -= delta / 120 * u.d(48)
			h.scroll.clamp()
			u.invalidate()
			return
		}
		if h.block {
			return
		}
	}
}

// blur takes the focus off a text box.
func (u *ui) blur() {
	if _, ok := u.fields[u.focus]; ok {
		u.focus = ""
	}
}

func (u *ui) fieldIndexAt(h *hit, x float32) int {
	f := h.field
	font := fBody
	if f.mono {
		font = fMono
	}
	rel := x - (h.x + u.d(10)) + f.scrollX
	i16 := u.g.indexAt(f.display(), font, rel)
	return runeIndex([]rune(f.display()), i16)
}

// ---- keyboard ----

const (
	vkBack, vkTab, vkEnter, vkShift, vkControl, vkEscape, vkSpace = 8, 9, 13, 16, 17, 27, 32
	vkEnd, vkHome, vkLeft, vkUp, vkRight, vkDown, vkDelete, vkF5  = 35, 36, 37, 38, 39, 40, 46, 116
)

func (u *ui) keyDown(vk int) bool {
	if u.menu != nil { // the … menu's popup never takes the keyboard, so it is driven from here
		u.menuKey(vk)
		return true
	}
	f := u.fields[u.focus]
	switch vk {
	case vkTab:
		u.focusVisible = true
		u.moveFocus(keyHeld(vkShift))
		return true
	case vkEscape:
		u.closeTop()
		return true
	case vkF5:
		u.refreshNow()
		return true
	case vkEnter:
		if f != nil {
			if f.onEnter != nil {
				f.onEnter()
			}
			return true
		}
		if h := u.hitByID(u.focus); h != nil && h.click != nil {
			h.click()
			u.invalidate()
			return true
		}
		return false
	case vkSpace:
		if f == nil {
			if h := u.hitByID(u.focus); h != nil && h.click != nil {
				h.click()
				u.invalidate()
				return true
			}
		}
		return false
	}
	if f == nil {
		return false
	}
	shift := keyHeld(vkShift)
	switch vk {
	case vkLeft:
		if f.caret > 0 {
			f.caret--
		}
	case vkRight:
		if f.caret < len(f.text) {
			f.caret++
		}
	case vkHome:
		f.caret = 0
	case vkEnd:
		f.caret = len(f.text)
	case vkDelete:
		a, b := f.sel()
		if a == b && b < len(f.text) {
			f.anchor, f.caret = a, b+1
		}
		f.insert("")
		shift = true
	case vkUp, vkDown:
		if f.date {
			stepDate(f, map[bool]int{true: 1, false: -1}[vk == vkUp])
			u.invalidate()
			return true
		}
		return false
	default:
		return false
	}
	if !shift {
		f.anchor = f.caret
	}
	u.caretOn = true
	u.invalidate()
	return true
}

func (u *ui) char(r rune) {
	f := u.fields[u.focus]
	if f == nil {
		return
	}
	a, b := f.sel()
	switch r {
	case 1: // Ctrl+A
		f.anchor, f.caret = 0, len(f.text)
	case 3, 24: // Ctrl+C, Ctrl+X
		if a != b && !f.password {
			clipboardSet(string(f.text[a:b]))
			if r == 24 {
				f.insert("")
			}
		}
	case 22: // Ctrl+V: one line, trimmed
		s := strings.TrimSpace(strings.SplitN(strings.ReplaceAll(clipboardGet(), "\r", ""), "\n", 2)[0])
		f.insert(s)
	case vkBack:
		if a == b && a > 0 {
			f.anchor = a - 1
		}
		f.insert("")
	case vkTab, vkEnter, vkEscape, 10:
		return
	default:
		if r >= 32 && r != 127 {
			f.insert(string(r))
		}
	}
	u.caretOn = true
	u.invalidate()
}

func (u *ui) moveFocus(back bool) {
	list := u.focusables
	if len(list) == 0 {
		return
	}
	i := -1
	for k, id := range list {
		if id == u.focus {
			i = k
		}
	}
	if back {
		i--
		if i < 0 {
			i = len(list) - 1
		}
	} else {
		i = (i + 1) % len(list)
	}
	u.focus = list[i]
	if f := u.fields[u.focus]; f != nil {
		f.anchor, f.caret = 0, len(f.text)
	}
	u.invalidate()
}

func (u *ui) closeTop() {
	switch {
	case u.menu != nil:
		u.closeMenu()
	case u.dialog == "rdpbak" && u.bak.busy:
		// wait for the file to be written or read
	case u.dialog != "":
		u.dialog = ""
		u.focus = ""
	}
	u.invalidate()
}

// ---- timers ----

func (u *ui) timer(id uintptr) {
	switch id {
	case timerState:
		u.loadState()
		if u.toast != "" && time.Since(u.toastAt) > 4*time.Second {
			u.toast = ""
			u.invalidate()
		}
		u.invalidate() // "x min ago" moves on
	case timerAnim:
		u.spin += 0.09
		u.invalidate()
	case timerTip:
		pKillTimer.Call(u.hwnd, timerTip)
		u.tipShown = true
		u.invalidate()
	case timerCaret:
		u.caretOn = !u.caretOn
		u.invalidate()
	}
}

// ---- the frame ----

func (u *ui) paint(hdc uintptr) {
	if u.g.memDC == 0 {
		var r rect32
		pGetClientRect.Call(u.hwnd, uintptr(unsafe.Pointer(&r)))
		u.g.resize(int(r.right), int(r.bottom))
	}
	u.p = u.palette()
	u.hits = u.hits[:0]
	u.focusables = nil
	u.animating = false
	u.dlgWantH = 0
	if !u.g.begin(u.p.page) {
		return
	}
	u.drawMain()
	switch u.dialog {
	case "add":
		u.drawAdd()
	case "key":
		u.drawKey()
	case "look":
		u.drawLook()
	case "upd":
		u.drawUpd()
	case "rdp":
		u.drawRDP()
	case "rdpbak":
		u.drawRDPBackup()
	case "info":
		u.drawInfo()
	}
	u.drawToast()
	u.drawTip()
	u.drawCaption()
	u.g.end(hdc)
	u.checkFit()
	u.checkFlyouts()

	if u.animating != u.animOn {
		if u.animating {
			pSetTimer.Call(u.hwnd, timerAnim, 33, 0)
		} else {
			pKillTimer.Call(u.hwnd, timerAnim)
		}
		u.animOn = u.animating
	}
	_, editing := u.fields[u.focus]
	if editing != u.caretTimer {
		if editing {
			pSetTimer.Call(u.hwnd, timerCaret, 530, 0)
		} else {
			pKillTimer.Call(u.hwnd, timerCaret)
		}
		u.caretTimer = editing
	}
}

// ---- controls ----

const (
	btnNormal = iota
	btnAccent
	btnSubtle
	btnDanger // subtle, red text
)

// focusRing draws the keyboard focus around a control.
func (u *ui) focusRing(id string, x, y, w, h, rad float32) {
	if u.focusVisible && u.focus == id {
		o := u.d(3)
		u.g.strokeRound(x-o, y-o, w+2*o, h+2*o, rad+o, u.d(2), u.p.text)
	}
}

func (u *ui) button(id string, x, y, w, h float32, label string, kind int, enabled bool, click func()) {
	p := u.p
	g := &u.g
	rad := u.d(4)
	hot := enabled && u.hover == id
	down := hot && u.pressed == id
	op := float32(1)
	if !enabled {
		op = .45
	}
	tc := p.text
	switch kind {
	case btnAccent:
		c := p.accent
		if down {
			c = c.alpha(.8)
		} else if hot {
			c = c.alpha(.9)
		}
		g.fillRound(x, y, w, h, rad, c.alpha(op))
		g.strokeRound(x, y, w, h, rad, u.d(1), gray(255, .08*op))
		tc = p.onAccent
	case btnSubtle, btnDanger:
		if down {
			g.fillRound(x, y, w, h, rad, p.subtleHover.alpha(.6))
		} else if hot {
			g.fillRound(x, y, w, h, rad, p.subtleHover)
		}
		if kind == btnDanger {
			tc = p.bad
		}
	default:
		c := p.ctl
		if down {
			c = p.ctlPress
		} else if hot {
			c = p.ctlHover
		}
		g.fillRound(x, y, w, h, rad, c.alpha(op))
		g.strokeRound(x, y, w, h, rad, u.d(1), p.ctlStroke.alpha(op))
		g.line(x+rad, y+h-u.d(.5), x+w-rad, y+h-u.d(.5), u.d(1), p.ctlStrokeBottom.alpha(op))
		if down {
			tc = p.text2
		}
	}
	g.text(label, fBody, x, y, w, h, tc.alpha(op), textOpts{align: 1, vcenter: true, ellipsis: true})
	if enabled {
		u.addHit(hit{id: id, x: x, y: y, w: w, h: h, click: click})
		u.focusable(id)
		u.focusRing(id, x, y, w, h, rad)
	}
}

// buttonW is a button's width for its label (at least min dips).
func (u *ui) buttonW(label string, min float32) float32 {
	w, _ := u.g.measure(label, fBody, 10000, false)
	w += u.d(24)
	if w < u.d(min) {
		w = u.d(min)
	}
	return w
}

// iconButton is a square, borderless button with an icon-font glyph.
func (u *ui) iconButton(id string, x, y, size float32, glyph rune, tip string, c rgba, enabled bool, click func()) {
	hot := enabled && u.hover == id
	if hot {
		a := float32(1)
		if u.pressed == id {
			a = .6
		}
		u.g.fillRound(x, y, size, size, u.d(4), u.p.subtleHover.alpha(a))
	}
	if !enabled {
		c = c.alpha(.45)
	}
	u.g.glyph(glyph, 16, x+size/2, y+size/2, c)
	if enabled {
		u.addHit(hit{id: id, x: x, y: y, w: size, h: size, click: click, tip: tip})
		u.focusable(id)
		u.focusRing(id, x, y, size, size, u.d(4))
	}
}

// textField draws an editable box.
func (u *ui) textField(id string, f *field, x, y, w, h float32) {
	u.fields[id] = f
	p := u.p
	g := &u.g
	focus := u.focus == id
	rad := u.d(4)
	bg := p.field
	if focus {
		bg = p.fieldFocus
	} else if u.hover == id {
		bg = p.ctlHover
	}
	g.fillRound(x, y, w, h, rad, bg)
	g.strokeRound(x, y, w, h, rad, u.d(1), p.ctlStroke)
	if focus {
		g.fillRect(x+rad/2, y+h-u.d(2), w-rad, u.d(2), p.accent)
	} else {
		g.fillRect(x+rad/2, y+h-u.d(1), w-rad, u.d(1), p.text3)
	}
	font := fBody
	if f.mono {
		font = fMono
	}
	in := u.d(10)
	tw := w - 2*in
	shown := f.display()
	rs := []rune(shown)
	if focus { // keep the caret in view
		cx := g.caretX(shown, font, u16Index(rs, f.caret))
		if cx-f.scrollX > tw-u.d(2) {
			f.scrollX = cx - tw + u.d(2)
		}
		if cx-f.scrollX < 0 {
			f.scrollX = cx
		}
	} else {
		f.scrollX = 0
	}
	g.pushClip(x+in-u.d(1), y, tw+u.d(2), h)
	if len(f.text) == 0 && f.placeholder != "" {
		g.text(f.placeholder, font, x+in, y, tw, h, p.text3, textOpts{vcenter: true})
	} else {
		if focus && f.anchor != f.caret {
			a, b := f.sel()
			xa := g.caretX(shown, font, u16Index(rs, a)) - f.scrollX
			xb := g.caretX(shown, font, u16Index(rs, b)) - f.scrollX
			g.fillRect(x+in+xa, y+u.d(6), xb-xa, h-u.d(12), p.accent.alpha(.4))
		}
		g.text(shown, font, x+in-f.scrollX, y, tw+f.scrollX+u.d(400), h, p.text, textOpts{vcenter: true})
	}
	if focus && u.caretOn {
		cx := g.caretX(shown, font, u16Index(rs, f.caret)) - f.scrollX
		g.fillRect(snap(x+in+cx), y+u.d(8), max(1, snap(u.d(1))), h-u.d(16), p.text)
	}
	g.popClip()
	u.addHit(hit{id: id, x: x, y: y, w: w, h: h, field: f})
	u.focusable(id)
}

func (u *ui) checkbox(x, y float32, on bool) {
	s := u.d(18)
	if on {
		u.g.fillRound(x, y, s, s, u.d(4), u.p.accent)
		u.g.glyph(0xE73E, 12, x+s/2, y+s/2, u.p.onAccent)
	} else {
		u.g.fillRound(x, y, s, s, u.d(4), u.p.field)
		u.g.strokeRound(x, y, s, s, u.d(4), u.d(1), u.p.text2)
	}
}

// segmented is a row of choices; the chosen one is filled.
func (u *ui) segmented(id string, x, y float32, labels []string, chosen int, pick func(int)) float32 {
	p := u.p
	h := u.d(32)
	ws := make([]float32, len(labels))
	total := float32(0)
	for i, l := range labels {
		tw, _ := u.g.measure(l, fBody, 1000, false)
		ws[i] = tw + u.d(24)
		total += ws[i]
	}
	x0 := x - total // right-aligned at x
	u.g.fillRound(x0, y, total, h, u.d(4), p.ctl)
	cx := x0
	for i, l := range labels {
		bid := id + "/" + l
		i := i
		if i == chosen {
			u.g.fillRound(cx+u.d(1), y+u.d(1), ws[i]-u.d(2), h-u.d(2), u.d(3), p.accent)
		} else if u.hover == bid {
			u.g.fillRound(cx+u.d(1), y+u.d(1), ws[i]-u.d(2), h-u.d(2), u.d(3), p.ctlHover)
		}
		c := p.text
		if i == chosen {
			c = p.onAccent
		}
		u.g.text(l, fBody, cx, y, ws[i], h, c, textOpts{align: 1, vcenter: true})
		if i > 0 && i != chosen && i-1 != chosen {
			u.g.fillRect(cx, y+u.d(6), u.d(1), h-u.d(12), p.ctlStroke)
		}
		u.addHit(hit{id: bid, x: cx, y: y, w: ws[i], h: h, click: func() { pick(i) }})
		u.focusable(bid)
		u.focusRing(bid, cx, y, ws[i], h, u.d(4))
		cx += ws[i]
	}
	u.g.strokeRound(x0, y, total, h, u.d(4), u.d(1), p.ctlStroke)
	return total
}

// scrollBar draws the area's thin bar when it has more than fits.
func (u *ui) scrollBar(a *scrollArea) {
	if a.content <= a.h+1 {
		return
	}
	th := a.h * a.h / a.content
	if th < u.d(24) {
		th = u.d(24)
	}
	ty := a.y + a.off/(a.content-a.h)*(a.h-th)
	wide := u.thumb == a || (u.mx >= a.x+a.w-u.d(12) && u.mx < a.x+a.w && u.my >= a.y && u.my < a.y+a.h)
	bw := u.d(3)
	if wide {
		bw = u.d(6)
	}
	u.g.fillRound(a.x+a.w-u.d(3)-bw, ty+u.d(2), bw, th-u.d(4), bw/2, u.p.text3.alpha(.8))
}

func (u *ui) area(id string) *scrollArea {
	a := u.areas[id]
	if a == nil {
		a = &scrollArea{}
		u.areas[id] = a
	}
	return a
}

// spinner draws a turning ring of dots.
func (u *ui) spinner(cx, cy, r float32) {
	u.animating = true
	for i := 0; i < 8; i++ {
		ang := float64(u.spin) + float64(i)*0.785
		a := float32(i+1) / 8
		u.g.fillCircle(cx+r*float32(cos(ang)), cy+r*float32(sin(ang)), u.d(2.2), u.p.accent.alpha(a))
	}
}
