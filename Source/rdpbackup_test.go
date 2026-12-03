//go:build windows

package main

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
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

// PCs behind one address, one with a password and two without (the user's own set-up): the backup
// keeps each one's kind of login, and after restoring, connecting hands Windows the right one.
func TestRDPBackupKeepsBlankAndPasswordLogins(t *testing.T) {
	t.Setenv("UNIWAKE_CONFIG_DIR", t.TempDir())
	blob, err := protectRDP("pw for PC3")
	if err != nil {
		t.Fatal(err)
	}
	dev := func(mac, name string) Device { return Device{Console: "c1", Site: "s", MAC: mac, Name: name} }
	src := Config{
		Devices: []Device{dev("02:00:00:00:00:03", "PC3"), dev("02:00:00:00:00:04", "PC4"), dev("02:00:00:00:00:05", "PC5")},
		RDP: map[string]RDPEntry{
			"c1/s/02:00:00:00:00:03": {Host: "office.example.com", Port: 203, User: "PC3", PassBlob: blob},
			"c1/s/02:00:00:00:00:04": {Host: "office.example.com", Port: 204, User: "PC4", Blank: true},
			"c1/s/02:00:00:00:00:05": {Host: "office.example.com", Port: 205, User: "PC5", Blank: true},
		},
	}
	if err := saveConfig(src); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "b"+rdpBackupExt)
	if n, err := writeRDPBackup(file, "correct horse"); err != nil || n != 3 {
		t.Fatalf("backup: n=%d err=%v", n, err)
	}
	// A fresh install: the same PCs, no Remote Desktop details yet.
	if err := saveConfig(Config{Devices: src.Devices}); err != nil {
		t.Fatal(err)
	}
	restored, dropped, err := readRDPBackup(file, "correct horse")
	if err != nil || len(restored) != 3 || len(dropped) != 0 {
		t.Fatalf("restored %v, dropped %v, %v", restored, dropped, err)
	}
	c := loadConfig()
	pc3, pc4, pc5 := c.RDP["c1/s/02:00:00:00:00:03"], c.RDP["c1/s/02:00:00:00:00:04"], c.RDP["c1/s/02:00:00:00:00:05"]
	if pc3.Blank || pc3.User != "PC3" || pc3.Port != 203 {
		t.Fatalf("PC3: %+v", pc3)
	}
	if p, err := unprotectRDP(pc3.PassBlob); err != nil || p != "pw for PC3" {
		t.Fatalf("PC3 password %q, %v", p, err)
	}
	if !pc4.Blank || pc4.PassBlob != "" || !pc5.Blank || pc5.PassBlob != "" {
		t.Fatalf("PC4 %+v, PC5 %+v", pc4, pc5)
	}

	// Connecting after the restore: each one leaves its own login for the shared address.
	host := "uniwake-test3.invalid"
	defer func() {
		rdpForgetLogin(host)
		for _, k := range []string{host, host + ":203", host + ":204", host + ":205"} {
			_ = registry.DeleteKey(registry.CURRENT_USER, `Software\Microsoft\Terminal Server Client\Servers\`+k)
		}
	}()
	for _, s := range []struct {
		e    RDPEntry
		want string
	}{{pc3, "PC3"}, {pc4, "PC4"}, {pc3, "PC3"}, {pc5, "PC5"}} {
		s.e.Host = host
		pass := ""
		if s.e.PassBlob != "" {
			if pass, err = unprotectRDP(s.e.PassBlob); err != nil {
				t.Fatal(err)
			}
		}
		if err := prepareRDPLogin(s.e, pass); err != nil {
			t.Fatal(err)
		}
		if got := rdpLoginUser(host); got != s.want {
			t.Fatalf("after %s: login user %q", s.want, got)
		}
	}
}
