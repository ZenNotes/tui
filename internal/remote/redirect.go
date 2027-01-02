package remote

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Left to itself, net/http follows a redirect to any address. It drops
// Authorization for an unrelated host, but not for another port, and passes
// every other header on, so a gateway's secrets went to whoever the
// redirect named, and on a 307 the note too. The rule here mirrors
// mayFollowWithHeaders in packages/shared-domain/src/remote-gateway.ts in the
// desktop app.

// maxRedirects: a server that needs more than a few is looping.
const maxRedirects = 5

// checkRedirect is the http.Client.CheckRedirect of every request that may
// carry the token or the extra headers, the change feed's handshake included.
// It looks at the next address before anything is sent there. A client with
// neither follows any redirect but one down to http (address.go).
func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if c.AuthToken == "" && len(c.Headers) == 0 {
		return checkRedirect(req, via)
	}
	previous, status := via[len(via)-1], req.Response.StatusCode
	// The redirect's own status, not 403: callers take that for a rejected
	// token, and the TUI forgets a token the server rejected.
	if !mayFollowWithSecrets(previous.URL, req.URL) {
		return &RequestError{Status: status, Message: redirectRefusedMessage(originOf(previous.URL), req.URL)}
	}
	if len(via) > maxRedirects {
		return &RequestError{Status: status, Message: redirectLoopMessage(originOf(previous.URL))}
	}
	// Before Go 1.27, net/http drops the token and some of the headers (Cookie)
	// when only the host's case changed.
	if token := previous.Header.Get("Authorization"); token != "" {
		req.Header.Set("Authorization", token)
	}
	ApplyHeaders(req.Header, c.Headers)
	// 303 means "read the answer over there". The others keep the request
	// whole, where net/http turns a 301 or 302 into a GET: a server moving
	// http to https still has to get the saved note.
	if status == http.StatusSeeOther || previous.GetBody == nil {
		return nil
	}
	body, err := previous.GetBody()
	if err != nil {
		return err
	}
	req.Method, req.Body, req.GetBody, req.ContentLength = previous.Method, body, previous.GetBody, previous.ContentLength
	req.Header.Set("Content-Type", previous.Header.Get("Content-Type"))
	return nil
}

// mayFollowWithSecrets is whether a request carrying the token or the extra
// headers may follow a redirect: to the same origin, or to the same host
// moving up from http to https on their own ports. Another port can be another
// program.
func mayFollowWithSecrets(from, to *url.URL) bool {
	if !sameHost(from.Hostname(), to.Hostname()) {
		return false
	}
	if from.Scheme == to.Scheme {
		return portOf(from) == portOf(to)
	}
	return from.Scheme == "http" && to.Scheme == "https" && portOf(from) == "80" && portOf(to) == "443"
}

// sameHost ignores case in ASCII only: beyond it, names that differ in case can
// be two domains (straße and straẞe).
func sameHost(a, b string) bool {
	beyondASCII := func(r rune) bool { return r > 0x7f }
	return a == b || (strings.EqualFold(a, b) && !strings.ContainsFunc(a+b, beyondASCII))
}

func portOf(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	return map[string]string{"http": "80", "https": "443"}[u.Scheme]
}

// redirectRefusedMessage is what to say when mayFollowWithSecrets stopped a
// redirect.
func redirectRefusedMessage(baseURL string, to *url.URL) string {
	if msg := gatewayRedirectMessage(baseURL, to); msg != "" && to.Host != "" {
		return msg
	}
	return fmt.Sprintf("The ZenNotes server at %s sent the request on to %s. The token and the extra headers only go to the server they were saved for, so nothing was sent there. If the server moved, change the server URL of this remote.", baseURL, originOf(to))
}

func redirectLoopMessage(baseURL string) string {
	return fmt.Sprintf("The ZenNotes server at %s keeps redirecting the request.", baseURL)
}

// originOf is as much of an address as a message may name: the rest of a
// redirect's target can hold a secret.
func originOf(u *url.URL) string {
	if u.Host == "" {
		return u.Scheme + ":"
	}
	return u.Scheme + "://" + u.Host
}

// redirectError is the error of a request that was sent to asked, fit to show:
// the refusal of checkRedirect itself, and otherwise without the path and query
// of an address a redirect named, which net/http puts in its own errors.
func redirectError(err error, asked string) error {
	var refused *RequestError
	if errors.As(err, &refused) {
		return refused
	}
	var failed *url.Error
	if !errors.As(err, &failed) {
		return err
	}
	asked = withoutUser(asked)
	// net/http has no error value for this one, and quotes the address.
	if strings.HasPrefix(failed.Err.Error(), "failed to parse Location header") {
		return &url.Error{Op: failed.Op, URL: asked, Err: errors.New("it sent the request on to an address that is not valid")}
	}
	if withoutUser(failed.URL) == asked {
		return err
	}
	target := "a redirect"
	if u, err := url.Parse(failed.URL); err == nil && u.Host != "" {
		target = originOf(u)
	}
	return &url.Error{Op: failed.Op, URL: target, Err: failed.Err}
}

// withoutUser is an address without the user and password it may hold, which
// net/http writes its own way.
func withoutUser(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.User == nil {
		return address
	}
	u.User = nil
	return u.String()
}
