package remote

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

// How the address of a self-hosted server is read. The token and the extra
// headers go out with every request, so plain http is only for an address
// that asks for it or that sits at home.
//
// The rule mirrors packages/shared-domain/src/server-address.ts in the
// desktop app, and its test table is repeated in address_test.go: both apps
// look a token up in credentials.toml by the address this gives.

var schemeRe = regexp.MustCompile(`(?i)^https?://`)

// Endings that only resolve on a network of one's own.
var homeSuffixes = []string{".localhost", ".local", ".lan", ".home", ".internal", ".intranet", ".localdomain", ".home.arpa"}

// A VPN such as Tailscale hands these out.
var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

// A name ending in a number is an IP address written some other way (127.1,
// 0x7f000001), not a name of one's own.
var numericEndRe = regexp.MustCompile(`(?:^|\.)(?:\d+|0x[0-9a-f]*)$`)

// The characters a browser also reads as the dots of a name.
var dots = strings.NewReplacer("\u3002", ".", "\uff0e", ".", "\uff61", ".")

// isHomeHost is true for an address only its own network can reach, where a
// ZenNotes server answers plain http.
func isHomeHost(hostname string) bool {
	host := strings.TrimSuffix(dots.Replace(strings.ToLower(hostname)), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		return !ip.Is4In6() && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || sharedRange.Contains(ip))
	}
	if numericEndRe.MatchString(host) {
		return false
	}
	if !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range homeSuffixes {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

var typedPortRe = regexp.MustCompile(`^[^/?#]*:0*(\d+)(?:[/?#]|$)`)

// schemeFor is the scheme meant by an address typed without one. Ports 80 and
// 443 say it themselves. Any other port says nothing: a public server on
// :7878 may well have only http, and asking for it is then the user's to do.
func schemeFor(address string) string {
	if m := typedPortRe.FindStringSubmatch(address); m != nil {
		switch m[1] {
		case "443":
			return "https"
		case "80":
			return "http"
		}
	}
	u, err := url.Parse("http://" + address)
	if err != nil || isHomeHost(u.Hostname()) {
		return "http"
	}
	return "https"
}

// HasScheme says an address was typed with http:// or https:// in front.
func HasScheme(value string) bool { return schemeRe.MatchString(strings.TrimSpace(value)) }

// NormalizeBaseURL is a typed server address with its scheme and without
// trailing slashes: `localhost:7878` is http, `notes.example.com` is https on
// any port, and a scheme that was typed is kept.
func NormalizeBaseURL(value string) string {
	address := strings.TrimSpace(value)
	if !HasScheme(address) {
		address = schemeFor(address) + "://" + address
	}
	return strings.TrimRight(address, "/")
}

var defaultHTTPPortRe = regexp.MustCompile(`^(https://[^/?#]*):80([/?#]|$)`)

// HTTPSAddressFor is the https address a plain http one may move up to, or ""
// when it may not: it is https already, or has a port of its own, and another
// port can be another program.
func HTTPSAddressFor(baseURL string) string {
	trimmed := strings.TrimSpace(baseURL)
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme != "http" || u.Hostname() == "" || (u.Port() != "" && u.Port() != "80") {
		return ""
	}
	// The rest as it was written: what is kept by address is looked up with it.
	return NormalizeBaseURL(defaultHTTPPortRe.ReplaceAllString("https"+trimmed[len("http"):], "$1$2"))
}

var spelledOutPortRe = regexp.MustCompile(`^(https://[^/?#]*):443([/?#]|$)`)

// ServerKey is an address to compare servers by. An http address and its
// https twin are one server, which may have moved from one to the other.
func ServerKey(baseURL string) string {
	address := NormalizeBaseURL(baseURL)
	if secure := HTTPSAddressFor(address); secure != "" {
		address = secure
	}
	return spelledOutPortRe.ReplaceAllString(strings.ToLower(address), "$1$2")
}

// movedToHTTPS is where a server answers from now on, when asked (a request to
// baseURL) was redirected to location: its https address, or "" for a redirect
// that is not the same host moving up to https.
func movedToHTTPS(baseURL string, asked *url.URL, location string) string {
	target, err := asked.Parse(location)
	if err != nil || target.Scheme != "https" || (target.Port() != "" && target.Port() != "443") || !strings.EqualFold(target.Hostname(), asked.Hostname()) {
		return ""
	}
	return HTTPSAddressFor(baseURL)
}

// SecureServerAddress is the address to connect to for a saved or typed one. A
// server behind a proxy that sends http on to https would be asked over http
// every time, token and extra headers in the clear, so it is asked once
// without them, and answers with where it lives.
func SecureServerAddress(ctx context.Context, baseURL string) (string, error) {
	base := NormalizeBaseURL(baseURL)
	if HTTPSAddressFor(base) == "" {
		return base, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/capabilities", nil)
	if err != nil {
		return "", err
	}
	req.URL.User = nil // would go out as an Authorization header
	client := &http.Client{Timeout: requestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", newConnectionError(base, err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if moved := movedToHTTPS(base, req.URL, resp.Header.Get("Location")); moved != "" {
			return moved, nil
		}
	}
	return base, nil
}

// checkRedirect follows redirects as net/http does, except one from https down
// to http: it would carry the token along, in the clear.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if last := via[len(via)-1].URL; req.URL.Scheme == "http" && (last.Scheme == "https" || last.Scheme == "wss") {
		return errDowngrade
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}

var errDowngrade = errors.New("it sent the request on from https to plain http, which would expose the token")
