//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func postRDP(t *testing.T, in any) (map[string]any, error) {
	t.Helper()
	b, _ := json.Marshal(in)
	out, err := (&server{}).apiRDP(nil, httptest.NewRequest("POST", "/api/rdp", bytes.NewReader(b)))
	if err != nil {
		return nil, err
	}
	b, _ = json.Marshal(out)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m, nil
}

// Details saved by 2.2 are the first way; more are added beside them, each keeping its own password.
func TestSeveralWaysToConnect(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("UNIWAKE_CONFIG_DIR", dir)
	blob, err := protectRDP("pw one")
	if err != nil {
		t.Fatal(err)
	}
	blobJSON, _ := json.Marshal(blob)
	id := "c1/s/02:00:00:00:00:05"
	old := `{"devices":[{"console":"c1","consoleName":"Office","site":"s","mac":"02:00:00:00:00:05","name":"PC5"}],
	 "rdp":{"` + id + `":{"host":"uniwake-test5.invalid","port":205,"user":"PC5","passBlob":` + string(blobJSON) + `}}}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := postRDP(t, map[string]any{"action": "get", "id": id})
	if err != nil || len(r["ways"].([]any)) != 1 || r["ways"].([]any)[0].(map[string]any)["label"] != "DDNS" {
		t.Fatalf("get: %v %v", r, err)
	}

	first := rdpWayIn{From: 0, Host: "uniwake-test5.invalid", Port: "205", User: "PC5"}
	lan := rdpWayIn{From: 0, Host: "192.0.2.205", Name: " Office  LAN ", User: "PC5"}   // the first one's login
	ts := rdpWayIn{From: -1, Host: "100.64.0.5", User: "PC5", Password: "pw two"}       // its own
	blank := rdpWayIn{From: 0, Host: "pc5.example.invalid", User: "guest", Blank: true} // none
	if _, err = postRDP(t, map[string]any{"action": "save", "id": id, "ways": []rdpWayIn{first, lan, ts, blank}}); err != nil {
		t.Fatal(err)
	}
	pw := func(e RDPEntry) string {
		if e.PassBlob == "" {
			return ""
		}
		p, err := unprotectRDP(e.PassBlob)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	check := func(what string, ways []RDPEntry) {
		t.Helper()
		if len(ways) != 4 || pw(ways[0]) != "pw one" || pw(ways[1]) != "pw one" || pw(ways[2]) != "pw two" || pw(ways[3]) != "" || !ways[3].Blank ||
			ways[1].label() != "Office LAN" || ways[2].label() != "Tailscale" || ways[0].Port != 205 || ways[1].port() != 3389 {
			t.Fatalf("%s: %+v", what, ways)
		}
	}
	check("saved", loadConfig().RDP[id].ways())

	// Through a backup.
	file := filepath.Join(t.TempDir(), "b"+rdpBackupExt)
	if n, err := writeRDPBackup(file, "correct horse"); err != nil || n != 1 {
		t.Fatalf("backup: %d %v", n, err)
	}
	c := loadConfig()
	c.RDP = nil
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	if restored, _, err := readRDPBackup(file, "correct horse"); err != nil || len(restored) != 1 {
		t.Fatalf("restore: %v %v", restored, err)
	}
	check("restored", loadConfig().RDP[id].ways())

	// The first one removed: the others keep their passwords.
	lan.From, ts.From, ts.Password = 1, 2, ""
	if _, err = postRDP(t, map[string]any{"action": "save", "id": id, "ways": []rdpWayIn{lan, ts}}); err != nil {
		t.Fatal(err)
	}
	if w := loadConfig().RDP[id].ways(); len(w) != 2 || pw(w[0]) != "pw one" || pw(w[1]) != "pw two" {
		t.Fatalf("after removing: %+v", w)
	}

	if _, err = postRDP(t, map[string]any{"action": "save", "id": id, "ways": []rdpWayIn{lan, lan, lan, lan, lan, lan}}); err == nil {
		t.Fatal("six ways were accepted")
	}
	bad := lan
	bad.Host = "not a host"
	if _, err = postRDP(t, map[string]any{"action": "save", "id": id, "ways": []rdpWayIn{ts, bad}}); err == nil || !strings.HasPrefix(err.Error(), "Office LAN: ") {
		t.Fatalf("bad address: %v", err)
	}
	if _, err = postRDP(t, map[string]any{"action": "connect", "id": id, "way": 7}); err == nil {
		t.Fatal("connected to a way that isn't there")
	}
}
