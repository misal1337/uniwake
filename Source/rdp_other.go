//go:build !windows

package main

import "errors"

// Remote Desktop is only in the Windows app (it starts Windows' own Remote Desktop Connection).
const rdpSupported = false

var errNoRDP = errors.New("Remote Desktop is only in the Windows app")

func protectRDP(string) (string, error)   { return "", errNoRDP }
func unprotectRDP(string) (string, error) { return "", errNoRDP }
func rdpConnect(RDPEntry, string) error   { return errNoRDP }
func rdpForgetLogin(string)               {}

func rdpFileDialog(uintptr, bool) (string, bool, error) { return "", false, errNoRDP }
