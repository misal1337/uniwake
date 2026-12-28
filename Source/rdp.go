package main

// Remote Desktop (Windows and Android apps): per device, an address (Tailscale IP, static IP or DDNS
// name), a port, a user name and, on Windows, a password. The password is kept encrypted (DPAPI) and
// never goes back to the page. On Windows, Connect hands the login to Credential Manager (the entry
// Remote Desktop Connection itself reads) and starts mstsc.exe; see rdp_windows.go. On Android it
// opens a Remote Desktop app, which asks for the password itself; see rdp_androidapp.go.

import (
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// RDPEntry is one device's Remote Desktop settings, kept in Config.RDP under the device's id.
type RDPEntry struct {
	Host     string `json:"host"`
	Port     int    `json:"port,omitempty"`
	User     string `json:"user,omitempty"`
	PassBlob string `json:"passBlob,omitempty"` // encrypted password, base64
	Blank    bool   `json:"blank,omitempty"`    // the account has no password: Windows gets the user name and an empty one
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
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	HasPassword bool   `json:"hasPassword"`
	Blank       bool   `json:"blank"`
	Address     string `json:"address"`
}

func (e RDPEntry) view() rdpView {
	return rdpView{e.Host, e.port(), e.User, e.PassBlob != "", e.Blank, e.address()}
}

func (s *server) apiRDP(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Action   string `json:"action"`
		ID       string `json:"id"`
		Host     string `json:"host"`
		Port     string `json:"port"`
		User     string `json:"user"`
		Password string `json:"password"`
		Ask      string `json:"ask"`
		Blank    bool   `json:"blank"` // the account has no password // "1": for a PC that needs its password in Uniwake, say so instead of connecting
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if !rdpSupported {
		return nil, errors.New("Remote Desktop is only in the Windows and Android apps")
	}
	c := loadConfig()
	known := false
	for _, d := range c.Devices {
		if d.id() == in.ID {
			known = true
		}
	}
	if !known {
		return nil, errors.New("that device isn't in the list any more")
	}
	e, has := c.RDP[in.ID]
	switch in.Action {
	case "get":
		if !has {
			return map[string]any{"set": false}, nil
		}
		return map[string]any{"set": true, "rdp": e.view()}, nil
	case "save":
		host, err := cleanHost(in.Host)
		if err != nil {
			return nil, err
		}
		port := 3389
		if p := strings.TrimSpace(in.Port); p != "" {
			if port, err = strconv.Atoi(p); err != nil || port < 1 || port > 65535 {
				return nil, errors.New("the port must be a number from 1 to 65535 (Remote Desktop's own is 3389)")
			}
		}
		user := strings.TrimSpace(in.User)
		if androidApp { // the Remote Desktop app keeps the login
			in.Password, in.Blank = "", false
		}
		if len(user) > 256 || len(in.Password) > 512 {
			return nil, errors.New("the user name or password is too long")
		}
		if has && e.Host != host {
			rdpForgetLogin(e.Host) // the old address's entry in Credential Manager
		}
		n := RDPEntry{Host: host, Port: port, User: user, PassBlob: e.PassBlob}
		switch {
		case in.Blank:
			if user == "" {
				return nil, errors.New("enter the user name: an account without a password still has one")
			}
			n.PassBlob, n.Blank = "", true
		case in.Password != "":
			if n.PassBlob, err = protectRDP(in.Password); err != nil {
				return nil, err
			}
		}
		if c.RDP == nil {
			c.RDP = map[string]RDPEntry{}
		}
		c.RDP[in.ID] = n
		if err := saveConfig(c); err != nil {
			return nil, err
		}
		return map[string]any{"set": true, "rdp": n.view()}, nil
	case "forget":
		if has {
			rdpForgetLogin(e.Host)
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
			other = sharesAddress(c, in.ID, e.Host)
		}
		if other != "" && in.Ask == "1" {
			return map[string]any{"needPassword": true, "other": other}, nil
		}
		if err := rdpConnect(e, pass); err != nil {
			return nil, err
		}
		if other != "" {
			return map[string]any{"ok": true, "note": other + " uses the same address, and Windows remembers only one password per address. Save this PC's password in Uniwake (Edit) and Uniwake signs in to each one without asking."}, nil
		}
		return map[string]bool{"ok": true}, nil
	}
	return nil, errors.New("unknown action")
}

// sharesAddress is the name of another device with Remote Desktop details for the same host ("" if none).
func sharesAddress(c Config, id, host string) string {
	for oid, o := range c.RDP {
		if oid == id || !strings.EqualFold(o.Host, host) {
			continue
		}
		for _, d := range c.Devices {
			if d.id() == oid && d.Name != "" {
				return d.Name
			}
		}
		return "Another PC"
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
			rdpForgetLogin(e.Host)
			delete(c.RDP, id)
		}
	}
}
