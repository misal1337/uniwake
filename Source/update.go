package main

// Updates from the app's GitHub releases, only when the user presses the button: nothing is checked
// in the background. On Windows a newer release's exe is downloaded, checked against the SHA-256
// digest GitHub publishes for it, swapped in for the running exe, and started; elsewhere the release
// page opens.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const updateRepo = "misal1337/uniwake"

type release struct {
	Tag     string `json:"tag_name"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	HTMLURL string `json:"html_url"`
	Assets  []struct {
		Name   string `json:"name"`
		URL    string `json:"url"` // the API address: with Accept octet-stream it serves the current file
		Size   int64  `json:"size"`
		Digest string `json:"digest"` // "sha256:…"
	} `json:"assets"`
}

func latestRelease(ctx context.Context) (*release, error) {
	src := "https://api.github.com/repos/" + updateRepo + "/releases/latest"
	if test := os.Getenv("UNIWAKE_UPDATE_TEST_URL"); test != "" { // for testing the update path
		src = test
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", src, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Uniwake/"+appVersion)
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, errors.New("can't reach github.com: check this computer's internet connection")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 404:
		return nil, nil // no release yet (or the repository isn't public yet)
	case 403, 429:
		return nil, errors.New("GitHub is limiting requests from this connection: try again later")
	default:
		return nil, fmt.Errorf("GitHub answered HTTP %d", resp.StatusCode)
	}
	var r release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
		return nil, err
	}
	return &r, nil
}

// newerVersion compares dotted versions like "v1.10" and "1.9".
func newerVersion(latest, current string) bool {
	parse := func(v string) []int {
		var out []int
		for _, p := range strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".") {
			n, _ := strconv.Atoi(strings.TrimFunc(p, func(r rune) bool { return r < '0' || r > '9' }))
			out = append(out, n)
		}
		return out
	}
	a, b := parse(latest), parse(current)
	for i := 0; i < max(len(a), len(b)); i++ {
		x, y := 0, 0
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// UpdateInfo is what the page shows after a check.
type UpdateInfo struct {
	Current    string `json:"current"`
	Latest     string `json:"latest,omitempty"`
	Newer      bool   `json:"newer"`
	None       bool   `json:"none"` // nothing has been released yet
	Notes      string `json:"notes,omitempty"`
	Page       string `json:"page,omitempty"`
	CanInstall bool   `json:"canInstall"` // Windows: the app can replace itself
}

func checkUpdate(ctx context.Context) (*UpdateInfo, *release, error) {
	r, err := latestRelease(ctx)
	if err != nil {
		return nil, nil, err
	}
	info := &UpdateInfo{Current: appVersion, Page: "https://github.com/" + updateRepo + "/releases"}
	if r == nil {
		info.None = true
		return info, nil, nil
	}
	info.Latest = strings.TrimPrefix(r.Tag, "v")
	info.Newer = newerVersion(r.Tag, appVersion)
	info.Notes = r.Body
	if r.HTMLURL != "" {
		info.Page = r.HTMLURL
	}
	info.CanInstall = runtime.GOOS == "windows" && exeAsset(r) >= 0
	return info, r, nil
}

func exeAsset(r *release) int {
	for i, a := range r.Assets {
		if strings.HasSuffix(strings.ToLower(a.Name), ".exe") {
			return i
		}
	}
	return -1
}

// installUpdate downloads the release's exe, checks its digest, puts it in place of the running exe
// (which Windows allows to be renamed, not overwritten) and starts it. The caller then quits.
func installUpdate(ctx context.Context, r *release) error {
	i := exeAsset(r)
	if i < 0 {
		return errors.New("this release has no Windows program to install")
	}
	a := r.Assets[i]
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self, _ = filepath.EvalSymlinks(self)
	req, _ := http.NewRequestWithContext(ctx, "GET", a.URL, nil)
	req.Header.Set("Accept", "application/octet-stream") // the asset API: never a stale cached copy
	req.Header.Set("User-Agent", "Uniwake/"+appVersion)
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return errors.New("the download failed: check this computer's internet connection")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("the download failed (HTTP %d)", resp.StatusCode)
	}
	newPath, oldPath := self+".new", self+".old"
	f, err := os.Create(newPath)
	if err != nil {
		return errors.New("can't write next to the program (is it in a protected folder?): download it from the release page instead")
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 200<<20))
	f.Close()
	if err != nil || (a.Size > 0 && n != a.Size) {
		os.Remove(newPath)
		return errors.New("the download was incomplete: try again")
	}
	if want, ok := strings.CutPrefix(a.Digest, "sha256:"); ok && !strings.EqualFold(want, hex.EncodeToString(h.Sum(nil))) {
		os.Remove(newPath)
		return errors.New("the downloaded file doesn't match GitHub's checksum, so it wasn't installed")
	}
	os.Remove(oldPath)
	if err := os.Rename(self, oldPath); err != nil {
		os.Remove(newPath)
		return errors.New("can't replace the running program: download it from the release page instead")
	}
	if err := os.Rename(newPath, self); err != nil {
		os.Rename(oldPath, self)
		return errors.New("can't put the new version in place: the old one was kept")
	}
	cmd := exec.Command(self, "--updated")
	if err := cmd.Start(); err != nil {
		os.Rename(oldPath, self+".failed")
		return err
	}
	return nil
}

// afterUpdate runs in the new version: the old exe can be deleted once the old copy has quit.
func afterUpdate() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	old := self + ".old"
	go func() {
		for i := 0; i < 30; i++ { // the old copy may still be closing
			if err := os.Remove(old); err == nil || os.IsNotExist(err) {
				return
			}
			time.Sleep(time.Second)
		}
	}()
}
