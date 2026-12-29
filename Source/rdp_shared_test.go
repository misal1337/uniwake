package main

import (
	"strings"
	"testing"
)

func TestSharesAddress(t *testing.T) {
	c := Config{
		Devices: []Device{{Name: "PC4", MAC: "02:00:00:00:00:04"}, {Name: "PC5", MAC: "02:00:00:00:00:05"}, {Name: "PC0", MAC: "02:00:00:00:00:00"}},
	}
	id := func(i int) string { return c.Devices[i].id() }
	c.RDP = map[string]RDPEntry{
		id(0): {Host: "adarsha.example.com", Port: 204, User: "PC4"},
		id(1): {Host: "ADARSHA.example.com", Port: 205, User: "PC5"},
		id(2): {Host: "home.example.com", Port: 30, User: "PC0"},
	}
	if got := sharesAddress(c, id(1), 0); got != "PC4" {
		t.Fatalf("PC5: %q", got)
	}
	if got := sharesAddress(c, id(2), 0); got != "" {
		t.Fatalf("PC0: %q", got)
	}
	// Two ways of one PC at one address: only a different user matters.
	c.RDP[id(2)] = joinWays([]RDPEntry{{Host: "home.example.com", User: "PC0"}, {Host: "home.example.com", Port: 31, User: "pc0"}, {Name: "Admin", Host: "home.example.com", User: "admin"}})
	if got := sharesAddress(c, id(2), 2); got != "PC0 (DDNS)" {
		t.Fatalf("PC0 as admin: %q", got)
	}
	c.RDP[id(2)] = joinWays(c.RDP[id(2)].ways()[:2])
	if got := sharesAddress(c, id(2), 1); got != "" {
		t.Fatalf("PC0, same user: %q", got)
	}
}

func TestAutoLabel(t *testing.T) {
	for host, want := range map[string]string{
		"": "New", "192.168.1.205": "LAN", "10.0.0.2": "LAN", "172.20.1.1": "LAN", "100.101.102.103": "Tailscale", "100.128.0.1": "Public IP",
		"203.0.113.5": "Public IP", "fd7a:115c:a1e0::1": "Tailscale", "fd00::1": "LAN", "2001:db8::1": "Public IP",
		"pc5.tail1234.ts.net": "Tailscale", "pc5": "LAN", "127.0.0.1": "LAN", "pc5.local": "LAN", "pc5.example.com": "DDNS",
	} {
		if got := autoLabel(host); got != want {
			t.Errorf("%q: %q, want %q", host, got, want)
		}
	}
	if got := cleanWayName("  My \n long " + strings.Repeat("x", 40)); got != "My long "+strings.Repeat("x", 16) {
		t.Errorf("name: %q", got)
	}
}
