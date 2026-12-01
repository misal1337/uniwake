package main

// The UniFi Site Manager API client. Everything goes through api.ui.com: the console list comes from
// /v1/hosts, and each console's own Network API is reached through the cloud connector
// (/v1/connector/consoles/{id}/proxy/network/...), so no port forwarding or VPN is needed.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const apiBase = "https://api.ui.com"

// ErrUnauthorized means the key was refused: wrong, revoked or expired.
var ErrUnauthorized = errors.New("the API key was refused (it may have expired)")

// APIError is a non-2xx reply, with the controller's own message when it sent one.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

type Client struct {
	Key  string
	HTTP *http.Client
}

func NewClient(key string) *Client {
	return &Client{Key: key, HTTP: &http.Client{Timeout: 25 * time.Second}}
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, apiBase+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-KEY", c.Key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "Uniwake/"+appVersion)
	con := consoleOf(path)
	if err := limiter.wait(ctx, con); err != nil { // UniFi's 100 a minute per console (ratelimit.go)
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return friendlyNetErr(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden && strings.Contains(string(data), "unauthorized") {
		return ErrUnauthorized
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		limiter.tooMany(con)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		e := &APIError{Status: resp.StatusCode}
		var m struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Meta    struct {
				Msg string `json:"msg"`
			} `json:"meta"`
		}
		if json.Unmarshal(data, &m) == nil {
			e.Code = m.Code
			e.Message = m.Message
			if e.Message == "" {
				e.Message = m.Meta.Msg
			}
		}
		e.Message = friendlyAPIMessage(e)
		return e
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func friendlyNetErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return errors.New("UniFi's cloud didn't answer in time")
		}
		return errors.New("can't reach api.ui.com: check this computer's internet connection")
	}
	return err
}

func friendlyAPIMessage(e *APIError) string {
	switch e.Code {
	case "api.err.WakeOnLanWirelessClient":
		return "Wake-on-LAN works only with wired clients"
	case "api.err.WakeOnLanGatewayOffline":
		return "The gateway is offline, so it can't wake this client"
	case "api.err.WakeOnLanNetworkUnavailable":
		return "The client's network isn't available on the gateway"
	}
	switch {
	case e.Status == 429:
		return "UniFi is limiting requests to this console (100 a minute): Uniwake waits a minute before trying again"
	case e.Status == 404 && e.Message == "":
		return "Not found: the console may need UniFi Network 11.1.58 or newer"
	case e.Status >= 500 && e.Message == "":
		return fmt.Sprintf("the console didn't answer through UniFi's cloud (HTTP %d): is it online?", e.Status)
	}
	return e.Message
}

// Console is one UniFi OS console owned by the key's account that runs UniFi Network.
type Console struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Model      string `json:"model"`
	Connected  bool   `json:"connected"`
	NetworkVer string `json:"networkVersion"`
}

func (c *Client) Consoles(ctx context.Context) ([]Console, error) {
	var r struct {
		Data []struct {
			ID            string `json:"id"`
			Type          string `json:"type"`
			ReportedState struct {
				Name     string `json:"name"`
				Hostname string `json:"hostname"`
				State    string `json:"state"`
				Hardware struct {
					Name      string `json:"name"`
					Shortname string `json:"shortname"`
				} `json:"hardware"`
				Controllers []struct {
					Name      string `json:"name"`
					Version   string `json:"version"`
					IsRunning bool   `json:"isRunning"`
				} `json:"controllers"`
			} `json:"reportedState"`
		} `json:"data"`
	}
	if err := c.do(ctx, "GET", "/v1/hosts", nil, &r); err != nil {
		return nil, err
	}
	var out []Console
	for _, h := range r.Data {
		if h.Type != "" && h.Type != "console" {
			continue
		}
		rs := h.ReportedState
		con := Console{ID: h.ID, Name: firstNonEmpty(rs.Name, rs.Hostname, h.ID), Model: firstNonEmpty(rs.Hardware.Name, rs.Hardware.Shortname), Connected: rs.State == "connected"}
		hasNet := false
		for _, ctl := range rs.Controllers {
			if ctl.Name == "network" {
				hasNet = true
				con.NetworkVer = ctl.Version
			}
		}
		if hasNet || len(rs.Controllers) == 0 {
			out = append(out, con)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func (c *Client) net(con, path string) string {
	return "/v1/connector/consoles/" + url.PathEscape(con) + "/proxy/network" + path
}

// Site is one UniFi Network site on a console; Ref is the short name the APIs use ("default").
type Site struct {
	Ref  string `json:"ref"`
	Name string `json:"name"`
}

func (c *Client) Sites(ctx context.Context, con string) ([]Site, error) {
	var r struct {
		Data []struct {
			Ref  string `json:"internalReference"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := c.do(ctx, "GET", c.net(con, "/integration/v1/sites?limit=200"), nil, &r); err != nil {
		var ae *APIError
		if errors.As(err, &ae) && ae.Status == 404 { // older Network: only the default site is known
			return []Site{{Ref: "default", Name: "Default"}}, nil
		}
		return nil, err
	}
	var out []Site
	for _, s := range r.Data {
		if s.Ref != "" {
			out = append(out, Site{Ref: s.Ref, Name: s.Name})
		}
	}
	if len(out) == 0 {
		out = []Site{{Ref: "default", Name: "Default"}}
	}
	return out, nil
}

// Host is one wired client the console knows about, online or not.
type Host struct {
	MAC      string `json:"mac"`
	Name     string `json:"name"`
	Hostname string `json:"hostname"`
	IP       string `json:"ip"`
	Network  string `json:"network"`
	Uplink   string `json:"uplink"`
	Online   bool   `json:"online"`
	Uptime   int64  `json:"uptime"`   // seconds, when online
	LastSeen int64  `json:"lastSeen"` // unix seconds
	Vendor   string `json:"vendor"`
	Img      string `json:"img,omitempty"` // the picture UniFi shows: "ai:<name>" (custom/AI) or "fp:<id>" (fingerprint)

	// UniFi calls a client wired when it sees its address on a cable port. Wi-Fi devices can end up
	// listed as wired (seen on a cable port while an access point restarted, or behind a non-UniFi
	// access point), though they can't be woken. These help tell them apart.
	UplinkPort int    `json:"uplinkPort,omitempty"` // the UniFi port it was last seen on
	SharedPort int    `json:"sharedPort,omitempty"` // how many other wired clients use that same port
	Doubt      string `json:"doubt,omitempty"`      // "private-mac" or "mobile": probably can't be woken
	uplinkMAC  string
	devCat     int
}

// Hosts returns the site's wired clients: the known-clients list (which keeps offline ones) merged
// with the active list (which says who is online right now).
func (c *Client) Hosts(ctx context.Context, con, site string) ([]Host, error) {
	type known struct {
		MAC      string          `json:"mac"`
		Name     string          `json:"name"`
		Hostname string          `json:"hostname"`
		IsWired  bool            `json:"is_wired"`
		LastIP   string          `json:"last_ip"`
		LastSeen int64           `json:"last_seen"`
		NetName  string          `json:"last_connection_network_name"`
		Uplink   string          `json:"last_uplink_name"`
		OUI      string          `json:"oui"`
		IsGuest  bool            `json:"is_guest"`
		DevID    flexInt         `json:"dev_id"`
		DevIDOvr flexInt         `json:"dev_id_override"`
		AIIcon   json.RawMessage `json:"ai_icon"`
		UpMAC    string          `json:"last_uplink_mac"`
		UpPort   flexInt         `json:"last_uplink_remote_port"`
		DevCat   flexInt         `json:"dev_cat"`
	}
	type active struct {
		MAC         string          `json:"mac"`
		Name        string          `json:"name"`
		DisplayName string          `json:"display_name"`
		Hostname    string          `json:"hostname"`
		IsWired     bool            `json:"is_wired"`
		IP          string          `json:"ip"`
		Uptime      int64           `json:"uptime"`
		LastSeen    int64           `json:"last_seen"`
		NetName     string          `json:"network_name"`
		Uplink      string          `json:"last_uplink_name"`
		OUI         string          `json:"oui"`
		Fingerprint json.RawMessage `json:"fingerprint"` // an object, or text on some clients
		AIIcon      json.RawMessage `json:"ai_icon"`
		UpMAC       string          `json:"last_uplink_mac"`
		UpPort      flexInt         `json:"last_uplink_remote_port"`
	}
	var (
		kn      struct{ Data []known }
		act     []active
		wg      sync.WaitGroup
		e1, e2  error
		siteEsc = url.PathEscape(site)
	)
	wg.Add(2)
	go func() { defer wg.Done(); e1 = c.do(ctx, "GET", c.net(con, "/api/s/"+siteEsc+"/rest/user"), nil, &kn) }()
	go func() {
		defer wg.Done()
		e2 = c.do(ctx, "GET", c.net(con, "/v2/api/site/"+siteEsc+"/clients/active"), nil, &act)
	}()
	wg.Wait()
	if e2 != nil {
		return nil, e2
	}
	if e1 != nil {
		return nil, e1
	}
	byMAC := map[string]*Host{}
	var order []string
	for _, k := range kn.Data {
		if !k.IsWired || k.MAC == "" {
			continue
		}
		m := strings.ToLower(k.MAC)
		byMAC[m] = &Host{MAC: m, Name: k.Name, Hostname: k.Hostname, IP: k.LastIP, Network: k.NetName, Uplink: k.Uplink, LastSeen: k.LastSeen, Vendor: k.OUI, Img: pictureOf(k.AIIcon, int(k.DevIDOvr), int(k.DevID)),
			UplinkPort: int(k.UpPort), uplinkMAC: strings.ToLower(k.UpMAC), devCat: int(k.DevCat)}
		order = append(order, m)
	}
	for _, a := range act {
		m := strings.ToLower(a.MAC)
		h := byMAC[m]
		if h == nil {
			if !a.IsWired || m == "" {
				continue
			}
			h = &Host{MAC: m, Name: a.Name, Hostname: a.Hostname, Vendor: a.OUI}
			byMAC[m] = h
			order = append(order, m)
		}
		if !a.IsWired { // it has moved to Wi-Fi: Wake-on-LAN won't reach it there
			delete(byMAC, m)
			continue
		}
		h.Online = true
		if h.Img == "" || strings.HasPrefix(h.Img, "fp:") && len(a.AIIcon) > 4 {
			var fp struct{ DevID, ComputedDevID flexInt }
			_ = json.Unmarshal(a.Fingerprint, &struct {
				DevID         *flexInt `json:"dev_id"`
				ComputedDevID *flexInt `json:"computed_dev_id"`
			}{&fp.DevID, &fp.ComputedDevID})
			if p := pictureOf(a.AIIcon, int(fp.DevID), int(fp.ComputedDevID)); p != "" {
				h.Img = p
			}
		}
		h.IP = firstNonEmpty(a.IP, h.IP)
		h.Uptime = a.Uptime
		h.LastSeen = max(h.LastSeen, a.LastSeen)
		h.Network = firstNonEmpty(a.NetName, h.Network)
		h.Uplink = firstNonEmpty(a.Uplink, h.Uplink)
		if a.UpMAC != "" && a.UpPort > 0 {
			h.uplinkMAC, h.UplinkPort = strings.ToLower(a.UpMAC), int(a.UpPort)
		}
		if h.Name == "" {
			h.Name = a.Name
		}
		if h.Hostname == "" {
			h.Hostname = firstNonEmpty(a.Hostname, a.DisplayName)
		}
	}
	out := make([]Host, 0, len(byMAC))
	for _, m := range order {
		if h := byMAC[m]; h != nil {
			out = append(out, *h)
			delete(byMAC, m)
		}
	}
	markDoubts(out)
	sort.SliceStable(out, func(i, j int) bool { return naturalLess(out[i].Label(), out[j].Label()) })
	return out, nil
}

var mobileName = regexp.MustCompile(`(?i)\b(iphone|ipad|ipod|apple ?watch|android|galaxy|pixel|oneplus|redmi|xiaomi|poco|oppo|vivo|realme|motorola|moto ?g|nokia|huawei|honor|kindle|phone|tablet)`)

// markDoubts flags clients that UniFi lists as wired but that are probably Wi-Fi devices: a private (randomised) Wi-Fi address, which phones and laptops use on
// Wi-Fi and wired network cards essentially never do, or a phone/tablet name or fingerprint. It also
// counts clients sharing one UniFi port (a switch or access point is plugged in there).
func markDoubts(hosts []Host) {
	type port struct {
		dev string
		n   int
	}
	count := map[port]int{}
	for _, h := range hosts {
		if h.uplinkMAC != "" && h.UplinkPort > 0 {
			count[port{h.uplinkMAC, h.UplinkPort}]++
		}
	}
	for i := range hosts {
		h := &hosts[i]
		if h.uplinkMAC != "" && h.UplinkPort > 0 {
			h.SharedPort = count[port{h.uplinkMAC, h.UplinkPort}] - 1
		}
		switch {
		case privateMAC(h.MAC):
			h.Doubt = "private-mac"
		case mobileName.MatchString(h.Name + " " + h.Hostname), h.devCat == 44: // 44: UniFi's smartphone category
			h.Doubt = "mobile"
		}
	}
}

// privateMAC reports a locally administered address, as used by Wi-Fi privacy (random) addresses.
func privateMAC(mac string) bool {
	if len(mac) < 2 {
		return false
	}
	b, err := strconv.ParseUint(mac[:2], 16, 8)
	return err == nil && b&0x02 != 0
}

// Label is the name UniFi shows for the client.
func (h Host) Label() string { return firstNonEmpty(h.Name, h.Hostname, h.MAC) }

// Wake asks the console's gateway to send the magic packet on the client's own network.
func (c *Client) Wake(ctx context.Context, con, site, mac string) error {
	p := c.net(con, "/v2/api/site/"+url.PathEscape(site)+"/wake-on-lan/"+url.PathEscape(strings.ToLower(mac)))
	err := c.do(ctx, "POST", p, strings.NewReader("{}"), nil)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == 404 { // UniFi Network before 11.1.58 has no wake action
		return errors.New("this console's UniFi Network is too old: Wake-on-LAN needs 11.1.58 or newer")
	}
	return err
}

// wakeSupported says whether a UniFi Network version has the wake action (added in 11.1.58).
// An unknown version counts as supported; the console then answers for itself.
func wakeSupported(v string) bool {
	if strings.TrimSpace(v) == "" {
		return true
	}
	return !newerVersion("11.1.58", v)
}

// pictureOf picks the picture UniFi shows for a client: the custom or AI-made image the user chose
// (ai_icon, on image.icon-gen.svc.ui.com) first, then UniFi's fingerprint picture (static.ui.com).
func pictureOf(ai json.RawMessage, ids ...int) string {
	var v struct {
		Assets []struct {
			URL   string `json:"url"`
			Width int    `json:"width"`
		} `json:"assets"`
	}
	if len(ai) > 4 && json.Unmarshal(ai, &v) == nil {
		best := ""
		for _, a := range v.Assets {
			name := path.Base(a.URL)
			if !strings.HasPrefix(a.URL, aiIconBase) || !strings.HasSuffix(name, ".png") {
				continue
			}
			if i := strings.LastIndex(name, "_"); i > 0 {
				name = name[:i] // drop the "_129x129.png" size part
			}
			if validPicName(name) && (best == "" || a.Width == 129) {
				best = name
			}
		}
		if best != "" {
			return "ai:" + best
		}
	}
	if id := firstNonZero(ids...); id > 0 {
		return "fp:" + strconv.Itoa(id)
	}
	return ""
}

const aiIconBase = "https://image.icon-gen.svc.ui.com/image/v2/"

func validPicName(s string) bool {
	if s == "" || len(s) > 200 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_') {
			return false
		}
	}
	return true
}

// pictureURL turns a picture name from pictureOf into its 129-pixel image's address.
func pictureURL(p string) (string, bool) {
	kind, name, ok := strings.Cut(p, ":")
	if !ok || !validPicName(name) {
		return "", false
	}
	switch kind {
	case "ai":
		return aiIconBase + name + "_129x129.png", true
	case "fp":
		if n, err := strconv.Atoi(name); err == nil && n > 0 {
			return "https://static.ui.com/fingerprint/0/" + name + "_129x129.png", true
		}
	}
	return "", false
}

// flexInt reads a number whether UniFi sends it as a number or as text, and anything else as 0.
type flexInt int

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), "\" ")
	n, err := strconv.Atoi(s)
	if err != nil {
		n = 0
	}
	*f = flexInt(n)
	return nil
}

func firstNonZero(v ...int) int {
	for _, x := range v {
		if x > 0 {
			return x
		}
	}
	return 0
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// naturalLess sorts "PC2" before "PC10".
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		ca, cb := a[0], b[0]
		if isDigit(ca) && isDigit(cb) {
			i, j := 0, 0
			for i < len(a) && isDigit(a[i]) {
				i++
			}
			for j < len(b) && isDigit(b[j]) {
				j++
			}
			na, nb := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[i:], b[j:]
			continue
		}
		if ca != cb {
			return ca < cb
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
