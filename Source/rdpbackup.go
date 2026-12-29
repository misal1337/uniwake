package main

// Remote Desktop backup (Windows app): every PC's address, port, user name and password in one file,
// encrypted with a password the user chooses (PBKDF2-SHA256 → AES-256-GCM), so it can be carried to
// another PC or Windows account. Restoring gives each PC in the list the login saved under the same
// PC name; logins whose names aren't in the list are left out.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	rdpBackupFormat = "uniwake-rdp-backup"
	rdpBackupExt    = ".uwrdp"
	rdpBackupIter   = 600000
)

type rdpBackupFile struct {
	Format     string `json:"format"`
	Version    int    `json:"version"`
	KDF        string `json:"kdf"`
	Iterations int    `json:"iterations"`
	Salt       []byte `json:"salt"`
	Nonce      []byte `json:"nonce"`
	Data       []byte `json:"data"`
}

type rdpBackupPC struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port,omitempty"`
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
	Blank    bool   `json:"blank,omitempty"` // the account has no password

	Way  string        `json:"way,omitempty"`  // the name of this way to connect, if the user gave it one
	More []rdpBackupPC `json:"more,omitempty"` // the PC's other ways to connect (Uniwake 2.2 and older skip them)
}

// backupWay is one way to connect, with its password in the clear (the file is encrypted as a whole).
func backupWay(e RDPEntry) (rdpBackupPC, error) {
	pc := rdpBackupPC{Way: e.Name, Host: e.Host, Port: e.port(), User: e.User, Blank: e.Blank}
	if e.PassBlob != "" {
		p, err := unprotectRDP(e.PassBlob)
		if err != nil {
			return pc, err
		}
		pc.Password = p
	}
	return pc, nil
}

// entry is the reverse; pc.Host is already checked.
func (pc rdpBackupPC) entry(host string) (RDPEntry, error) {
	n := RDPEntry{Name: cleanWayName(pc.Way), Host: host, Port: pc.Port, User: pc.User, Blank: pc.Blank && pc.Password == ""}
	if n.Port < 1 || n.Port > 65535 {
		n.Port = 3389
	}
	var err error
	if pc.Password != "" {
		n.PassBlob, err = protectRDP(pc.Password)
	}
	return n, err
}

type rdpBackupBody struct {
	Made string        `json:"made"`
	PCs  []rdpBackupPC `json:"pcs"`
}

// rdpName is the name a PC is matched by: its name in the list (its MAC if it has none).
func rdpName(d Device) string {
	if n := strings.TrimSpace(d.Name); n != "" {
		return n
	}
	return d.MAC
}

// aad ties the header to the encrypted data, so neither can be swapped on its own.
func (f rdpBackupFile) aad() []byte {
	return []byte(f.Format + "/1/pbkdf2-sha256")
}

func rdpBackupKey(password string, salt []byte, iter int) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, iter, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// writeRDPBackup saves every PC that has Remote Desktop details; it returns how many.
func writeRDPBackup(path, password string) (int, error) {
	c := loadConfig()
	body := rdpBackupBody{Made: time.Now().Format(time.RFC3339)}
	for _, d := range c.Devices {
		e, ok := c.RDP[d.id()]
		if !ok {
			continue
		}
		var pc rdpBackupPC
		for i, w := range e.ways() {
			b, err := backupWay(w)
			if err != nil {
				return 0, errors.New(rdpName(d) + ": " + err.Error())
			}
			if i == 0 {
				pc = b
				pc.Name = rdpName(d)
			} else {
				pc.More = append(pc.More, b)
			}
		}
		body.PCs = append(body.PCs, pc)
	}
	if len(body.PCs) == 0 {
		return 0, errors.New("no PC in the list has Remote Desktop details to back up")
	}
	plain, err := json.Marshal(body)
	if err != nil {
		return 0, err
	}
	f := rdpBackupFile{Format: rdpBackupFormat, Version: 1, KDF: "pbkdf2-sha256", Iterations: rdpBackupIter,
		Salt: make([]byte, 16)}
	_, _ = rand.Read(f.Salt)
	gcm, err := rdpBackupKey(password, f.Salt, f.Iterations)
	if err != nil {
		return 0, err
	}
	f.Nonce = make([]byte, gcm.NonceSize())
	_, _ = rand.Read(f.Nonce)
	f.Data = gcm.Seal(nil, f.Nonce, plain, f.aad())
	clear(plain)
	out, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		return 0, errors.New("couldn't save the backup: " + err.Error())
	}
	return len(body.PCs), nil
}

// readRDPBackup restores the logins of PCs whose names are in the list; it returns the names
// restored and the names left out.
func readRDPBackup(path, password string) (restored, dropped []string, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, errors.New("couldn't open the backup: " + err.Error())
	}
	var f rdpBackupFile
	if json.Unmarshal(raw, &f) != nil || f.Format != rdpBackupFormat {
		return nil, nil, errors.New("that file isn't a Uniwake Remote Desktop backup")
	}
	if f.Version != 1 || f.KDF != "pbkdf2-sha256" || f.Iterations < 100000 || f.Iterations > 10000000 || len(f.Salt) < 16 {
		return nil, nil, errors.New("this backup was made by a newer Uniwake: update Uniwake first")
	}
	gcm, err := rdpBackupKey(password, f.Salt, f.Iterations)
	if err != nil {
		return nil, nil, err
	}
	if len(f.Nonce) != gcm.NonceSize() {
		return nil, nil, errors.New("the backup is damaged")
	}
	plain, err := gcm.Open(nil, f.Nonce, f.Data, f.aad())
	if err != nil {
		return nil, nil, errors.New("wrong password, or the backup is damaged")
	}
	var body rdpBackupBody
	err = json.Unmarshal(plain, &body)
	clear(plain)
	if err != nil {
		return nil, nil, errors.New("the backup is damaged")
	}

	c := loadConfig()
	if c.RDP == nil {
		c.RDP = map[string]RDPEntry{}
	}
	seen := map[string]bool{}
	for _, pc := range body.PCs {
		key := strings.ToLower(strings.TrimSpace(pc.Name))
		if key == "" || seen[key] {
			continue // a name only counts once (the first one in the file)
		}
		seen[key] = true
		host, herr := cleanHost(pc.Host)
		matched := false
		for _, d := range c.Devices {
			if !strings.EqualFold(rdpName(d), strings.TrimSpace(pc.Name)) || herr != nil {
				continue
			}
			n, err := pc.entry(host)
			if err != nil {
				return nil, nil, err
			}
			for _, m := range pc.More {
				h, herr := cleanHost(m.Host)
				if herr != nil || len(n.More) >= maxRDPWays-1 {
					continue
				}
				w, err := m.entry(h)
				if err != nil {
					return nil, nil, err
				}
				n.More = append(n.More, w)
			}
			if old, ok := c.RDP[d.id()]; ok {
				for _, o := range old.ways() {
					if !n.usesHost(o.Host) {
						rdpForgetLogin(o.Host)
					}
				}
			}
			c.RDP[d.id()] = n
			matched = true
		}
		if matched {
			restored = append(restored, pc.Name)
		} else {
			dropped = append(dropped, pc.Name)
		}
	}
	if len(restored) > 0 {
		if err := saveConfig(c); err != nil {
			return nil, nil, err
		}
	}
	return restored, dropped, nil
}

func (s *server) apiRDPBackup(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Action   string `json:"action"` // "save" or "restore"
		Path     string `json:"path"`   // empty: ask with Windows' file dialog
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if !rdpSupported || androidApp {
		return nil, errors.New("Remote Desktop backup is only in the Windows app")
	}
	save := in.Action == "save"
	if !save && in.Action != "restore" {
		return nil, errors.New("unknown action")
	}
	if save && len([]rune(in.Password)) < 8 {
		return nil, errors.New("choose a password of at least 8 characters")
	}
	if !save && in.Password == "" {
		return nil, errors.New("enter the backup's password")
	}
	path := in.Path
	if path == "" {
		p, ok, err := rdpFileDialog(0, save)
		if err != nil {
			return nil, err
		}
		if !ok {
			return map[string]bool{"cancelled": true}, nil
		}
		path = p
	}
	if !filepath.IsAbs(path) {
		return nil, errors.New("choose where the backup is")
	}
	if save {
		n, err := writeRDPBackup(path, in.Password)
		if err != nil {
			return nil, err
		}
		return map[string]any{"count": n, "file": filepath.Base(path)}, nil
	}
	restored, dropped, err := readRDPBackup(path, in.Password)
	if err != nil {
		return nil, err
	}
	if restored == nil {
		restored = []string{}
	}
	if dropped == nil {
		dropped = []string{}
	}
	return map[string]any{"restored": restored, "dropped": dropped}, nil
}
