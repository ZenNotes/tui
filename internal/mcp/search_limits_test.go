package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ZenNotes/tui/internal/backend"
)

// A limit that leaves results out says so, in a text of its own after the list, and
// one that leaves nothing out says nothing (ZenNotes/zennotes#1208).
func TestAListThatWasCutShortSaysSo(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".zennotes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".zennotes/vault.json"), []byte(`{"primaryNotesLocation":"root"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := range 30 {
		body := strings.Repeat("agenda item\n", 4) + "- [ ] Call back #work\n"
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("Meeting %02d.md", i)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, cs := range map[string]*sdk.ClientSession{
		"full access": runServer(t, func() (backend.Target, error) {
			return backend.Target{Kind: backend.KindLocal, Root: root}, nil
		}),
		"scoped": runScoped(t, root, &Scope{Access: AccessRead, Deny: []string{"Meeting 00.md"}}),
	} {
		visible := 30
		if name == "scoped" {
			visible = 29
		}
		of := func(shown int, what string) string {
			return fmt.Sprintf("Only %d of %d matching %s are listed. Pass a higher limit for the rest.", shown, visible, what)
		}
		lines := func(shown int) string {
			return fmt.Sprintf("Only the first %d matching lines are listed, and there are more. Pass a higher limit for the rest.", shown)
		}
		for _, c := range []struct {
			tool string
			args map[string]any
			want int
			note string
		}{
			{"search_by_title", map[string]any{"query": "Meeting"}, 20, of(20, "notes")},
			{"search_by_title", map[string]any{"query": "Meeting", "limit": visible}, visible, ""},
			{"search_text", map[string]any{"query": "agenda item"}, 80, lines(80)},
			{"search_text", map[string]any{"query": "agenda item", "limit": visible*4 - 1}, visible*4 - 1, lines(visible*4 - 1)},
			{"search_text", map[string]any{"query": "agenda item", "limit": visible * 4}, visible * 4, ""},
			{"search_text", map[string]any{"query": "agenda item", "limit": 1e30}, visible * 4, ""},
			{"search_by_tag", map[string]any{"tag": "work", "limit": 7}, 7, of(7, "notes")},
			{"search_by_tag", map[string]any{"tag": "work"}, visible, ""},
			{"list_notes", map[string]any{"limit": 3}, 3, of(3, "notes")},
			{"list_tasks", map[string]any{"limit": 3}, 3, of(3, "tasks")},
			{"list_tasks", map[string]any{}, visible, ""},
		} {
			res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: c.tool, Arguments: c.args})
			if err != nil || res.IsError {
				t.Fatalf("%s: %s %v: %v %+v", name, c.tool, c.args, err, res)
			}
			var list []any
			if err := json.Unmarshal([]byte(res.Content[0].(*sdk.TextContent).Text), &list); err != nil {
				t.Fatalf("%s: %s %v: the first text is not the list: %v", name, c.tool, c.args, err)
			}
			note := ""
			if len(res.Content) > 1 {
				note = res.Content[1].(*sdk.TextContent).Text
			}
			if len(list) != c.want || note != c.note {
				t.Errorf("%s: %s %v: %d results and %q, want %d and %q", name, c.tool, c.args, len(list), note, c.want, c.note)
			}
		}
	}
}
