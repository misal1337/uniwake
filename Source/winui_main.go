//go:build windows && amd64

package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"time"
)

func cos(v float64) float64 { return math.Cos(v) }
func sin(v float64) float64 { return math.Sin(v) }

// ---- words ----

func agoWords(unix int64) string {
	if unix == 0 {
		return "never"
	}
	s := time.Now().Unix() - unix
	switch {
	case s < 60:
		return "just now"
	case s < 3600:
		return fmt.Sprintf("%d min ago", s/60)
	case s < 86400:
		return fmt.Sprintf("%d h ago", s/3600)
	}
	d := s / 86400
	if d == 1 {
		return "yesterday"
	}
	return fmt.Sprintf("%d days ago", d)
}

func durWords(sec int64) string {
	switch {
	case sec < 90:
		return "a minute"
	case sec < 3600:
		return fmt.Sprintf("%d min", (sec+30)/60)
	case sec < 172800:
		return fmt.Sprintf("%d h", (sec+1800)/3600)
	}
	return fmt.Sprintf("%d days", (sec+43200)/86400)
}

func fmtDate(iso string) string {
	t, err := time.ParseInLocation("2006-01-02", iso, time.Local)
	if err != nil {
		return iso
	}
	return t.Format("2 Jan 2006")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// ---- the logo: the app icon's art (cmd/mkicon) at any size ----

func logoArt(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4
	cx, cy, r := 32.0, 33.17, 16.0
	gap := math.Asin(9.9 / 16)
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var tr, tg, tb, ta float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/ss) / float64(size) * 64
					y := (float64(py) + (float64(sy)+0.5)/ss) / float64(size) * 64
					if !inRound(x, y, 2, 62, 14) {
						continue
					}
					t := (y - 2) / 60
					cr, cg, cb := 0x2f+(0x00-0x2f)*t, 0x8c+(0x62-0x8c)*t, 0xff+(0xd6-0xff)*t
					dLine := segDistance(x, y, 32, 13, 32, 32)
					dx, dy := x-cx, y-cy
					var dArc float64
					if math.Abs(math.Atan2(dx, -dy)) >= gap {
						dArc = math.Abs(math.Hypot(dx, dy) - r)
					} else {
						ex, ey := cx+r*math.Sin(gap), cy-r*math.Cos(gap)
						dArc = math.Min(math.Hypot(x-ex, y-ey), math.Hypot(x-(2*cx-ex), y-ey))
					}
					if math.Min(dLine, dArc) <= 2.75 {
						cr, cg, cb = 255, 255, 255
					}
					tr, tg, tb, ta = tr+cr, tg+cg, tb+cb, ta+1
				}
			}
			if ta > 0 {
				img.SetNRGBA(px, py, color.NRGBA{uint8(tr / ta), uint8(tg / ta), uint8(tb / ta), uint8(math.Round(ta / (ss * ss) * 255))})
			}
		}
	}
	return img
}

func inRound(x, y, lo, hi, rad float64) bool {
	if x < lo || x > hi || y < lo || y > hi {
		return false
	}
	qx := math.Max(math.Max(lo+rad-x, x-(hi-rad)), 0)
	qy := math.Max(math.Max(lo+rad-y, y-(hi-rad)), 0)
	return qx*qx+qy*qy <= rad*rad
}

func segDistance(x, y, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	t := math.Max(0, math.Min(1, ((x-ax)*vx+(y-ay)*vy)/(vx*vx+vy*vy)))
	return math.Hypot(x-(ax+t*vx), y-(ay+t*vy))
}

// ---- the main window ----

func (u *ui) keyChip() (string, rgba) {
	k, p := u.st.Key, u.p
	switch {
	case !k.Set:
		return "No API key: click to add one", p.bad
	case u.st.Unauthorized:
		return "API key refused: click to replace it", p.bad
	case k.DaysLeft == nil:
		return "Key …" + k.Hint + " · no expiry date set", p.text2
	case *k.DaysLeft < 0:
		return "Key expired on " + fmtDate(k.Expires), p.bad
	case *k.DaysLeft == 0:
		return "Key expires today", p.bad
	case *k.DaysLeft <= 5:
		return fmt.Sprintf("Key expires in %d %s", *k.DaysLeft, plural(*k.DaysLeft, "day", "days")), p.warn
	}
	return fmt.Sprintf("Key expires in %d %s", *k.DaysLeft, plural(*k.DaysLeft, "day", "days")), p.text2
}

// banner returns what needs doing, if anything.
func (u *ui) banner() (msg string, bad bool, action string) {
	k := u.st.Key
	switch {
	case !k.Set:
		return "Enter a UniFi Site Manager API key to get started.", false, "Enter key"
	case u.st.Unauthorized:
		return "UniFi refused the API key. It has probably expired: create a new one at unifi.ui.com and enter it here.", true, "Enter new key"
	case k.DaysLeft != nil && *k.DaysLeft < 0:
		return "The key's expiry date has passed. If waking stops working, enter a new key.", true, "Enter new key"
	case k.DaysLeft != nil && *k.DaysLeft <= 5:
		when := "today"
		if *k.DaysLeft > 0 {
			when = fmt.Sprintf("in %d %s", *k.DaysLeft, plural(*k.DaysLeft, "day", "days"))
		}
		return "The API key expires " + when + ". Create a new one at unifi.ui.com before then.", false, "Enter new key"
	case u.st.Error != "":
		return u.st.Error, true, ""
	}
	return "", false, ""
}

func (u *ui) drawMain() {
	g, p := &u.g, u.p
	W, H := float32(g.w), float32(g.h)
	top := u.d(32)
	keyOK := u.st.Key.Set && !u.st.Unauthorized

	// header (drags the window, like a caption)
	barH := u.d(54)
	u.addHit(hit{id: "#drag", x: 0, y: top, w: W, h: barH, drag: true})
	cy := top + u.d(22)
	lx := u.d(16)
	ls := int(u.d(30) + .5)
	g.image("logo:"+strconv.Itoa(ls), ls, ls, lx, cy-float32(ls)/2, 1, func() *image.NRGBA { return logoArt(ls) })

	x := W - u.d(16)
	addW := u.buttonW("Add devices", 64)
	x -= addW
	addX := x
	is := u.d(32)
	icons := []struct {
		id    string
		glyph rune
		tip   string
		click func()
	}{
		{"refresh", 0xE72C, "Refresh", u.refreshNow},
		{"info", 0xE946, "Requirements and limitations", func() { u.openDialog("info") }},
		{"look", 0, "Appearance", func() { u.openDialog("look") }},
		{"keybtn", 0xE8D7, "Site Manager API key: add a new key, change its expiry date", u.openKey},
	}
	x -= u.d(8)
	xs := make([]float32, len(icons))
	for i := range icons {
		x -= is
		xs[i] = x
		x -= u.d(2)
	}
	x += u.d(2)
	// drawn left to right, so Tab goes through them in reading order
	for i := len(icons) - 1; i >= 0; i-- {
		ic, ix := icons[i], xs[i]
		if ic.glyph == 0 { // Appearance: a half-filled circle
			u.iconButton(ic.id, ix, cy-is/2, is, ' ', ic.tip, p.text, true, ic.click)
			r := u.d(7)
			g.strokeCircle(ix+is/2, cy, r, u.d(1.2), p.text)
			g.pushClip(ix+is/2, cy-r, r, 2*r)
			g.fillCircle(ix+is/2, cy, r, p.text)
			g.popClip()
		} else {
			u.iconButton(ic.id, ix, cy-is/2, is, ic.glyph, ic.tip, p.text, true, ic.click)
		}
	}
	u.button("add", addX, cy-u.d(16), addW, u.d(32), "Add devices", btnAccent, keyOK, u.openAdd)
	tx := lx + float32(ls) + u.d(10)
	g.text("Uniwake", fTitle, tx, cy-u.d(22), x-tx, u.d(26), p.text, textOpts{ellipsis: true})
	chip, chipC := u.keyChip()
	cw, _ := g.measure(chip, fSmall, x-tx-u.d(8), false)
	if cw > x-tx-u.d(8) {
		cw = x - tx - u.d(8)
	}
	chipC2 := chipC
	if u.hover == "chip" {
		chipC2 = p.accent
	}
	g.text(chip, fSmall, tx, cy+u.d(4), cw+u.d(2), u.d(18), chipC2, textOpts{ellipsis: true})
	u.addHit(hit{id: "chip", x: tx, y: cy + u.d(4), w: cw, h: u.d(18), click: u.openKey, tip: "Add a new key or change its expiry date"})

	y := top + barH
	// banner
	if msg, bad, action := u.banner(); msg != "" {
		bx, bw := u.d(16), W-u.d(32)
		aw := float32(0)
		if action != "" {
			aw = u.buttonW(action, 64) + u.d(12)
		}
		_, th := g.measure(msg, fBody, bw-u.d(28)-aw, true)
		bh := th + u.d(20)
		if bh < u.d(48) {
			bh = u.d(48)
		}
		g.fillRound(bx, y, bw, bh, u.d(8), p.card)
		g.strokeRound(bx, y, bw, bh, u.d(8), u.d(1), p.cardStroke)
		edge := p.warn
		if bad {
			edge = p.bad
		}
		g.pushClip(bx, y, u.d(4), bh)
		g.fillRound(bx, y, u.d(12), bh, u.d(8), edge)
		g.popClip()
		g.text(msg, fBody, bx+u.d(16), y+(bh-th)/2, bw-u.d(28)-aw, th+u.d(4), p.text, textOpts{wrap: true})
		if action != "" {
			u.button("banner", bx+bw-aw, y+(bh-u.d(32))/2, aw-u.d(12), u.d(32), action, btnNormal, true, u.openKey)
		}
		y += bh + u.d(8)
	}

	// footer
	fh := u.d(28)
	fy := H - fh
	label := "v" + u.st.Version + " · " + u.upd.label()
	lw, _ := g.measure(label, fSmall, W, false)
	lc := p.text3
	if u.upd.info != nil && u.upd.info.Newer {
		lc = p.accent
	}
	if u.hover == "updlink" {
		lc = p.accent
	}
	g.text(label, fSmall, W-u.d(16)-lw, fy, lw+u.d(2), fh-u.d(6), lc, textOpts{vcenter: true})
	u.addHit(hit{id: "updlink", x: W - u.d(16) - lw, y: fy, w: lw, h: fh - u.d(6), click: u.checkUpdates, tip: "Check GitHub for a newer version"})
	u.focusable("updlink")
	u.focusRing("updlink", W-u.d(16)-lw, fy+u.d(2), lw, fh-u.d(10), u.d(3))
	if u.st.RDP { // bottom left: back up or restore the Remote Desktop logins
		bl := "Remote Desktop backup"
		bw, _ := g.measure(bl, fSmall, W, false)
		bc := p.text3
		if u.hover == "rdpbaklink" {
			bc = p.accent
		}
		g.text(bl, fSmall, u.d(16), fy, bw+u.d(2), fh-u.d(6), bc, textOpts{vcenter: true})
		u.addHit(hit{id: "rdpbaklink", x: u.d(16), y: fy, w: bw, h: fh - u.d(6), click: u.openRDPBackup, tip: "Back up the Remote Desktop logins to a password-protected file, or restore them"})
		u.focusable("rdpbaklink")
		u.focusRing("rdpbaklink", u.d(16), fy+u.d(2), bw, fh-u.d(10), u.d(3))
	}

	// the list
	a := u.area("main")
	a.x, a.y, a.w, a.h = 0, y, W, fy-y
	u.addHit(hit{id: "#list", x: 0, y: y, w: W, h: fy - y, scroll: a})
	if len(u.st.Devices) == 0 {
		u.drawEmpty(y, fy, keyOK)
		a.content = 0
		u.wantH = y + u.d(300) + fh
		return
	}
	a.clamp()
	g.pushClip(0, y, W, fy-y)
	cy0 := y + u.d(2) - a.off
	cy1 := u.drawDevices(cy0, y, fy)
	g.popClip()
	a.content = cy1 + a.off - y + u.d(12)
	a.clamp()
	u.scrollBar(a)
	// The height the window wants: the whole list, or ten devices' worth when there are more.
	list := a.content
	if u.tenRows > 0 && len(u.st.Devices) > 10 {
		list = u.tenRows + u.d(2)
	}
	u.wantH = y + list + fh
}

func (u *ui) drawEmpty(y0, y1 float32, keyOK bool) {
	g, p := &u.g, u.p
	W := float32(g.w)
	cy := y0 + (y1-y0)*0.36
	g.glyph(0xE7E8, 40, W/2, cy, p.text3)
	g.text("No devices yet", fontSpec{16, 600, 0}, 0, cy+u.d(34), W, u.d(24), p.text, textOpts{align: 1})
	msg := "Choose the wired PCs you want to wake. They can be on any of your UniFi sites."
	g.text(msg, fBody, W/2-u.d(170), cy+u.d(62), u.d(340), u.d(44), p.text2, textOpts{align: 1, wrap: true})
	label, click := "Add devices", u.openAdd
	if !keyOK {
		label, click = "Enter API key", u.openKey
	}
	bw := u.buttonW(label, 96)
	u.button("empty", W/2-bw/2, cy+u.d(112), bw, u.d(32), label, btnAccent, true, click)
}

// group is the name of the group a device is shown in: its console's.
func (d uiDevice) group() string {
	if d.ConsoleName == "" {
		return "Console"
	}
	return d.ConsoleName
}

// drawDevices draws the groups from y and returns where they end.
func (u *ui) drawDevices(y, clipTop, clipBottom float32) float32 {
	g, p := &u.g, u.p
	W := float32(g.w)
	type group struct {
		name    string
		console string
		devs    []uiDevice
	}
	var groups []*group
	byName := map[string]*group{}
	for _, d := range u.st.Devices {
		n := d.group()
		gr := byName[n]
		if gr == nil {
			gr = &group{name: n, console: d.Console}
			byName[n] = gr
			groups = append(groups, gr)
		}
		gr.devs = append(gr.devs, d)
	}
	x, w := u.d(16), W-u.d(32)
	start := y
	rows := 0
	u.tenRows = 0
	for _, gr := range groups {
		y += u.d(4)
		head := []textRun{{s: gr.name, weight: 600}}
		if c := gr.devs[0].Connected; c != nil && !*c {
			head = append(head, textRun{s: "  offline in Site Manager", color: p.text2, weight: 400})
		}
		g.runs(head, fBodyB, x+u.d(4), y, w-u.d(8), u.d(20), p.text, textOpts{ellipsis: true})
		y += u.d(26)
		if note, bad := u.limitNote(gr.console); note != "" {
			_, th := g.measure(note, fSmall, w-u.d(30), true)
			nh := th + u.d(16)
			g.fillRound(x+u.d(4), y, w-u.d(8), nh, u.d(8), p.card)
			g.strokeRound(x+u.d(4), y, w-u.d(8), nh, u.d(8), u.d(1), p.cardStroke)
			edge := p.warn
			if bad {
				edge = p.bad
			}
			g.pushClip(x+u.d(4), y, u.d(3), nh)
			g.fillRound(x+u.d(4), y, u.d(12), nh, u.d(8), edge)
			g.popClip()
			g.text(note, fSmall, x+u.d(18), y+u.d(8), w-u.d(30), th+u.d(4), p.text2, textOpts{wrap: true})
			y += nh + u.d(8)
		}
		for _, d := range gr.devs {
			u.deviceRow(d, x, y, w, u.d(52), clipTop, clipBottom)
			y += u.d(54)
			if rows++; rows == 10 { // the window grows to show at most ten devices
				u.tenRows = y - start + u.d(6)
			}
		}
		y += u.d(12)
	}
	return y
}

func (u *ui) limitNote(console string) (string, bool) {
	n, ok := u.st.Limits[console]
	if !ok {
		return "", false
	}
	max := u.st.ConsoleLimit
	if max == 0 {
		max = 100
	}
	if n.Limited {
		return fmt.Sprintf("UniFi is limiting requests to this console (%d a minute). Uniwake has paused and slowed its checks. Other devices, apps or scripts using the same account's API keys count towards the same limit.", max), true
	}
	return fmt.Sprintf("This console has %d sites with devices in your list, so each is checked every %d s instead of every 30 s. That keeps Uniwake under UniFi's limit of %d requests a minute per console. Online states may take a little longer to update.", n.Sites, n.Every, max), false
}

// clipHit keeps a hit inside the list's visible part (or drops it).
func (u *ui) clipHit(h hit, top, bottom float32) {
	if h.y+h.h <= top || h.y >= bottom {
		return
	}
	if h.y < top {
		h.h -= top - h.y
		h.y = top
	}
	if h.y+h.h > bottom {
		h.h = bottom - h.y
	}
	u.addHit(h)
}

func (u *ui) deviceRow(d uiDevice, x, y, w, h, top, bottom float32) {
	g, p := &u.g, u.p
	if y+h < top || y > bottom {
		return
	}
	g.fillRound(x, y, w, h, u.d(8), p.card)
	g.strokeRound(x, y, w, h, u.d(8), u.d(1), p.cardStroke)

	// status
	dot := p.text3
	var sub []textRun
	err := u.wakeErr[d.ID]
	busy := u.busyWake[d.ID]
	switch {
	case err != "":
		dot, sub = p.bad, []textRun{{s: err, color: p.bad}}
	case d.Waking || busy:
		dot = p.accent
		if busy {
			sub = []textRun{{s: "Sending wake request…"}}
		} else {
			sub = []textRun{{s: "Wake request sent · waiting for it to come online…"}}
		}
	case !d.Known:
		if d.Error != "" {
			sub = []textRun{{s: d.Error, color: p.bad}}
		} else {
			sub = []textRun{{s: "Checking…"}}
		}
	case !d.Found:
		dot, sub = p.bad, []textRun{{s: "No longer listed as a wired client on this console"}}
	case d.Online:
		dot = p.good
		sub = []textRun{{s: "Online", color: p.good}}
		if d.Uptime > 0 {
			sub = append(sub, textRun{s: " for " + durWords(d.Uptime)})
		}
		if d.IP != "" {
			sub = append(sub, textRun{s: " · " + d.IP})
		}
	default:
		s := "Offline · last seen " + agoWords(d.LastSeen)
		if d.IP != "" {
			s += " · " + d.IP
		}
		sub = []textRun{{s: s}}
	}
	if d.Known && d.Error != "" && err == "" {
		sub = append(sub, textRun{s: " · "}, textRun{s: d.Error, color: p.bad})
	}
	tooOld := !d.CanWake && d.NetVer != ""
	if tooOld {
		sub = []textRun{{s: "Wake-on-LAN needs UniFi Network 11.1.58 or newer on this console (it has " + d.NetVer + ")", color: p.bad}}
	}

	// picture with the status dot on its corner
	ix, iy := x+u.d(10), y+(h-u.d(32))/2
	u.devicePicture(d.Img, ix, iy, int(u.d(32)+.5))
	dr := u.d(5)
	dcx, dcy := ix+u.d(32)-dr+u.d(3), iy+u.d(32)-dr+u.d(2)
	g.fillCircle(dcx, dcy, dr+u.d(2), p.dialog)
	if d.Waking || busy {
		pulse := float32(.55 + .45*math.Cos(float64(time.Now().UnixMilli()%1200)/1200*2*math.Pi))
		g.fillCircle(dcx, dcy, dr, dot.alpha(pulse))
		u.animating = true
	} else {
		g.fillCircle(dcx, dcy, dr, dot)
	}

	// buttons, right to left
	bx := x + w - u.d(6)
	bh := u.d(32)
	by := y + (h-bh)/2
	bx -= bh
	moreID := "more/" + d.ID
	mx := bx // bx moves on to the next buttons: the menu needs this one's place
	u.iconButton(moreID, bx, by, bh, 0xE712, "More", p.text, true, func() { u.openMenu(d.ID, mx, by, bh, bh) })
	u.clipHitLast(top, bottom)
	bx -= u.d(10) + u.d(96)
	keyOK := u.st.Key.Set && !u.st.Unauthorized
	label, kind := "Wake", btnAccent
	if d.Online {
		label, kind = "Wake again", btnNormal
	}
	u.button("wake/"+d.ID, bx, by, u.d(96), bh, label, kind, keyOK && !busy && !tooOld, func() { u.wake(d.ID) })
	u.clipHitLast(top, bottom)
	if u.st.RDP {
		bx -= u.d(6) + bh
		c := p.text3
		tip := "Set up Remote Desktop"
		click := func() { u.openRDP(d.ID) }
		if d.RDP != "" {
			c, tip = p.accent, "Connect with Remote Desktop to "+d.RDP
			click = func() { u.rdpConnect(d, 0) }
		}
		if len(d.RDPWays) > 1 { // several ways to connect: ask which
			tip = "Connect with Remote Desktop…"
			rx := bx
			click = func() { u.openWays(d, rx, by, bh, bh) }
		}
		u.iconButton("rdp/"+d.ID, bx, by, bh, 0xE7F4, tip, c, !u.rdpBusy[d.ID], click)
		u.clipHitLast(top, bottom)
	}

	// name and state
	tx := ix + u.d(32) + u.d(12)
	tw := bx - u.d(8) - tx
	name := d.Name
	if name == "" {
		name = d.MAC
	}
	g.text(name, fBody, tx, y+u.d(7), tw, u.d(20), p.text, textOpts{ellipsis: true})
	g.runs(sub, fSmall, tx, y+u.d(27), tw, u.d(18), p.text2, textOpts{ellipsis: true})
}

// clipHitLast trims the hit just added to the list's visible part.
func (u *ui) clipHitLast(top, bottom float32) {
	if u.g.dry || len(u.hits) == 0 {
		return
	}
	h := u.hits[len(u.hits)-1]
	u.hits = u.hits[:len(u.hits)-1]
	u.clipHit(h, top, bottom)
}

// devicePicture draws UniFi's picture of the device, or a plain computer until it has loaded.
func (u *ui) devicePicture(img string, x, y float32, size int) {
	if pic := u.picture(img); pic != nil {
		u.g.image(img+"@"+strconv.Itoa(size), size, size, x, y, 1, func() *image.NRGBA { return shrink(pic, size, size) })
		return
	}
	u.g.glyph(0xE977, 22, x+float32(size)/2, y+float32(size)/2, u.p.text2)
}

// ---- actions ----

func (u *ui) wake(id string) {
	u.busyWake[id] = true
	delete(u.wakeErr, id)
	var name string
	for _, d := range u.st.Devices {
		if d.ID == id {
			name = d.Name
		}
	}
	u.async(func() error {
		_, err := u.call("wake", map[string]string{"id": id}, nil)
		return err
	}, func(err error) {
		delete(u.busyWake, id)
		if err != nil {
			u.wakeErr[id] = err.Error()
			time.AfterFunc(15*time.Second, func() { uiDo(func() { delete(u.wakeErr, id) }) })
		} else {
			if name == "" {
				name = "the device"
			}
			u.showToast("Wake request sent to "+name+".", false)
		}
		u.loadState()
	})
}

func (u *ui) refreshNow() {
	u.async(func() error {
		_, err := u.call("refresh", map[string]any{}, nil)
		time.Sleep(2500 * time.Millisecond)
		return err
	}, func(error) { u.loadState() })
}

func (u *ui) saveDevices(list []uiDevice, done func(error)) {
	type dev struct {
		Console     string `json:"console"`
		ConsoleName string `json:"consoleName"`
		Site        string `json:"site"`
		MAC         string `json:"mac"`
		Name        string `json:"name"`
		Img         string `json:"img"`
	}
	out := make([]dev, len(list))
	for i, d := range list {
		out[i] = dev{d.Console, d.ConsoleName, d.Site, d.MAC, d.Name, d.Img}
	}
	_, err := u.call("devices", map[string]any{"devices": out}, nil)
	u.loadState()
	if done != nil {
		done(err)
	}
}

func (u *ui) openDialog(name string) {
	u.closeMenu()
	u.dialog, u.focus = name, ""
	if a := u.areas["dlg"]; a != nil {
		a.off = 0
	}
	u.invalidate()
}

// shadow is a soft shadow under a popup.
func (u *ui) shadow(x, y, w, h, rad float32) {
	a := float32(.05)
	if u.dark {
		a = .12
	}
	for i := float32(1); i <= 6; i++ {
		o := u.d(i * 2)
		u.g.fillRound(x-o/2, y-o/4+u.d(i), w+o, h+o, rad+o/2, gray(0, a/i))
	}
}

func (u *ui) drawToast() {
	u.toastW.want = flyText{}
	if u.toast == "" {
		return
	}
	if time.Since(u.toastAt) > 4*time.Second {
		u.toast = ""
		return
	}
	g, p := &u.g, u.p
	W, H := float32(g.w), float32(g.h)
	tw, th := g.measure(u.toast, fBody, W-u.d(72), true)
	bw, bh := tw+u.d(34), th+u.d(22)
	c := p.text
	if u.toastBad {
		c = p.bad
	}
	u.toastW.want = flyText{text: u.toast, font: fBody, color: c, center: true, padX: u.d(16), padY: u.d(10), corner: 2,
		x: int32((W - bw) / 2), y: int32(H - u.d(40) - bh), w: int32(bw + .5), h: int32(bh + .5), dark: u.dark, backdrop: backdropOf(loadConfigCached())}
}

func (u *ui) drawTip() {
	u.tipW.want = flyText{}
	if !u.tipShown || u.tip == "" || u.menu != nil {
		return
	}
	h := u.hitByID(u.hover)
	if h == nil {
		return
	}
	g, p := &u.g, u.p
	W := float32(g.w)
	tw, th := g.measure(u.tip, fSmall, u.d(260), true)
	bw, bh := tw+u.d(18), th+u.d(12)
	x := h.x + h.w/2 - bw/2
	y := h.y + h.h + u.d(6)
	if y+bh > float32(g.h)-u.d(4) {
		y = h.y - bh - u.d(6)
	}
	x = float32(math.Max(float64(u.d(4)), math.Min(float64(x), float64(W-bw-u.d(4)))))
	u.tipW.want = flyText{text: u.tip, font: fSmall, color: p.text, padX: u.d(8), padY: u.d(5), corner: 3,
		x: int32(x), y: int32(y), w: int32(bw + .5), h: int32(bh + .5), dark: u.dark, backdrop: backdropOf(loadConfigCached())}
}

// drawCaption draws the minimise, maximise and close buttons (Windows treats them as its own).
func (u *ui) drawCaption() {
	g, p := &u.g, u.p
	W := float32(g.w)
	bw, bh := u.d(46), u.d(32)
	z, _, _ := pIsZoomed.Call(u.hwnd)
	max := rune(0xE922)
	if z != 0 {
		max = 0xE923
	}
	btns := []struct {
		ht    int
		glyph rune
	}{{htMinButton, 0xE921}, {htMaxButton, max}, {htClose, 0xE8BB}}
	x := W - 3*bw
	for _, b := range btns {
		c := p.text
		if !u.active {
			c = p.text3
		}
		hot, down := u.ncHover == b.ht, u.ncPressed == b.ht
		switch {
		case b.ht == htClose && (hot || down):
			bg := hexColor("c42b1c", 1)
			if down {
				bg = hexColor("c84031", 1)
			}
			g.fillRect(x, 0, bw, bh, bg)
			c = gray(255, 1)
		case down:
			g.fillRect(x, 0, bw, bh, p.subtleHover.alpha(.6))
		case hot:
			g.fillRect(x, 0, bw, bh, p.subtleHover)
		}
		g.glyph(b.glyph, 10, x+bw/2, bh/2, c)
		x += bw
	}
}
