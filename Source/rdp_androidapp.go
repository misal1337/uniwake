//go:build androidapp

package main

import (
	"errors"
	"net/url"
	"strings"
)

// Remote Desktop on Android: the activity opens the PC in Microsoft's Windows App (or another app
// that takes rdp:// links). The link carries the address, port and user name only. A password can't
// go in it, so Uniwake doesn't ask for one here: the Remote Desktop app asks when it connects.
const rdpSupported = true

var errNoRDPPassword = errors.New("passwords are kept by the Remote Desktop app on Android")

func protectRDP(string) (string, error)   { return "", errNoRDPPassword }
func unprotectRDP(string) (string, error) { return "", errNoRDPPassword }
func rdpForgetLogin(string)               {}

func rdpFileDialog(uintptr, bool) (string, bool, error) {
	return "", false, errors.New("Remote Desktop backup is only in the Windows app")
}

// rdpLink is Microsoft's Remote Desktop link: rdp://full%20address=s:host:port&username=s:name
func rdpLink(e RDPEntry) string {
	l := "rdp://full%20address=s:" + e.address()
	if e.User != "" {
		l += "&username=s:" + strings.ReplaceAll(url.QueryEscape(e.User), "+", "%20")
	}
	return l
}

func rdpConnect(e RDPEntry, _ string) error {
	say("rdp", rdpLink(e))
	return nil
}
