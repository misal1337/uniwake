//go:build !windows && !androidapp

package main

import "errors"

// Remote Desktop is only in the Windows app (Windows' own Remote Desktop Connection) and the Android
// app (rdp_androidapp.go).
const rdpSupported = false

var errNoRDP = errors.New("Remote Desktop is only in the Windows and Android apps")

func protectRDP(string) (string, error)         { return "", errNoRDP }
func unprotectRDP(string) (string, error)       { return "", errNoRDP }
func rdpConnect(Device, int, []RDPEntry, string) error { return errNoRDP }
func rdpForgetLogin(string)                     {}

func rdpFileDialog(uintptr, bool) (string, bool, error) { return "", false, errNoRDP }
