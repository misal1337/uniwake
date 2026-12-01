//go:build !androidapp

package main

const androidApp = false

func runAndroid()       {}
func say(kind, v string) {} // the Android activity's channel; desktops have none
