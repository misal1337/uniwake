//go:build windows

package main

import (
	"path/filepath"
	"testing"
)

func TestRDPBackupRoundTrip(t *testing.T) {
	t.Setenv("UNIWAKE_CONFIG_DIR", t.TempDir())
	blob, err := protectRDP("s3cret pass")
	if err != nil {
		t.Fatal(err)
	}
	src := Config{
		Devices: []Device{
			{Console: "c1", Site: "default", MAC: "02:00:00:00:00:01", Name: "Study PC"},
			{Console: "c1", Site: "default", MAC: "02:00:00:00:00:02", Name: "Reception PC"},
			{Console: "c1", Site: "default", MAC: "02:00:00:00:00:03", Name: "No RDP PC"},
		},
		RDP: map[string]RDPEntry{
			"c1/default/02:00:00:00:00:01": {Host: "203.0.113.5", Port: 3390, User: "me", PassBlob: blob},
			"c1/default/02:00:00:00:00:02": {Host: "pc.example.com", User: `PC\admin`},
		},
	}
	if err := saveConfig(src); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "b"+rdpBackupExt)
	if _, err := writeRDPBackup(file, "short"); err != nil { // the API refuses short ones; the format doesn't care
		t.Fatal(err)
	}
	n, err := writeRDPBackup(file, "correct horse")
	if err != nil || n != 2 {
		t.Fatalf("backup: n=%d err=%v", n, err)
	}

	// Another PC: different consoles, one name in another case, one name missing.
	dst := Config{Devices: []Device{
		{Console: "c9", Site: "s", MAC: "02:00:00:00:00:0a", Name: "study pc"},
		{Console: "c9", Site: "s", MAC: "02:00:00:00:00:0b", Name: "Other PC"},
	}}
	if err := saveConfig(dst); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readRDPBackup(file, "wrong password"); err == nil {
		t.Fatal("a wrong password was accepted")
	}
	restored, dropped, err := readRDPBackup(file, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if len(restored) != 1 || restored[0] != "Study PC" || len(dropped) != 1 || dropped[0] != "Reception PC" {
		t.Fatalf("restored %v, dropped %v", restored, dropped)
	}
	c := loadConfig()
	if len(c.RDP) != 1 {
		t.Fatalf("entries: %v", c.RDP)
	}
	e := c.RDP["c9/s/02:00:00:00:00:0a"]
	if e.Host != "203.0.113.5" || e.Port != 3390 || e.User != "me" {
		t.Fatalf("entry: %+v", e)
	}
	if p, err := unprotectRDP(e.PassBlob); err != nil || p != "s3cret pass" {
		t.Fatalf("password %q, %v", p, err)
	}
}
