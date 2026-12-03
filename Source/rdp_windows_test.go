package main

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

// Two PCs behind one address (the user's PC4 and PC5): with passwords saved in Uniwake, each connection
// leaves that PC's login; without one, the other PC's login is removed so Windows asks instead of
// sending the wrong password.
func TestRDPLoginSwitchesBetweenPCsOnOneAddress(t *testing.T) {
	const servers = `Software\Microsoft\Terminal Server Client\Servers\`
	host := "uniwake-test2.invalid"
	defer func() {
		rdpForgetLogin(host)
		for _, k := range []string{host, host + ":204", host + ":205"} {
			_ = registry.DeleteKey(registry.CURRENT_USER, servers+k)
		}
	}()
	pc4 := RDPEntry{Host: host, Port: 204, User: "PC4"}
	pc5 := RDPEntry{Host: host, Port: 205, User: "PC5"}
	steps := []struct {
		e    RDPEntry
		pass string
		want string
	}{
		{pc4, "pw4", "PC4"}, {pc5, "pw5", "PC5"}, {pc4, "pw4", "PC4"}, // passwords in Uniwake
		{pc5, "", ""},       // no password for PC5: PC4's login goes, Windows asks
		{pc4, "pw4", "PC4"}, // and back
		{pc4, "", "PC4"},    // a login of the same user is kept
		// accounts without a password (the user's PCs): each connection leaves that PC's own login
		{RDPEntry{Host: host, Port: 205, User: "PC5", Blank: true}, "", "PC5"},
		{RDPEntry{Host: host, Port: 204, User: "PC4", Blank: true}, "", "PC4"},
		{RDPEntry{Host: host, Port: 205, User: "PC5", Blank: true}, "", "PC5"},
	}
	for i, s := range steps {
		if err := prepareRDPLogin(s.e, s.pass); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		if got := rdpLoginUser(host); got != s.want {
			t.Fatalf("step %d (%s): saved login user %q, want %q", i, s.e.User, got, s.want)
		}
	}
}

// Two PCs behind one address: each connection must leave its own user name as Remote Desktop's hint.
func TestRDPUserHintFollowsDevice(t *testing.T) {
	const servers = `Software\Microsoft\Terminal Server Client\Servers\`
	host := "uniwake-test.invalid"
	defer func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, servers+host)
		_ = registry.DeleteKey(registry.CURRENT_USER, servers+host+":205")
		_ = registry.DeleteKey(registry.CURRENT_USER, servers+host+":204")
	}()
	hint := func(name string) string {
		k, err := registry.OpenKey(registry.CURRENT_USER, servers+name, registry.QUERY_VALUE)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		defer k.Close()
		v, _, err := k.GetStringValue("UsernameHint")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return v
	}
	setRDPUserHint(RDPEntry{Host: host, Port: 204, User: "PC4"})
	if h := hint(host); h != "PC4" {
		t.Fatalf("after PC4: %q", h)
	}
	setRDPUserHint(RDPEntry{Host: host, Port: 205, User: "PC5"})
	if h, hp := hint(host), hint(host+":205"); h != "PC5" || hp != "PC5" {
		t.Fatalf("after PC5: %q, %q", h, hp)
	}
	setRDPUserHint(RDPEntry{Host: host, Port: 204, User: "PC4"})
	if h := hint(host); h != "PC4" {
		t.Fatalf("back to PC4: %q", h)
	}
}
