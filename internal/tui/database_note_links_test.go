package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ZenNotes/tui/internal/database"
	"github.com/ZenNotes/tui/internal/vim"
)

// noteLinkDatabase is a database whose second column links several notes, with
// the cursor on its first cell, which holds cell.
func noteLinkDatabase(t *testing.T, cell string) (*App, *databaseView) {
	t.Helper()
	a, root := newDatabaseTestApp(t)
	for _, name := range []string{"Samwise Gamgee", "Aragorn", "Frodo"} {
		if err := os.WriteFile(filepath.Join(root, name+".md"), []byte("# "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := a.loadIndexCmd()().(indexLoadedMsg)
	if m.err != nil {
		t.Fatal(m.err)
	}
	a.idx = m.idx
	v := openTestDatabase(t, a)
	if err := v.doc.RetypeField(v.fields[1].ID, "noteMulti"); err != nil {
		t.Fatal(err)
	}
	v.doc.SetCell(v.rows[0].ID, v.fields[1].ID, cell)
	v.persist(a)
	v.render(a, 100, 20, true)
	v.col = 1
	return a, v
}

func openNotePicker(t *testing.T, a *App, v *databaseView) *pickOverlay {
	t.Helper()
	v.handleKey(a, enterKey())
	p, ok := a.overlay.(*pickOverlay)
	if !ok {
		t.Fatal("Enter on a note cell opens the note picker")
	}
	return p
}

// pickerRow puts the picker's cursor on a note, by its path.
func pickerRow(t *testing.T, p *pickOverlay, path string) {
	t.Helper()
	for i, it := range p.filtered {
		if it.detail == path {
			p.cursor = i
			return
		}
	}
	t.Fatalf("%s is not offered: %+v", path, p.filtered)
}

const twoLinks = "[[Samwise Gamgee|Sam]] [[Aragorn|Strider]]"

func TestNotePickerKeepsTheTextOfTheLinksItHolds(t *testing.T) {
	t.Run("saved as it was", func(t *testing.T) {
		a, v := noteLinkDatabase(t, twoLinks)
		openNotePicker(t, a, v).handleKey(a, enterKey())
		if got := v.rows[0].Cells[v.fields[1].ID]; got != twoLinks {
			t.Fatalf("cell = %q", got)
		}
	})
	t.Run("another note added", func(t *testing.T) {
		a, v := noteLinkDatabase(t, twoLinks)
		p := openNotePicker(t, a, v)
		pickerRow(t, p, "Frodo.md")
		p.handleKey(a, vim.Key{Name: "tab"})
		p.handleKey(a, enterKey())
		if got := v.rows[0].Cells[v.fields[1].ID]; got != twoLinks+" [[Frodo]]" {
			t.Fatalf("cell = %q", got)
		}
	})
	t.Run("one taken out, and put back", func(t *testing.T) {
		a, v := noteLinkDatabase(t, twoLinks)
		p := openNotePicker(t, a, v)
		pickerRow(t, p, "Samwise Gamgee.md")
		p.handleKey(a, vim.Key{Name: "tab"})
		if got := database.JoinNoteLinks(p.result()); got != "[[Aragorn|Strider]]" {
			t.Fatalf("taken out: %q", got)
		}
		p.handleKey(a, vim.Key{Name: "tab"})
		if got := database.JoinNoteLinks(p.result()); got != "[[Aragorn|Strider]] [[Samwise Gamgee|Sam]]" {
			t.Fatalf("put back: %q", got)
		}
	})
	t.Run("one note under two names", func(t *testing.T) {
		cell := "[[Aragorn|Strider]] [[Aragorn|Elessar]] [[Nobody yet|Him]]"
		a, v := noteLinkDatabase(t, cell)
		openNotePicker(t, a, v).handleKey(a, enterKey())
		if got := v.rows[0].Cells[v.fields[1].ID]; got != cell {
			t.Fatalf("cell = %q", got)
		}
	})
}

// A link reads as its own text, as on the desktop.
func TestNoteCellShowsTheTextOfItsLinks(t *testing.T) {
	_, v := noteLinkDatabase(t, "[[Samwise Gamgee|Sam]] [[Aragorn]]")
	if got := v.cellText(v.fields[1], v.rows[0].Cells[v.fields[1].ID]); got != "Sam, Aragorn" {
		t.Fatalf("cell shows %q", got)
	}
}
