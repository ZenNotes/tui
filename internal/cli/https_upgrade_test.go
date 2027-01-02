package cli

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/config"
	"github.com/ZenNotes/tui/internal/gatewaytest"
	"github.com/ZenNotes/tui/internal/mcp"
	"github.com/ZenNotes/tui/internal/remote"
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

func TestUseWithATypedSchemeGoesToThatAddress(t *testing.T) {
	g := gatewaytest.Start(t)
	g.AnswerHTTP() // has https, but does not send http on to it
	isolatedCLI(t)
	ws := config.Workspaces{}
	ws.AddServer("home", "http://notes.example.com")
	if err := config.SaveWorkspaces(ws); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveToken("http://notes.example.com", gatewaytest.Token); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"https://notes.example.com", "http://notes.example.com"} {
		if code, out := runCLI(t, "use", address); code != 0 {
			t.Fatalf("%s: exit %d: %s", address, code, out)
		}
		if ws := config.LoadWorkspaces(); len(ws.Servers) != 1 || ws.Servers[0].URL != address || ws.Servers[0].Name != "home" || ws.Default != "home" {
			t.Errorf("%s: saved %+v", address, ws)
		}
		g.Take()
		runCLI(t, "list")
		if leaked := gatewaytest.Leaked(g.Take()); strings.HasPrefix(address, "https") && leaked != nil {
			t.Errorf("sent over http: %q", leaked)
		}
	}
	if code, out := runCLI(t, "vault", "remove", "home"); code != 0 || config.LoadToken("http://notes.example.com")+config.LoadToken("https://notes.example.com") != "" {
		t.Errorf("exit %d, a token was left behind: %s", code, out)
	}
}

// The desktop app still has the http address, and zn follows the app.
func TestTheMCPHintFixesTheLogin(t *testing.T) {
	g := gatewaytest.Start(t)
	isolatedCLI(t)
	t.Setenv("ZENNOTES_WORKSPACE_SOURCE", "app")
	app := `{"workspaceMode":"remote","remoteWorkspace":{"baseUrl":"http://notes.example.com"}}`
	if err := os.WriteFile(filepath.Join(config.PortableConfigDir(), config.AppConfigFile), []byte(app), 0o600); err != nil {
		t.Fatal(err)
	}
	open := func() backend.Backend {
		target, err := backend.ResolveDefaultTarget("")
		if err != nil {
			t.Fatal(err)
		}
		b, err := backend.New(target, backend.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := open()
	_, err := b.ListNotes(context.Background())
	if remote.StatusOf(err) != 401 {
		t.Fatalf("zn cannot read the app's token: %v", err)
	}
	hint := mcp.DescribeToolError(err, b)
	m := regexp.MustCompile("`zn (connect \\S+ --no-default)`").FindStringSubmatch(hint)
	if m == nil {
		t.Fatalf("no command in %q", hint)
	}
	if code, out := runCLI(t, append(strings.Fields(m[1]), "--token", gatewaytest.Token)...); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if got := open().(*backend.Remote).Client().AuthToken; got != gatewaytest.Token {
		t.Error("zn still has no token for the app's server")
	}
	if leaked := gatewaytest.Leaked(g.Take()); leaked != nil {
		t.Errorf("sent over http: %q", leaked)
	}
}

// A 403 is a gateway or the server's host check, never the token.
func TestARefusedRequestDoesNotBlameTheToken(t *testing.T) {
	gatewaytest.Start(t)
	isolatedCLI(t)
	for host, says := range map[string]string{
		gatewaytest.GuardedHost:  "ZENNOTES_REMOTE_HEADERS",
		gatewaytest.UnlistedHost: "ZENNOTES_ALLOWED_HOSTS",
	} {
		code, out := runCLI(t, "connect", host, "--token", gatewaytest.Token)
		if code == 0 || !strings.Contains(out, says) || strings.Contains(out, "token") {
			t.Errorf("connect %s: exit %d: %s", host, code, out)
		}
		b, err := backend.New(backend.Target{Kind: backend.KindRemote, BaseURL: "https://" + host, AuthToken: gatewaytest.Token}, backend.Options{})
		if err != nil {
			t.Fatal(err)
		}
		_, err = b.ListNotes(context.Background())
		if hint := mcp.DescribeToolError(err, b); !strings.Contains(hint, says) || strings.Contains(hint, "token") {
			t.Errorf("zn mcp, %s: %s", host, hint)
		}
	}
}
