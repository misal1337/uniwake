//go:build androidapp

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Settings saved by 2.2 must survive the update: key, devices and Remote Desktop details.
func TestSettingsFrom22(t *testing.T) {
	masterKey = bytes.Repeat([]byte{7}, 32)
	dir := t.TempDir()
	t.Setenv("UNIWAKE_CONFIG_DIR", dir)
	var k Config
	if err := saveSecret(&k, "0123456789abcdef-key"); err != nil {
		t.Fatal(err)
	}
	old := `{"keyExpires":"2027-01-30","keyHint":"-key","keyStore":"android-keystore","keyBlob":"` + k.KeyBlob + `",
	 "devices":[{"console":"c","consoleName":"Home","site":"default","mac":"02:00:00:00:00:01","name":"Study PC"}],
	 "rdp":{"c/default/02:00:00:00:00:01":{"host":"pc.example.com","port":3390,"user":"Jo"}}}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	id := "c/default/02:00:00:00:00:01"
	fromActivity("display\t{\"id\":\"" + id + "#0#pc.example.com:3390\",\"res\":\"1920x1080\",\"scale\":150}\n")
	fromActivity("display\t{\"id\":\"" + id + "#0#pc.example.com:3390\",\"res\":\"nonsense\",\"scale\":150}\n")
	if key, err := readKey(); err != nil || key != "0123456789abcdef-key" {
		t.Fatalf("key: %q %v", key, err)
	}
	c := loadConfig()
	e := c.RDP[id]
	if len(c.Devices) != 1 || c.Devices[0].Name != "Study PC" || c.KeyExpires != "2027-01-30" {
		t.Fatalf("devices or expiry lost: %+v", c)
	}
	if e.Host != "pc.example.com" || e.Port != 3390 || e.User != "Jo" || e.Res != "1920x1080" || e.Scale != 150 {
		t.Fatalf("Remote Desktop details: %+v", e)
	}
}

func TestRDPPasswordSealed(t *testing.T) {
	masterKey = bytes.Repeat([]byte{7}, 32)
	b, err := protectRDP("pä55")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := unprotectRDP(b); err != nil || p != "pä55" {
		t.Fatalf("%q %v", p, err)
	}
	if _, err := unseal(b, "Uniwake API key"); err == nil {
		t.Fatal("a Remote Desktop password opened as an API key")
	}
}

// A login typed in during a session is remembered, with or without a password.
func TestRememberLogin(t *testing.T) {
	masterKey = bytes.Repeat([]byte{7}, 32)
	t.Setenv("UNIWAKE_CONFIG_DIR", t.TempDir())
	if err := saveConfig(Config{RDP: map[string]RDPEntry{"a": {Host: "h", Port: 3390, User: "Old", Res: "75", Admin: true}}}); err != nil {
		t.Fatal(err)
	}
	fromActivity("login\t{\"id\":\"a#0#h:3390\",\"user\":\"Jo\",\"pass\":\"pw\"}\n")
	e := loadConfig().RDP["a"]
	if p, err := unprotectRDP(e.PassBlob); err != nil || p != "pw" || e.User != "Jo" || e.Blank || e.Res != "75" || !e.Admin || e.Port != 3390 {
		t.Fatalf("%+v %q %v", e, p, err)
	}
	fromActivity("login\t{\"id\":\"a#0#h:3390\",\"user\":\"Jo\",\"pass\":\"\"}\n")
	if e = loadConfig().RDP["a"]; !e.Blank || e.PassBlob != "" {
		t.Fatalf("blank: %+v", e)
	}
}

// With several ways to connect, a session changes only the one it was opened with.
func TestSessionChangesItsOwnWay(t *testing.T) {
	masterKey = bytes.Repeat([]byte{7}, 32)
	t.Setenv("UNIWAKE_CONFIG_DIR", t.TempDir())
	ways := []RDPEntry{{Host: "pc.example.com", User: "Jo"}, {Name: "Office", Host: "192.168.1.5", User: "Jo"}, {Host: "fd7a:115c:a1e0::5", User: "Jo"}}
	if err := saveConfig(Config{RDP: map[string]RDPEntry{"c/d#1/m": joinWays(ways)}}); err != nil {
		t.Fatal(err)
	}
	for way := range ways {
		fromActivity("display\t{\"id\":\"" + sessionID("c/d#1/m", way, ways[way]) + "\",\"res\":\"75\",\"scale\":" + []string{"110", "120", "130"}[way] + "}\n")
	}
	fromActivity("display\t{\"id\":\"c/d#1/m#1#192.168.1.9\",\"res\":\"50\",\"scale\":200}\n") // edited since: not this way any more
	got := loadConfig().RDP["c/d#1/m"].ways()
	if len(got) != 3 || got[0].Scale != 110 || got[1].Scale != 120 || got[2].Scale != 130 || got[1].Name != "Office" || got[1].Res != "75" {
		t.Fatalf("%+v", got)
	}
}
