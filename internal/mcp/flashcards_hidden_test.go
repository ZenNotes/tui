package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/backend"
)

const (
	cardFixturePage  = "---\nflashcard: basic\nfield: physics\n---\nCardword zebrafish #exam\n?\nThe back\n- [ ] cardtask\n"
	cardFixtureNote  = "# Plain\nA plain note about a zebrafish #bio\n- [ ] plaintask\n"
	cardFixtureTitle = "Cardword"
)

func seedCardVault(t *testing.T, settings string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "vault")
	files := map[string]string{
		"Plain.md":                 cardFixtureNote,
		"flashcards/Cardword.md":   cardFixturePage,
		"flashcards/sub/Deeper.md": cardFixturePage,
	}
	if settings != "" {
		files[".zennotes/vault.json"] = settings
	}
	for rel, body := range files {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// With the flashcards feature on, the list and search tools return no card
// page. The plain note stays in every result that it matches.
func TestMCPListAndSearchLeaveOutCardPages(t *testing.T) {
	for _, enabled := range []string{"true", "false"} {
		t.Run("enabled "+enabled, func(t *testing.T) {
			root := seedCardVault(t, `{"primaryNotesLocation":"root","flashcards":{"enabled":`+enabled+`}}`)
			cs := serveScoped(t, backend.Target{Kind: backend.KindLocal, Root: root}, nil)
			calls := []struct {
				tool string
				args map[string]any
				// plain is true when Plain.md must be in the result.
				plain bool
			}{
				{"list_notes", map[string]any{}, true},
				{"search_text", map[string]any{"query": "zebrafish"}, true},
				{"search_text", map[string]any{"query": "cardtask"}, false},
				{"search_by_title", map[string]any{"query": cardFixtureTitle}, false},
				{"search_by_title", map[string]any{"query": "Deeper"}, false},
				{"search_by_tag", map[string]any{"tag": "exam"}, false},
				{"search_by_tag", map[string]any{"tag": "bio"}, true},
				{"list_tasks", map[string]any{"status": "all"}, true},
			}
			for _, c := range calls {
				text := mustCall(t, cs, c.tool, c.args)
				if strings.Contains(text, "flashcards/") || strings.Contains(text, "Cardword") || strings.Contains(text, "Deeper") || strings.Contains(text, "cardtask") {
					t.Errorf("%s %v returns a card page: %s", c.tool, c.args, text)
				}
				if c.plain && !strings.Contains(text, "Plain") {
					t.Errorf("%s %v lost the plain note: %s", c.tool, c.args, text)
				}
			}
		})
	}
}

// The feature adds no tool and changes no description, schema or
// instruction: a vault with the feature on serves what a vault with no
// feature object serves.
func TestMCPToolListAndInstructionsDoNotChange(t *testing.T) {
	describe := func(settings string) (map[string]string, string) {
		root := seedCardVault(t, settings)
		cs := serveScoped(t, backend.Target{Kind: backend.KindLocal, Root: root}, nil)
		res, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		tools := map[string]string{}
		for _, tool := range res.Tools {
			schema, _ := json.Marshal(tool.InputSchema)
			tools[tool.Name] = tool.Description + "\n" + string(schema)
		}
		instructions := ""
		if init := cs.InitializeResult(); init != nil {
			instructions = init.Instructions
		}
		return tools, instructions
	}
	baseTools, baseInstr := describe(`{"primaryNotesLocation":"root"}`)
	if len(baseTools) == 0 {
		t.Fatal("no tools listed")
	}
	for _, settings := range []string{
		`{"primaryNotesLocation":"root","flashcards":{"enabled":true}}`,
		`{"primaryNotesLocation":"root","flashcards":{"enabled":false}}`,
	} {
		tools, instr := describe(settings)
		if len(tools) != len(baseTools) {
			t.Errorf("%s: %d tools, want %d", settings, len(tools), len(baseTools))
		}
		for name, want := range baseTools {
			if got, ok := tools[name]; !ok {
				t.Errorf("%s: tool %s is missing", settings, name)
			} else if got != want {
				t.Errorf("%s: tool %s changed", settings, name)
			}
		}
		for name := range tools {
			if strings.Contains(strings.ToLower(name), "flashcard") {
				t.Errorf("%s: new tool %s", settings, name)
			}
		}
		if instr != baseInstr {
			t.Errorf("%s: the instructions changed", settings)
		}
	}
	if baseInstr != "" && baseInstr != DefaultInstructions {
		t.Errorf("the instructions differ from DefaultInstructions")
	}
	if strings.Contains(strings.ToLower(baseInstr), "flashcard") {
		t.Errorf("the instructions name flashcards")
	}
}
