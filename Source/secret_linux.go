//go:build !androidapp

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// On Linux the key goes to the desktop keyring through secret-tool (package libsecret-tools), which
// reads it from stdin. Without a keyring (a server, or no secret-tool) it falls back to a file only
// this user can read, and the window says so.

func keyFile() string { return filepath.Join(configDir(), "api-key") }

func secretTool() string {
	p, err := exec.LookPath("secret-tool")
	if err != nil {
		return ""
	}
	return p
}

func saveSecret(c *Config, key string) error {
	if st := secretTool(); st != "" && os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		cmd := exec.Command(st, "store", "--label=Uniwake API key", "application", "uniwake", "kind", "site-manager-api-key")
		cmd.Stdin = strings.NewReader(key)
		done := make(chan error, 1)
		if err := cmd.Start(); err == nil {
			go func() { done <- cmd.Wait() }()
			select {
			case err := <-done:
				if err == nil {
					c.KeyStore = "secret-service"
					return nil
				}
			case <-time.After(20 * time.Second): // a locked keyring can sit on a prompt
				_ = cmd.Process.Kill()
			}
		}
	}
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(keyFile(), []byte(key), 0o600); err != nil {
		return err
	}
	c.KeyStore = "file"
	return nil
}

func loadSecret(c *Config) (string, error) {
	switch c.KeyStore {
	case "secret-service":
		st := secretTool()
		if st == "" {
			return "", errors.New("secret-tool is missing: enter the key again")
		}
		out, err := exec.Command(st, "lookup", "application", "uniwake", "kind", "site-manager-api-key").Output()
		if err != nil || len(strings.TrimSpace(string(out))) == 0 {
			return "", errors.New("the key isn't in the keyring (is it unlocked?): enter it again")
		}
		return strings.TrimSpace(string(out)), nil
	case "file":
		b, err := os.ReadFile(keyFile())
		if err != nil {
			return "", errors.New("the key file is missing: enter the key again")
		}
		return strings.TrimSpace(string(b)), nil
	}
	return "", errNoKey
}

func clearSecret(c *Config) {
	if st := secretTool(); st != "" && c.KeyStore == "secret-service" {
		_ = exec.Command(st, "clear", "application", "uniwake", "kind", "site-manager-api-key").Run()
	}
	_ = os.Remove(keyFile())
}
