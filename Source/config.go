package main

// Settings live in a small JSON file in the user's config folder. The key itself is not in it in the
// clear: it goes to the system's secret store (see secret_*.go), and only a hint (its last four
// characters) and the expiry date the user typed are kept here.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

type Config struct {
	KeyExpires string              `json:"keyExpires,omitempty"` // YYYY-MM-DD, typed by the user (the API can't tell us)
	KeySavedAt string              `json:"keySavedAt,omitempty"` // RFC 3339
	KeyHint    string              `json:"keyHint,omitempty"`    // last four characters
	KeyStore   string              `json:"keyStore,omitempty"`   // where the key went: dpapi, keychain, secret-service, file
	KeyBlob    string              `json:"keyBlob,omitempty"`    // Windows: the DPAPI-protected key, base64
	Devices    []Device            `json:"devices,omitempty"`    // what the user chose to show, in their order
	Theme      string              `json:"theme,omitempty"`      // "" (follow the system), "light", "dark"
	Backdrop   string              `json:"backdrop,omitempty"`   // Windows: "" (Acrylic, the default), "mica", "acrylic", "none" (Solid)
	RDP        map[string]RDPEntry `json:"rdp,omitempty"`        // Windows, Android: Remote Desktop settings by device id
}

// Device is one client the user added to the main window. Name and the console's name are kept from
// when it was added, so the window can show it before the consoles answer.
type Device struct {
	Console     string `json:"console"`
	ConsoleName string `json:"consoleName"`
	Site        string `json:"site"`
	MAC         string `json:"mac"`
	Name        string `json:"name"`
	Img         string `json:"img,omitempty"` // see Host.Img
}

func (d Device) id() string { return d.Console + "/" + d.Site + "/" + d.MAC }

var cfgMu sync.Mutex

// hostOS is the system the page draws itself for ("android" in the Android app).
var hostOS = runtime.GOOS

func configDir() string {
	if d := os.Getenv("UNIWAKE_CONFIG_DIR"); d != "" { // the Android app's private folder
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	name := "Uniwake"
	if runtime.GOOS == "linux" {
		name = "uniwake"
	}
	return filepath.Join(base, name)
}

// migrateOldName moves the settings and cache folders from the app's first name ("UniFi Wake",
// "unifi-wake" on Linux) to the current one, once, so the saved key and device list carry over.
func migrateOldName() {
	old := "UniFi Wake"
	if runtime.GOOS == "linux" {
		old = "unifi-wake"
	}
	for _, dir := range []string{configDir(), cacheDir()} {
		from := filepath.Join(filepath.Dir(dir), old)
		if _, err := os.Stat(dir); err == nil {
			continue // already there
		}
		if _, err := os.Stat(from); err == nil {
			_ = os.Rename(from, dir)
		}
	}
}

func configPath() string { return filepath.Join(configDir(), "settings.json") }

func loadConfig() Config {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	var c Config
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func saveConfig(c Config) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := configPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, configPath())
}

// KeyInfo is what the window shows about the key; never the key itself.
type KeyInfo struct {
	Set      bool   `json:"set"`
	Hint     string `json:"hint,omitempty"`
	Expires  string `json:"expires,omitempty"`
	DaysLeft *int   `json:"daysLeft,omitempty"`
	Store    string `json:"store,omitempty"`
}

func (c Config) keyInfo() KeyInfo {
	ki := KeyInfo{Set: c.KeyStore != "", Hint: c.KeyHint, Expires: c.KeyExpires, Store: storeLabel(c.KeyStore)}
	if d, ok := daysUntil(c.KeyExpires); ok {
		ki.DaysLeft = &d
	}
	return ki
}

// daysUntil counts whole days from today to the date, both local; 0 = expires today.
func daysUntil(date string) (int, bool) {
	t, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return 0, false
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	return int(t.Sub(today).Hours()/24 + 0.5), true
}

func storeLabel(s string) string {
	switch s {
	case "dpapi":
		return "Encrypted for your Windows account (DPAPI)"
	case "keychain":
		return "macOS Keychain"
	case "secret-service":
		return "Desktop keyring (Secret Service)"
	case "file":
		return "File readable only by you (no keyring found)"
	case "android-keystore":
		return "Encrypted with the Android Keystore"
	}
	return ""
}

var errNoKey = errors.New("no API key has been entered yet")

func keyHint(k string) string {
	if len(k) <= 4 {
		return k
	}
	return k[len(k)-4:]
}

// storeKey saves a new key and its expiry. It replaces any previous key.
func storeKey(key, expires string) error {
	c := loadConfig()
	clearSecret(&c)
	if err := saveSecret(&c, key); err != nil {
		return err
	}
	c.KeyHint = keyHint(key)
	c.KeyExpires = expires
	c.KeySavedAt = time.Now().Format(time.RFC3339)
	return saveConfig(c)
}

func readKey() (string, error) {
	c := loadConfig()
	if c.KeyStore == "" {
		return "", errNoKey
	}
	return loadSecret(&c)
}

func forgetKey() error {
	c := loadConfig()
	clearSecret(&c)
	c.KeyStore, c.KeyBlob, c.KeyHint, c.KeyExpires, c.KeySavedAt = "", "", "", "", ""
	return saveConfig(c)
}
