package tui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ZenNotes/tui/internal/config"
	"github.com/ZenNotes/tui/internal/database"
	"github.com/ZenNotes/tui/internal/vault"
	"github.com/ZenNotes/tui/internal/vim"
)

// A note is offered by its aliases wherever a link is picked, and the link reads
// as the alias it was picked by. (ZenNotes/zennotes#1219)

const samNote = "---\naliases:\n- Sam\n- Samwise\n- The gardener\n---\n# Samwise Gamgee\n"

// writeAliasNote puts Samwise Gamgee in the vault and reads it into the index.
func writeAliasNote(t *testing.T, a *App) {
	t.Helper()
	writeNotes(t, a, map[string]string{"Samwise Gamgee.md": samNote})
}

func writeNotes(t *testing.T, a *App, notes map[string]string) {
	t.Helper()
	for name, body := range notes {
		path := filepath.Join(a.backend.Root(), filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	msg := a.loadIndexCmd()().(indexLoadedMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	a.idx = msg.idx
}

func TestEditorLinksANoteByItsAlias(t *testing.T) {
	for _, tc := range []struct {
		name, draft, query, want string
		line                     int
	}{
		{"an exact alias", "\n", "sam", "[[Samwise Gamgee|Sam]]!\n", 0},
		{"another alias", "\n", "gardener", "[[Samwise Gamgee|The gardener]]!\n", 0},
		{"an embed shows the note, not a text", "!\n", "sam", "![[Samwise Gamgee]]!\n", 0},
		{"the title", "\n", "samwise gam", "[[Samwise Gamgee]]!\n", 0},
		{"a table row", "| a | b |\n| - | - |\n\n", "sam", "| a | b |\n| - | - |\n| [[Samwise Gamgee\\|Sam]]!\n", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, buf := newTagTestApp(t, config.Prefs{VimMode: true}, tc.draft)
			writeAliasNote(t, a)
			buf.ed.SetCursor(vim.Pos{Line: tc.line})
			feed(a, vim.R('A'))
			if tc.line > 0 {
				typeKeys(a, "| ")
			}
			typeKeys(a, "[["+tc.query)
			feed(a, enterKey())
			typeKeys(a, "!")
			if got := buf.ed.Text(); got != tc.want {
				t.Fatalf("text = %q, want %q", got, tc.want)
			}
		})
	}
}

// aliasDatabase is noteLinkDatabase with aliases on Samwise Gamgee.
func aliasDatabase(t *testing.T, fieldType, cell string) (*App, *databaseView) {
	t.Helper()
	a, v := noteLinkDatabase(t, cell)
	writeAliasNote(t, a)
	if fieldType != "noteMulti" {
		if err := v.doc.RetypeField(v.fields[1].ID, fieldType); err != nil {
			t.Fatal(err)
		}
		v.persist(a)
		v.render(a, 100, 20, true)
		v.col = 1
	}
	return a, v
}

func TestNoteLinkCellPicksAnAlias(t *testing.T) {
	a, v := aliasDatabase(t, "note", "")
	v.handleKey(a, enterKey())
	typeText(a, "sam")
	a.overlay.handleKey(a, enterKey())
	if got := v.rows[0].Cells[v.fields[1].ID]; got != "[[Samwise Gamgee|Sam]]" {
		t.Fatalf("cell = %q", got)
	}
}

func TestNoteLinksCellPicksAnAlias(t *testing.T) {
	tab := vim.Key{Name: "tab"}
	for _, tc := range []struct{ name, cell, query, want string }{
		{"a new link", "[[Aragorn]]", "gardener", "[[Aragorn]] [[Samwise Gamgee|The gardener]]"},
		{"another name for a link it has", "[[Samwise Gamgee|Sam]] [[Aragorn]]", "gardener", "[[Samwise Gamgee|The gardener]] [[Aragorn]]"},
		{"a name for a plain link", "[[Samwise Gamgee]] [[Aragorn]]", "gardener", "[[Samwise Gamgee|The gardener]] [[Aragorn]]"},
		{"the title for a link that shows an alias", "[[Samwise Gamgee|Sam]] [[Aragorn]]", "samwise gamgee", "[[Samwise Gamgee]] [[Aragorn]]"},
		{"the name it has takes the link out", "[[Samwise Gamgee|Sam]] [[Aragorn]]", "sam", "[[Aragorn]]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, v := aliasDatabase(t, "noteMulti", tc.cell)
			p := openNotePicker(t, a, v)
			typeText(a, tc.query)
			seen := map[string]bool{}
			for _, it := range p.filtered {
				if seen[it.id] {
					t.Fatalf("%q is offered twice", it.id)
				}
				seen[it.id] = true
			}
			if tc.want == "[[Samwise Gamgee]] [[Aragorn]]" {
				p.cursor = slices.IndexFunc(p.filtered, func(it pickItem) bool { return it.id == "Samwise Gamgee" })
				if p.cursor < 0 {
					t.Fatalf("the title is not offered: %+v", p.filtered)
				}
			}
			p.handleKey(a, tab)
			if got := database.JoinNoteLinks(p.result()); got != tc.want {
				t.Fatalf("links = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTextCellLinksANoteByItsAlias(t *testing.T) {
	a, v := aliasDatabase(t, "text", "")
	v.handleKey(a, enterKey())
	typeText(a, "with [[sam")
	a.overlay.handleKey(a, enterKey())
	a.overlay.handleKey(a, enterKey())
	if got := v.rows[0].Cells[v.fields[1].ID]; got != "with [[Samwise Gamgee|Sam]]" {
		t.Fatalf("cell = %q", got)
	}
}

// Two notes named Index, told apart by their aliases.
var indexNotes = map[string]string{
	"alpha/Index.md": "---\naliases: [Alpha home]\n---\n",
	"beta/Index.md":  "---\naliases: [Beta home]\n---\n",
}

// A title two notes share does not say which one is meant, so the link says
// where its note is, as the desktop's does.
func TestALinkReachesTheNoteThatWasPicked(t *testing.T) {
	t.Run("in the editor", func(t *testing.T) {
		a, buf := newTagTestApp(t, config.Prefs{VimMode: true}, "\n")
		writeNotes(t, a, indexNotes)
		typeKeys(a, "i[[beta home")
		feed(a, enterKey())
		if got := buf.ed.Text(); got != "[[/beta/Index|Beta home]]\n" {
			t.Fatalf("text = %q", got)
		}
		if n, ok := vault.ResolveWikilink(a.idx.notes, "/beta/Index|Beta home"); !ok || n.Path != "beta/Index.md" {
			t.Fatalf("the link opens %q", n.Path)
		}
	})
	t.Run("in a cell with several links", func(t *testing.T) {
		a, v := noteLinkDatabase(t, "")
		writeNotes(t, a, indexNotes)
		p := openNotePicker(t, a, v)
		typeText(a, "alpha home")
		p.handleKey(a, vim.Key{Name: "tab"})
		p.input = newTextInput("")
		typeText(a, "beta home")
		p.handleKey(a, vim.Key{Name: "tab"})
		if got := database.JoinNoteLinks(p.result()); got != "[[/alpha/Index|Alpha home]] [[/beta/Index|Beta home]]" {
			t.Fatalf("links = %q", got)
		}
	})
}

// A row of a table that is still empty is a row all the same.
func TestLinkInAnEmptyTableRowEscapesItsPipe(t *testing.T) {
	a, buf := newTagTestApp(t, config.Prefs{VimMode: true}, "| a | b |\n| - | - |\n|   |   |\n\ntext\n")
	writeAliasNote(t, a)
	for _, tc := range []struct {
		line, col int
		want      string
	}{{2, 1, `| [[Samwise Gamgee\|Sam]]  |   |`}, {4, 0, "t[[Samwise Gamgee|Sam]]ext"}} {
		buf.ed.SetCursor(vim.Pos{Line: tc.line, Col: tc.col})
		typeKeys(a, ":link")
		feed(a, enterKey())
		typeKeys(a, "sam")
		feed(a, enterKey())
		if got := string(buf.ed.LineRunes(tc.line)); got != tc.want {
			t.Errorf("line %d = %q, want %q", tc.line, got, tc.want)
		}
	}
}
