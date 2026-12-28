//go:build androidapp

package main

import "testing"

func TestRDPLink(t *testing.T) {
	for want, e := range map[string]RDPEntry{
		"rdp://full%20address=s:pc.example.com":                                    {Host: "pc.example.com"},
		"rdp://full%20address=s:pc.example.com:3390&username=s:PC%5CJo%20%26%20Co": {Host: "pc.example.com", Port: 3390, User: `PC\Jo & Co`},
		"rdp://full%20address=s:192.0.2.5&username=s:a%2Bb%40example.com":          {Host: "192.0.2.5", User: "a+b@example.com"},
	} {
		if got := rdpLink(e); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}
