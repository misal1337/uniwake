//go:build androidapp

package main

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
)

// Remote Desktop on Android phones and tablets: built in (FreeRDP, see android/freerdp). The activity
// opens the session on its own screen (RdpActivity.java); this side keeps the details. The password
// is sealed with the activity's Keystore-protected key, like the API key. There is no Remote Desktop
// on Android TV, nor on a device the library isn't built for: the activity leaves UNIWAKE_RDP unset.
var rdpSupported = os.Getenv("UNIWAKE_RDP") == "1"

const rdpSealLabel = "Uniwake Remote Desktop password"

func protectRDP(pass string) (string, error) { return seal(pass, rdpSealLabel) }

func unprotectRDP(blob string) (string, error) {
	p, err := unseal(blob, rdpSealLabel)
	if err != nil {
		return "", errors.New("the saved Remote Desktop password can't be read on this device: enter it again")
	}
	return p, nil
}

func rdpForgetLogin(string) {}

func rdpFileDialog(uintptr, bool) (string, bool, error) {
	return "", false, errors.New("Remote Desktop backup is only in the Windows app")
}

// rdpSession is what the activity needs to open a session (a private pipe, never a command line).
type rdpSession struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Host  string `json:"host"`
	Port  int    `json:"port"`
	User  string `json:"user"`
	Pass  string `json:"pass"`
	Login bool   `json:"login"` // the login is complete: a password, or an account without one
	Res   string `json:"res"`
	Scale int    `json:"scale"`
	Admin bool   `json:"admin"`
}

func rdpConnect(d Device, way int, ways []RDPEntry, pass string) error {
	e := ways[way]
	name := rdpName(d)
	if len(ways) > 1 {
		name += " · " + e.label()
	}
	b, err := json.Marshal(rdpSession{sessionID(d.id(), way, e), name, e.Host, e.port(), e.User, pass,
		e.User != "" && (pass != "" || e.Blank), e.Res, e.Scale, e.Admin})
	if err != nil {
		return err
	}
	say("rdp", string(b))
	return nil
}

// sessionID names a session by its device and the way it was opened: "<device>#<way>#<address>". The
// address is there so that a session kept open while its details are edited changes no other way.
func sessionID(id string, way int, e RDPEntry) string {
	return id + "#" + strconv.Itoa(way) + "#" + e.address()
}

// sessionWay finds what sessionID named.
func sessionWay(c Config, sid string) (id string, ways []RDPEntry, way int, ok bool) {
	p := strings.Split(sid, "#")
	if len(p) < 3 {
		return "", nil, 0, false
	}
	addr := p[len(p)-1]
	way, err := strconv.Atoi(p[len(p)-2])
	id = strings.Join(p[:len(p)-2], "#")
	e, has := c.RDP[id]
	if err != nil || !has {
		return "", nil, 0, false
	}
	ways = e.ways()
	if way < 0 || way >= len(ways) || ways[way].address() != addr {
		return "", nil, 0, false
	}
	return id, ways, way, true
}

// fromActivity handles a line from the activity, with JSON after the tab: "display" when the display
// settings were changed during a session, "login" when a login typed in there is to be remembered.
func fromActivity(line string) {
	kind, v, _ := strings.Cut(strings.TrimRight(line, "\r\n"), "\t")
	var in struct {
		ID    string `json:"id"`
		Res   string `json:"res"`
		Scale int    `json:"scale"`
		User  string `json:"user"`
		Pass  string `json:"pass"`
	}
	if json.Unmarshal([]byte(v), &in) != nil {
		return
	}
	c := loadConfig()
	id, ways, way, ok := sessionWay(c, in.ID)
	if !ok {
		return
	}
	e := &ways[way]
	switch kind {
	case "display":
		if checkDisplay(in.Res, in.Scale) != nil {
			return
		}
		e.Res, e.Scale = in.Res, in.Scale
	case "login":
		if in.User == "" || len(in.User) > 256 || len(in.Pass) > 512 {
			return
		}
		e.User, e.PassBlob, e.Blank = in.User, "", in.Pass == ""
		if !e.Blank {
			var err error
			if e.PassBlob, err = protectRDP(in.Pass); err != nil {
				return
			}
		}
	default:
		return
	}
	c.RDP[id] = joinWays(ways)
	_ = saveConfig(c)
}
