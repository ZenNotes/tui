package cli

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/config"
	"github.com/ZenNotes/tui/internal/gatewaytest"
)

func runCLI(t *testing.T, argv ...string) (int, string) {
	t.Helper()
	code := 0
	out := captureOutput(t, func() { code = Main(argv) })
	return code, out
}

func TestConnectSavesTheHTTPSAddress(t *testing.T) {
	for _, tc := range []struct {
		typed string
		seen  []string
	}{
		{"notes.example.com", []string{"https /api/vault +secrets"}},
		{"http://notes.example.com", []string{"http /api/capabilities", "https /api/vault +secrets"}},
	} {
		t.Run(tc.typed, func(t *testing.T) {
			g := gatewaytest.Start(t)
			isolatedCLI(t)
			if code, out := runCLI(t, "connect", tc.typed, "--token", gatewaytest.Token); code != 0 || !strings.Contains(out, "https://notes.example.com") {
				t.Fatalf("exit %d: %s", code, out)
			}
			if got := g.Take(); !reflect.DeepEqual(got, tc.seen) {
				t.Errorf("the gateway saw %q, want %q", got, tc.seen)
			}
			if ws := config.LoadWorkspaces(); len(ws.Servers) != 1 || ws.Servers[0].URL != "https://notes.example.com" {
				t.Errorf("saved %+v", ws)
			}
			if code, out := runCLI(t, "list"); code != 0 {
				t.Errorf("list: %s", out)
			}
			if leaked := gatewaytest.Leaked(g.Take()); leaked != nil {
				t.Errorf("sent over http: %q", leaked)
			}
			// An older desktop app looks the token up by the address it was given.
			if strings.HasPrefix(tc.typed, "http://") && config.LoadToken(tc.typed) != gatewaytest.Token {
				t.Error("no token under the typed address")
			}
			if code, out := runCLI(t, "disconnect", "notes.example.com"); code != 0 {
				t.Errorf("disconnect: %s", out)
			}
			if config.LoadToken("http://notes.example.com")+config.LoadToken("https://notes.example.com") != "" {
				t.Error("disconnect left a token behind")
			}
		})
	}
}

func TestConnectToAPublicServerWithOnlyHTTPSaysWhatToType(t *testing.T) {
	g := gatewaytest.Start(t)
	g.AnswerHTTP()
	g.PlainHTTPS()
	isolatedCLI(t)
	code, out := runCLI(t, "connect", "notes.example.com", "--token", gatewaytest.Token)
	if code == 0 || !strings.Contains(out, "enter the address with http:// in front") {
		t.Errorf("exit %d: %s", code, out)
	}
	if leaked := gatewaytest.Leaked(g.Take()); leaked != nil {
		t.Errorf("sent over http: %q", leaked)
	}
	if code, out := runCLI(t, "connect", "http://notes.example.com", "--token", gatewaytest.Token); code != 0 {
		t.Errorf("a typed http:// must connect: %s", out)
	}
}

func TestDisconnectKeepsATokenAnotherEntryUses(t *testing.T) {
	isolatedCLI(t)
	// Both were saved before the two addresses counted as one server.
	ws := config.Workspaces{Servers: []config.ServerWorkspace{{Name: "a", URL: "https://notes.example.com"}, {Name: "b", URL: "http://notes.example.com"}}}
	if err := config.SaveWorkspaces(ws); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveToken("http://notes.example.com", "tok"); err != nil {
		t.Fatal(err)
	}
	if code, out := runCLI(t, "disconnect", "a"); code != 0 || config.LoadToken("http://notes.example.com") != "tok" {
		t.Errorf("exit %d, token lost: %s", code, out)
	}
	if code, out := runCLI(t, "disconnect", "b"); code != 0 || config.LoadToken("http://notes.example.com") != "" {
		t.Errorf("exit %d, token kept: %s", code, out)
	}
}
