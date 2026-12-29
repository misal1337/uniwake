//go:build windows && amd64

package main

import (
	"fmt"
	"strings"
	"time"
)

type btnSpec struct {
	id, label string
	kind      int
	enabled   bool
	click     func()
}

type dlgSpec struct {
	wide   bool // Add devices and Requirements: wider, fixed height
	title  string
	sub    string
	head   func(x, y, w float32) float32 // more of the header (the search box); returns its height
	body   func(x, y, w float32) float32 // returns the content's height
	left   []btnSpec
	right  []btnSpec
	status string // footer text on the left (Add devices' count)
}

// drawDialog draws a dialog over a scrim: header, scrolling body, footer with buttons.
func (u *ui) drawDialog(s dlgSpec) {
	g, p := &u.g, u.p
	W, H := float32(g.w), float32(g.h)
	top := u.d(32)
	g.fillRect(0, top, W, H-top, p.scrim)
	u.block()
	dw := min(u.d(460), W-u.d(40))
	if s.wide {
		dw = min(u.d(560), W-u.d(40))
	}
	pad := u.d(24)
	iw := dw - 2*pad

	// measure first
	g.dry = true
	headH := u.d(48)
	var subH float32
	if s.sub != "" {
		_, subH = g.measure(s.sub, fSmall, iw, true)
		headH += subH + u.d(10)
	}
	if s.head != nil {
		headH += s.head(0, 0, iw)
	}
	headH += u.d(6)
	bodyH := s.body(0, 0, iw)
	g.dry = false
	footH := u.d(64)
	maxH := H - top - u.d(32)
	dh := headH + bodyH + u.d(16) + footH
	if s.wide && dh > u.d(680) {
		dh = u.d(680)
	}
	u.dlgWantH = top + dh + u.d(32) // the window grows to fit the dialog while it's open
	if dh > maxH {
		dh = maxH
	}
	x, y := snap((W-dw)/2), snap(top+(H-top-dh)/2)

	u.shadow(x, y, dw, dh, u.d(8))
	g.fillRound(x, y, dw, dh, u.d(8), p.dialog)
	g.text(s.title, fTitle, x+pad, y+u.d(18), iw, u.d(28), p.text, textOpts{ellipsis: true})
	hy := y + u.d(48)
	if s.sub != "" {
		g.text(s.sub, fSmall, x+pad, hy, iw, subH+u.d(2), p.text2, textOpts{wrap: true})
		hy += subH + u.d(10)
	}
	if s.head != nil {
		hy += s.head(x+pad, hy, iw)
	}
	hy += u.d(6)

	a := u.area("dlg")
	a.x, a.y, a.w, a.h = x, hy, dw, y+dh-footH-hy
	a.content = bodyH + u.d(16)
	a.clamp()
	u.addHit(hit{id: "#dlgbody", x: x, y: hy, w: dw, h: a.h, scroll: a})
	g.pushClip(x, hy, dw, a.h)
	first := len(u.hits)
	s.body(x+pad, hy-a.off, iw)
	added := append([]hit{}, u.hits[first:]...)
	u.hits = u.hits[:first]
	for _, h := range added {
		u.clipHit(h, hy, hy+a.h)
	}
	g.popClip()
	u.scrollBar(a)

	// footer
	fy := y + dh - footH
	g.pushClip(x, fy, dw, footH)
	g.fillRound(x, y, dw, dh, u.d(8), p.bg)
	g.popClip()
	g.fillRect(x, fy, dw, u.d(1), p.divider)
	g.strokeRound(x, y, dw, dh, u.d(8), u.d(1), p.ctlStroke)
	by := fy + u.d(16)
	bx := x + pad
	for _, b := range s.left {
		bw := u.buttonW(b.label, 64)
		u.button(b.id, bx, by, bw, u.d(32), b.label, b.kind, b.enabled, b.click)
		bx += bw + u.d(8)
	}
	if s.status != "" {
		g.text(s.status, fBody, bx, by, x+dw-pad-bx, u.d(32), p.text2, textOpts{vcenter: true, ellipsis: true})
	}
	rx := x + dw - pad
	for i := len(s.right) - 1; i >= 0; i-- {
		b := s.right[i]
		bw := u.buttonW(b.label, 96)
		rx -= bw
		u.button(b.id, rx, by, bw, u.d(32), b.label, b.kind, b.enabled, b.click)
		rx -= u.d(8)
	}
}

// para draws wrapped rich text and returns its height.
func (u *ui) para(rs []textRun, f fontSpec, x, y, w float32, c rgba) float32 {
	_, h := u.g.measureRuns(rs, f, w, true)
	u.g.runs(rs, f, x, y, w, h+u.d(2), c, textOpts{wrap: true})
	return h
}

func (u *ui) label(s string, x, y, w float32) float32 {
	u.g.text(s, fBody, x, y, w, u.d(20), u.p.text, textOpts{ellipsis: true})
	return u.d(26)
}

func bold(s string) textRun  { return textRun{s: s, weight: 600} }
func plain(s string) textRun { return textRun{s: s} }

// ---- API key ----

type keyState struct {
	input, exp  field
	err         string
	busy        bool
	forgetArmed time.Time
}

func plusMonth() string { return time.Now().AddDate(0, 1, 0).Format("2006-01-02") }

func stepDate(f *field, days int) {
	d, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(f.String()), time.Local)
	if err != nil {
		d = time.Now()
	}
	f.set(d.AddDate(0, 0, days).Format("2006-01-02"))
}

func (u *ui) openKey() {
	k := u.st.Key
	u.key = keyState{}
	u.key.input = field{password: true, mono: true, placeholder: "Paste the key", max: 200, onEnter: u.saveKey}
	u.key.exp = field{date: true, placeholder: "YYYY-MM-DD", max: 10, onEnter: u.saveKey}
	if k.Expires != "" {
		u.key.exp.set(k.Expires)
	} else {
		u.key.exp.set(plusMonth())
	}
	u.openDialog("key")
	u.focus = "keyinput"
}

func (u *ui) saveKey() {
	key := strings.TrimSpace(u.key.input.String())
	if key == "" {
		u.key.err = "Paste the key first."
		return
	}
	u.key.busy, u.key.err = true, ""
	exp := strings.TrimSpace(u.key.exp.String())
	var out struct {
		Consoles int `json:"consoles"`
	}
	u.async(func() error {
		_, err := u.call("key", map[string]string{"key": key, "expires": exp}, &out)
		return err
	}, func(err error) {
		u.key.busy = false
		if err != nil {
			u.key.err = err.Error()
			return
		}
		u.key.input.set("")
		u.dialog, u.focus = "", ""
		u.showToast(fmt.Sprintf("Key saved. It can see %d %s.", out.Consoles, plural(out.Consoles, "console", "consoles")), false)
		u.loadState()
		if len(u.st.Devices) == 0 {
			u.openAdd()
		}
	})
}

func (u *ui) drawKey() {
	p := u.p
	k := u.st.Key
	saveLabel := "Save key"
	if k.Set {
		saveLabel = "Save new key"
	}
	if u.key.busy {
		saveLabel = "Checking…"
	}
	u.drawDialog(dlgSpec{
		title: "Site Manager API key",
		body: func(x, y, w float32) float32 {
			y0 := y
			if k.Set {
				when := "no expiry date set"
				if k.DaysLeft != nil {
					switch d := *k.DaysLeft; {
					case d < 0:
						when = "expired on " + fmtDate(k.Expires)
					case d == 0:
						when = "expires on " + fmtDate(k.Expires) + " (today)"
					default:
						when = fmt.Sprintf("expires on %s (in %d %s)", fmtDate(k.Expires), d, plural(d, "day", "days"))
					}
				}
				fw := u.buttonW("Forget key", 64)
				label := "Forget key"
				if time.Since(u.key.forgetArmed) < 4*time.Second {
					label = "Click again to forget"
					fw = u.buttonW(label, 64)
				}
				tw := w - fw - u.d(28)
				h1 := u.g.measureRunsH([]textRun{plain("Current key "), bold("…" + k.Hint), plain(", " + when + ".")}, fBody, tw)
				_, h2 := u.g.measure("Stored in: "+k.Store, fSmall, tw, true)
				bh := h1 + h2 + u.d(20)
				u.g.fillRound(x, y, w, bh, u.d(8), p.card)
				u.g.strokeRound(x, y, w, bh, u.d(8), u.d(1), p.cardStroke)
				u.para([]textRun{plain("Current key "), bold("…" + k.Hint), plain(", " + when + ".")}, fBody, x+u.d(14), y+u.d(10), tw, p.text)
				u.g.text("Stored in: "+k.Store, fSmall, x+u.d(14), y+u.d(10)+h1, tw, h2+u.d(2), p.text2, textOpts{wrap: true})
				u.button("keyforget", x+w-fw-u.d(6), y+(bh-u.d(32))/2, fw, u.d(32), label, btnDanger, true, u.forgetKey)
				y += bh + u.d(12)
			}
			y += u.para([]textRun{plain("Sign in at "), bold("unifi.ui.com"), plain(", open "), bold("Settings → API Keys"),
				plain(" (Site Manager API) and create a key. Its account must be an owner or admin of the consoles. Paste it here; it is checked with UniFi and then stored encrypted for your Windows account.")},
				fBody, x, y, w, p.text2) + u.d(14)
			y += u.label("API key", x, y, w)
			u.textField("keyinput", &u.key.input, x, y, w, u.d(32))
			y += u.d(32) + u.d(12)
			y += u.label("Expires on", x, y, w)
			u.textField("keyexp", &u.key.exp, x, y, u.d(170), u.d(32))
			if k.Set {
				bw := u.buttonW("Save date", 64)
				u.button("keydate", x+u.d(182), y, bw, u.d(32), "Save date", btnNormal, true, u.saveExpiry)
			}
			y += u.d(32) + u.d(6)
			y += u.para([]textRun{plain("UniFi doesn't report when a key expires, so the date you enter is used for the reminder. Up and Down change the day.")}, fSmall, x, y, w, p.text2)
			if u.key.err != "" {
				y += u.d(12)
				y += u.para([]textRun{plain(u.key.err)}, fBody, x, y, w, p.bad)
			}
			return y - y0
		},
		right: []btnSpec{
			{"keycancel", "Cancel", btnNormal, true, func() { u.dialog, u.focus = "", "" }},
			{"keysave", saveLabel, btnAccent, !u.key.busy, u.saveKey},
		},
	})
}

// measureRunsH is the wrapped height of rich text in width w.
func (g *gfx) measureRunsH(rs []textRun, f fontSpec, w float32) float32 {
	_, h := g.measureRuns(rs, f, w, true)
	return h
}

func (u *ui) saveExpiry() {
	exp := strings.TrimSpace(u.key.exp.String())
	u.async(func() error {
		_, err := u.call("expiry", map[string]string{"expires": exp}, nil)
		return err
	}, func(err error) {
		if err != nil {
			u.key.err = err.Error()
			return
		}
		u.dialog, u.focus = "", ""
		u.showToast("Expiry date saved.", false)
		u.loadState()
	})
}

func (u *ui) forgetKey() {
	if time.Since(u.key.forgetArmed) > 4*time.Second { // a second click confirms
		u.key.forgetArmed = time.Now()
		time.AfterFunc(4100*time.Millisecond, func() { uiDo(func() {}) })
		return
	}
	u.async(func() error {
		_, err := u.call("forget", map[string]any{}, nil)
		return err
	}, func(err error) {
		if err != nil {
			u.key.err = err.Error()
			return
		}
		u.dialog, u.focus = "", ""
		u.loadState()
	})
}

// ---- Add devices ----

type addState struct {
	search  field
	loading bool
	err     string
	data    []ConsoleView
	picked  map[string]uiDevice
	order   []string
	open    map[string]bool // "probably can't be woken" sections opened
	saving  bool
}

func (u *ui) openAdd() {
	u.add = addState{picked: map[string]uiDevice{}, open: map[string]bool{}, loading: true}
	u.add.search = field{placeholder: "Search by name, IP or MAC", max: 100}
	for _, d := range u.st.Devices {
		u.add.picked[d.ID] = d
		u.add.order = append(u.add.order, d.ID)
	}
	u.openDialog("add")
	u.focus = "addsearch"
	var data []ConsoleView
	u.async(func() error {
		_, err := u.call("discover", nil, &data)
		return err
	}, func(err error) {
		u.add.loading = false
		if err != nil {
			u.add.err = err.Error()
			if isUnauthorized(err) {
				u.loadState()
			}
			return
		}
		u.add.data = data
	})
}

func (u *ui) saveAdd() {
	var list []uiDevice
	for _, d := range u.st.Devices { // keep the main window's order; new ones go at the end
		if _, ok := u.add.picked[d.ID]; ok {
			list = append(list, d)
		}
	}
	for _, id := range u.add.order {
		d, ok := u.add.picked[id]
		if !ok {
			continue
		}
		dup := false
		for _, x := range list {
			if x.ID == id {
				dup = true
			}
		}
		if !dup {
			list = append(list, d)
		}
	}
	u.add.saving = true
	go func() {
		uiDo(func() {
			u.saveDevices(list, func(err error) {
				u.add.saving = false
				if err != nil {
					u.showToast(err.Error(), true)
					return
				}
				u.dialog, u.focus = "", ""
			})
		})
	}()
}

func (u *ui) toggleAdd(id string, d uiDevice) {
	if _, ok := u.add.picked[id]; ok {
		delete(u.add.picked, id)
		return
	}
	u.add.picked[id] = d
	u.add.order = append(u.add.order, id)
}

func (u *ui) drawAdd() {
	p := u.p
	n := len(u.add.picked)
	count := "None selected"
	if n > 0 {
		count = fmt.Sprintf("%d %s selected", n, plural(n, "device", "devices"))
	}
	u.drawDialog(dlgSpec{
		wide:  true,
		title: "Add devices",
		sub:   "Wired devices your consoles report through UniFi Site Manager. Tick the ones you want to wake from this window.",
		head: func(x, y, w float32) float32 {
			u.textField("addsearch", &u.add.search, x, y, w, u.d(32))
			return u.d(36)
		},
		body: func(x, y, w float32) float32 {
			y0 := y
			switch {
			case u.add.loading:
				u.spinner(x+w/2, y+u.d(60), u.d(12))
				u.g.text("Asking your consoles through UniFi Site Manager…", fBody, x, y+u.d(84), w, u.d(20), p.text2, textOpts{align: 1})
				return u.d(120)
			case u.add.err != "":
				return u.para([]textRun{plain(u.add.err)}, fBody, x, y+u.d(8), w, p.bad) + u.d(16)
			}
			q := strings.ToLower(strings.TrimSpace(u.add.search.String()))
			for _, c := range u.add.data {
				meta := strings.Join(nonEmpty(c.Model, prefixed("Network ", c.NetworkVer)), " · ")
				u.g.runs([]textRun{bold(c.Name), {s: "  " + meta, color: p.text2, weight: 400}}, fBody, x, y+u.d(8), w, u.d(20), p.text, textOpts{ellipsis: true})
				y += u.d(34)
				if c.NetworkVer != "" && !wakeSupported(c.NetworkVer) {
					y += u.para([]textRun{plain("This console has UniFi Network " + c.NetworkVer + ". Wake-on-LAN needs 11.1.58 or newer, so update UniFi Network on it first.")}, fSmall, x, y, w, p.warn) + u.d(8)
				}
				if c.Error != "" {
					y += u.para([]textRun{plain(c.Error)}, fBody, x, y, w, p.bad) + u.d(14)
					continue
				}
				for _, s := range c.Sites {
					if len(c.Sites) > 1 {
						u.g.text(s.Name, fSmall, x, y, w, u.d(18), p.text2, textOpts{ellipsis: true})
						y += u.d(22)
					}
					if s.Error != "" {
						y += u.para([]textRun{plain(s.Error)}, fBody, x, y, w, p.bad) + u.d(12)
						continue
					}
					var good, doubt []Host
					for _, h := range s.Hosts {
						if q != "" && !matches(q, h.Name, h.Hostname, h.IP, h.MAC, h.Vendor) {
							continue
						}
						if h.Doubt != "" {
							doubt = append(doubt, h)
						} else {
							good = append(good, h)
						}
					}
					if len(good) == 0 && len(doubt) == 0 {
						msg := "No wired clients."
						if q != "" {
							msg = "No matches."
						}
						u.g.text(msg, fBody, x+u.d(12), y, w, u.d(40), p.text2, textOpts{vcenter: true})
						y += u.d(48)
						continue
					}
					if len(good) > 0 {
						y = u.hostRows(c, s, good, x, y, w) + u.d(8)
					}
					if len(doubt) > 0 {
						key := c.ID + "/" + s.Ref
						open := u.add.open[key] || q != ""
						sid := "doubt/" + key
						chev := rune(0xE76C)
						if open {
							chev = 0xE70D
						}
						hc := p.text2
						if u.hover == sid {
							hc = p.text
						}
						u.g.glyph(chev, 10, x+u.d(8), y+u.d(14), hc)
						u.g.text(fmt.Sprintf("Probably can't be woken (%d)", len(doubt)), fSmall, x+u.d(20), y, w-u.d(20), u.d(28), hc, textOpts{vcenter: true})
						u.addHit(hit{id: sid, x: x, y: y, w: w, h: u.d(28), click: func() { u.add.open[key] = !u.add.open[key] }})
						u.focusable(sid)
						u.focusRing(sid, x, y, w, u.d(28), u.d(4))
						y += u.d(32)
						if open {
							y += u.para([]textRun{plain("UniFi lists these as wired, but they look like Wi-Fi devices. UniFi can record a Wi-Fi device as wired if it saw it on a cable port first (for example while an access point was restarting or updating), or if it sits behind a non-UniFi access point. Wake-on-LAN can't reach a phone or tablet, and rarely a laptop on Wi-Fi.")}, fSmall, x, y, w, p.text2) + u.d(8)
							y = u.hostRows(c, s, doubt, x, y, w) + u.d(8)
						}
					}
				}
				y += u.d(8)
			}
			if len(u.add.data) == 0 {
				y += u.para([]textRun{plain("The key's account has no consoles running UniFi Network.")}, fBody, x, y+u.d(8), w, p.text2)
			}
			return y - y0
		},
		status: count,
		right: []btnSpec{
			{"addcancel", "Cancel", btnNormal, true, func() { u.dialog, u.focus = "", "" }},
			{"addsave", "Save", btnAccent, !u.add.saving && !u.add.loading, u.saveAdd},
		},
	})
}

func nonEmpty(v ...string) []string {
	var out []string
	for _, s := range v {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func prefixed(pre, s string) string {
	if s == "" {
		return ""
	}
	return pre + s
}

func matches(q string, v ...string) bool {
	for _, s := range v {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

// hostRows draws a card of clients with tick boxes; returns where it ends.
func (u *ui) hostRows(c ConsoleView, s SiteView, hosts []Host, x, y, w float32) float32 {
	g, p := &u.g, u.p
	type row struct {
		h    Host
		note string
		ht   float32
	}
	rows := make([]row, len(hosts))
	total := float32(0)
	tw := w - u.d(12+18+12+32+12+12)
	for i, h := range hosts {
		why := ""
		switch h.Doubt {
		case "private-mac":
			why = "Uses a private Wi-Fi address, so it's most likely a phone, tablet or laptop on Wi-Fi"
		case "mobile":
			why = "Looks like a phone or tablet"
		}
		port := ""
		if h.SharedPort > 0 && h.Uplink != "" && h.UplinkPort > 0 {
			port = fmt.Sprintf("Last seen on port %d of %s, shared with %d other %s", h.UplinkPort, h.Uplink, h.SharedPort, plural(h.SharedPort, "device", "devices"))
		}
		note := strings.Join(nonEmpty(why, port), ". ")
		ht := u.d(48)
		if note != "" {
			_, nh := g.measure(note, fSmall, tw, true)
			ht += nh
		}
		rows[i] = row{h, note, ht}
		total += ht
	}
	g.fillRound(x, y, w, total, u.d(8), p.card)
	g.strokeRound(x, y, w, total, u.d(8), u.d(1), p.cardStroke)
	for i, r := range rows {
		h := r.h
		id := c.ID + "/" + s.Ref + "/" + h.MAC
		rid := "addrow/" + id
		if u.hover == rid {
			g.fillRound(x+u.d(1), y+u.d(1), w-u.d(2), r.ht-u.d(2), u.d(7), p.rowHover)
		}
		if i > 0 {
			g.fillRect(x, y, w, u.d(1), p.divider)
		}
		_, on := u.add.picked[id]
		cx := x + u.d(12)
		u.checkbox(cx, y+u.d(15), on)
		px := cx + u.d(18) + u.d(12)
		u.devicePicture(h.Img, px, y+u.d(8), int(u.d(32)+.5))
		dot := p.text3
		if h.Online {
			dot = p.good
		}
		g.fillCircle(px+u.d(29), y+u.d(37), u.d(6), p.dialog)
		g.fillCircle(px+u.d(29), y+u.d(37), u.d(4.5), dot)
		lx := px + u.d(32) + u.d(12)
		label := firstNonEmpty(h.Name, h.Hostname, h.MAC)
		state := "Online"
		if !h.Online {
			state = "Offline · " + agoWords(h.LastSeen)
		}
		host := ""
		if h.Name != "" && h.Hostname != "" && h.Hostname != h.Name {
			host = h.Hostname
		}
		sub := strings.Join(nonEmpty(state, h.IP, h.MAC, host, h.Network), " · ")
		g.text(label, fBody, lx, y+u.d(6), tw, u.d(20), p.text, textOpts{ellipsis: true})
		g.text(sub, fSmall, lx, y+u.d(26), tw, u.d(18), p.text2, textOpts{ellipsis: true})
		if r.note != "" {
			g.text(r.note, fSmall, lx, y+u.d(44), tw, r.ht-u.d(46), p.warn, textOpts{wrap: true})
		}
		dev := uiDevice{ID: id, Console: c.ID, ConsoleName: c.Name, Site: s.Ref, MAC: h.MAC, Name: label, Img: h.Img}
		u.addHit(hit{id: rid, x: x, y: y, w: w, h: r.ht, click: func() { u.toggleAdd(id, dev) }})
		u.focusable(rid)
		u.focusRing(rid, x, y, w, r.ht, u.d(6))
		y += r.ht
	}
	return y
}

// ---- Appearance ----

func (u *ui) drawLook() {
	p := u.p
	c := loadConfigCached()
	theme := map[string]int{"": 0, "light": 1, "dark": 2}[c.Theme]
	bd := map[string]int{"mica": 0, "acrylic": 1, "none": 2}[backdropOf(c)]
	set := func(themeV, backdropV string) {
		u.async(func() error {
			_, err := u.call("look", map[string]string{"theme": themeV, "backdrop": backdropV}, nil)
			cfgCache.at = time.Time{}
			return err
		}, func(err error) {
			if err != nil {
				u.showToast(err.Error(), true)
			}
			u.loadState()
		})
	}
	themes := []string{"system", "light", "dark"}
	backdrops := []string{"mica", "acrylic", "none"}
	u.drawDialog(dlgSpec{
		title: "Appearance",
		body: func(x, y, w float32) float32 {
			y0 := y
			row := func(title, sub string, labels []string, chosen int, pick func(int), id string) {
				sw := float32(0)
				for _, l := range labels {
					lw, _ := u.g.measure(l, fBody, 1000, false)
					sw += lw + u.d(24)
				}
				tw := w - sw - u.d(16)
				_, sh := u.g.measure(sub, fSmall, tw, true)
				u.g.text(title, fBody, x, y+u.d(4), tw, u.d(20), p.text, textOpts{ellipsis: true})
				u.g.text(sub, fSmall, x, y+u.d(24), tw, sh+u.d(2), p.text2, textOpts{wrap: true})
				u.segmented(id, x+w, y+u.d(6), labels, chosen, pick)
				rh := u.d(28) + sh
				if rh < u.d(44) {
					rh = u.d(44)
				}
				y += rh + u.d(8)
			}
			row("Theme", "Light, dark, or the same as your system.", []string{"System", "Light", "Dark"}, theme,
				func(i int) { set(themes[i], backdrops[bd]) }, "seg/theme")
			u.g.fillRect(x, y-u.d(6), w, u.d(1), p.divider)
			row("Window background", "What shows behind the window.", []string{"Mica", "Acrylic", "Solid"}, bd,
				func(i int) { set(themes[theme], backdrops[i]) }, "seg/backdrop")
			y += u.para([]textRun{plain("Mica tints the window with your desktop wallpaper. Acrylic is a frosted blur of what's behind the window. Solid is a plain background. Text is equally sharp on all three.")}, fSmall, x, y, w, p.text2)
			return y - y0
		},
		right: []btnSpec{{"lookdone", "Done", btnAccent, true, func() { u.dialog, u.focus = "", "" }}},
	})
}

// ---- Updates ----

type updState struct {
	info       *UpdateInfo
	checking   bool
	installing bool
	err        string
}

func (s *updState) label() string {
	if s.info != nil && s.info.Newer {
		return "Update to v" + s.info.Latest
	}
	return "Check for updates"
}

func (u *ui) checkUpdates() {
	u.upd.err, u.upd.checking = "", true
	u.openDialog("upd")
	var info UpdateInfo
	u.async(func() error {
		_, err := u.call("update", map[string]string{"action": "check"}, &info)
		return err
	}, func(err error) {
		u.upd.checking = false
		if err != nil {
			u.upd.err = err.Error()
			return
		}
		u.upd.info = &info
	})
}

func (u *ui) drawUpd() {
	p := u.p
	s := &u.upd
	text := ""
	switch {
	case s.checking:
		text = "Checking GitHub for a newer version…"
	case s.info == nil:
		text = "Uniwake v" + u.st.Version + " is installed."
	case s.info.None:
		text = "Uniwake v" + s.info.Current + " is installed. No releases have been published on GitHub yet."
	case !s.info.Newer:
		text = "You're up to date: Uniwake v" + s.info.Current + " is the newest version."
	case s.installing:
		text = "Installing version " + s.info.Latest + "…"
	default:
		text = "Version " + s.info.Latest + " is available (you have " + s.info.Current + ")."
		if s.info.CanInstall {
			text += " Install it now: the app restarts in the new version."
		} else {
			text += " Download it from the release page."
		}
	}
	var left, right []btnSpec
	if s.info != nil && !s.info.None {
		left = append(left, btnSpec{"updpage", "Open release page", btnNormal, true, func() {
			go u.call("update", map[string]string{"action": "page"}, nil)
		}})
	}
	right = append(right, btnSpec{"updclose", "Close", btnNormal, true, func() { u.dialog, u.focus = "", "" }})
	if s.info != nil && s.info.Newer && s.info.CanInstall {
		label := "Install update"
		if s.installing {
			label = "Downloading…"
		}
		right = append(right, btnSpec{"updinstall", label, btnAccent, !s.installing, u.installUpdate})
	}
	u.drawDialog(dlgSpec{
		title: "Updates",
		body: func(x, y, w float32) float32 {
			y0 := y
			if s.checking {
				u.spinner(x+u.d(10), y+u.d(10), u.d(7))
				y += u.para([]textRun{plain(text)}, fBody, x+u.d(28), y, w-u.d(28), p.text2)
			} else {
				y += u.para([]textRun{plain(text)}, fBody, x, y, w, p.text2)
			}
			if s.info != nil && s.info.Newer && s.info.Notes != "" {
				y += u.d(12)
				_, nh := u.g.measure(s.info.Notes, fSmall, w-u.d(24), true)
				u.g.fillRound(x, y, w, nh+u.d(20), u.d(8), p.card)
				u.g.strokeRound(x, y, w, nh+u.d(20), u.d(8), u.d(1), p.cardStroke)
				u.g.text(s.info.Notes, fSmall, x+u.d(12), y+u.d(10), w-u.d(24), nh+u.d(2), p.text, textOpts{wrap: true})
				y += nh + u.d(20)
			}
			if s.err != "" {
				y += u.d(12)
				y += u.para([]textRun{plain(s.err)}, fBody, x, y, w, p.bad)
			}
			return y - y0
		},
		left:  left,
		right: right,
	})
}

func (u *ui) installUpdate() {
	u.upd.installing, u.upd.err = true, ""
	u.async(func() error {
		_, err := u.call("update", map[string]string{"action": "install"}, nil)
		return err
	}, func(err error) {
		if err != nil {
			u.upd.installing = false
			u.upd.err = err.Error()
		}
		// on success the core closes this window and starts the new version
	})
}

// ---- Remote Desktop ----

// The monitor button on a row connects straight away once a PC has its details, or asks which way when
// it has several (openWays); the details are set up and changed from the row's … menu (or the monitor
// button, the first time). The dialog edits all of the PC's ways at once and Save keeps them together.

type rdpWay struct {
	from                         int // the saved way it is, or was copied from (its password is kept); -1: none
	name, host, port, user, pass field
	blank                        bool // the account has no password
}

func (w *rdpWay) label() string {
	return RDPEntry{Name: cleanWayName(w.name.String()), Host: w.host.String()}.label()
}

type rdpState struct {
	id            string
	set           bool // there are saved details
	ways          []*rdpWay
	cur           int // the way shown
	loading, busy bool
	err           string
	forgetArmed   time.Time
	ask           string    // the other PC on the same address, when connect asked for this one's password
	connect       *uiDevice // connect to it once saved
}

func (u *ui) openRDP(id string) { u.openRDPWay(id, 0) }

func (u *ui) openRDPWay(id string, way int) {
	u.rdp = rdpState{id: id, loading: true}
	u.openDialog("rdp")
	var r struct {
		Set  bool      `json:"set"`
		Ways []rdpView `json:"ways"`
	}
	u.async(func() error {
		_, err := u.call("rdp", map[string]string{"action": "get", "id": id}, &r)
		return err
	}, func(err error) {
		s := &u.rdp
		s.loading = false
		s.set = r.Set
		for i, v := range r.Ways {
			s.ways = append(s.ways, u.rdpWayFrom(i, v))
		}
		if len(s.ways) == 0 {
			s.ways = []*rdpWay{u.newRDPWay()}
		}
		if way < len(s.ways) {
			s.cur = way
		}
		if err != nil {
			s.err = err.Error()
			return
		}
		u.focus = "rdphost"
		if s.ask != "" {
			u.focus = "rdppass"
		}
	})
}

// askRDPPassword opens the details of a PC that shares its address with another, at its password, and
// connects once it's saved.
func (u *ui) askRDPPassword(d uiDevice, way int, other string) {
	u.openRDPWay(d.ID, way)
	u.rdp.ask, u.rdp.connect = other, &d
}

func (u *ui) newRDPWay() *rdpWay {
	return &rdpWay{
		from: -1,
		name: field{max: 24, onEnter: u.rdpSave},
		host: field{mono: true, placeholder: "100.64.0.10 or pc.example.com", max: 253, onEnter: u.rdpSave},
		port: field{mono: true, placeholder: "3389", max: 5, onEnter: u.rdpSave},
		user: field{placeholder: `name, PC\name or you@outlook.com`, max: 256, onEnter: u.rdpSave},
		pass: field{password: true, max: 512, onEnter: u.rdpSave},
	}
}

func (u *ui) rdpWayFrom(i int, v rdpView) *rdpWay {
	w := u.newRDPWay()
	w.from = i
	w.name.set(v.Name)
	w.host.set(v.Host)
	if v.Port != 3389 {
		w.port.set(fmt.Sprint(v.Port))
	}
	w.user.set(v.User)
	w.blank = v.Blank
	if v.HasPassword {
		w.pass.placeholder = "Saved: leave empty to keep it"
	}
	return w
}

// rdpAddWay adds a way with the login of the one shown (it's the same PC), for another address.
func (u *ui) rdpAddWay() {
	s := &u.rdp
	if s.busy || len(s.ways) >= maxRDPWays {
		return
	}
	o, w := s.ways[s.cur], u.newRDPWay()
	w.from, w.blank = o.from, o.blank
	w.user.set(o.user.String())
	w.pass.set(o.pass.String())
	if o.pass.placeholder != "" {
		w.pass.placeholder = "Same as " + o.label() + ": leave empty to use it"
	}
	s.ways = append(s.ways, w)
	s.cur, s.err = len(s.ways)-1, ""
	u.focus = "rdphost"
}

// rdpRemoveWay takes the way shown out of the dialog; Save makes it final.
func (u *ui) rdpRemoveWay() {
	s := &u.rdp
	if s.busy || len(s.ways) < 2 {
		return
	}
	s.ways = append(s.ways[:s.cur:s.cur], s.ways[s.cur+1:]...)
	s.cur, s.err = min(s.cur, len(s.ways)-1), ""
	u.focus = ""
}

func (u *ui) rdpSave() {
	s := &u.rdp
	if s.busy || s.loading {
		return
	}
	s.busy, s.err = true, ""
	in := make([]rdpWayIn, len(s.ways))
	for i, w := range s.ways {
		in[i] = rdpWayIn{From: w.from, Name: w.name.String(), Host: w.host.String(), Port: w.port.String(), User: w.user.String(), Password: w.pass.String(), Blank: w.blank}
	}
	id, cur := s.id, s.cur
	var r struct {
		Ways []rdpView `json:"ways"`
	}
	u.async(func() error {
		_, err := u.call("rdp", map[string]any{"action": "save", "id": id, "ways": in}, &r)
		return err
	}, func(err error) {
		s.busy = false
		if err != nil {
			s.err = err.Error()
			return
		}
		for _, w := range s.ways {
			w.pass.set("")
		}
		u.dialog, u.focus = "", ""
		u.loadState()
		if d := s.connect; d != nil {
			s.connect = nil
			d.RDPWays = nil
			for _, v := range r.Ways {
				d.RDPWays = append(d.RDPWays, wayRef{v.Label, v.Address})
			}
			u.rdpConnect(*d, cur)
			return
		}
		if len(r.Ways) > 1 {
			u.showToast(fmt.Sprintf("Saved. Click the monitor button to choose between the %d ways to connect.", len(r.Ways)), false)
			return
		}
		u.showToast("Saved. Click the monitor button to connect to "+r.Ways[0].Address+".", false)
	})
}

// rdpConnect starts Remote Desktop to a PC whose details are saved, one of its ways.
func (u *ui) rdpConnect(d uiDevice, way int) {
	to := d.RDP
	if way < len(d.RDPWays) {
		to = d.RDPWays[way].Address
	}
	u.rdpBusy[d.ID] = true
	var r struct {
		Note         string `json:"note"`
		NeedPassword bool   `json:"needPassword"`
		Other        string `json:"other"`
	}
	u.async(func() error {
		_, err := u.call("rdp", map[string]any{"action": "connect", "id": d.ID, "way": way, "ask": "1"}, &r)
		return err
	}, func(err error) {
		delete(u.rdpBusy, d.ID)
		switch {
		case err != nil:
			u.showToast(err.Error(), true)
		case r.NeedPassword:
			u.askRDPPassword(d, way, r.Other)
		case r.Note != "":
			u.showToast("Opening Remote Desktop to "+to+"… "+r.Note, false)
		case d.Known && !d.Online:
			u.showToast("Opening Remote Desktop to "+to+"… UniFi sees this PC as offline: wake it first if it doesn't connect.", false)
		default:
			u.showToast("Opening Remote Desktop to "+to+"…", false)
		}
	})
}

func (u *ui) rdpForget() {
	s := &u.rdp
	if time.Since(s.forgetArmed) > 4*time.Second {
		s.forgetArmed = time.Now()
		time.AfterFunc(4100*time.Millisecond, func() { uiDo(func() {}) })
		return
	}
	u.async(func() error {
		_, err := u.call("rdp", map[string]string{"action": "forget", "id": s.id}, nil)
		return err
	}, func(err error) {
		if err != nil {
			s.err = err.Error()
			return
		}
		u.dialog, u.focus = "", ""
		u.showToast("Remote Desktop details removed.", false)
		u.loadState()
	})
}

func (u *ui) drawRDP() {
	p := u.p
	s := &u.rdp
	name := ""
	for _, d := range u.st.Devices {
		if d.ID == s.id {
			name = d.Name
		}
	}
	var left, right []btnSpec
	cancel := btnSpec{"rdpcancel", "Cancel", btnNormal, true, func() { u.dialog, u.focus = "", "" }}
	if s.loading {
		right = []btnSpec{cancel}
	} else {
		if len(s.ways) > 1 {
			left = []btnSpec{{"rdpremove", "Remove " + s.ways[s.cur].label(), btnDanger, !s.busy, u.rdpRemoveWay}}
		} else if s.set {
			label := "Forget"
			if time.Since(s.forgetArmed) < 4*time.Second {
				label = "Click again to forget"
			}
			left = []btnSpec{{"rdpforget", label, btnDanger, !s.busy, u.rdpForget}}
		}
		save := "Save"
		if s.connect != nil {
			save = "Save and connect"
		}
		right = []btnSpec{cancel, {"rdpsave", save, btnAccent, !s.busy, u.rdpSave}}
	}
	u.drawDialog(dlgSpec{
		title: "Remote Desktop",
		sub:   name,
		body: func(x, y, w float32) float32 {
			y0 := y
			switch {
			case s.loading:
				u.spinner(x+w/2, y+u.d(20), u.d(8))
				y += u.d(44)
			default:
				if s.ask != "" {
					y += u.para([]textRun{bold(s.ask), plain(" uses the same address, and Windows remembers only one password per address, so its "), bold("Remember me"), plain(" can't keep both. Enter this PC's password once, or tick "), bold("This account has no password"), plain(": Uniwake keeps the login for each PC and signs in directly from now on.")}, fBody, x, y, w, p.text) + u.d(14)
				}
				y += u.para([]textRun{plain("Opens Windows' own "), bold("Remote Desktop Connection"), plain(". The PC needs Remote Desktop switched on (Windows Pro or higher) and a way to reach it from here.")}, fBody, x, y, w, p.text2) + u.d(14)
				w1 := s.ways[s.cur]
				y += u.rdpWayTabs(x, y, w) + u.d(12)
				y += u.label("Name", x, y, w)
				w1.name.placeholder = "DDNS, LAN, Tailscale…"
				if l := autoLabel(w1.host.String()); l != "New" {
					w1.name.placeholder = l
				}
				u.textField("rdpname", &w1.name, x, y, w, u.d(32))
				y += u.d(44)
				y += u.label("Address: Tailscale IP, static IP or DDNS name", x, y, w)
				pw := u.d(84)
				u.textField("rdphost", &w1.host, x, y, w-pw-u.d(8), u.d(32))
				u.textField("rdpport", &w1.port, x+w-pw, y, pw, u.d(32))
				y += u.d(44)
				y += u.label("User name", x, y, w)
				u.textField("rdpuser", &w1.user, x, y, w, u.d(32))
				y += u.d(44)
				if !w1.blank {
					y += u.label("Password", x, y, w)
					u.textField("rdppass", &w1.pass, x, y, w, u.d(32))
					y += u.d(42)
				}
				// No password: the account signs in with an empty one (Windows' own Remember me keeps only
				// one login per address, so Uniwake hands it this one before each connection).
				u.checkbox(x, y+u.d(1), w1.blank)
				u.g.text("This account has no password", fBody, x+u.d(28), y, w-u.d(28), u.d(20), p.text, textOpts{})
				u.addHit(hit{id: "rdpblank", x: x, y: y - u.d(4), w: w, h: u.d(28), click: func() {
					w1.blank = !w1.blank
					if w1.blank {
						w1.pass.set("")
						u.focus = ""
					} else {
						u.focus = "rdppass"
					}
				}})
				u.focusable("rdpblank")
				u.focusRing("rdpblank", x-u.d(4), y-u.d(4), w+u.d(8), u.d(28), u.d(4))
				y += u.d(32)
				if w1.blank {
					y += u.para([]textRun{plain("When you connect, Uniwake gives Windows this user name with an empty password, so Remote Desktop signs in without asking.")}, fSmall, x, y, w, p.text2)
				} else {
					y += u.para([]textRun{plain("The password is saved encrypted for your Windows account (DPAPI) and never shown again. When you connect, it is handed to Windows' Credential Manager for Remote Desktop.")}, fSmall, x, y, w, p.text2)
				}
			}
			if s.err != "" {
				y += u.d(10)
				y += u.para([]textRun{plain(s.err)}, fBody, x, y, w, p.bad)
			}
			return y - y0
		},
		left:  left,
		right: right,
	})
}

// rdpWayTabs draws the PC's ways to connect as a row of buttons (wrapped when they need more room),
// the one shown filled, with Add at the end; it returns the height.
func (u *ui) rdpWayTabs(x, y, w float32) float32 {
	p, s := u.p, &u.rdp
	h, gap := u.d(28), u.d(6)
	cx, cy := x, y
	tab := func(id, label string, on bool, click func()) {
		tw, _ := u.g.measure(label, fBody, 10000, false)
		tw = min(tw+u.d(24), w)
		if cx > x && cx+tw > x+w {
			cx, cy = x, cy+h+gap
		}
		bg, c := p.ctl, p.text
		if on {
			bg, c = p.accent, p.onAccent
		} else if u.hover == id {
			bg = p.ctlHover
		}
		u.g.fillRound(cx, cy, tw, h, h/2, bg)
		if !on {
			u.g.strokeRound(cx, cy, tw, h, h/2, u.d(1), p.ctlStroke)
		}
		u.g.text(label, fBody, cx, cy, tw, h, c, textOpts{align: 1, vcenter: true, ellipsis: true})
		u.addHit(hit{id: id, x: cx, y: cy, w: tw, h: h, click: click})
		u.focusable(id)
		u.focusRing(id, cx, cy, tw, h, h/2)
		cx += tw + gap
	}
	for i, way := range s.ways {
		tab(fmt.Sprintf("rdpway/%d", i), way.label(), i == s.cur, func() { s.cur = i })
	}
	if len(s.ways) < maxRDPWays {
		label := "+ Add"
		if len(s.ways) == 1 {
			label = "+ Add another way to connect"
		}
		tab("rdpwayadd", label, false, u.rdpAddWay)
	}
	return cy + h - y
}

// ---- Remote Desktop backup ----

type rdpBackupState struct {
	restore     bool
	pass, pass2 field
	busy        bool
	err, result string
}

func (u *ui) openRDPBackup() {
	u.bak = rdpBackupState{}
	u.bakFields()
	u.openDialog("rdpbak")
	u.focus = "bakpass"
}

func (u *ui) bakFields() {
	u.bak.pass = field{password: true, max: 512, onEnter: u.rdpBackupGo}
	u.bak.pass2 = field{password: true, max: 512, onEnter: u.rdpBackupGo}
}

func (u *ui) rdpBackupCount() int {
	n := 0
	for _, d := range u.st.Devices {
		if d.RDP != "" {
			n++
		}
	}
	return n
}

// rdpBackupGo checks the passwords, asks for the file (Windows' own dialog) and then saves or
// restores the backup.
func (u *ui) rdpBackupGo() {
	s := &u.bak
	if s.busy {
		return
	}
	s.err, s.result = "", ""
	pass := s.pass.String()
	if !s.restore {
		switch {
		case u.rdpBackupCount() == 0:
			s.err = "No PC in your list has Remote Desktop details yet."
			return
		case len([]rune(pass)) < 8:
			s.err, u.focus = "Choose a password of at least 8 characters.", "bakpass"
			return
		case pass != s.pass2.String():
			s.err, u.focus = "The two passwords don't match.", "bakpass2"
			return
		}
	} else if pass == "" {
		s.err, u.focus = "Enter the password the backup was saved with.", "bakpass"
		return
	}
	path, ok, err := rdpFileDialog(u.hwnd, !s.restore)
	if err != nil {
		s.err = err.Error()
		return
	}
	if !ok {
		return
	}
	s.busy = true
	action := "save"
	if s.restore {
		action = "restore"
	}
	var r struct {
		Count    int      `json:"count"`
		File     string   `json:"file"`
		Restored []string `json:"restored"`
		Dropped  []string `json:"dropped"`
	}
	u.async(func() error {
		_, err := u.call("rdpbackup", map[string]string{"action": action, "path": path, "password": pass}, &r)
		return err
	}, func(err error) {
		s.busy = false
		if err != nil {
			s.err = err.Error()
			return
		}
		u.bakFields()
		u.focus = ""
		if action == "save" {
			s.result = fmt.Sprintf("Saved %d %s to %s. Keep the password somewhere safe: the file can't be opened without it.", r.Count, plural(r.Count, "PC", "PCs"), r.File)
			return
		}
		if len(r.Restored) == 0 {
			s.result = "No PC in your list has a name that's in this backup, so nothing was restored."
		} else {
			s.result = "Restored: " + strings.Join(r.Restored, ", ") + "."
		}
		if len(r.Dropped) > 0 {
			s.result += " Left out (not in your list): " + strings.Join(r.Dropped, ", ") + "."
		}
		u.loadState()
	})
}

func (u *ui) drawRDPBackup() {
	p := u.p
	s := &u.bak
	n := u.rdpBackupCount()
	label := "Save backup…"
	if s.restore {
		label = "Choose backup…"
	}
	if s.busy {
		label = "Working…"
	}
	u.drawDialog(dlgSpec{
		title: "Remote Desktop backup",
		body: func(x, y, w float32) float32 {
			y0 := y
			u.g.text("Back up or restore", fBody, x, y+u.d(6), w, u.d(20), p.text, textOpts{ellipsis: true})
			chosen := 0
			if s.restore {
				chosen = 1
			}
			u.segmented("seg/bak", x+w, y, []string{"Back up", "Restore"}, chosen, func(i int) {
				if s.busy || (i == 1) == s.restore {
					return
				}
				s.restore, s.err, s.result = i == 1, "", ""
				u.bakFields()
				u.focus = "bakpass"
			})
			y += u.d(44)
			if !s.restore {
				msg := fmt.Sprintf("Saves the Remote Desktop details of the %d %s in your list that %s them, passwords included, into one file encrypted with a password you choose (AES-256). Use it to move them to another PC or Windows account.",
					n, plural(n, "PC", "PCs"), plural(n, "has", "have"))
				if n == 0 {
					msg = "No PC in your list has Remote Desktop details yet. Set them up from a PC's … menu first."
				}
				y += u.para([]textRun{plain(msg)}, fBody, x, y, w, p.text2) + u.d(14)
				y += u.label("Password for the backup (at least 8 characters)", x, y, w)
				u.textField("bakpass", &s.pass, x, y, w, u.d(32))
				y += u.d(44)
				y += u.label("Confirm password", x, y, w)
				u.textField("bakpass2", &s.pass2, x, y, w, u.d(32))
				y += u.d(38)
			} else {
				y += u.para([]textRun{plain("Each PC in your list gets the details saved under the "), bold("same PC name"), plain(", replacing what it has now. Details of PCs whose names aren't in your list are left out.")}, fBody, x, y, w, p.text2) + u.d(14)
				y += u.label("Backup password", x, y, w)
				u.textField("bakpass", &s.pass, x, y, w, u.d(32))
				y += u.d(38)
			}
			if s.result != "" {
				y += u.d(10)
				y += u.para([]textRun{plain(s.result)}, fBody, x, y, w, p.text)
			}
			if s.err != "" {
				y += u.d(10)
				y += u.para([]textRun{plain(s.err)}, fBody, x, y, w, p.bad)
			}
			return y - y0
		},
		right: []btnSpec{
			{"bakclose", "Close", btnNormal, !s.busy, func() { u.dialog, u.focus = "", "" }},
			{"bakgo", label, btnAccent, !s.busy && (s.restore || n > 0), u.rdpBackupGo},
		},
	})
}

// ---- Requirements and limitations ----

type infoSection struct {
	title string
	items [][]textRun
}

var infoText = []infoSection{
	{"UniFi", [][]textRun{
		{bold("UniFi Network Application 11.1 RC"), plain(" (Release Candidate, 11.1.58 or newer) on every console whose devices you want to wake. Wake-on-LAN was added to UniFi in that release, so while 11.1 is a Release Candidate, the console must be on UniFi's Release Candidate channel to get it; 11.0 and older have no wake action, so Uniwake can't wake devices on those consoles until UniFi Network is updated.")},
		{plain("The site's "), bold("gateway"), plain(" must be online and on firmware that supports Wake-on-LAN (keep UniFi OS updated). The gateway sends the wake packet on the device's own network (VLAN).")},
		{plain("A "), bold("Site Manager API key"), plain(" (unifi.ui.com → Settings → API Keys) from an account that owns or is an admin of the consoles. Keys expire, so enter the expiry date to get a reminder.")},
		{plain("The console must be online in Site Manager.")},
	}},
	{"The device", [][]textRun{
		{bold("Wired Ethernet only."), plain(" UniFi refuses to wake Wi-Fi clients.")},
		{plain("It must stay plugged in to power. After a power cut, most PCs only wake again if the BIOS is set to restore power.")},
		{bold("BIOS/UEFI:"), plain(" turn on Wake on LAN (often called “Power On by PCI-E” or “Resume by LAN”) and turn off ErP / EuP / Deep Sleep, which cut power to the network port when the PC is off.")},
		{bold("Windows:"), plain(" in Device Manager, open the network adapter. On the Power Management tab, tick “Allow this device to wake the computer” and “Only allow a magic packet to wake the computer”. On the Advanced tab, set “Wake on Magic Packet” (and “Shutdown Wake-On-Lan” where listed) to Enabled. To wake from shut down, turn off Fast Startup (Control Panel → Power Options → Choose what the power buttons do).")},
		{bold("Linux:"), plain(" sudo ethtool -s <adapter> wol g. To keep it after a restart with NetworkManager: nmcli connection modify <connection> 802-3-ethernet.wake-on-lan magic.")},
		{bold("Mac:"), plain(" System Settings → Energy (or Battery → Options) → “Wake for network access”.")},
	}},
	{"Privacy", [][]textRun{
		{bold("The API key is encrypted on this device"), plain(": with your Windows account (DPAPI), in the macOS Keychain, in the Linux desktop keyring, or with the Android Keystore. A Linux computer without a keyring keeps it in a file only your account can read. The key is never shown in this window and never sent anywhere except to UniFi.")},
		{bold("No telemetry and no data collection."), plain(" The app has no analytics, crash reporting or accounts, and checks for updates only when you press Check for updates (then it asks api.github.com). Otherwise it only talks to Ubiquiti: api.ui.com (your consoles, their devices, wake requests), and static.ui.com and image.icon-gen.svc.ui.com (the device pictures, kept on disk after the first time). Your device list and settings stay on this computer.")},
		{bold("The source code is on public GitHub"), plain(" (github.com/misal1337/uniwake), and you are free to analyze it yourself or with your own AI agent.")},
	}},
	{"Limitations", [][]textRun{
		{bold("Macs can't be woken from shut down"), plain(", only from sleep. Even from sleep, Apple silicon Macs often don't respond to Wake-on-LAN; Apple documents no support for it. Windows and Linux PCs can be woken from any of the apps, including the Mac app: the gateway sends the packet, not this computer.")},
		{plain("“Online” is what UniFi reports. It can take a minute or two after the PC starts.")},
		{plain("The app can't tell why a PC didn't wake: if nothing happens, check the settings above on that PC.")},
	}},
}

func (u *ui) drawInfo() {
	p := u.p
	u.drawDialog(dlgSpec{
		wide:  true,
		title: "Requirements and limitations",
		body: func(x, y, w float32) float32 {
			y0 := y
			for i, sec := range infoText {
				if i > 0 {
					y += u.d(10)
				}
				u.g.text(sec.title, fBodyB, x, y, w, u.d(22), p.text, textOpts{})
				y += u.d(26)
				for _, it := range sec.items {
					u.g.text("•", fBody, x+u.d(4), y, u.d(12), u.d(20), p.text2, textOpts{})
					rs := make([]textRun, len(it))
					for k, r := range it {
						rs[k] = r
						if r.weight == 600 {
							rs[k].color = p.text
						}
					}
					y += u.para(rs, fBody, x+u.d(18), y, w-u.d(18), p.text2) + u.d(6)
				}
			}
			return y - y0
		},
		right: []btnSpec{{"infoclose", "Close", btnAccent, true, func() { u.dialog, u.focus = "", "" }}},
	})
}
