package main

// The window is the app's own page in a Chromium-family browser started in app mode (no tabs or
// address bar) with its own profile folder, so it is a separate window and process: when it closes,
// the app quits. Without such a browser the page opens in the default browser, and the app quits a
// while after the page stops checking in.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const winW, winH = 480, 720

func appModeArgs(browser, url string) []string {
	args := []string{"--app=" + url}
	// Its own profile keeps the window apart from the user's browsing. A Snap browser (Ubuntu's
	// Chromium) may not write to hidden folders in the home folder, so it uses its normal profile.
	if !strings.HasPrefix(browser, "/snap/") {
		prof := filepath.Join(cacheDir(), "window")
		_ = os.MkdirAll(prof, 0o700)
		forgetPlacements(prof)
		args = append(args, "--user-data-dir="+prof)
	}
	return append(args,
		"--window-size="+strconv.Itoa(winW)+","+strconv.Itoa(winH),
		"--no-first-run", "--no-default-browser-check",
		"--disable-sync", "--disable-extensions", "--disable-background-mode",
		"--disable-features=Translate,msEdgeSidebarV2,msHubApps,EdgeCollections",
	)
}

// openWindow starts the window. When it can track the window's own process it returns a channel
// that closes when the window does; otherwise nil.
func openWindow(url string) <-chan struct{} {
	for _, b := range chromiumCandidates() {
		if b == "" {
			continue
		}
		if _, err := os.Stat(b); err != nil {
			continue
		}
		cmd := exec.Command(b, appModeArgs(b, url)...)
		hideConsole(cmd)
		if err := cmd.Start(); err != nil {
			continue
		}
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		return done
	}
	openDefault(url)
	return nil
}

// forgetPlacements drops the window sizes the browser saved for earlier runs. It keys them by the
// page's address, which has a new token each run, so they would only pile up in its settings.
func forgetPlacements(prof string) {
	p := filepath.Join(prof, "Default", "Preferences")
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var prefs map[string]any
	if json.Unmarshal(b, &prefs) != nil {
		return
	}
	br, ok := prefs["browser"].(map[string]any)
	if !ok || br["app_window_placement"] == nil {
		return
	}
	delete(br, "app_window_placement")
	if out, err := json.Marshal(prefs); err == nil {
		_ = os.WriteFile(p, out, 0o600)
	}
}

func cacheDir() string {
	if d := os.Getenv("UNIWAKE_CACHE_DIR"); d != "" { // the Android app's cache folder
		return d
	}
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, filepath.Base(configDir()))
}
