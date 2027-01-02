package backend

import (
	"context"
	"reflect"
	"testing"

	"github.com/ZenNotes/tui/internal/config"
	"github.com/ZenNotes/tui/internal/gatewaytest"
)

func saveServer(t *testing.T, url string) {
	t.Helper()
	t.Setenv("ZENNOTES_CONFIG_DIR", t.TempDir())
	for _, key := range []string{"ZENNOTES_VAULT", "ZENNOTES_SERVER", RemoteTokenEnv, "ZENNOTES_WORKSPACE_SOURCE"} {
		t.Setenv(key, "")
	}
	ws := config.Workspaces{Default: "home"}
	ws.AddServer("home", url)
	if err := config.SaveWorkspaces(ws); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveToken(url, gatewaytest.Token); err != nil {
		t.Fatal(err)
	}
}

func TestSavedServerMovesToHTTPSOnceItAnswered(t *testing.T) {
	g := gatewaytest.Start(t)
	saveServer(t, "http://notes.example.com")
	target, err := ResolveDefaultTarget("")
	if err != nil {
		t.Fatal(err)
	}
	g.CloseHTTPS()
	if _, err := Served(context.Background(), target); err == nil {
		t.Fatal("https was closed")
	}
	if got := config.LoadWorkspaces().Servers[0].URL; got != "http://notes.example.com" {
		t.Errorf("saved %s, which never answered", got)
	}
	if leaked := gatewaytest.Leaked(g.Take()); leaked != nil {
		t.Errorf("sent over http: %q", leaked)
	}
}

func TestBackendUsesAndSavesTheHTTPSAddress(t *testing.T) {
	g := gatewaytest.Start(t)
	saveServer(t, "http://notes.example.com")
	target, err := ResolveDefaultTarget("")
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(target, Options{})
	if err != nil {
		t.Fatal(err)
	}
	d, err := b.Describe(context.Background())
	if err != nil || d.BaseURL != "https://notes.example.com" || b.Label() != "home (https://notes.example.com)" {
		t.Errorf("%+v %q %v", d, b.Label(), err)
	}
	next, err := ResolveDefaultTarget("")
	if err != nil || next.BaseURL != "https://notes.example.com" || next.AuthToken != gatewaytest.Token || !SameVault(target, next) {
		t.Errorf("next time: %q, token found %v, same vault %v, %v", next.BaseURL, next.AuthToken != "", SameVault(target, next), err)
	}
	if _, err := Served(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	want := []string{"http /api/capabilities", "https /api/vault +secrets", "https /api/vault/settings +secrets", "https /api/vault +secrets"}
	if got := g.Take(); !reflect.DeepEqual(got, want) {
		t.Errorf("the gateway saw %q, want %q", got, want)
	}
}

func TestServerSelectorKeepsATypedScheme(t *testing.T) {
	saveServer(t, "http://notes.example.com")
	for selector, want := range map[string]string{
		"home":                          "http://notes.example.com",
		"https://notes.example.com":     "https://notes.example.com",
		"http://notes.example.com":      "http://notes.example.com",
		"other.example.com:7878":        "https://other.example.com:7878",
		"192.168.1.5:7878":              "http://192.168.1.5:7878",
		"http://other.example.com:7878": "http://other.example.com:7878",
	} {
		target, err := ResolveServerTarget(selector, "")
		if err != nil || target.BaseURL != want {
			t.Errorf("%s: %q %v, want %q", selector, target.BaseURL, err, want)
		}
	}
}

func TestRememberingAnHTTPTargetDoesNotUndoHTTPS(t *testing.T) {
	saveServer(t, "https://notes.example.com")
	if err := RememberTarget(Target{Kind: KindRemote, Name: "home", BaseURL: "http://notes.example.com"}); err != nil {
		t.Fatal(err)
	}
	if ws := config.LoadWorkspaces(); len(ws.Servers) != 1 || ws.Servers[0].URL != "https://notes.example.com" || ws.Default != "home" {
		t.Errorf("saved %+v", ws)
	}
}
