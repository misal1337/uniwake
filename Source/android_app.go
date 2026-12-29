//go:build androidapp

package main

// The Android app. Its activity (android/java/…/MainActivity.java) starts this program from the
// APK's native library folder with the "android" argument and:
//   - writes one line on stdin: a 32-byte key (hex) that the activity keeps encrypted with the
//     Android Keystore. The API key is saved encrypted with it (AES-GCM), so the saved key is only
//     readable with the phone's Keystore. stdin then stays open for "display" lines (rdp_androidapp.go); when the activity's process goes
//     away, stdin closes and this program quits.
//   - reads lines on stdout: "url\t<page address>" once the page is ready, and "open\t<link>" when
//     the page wants a link opened in the browser, and "install\t<apk path>" when an update has
//     been downloaded and checked (the activity installs it with Android's package installer), and
//     "rdp\t<JSON>" to open a Remote Desktop session.
//   - sets UNIWAKE_CONFIG_DIR / UNIWAKE_CACHE_DIR (the app's private folders), UNIWAKE_RDP=1 on
//     phones and tablets (not TVs), UNIWAKE_DNS (the
//     phone's DNS servers: Android has no /etc/resolv.conf), TZ, and UNIWAKE_ACCENT_LIGHT/DARK
//     (the Material You colours).
// It is built as a static Linux program (GOOS=linux, CGO off), which runs on Android as it is.

import (
	"bufio"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // Android keeps its zone files where Go doesn't look
)

const androidApp = true

var (
	masterKey []byte
	outMu     sync.Mutex
)

func init() {
	hostOS = "android"
	if os.Getenv("SSL_CERT_DIR") == "" { // the system's root certificates (APEX copy on Android 14+)
		_ = os.Setenv("SSL_CERT_DIR", "/apex/com.android.conscrypt/cacerts:/system/etc/security/cacerts")
	}
	var servers []string
	for _, s := range strings.Split(os.Getenv("UNIWAKE_DNS"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			servers = append(servers, net.JoinHostPort(strings.Split(s, "%")[0], "53"))
		}
	}
	servers = append(servers, "1.1.1.1:53", "8.8.8.8:53") // if the phone's servers don't answer
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var last error
			for _, s := range servers {
				d := net.Dialer{Timeout: 3 * time.Second}
				c, err := d.DialContext(ctx, network, s)
				if err == nil {
					return c, nil
				}
				last = err
			}
			return nil, last
		},
	}
}

func say(kind, v string) {
	outMu.Lock()
	defer outMu.Unlock()
	fmt.Printf("%s\t%s\n", kind, v)
}

func runAndroid() {
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadString('\n')
	if k, e := hex.DecodeString(strings.TrimSpace(line)); err == nil && e == nil && len(k) == 32 {
		masterKey = k
	}
	s := newServer()
	ln, err := s.listen()
	if err != nil {
		fatal(err)
	}
	_ = os.MkdirAll(cacheDir(), 0o700)
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	go s.refreshLoop()
	say("url", s.url())
	for { // until the activity's process goes away
		line, err := in.ReadString('\n')
		if err != nil {
			break
		}
		fromActivity(line)
	}
	_ = srv.Close()
}

// ---- what os_unix.go does on desktops ----

func chromiumCandidates() []string { return nil }
func openDefault(url string)       { say("open", url) }
func hideConsole(*exec.Cmd)        {}
func attachConsole()               {}
func readHidden() (string, error)  { return readLine() }

func systemAccent() (light, dark string) {
	return os.Getenv("UNIWAKE_ACCENT_LIGHT"), os.Getenv("UNIWAKE_ACCENT_DARK")
}

// ---- the API key, sealed with the activity's Keystore-protected key ----

func sealer() (cipher.AEAD, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("the Android Keystore key isn't available: restart the app")
	}
	b, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func seal(v, label string) (string, error) {
	g, err := sealer()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(g.Seal(nonce, nonce, []byte(v), []byte(label))), nil
}

func unseal(blob, label string) (string, error) {
	g, err := sealer()
	if err != nil {
		return "", err
	}
	b, err := base64.StdEncoding.DecodeString(blob)
	if err != nil || len(b) < g.NonceSize() {
		return "", errors.New("damaged")
	}
	p, err := g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], []byte(label))
	return string(p), err
}

func saveSecret(c *Config, key string) (err error) {
	if c.KeyBlob, err = seal(key, "Uniwake API key"); err == nil {
		c.KeyStore = "android-keystore"
	}
	return err
}

func loadSecret(c *Config) (string, error) {
	if c.KeyStore != "android-keystore" {
		return "", errNoKey
	}
	if _, err := sealer(); err != nil {
		return "", err
	}
	k, err := unseal(c.KeyBlob, "Uniwake API key")
	if err != nil {
		return "", errors.New("the saved key can't be read on this phone: enter it again")
	}
	return k, nil
}

func clearSecret(c *Config) { c.KeyBlob = "" }
