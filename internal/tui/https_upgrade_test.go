package tui

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/config"
	"github.com/ZenNotes/tui/internal/gatewaytest"
)

func remoteTarget(url string) backend.Target {
	return backend.Target{Kind: backend.KindRemote, BaseURL: url, AuthToken: gatewaytest.Token}
}

func TestSwitchingToARedirectingServerLandsOnHTTPS(t *testing.T) {
	g := gatewaytest.Start(t)
	a := newSessionParityApp(t, newSessionParityVault(t, "Alpha.md"))
	t.Setenv("ZENNOTES_REMOTE_TOKEN", gatewaytest.Token)
	a.connectServerFlow("http://notes.example.com")
	if a.opts.Target.BaseURL != "https://notes.example.com" {
		t.Fatalf("target %q, message %s", a.opts.Target.BaseURL, a.message)
	}
	if ws := config.LoadWorkspaces(); len(ws.Servers) != 1 || ws.Servers[0].URL != "https://notes.example.com" || ws.Default != ws.Servers[0].Name {
		t.Errorf("saved %+v", ws)
	}
	if _, err := a.backend.ListNotes(context.Background()); err != nil {
		t.Error(err)
	}
	if leaked := gatewaytest.Leaked(g.Take()); leaked != nil {
		t.Errorf("sent over http: %q", leaked)
	}
	for _, same := range []string{"http://notes.example.com", "https://notes.example.com/"} {
		if !a.sameTarget(remoteTarget(same)) {
			t.Errorf("%s is the open server", same)
		}
	}
	// Open over http, its https address is somewhere to go.
	a.opts.Target = remoteTarget("http://plain.example.com")
	a.backend, _ = backend.New(a.opts.Target, backend.Options{})
	if a.sameTarget(remoteTarget("https://plain.example.com")) {
		t.Error("switching from http to https must not say it is open already")
	}
}

func TestSchemelessAddressInTheConnectFlow(t *testing.T) {
	g := gatewaytest.Start(t)
	a := newSessionParityApp(t, newSessionParityVault(t, "Alpha.md"))
	t.Setenv("ZENNOTES_REMOTE_TOKEN", gatewaytest.Token)
	a.connectServerFlow("notes.example.com")
	if a.opts.Target.BaseURL != "https://notes.example.com" {
		t.Fatalf("target %q, message %s", a.opts.Target.BaseURL, a.message)
	}
	for _, seen := range g.Take() {
		if seen[:5] == "http " {
			t.Errorf("reached http: %s", seen)
		}
	}
}

func TestVersionReportSendsNoTokenOverHTTP(t *testing.T) {
	g := gatewaytest.Start(t)
	if got := connectedServerVersion(context.Background(), "http://notes.example.com", gatewaytest.Token); got != "9.9.9" {
		t.Errorf("version %q", got)
	}
	if leaked := gatewaytest.Leaked(g.Take()); leaked != nil {
		t.Errorf("sent over http: %q", leaked)
	}
}

func TestOpenTabsFollowAServerToHTTPS(t *testing.T) {
	a, _ := newRemoteRefreshApp(t)
	a.opts.Target.BaseURL = "http://notes.example.com"
	a.saveSession()
	b := newSessionParityApp(t, a.backend.Root())
	b.opts.Target = remoteTarget("https://notes.example.com")
	b.restoreSession()
	if tab := b.activeTab(); tab == nil || tab.path != "Alpha.md" {
		t.Errorf("the open note was not restored: %+v", tab)
	}
}

func TestGoingBackToHTTPWhenHTTPSIsGone(t *testing.T) {
	g := gatewaytest.Start(t)
	a := newSessionParityApp(t, newSessionParityVault(t, "Alpha.md"))
	t.Setenv("ZENNOTES_REMOTE_TOKEN", gatewaytest.Token)
	a.connectServerFlow("http://notes.example.com")
	open := a.backend
	a.switchTarget(remoteTarget("http://notes.example.com"))
	if a.backend != open || !strings.Contains(a.message, "Already on") {
		t.Errorf("the server answers at https, where it is open: %s", a.message)
	}
	g.CloseHTTPS()
	g.AnswerHTTP()
	for _, reach := range []func(){
		func() { a.connectServerFlow("http://notes.example.com") },
		func() { a.switchTarget(remoteTarget("http://notes.example.com")) },
	} {
		a.opts.Target, a.backend = remoteTarget("https://notes.example.com"), open
		reach()
		if got := a.serverAddress(); got != "http://notes.example.com" {
			t.Errorf("still on %s: %s", got, a.message)
		}
		if _, err := a.backend.ListNotes(context.Background()); err != nil {
			t.Error(err)
		}
	}
}

func TestVersionReportFollowsNoRedirect(t *testing.T) {
	g := gatewaytest.Start(t)
	g.SendTo(func(r *http.Request) string {
		if r.Host == "notes.example.com:7878" {
			return "http://login.example.com/api/version"
		}
		return ""
	})
	if got := connectedServerVersion(context.Background(), "http://notes.example.com:7878", gatewaytest.Token); got != "unavailable (HTTP 302)" {
		t.Errorf("got %q", got)
	}
	if got := g.Take(); len(got) != 1 {
		t.Errorf("the gateway saw %q", got)
	}
}
