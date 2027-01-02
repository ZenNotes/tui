// Package remote talks to a self-hosted ZenNotes server over its HTTP API,
// the same routes the desktop and web clients use.
package remote

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ZenNotes/tui/internal/vault"
)

// requestTimeout covers one request, its body included.
const requestTimeout = 60 * time.Second

// RequestError is a non-2xx answer, with the status attached so a 404
// (absent file) can be told from a real failure.
type RequestError struct {
	Status  int
	Message string
}

func (e *RequestError) Error() string { return e.Message }

// StatusOf is the HTTP status behind an error, or 0 when it carries none.
func StatusOf(err error) int {
	var re *RequestError
	if errors.As(err, &re) {
		return re.Status
	}
	return 0
}

// ConnectionErrorMessage phrases a transport-level failure. On macOS a
// server on the local network needs the Local Network permission, and
// without it the attempt looks exactly like a server that is down.
func ConnectionErrorMessage(baseURL string, err error) string {
	// A client's own error is phrased already.
	var said *connectionError
	if errors.As(err, &said) {
		return said.message
	}
	// What the answer of a server that only has http looks like over https.
	// Trying http here would send the token with it, so that is the user's call.
	var record tls.RecordHeaderError
	if errors.Is(err, http.ErrSchemeMismatch) || errors.As(err, &record) {
		return fmt.Sprintf("Could not connect to the ZenNotes server at %s: it does not speak https there. %s", baseURL, typeHTTPHint)
	}
	detail := ""
	if err != nil && err.Error() != "" {
		detail = " Could not reach the server: " + err.Error() + "."
	}
	hint := ""
	if strings.HasPrefix(strings.ToLower(baseURL), "https://") && nothingListens(err) {
		hint = " " + typeHTTPHint
	}
	if runtime.GOOS == "darwin" {
		hint += " If the server is on your local network, check that ZenNotes is allowed under System Settings → Privacy & Security → Local Network."
	}
	return fmt.Sprintf("Could not connect to the ZenNotes server at %s. Make sure the server is running and the URL is correct.%s%s", baseURL, detail, hint)
}

// nothingListens is true when the port was closed or never answered, unlike a
// certificate that does not check out, where http would be the wrong advice.
func nothingListens(err error) bool {
	const windowsRefused = syscall.Errno(10061) // WSAECONNREFUSED
	var timeout net.Error
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, windowsRefused) || (errors.As(err, &timeout) && timeout.Timeout())
}

const typeHTTPHint = "If it only has http, enter the address with http:// in front."

// connectionError is a transport-level failure phrased for the user.
type connectionError struct {
	message string
	cause   error
}

func (e *connectionError) Error() string { return e.message }
func (e *connectionError) Unwrap() error { return e.cause }

func newConnectionError(baseURL string, err error) error {
	return &connectionError{message: ConnectionErrorMessage(baseURL, err), cause: err}
}

func requestErrorMessage(baseURL, path string, status int, statusText, contentType, text string) string {
	if status == 401 {
		return fmt.Sprintf("The ZenNotes server rejected the connection. Check the auth token for %s and try again.", baseURL)
	}
	// The ZenNotes server answers in plain text. An HTML 403 came from
	// something in front of it, most often an access gateway turning away a
	// request without its headers; its page would only be noise here.
	if status == http.StatusForbidden && strings.Contains(strings.ToLower(contentType), "text/html") {
		return GatewayRefusedMessage(baseURL)
	}
	msg := fmt.Sprintf("Remote server request failed (%d %s) for %s", status, statusText, path)
	if text != "" {
		msg += ": " + text
	}
	return msg
}

// Client is a fetch-only client for one server.
type Client struct {
	BaseURL   string
	AuthToken string
	// Headers go with every request and the change feed's handshake, for an
	// access gateway in front of the server (see headers.go).
	Headers    []Header
	headersErr error
	http       *http.Client
	// OnMoved is told once that a server asked at its http address has answered
	// at its https one, for whoever keeps the address. Set it before the first
	// request.
	OnMoved func(from, to string)

	// inProcess: requests never leave the process, so there is nothing to ask.
	inProcess bool
	// mu is only held to read or change the fields below, never for the network.
	mu sync.Mutex
	// asking is the question the server is being asked right now, if any.
	asking *addressQuestion
	// address is where requests go, empty until the first one; answered is set
	// once a moved server has answered there.
	address  string
	answered bool
}

// NewClient binds a client to a server and an optional token. It sends the
// extra headers from ZENNOTES_REMOTE_HEADERS; a value that does not parse
// fails every request with the reason, before anything is sent.
func NewClient(baseURL, authToken string) *Client {
	headers, err := EnvHeaders()
	c := &Client{
		BaseURL:    NormalizeBaseURL(baseURL),
		AuthToken:  authToken,
		Headers:    headers,
		headersErr: err,
	}
	c.http = &http.Client{Timeout: requestTimeout, CheckRedirect: c.checkRedirect}
	return c
}

// Address is where the server answers: BaseURL, or its https address once the
// server has sent the client there.
func (c *Client) Address() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.address != "" {
		return c.address
	}
	return c.BaseURL
}

// addressQuestion is one "where do you live" to the server. Everyone who needs
// the answer waits for the same one.
type addressQuestion struct {
	done    chan struct{} // closed once address and err are set
	address string
	err     error
}

// resolveAddress is where a request may go with the token and the headers on
// it. Every request starts here. The first one to an http address asks the
// server whether it lives at https (SecureServerAddress); a question that got
// no answer is asked again by the next request.
func (c *Client) resolveAddress(ctx context.Context) (string, error) {
	if c.headersErr != nil {
		return "", c.headersErr
	}
	if c.inProcess {
		return c.BaseURL, nil
	}
	c.mu.Lock()
	if c.address == "" && HTTPSAddressFor(c.BaseURL) == "" {
		c.address = c.BaseURL // nothing to ask
	}
	if known := c.address; known != "" {
		c.mu.Unlock()
		return known, nil
	}
	q := c.asking
	if q == nil {
		q = &addressQuestion{done: make(chan struct{})}
		c.asking = q
		go c.ask(q)
	}
	c.mu.Unlock()
	select {
	case <-q.done:
		return q.address, q.err
	case <-ctx.Done():
		return "", newConnectionError(c.BaseURL, ctx.Err())
	}
}

// ask belongs to no single caller, so one that gives up does not end it for
// the others. SecureServerAddress has a time limit of its own.
func (c *Client) ask(q *addressQuestion) {
	q.address, q.err = SecureServerAddress(context.Background(), c.BaseURL)
	c.mu.Lock()
	if q.err == nil {
		c.address = q.address
	}
	c.asking = nil
	c.mu.Unlock()
	close(q.done)
}

// serverAnswered notes a good answer that came from `from`. The first one at
// the https address of a server saved under http is what makes that address
// worth keeping: a hotel's sign-in page can redirect to https too. It also
// catches a server that began to redirect after it was first asked.
func (c *Client) serverAnswered(from *url.URL) {
	if c.inProcess || from == nil || from.Scheme != "https" {
		return
	}
	base, err := url.Parse(c.BaseURL)
	if err != nil {
		return
	}
	moved := movedToHTTPS(c.BaseURL, base, from.String())
	if moved == "" {
		return
	}
	c.mu.Lock()
	first := !c.answered
	c.address, c.answered = moved, true
	c.mu.Unlock()
	if first && c.OnMoved != nil {
		c.OnMoved(c.BaseURL, moved)
	}
}

// requestHeaders is what every request to the server carries: the token,
// then the extra headers, which never replace one already set.
func (c *Client) requestHeaders(h http.Header) error {
	if c.headersErr != nil {
		return c.headersErr
	}
	if c.AuthToken != "" && h.Get("Authorization") == "" {
		h.Set("Authorization", "Bearer "+c.AuthToken)
	}
	ApplyHeaders(h, c.Headers)
	return nil
}

// send performs a request and turns every failure into the error a
// caller shows: the network, a gateway's sign-in redirect, a non-2xx answer.
// A returned response is 2xx and the caller closes it.
func (c *Client) send(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Response, error) {
	address, err := c.resolveAddress(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, address+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if err := c.requestHeaders(req.Header); err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		err = redirectError(err, req.URL.String())
		if StatusOf(err) != 0 {
			return nil, err
		}
		return nil, newConnectionError(address, err)
	}
	if msg := gatewayRedirectMessage(address, resp.Request.URL); msg != "" {
		resp.Body.Close()
		return nil, &RequestError{Status: http.StatusForbidden, Message: msg}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer resp.Body.Close()
		text, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, &RequestError{
			Status:  resp.StatusCode,
			Message: requestErrorMessage(address, path, resp.StatusCode, http.StatusText(resp.StatusCode), resp.Header.Get("Content-Type"), strings.TrimSpace(string(text))),
		}
	}
	c.serverAnswered(resp.Request.URL)
	return resp, nil
}

// NewClientWithTransport is a client whose requests go through transport instead
// of the network, for a server that calls its own API in-process. It sends no
// token: the transport is what vouches for the request.
func NewClientWithTransport(baseURL string, transport http.RoundTripper) *Client {
	return &Client{
		BaseURL:   NormalizeBaseURL(baseURL),
		inProcess: true,
		http:      &http.Client{Timeout: requestTimeout, Transport: transport},
	}
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	contentType := ""
	if body != nil {
		contentType = "application/json"
		// Not HTML-escaped: `<` and `&` would take six bytes each against a server's limit.
		var data bytes.Buffer
		encoder := json.NewEncoder(&data)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(body); err != nil {
			return err
		}
		reader = &data
	}
	resp, err := c.send(ctx, method, path, contentType, reader)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

// GetRaw performs a GET and returns the body untouched.
func (c *Client) GetRaw(ctx context.Context, path string) ([]byte, error) {
	resp, err := c.send(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

// ReadComments loads a note's comment sidecar from the server.
func (c *Client) ReadComments(ctx context.Context, rel string) ([]vault.NoteComment, error) {
	var out []vault.NoteComment
	if err := c.Get(ctx, "/api/comments/read?path="+url.QueryEscape(rel), &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []vault.NoteComment{}
	}
	return out, nil
}

// WriteComments replaces a note's comments on the server.
func (c *Client) WriteComments(ctx context.Context, rel string, comments []vault.NoteComment) ([]vault.NoteComment, error) {
	var out []vault.NoteComment
	if err := c.Post(ctx, "/api/comments/write", map[string]any{"path": rel, "comments": comments}, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []vault.NoteComment{}
	}
	return out, nil
}

// ReadAsset fetches an attachment's bytes.
func (c *Client) ReadAsset(ctx context.Context, rel string) ([]byte, error) {
	return c.GetRaw(ctx, "/api/assets/raw?path="+url.QueryEscape(rel))
}

// Get performs a JSON GET.
func (c *Client) Get(ctx context.Context, path string, out any) error {
	return c.do(ctx, http.MethodGet, path, nil, out)
}

// Post performs a JSON POST; a nil body sends `{}`.
func (c *Client) Post(ctx context.Context, path string, body any, out any) error {
	if body == nil {
		body = map[string]any{}
	}
	return c.do(ctx, http.MethodPost, path, body, out)
}

func withLinks(notes []vault.NoteMeta) []vault.NoteMeta {
	for i := range notes {
		if notes[i].Link == "" {
			notes[i].Link = vault.BuildOpenNoteDeepLink(notes[i].Path)
		}
		if notes[i].Tags == nil {
			notes[i].Tags = []string{}
		}
		if notes[i].Wikilinks == nil {
			notes[i].Wikilinks = []string{}
		}
	}
	return notes
}

func withTaskLinks(tasks []vault.Task) []vault.Task {
	for i := range tasks {
		if tasks[i].Link == "" {
			tasks[i].Link = vault.BuildOpenNoteDeepLink(tasks[i].SourcePath)
		}
		if tasks[i].Tags == nil {
			tasks[i].Tags = []string{}
		}
	}
	return tasks
}

// --- reads ---

// GetCurrentVault is the vault the server is serving, or nil.
func (c *Client) GetCurrentVault(ctx context.Context) (*vault.VaultInfo, error) {
	var info *vault.VaultInfo
	if err := c.Get(ctx, "/api/vault", &info); err != nil {
		return nil, err
	}
	return info, nil
}

// GetVaultSettings is the server's vault.json as it reports it.
func (c *Client) GetVaultSettings(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	if err := c.Get(ctx, "/api/vault/settings", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SetVaultSettings writes the whole settings object back.
func (c *Client) SetVaultSettings(ctx context.Context, settings map[string]any) (map[string]any, error) {
	var out map[string]any
	if err := c.Post(ctx, "/api/vault/settings", settings, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Capabilities is what the server says it supports.
func (c *Client) Capabilities(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	if err := c.Get(ctx, "/api/capabilities", &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) ListNotes(ctx context.Context) ([]vault.NoteMeta, error) {
	var out []vault.NoteMeta
	if err := c.Get(ctx, "/api/notes", &out); err != nil {
		return nil, err
	}
	return withLinks(out), nil
}

func (c *Client) ListFolders(ctx context.Context) ([]vault.FolderEntry, error) {
	var out []vault.FolderEntry
	if err := c.Get(ctx, "/api/folders", &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []vault.FolderEntry{}
	}
	return out, nil
}

func (c *Client) ListAssets(ctx context.Context) ([]vault.AssetMeta, error) {
	var out []vault.AssetMeta
	if err := c.Get(ctx, "/api/assets", &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []vault.AssetMeta{}
	}
	return out, nil
}

// ReadNote carries the server's sha256 of the note in NoteMeta.Sha256 when the
// server sends one (supportsConditionalNoteWrites), for a later write's base.
func (c *Client) ReadNote(ctx context.Context, rel string) (vault.NoteContent, error) {
	var out struct {
		vault.NoteContent
		Sha256 string `json:"sha256"`
	}
	if err := c.Get(ctx, "/api/notes/read?path="+url.QueryEscape(rel), &out); err != nil {
		return vault.NoteContent{}, err
	}
	note := out.NoteContent
	note.NoteMeta = withLinks([]vault.NoteMeta{note.NoteMeta})[0]
	note.Sha256 = out.Sha256
	return note, nil
}

func (c *Client) SearchText(ctx context.Context, query string) ([]vault.TextSearchMatch, error) {
	return c.SearchTextUpTo(ctx, query, 0)
}

// SearchTextUpTo asks for more matches than a server returns by default, which only a
// current one honours. Zero takes its default.
func (c *Client) SearchTextUpTo(ctx context.Context, query string, limit int) ([]vault.TextSearchMatch, error) {
	params := url.Values{"q": {query}, "backend": {"auto"}}
	if limit > 0 {
		params.Set("limit", strconv.Itoa(limit))
	}
	var out []vault.TextSearchMatch
	if err := c.Get(ctx, "/api/search/text?"+params.Encode(), &out); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Link == "" {
			out[i].Link = vault.BuildOpenNoteDeepLink(out[i].Path)
		}
	}
	if out == nil {
		out = []vault.TextSearchMatch{}
	}
	return out, nil
}

func (c *Client) ScanTasks(ctx context.Context, includeExcluded bool) ([]vault.Task, error) {
	path := "/api/tasks"
	if includeExcluded {
		path += "?includeExcluded=1"
	}
	var out []vault.Task
	if err := c.Get(ctx, path, &out); err != nil {
		return nil, err
	}
	return withTaskLinks(out), nil
}

func (c *Client) ScanTasksForPath(ctx context.Context, rel string, includeExcluded bool) ([]vault.Task, error) {
	path := "/api/tasks/for?path=" + url.QueryEscape(rel)
	if includeExcluded {
		path += "&includeExcluded=1"
	}
	var out []vault.Task
	if err := c.Get(ctx, path, &out); err != nil {
		return nil, err
	}
	return withTaskLinks(out), nil
}

// --- writes ---

func (c *Client) noteResult(ctx context.Context, path string, body any) (vault.NoteMeta, error) {
	var out struct {
		vault.NoteMeta
		Sha256 string `json:"sha256"`
	}
	if err := c.Post(ctx, path, body, &out); err != nil {
		return vault.NoteMeta{}, err
	}
	meta := withLinks([]vault.NoteMeta{out.NoteMeta})[0]
	meta.Sha256 = out.Sha256
	return meta, nil
}

// WriteNote replaces a note's body unconditionally, last writer wins.
func (c *Client) WriteNote(ctx context.Context, rel, body string) (vault.NoteMeta, error) {
	return c.WriteNoteIfUnchanged(ctx, rel, body, "")
}

// WriteNoteIfUnchanged writes a note only if it is still the version
// baseSha256 names: the sha256 a read or a write of it returned. A server with
// conditional writes refuses with 409 and writes nothing when the note changed
// or is gone since, which comes back as a *NoteChangedError. An empty base, or
// one that is not a hex SHA-256, sends none and the write is unconditional;
// an older server ignores the field, so it is only worth sending a value the
// server itself handed out.
func (c *Client) WriteNoteIfUnchanged(ctx context.Context, rel, body, baseSha256 string) (vault.NoteMeta, error) {
	payload := map[string]any{"path": rel, "body": body}
	base := ""
	if IsSha256Hex(baseSha256) {
		base = baseSha256
		payload["baseSha256"] = base
	}
	meta, err := c.noteResult(ctx, "/api/notes/write", payload)
	if err != nil && base != "" && StatusOf(err) == http.StatusConflict {
		return vault.NoteMeta{}, &NoteChangedError{Path: rel}
	}
	return meta, err
}

func (c *Client) CreateNote(ctx context.Context, folder vault.NoteFolder, title, subpath string) (vault.NoteMeta, error) {
	payload := map[string]any{"folder": folder, "subpath": subpath}
	if title != "" {
		payload["title"] = title
	}
	return c.noteResult(ctx, "/api/notes/create", payload)
}

func (c *Client) RenameNote(ctx context.Context, rel, nextTitle string) (vault.NoteMeta, error) {
	return c.noteResult(ctx, "/api/notes/rename", map[string]any{"path": rel, "title": nextTitle})
}

// RenameNoteWithin renames a note only if it ends at nextPath, and lets links follow
// the new name only in the notes rewriteLinksIn names. A server without
// supportsScopedNoteRename ignores both limits, so ask it first.
func (c *Client) RenameNoteWithin(ctx context.Context, rel, nextTitle, nextPath string, rewriteLinksIn []string) (vault.NoteMeta, error) {
	return c.noteResult(ctx, "/api/notes/rename", map[string]any{
		"path": rel, "title": nextTitle,
		"scope": map[string]any{"path": nextPath, "rewriteLinksIn": rewriteLinksIn},
	})
}

func (c *Client) MoveNote(ctx context.Context, rel string, folder vault.NoteFolder, subpath string) (vault.NoteMeta, error) {
	return c.noteResult(ctx, "/api/notes/move", map[string]any{"path": rel, "targetFolder": folder, "targetSubpath": subpath})
}

func (c *Client) ArchiveNote(ctx context.Context, rel string) (vault.NoteMeta, error) {
	return c.noteResult(ctx, "/api/notes/archive", map[string]any{"path": rel})
}

func (c *Client) UnarchiveNote(ctx context.Context, rel string) (vault.NoteMeta, error) {
	return c.noteResult(ctx, "/api/notes/unarchive", map[string]any{"path": rel})
}

func (c *Client) MoveToTrash(ctx context.Context, rel string) (vault.NoteMeta, error) {
	return c.noteResult(ctx, "/api/notes/trash", map[string]any{"path": rel})
}

func (c *Client) RestoreFromTrash(ctx context.Context, rel string) (vault.NoteMeta, error) {
	return c.noteResult(ctx, "/api/notes/restore", map[string]any{"path": rel})
}

func (c *Client) DuplicateNote(ctx context.Context, rel string) (vault.NoteMeta, error) {
	return c.noteResult(ctx, "/api/notes/duplicate", map[string]any{"path": rel})
}

func (c *Client) DeleteNote(ctx context.Context, rel string) error {
	return c.Post(ctx, "/api/notes/delete", map[string]any{"path": rel}, nil)
}

func (c *Client) EmptyTrash(ctx context.Context) error {
	return c.Post(ctx, "/api/notes/empty-trash", nil, nil)
}

func (c *Client) CreateFolder(ctx context.Context, folder vault.NoteFolder, subpath string) error {
	return c.Post(ctx, "/api/folders/create", map[string]any{"folder": folder, "subpath": subpath}, nil)
}

func (c *Client) RenameFolder(ctx context.Context, folder vault.NoteFolder, oldSubpath, newSubpath string) (string, error) {
	var out struct {
		Subpath string `json:"subpath"`
	}
	if err := c.Post(ctx, "/api/folders/rename", map[string]any{"folder": folder, "oldSubpath": oldSubpath, "newSubpath": newSubpath}, &out); err != nil {
		return "", err
	}
	return out.Subpath, nil
}

func (c *Client) DeleteFolder(ctx context.Context, folder vault.NoteFolder, subpath string) error {
	return c.Post(ctx, "/api/folders/delete", map[string]any{"folder": folder, "subpath": subpath}, nil)
}

// --- templates ---

func (c *Client) ListTemplates(ctx context.Context) ([]vault.CustomTemplateFile, error) {
	var out []vault.CustomTemplateFile
	if err := c.Get(ctx, "/api/templates", &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []vault.CustomTemplateFile{}
	}
	return out, nil
}

func (c *Client) ReadTemplate(ctx context.Context, sourcePath string) (string, error) {
	var out vault.CustomTemplateFile
	if err := c.Get(ctx, "/api/templates/read?path="+url.QueryEscape(sourcePath), &out); err != nil {
		return "", err
	}
	return out.Raw, nil
}

func (c *Client) WriteTemplate(ctx context.Context, input vault.WriteTemplateInput) (vault.CustomTemplateFile, error) {
	var out vault.CustomTemplateFile
	if err := c.Post(ctx, "/api/templates/write", input, &out); err != nil {
		return vault.CustomTemplateFile{}, err
	}
	return out, nil
}

func (c *Client) DeleteTemplate(ctx context.Context, sourcePath string) error {
	return c.Post(ctx, "/api/templates/delete", map[string]any{"sourcePath": sourcePath}, nil)
}
