//go:build !(windows && amd64)

package main

// Only Windows (x64) gets the app's own native window; elsewhere the page opens in a browser app
// window (or the Android app's WebView).

func nativeWindowSupported() bool     { return false }
func runNativeWindow(s *server) error { return nil }
func notifyLookChanged()              {}
func showExistingWindow()             {}
func windowOp(op string) bool         { return false }
