package remote

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/gatewaytest"
)

// The cases mirror apps/desktop/src/main/remote/redirects.test.ts in the
// desktop app (ZenNotes/zennotes#1235).

const (
	redirectHost = "notes.example.com:7878"
	secretValue  = "made-up-secret"
)

var secretHeaders = []Header{{Name: gatewaytest.Header, Value: secretValue}}

// startRedirecting is a gateway that sends what it is asked at redirectHost to
// location, and answers anything under /moved and at any other address.
func startRedirecting(t *testing.T, status int, location func(r *http.Request) string) *gatewaytest.Gateway {
	g := gatewaytest.Start(t)
	g.SendWith(status)
	g.SendTo(func(r *http.Request) string {
		if r.Host != redirectHost || strings.HasPrefix(r.URL.Path, "/moved") {
			return ""
		}
		return location(r)
	})
	return g
}

func secretClient(baseURL, token string, headers []Header) *Client {
	c := NewClient(baseURL, token)
	c.Headers, c.headersErr = headers, nil
	return c
}

// everyRequest is each way this client asks a server.
var everyRequest = []struct {
	name string
	ask  func(ctx context.Context, c *Client) error
}{
	{"read", func(ctx context.Context, c *Client) error { _, err := c.ListNotes(ctx); return err }},
	{"write", func(ctx context.Context, c *Client) error {
		_, err := c.WriteNote(ctx, "a.md", "note body")
		return err
	}},
	{"attachment", func(ctx context.Context, c *Client) error { _, err := c.ReadAsset(ctx, "a.png"); return err }},
	{"upload", func(ctx context.Context, c *Client) error {
		_, err := c.ImportAsset(ctx, "a.md", "a.png", strings.NewReader("file bytes"))
		return err
	}},
	{"change feed", func(ctx context.Context, c *Client) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		events, err := c.WatchChanges(ctx)
		if err != nil {
			return err
		}
		return (<-events).Err
	}},
}

func TestNothingFollowsARedirectToAnotherHostOrPort(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	secrets := []struct {
		name, token string
		headers     []Header
	}{{"token and headers", gatewaytest.Token, secretHeaders}, {"token only", gatewaytest.Token, nil}, {"headers only", "", secretHeaders}}
	for _, status := range []int{301, 302, 303, 307, 308} {
		for target, want := range map[string]string{
			"http://login.example.com":      "sign-in page at login.example.com",
			"http://notes.example.com:7879": "sent the request on to http://notes.example.com:7879. The token",
			"https://notes.example.com":     "sent the request on to https://notes.example.com. The token",
		} {
			t.Run(http.StatusText(status)+" to "+target, func(t *testing.T) {
				g := startRedirecting(t, status, func(*http.Request) string { return target + "/login?state=private" })
				for _, secret := range secrets {
					for _, request := range everyRequest {
						err := request.ask(ctx, secretClient("http://"+redirectHost, secret.token, secret.headers))
						if err == nil || !strings.Contains(err.Error(), want) {
							t.Fatalf("%s, %s: got %v", secret.name, request.name, err)
						}
						// 401 and 403 would read as a rejected token, 0 as a server that is down.
						if StatusOf(err) != status {
							t.Errorf("%s: status %d", request.name, StatusOf(err))
						}
						for _, private := range []string{secretValue, gatewaytest.Token, "state=private"} {
							if strings.Contains(err.Error(), private) {
								t.Errorf("%s: the error names %q", request.name, private)
							}
						}
					}
				}
				asked := g.TakeRequests()
				if len(asked) != len(secrets)*len(everyRequest) {
					t.Errorf("%d requests", len(asked))
				}
				for _, r := range asked {
					if r.Host != redirectHost {
						t.Errorf("%s %s reached %s", r.Method, r.Path, r.Host)
					}
				}
			})
		}
	}
}

func TestARedirectOnTheServerItselfKeepsTheWholeRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, status := range []int{301, 302, 307, 308} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			g := startRedirecting(t, status, func(r *http.Request) string { return "/moved" + r.URL.RequestURI() })
			for _, request := range everyRequest {
				if err := request.ask(ctx, secretClient("http://"+redirectHost, gatewaytest.Token, secretHeaders)); err != nil {
					t.Fatalf("%s: %v", request.name, err)
				}
				wantWholeRequest(t, request.name, g.TakeRequests(), func(r *gatewaytest.Request) { r.Path = "/moved" + r.Path })
			}
		})
	}
}

// wantWholeRequest wants two requests, the second the first again but for what
// moved changes.
func wantWholeRequest(t *testing.T, name string, got []gatewaytest.Request, moved func(*gatewaytest.Request)) {
	t.Helper()
	if len(got) != 2 {
		t.Fatalf("%s: %d requests", name, len(got))
	}
	want := got[0]
	moved(&want)
	if got[1] != want || !want.Token || !want.Header {
		t.Errorf("%s: asked %+v, landed %+v", name, got[0], got[1])
	}
}

// A server that begins to redirect to https after this client asked it where it
// lives: the save under way still has to get there.
func TestMovingUpToHTTPSKeepsTheWholeRequest(t *testing.T) {
	g := gatewaytest.Start(t)
	g.SendWith(http.StatusMovedPermanently)
	g.AnswerHTTP()
	c := secretClient("http://notes.example.com", gatewaytest.Token, secretHeaders)
	if _, err := c.ListNotes(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.TakeRequests()
	g.SendTo(func(r *http.Request) string { return "https://" + r.Host + r.URL.RequestURI() })
	if _, err := c.WriteNote(context.Background(), "a.md", "note body"); err != nil {
		t.Fatal(err)
	}
	wantWholeRequest(t, "write", g.TakeRequests(), func(r *gatewaytest.Request) { r.Side = "https" })
}

// net/http drops a body for good once one hop was a 301 or 302.
func TestTheBodySurvivesSeveralRedirects(t *testing.T) {
	g := gatewaytest.Start(t)
	g.SendTo(func(r *http.Request) string {
		switch r.URL.Path {
		case "/api/notes/write":
			g.SendWith(http.StatusTemporaryRedirect) // for the next one
			return "/one"
		case "/one":
			return "/moved"
		}
		return ""
	})
	g.SendWith(http.StatusMovedPermanently)
	if _, err := secretClient("http://"+redirectHost, gatewaytest.Token, nil).WriteNote(context.Background(), "a.md", "note body"); err != nil {
		t.Fatal(err)
	}
	got := g.TakeRequests()
	if last := got[len(got)-1]; len(got) != 3 || last.Method != http.MethodPost || last.ContentType != "application/json" || last.Body != got[0].Body {
		t.Errorf("landed %+v", last)
	}
}

// The second step is judged by where the first one led.
func TestUpToHTTPSAndBackDownIsNotFollowed(t *testing.T) {
	g := gatewaytest.Start(t)
	g.AnswerHTTP()
	c := secretClient("http://notes.example.com", gatewaytest.Token, secretHeaders)
	if _, err := c.ListNotes(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.Take()
	g.SendTo(func(r *http.Request) string { return "https://" + r.Host + r.URL.RequestURI() })
	g.SendHTTPSTo(func(r *http.Request) string { return "http://" + r.Host + "/down" })
	_, err := c.ListNotes(context.Background())
	if err == nil || !strings.Contains(err.Error(), "server at https://notes.example.com sent the request on to http://notes.example.com. ") {
		t.Errorf("got %v", err)
	}
	if got := strings.Join(g.Take(), ", "); got != "http /api/notes +secrets, https /api/notes +secrets" {
		t.Errorf("the gateway saw %s", got)
	}
}

func TestOnlyTheCaseOfTheHostChanges(t *testing.T) {
	g := gatewaytest.Start(t)
	g.SendTo(func(r *http.Request) string {
		if r.Host == redirectHost {
			return ""
		}
		return "http://" + redirectHost + "/moved" + r.URL.RequestURI()
	})
	if _, err := secretClient("http://Notes.Example.com:7878", gatewaytest.Token, secretHeaders).ListNotes(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantWholeRequest(t, "read", g.TakeRequests(), func(r *gatewaytest.Request) { r.Host, r.Path = redirectHost, "/moved"+r.Path })
}

// What net/http leaves out of the next request depends on the Go version, so
// this hands checkRedirect one without any of it.
func TestAFollowedRedirectPutsTheSecretsBack(t *testing.T) {
	c := secretClient("http://Notes.Example.com:7878", gatewaytest.Token, []Header{{Name: "Cookie", Value: "CF_Authorization=" + secretValue}})
	previous, _ := http.NewRequest(http.MethodGet, c.BaseURL+"/api/notes", nil)
	if err := c.requestHeaders(previous.Header); err != nil {
		t.Fatal(err)
	}
	next, _ := http.NewRequest(http.MethodGet, "http://"+redirectHost+"/moved", nil)
	next.Response = &http.Response{StatusCode: http.StatusFound}
	if err := c.checkRedirect(next, []*http.Request{previous}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Authorization", "Cookie"} {
		if next.Header.Get(name) == "" || next.Header.Get(name) != previous.Header.Get(name) {
			t.Errorf("%s is not on the next request", name)
		}
	}
}

func TestAFailureKeepsItsCauseAndItsOwnPath(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startRedirecting(t, http.StatusFound, func(r *http.Request) string {
		if r.URL.Path == "/private" {
			cancel()
			<-r.Context().Done()
		}
		return "/private"
	})
	c := secretClient("http://"+redirectHost, gatewaytest.Token, secretHeaders)
	if _, err := c.ListNotes(ctx); !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "/private") {
		t.Errorf("after a redirect: %v", err)
	}
	if _, err := c.ListNotes(ctx); !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "/api/notes") {
		t.Errorf("without one: %v", err)
	}
}

func TestRedirectErrorNamesNoPassword(t *testing.T) {
	asked := "http://user:word@notes.example.com/api/watch"
	for _, cause := range []string{`failed to parse Location header "https://h:bad/private"`, "connection refused"} {
		err := redirectError(&url.Error{Op: "Get", URL: "http://user:***@notes.example.com/api/watch", Err: errors.New(cause)}, asked)
		if text := err.Error(); strings.Contains(text, "word") || strings.Contains(text, "private") || !strings.Contains(text, "notes.example.com/api/watch") {
			t.Errorf("%s: %v", cause, err)
		}
	}
}

// net/http names the whole address in the errors it makes itself.
func TestErrorsNameNoPathOfARedirect(t *testing.T) {
	for name, target := range map[string]string{
		"not an address":      "https://login.example.com:bad/private?state=private",
		"closed after a step": "/private?state=private",
		"not for the web":     "mailto:private@example.com?state=private",
	} {
		t.Run(name, func(t *testing.T) {
			startRedirecting(t, http.StatusFound, func(r *http.Request) string {
				if r.URL.Path == "/private" {
					panic(http.ErrAbortHandler)
				}
				return target
			})
			for _, request := range everyRequest {
				err := request.ask(context.Background(), secretClient("http://"+redirectHost, gatewaytest.Token, secretHeaders))
				if err == nil || strings.Contains(err.Error(), "private") {
					t.Errorf("%s: %v", request.name, err)
				}
			}
		})
	}
}

func TestSeeOtherReadsTheAnswerAtTheNewAddress(t *testing.T) {
	g := startRedirecting(t, http.StatusSeeOther, func(*http.Request) string { return "/moved" })
	if _, err := secretClient("http://"+redirectHost, gatewaytest.Token, secretHeaders).WriteNote(context.Background(), "a.md", "note body"); err != nil {
		t.Fatal(err)
	}
	if got := g.TakeRequests()[1]; got != (gatewaytest.Request{Side: "http", Method: http.MethodGet, Host: redirectHost, Path: "/moved", Token: true, Header: true}) {
		t.Errorf("landed %+v", got)
	}
}

func TestARedirectLoopEnds(t *testing.T) {
	g := startRedirecting(t, http.StatusFound, func(r *http.Request) string { return r.URL.RequestURI() })
	_, err := secretClient("http://"+redirectHost, gatewaytest.Token, nil).ListNotes(context.Background())
	if err == nil || !strings.Contains(err.Error(), "keeps redirecting the request") {
		t.Fatalf("got %v", err)
	}
	if got := len(g.Take()); got != maxRedirects+1 {
		t.Errorf("%d requests", got)
	}
}

func TestWithoutSecretsRedirectsAreFollowedAsBefore(t *testing.T) {
	g := startRedirecting(t, http.StatusFound, func(*http.Request) string { return "http://login.example.com/api/capabilities" })
	_, err := secretClient("http://"+redirectHost, "", nil).Capabilities(context.Background())
	if StatusOf(err) != http.StatusForbidden || !strings.Contains(err.Error(), "sign-in page at login.example.com") {
		t.Errorf("got %v", err)
	}
	if got := g.TakeRequests(); len(got) != 2 || got[1].Host != "login.example.com" {
		t.Errorf("the gateway saw %+v", got)
	}
	g.SendTo(func(r *http.Request) string { return r.URL.RequestURI() })
	var refused *RequestError
	if _, err := secretClient("http://"+redirectHost, "", nil).Capabilities(context.Background()); err == nil || errors.As(err, &refused) {
		t.Errorf("loop: %v", err)
	}
	g.TakeRequests()
	g.AnswerHTTP()
	g.SendHTTPSTo(func(r *http.Request) string { return "http://" + r.Host + r.URL.RequestURI() })
	if _, err := secretClient("https://notes.example.com", "", nil).Capabilities(context.Background()); err == nil {
		t.Error("followed a redirect down to http")
	}
	if got := g.Take(); len(got) != 1 {
		t.Errorf("the gateway saw %q", got)
	}
}

func TestMayFollowWithSecrets(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		want     bool
	}{
		{"http://nas:7878/a", "http://nas:7878/b", true},
		{"https://Notes.example.com", "https://notes.example.com:443/x", true},
		{"http://notes.example.com", "https://notes.example.com/x", true},
		{"http://notes.example.com:80", "https://notes.example.com:443/x", true},
		{"http://nas:7878", "https://nas", false},
		{"http://nas", "https://nas:8443", false},
		{"http://nas", "https://nas:80", false},
		{"http://nas:7878", "http://nas:7879", false},
		{"https://nas", "http://nas", false},
		{"https://nas", "ftp://nas", false},
		{"https://notes.example.com", "https://login.example.com", false},
		{"https://notes.example.com", "https://x.notes.example.com", false},
		{"https://notes.example.com", "https://example.com", false},
		{"https://notes.example.com", "https://notes.example.com.evil.test", false},
		{"https://bücher.example", "https://bücher.example/x", true},
		{"https://straße.example", "https://straẞe.example", false},
		{"https://βόλος.example", "https://βόλοσ.example", false},
		{"http://[::1]:7878", "http://[::1]:7878/x", true},
		{"http://[::1]:7878", "http://[::1]:7879", false},
		{"https://notes.example.com", "https://notes.example.com@evil.test", false},
	} {
		from, _ := url.Parse(tc.from)
		to, _ := url.Parse(tc.to)
		if got := mayFollowWithSecrets(from, to); got != tc.want {
			t.Errorf("%s to %s: %v", tc.from, tc.to, got)
		}
	}
}
