// Uniwake: wake PCs on any of your UniFi sites from anywhere, through UniFi Site Manager and the
// Wake-on-LAN action of UniFi Network 11.1.58+. With no arguments it opens its window; with a
// command it works from the terminal.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var appVersion = "1.0"

func main() {
	if androidApp { // started by the Android app's activity (see android_app.go)
		runAndroid()
		return
	}
	migrateOldName()
	if len(os.Args) == 2 && os.Args[1] == "--updated" {
		// Started by the old version after an update: wait for it to quit, then open as usual.
		afterUpdate()
		for i := 0; i < 50; i++ {
			if _, err := os.Stat(instancePath()); os.IsNotExist(err) {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		_ = os.Remove(instancePath())
		runGUI(false)
		return
	}
	if len(os.Args) > 1 {
		attachConsole()
		os.Exit(runCLI(os.Args[1:]))
	}
	runGUI(false)
}

// ---- the window ----

type instance struct {
	URL string `json:"url"`
	PID int    `json:"pid"`
}

func instancePath() string { return filepath.Join(cacheDir(), "instance.json") }

func runGUI(noWindow bool) {
	// One copy at a time: a second start just opens the first one's window again.
	if b, err := os.ReadFile(instancePath()); err == nil && !noWindow {
		var in instance
		if json.Unmarshal(b, &in) == nil && in.URL != "" {
			hc := http.Client{Timeout: 2 * time.Second}
			req, _ := http.NewRequest("POST", in.URL+"api/show", strings.NewReader("{}"))
			req.Header.Set("X-Uniwake", "1")
			req.Header.Set("Content-Type", "application/json")
			if resp, err := hc.Do(req); err == nil {
				var r struct{ Native bool }
				_ = json.NewDecoder(resp.Body).Decode(&r)
				resp.Body.Close()
				if resp.StatusCode == 200 {
					if !r.Native { // the first copy uses a browser window: open another one
						openWindow(in.URL)
					}
					return
				}
			}
		}
	}
	s := newServer()
	ln, err := s.listen()
	if err != nil {
		fatal(err)
	}
	_ = os.MkdirAll(cacheDir(), 0o700)
	b, _ := json.Marshal(instance{URL: s.url(), PID: os.Getpid()})
	_ = os.WriteFile(instancePath(), b, 0o600)
	defer os.Remove(instancePath())
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	go s.refreshLoop()

	if noWindow {
		fmt.Println("Uniwake is running at", s.url())
		fmt.Println("Open that address in a browser on this computer. Press Ctrl+C to stop.")
		select {}
	}
	// Windows: the app's own window, with a backdrop. It runs until the window closes.
	if nativeWindowSupported() {
		s.native = true
		if err := runNativeWindow(s.url()); err == nil {
			_ = srv.Close()
			return
		}
		s.native = false // WebView2 wouldn't start: use a browser window instead
	}
	started := time.Now()
	closed := openWindow(s.url())
	if closed != nil {
		<-closed
		// The browser can hand the page to a copy of itself that was already running and return at
		// once; only then fall back to the page's check-ins.
		if time.Since(started) > 5*time.Second {
			_ = srv.Close()
			return
		}
	}
	// Otherwise quit when the page says goodbye and no page checks in again within a few seconds (a
	// reload says goodbye too), or when nothing has checked in for a few minutes (browsers slow down
	// timers on hidden tabs to about once a minute).
	for {
		time.Sleep(time.Second)
		s.mu.Lock()
		bye, ping := s.byeAt, s.lastPing
		s.mu.Unlock()
		if (!bye.IsZero() && ping.Before(bye) && time.Since(bye) > 4*time.Second) || time.Since(ping) > 3*time.Minute {
			_ = srv.Close()
			return
		}
	}
}

func (s *server) pingedSince(d time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Since(s.lastPing) < d
}

// ---- the command line ----

const usage = `Uniwake %s: wake wired PCs on your UniFi sites through UniFi Site Manager.

Usage:
  uniwake                         open the window
  uniwake list                    list the devices you added, with their state
  uniwake wired                   list every wired client on every console
  uniwake wake <name|mac> [-wait] wake a device you added (or any wired client by MAC)
  uniwake key set [-expires YYYY-MM-DD]
                                     enter a Site Manager API key (asked for, not echoed)
  uniwake key                     show the key's expiry date and where it is stored
  uniwake key forget              remove the saved key
  uniwake serve                   run without opening a window and print the page's address
  uniwake version

Create the key at unifi.ui.com > Settings > API Keys (Site Manager API).
`

func runCLI(args []string) int {
	switch args[0] {
	case "-h", "--help", "help", "/?":
		fmt.Printf(usage, appVersion)
		return 0
	case "version", "--version", "-v":
		fmt.Println("Uniwake", appVersion)
		return 0
	case "serve":
		runGUI(true)
		return 0
	case "key":
		return cliKey(args[1:])
	case "list":
		return cliList()
	case "wired":
		return cliWired()
	case "wake":
		return cliWake(args[1:])
	}
	fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
	fmt.Fprintf(os.Stderr, usage, appVersion)
	return 2
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "Uniwake:", err)
	os.Exit(1)
}

func fail(err error) int {
	if errors.Is(err, ErrUnauthorized) {
		fmt.Fprintln(os.Stderr, "UniFi refused the API key: it may have expired. Enter a new one with: uniwake key set")
	} else if errors.Is(err, errNoKey) {
		fmt.Fprintln(os.Stderr, "No API key yet. Enter one with: uniwake key set")
	} else {
		fmt.Fprintln(os.Stderr, "Error:", err)
	}
	return 1
}

var stdin = bufio.NewReader(os.Stdin)

func readLine() (string, error) {
	s, err := stdin.ReadString('\n')
	if err != nil && s == "" {
		return "", err
	}
	// Windows PowerShell can put a byte-order mark in front of piped text.
	return strings.TrimSpace(strings.TrimPrefix(s, "\ufeff")), nil
}

func cliKey(args []string) int {
	if len(args) == 0 {
		ki := loadConfig().keyInfo()
		if !ki.Set {
			fmt.Println("No API key saved. Enter one with: uniwake key set")
			return 0
		}
		fmt.Printf("Key ending in …%s, stored in: %s\n", ki.Hint, ki.Store)
		if ki.DaysLeft != nil {
			switch d := *ki.DaysLeft; {
			case d < 0:
				fmt.Printf("Expired on %s.\n", ki.Expires)
			case d == 0:
				fmt.Printf("Expires today (%s).\n", ki.Expires)
			default:
				fmt.Printf("Expires on %s (in %d days).\n", ki.Expires, d)
			}
		} else {
			fmt.Println("No expiry date entered.")
		}
		return 0
	}
	switch args[0] {
	case "scan":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "use: uniwake key scan <files or folders…>")
			return 2
		}
		return cliKeyScan(args[1:])
	case "forget":
		if err := forgetKey(); err != nil {
			return fail(err)
		}
		fmt.Println("The API key was removed.")
		return 0
	case "set":
		fs := flag.NewFlagSet("key set", flag.ContinueOnError)
		exp := fs.String("expires", "", "expiry date, YYYY-MM-DD (default: one month from today)")
		if fs.Parse(args[1:]) != nil {
			return 2
		}
		if *exp == "" {
			*exp = time.Now().AddDate(0, 1, 0).Format("2006-01-02")
		} else if _, err := time.Parse("2006-01-02", *exp); err != nil {
			return fail(errors.New("-expires must look like 2026-12-30"))
		}
		fmt.Print("Paste the Site Manager API key and press Enter: ")
		key, err := readHidden()
		fmt.Println()
		if err != nil || key == "" {
			return fail(errors.New("no key entered"))
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cons, err := NewClient(key).Consoles(ctx)
		if err != nil {
			return fail(err)
		}
		if err := storeKey(key, *exp); err != nil {
			return fail(err)
		}
		fmt.Printf("Key saved (%s). It sees %d console(s). Expiry noted as %s.\n", storeLabel(loadConfig().KeyStore), len(cons), *exp)
		return 0
	}
	fmt.Fprintln(os.Stderr, "use: uniwake key | key set [-expires YYYY-MM-DD] | key forget")
	return 2
}

func cliClient() (*Client, error) {
	k, err := readKey()
	if err != nil {
		return nil, err
	}
	warnExpiry()
	return NewClient(k), nil
}

func warnExpiry() {
	ki := loadConfig().keyInfo()
	if ki.DaysLeft != nil && *ki.DaysLeft <= 5 {
		if *ki.DaysLeft < 0 {
			fmt.Fprintf(os.Stderr, "Note: the API key's expiry date (%s) has passed.\n", ki.Expires)
		} else {
			fmt.Fprintf(os.Stderr, "Note: the API key expires in %d day(s), on %s.\n", *ki.DaysLeft, ki.Expires)
		}
	}
}

func cliList() int {
	cl, err := cliClient()
	if err != nil {
		return fail(err)
	}
	c := loadConfig()
	if len(c.Devices) == 0 {
		fmt.Println("No devices added yet. Add them in the window (Add devices), or see: uniwake wired")
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cache := map[siteKey]map[string]Host{}
	errs := map[siteKey]error{}
	for _, d := range c.Devices {
		k := siteKey{d.Console, d.Site}
		if _, ok := cache[k]; ok || errs[k] != nil {
			continue
		}
		hosts, err := cl.Hosts(ctx, d.Console, d.Site)
		if errors.Is(err, ErrUnauthorized) {
			return fail(err)
		}
		if err != nil {
			errs[k] = err
			continue
		}
		m := map[string]Host{}
		for _, h := range hosts {
			m[h.MAC] = h
		}
		cache[k] = m
	}
	for _, d := range c.Devices {
		k := siteKey{d.Console, d.Site}
		state := "?"
		if err := errs[k]; err != nil {
			state = "error: " + err.Error()
		} else if h, ok := cache[k][d.MAC]; !ok {
			state = "not listed by the console any more"
		} else if h.Online {
			state = "online  " + h.IP
		} else {
			state = "offline, last seen " + ago(h.LastSeen)
		}
		fmt.Printf("%-20s %-12s %s  %s\n", d.Name, d.ConsoleName, d.MAC, state)
	}
	return 0
}

func ago(unix int64) string {
	if unix == 0 {
		return "never"
	}
	d := time.Since(time.Unix(unix, 0))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}

func cliWired() int {
	cl, err := cliClient()
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cons, err := cl.Consoles(ctx)
	if err != nil {
		return fail(err)
	}
	for _, con := range cons {
		fmt.Printf("\n%s (%s, Network %s)\n", con.Name, con.Model, con.NetworkVer)
		if !con.Connected {
			fmt.Println("  offline in Site Manager")
			continue
		}
		sites, err := cl.Sites(ctx, con.ID)
		if err != nil {
			fmt.Println("  error:", err)
			continue
		}
		for _, st := range sites {
			hosts, err := cl.Hosts(ctx, con.ID, st.Ref)
			if err != nil {
				fmt.Printf("  [%s] error: %v\n", st.Name, err)
				continue
			}
			for _, h := range hosts {
				state := "offline"
				if h.Online {
					state = "online"
				}
				fmt.Printf("  %-24s %s  %-15s %s\n", h.Label(), h.MAC, h.IP, state)
			}
		}
	}
	return 0
}

func cliWake(args []string) int {
	fs := flag.NewFlagSet("wake", flag.ContinueOnError)
	wait := fs.Bool("wait", false, "wait until UniFi sees the device online (up to 4 minutes)")
	// Allow the flag after the name, as people type it.
	var rest []string
	for _, a := range args {
		if a == "-wait" || a == "--wait" {
			*wait = true
		} else {
			rest = append(rest, a)
		}
	}
	if fs.Parse(nil) != nil || len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "use: uniwake wake <name|mac> [-wait]")
		return 2
	}
	cl, err := cliClient()
	if err != nil {
		return fail(err)
	}
	q := strings.ToLower(rest[0])
	c := loadConfig()
	var hits []Device
	for _, d := range c.Devices {
		if strings.ToLower(d.Name) == q || d.MAC == strings.ReplaceAll(q, "-", ":") {
			hits = append(hits, d)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if len(hits) == 0 && looksLikeMAC(q) { // any wired client by MAC: find its console
		mac := strings.ReplaceAll(q, "-", ":")
		cons, err := cl.Consoles(ctx)
		if err != nil {
			return fail(err)
		}
		for _, con := range cons {
			sites, _ := cl.Sites(ctx, con.ID)
			for _, st := range sites {
				hosts, _ := cl.Hosts(ctx, con.ID, st.Ref)
				for _, h := range hosts {
					if h.MAC == mac {
						hits = append(hits, Device{Console: con.ID, ConsoleName: con.Name, Site: st.Ref, MAC: mac, Name: h.Label()})
					}
				}
			}
		}
	}
	switch len(hits) {
	case 0:
		fmt.Fprintf(os.Stderr, "No added device is called %q. See: uniwake list\n", rest[0])
		return 1
	case 1:
	default:
		fmt.Fprintf(os.Stderr, "%q matches %d devices; use the MAC address instead.\n", rest[0], len(hits))
		return 1
	}
	d := hits[0]
	if err := cl.Wake(ctx, d.Console, d.Site, d.MAC); err != nil {
		return fail(err)
	}
	fmt.Printf("Wake request sent to %s on %s.\n", d.Name, d.ConsoleName)
	if !*wait {
		return 0
	}
	fmt.Print("Waiting for it to come online")
	for end := time.Now().Add(4 * time.Minute); time.Now().Before(end); {
		time.Sleep(5 * time.Second)
		fmt.Print(".")
		hosts, err := cl.Hosts(ctx, d.Console, d.Site)
		if err != nil {
			continue
		}
		for _, h := range hosts {
			if h.MAC == d.MAC && h.Online {
				fmt.Printf("\n%s is online (%s).\n", d.Name, h.IP)
				return 0
			}
		}
	}
	fmt.Println("\nUniFi hasn't seen it come online yet. Check that Wake-on-LAN is on in its BIOS/UEFI and network adapter settings.")
	return 1
}

func looksLikeMAC(s string) bool {
	s = strings.ReplaceAll(s, "-", ":")
	if len(s) != 17 {
		return false
	}
	for i, c := range s {
		if i%3 == 2 {
			if c != ':' {
				return false
			}
		} else if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}
