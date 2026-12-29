package main

// The app's local web server: the page and a small JSON API, on 127.0.0.1 only, behind a random
// token in the URL path, and only for requests whose Host is exactly that address (so another
// website can't reach it, even through DNS tricks). The page never sees the API key.

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

type siteKey struct{ console, site string }

type siteState struct {
	hosts     map[string]Host
	at        time.Time
	err       string
	fastUntil time.Time // after a wake: check every few seconds for a while
	busy      bool
}

type server struct {
	token  string
	addr   string
	native bool // the page is in the app's own window (Windows), which has a backdrop

	release *release // the newest release the last update check found

	mu       sync.Mutex
	sites    map[siteKey]*siteState
	consoles map[string]Console
	authBad  bool
	lastErr  string
	kick     chan struct{}
	lastPing time.Time
	byeAt    time.Time            // when the page last said it was closing
	waking   map[string]time.Time // device id → when Wake was pressed
	slowed   map[string]slowInfo  // console → checks stretched to stay under UniFi's limit
}

// slowInfo is shown on the page for a console whose checks were spaced out (ratelimit.go).
type slowInfo struct {
	Sites int `json:"sites"` // watched sites on the console
	Every int `json:"every"` // seconds between checks of each site
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newServer() *server {
	return &server{token: newToken(), sites: map[siteKey]*siteState{}, consoles: map[string]Console{}, kick: make(chan struct{}, 1), waking: map[string]time.Time{}, lastPing: time.Now()}
}

func (s *server) url() string { return "http://" + s.addr + "/t/" + s.token + "/" }

func (s *server) listen() (net.Listener, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s.addr = ln.Addr().String()
	return ln, nil
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	files := http.FileServer(http.FS(sub))
	prefix := "/t/" + s.token
	mux.Handle(prefix+"/", http.StripPrefix(prefix, files))
	api := func(path string, h func(w http.ResponseWriter, r *http.Request) (any, error)) {
		mux.HandleFunc(prefix+"/api/"+path, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Header.Get("X-Uniwake") != "1" { // no simple cross-site posts
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			v, err := h(w, r)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "unauthorized": errors.Is(err, ErrUnauthorized)})
				return
			}
			_ = json.NewEncoder(w).Encode(v)
		})
	}
	mux.HandleFunc(prefix+"/api/icon", s.apiIcon)
	api("state", s.apiState)
	api("look", s.apiLook)
	api("update", s.apiUpdate)
	api("window", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Op string }
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		if !s.native || !windowOp(in.Op) {
			return nil, errors.New("not available")
		}
		return map[string]bool{"ok": true}, nil
	})
	api("show", func(http.ResponseWriter, *http.Request) (any, error) {
		if s.native {
			showExistingWindow()
		}
		return map[string]bool{"native": s.native}, nil
	})
	api("discover", s.apiDiscover)
	api("devices", s.apiDevices)
	api("wake", s.apiWake)
	api("rdp", s.apiRDP)
	api("rdpbackup", s.apiRDPBackup)
	api("refresh", func(http.ResponseWriter, *http.Request) (any, error) {
		s.poke(true)
		return map[string]bool{"ok": true}, nil
	})
	api("key", s.apiKey)
	api("expiry", s.apiExpiry)
	api("forget", func(http.ResponseWriter, *http.Request) (any, error) {
		if err := forgetKey(); err != nil {
			return nil, err
		}
		s.resetCache()
		return map[string]bool{"ok": true}, nil
	})
	api("ping", func(http.ResponseWriter, *http.Request) (any, error) {
		s.mu.Lock()
		s.lastPing = time.Now()
		s.mu.Unlock()
		return map[string]bool{"ok": true}, nil
	})
	// The page says goodbye when its window closes (sendBeacon, which can't add our header; the
	// worst another site could do with it is close the app).
	mux.HandleFunc(prefix+"/api/bye", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.byeAt = time.Now()
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.addr {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'")
		mux.ServeHTTP(w, r)
	})
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v)
}

func (s *server) client() (*Client, error) {
	k, err := readKey()
	if err != nil {
		return nil, err
	}
	return NewClient(k), nil
}

func (s *server) resetCache() {
	s.mu.Lock()
	s.sites = map[siteKey]*siteState{}
	s.consoles = map[string]Console{}
	s.authBad = false
	s.lastErr = ""
	s.mu.Unlock()
}

// DeviceView is a chosen device with what UniFi last said about it.
type DeviceView struct {
	Device
	ID        string   `json:"id"`
	Known     bool     `json:"known"` // the console has answered for its site
	Found     bool     `json:"found"` // and still lists it as a wired client
	Online    bool     `json:"online"`
	IP        string   `json:"ip,omitempty"`
	Uptime    int64    `json:"uptime,omitempty"`
	LastSeen  int64    `json:"lastSeen,omitempty"`
	Network   string   `json:"network,omitempty"`
	Uplink    string   `json:"uplink,omitempty"`
	Error     string   `json:"error,omitempty"`
	Waking    bool     `json:"waking"`
	Connected *bool    `json:"consoleConnected,omitempty"`
	NetVer    string   `json:"networkVersion,omitempty"`
	CanWake   bool     `json:"canWake"`           // its console's UniFi Network has the wake action
	RDP       string   `json:"rdp,omitempty"`     // Windows, Android: the (first) Remote Desktop address, once set up
	RDPWays   []wayRef `json:"rdpWays,omitempty"` // all the ways to connect, for the monitor button's menu
}

type wayRef struct {
	Label   string `json:"label"`
	Address string `json:"address"`
}

func (s *server) apiState(http.ResponseWriter, *http.Request) (any, error) {
	c := loadConfig()
	light, dark := systemAccent()
	s.mu.Lock()
	defer s.mu.Unlock()
	views := make([]DeviceView, 0, len(c.Devices))
	for _, d := range c.Devices {
		v := DeviceView{Device: d, ID: d.id()}
		if e, ok := c.RDP[v.ID]; ok {
			v.RDP = e.address()
			for _, w := range e.ways() {
				v.RDPWays = append(v.RDPWays, wayRef{w.label(), w.address()})
			}
		}
		if con, ok := s.consoles[d.Console]; ok {
			v.ConsoleName = con.Name
			conn := con.Connected
			v.Connected = &conn
			v.NetVer = con.NetworkVer
		}
		if st := s.sites[siteKey{d.Console, d.Site}]; st != nil {
			v.Error = st.err
			if st.hosts != nil {
				v.Known = true
				if h, ok := st.hosts[d.MAC]; ok {
					v.Found, v.Online, v.IP, v.Uptime, v.LastSeen, v.Network, v.Uplink = true, h.Online, h.IP, h.Uptime, h.LastSeen, h.Network, h.Uplink
					if h.Label() != "" && h.Label() != h.MAC {
						v.Name = h.Label()
					}
					if h.Img != "" {
						v.Img = h.Img
					}
				}
			}
		}
		if t, ok := s.waking[v.ID]; ok {
			if v.Online || time.Since(t) > 4*time.Minute {
				delete(s.waking, v.ID)
			} else {
				v.Waking = true
			}
		}
		v.CanWake = wakeSupported(v.NetVer)
		views = append(views, v)
	}
	backdrop := c.Backdrop
	switch backdrop {
	case "": // the default: Acrylic
		backdrop = "acrylic"
	case "aero": // an earlier option
		backdrop = "mica"
	}
	if !s.native {
		backdrop = "none" // a browser window paints its own background
	}
	// Consoles whose checks were spaced out, or that UniFi recently rate-limited: only these get a
	// note on the page.
	type limitNote struct {
		slowInfo
		Limited bool `json:"limited"` // UniFi answered 429 in the last 10 minutes
	}
	limits := map[string]limitNote{}
	for con, si := range s.slowed {
		limits[con] = limitNote{slowInfo: si}
	}
	for _, d := range c.Devices {
		if limiter.recentlyLimited(d.Console) {
			n := limits[d.Console]
			n.Limited = true
			limits[d.Console] = n
		}
	}
	return map[string]any{
		"version": appVersion, "os": hostOS, "rdp": rdpSupported, "native": s.native,
		"theme": c.Theme, "backdrop": backdrop,
		"key": c.keyInfo(), "unauthorized": s.authBad, "error": s.lastErr,
		"devices": views, "accentLight": light, "accentDark": dark,
		"limits": limits, "consoleLimit": consoleLimit,
	}, nil
}

// ConsoleView is one console in the Add devices list, with its wired clients.
type ConsoleView struct {
	Console
	Sites []SiteView `json:"sites"`
	Error string     `json:"error,omitempty"`
}

type SiteView struct {
	Site
	Hosts []Host `json:"hosts"`
	Error string `json:"error,omitempty"`
}

// apiDiscover asks every console for its wired clients, for the Add devices list.
func (s *server) apiDiscover(http.ResponseWriter, *http.Request) (any, error) {
	cl, err := s.client()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cons, err := cl.Consoles(ctx)
	if err != nil {
		s.noteErr(err)
		return nil, err
	}
	s.noteErr(nil)
	s.mu.Lock()
	for _, c := range cons {
		s.consoles[c.ID] = c
	}
	s.mu.Unlock()
	out := make([]ConsoleView, len(cons))
	var wg sync.WaitGroup
	for i, c := range cons {
		out[i] = ConsoleView{Console: c, Sites: []SiteView{}}
		if !c.Connected {
			out[i].Error = "This console is offline in Site Manager"
			continue
		}
		wg.Add(1)
		go func(i int, c Console) {
			defer wg.Done()
			sites, err := cl.Sites(ctx, c.ID)
			if err != nil {
				out[i].Error = err.Error()
				return
			}
			for _, st := range sites {
				sv := SiteView{Site: st, Hosts: []Host{}}
				hosts, err := cl.Hosts(ctx, c.ID, st.Ref)
				if err != nil {
					sv.Error = err.Error()
				} else {
					sv.Hosts = hosts
					s.storeHosts(siteKey{c.ID, st.Ref}, hosts, nil)
				}
				out[i].Sites = append(out[i].Sites, sv)
			}
		}(i, c)
	}
	wg.Wait()
	return out, nil
}

// apiDevices replaces the chosen list (from Add devices, Remove, or reordering).
func (s *server) apiDevices(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Devices []Device `json:"devices"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var list []Device
	for _, d := range in.Devices {
		d.MAC = strings.ToLower(strings.TrimSpace(d.MAC))
		if d.Console == "" || d.Site == "" || d.MAC == "" || seen[d.id()] {
			continue
		}
		seen[d.id()] = true
		list = append(list, d)
	}
	c := loadConfig()
	c.Devices = list
	pruneRDP(&c)
	if err := saveConfig(c); err != nil {
		return nil, err
	}
	s.poke(false)
	return map[string]bool{"ok": true}, nil
}

func (s *server) apiWake(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	c := loadConfig()
	i := slices.IndexFunc(c.Devices, func(d Device) bool { return d.id() == in.ID })
	if i < 0 {
		return nil, errors.New("that device isn't in the list any more")
	}
	d := c.Devices[i]
	cl, err := s.client()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := cl.Wake(ctx, d.Console, d.Site, d.MAC); err != nil {
		s.noteErr(err)
		return nil, err
	}
	s.mu.Lock()
	s.waking[d.id()] = time.Now()
	k := siteKey{d.Console, d.Site}
	if s.sites[k] == nil {
		s.sites[k] = &siteState{}
	}
	s.sites[k].fastUntil = time.Now().Add(4 * time.Minute)
	s.mu.Unlock()
	s.poke(false)
	return map[string]bool{"ok": true}, nil
}

func (s *server) apiKey(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Key     string `json:"key"`
		Expires string `json:"expires"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(strings.Trim(in.Key, "\ufeff\u200b"))
	if len(key) < 16 || strings.ContainsAny(key, " \t\r\n\"\\") {
		return nil, errors.New("that doesn't look like a Site Manager API key")
	}
	if in.Expires != "" {
		if _, err := time.Parse("2006-01-02", in.Expires); err != nil {
			return nil, errors.New("the expiry date isn't a valid date")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cons, err := NewClient(key).Consoles(ctx)
	if err != nil {
		if errors.Is(err, ErrUnauthorized) {
			return nil, errors.New("UniFi refused this key: check it was copied whole and hasn't expired")
		}
		return nil, err
	}
	if err := storeKey(key, in.Expires); err != nil {
		return nil, err
	}
	s.resetCache()
	s.poke(true)
	return map[string]any{"ok": true, "consoles": len(cons)}, nil
}

// apiUpdate checks GitHub for a newer release, or (Windows) installs the one last found and quits.
func (s *server) apiUpdate(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Action string }
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	switch in.Action {
	case "check":
		info, rel, err := checkUpdate(ctx)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.release = rel
		s.mu.Unlock()
		return info, nil
	case "install":
		s.mu.Lock()
		rel := s.release
		s.mu.Unlock()
		if rel == nil || !newerVersion(rel.Tag, appVersion) {
			return nil, errors.New("check for updates first")
		}
		if err := installUpdate(ctx, rel); err != nil {
			return nil, err
		}
		if androidApp { // the activity takes it from here; Android ends this copy when it installs
			return map[string]bool{"ok": true}, nil
		}
		go func() { // the new version is starting: let this reply reach the page, then quit
			time.Sleep(700 * time.Millisecond)
			if s.native && windowOp("close") {
				return
			}
			os.Exit(0)
		}()
		return map[string]bool{"ok": true}, nil
	case "page":
		page := "https://github.com/" + updateRepo + "/releases"
		s.mu.Lock()
		if s.release != nil && s.release.HTMLURL != "" {
			page = s.release.HTMLURL
		}
		s.mu.Unlock()
		openDefault(page)
		return map[string]bool{"ok": true}, nil
	}
	return nil, errors.New("unknown action")
}

// apiLook saves the theme and backdrop choices and applies them to the window.
func (s *server) apiLook(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Theme    string `json:"theme"`
		Backdrop string `json:"backdrop"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	switch in.Theme {
	case "", "system", "light", "dark":
	default:
		return nil, errors.New("unknown theme")
	}
	switch in.Backdrop {
	case "", "mica", "acrylic", "none":
	default:
		return nil, errors.New("unknown backdrop")
	}
	c := loadConfig()
	c.Theme = strings.TrimPrefix(in.Theme, "system")
	if in.Backdrop != "" {
		c.Backdrop = in.Backdrop // saved as chosen: "" now means the default, Solid
	}
	if err := saveConfig(c); err != nil {
		return nil, err
	}
	notifyLookChanged()
	return map[string]bool{"ok": true}, nil
}

func (s *server) apiExpiry(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Expires string `json:"expires"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Expires != "" {
		if _, err := time.Parse("2006-01-02", in.Expires); err != nil {
			return nil, errors.New("the expiry date isn't a valid date")
		}
	}
	c := loadConfig()
	c.KeyExpires = in.Expires
	return map[string]bool{"ok": true}, saveConfig(c)
}

// apiIcon serves the picture UniFi shows for a device (see pictureOf). The pictures are public on
// Ubiquiti's servers; they are fetched once and kept on disk, so the page itself never leaves this PC.
func (s *server) apiIcon(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("p")
	src, ok := pictureURL(p)
	if !ok {
		http.NotFound(w, r)
		return
	}
	dir := filepath.Join(cacheDir(), "icons")
	file := filepath.Join(dir, strings.Replace(p, ":", "-", 1)+".png")
	b, err := os.ReadFile(file)
	if err != nil {
		iconMu.Lock()
		defer iconMu.Unlock()
		if b, err = os.ReadFile(file); err != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "GET", src, nil)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				http.Error(w, "unavailable", http.StatusBadGateway)
				return
			}
			b, _ = io.ReadAll(io.LimitReader(resp.Body, 2<<20))
			resp.Body.Close()
			if resp.StatusCode != 200 || len(b) < 8 || string(b[1:4]) != "PNG" {
				http.NotFound(w, r)
				return
			}
			_ = os.MkdirAll(dir, 0o700)
			_ = os.WriteFile(file, b, 0o600)
		}
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "max-age=604800")
	_, _ = w.Write(b)
}

var iconMu sync.Mutex

func (s *server) noteErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case err == nil:
		s.authBad, s.lastErr = false, ""
	case errors.Is(err, ErrUnauthorized):
		s.authBad, s.lastErr = true, ""
	case errors.Is(err, errNoKey):
	default:
		var ae *APIError
		if !errors.As(err, &ae) { // network trouble is worth a banner; a refused wake is shown on its row
			s.lastErr = err.Error()
		}
	}
}

func (s *server) storeHosts(k siteKey, hosts []Host, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.sites[k]
	if st == nil {
		st = &siteState{}
		s.sites[k] = st
	}
	st.at = time.Now()
	if err != nil {
		st.err = err.Error()
		return
	}
	st.err = ""
	st.hosts = make(map[string]Host, len(hosts))
	for _, h := range hosts {
		st.hosts[h.MAC] = h
	}
}

// poke wakes the refresh loop; all = forget when each site was last checked.
func (s *server) poke(all bool) {
	if all {
		s.mu.Lock()
		for _, st := range s.sites {
			st.at = time.Time{}
		}
		s.mu.Unlock()
	}
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// refreshLoop keeps the chosen devices' sites fresh: every 30 s, every 4 s right after a wake. It
// also refreshes the console list now and then, for the consoles' names and online state.
func (s *server) refreshLoop() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	var consolesAt time.Time
	for {
		select {
		case <-t.C:
		case <-s.kick:
		}
		s.mu.Lock()
		bad := s.authBad
		s.mu.Unlock()
		if bad {
			continue
		}
		cl, err := s.client()
		if err != nil {
			continue
		}
		c := loadConfig()
		if len(c.Devices) == 0 {
			continue
		}
		if time.Since(consolesAt) > 5*time.Minute {
			consolesAt = time.Now()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				cons, err := cl.Consoles(ctx)
				s.noteErr(err)
				if err == nil {
					s.mu.Lock()
					for _, con := range cons {
						s.consoles[con.ID] = con
					}
					s.mu.Unlock()
				}
			}()
		}
		need := map[siteKey]bool{}
		for _, d := range c.Devices {
			need[siteKey{d.Console, d.Site}] = true
		}
		now := time.Now()
		// Space the checks out on consoles with many watched sites, to stay under UniFi's 100
		// requests a minute per console (ratelimit.go).
		normal, fast := map[string]int{}, map[string]int{}
		s.mu.Lock()
		for k := range need {
			if st := s.sites[k]; st != nil && now.Before(st.fastUntil) {
				fast[k.console]++
			} else {
				normal[k.console]++
			}
		}
		stretch := map[string]float64{}
		slowed := map[string]slowInfo{}
		for k := range need {
			if _, done := stretch[k.console]; done {
				continue
			}
			f := pollPlan(normal[k.console], fast[k.console])
			stretch[k.console] = f
			// Tell the user only when the everyday checks themselves don't fit, not for the few
			// minutes after a wake.
			if base := pollPlan(normal[k.console]+fast[k.console], 0); base > 1 {
				slowed[k.console] = slowInfo{Sites: normal[k.console] + fast[k.console], Every: int(30*base + 0.5)}
			}
		}
		s.slowed = slowed
		s.mu.Unlock()
		for k := range need {
			s.mu.Lock()
			st := s.sites[k]
			if st == nil {
				st = &siteState{}
				s.sites[k] = st
			}
			every := 30 * time.Second
			if now.Before(st.fastUntil) {
				every = 4 * time.Second
			}
			every = time.Duration(float64(every) * stretch[k.console])
			due := !st.busy && now.Sub(st.at) >= every
			if due {
				st.busy = true
			}
			s.mu.Unlock()
			if !due {
				continue
			}
			go func(k siteKey) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				hosts, err := cl.Hosts(ctx, k.console, k.site)
				s.storeHosts(k, hosts, err)
				if errors.Is(err, ErrUnauthorized) || err == nil {
					s.noteErr(err)
				}
				s.mu.Lock()
				s.sites[k].busy = false
				s.mu.Unlock()
			}(k)
		}
	}
}
