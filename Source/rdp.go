package main

// Remote Desktop (Windows and Android apps): per device, up to five ways to connect (say DDNS, LAN and
// Tailscale), each with a name, an address (Tailscale IP, static IP or DDNS name), a port, a user name
// and a password. The password is kept encrypted and
// never goes back to the page. On Windows, Connect hands the login to Credential Manager (the entry
// Remote Desktop Connection itself reads) and starts mstsc.exe; see rdp_windows.go. On Android
// Uniwake shows the session itself; see rdp_androidapp.go.

import (
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// maxRDPWays is how many ways to connect one PC can have.
const maxRDPWays = 5

// RDPEntry is one way to connect to a device. Config.RDP keeps the first one under the device's id
// with the others in More, so settings from before there could be several load as they are.
type RDPEntry struct {
	Name     string `json:"name,omitempty"` // what the user calls it; "": named after the address (autoLabel)
	Host     string `json:"host"`
	Port     int    `json:"port,omitempty"`
	User     string `json:"user,omitempty"`
	PassBlob string `json:"passBlob,omitempty"` // encrypted password, base64
	Blank    bool   `json:"blank,omitempty"`    // the account has no password: Windows gets the user name and an empty one

	// Android only: the session is shown by Uniwake itself.
	Res   string `json:"res,omitempty"`   // "" (every pixel of this screen), "75" or "50" (per cent of it), or "1920x1080"
	Scale int    `json:"scale,omitempty"` // Windows' display scale in per cent; 0: chosen for the screen
	Admin bool   `json:"admin,omitempty"` // the administrative session, as mstsc /admin

	More []RDPEntry `json:"more,omitempty"` // the other ways (only in the first one)
}

// ways lists all of a device's ways to connect, the first one first.
func (e RDPEntry) ways() []RDPEntry {
	more := e.More
	e.More = nil
	return append([]RDPEntry{e}, more...)
}

// joinWays is the reverse of ways (there must be at least one).
func joinWays(ways []RDPEntry) RDPEntry {
	e := ways[0]
	e.More = append([]RDPEntry(nil), ways[1:]...)
	return e
}

func (e RDPEntry) usesHost(host string) bool {
	for _, w := range e.ways() {
		if strings.EqualFold(w.Host, host) {
			return true
		}
	}
	return false
}

// label is the name shown for this way.
func (e RDPEntry) label() string {
	if e.Name != "" {
		return e.Name
	}
	return autoLabel(e.Host)
}

var tailscaleNets = []*net.IPNet{mustNet("100.64.0.0/10"), mustNet("fd7a:115c:a1e0::/48")}

func mustNet(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

// autoLabel names a way after the kind of address it has, until the user names it. (app.js has the same.)
func autoLabel(host string) string {
	h := strings.ToLower(strings.TrimSuffix(strings.Trim(strings.TrimSpace(host), "[]"), "."))
	if h == "" {
		return "New"
	}
	if ip := net.ParseIP(h); ip != nil {
		for _, n := range tailscaleNets {
			if n.Contains(ip) {
				return "Tailscale"
			}
		}
		if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLoopback() {
			return "LAN"
		}
		return "Public IP"
	}
	if strings.HasSuffix(h, ".ts.net") {
		return "Tailscale"
	}
	if !strings.Contains(h, ".") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".lan") || strings.HasSuffix(h, ".internal") || strings.HasSuffix(h, ".home.arpa") {
		return "LAN"
	}
	return "DDNS"
}

// cleanWayName tidies a name the user typed: one line, at most 24 characters.
func cleanWayName(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > 24 {
		r = r[:24]
	}
	return strings.TrimSpace(string(r))
}

func (e RDPEntry) port() int {
	if e.Port <= 0 {
		return 3389
	}
	return e.Port
}

// address is what mstsc's /v: takes: host, host:port, [v6]:port.
func (e RDPEntry) address() string {
	h := e.Host
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	if e.port() == 3389 {
		return h
	}
	return h + ":" + strconv.Itoa(e.port())
}

var hostRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*\.?$`)

func cleanHost(h string) (string, error) {
	h = strings.TrimSpace(h)
	h = strings.TrimPrefix(strings.TrimPrefix(h, "rdp://"), "//")
	h = strings.Trim(h, "[]")
	if h == "" {
		return "", errors.New("enter the PC's address: a Tailscale IP, a static IP or a DDNS name")
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.String(), nil
	}
	if len(h) > 253 || !hostRe.MatchString(h) {
		return "", errors.New("that address doesn't look right: use an IP address or a name like pc.example.com (the port goes in its own box)")
	}
	return strings.TrimSuffix(strings.ToLower(h), "."), nil
}

type rdpView struct {
	Name        string `json:"name"`  // as the user typed it
	Label       string `json:"label"` // as shown
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	HasPassword bool   `json:"hasPassword"`
	Blank       bool   `json:"blank"`
	Address     string `json:"address"`
	Res         string `json:"res"`
	Scale       int    `json:"scale"`
	Admin       bool   `json:"admin"`
}

// checkDisplay says whether display settings make sense (see RDPEntry.Res and Scale).
func checkDisplay(res string, scale int) error {
	if scale != 0 && (scale < 100 || scale > 500) {
		return errors.New("the scale must be from 100 to 500 per cent")
	}
	if res == "" || res == "75" || res == "50" {
		return nil
	}
	ws, hs, ok := strings.Cut(res, "x")
	w, err1 := strconv.Atoi(ws)
	h, err2 := strconv.Atoi(hs)
	if !ok || err1 != nil || err2 != nil || w < 640 || h < 480 || w > 8192 || h > 8192 {
		return errors.New("enter the resolution as width x height, from 640x480 to 8192x8192, such as 1920x1080")
	}
	return nil
}

func (e RDPEntry) view() rdpView {
	return rdpView{e.Name, e.label(), e.Host, e.port(), e.User, e.PassBlob != "", e.Blank, e.address(), e.Res, e.Scale, e.Admin}
}

func wayViews(ways []RDPEntry) []rdpView {
	v := make([]rdpView, len(ways))
	for i, w := range ways {
		v[i] = w.view()
	}
	return v
}

// rdpWayIn is one way to connect, as the details dialog sends it.
type rdpWayIn struct {
	From     int    `json:"from"` // the saved way it was (or was copied from), whose password an empty box keeps; -1: none
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     string `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	Blank    bool   `json:"blank"` // the account has no password
	Res      string `json:"res"`   // Android: display settings and the administrative session
	Scale    int    `json:"scale"`
	Admin    bool   `json:"admin"`
}

// entry checks what was typed and makes the way to save, taking what isn't in the dialog from old.
func (in rdpWayIn) entry(old []RDPEntry) (RDPEntry, error) {
	var from, none RDPEntry
	if in.From >= 0 && in.From < len(old) {
		from = old[in.From]
	}
	host, err := cleanHost(in.Host)
	if err != nil {
		return none, err
	}
	port := 3389
	if p := strings.TrimSpace(in.Port); p != "" {
		if port, err = strconv.Atoi(p); err != nil || port < 1 || port > 65535 {
			return none, errors.New("the port must be a number from 1 to 65535 (Remote Desktop's own is 3389)")
		}
	}
	user := strings.TrimSpace(in.User)
	if len(user) > 256 || len(in.Password) > 512 {
		return none, errors.New("the user name or password is too long")
	}
	n := RDPEntry{Name: cleanWayName(in.Name), Host: host, Port: port, User: user, PassBlob: from.PassBlob,
		Res: from.Res, Scale: from.Scale, Admin: from.Admin}
	if androidApp {
		in.Res = strings.ReplaceAll(strings.ToLower(in.Res), " ", "")
		if err := checkDisplay(in.Res, in.Scale); err != nil {
			return none, err
		}
		n.Res, n.Scale, n.Admin = in.Res, in.Scale, in.Admin
	}
	switch {
	case in.Blank:
		if user == "" {
			return none, errors.New("enter the user name: an account without a password still has one")
		}
		n.PassBlob, n.Blank = "", true
	case in.Password != "":
		if n.PassBlob, err = protectRDP(in.Password); err != nil {
			return none, err
		}
	}
	return n, nil
}

func (s *server) apiRDP(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Action string     `json:"action"`
		ID     string     `json:"id"`
		Ways   []rdpWayIn `json:"ways"` // save: all of them, in their order
		Way    int        `json:"way"`  // connect: which one, from 0
		Ask    string     `json:"ask"`  // "1": for a PC that needs its password in Uniwake, say so instead of connecting
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if !rdpSupported {
		return nil, errors.New("Remote Desktop is only in the Windows and Android apps")
	}
	c := loadConfig()
	known := false
	var dev Device
	for _, d := range c.Devices {
		if d.id() == in.ID {
			known, dev = true, d
		}
	}
	if !known {
		return nil, errors.New("that device isn't in the list any more")
	}
	saved, has := c.RDP[in.ID]
	var ways []RDPEntry
	if has {
		ways = saved.ways()
	}
	switch in.Action {
	case "get":
		return map[string]any{"set": has, "ways": wayViews(ways)}, nil
	case "save":
		if len(in.Ways) == 0 {
			return nil, errors.New("enter the PC's address: a Tailscale IP, a static IP or a DDNS name")
		}
		if len(in.Ways) > maxRDPWays {
			return nil, errors.New("a PC can have up to " + strconv.Itoa(maxRDPWays) + " ways to connect")
		}
		var next []RDPEntry
		for _, w := range in.Ways {
			n, err := w.entry(ways)
			if err != nil {
				if len(in.Ways) > 1 { // say which one
					err = errors.New(RDPEntry{Name: cleanWayName(w.Name), Host: strings.TrimSpace(w.Host)}.label() + ": " + err.Error())
				}
				return nil, err
			}
			next = append(next, n)
		}
		n := joinWays(next)
		for _, o := range ways { // addresses no longer used: their entries in Credential Manager
			if !n.usesHost(o.Host) {
				rdpForgetLogin(o.Host)
			}
		}
		if c.RDP == nil {
			c.RDP = map[string]RDPEntry{}
		}
		c.RDP[in.ID] = n
		if err := saveConfig(c); err != nil {
			return nil, err
		}
		return map[string]any{"set": true, "ways": wayViews(next)}, nil
	case "forget":
		if has {
			for _, w := range ways {
				rdpForgetLogin(w.Host)
			}
			delete(c.RDP, in.ID)
			if err := saveConfig(c); err != nil {
				return nil, err
			}
		}
		return map[string]bool{"ok": true}, nil
	case "connect":
		if !has {
			return nil, errors.New("enter this PC's Remote Desktop details first")
		}
		if in.Way < 0 || in.Way >= len(ways) {
			return nil, errors.New("that way to connect isn't there any more: click the monitor button again")
		}
		e := ways[in.Way]
		pass := ""
		if e.PassBlob != "" {
			p, err := unprotectRDP(e.PassBlob)
			if err != nil {
				return nil, err
			}
			pass = p
		}
		// Windows remembers one password per address (the port doesn't count), so for PCs behind the
		// same address its "Remember me" keeps only the last one, and each switch asks again. Uniwake
		// keeps one per PC and hands Windows the right one, so such a PC needs its password here.
		other := ""
		if pass == "" && !e.Blank && e.User != "" && !androidApp {
			other = sharesAddress(c, in.ID, in.Way)
		}
		if other != "" && in.Ask == "1" {
			return map[string]any{"needPassword": true, "other": other}, nil
		}
		if err := rdpConnect(dev, in.Way, ways, pass); err != nil {
			return nil, err
		}
		if other != "" {
			return map[string]any{"ok": true, "note": other + " uses the same address, and Windows remembers only one password per address. Save this PC's password in Uniwake (Edit) and Uniwake signs in to each one without asking."}, nil
		}
		return map[string]bool{"ok": true}, nil
	}
	return nil, errors.New("unknown action")
}

// sharesAddress is the name of another device with Remote Desktop details for the same host as this
// device's way, or of another way of this device there with a different user ("" if none).
func sharesAddress(c Config, id string, way int) string {
	mine := c.RDP[id].ways()[way]
	for oid, o := range c.RDP {
		for k, w := range o.ways() {
			if !strings.EqualFold(w.Host, mine.Host) || oid == id && (k == way || strings.EqualFold(w.User, mine.User)) {
				continue
			}
			for _, d := range c.Devices {
				if d.id() == oid && d.Name != "" {
					if oid == id {
						return d.Name + " (" + w.label() + ")"
					}
					return d.Name
				}
			}
			return "Another PC"
		}
	}
	return ""
}

// pruneRDP drops the settings (and Windows' saved logins) of devices no longer in the list.
func pruneRDP(c *Config) {
	keep := map[string]bool{}
	for _, d := range c.Devices {
		keep[d.id()] = true
	}
	for id, e := range c.RDP {
		if !keep[id] {
			for _, w := range e.ways() {
				rdpForgetLogin(w.Host)
			}
			delete(c.RDP, id)
		}
	}
}
