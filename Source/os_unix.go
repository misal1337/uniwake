//go:build (darwin || linux) && !androidapp

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func chromiumCandidates() []string {
	if runtime.GOOS == "darwin" {
		var out []string
		home, _ := os.UserHomeDir()
		for _, app := range []string{
			"Google Chrome.app/Contents/MacOS/Google Chrome",
			"Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"Brave Browser.app/Contents/MacOS/Brave Browser",
			"Chromium.app/Contents/MacOS/Chromium",
			"Vivaldi.app/Contents/MacOS/Vivaldi",
		} {
			out = append(out, filepath.Join("/Applications", app), filepath.Join(home, "Applications", app))
		}
		return out
	}
	// Proper packages first, Snap ones (Ubuntu's Chromium) after them.
	var out, snaps []string
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable", "brave-browser", "brave", "vivaldi"} {
		if p, err := exec.LookPath(name); err == nil {
			if r, err := filepath.EvalSymlinks(p); err == nil && strings.HasPrefix(r, "/snap/") || strings.HasPrefix(p, "/snap/") {
				snaps = append(snaps, "/snap/bin/"+filepath.Base(p))
			} else {
				out = append(out, p)
			}
		}
	}
	return append(out, snaps...)
}

func openDefault(url string) {
	if runtime.GOOS == "darwin" {
		_ = exec.Command("open", url).Start()
		return
	}
	_ = exec.Command("xdg-open", url).Start()
}

func hideConsole(*exec.Cmd) {}

func systemAccent() (light, dark string) { return "", "" }

func attachConsole() {}

// readHidden reads a line from the terminal without echoing it.
func readHidden() (string, error) {
	stty := func(arg string) error {
		c := exec.Command("stty", arg)
		c.Stdin = os.Stdin // stty acts on the terminal on its stdin
		return c.Run()
	}
	if stty("-echo") == nil {
		defer stty("echo")
	}
	return readLine()
}
