package main

import "testing"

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
	if got := sharesAddress(c, id(1), "adarsha.example.com"); got != "PC4" {
		t.Fatalf("PC5: %q", got)
	}
	if got := sharesAddress(c, id(2), "home.example.com"); got != "" {
		t.Fatalf("PC0: %q", got)
	}
}
