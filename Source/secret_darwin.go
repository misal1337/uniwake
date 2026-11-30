package main

import (
	"errors"
	"os/exec"
	"strings"
)

// On macOS the key goes to the login Keychain. The command is fed to `security -i` on stdin, so the
// key never shows up in a process list.

const kcService, kcAccount = "Uniwake", "site-manager-api-key"

func saveSecret(c *Config, key string) error {
	if strings.ContainsAny(key, "\"\\\r\n") {
		return errors.New("the key contains characters an API key can't have")
	}
	cmd := exec.Command("/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(`add-generic-password -U -s "` + kcService + `" -a "` + kcAccount + `" -l "Uniwake API key" -w "` + key + "\"\n")
	if out, err := cmd.CombinedOutput(); err != nil || strings.Contains(string(out), "error") {
		return errors.New("couldn't save the key in the Keychain: " + strings.TrimSpace(string(out)))
	}
	c.KeyStore = "keychain"
	return nil
}

func loadSecret(c *Config) (string, error) {
	out, err := exec.Command("/usr/bin/security", "find-generic-password", "-s", kcService, "-a", kcAccount, "-w").Output()
	if err != nil {
		return "", errors.New("the key isn't in the Keychain any more: enter it again")
	}
	return strings.TrimSpace(string(out)), nil
}

func clearSecret(c *Config) {
	_ = exec.Command("/usr/bin/security", "delete-generic-password", "-s", kcService, "-a", kcAccount).Run()
}
