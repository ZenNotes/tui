package remote

import (
	"net/url"
	"strings"
	"testing"
)

// The table of packages/shared-domain/src/server-address.test.ts in the
// desktop app, row for row. Change both together: the two apps look a token up
// by the address this gives.
var sharedAddresses = [][2]string{
	// A public name: the token must not go out in the clear.
	{"notes.example.com", "https://notes.example.com"},
	{" Notes.Example.com/zen// ", "https://Notes.Example.com/zen"},
	{"laptop.tailnet.ts.net", "https://laptop.tailnet.ts.net"},
	{"localhost.example.com", "https://localhost.example.com"},
	{"notes.local.example.com", "https://notes.local.example.com"},
	{"notes.example.com:443", "https://notes.example.com:443"},
	{"notes.example.com:7878", "https://notes.example.com:7878"},
	{"notes.example.com:8443/zen", "https://notes.example.com:8443/zen"},
	{"203.0.113.5", "https://203.0.113.5"},
	{"203.0.113.5:7878", "https://203.0.113.5:7878"},
	{"172.32.0.1:7878", "https://172.32.0.1:7878"},
	{"100.128.0.1:7878", "https://100.128.0.1:7878"},
	{"[2001:db8::1]:7878", "https://[2001:db8::1]:7878"},
	// At home, where the server answers plain http.
	{"localhost", "http://localhost"},
	{"localhost:7878", "http://localhost:7878"},
	{"127.0.0.1:7878", "http://127.0.0.1:7878"},
	{"192.168.1.5", "http://192.168.1.5"},
	{"192.168.1.5:7878/", "http://192.168.1.5:7878"},
	{"[::1]:7878", "http://[::1]:7878"},
	{"[fd00::5]", "http://[fd00::5]"},
	{"[fe80::1]:7878", "http://[fe80::1]:7878"},
	{"10.0.0.2:7878", "http://10.0.0.2:7878"},
	{"172.16.4.2:7878", "http://172.16.4.2:7878"},
	{"100.101.102.103:7878", "http://100.101.102.103:7878"},
	{"nas:7878", "http://nas:7878"},
	{"nas", "http://nas"},
	{"nas.local", "http://nas.local"},
	{"NAS.local.", "http://NAS.local."},
	{"nas.local:7878/zen", "http://nas.local:7878/zen"},
	{"zen.home.arpa", "http://zen.home.arpa"},
	{"server.lan", "http://server.lan"},
	// Port 80 is http by name.
	{"notes.example.com:80", "http://notes.example.com:80"},
	// A scheme that was typed is the user's choice.
	{"http://notes.example.com/", "http://notes.example.com"},
	{"http://notes.example.com:7878", "http://notes.example.com:7878"},
	{"HTTP://notes.example.com", "HTTP://notes.example.com"},
	{"https://192.168.1.5:7878", "https://192.168.1.5:7878"},
	{"https://notes.example.com", "https://notes.example.com"},
}

// The rest of the rule, which the shared table does not spell out.
var moreAddresses = [][2]string{
	{"zen.localhost", "http://zen.localhost"},
	{"zen.home", "http://zen.home"},
	{"zen.internal:7878", "http://zen.internal:7878"},
	{"zen.intranet", "http://zen.intranet"},
	{"zen.localdomain", "http://zen.localdomain"},
	{"169.254.10.1:7878", "http://169.254.10.1:7878"},
	{"172.31.255.255", "http://172.31.255.255"},
	{"100.64.0.1", "http://100.64.0.1"},
	{"100.63.255.255", "https://100.63.255.255"},
	{"[fc00::5]:7878", "http://[fc00::5]:7878"},
	{"[febf::1]", "http://[febf::1]"},
	{"[fec0::1]", "https://[fec0::1]"},
	{"[::ffff:192.168.1.5]:7878", "https://[::ffff:192.168.1.5]:7878"},
	{"[2001:db8::1]:80", "http://[2001:db8::1]:80"},
	{"192.168.1.5:443", "https://192.168.1.5:443"},
	{"notes.example.com:443/zen", "https://notes.example.com:443/zen"},
	// A path cannot pass for a port.
	{"notes.example.com/a:80", "https://notes.example.com/a:80"},
	// A public address written as one number, and a name with a full-width dot.
	{"3405803781", "https://3405803781"},
	{"0xcb007105", "https://0xcb007105"},
	{"notes\u3002example\u3002com", "https://notes\u3002example\u3002com"},
}

func TestNormalizeBaseURL(t *testing.T) {
	for _, row := range append(append([][2]string{}, sharedAddresses...), moreAddresses...) {
		typed, want := row[0], row[1]
		if got := NormalizeBaseURL(typed); got != want {
			t.Errorf("%q is %q, want %q", typed, got, want)
		}
		if got := NormalizeBaseURL(want); got != want {
			t.Errorf("%q changed to %q when read again", want, got)
		}
	}
}

func TestHTTPSAddressFor(t *testing.T) {
	for from, want := range map[string]string{
		"http://notes.example.com":        "https://notes.example.com",
		"http://notes.example.com:80/zen": "https://notes.example.com/zen",
		"HTTP://Notes.Example.com/Zen":    "https://Notes.Example.com/Zen",
		"http://notes.example.com/a:80/x": "https://notes.example.com/a:80/x",
		"https://notes.example.com":       "",
		"http://192.168.1.5:7878":         "",
		"http://notes.example.com:443":    "",
		"not a url":                       "",
		"http://":                         "",
		"/Users/someone/Notes":            "",
	} {
		if got := HTTPSAddressFor(from); got != want {
			t.Errorf("%q moves to %q, want %q", from, got, want)
		}
	}
}

func TestMovedToHTTPS(t *testing.T) {
	base := "http://notes.example.com/zen"
	asked, err := url.Parse(base + "/api/capabilities")
	if err != nil {
		t.Fatal(err)
	}
	for _, location := range []string{
		"https://notes.example.com/zen/api/capabilities",
		"https://notes.example.com:443/login",
		"https://NOTES.example.com/",
	} {
		if got := movedToHTTPS(base, asked, location); got != "https://notes.example.com/zen" {
			t.Errorf("%s: got %q", location, got)
		}
	}
	for _, location := range []string{
		"",
		"/login",
		"//notes.example.com/zen/api/capabilities",
		"https://team.cloudflareaccess.com/login",
		"https://www.notes.example.com/zen",
		"https://notes.example.com:8443/zen/api/capabilities",
		"http://notes.example.com/zen/",
		"https://",
	} {
		if got := movedToHTTPS(base, asked, location); got != "" {
			t.Errorf("%q must not count as a move, got %q", location, got)
		}
	}
}

func TestServerKeyIsOnePerServer(t *testing.T) {
	same := []string{"https://notes.example.com", "http://notes.example.com", "notes.example.com", "HTTP://Notes.Example.com:80/", "https://notes.example.com:443/"}
	for _, address := range same {
		if got := ServerKey(address); got != "https://notes.example.com" {
			t.Errorf("%s: %q", address, got)
		}
	}
	for _, other := range []string{"http://notes.example.com:7878", "https://notes.example.com:8443", "https://notes.example.com/zen", "https://other.example.com"} {
		if ServerKey(other) == ServerKey(same[0]) {
			t.Errorf("%s is another server", other)
		}
	}
	if ServerKey("http://notes.example.com:7878") == ServerKey("https://notes.example.com:7878") {
		t.Error("with a port of their own the two schemes are two servers")
	}
}

func TestNormalizeBaseURLIsQuickOnALongRunOfSlashes(t *testing.T) {
	long := "notes.example.com/" + strings.Repeat("/", 200_000) + "x"
	if got := NormalizeBaseURL(long); got != "https://"+long {
		t.Error("changed the address")
	}
}
