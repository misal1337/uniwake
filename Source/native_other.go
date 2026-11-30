//go:build !(windows && amd64)

package main

// Only Windows (x64) gets the app's own window; elsewhere the page opens in a browser app window.

func nativeWindowSupported() bool      { return false }
func runNativeWindow(url string) error { return nil }
func notifyLookChanged()               {}
func showExistingWindow()              {}
func windowOp(op string) bool          { return false }
