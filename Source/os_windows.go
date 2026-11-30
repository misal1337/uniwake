package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func chromiumCandidates() []string {
	var out []string
	for _, exe := range []string{"msedge.exe", "chrome.exe", "brave.exe"} {
		for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
			if k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+exe, registry.QUERY_VALUE); err == nil {
				if p, _, err := k.GetStringValue(""); err == nil {
					out = append(out, p)
				}
				k.Close()
			}
		}
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		out = append(out, filepath.Join(os.Getenv(env), `Microsoft\Edge\Application\msedge.exe`))
	}
	return out
}

func openDefault(url string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// systemAccent is WinUI's accent fill for each theme, from the palette Windows derives from the
// user's accent colour: Dark 1 for light mode, Light 2 for dark mode.
func systemAccent() (light, dark string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\Accent`, registry.QUERY_VALUE)
	if err != nil {
		return "", ""
	}
	defer k.Close()
	b, _, err := k.GetBinaryValue("AccentPalette")
	if err != nil || len(b) < 32 {
		return "", ""
	}
	hex := func(i int) string { return fmt.Sprintf("#%02x%02x%02x", b[i], b[i+1], b[i+2]) }
	return hex(4 * 4), hex(1 * 4)
}

// attachConsole lets the GUI-subsystem exe print to the terminal it was started from, for the
// command-line mode.
func attachConsole() {
	const attachParent = ^uint32(0) // ATTACH_PARENT_PROCESS
	k32 := windows.NewLazySystemDLL("kernel32.dll")
	// Handles that were redirected (a pipe or a file) are kept; only missing ones go to the console.
	has := func(f *os.File) bool {
		h := windows.Handle(f.Fd())
		if h == 0 || h == windows.InvalidHandle {
			return false
		}
		t, _ := windows.GetFileType(h)
		return t != windows.FILE_TYPE_UNKNOWN
	}
	if has(os.Stdout) && has(os.Stdin) {
		return
	}
	if r, _, _ := k32.NewProc("AttachConsole").Call(uintptr(attachParent)); r == 0 {
		return
	}
	if !has(os.Stdout) {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stdout = f
			if !has(os.Stderr) {
				os.Stderr = f
			}
			fmt.Println()
		}
	}
	if !has(os.Stdin) {
		if f, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
			os.Stdin = f
			stdin = bufio.NewReader(f)
		}
	}
}

// readHidden reads a line from the console without echoing it.
func readHidden() (string, error) {
	h := windows.Handle(os.Stdin.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err == nil {
		_ = windows.SetConsoleMode(h, mode&^windows.ENABLE_ECHO_INPUT)
		defer windows.SetConsoleMode(h, mode)
	}
	return readLine()
}
