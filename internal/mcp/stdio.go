package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// stdioTransport is the SDK's stdio transport, except that the end of input
// waits for the answers to the requests already read. The SDK ends the
// connection the moment its input ends and drops every answer it has not yet
// written, so `zn mcp < requests.jsonl` printed nothing and exited 0. A client
// that keeps its pipe open until it shuts down, as MCP clients do, sees no
// difference.
//
// The holding happens on the streams under the SDK's own connection rather than
// in a wrapper around it, because the SDK tells that connection the protocol
// version a session agreed on through a method no other package can implement.
type stdioTransport struct {
	in  io.ReadCloser
	out io.Writer
}

func newStdioTransport() *stdioTransport {
	return &stdioTransport{in: os.Stdin, out: os.Stdout}
}

func (t *stdioTransport) Connect(ctx context.Context) (sdk.Connection, error) {
	calls := newCallLedger()
	return (&sdk.IOTransport{
		Reader: &drainingReader{r: t.in, calls: calls},
		Writer: answerWriter{w: t.out, calls: calls},
	}).Connect(ctx)
}

// callLedger follows the calls in flight across a stdio connection, by the
// request ids the SDK itself would use.
type callLedger struct {
	mu   sync.Mutex
	cond *sync.Cond
	// incoming are the client's requests read and not yet answered.
	incoming map[string]bool
	// outgoing are the server's own requests not yet answered. Nothing can
	// answer one once input has ended, and a handler may be waiting on it, so
	// while there is one the end of input is not held back.
	outgoing map[string]bool
	// lost is set when the input stops being JSON this ledger can follow. The
	// SDK ends the connection over that itself, and nothing is held back.
	lost   bool
	closed bool
}

func newCallLedger() *callLedger {
	l := &callLedger{incoming: map[string]bool{}, outgoing: map[string]bool{}}
	l.cond = sync.NewCond(&l.mu)
	return l
}

// wire is what the ledger reads of a JSON-RPC message, the way the SDK reads
// it: keys match exactly, and a message with a method key is a request.
type wire struct {
	id        any
	hasMethod bool
	method    string
	params    json.RawMessage
}

// callKey is the id the SDK makes of a raw one: a number truncated to an
// integer, or a string. Anything else is no call.
func callKey(id any) (string, bool) {
	switch v := id.(type) {
	case float64:
		return "n" + strconv.FormatInt(int64(v), 10), true
	case string:
		return "s" + v, true
	}
	return "", false
}

// messages splits one value off the wire into its messages: a batch is an
// array of them.
func messages(raw json.RawMessage) []wire {
	var batch []json.RawMessage
	if json.Unmarshal(raw, &batch) != nil {
		batch = []json.RawMessage{raw}
	}
	out := make([]wire, 0, len(batch))
	for _, one := range batch {
		var fields map[string]json.RawMessage
		if json.Unmarshal(one, &fields) != nil {
			continue
		}
		var m wire
		if raw, ok := fields["id"]; ok {
			_ = json.Unmarshal(raw, &m.id)
		}
		if raw, ok := fields["method"]; ok {
			m.hasMethod = true
			_ = json.Unmarshal(raw, &m.method)
		}
		m.params = fields["params"]
		out = append(out, m)
	}
	return out
}

// read takes whole values of input, with whatever came between them.
func (l *callLedger) read(data []byte) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var values []json.RawMessage
	for {
		var raw json.RawMessage
		err := dec.Decode(&raw)
		if err == io.EOF {
			break
		}
		if err != nil {
			l.update(func() { l.lost = true })
			return
		}
		values = append(values, raw)
	}
	l.update(func() {
		for _, raw := range values {
			for _, m := range messages(raw) {
				key, call := callKey(m.id)
				switch {
				case m.hasMethod && call:
					l.incoming[key] = true
				case m.hasMethod && m.method == "notifications/cancelled":
					// A cancelled request may get no answer.
					var p map[string]json.RawMessage
					var id any
					if json.Unmarshal(m.params, &p) == nil && json.Unmarshal(p["requestId"], &id) == nil {
						if key, ok := callKey(id); ok {
							delete(l.incoming, key)
						}
					}
				case !m.hasMethod && call:
					delete(l.outgoing, key)
				}
			}
		}
	})
}

// wrote takes one message (or batch) the server wrote.
func (l *callLedger) wrote(data []byte) {
	ms := messages(bytes.TrimSpace(data))
	l.update(func() {
		for _, m := range ms {
			key, call := callKey(m.id)
			switch {
			case !m.hasMethod && call:
				delete(l.incoming, key)
			case m.hasMethod && call:
				l.outgoing[key] = true
			}
		}
	})
}

func (l *callLedger) update(change func()) {
	l.mu.Lock()
	change()
	l.mu.Unlock()
	l.cond.Broadcast()
}

// waitAnswered returns once every request read has been answered, or once
// nothing more can be waited for.
func (l *callLedger) waitAnswered() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for !l.closed && !l.lost && len(l.outgoing) == 0 && len(l.incoming) > 0 {
		l.cond.Wait()
	}
}

func (l *callLedger) close() { l.update(func() { l.closed = true }) }

// drainingReader is the input, holding back its end until the ledger has
// every answer. The SDK reads it from a goroutine of its own, so holding it
// stops only the reading.
type drainingReader struct {
	r     io.ReadCloser
	calls *callLedger
	ended bool

	// The value being read, and where the reading is inside it.
	value    []byte
	depth    int
	inString bool
	escaped  bool
}

func (d *drainingReader) Read(p []byte) (int, error) {
	if d.ended {
		return 0, d.end()
	}
	n, err := d.r.Read(p)
	d.follow(p[:n])
	if errors.Is(err, io.EOF) {
		if n > 0 {
			// The SDK has yet to see these bytes, so it cannot answer what they
			// ask before it gets them.
			d.ended = true
			return n, nil
		}
		return 0, d.end()
	}
	return n, err
}

func (d *drainingReader) end() error {
	if len(bytes.TrimSpace(d.value)) > 0 {
		// Input that ends inside a value, or that was never one, is not JSON
		// the SDK can read either.
		d.calls.read(d.value)
		d.value = nil
	}
	d.calls.waitAnswered()
	return io.EOF
}

// follow hands the ledger every value as soon as its last byte is read, and
// before the SDK has that byte. The SDK reads a message the moment its closing
// brace arrives, newline or not, so a request held back until its line ended
// could be answered before the ledger knew of it, and then wait forever.
func (d *drainingReader) follow(chunk []byte) {
	start := 0
	for i, c := range chunk {
		switch {
		case d.inString:
			switch {
			case d.escaped:
				d.escaped = false
			case c == '\\':
				d.escaped = true
			case c == '"':
				d.inString = false
			}
		case c == '"':
			d.inString = true
		case c == '{' || c == '[':
			d.depth++
		case c == '}' || c == ']':
			if d.depth--; d.depth <= 0 {
				d.depth = 0
				d.value = append(d.value, chunk[start:i+1]...)
				start = i + 1
				d.calls.read(d.value)
				d.value = nil
			}
		}
	}
	d.value = append(d.value, chunk[start:]...)
}

// Close ends the wait too, since the connection is going away.
func (d *drainingReader) Close() error {
	d.calls.close()
	return d.r.Close()
}

// answerWriter is the output, telling the ledger what was written. The SDK
// writes each message with a single Write. Closing it leaves stdout open, as
// the SDK's own stdio transport does.
type answerWriter struct {
	w     io.Writer
	calls *callLedger
}

func (a answerWriter) Write(p []byte) (int, error) {
	n, err := a.w.Write(p)
	// An answer that failed to go out will not go out later either.
	a.calls.wrote(p)
	return n, err
}

func (answerWriter) Close() error { return nil }
