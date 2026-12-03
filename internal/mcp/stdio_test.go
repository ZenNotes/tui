package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/ZenNotes/tui/internal/backend"
)

// requestsFile is what a script pipes into `zn mcp`: every request at once, then
// the end of input.
const requestsFile = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"pipe","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":"three","method":"tools/call","params":{"name":"list_notes","arguments":{}}}
`

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// runStdio serves input through the stdio transport until it ends, and returns
// what Run returned and what it wrote.
func runStdio(t *testing.T, in io.Reader) (error, string) {
	t.Helper()
	return runStdioWatching(t, func(*lockedBuffer) io.Reader { return in })
}

// runStdioWatching is runStdio for input that watches what has been written.
func runStdioWatching(t *testing.T, input func(out *lockedBuffer) io.Reader) (error, string) {
	t.Helper()
	t.Setenv("ZENNOTES_CONFIG_DIR", t.TempDir())
	root := seedVault(t, "Piped.md")
	out := &lockedBuffer{}
	in := input(out)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := Run(ctx, Options{
		ResolveTarget: func() (backend.Target, error) { return backend.Target{Kind: backend.KindLocal, Root: root}, nil },
		OpenBackend:   func(t backend.Target) (Backend, error) { return backend.New(t, backend.Options{}) },
		Transport:     &stdioTransport{in: io.NopCloser(in), out: out},
	})
	if ctx.Err() != nil {
		t.Fatalf("Run did not return when its input ended; wrote:\n%s", out)
	}
	return err, out.String()
}

// answers maps each response's id to its result, failing on an error response.
func answers(t *testing.T, out string) map[string]json.RawMessage {
	t.Helper()
	got := map[string]json.RawMessage{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("%v in %s", err, line)
		}
		if m.Error != nil {
			t.Fatalf("error answer: %s", line)
		}
		got[string(m.ID)] = m.Result
	}
	return got
}

// Input that ends right after the requests still gets every answer, however
// the end arrives, and the end is still a quiet shutdown.
func TestStdioAnswersEveryRequestBeforeInputEnds(t *testing.T) {
	pretty := strings.Replace(requestsFile, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, "{\n  \"jsonrpc\": \"2.0\",\n  \"id\": 2,\n  \"method\": \"tools/list\"\n}", 1)
	for _, tc := range []struct {
		name string
		in   func() io.Reader
	}{
		{"whole file", func() io.Reader { return strings.NewReader(requestsFile) }},
		{"a byte at a time", func() io.Reader { return iotest.OneByteReader(strings.NewReader(requestsFile)) }},
		{"data and end together", func() io.Reader { return iotest.DataErrReader(strings.NewReader(requestsFile)) }},
		{"no final newline", func() io.Reader { return strings.NewReader(strings.TrimSuffix(requestsFile, "\n")) }},
		{"windows line endings", func() io.Reader { return strings.NewReader(strings.ReplaceAll(requestsFile, "\n", "\r\n")) }},
		{"a message over several lines", func() io.Reader { return iotest.HalfReader(strings.NewReader(pretty)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err, out := runStdio(t, tc.in())
			if err != nil {
				t.Fatalf("the end of input must be quiet: %v", err)
			}
			got := answers(t, out)
			if len(got) != 3 || got["1"] == nil || got["2"] == nil || got[`"three"`] == nil {
				t.Fatalf("want answers to 1, 2 and \"three\", got:\n%s", out)
			}
			if !strings.Contains(string(got["2"]), `"list_notes"`) || !strings.Contains(string(got[`"three"`]), "Piped.md") {
				t.Fatalf("wrong answers:\n%s", out)
			}
		})
	}
}

// lateNewlines hands over each line of a requests file without its newline,
// and the newline only once that request has its answer. A pipe can split a
// line there, and the SDK reads a message as soon as its closing brace
// arrives, so the answer can come before the newline does.
type lateNewlines struct {
	out    *lockedBuffer
	chunks []string
	after  []string // what must have been written before each chunk
}

func newLateNewlines(out *lockedBuffer) *lateNewlines {
	l := &lateNewlines{out: out}
	for _, line := range strings.SplitAfter(requestsFile, "\n") {
		if line == "" {
			continue
		}
		var m struct {
			ID json.RawMessage `json:"id"`
		}
		_ = json.Unmarshal([]byte(line), &m)
		answer := ""
		if m.ID != nil {
			answer = `"id":` + string(m.ID) + `,`
		}
		l.chunks = append(l.chunks, strings.TrimSuffix(line, "\n"), "\n")
		l.after = append(l.after, "", answer)
	}
	return l
}

func (l *lateNewlines) Read(p []byte) (int, error) {
	if len(l.chunks) == 0 {
		return 0, io.EOF
	}
	if want := l.after[0]; want != "" {
		for deadline := time.Now().Add(10 * time.Second); !strings.Contains(l.out.String(), want) && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
	}
	n := copy(p, l.chunks[0])
	if l.chunks[0] = l.chunks[0][n:]; l.chunks[0] == "" {
		l.chunks, l.after = l.chunks[1:], l.after[1:]
	}
	return n, nil
}

// An answer written before its request's newline is read still counts: the
// end of input must not wait for it again.
func TestStdioAnAnswerBeforeItsNewlineStillCounts(t *testing.T) {
	err, out := runStdioWatching(t, func(out *lockedBuffer) io.Reader { return newLateNewlines(out) })
	if err != nil {
		t.Fatalf("the end of input must be quiet: %v", err)
	}
	if got := answers(t, out); len(got) != 3 {
		t.Fatalf("want 3 answers, got:\n%s", out)
	}
}

// Input the SDK cannot read ends the connection with its error, rather than
// leaving zn waiting for answers that will not come.
func TestStdioDoesNotWaitOnInputItCannotRead(t *testing.T) {
	err, _ := runStdio(t, strings.NewReader(requestsFile+"not json\n"))
	if err == nil || isClientDisconnect(err) {
		t.Fatalf("broken input must be an error: %v", err)
	}
}

func TestCallLedgerHoldsTheEndOnlyForWhatCanStillBeAnswered(t *testing.T) {
	waits := func(l *callLedger) bool {
		done := make(chan struct{})
		go func() { l.waitAnswered(); close(done) }()
		select {
		case <-done:
			return false
		case <-time.After(50 * time.Millisecond):
			l.close()
			<-done
			return true
		}
	}
	// Each step is a line read ("<") or written (">").
	const request = `< {"jsonrpc":"2.0","id":7,"method":"tools/call"}`
	for _, tc := range []struct {
		name  string
		steps []string
		waits bool
	}{
		{"nothing asked", nil, false},
		{"a notification", []string{`< {"jsonrpc":"2.0","method":"notifications/initialized"}`}, false},
		{"unanswered", []string{request}, true},
		{"answered", []string{request, `> {"jsonrpc":"2.0","id":7,"result":{}}`}, false},
		{"answered with an error", []string{request, `> {"jsonrpc":"2.0","id":7,"error":{"code":-32601,"message":"no"}}`}, false},
		{"the same id as a float", []string{`< {"jsonrpc":"2.0","id":7.0,"method":"ping"}`, `> {"jsonrpc":"2.0","id":7,"result":{}}`}, false},
		{"a string id is not a number", []string{`< {"jsonrpc":"2.0","id":"7","method":"ping"}`, `> {"jsonrpc":"2.0","id":7,"result":{}}`}, true},
		{"keys match exactly, as in the SDK", []string{`< {"jsonrpc":"2.0","ID":7,"method":"ping"}`}, false},
		{"a null id is a notification", []string{`< {"jsonrpc":"2.0","id":null,"method":"ping"}`}, false},
		{"one of a batch unanswered", []string{`< [{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","id":2,"method":"ping"}]`, `> [{"jsonrpc":"2.0","id":1,"result":{}}]`}, true},
		{"a batch answered", []string{`< [{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","id":2,"method":"ping"}]`, `> [{"jsonrpc":"2.0","id":1,"result":{}},{"jsonrpc":"2.0","id":2,"result":{}}]`}, false},
		{"cancelled", []string{request, `< {"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":7}}`}, false},
		{"the server waits on the client", []string{request, `> {"jsonrpc":"2.0","id":1,"method":"roots/list"}`}, false},
		{"the client answered the server", []string{request, `> {"jsonrpc":"2.0","id":1,"method":"roots/list"}`, `< {"jsonrpc":"2.0","id":1,"result":{"roots":[]}}`}, true},
		{"input it cannot follow", []string{request, "< not json"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newCallLedger()
			for _, step := range tc.steps {
				line := []byte(step[2:] + "\n")
				if step[0] == '<' {
					l.read(line)
				} else {
					l.wrote(line)
				}
			}
			if got := waits(l); got != tc.waits {
				t.Fatalf("waits = %v, want %v", got, tc.waits)
			}
		})
	}
}

// Closing the connection ends the wait, as when Run's context is cancelled.
func TestDrainingReaderCloseEndsTheWait(t *testing.T) {
	l := newCallLedger()
	r := &drainingReader{r: io.NopCloser(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n")), calls: l}
	done := make(chan error, 1)
	go func() {
		_, err := io.ReadAll(r)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("the end came before the answer: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not end the wait")
	}
}

// A request is in the ledger once its closing brace is read, and not before:
// braces, brackets and escaped quotes inside strings do not end it.
func TestDrainingReaderRecordsARequestAtItsClosingBrace(t *testing.T) {
	request := `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"s":"} \" ] {"}}`
	l := newCallLedger()
	d := &drainingReader{calls: l}
	recorded := func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.incoming["n9"]
	}
	for i := range len(request) {
		d.follow([]byte{request[i]})
		if got, want := recorded(), i == len(request)-1; got != want {
			t.Fatalf("after %q: recorded = %v, want %v", request[:i+1], got, want)
		}
	}
	d.follow([]byte("\n"))
	l.wrote([]byte(`{"jsonrpc":"2.0","id":9,"result":{}}` + "\n"))
	if recorded() {
		t.Fatal("the answer did not clear the request")
	}
}
