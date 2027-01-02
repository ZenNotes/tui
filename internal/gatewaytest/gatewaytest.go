// Package gatewaytest stands in for a server behind a proxy or an access
// gateway, for tests: every request to *.example.com goes to it, ports 80 and
// 443 included, and it notes what reached which side and whether the token or
// an extra header was on it.
package gatewaytest

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/coder/websocket"
)

// Token is the one the server behind the gateway takes.
const Token = "gateway-test-token"

// Header is an extra header the gateway looks for.
const Header = "CF-Access-Client-Id"

// Hosts that answer 403 whatever the token: the gateway in front of GuardedHost
// turns away a request without Header, and the server at UnlistedHost does not
// answer to that name.
const (
	GuardedHost  = "guarded.example.com"
	UnlistedHost = "unlisted.example.com"
)

// Gateway sends http on to https unless told otherwise.
type Gateway struct {
	mu sync.Mutex
	// Where a request to either side is sent on to, "" to answer it there.
	location, secureLocation func(r *http.Request) string
	status                   int
	httpsTo                  string
	seen                     []Request

	plain, secure *httptest.Server
}

// Request is one that reached the gateway.
type Request struct {
	Side, Method, Host, Path, ContentType, Body string
	// Whether it carried the token and the extra header.
	Token, Header bool
}

// Start points the process's default transport at a new gateway until the
// test ends.
func Start(t testing.TB) *Gateway {
	t.Helper()
	g := &Gateway{status: http.StatusFound, secureLocation: func(*http.Request) string { return "" }}
	g.SendTo(func(r *http.Request) string { return "https://" + r.Host + r.URL.RequestURI() })
	g.plain = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.note("http", r)
		g.mu.Lock()
		location, status := g.location, g.status
		g.mu.Unlock()
		answer(w, r, location(r), status)
	}))
	g.secure = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.note("https", r)
		g.mu.Lock()
		location, status := g.secureLocation, g.status
		g.mu.Unlock()
		answer(w, r, location(r), status)
	}))
	g.httpsTo = g.secure.Listener.Addr().String()
	trusted := g.secure.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	var dialer net.Dialer
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: trusted},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, _ := net.SplitHostPort(address)
			if strings.HasSuffix(strings.ToLower(host), ".example.com") {
				switch port {
				case "443":
					g.mu.Lock()
					address = g.httpsTo
					g.mu.Unlock()
					if address == "" {
						return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
					}
				default:
					address = g.plain.Listener.Addr().String()
				}
			}
			return dialer.DialContext(ctx, network, address)
		},
	}
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() {
		http.DefaultTransport = previous
		transport.CloseIdleConnections()
		g.plain.Close()
		g.secure.Close()
	})
	return g
}

// SendTo changes where http requests are sent.
func (g *Gateway) SendTo(location func(r *http.Request) string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.location = location
}

// SendHTTPSTo changes where https requests are sent.
func (g *Gateway) SendHTTPSTo(location func(r *http.Request) string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.secureLocation = location
}

// SendWith changes the status a request is sent on with, 302 at first.
func (g *Gateway) SendWith(status int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.status = status
}

// AnswerHTTP stops redirecting: http answers like the server itself.
func (g *Gateway) AnswerHTTP() { g.SendTo(func(*http.Request) string { return "" }) }

// CloseHTTPS refuses connections to port 443.
func (g *Gateway) CloseHTTPS() { g.setHTTPS("") }

// PlainHTTPS has port 443 answer in plain http.
func (g *Gateway) PlainHTTPS() { g.setHTTPS(g.plain.Listener.Addr().String()) }

func (g *Gateway) setHTTPS(address string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.httpsTo = address
}

// HangHTTP takes http requests and never answers them, until the test ends.
func (g *Gateway) HangHTTP(t testing.TB) {
	released := make(chan struct{})
	t.Cleanup(func() { close(released) })
	g.SendTo(func(r *http.Request) string {
		select {
		case <-released:
		case <-r.Context().Done():
		}
		return ""
	})
}

// HoldHTTP leaves http requests unanswered until the returned function breaks
// their connections off.
func (g *Gateway) HoldHTTP() (breakOff func()) {
	broken := make(chan struct{})
	g.SendTo(func(*http.Request) string {
		<-broken
		panic(http.ErrAbortHandler)
	})
	return func() { close(broken) }
}

// Take is what reached the gateway since the last call, as
// "http /api/vault" with " +secrets" when a token or extra header was sent.
func (g *Gateway) Take() []string {
	var out []string
	for _, r := range g.TakeRequests() {
		entry := r.Side + " " + r.Path
		if r.Token || r.Header {
			entry += " +secrets"
		}
		out = append(out, entry)
	}
	return out
}

// TakeRequests is Take with everything that is noted about each request.
func (g *Gateway) TakeRequests() []Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	seen := g.seen
	g.seen = nil
	return seen
}

// Leaked lists what carried a secret over http.
func Leaked(seen []string) []string {
	var out []string
	for _, s := range seen {
		if strings.HasPrefix(s, "http ") && strings.HasSuffix(s, "+secrets") {
			out = append(out, s)
		}
	}
	return out
}

func (g *Gateway) note(side string, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seen = append(g.seen, Request{
		Side: side, Method: r.Method, Host: r.Host, Path: r.URL.Path, ContentType: r.Header.Get("Content-Type"), Body: string(body),
		Token: r.Header.Get("Authorization") != "", Header: r.Header.Get(Header) != "",
	})
}

func answer(w http.ResponseWriter, r *http.Request, location string, status int) {
	if location != "" {
		w.Header().Set("Location", location)
		w.WriteHeader(status)
		return
	}
	path := r.URL.Path[strings.LastIndex(r.URL.Path, "/api/")+1:]
	switch {
	case r.Host == GuardedHost && r.Header.Get(Header) == "":
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("<html>Forbidden</html>"))
		return
	case r.Host == UnlistedHost:
		http.Error(w, "this server does not answer to that host name; add it to ZENNOTES_ALLOWED_HOSTS", http.StatusForbidden)
		return
	}
	if path != "api/capabilities" && r.Header.Get("Authorization") != "Bearer "+Token {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if path == "api/watch" {
		if conn, err := websocket.Accept(w, r, nil); err == nil {
			_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"kind":"change","path":"A.md"}`))
			_, _, _ = conn.Read(r.Context())
			_ = conn.CloseNow()
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	body := `{}`
	switch path {
	case "api/vault":
		body = `{"root":"/srv/notes","name":"notes"}`
	case "api/notes", "api/folders":
		body = `[]`
	case "api/version":
		body = `{"version":"9.9.9"}`
	}
	_, _ = w.Write([]byte(body))
}
