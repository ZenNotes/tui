package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/config"
	"github.com/ZenNotes/tui/internal/gatewaytest"
	"github.com/ZenNotes/tui/internal/vim"
)

const savedServer = "https://notes.example.com"

func newSavedTokenApp(t *testing.T, address, token string) *App {
	t.Helper()
	gatewaytest.Start(t)
	a := newSessionParityApp(t, newSessionParityVault(t, "Alpha.md"))
	t.Setenv("ZENNOTES_REMOTE_TOKEN", "")
	if err := config.SaveToken(address, token); err != nil {
		t.Fatal(err)
	}
	return a
}

func runServerCommand(t *testing.T, a *App, address string) {
	t.Helper()
	for _, cmd := range a.parityCommands() {
		if cmd.names[0] == "server" {
			if err := cmd.run(a, nil, vim.ExCommand{Args: address}); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatal("no :server command")
}

// typeToken answers the open token prompt.
func typeToken(t *testing.T, a *App, token string) {
	t.Helper()
	p, ok := a.overlay.(*prompt)
	if !ok || !p.masked {
		t.Fatalf("no token prompt: overlay %T, message %s", a.overlay, a.message)
	}
	a.overlay = nil
	p.onSubmit(a, token)
}

// A 403 is a gateway or the server's host check, never the token.
func TestARefusedRequestKeepsTheSavedToken(t *testing.T) {
	for host, says := range map[string]string{
		gatewaytest.GuardedHost:  "ZENNOTES_REMOTE_HEADERS",
		gatewaytest.UnlistedHost: "ZENNOTES_ALLOWED_HOSTS",
	} {
		address := "https://" + host
		for name, reach := range map[string]func(*App){
			"switch":  func(a *App) { runServerCommand(t, a, address) },
			"connect": func(a *App) { a.connectServerFlow(address) },
		} {
			t.Run(name+" "+host, func(t *testing.T) {
				a := newSavedTokenApp(t, address, gatewaytest.Token)
				before := a.backend
				reach(a)
				if got := config.LoadToken(address); got != gatewaytest.Token {
					t.Error("the saved token is gone")
				}
				if !a.messageErr || !strings.Contains(a.message, says) || strings.Contains(a.message, "token") {
					t.Errorf("message: %s", a.message)
				}
				if a.overlay != nil || a.backend != before {
					t.Errorf("must stay where it was: overlay %T", a.overlay)
				}
			})
		}
	}
}

func TestConnectAsksAgainWhenTheSavedTokenIsRejected(t *testing.T) {
	a := newSavedTokenApp(t, savedServer, "old-token")
	a.connectServerFlow(savedServer)
	if !strings.Contains(a.message, savedServer+" rejected the saved token") {
		t.Errorf("message: %s", a.message)
	}
	// Until the server takes another one, the saved token stays.
	typeToken(t, a, "  ")
	if got := config.LoadToken(savedServer); got != "old-token" {
		t.Errorf("saved %q after an empty answer", got)
	}
	a.connectServerFlow(savedServer)
	typeToken(t, a, "mistyped")
	if got := config.LoadToken(savedServer); got != "old-token" || a.overlay != nil || !strings.Contains(a.message, "rejected the token") {
		t.Errorf("saved %q after a wrong one, overlay %T, message %s", got, a.overlay, a.message)
	}
	a.connectServerFlow(savedServer)
	typeToken(t, a, gatewaytest.Token)
	if got := config.LoadToken(savedServer); got != gatewaytest.Token || a.opts.Target.BaseURL != savedServer {
		t.Errorf("saved %q, target %q, message %s", got, a.opts.Target.BaseURL, a.message)
	}
}

// The token a server at https is reached with can be the one saved for its
// http address. A new one is not written there, but the old one goes.
func TestANewTokenReplacesTheOneSavedAtHTTP(t *testing.T) {
	a := newSavedTokenApp(t, "http://notes.example.com", "old-token")
	a.connectServerFlow(savedServer)
	typeToken(t, a, gatewaytest.Token)
	if got := config.LoadToken(savedServer); got != gatewaytest.Token {
		t.Errorf("saved %q", got)
	}
	if got := config.LoadToken("http://notes.example.com"); got != "" {
		t.Errorf("http still has %q", got)
	}
}

func TestSwitchingWithARejectedSavedTokenAsksForANewOne(t *testing.T) {
	a := newSavedTokenApp(t, savedServer, "old-token")
	runServerCommand(t, a, savedServer)
	if got := config.LoadToken(savedServer); got != "old-token" || !strings.Contains(a.message, "rejected the saved token") {
		t.Errorf("saved %q, message %s", got, a.message)
	}
	typeToken(t, a, gatewaytest.Token)
	if got := config.LoadToken(savedServer); got != gatewaytest.Token || a.opts.Target.BaseURL != savedServer {
		t.Errorf("saved %q, target %q, message %s", got, a.opts.Target.BaseURL, a.message)
	}
}

// Asking would not help: the variable wins over whatever is saved.
func TestARejectedEnvironmentTokenIsNamed(t *testing.T) {
	for name, reach := range map[string]func(*testing.T, *App){
		"switch":  func(t *testing.T, a *App) { runServerCommand(t, a, savedServer) },
		"connect": func(_ *testing.T, a *App) { a.connectServerFlow(savedServer) },
	} {
		t.Run(name, func(t *testing.T) {
			a := newSavedTokenApp(t, savedServer, gatewaytest.Token)
			t.Setenv("ZENNOTES_REMOTE_TOKEN", "old-token")
			reach(t, a)
			if !a.messageErr || !strings.Contains(a.message, "ZENNOTES_REMOTE_TOKEN") || a.overlay != nil {
				t.Errorf("overlay %T, message %s", a.overlay, a.message)
			}
			if got := config.LoadToken(savedServer); got != gatewaytest.Token {
				t.Errorf("saved %q", got)
			}
		})
	}
}

// The server's token was changed since zn last opened it: it is the open
// server, and nothing loads.
func TestANewTokenReachesTheOpenServer(t *testing.T) {
	a := newSavedTokenApp(t, savedServer, "old-token")
	stale := remoteTarget(savedServer)
	stale.AuthToken = "old-token"
	var err error
	if a.backend, err = backend.New(stale, backend.Options{}); err != nil {
		t.Fatal(err)
	}
	a.opts.Target = stale
	before, _ := json.Marshal(sessionFile{Vaults: map[string]sessionState{a.sessionKey(): {Tabs: []sessionTab{{Path: "Alpha.md"}}}}})
	if err := os.MkdirAll(filepath.Dir(sessionPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath(), before, 0o600); err != nil {
		t.Fatal(err)
	}
	a.idx = nil
	a.Update(a.loadIndexCmd()())
	if a.loadErr == nil {
		t.Fatal("the old token must not load anything")
	}
	runServerCommand(t, a, savedServer)
	typeToken(t, a, gatewaytest.Token)
	if _, err := a.backend.ListNotes(context.Background()); err != nil {
		t.Errorf("still on the old token: %v, message %s", err, a.message)
	}
	if tabs := readSessionFile().Vaults[a.sessionKey()].Tabs; len(tabs) != 1 {
		t.Errorf("the saved tabs are gone: %+v", tabs)
	}
	runServerCommand(t, a, savedServer)
	if !strings.Contains(a.message, "Already on") {
		t.Errorf("message: %s", a.message)
	}
}
