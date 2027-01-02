package config

import (
	"os"
	"strings"
	"testing"
)

func writeTokens(t *testing.T, lines ...string) {
	t.Helper()
	if err := os.WriteFile(CredentialsPath(), []byte("[tokens]\n"+strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTokenSavedUnderTheHTTPAddressIsFoundAtHTTPS(t *testing.T) {
	t.Setenv("ZENNOTES_CONFIG_DIR", t.TempDir())
	writeTokens(t,
		`"http://notes.example.com/zen" = "old"`,
		`"http://eighty.example.com:80" = "eighty"`,
		`"http://ported.example.com:7878" = "ported"`,
		`"https://only.example.com" = "secure"`,
	)
	for address, want := range map[string]string{
		"https://Notes.Example.com/Zen/":   "old",
		"http://notes.example.com/zen":     "old",
		"https://eighty.example.com":       "eighty",
		"https://notes.example.com":        "",
		"https://ported.example.com:7878":  "",
		"https://ported.example.com":       "",
		"https://only.example.com":         "secure",
		"http://only.example.com":          "", // never down to http
		"https://notes.example.com:8443":   "",
		"https://notes.example.com/zen/up": "",
	} {
		if got := LoadToken(address); got != want {
			t.Errorf("%s: token %q, want %q", address, got, want)
		}
	}
	// The address's own token wins, and forgetting a server forgets both.
	if err := SaveToken("https://notes.example.com/zen", "new"); err != nil {
		t.Fatal(err)
	}
	if got := LoadToken("https://notes.example.com/zen"); got != "new" {
		t.Errorf("token %q", got)
	}
	if err := DeleteToken("https://notes.example.com/zen"); err != nil {
		t.Fatal(err)
	}
	if LoadToken("https://notes.example.com/zen")+LoadToken("http://notes.example.com/zen") != "" {
		t.Error("the old token came back")
	}
	if LoadToken("https://only.example.com") != "secure" {
		t.Error("another server's token went too")
	}
}

func TestMoveServerKeepsTheNameAndTheToken(t *testing.T) {
	t.Setenv("ZENNOTES_CONFIG_DIR", t.TempDir())
	ws := Workspaces{Default: "home"}
	ws.AddServer("home", "http://notes.example.com")
	ws.AddServer("lan", "http://192.168.1.5:7878")
	if err := SaveWorkspaces(ws); err != nil {
		t.Fatal(err)
	}
	writeTokens(t, `"http://notes.example.com" = "tok"`, `"http://app.example.com" = "app"`)
	if err := MoveServer("http://notes.example.com", "https://notes.example.com"); err != nil {
		t.Fatal(err)
	}
	ws = LoadWorkspaces()
	if ws.Default != "home" || len(ws.Servers) != 2 || ws.Servers[0] != (ServerWorkspace{Name: "home", URL: "https://notes.example.com"}) || ws.Servers[1].URL != "http://192.168.1.5:7878" {
		t.Errorf("saved %+v", ws)
	}
	tokens := loadCredentials().Tokens
	if tokens["https://notes.example.com"] != "tok" || tokens["http://notes.example.com"] != "tok" {
		t.Error("the token belongs under both addresses: the desktop app may still have the http one")
	}
	// A server only the desktop app knows is the app's to move.
	if err := MoveServer("http://app.example.com", "https://app.example.com"); err != nil {
		t.Fatal(err)
	}
	if _, copied := loadCredentials().Tokens["https://app.example.com"]; copied {
		t.Error("copied a token the desktop app shared")
	}
}

func TestMoveServerLeavesABrokenFileAlone(t *testing.T) {
	t.Setenv("ZENNOTES_CONFIG_DIR", t.TempDir())
	ws := Workspaces{}
	ws.AddServer("home", "http://notes.example.com")
	if err := SaveWorkspaces(ws); err != nil {
		t.Fatal(err)
	}
	broken := "[tokens]\n\"http://notes.example.com\" = \"unterminated\n"
	if err := os.WriteFile(CredentialsPath(), []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = MoveServer("http://notes.example.com", "https://notes.example.com")
	if raw, err := os.ReadFile(CredentialsPath()); err != nil || string(raw) != broken {
		t.Errorf("rewrote the token store: %v", err)
	}
}

func TestHTTPAndHTTPSAreOneSavedServer(t *testing.T) {
	ws := Workspaces{}
	ws.AddServer("home", "http://notes.example.com")
	ws.AddServer("ported", "http://other.example.com:7878")
	for _, selector := range []string{"home", "notes.example.com", "http://notes.example.com/", "https://notes.example.com", "HTTPS://Notes.Example.com:443"} {
		if s := ws.FindServer(selector); s == nil || s.Name != "home" {
			t.Errorf("%s: found %+v", selector, s)
		}
	}
	if s := ws.FindServer("other.example.com:7878"); s == nil || s.Name != "ported" {
		t.Errorf("a server saved by the old rule must still be found by what was typed: %+v", s)
	}
	if s := ws.FindServer("https://other.example.com:7878"); s != nil {
		t.Errorf("https on that port is another server: %+v", s)
	}
	// A spelled-out scheme is kept; a name or a bare host means the saved one.
	home := *ws.FindServer("home")
	for selector, want := range map[string]string{
		"home":                       "http://notes.example.com",
		"notes.example.com":          "http://notes.example.com",
		"http://notes.example.com":   "http://notes.example.com",
		"https://notes.example.com/": "https://notes.example.com",
		"https://other.example.com":  "http://notes.example.com",
	} {
		if got := home.AddressFor(selector); got != want {
			t.Errorf("%s: %q, want %q", selector, got, want)
		}
	}
	if s := (ServerWorkspace{URL: "https://notes.example.com"}); s.AddressFor("http://notes.example.com") != "http://notes.example.com" {
		t.Error("typing http:// must reach http")
	}
	if s := ws.AddServer("", "https://notes.example.com"); s.Name != "home" || s.URL != "https://notes.example.com" || len(ws.Servers) != 2 {
		t.Errorf("connecting at https must update the entry: %+v", ws.Servers)
	}
}

// The desktop app saved an address the way it was typed until it took the
// shared rule.
func TestDesktopProfileWithoutAScheme(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZENNOTES_CONFIG_DIR", dir)
	raw := `{"workspaceMode":"remote","remoteWorkspace":{"baseUrl":"notes.example.com"},"remoteWorkspaceProfiles":[
		{"id":"a","name":"public","baseUrl":"notes.example.com"},{"id":"b","name":"lan","baseUrl":"192.168.1.5:7878"}]}`
	if err := os.WriteFile(dir+"/"+AppConfigFile, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	profiles := RemoteProfiles()
	if len(profiles) != 2 || profiles[0].BaseURL != "https://notes.example.com" || profiles[1].BaseURL != "http://192.168.1.5:7878" {
		t.Errorf("profiles %+v", profiles)
	}
	if active := ActiveWorkspaceFromConfig(); active.BaseURL != "https://notes.example.com" || active.Name != "public" {
		t.Errorf("active %+v", active)
	}
}
