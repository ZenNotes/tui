package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ZenNotes/tui/internal/keymaps"
	"github.com/ZenNotes/tui/internal/vault"
	"github.com/ZenNotes/tui/internal/vim"
)

// The tests in this file use only the keys and the screen text of the
// creation popup. They do not use its type or its fields. Each test turns
// off the auto-pairs and the text replacements, so that typed text is stored
// as typed. Vim mode is off, except in the tests that check Vim keys.

// popMakeClozeKey is the default key of the action flashcards.makeCloze. It
// acts in Vim visual mode in the popup.
var popMakeClozeKey = vim.R('C')

// popApp makes an app with the feature on and the card folder in place.
func popApp(t *testing.T) (*App, string) {
	t.Helper()
	a, root := fcOnApp(t)
	a.prefs.VimMode = false
	a.prefs.AutoPairs = false
	a.prefs.TextReplacementsEnabled = false
	if err := os.MkdirAll(filepath.Join(root, "flashcards"), 0o755); err != nil {
		t.Fatal(err)
	}
	return a, root
}

// popOpen opens the popup with the ex command.
func popOpen(t *testing.T, a *App) {
	t.Helper()
	a.message, a.messageErr = "", false
	fcEx(a, "flashcard", "new")
	if a.overlay == nil {
		t.Fatalf(":flashcard new opened no popup (message %q)", a.message)
	}
}

// popPress sends one key to the popup.
func popPress(t *testing.T, a *App, k vim.Key) {
	t.Helper()
	if a.overlay == nil {
		t.Fatalf("no overlay for the key %+v", k)
	}
	a.overlay.handleKey(a, k)
}

func popEnter(t *testing.T, a *App) { t.Helper(); popPress(t, a, vim.Key{Name: "enter"}) }
func popTab(t *testing.T, a *App)   { t.Helper(); popPress(t, a, vim.Key{Name: "tab"}) }
func popShiftTab(t *testing.T, a *App) {
	t.Helper()
	popPress(t, a, vim.Key{Name: "tab", Shift: true})
}
func popEsc(t *testing.T, a *App)  { t.Helper(); popPress(t, a, vim.Key{Name: "esc"}) }
func popSave(t *testing.T, a *App) { t.Helper(); popPress(t, a, vim.Ctrl('s')) }
func popOpenEditor(t *testing.T, a *App) {
	t.Helper()
	popPress(t, a, vim.Ctrl('e'))
}

// popType types text in the focused input of the popup.
func popType(t *testing.T, a *App, text string) {
	t.Helper()
	for _, r := range text {
		if r == '\n' {
			popEnter(t, a)
			continue
		}
		popPress(t, a, vim.R(r))
	}
}

// popSettle runs the queued commands and gives their results to the app, as
// the Bubble Tea loop does. A command that does not end soon is dropped.
func popSettle(t *testing.T, a *App) {
	t.Helper()
	var run func(cmd tea.Cmd, depth int)
	run = func(cmd tea.Cmd, depth int) {
		if cmd == nil || depth > 20 {
			return
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		var msg tea.Msg
		select {
		case msg = <-done:
		case <-time.After(time.Second):
			return
		}
		if msg == nil {
			return
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				run(c, depth+1)
			}
			return
		}
		_, next := a.Update(msg)
		run(next, depth+1)
	}
	for i := 0; i < 20 && len(a.pendingCmds) > 0; i++ {
		cmds := a.pendingCmds
		a.pendingCmds = nil
		for _, c := range cmds {
			run(c, 0)
		}
	}
}

// popShown gives the text that the user sees: the message and the overlay.
func popShown(a *App) string {
	out := a.message
	if a.overlay != nil {
		out += "\n" + ansiStrip(a.overlay.render(a, a.width, a.height))
	}
	return out
}

// popPages lists the card pages under the card folder, as relative paths.
func popPages(t *testing.T, root string) []string {
	t.Helper()
	out := []string{}
	base := filepath.Join(root, "flashcards")
	err := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".md") {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// popOnlyPage gives the path and the text of the one card page, or fails.
func popOnlyPage(t *testing.T, root string) (string, string) {
	t.Helper()
	pages := popPages(t, root)
	if len(pages) != 1 {
		t.Fatalf("card pages = %v, want exactly one", pages)
	}
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(pages[0])))
	if err != nil {
		t.Fatal(err)
	}
	return pages[0], string(b)
}

// popTree reads every file of the vault, so that a test can compare two
// states of the vault.
func popTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		rel, _ := filepath.Rel(root, p)
		out[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// popLines splits a page into lines and drops the empty lines at the end.
func popLines(text string) []string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// popChooseType picks a card type at the Type step: type the name, then Enter.
func popChooseType(t *testing.T, a *App, name string) {
	t.Helper()
	popType(t, a, name)
	popEnter(t, a)
}

// popBasic fills a basic card: type, front, Enter, back. The focus stays in
// the Back input.
func popBasic(t *testing.T, a *App, front, back string) {
	t.Helper()
	popChooseType(t, a, "basic")
	popType(t, a, front)
	popEnter(t, a)
	popType(t, a, back)
}

// popAddField uses the Fields step to add one field. The Fields step is
// complete only after the step that builds it.
func popAddField(t *testing.T, a *App, key, value string) {
	t.Helper()
	popType(t, a, key)
	popEnter(t, a) // "+ Add the new field"
	popType(t, a, value)
	popEnter(t, a)
}

func popSaved(t *testing.T, a *App) {
	t.Helper()
	popSettle(t, a)
	if !strings.Contains(popShown(a), "Card saved") {
		t.Fatalf("the popup does not show \"Card saved\":\n%s", popShown(a))
	}
}

// AC52: the ex command opens the popup, with the three steps in its title.
func TestPopupOpensWithSteps(t *testing.T) {
	open := map[string]func(t *testing.T, a *App){
		":flashcard new": func(t *testing.T, a *App) { popOpen(t, a) },
		"palette entry": func(t *testing.T, a *App) {
			a.openCommandPalette()
			p, ok := a.overlay.(*palette)
			if !ok {
				t.Fatalf("overlay = %T, want the command palette", a.overlay)
			}
			for _, it := range p.items {
				if strings.EqualFold(it.label, "New flashcard") {
					a.overlay = nil
					p.onSelect(a, it)
					return
				}
			}
			t.Fatal("the palette has no \"New flashcard\" entry")
		},
	}
	for label, f := range open {
		t.Run(label, func(t *testing.T) {
			a, _ := popApp(t)
			f(t, a)
			if a.overlay == nil {
				t.Fatalf("no popup after %s", label)
			}
			lines := strings.Split(ansiStrip(a.overlay.render(a, a.width, a.height)), "\n")
			head := strings.Join(lines[:min(3, len(lines))], "\n")
			if !strings.Contains(head, "New flashcard") {
				t.Fatalf("the popup title lacks \"New flashcard\":\n%s", head)
			}
			ty, co, fi := strings.Index(head, "Type"), strings.Index(head, "Content"), strings.Index(head, "Fields")
			if ty < 0 || co < 0 || fi < 0 || !(ty < co && co < fi) {
				t.Errorf("the title does not show the steps Type, Content and Fields in order:\n%s", head)
			}
		})
	}
}

// AC53: the type list holds three types, and the last saved type is first.
func TestTypeListPutsLastTypeFirst(t *testing.T) {
	a, _ := popApp(t)
	popOpen(t, a)
	popChooseType(t, a, "cloze")
	popType(t, a, "The {{c1::cell}} divides")
	popSave(t, a)
	popSaved(t, a)
	popEsc(t, a)
	if a.overlay != nil {
		t.Fatalf("overlay = %T after Esc on the saved line, want none", a.overlay)
	}

	popOpen(t, a)
	lines := strings.Split(ansiStrip(a.overlay.render(a, a.width, a.height)), "\n")
	row := func(name string) int {
		for i, l := range lines[1:] { // the title is not a list row
			if strings.Contains(l, name) {
				return i
			}
		}
		return -1
	}
	c, b, r := row("cloze"), row("basic"), row("reversed")
	if c < 0 || b < 0 || r < 0 {
		t.Fatalf("the type list lacks a type (cloze %d, basic %d, reversed %d):\n%s", c, b, r, strings.Join(lines, "\n"))
	}
	if c > b || c > r {
		t.Errorf("cloze is not first in the type list (cloze %d, basic %d, reversed %d)", c, b, r)
	}
}

// AC54: Enter in the Front input moves the focus to the Back input.
func TestEnterInFrontGoesToBack(t *testing.T) {
	a, root := popApp(t)
	popOpen(t, a)
	popChooseType(t, a, "basic")
	popType(t, a, "Front text")
	popEnter(t, a)
	if got := popPages(t, root); len(got) != 0 {
		t.Fatalf("Enter in the front wrote %v", got)
	}
	popType(t, a, "Back text")
	popSave(t, a)
	popSaved(t, a)
	_, page := popOnlyPage(t, root)
	want := []string{"Front text", "?", "Back text"}
	if got := popLines(page); !slices.Equal(got[len(got)-3:], want) {
		t.Errorf("page body = %q, want the lines %q", got, want)
	}
}

// AC55: Enter in the Back input makes a new line, and the input takes Vim keys.
func TestEnterInBackAddsLine(t *testing.T) {
	a, root := popApp(t)
	a.prefs.VimMode = true
	popOpen(t, a)
	popChooseType(t, a, "basic")
	popType(t, a, "F")
	popEnter(t, a)
	popType(t, a, "ab")
	popEnter(t, a)
	popType(t, a, "cd")
	if got := popPages(t, root); len(got) != 0 {
		t.Fatalf("Enter in the back wrote %v", got)
	}
	// Vim keys: Esc leaves insert mode, and x deletes the last character.
	popEsc(t, a)
	if a.overlay == nil {
		t.Fatal("Esc in the Back input closed the popup in insert mode")
	}
	popPress(t, a, vim.R('x'))
	popSave(t, a)
	popSaved(t, a)
	_, page := popOnlyPage(t, root)
	want := []string{"F", "?", "ab", "c"}
	if got := popLines(page); !slices.Equal(got[len(got)-4:], want) {
		t.Errorf("page body = %q, want the lines %q", got, want)
	}
}

// AC56: Tab in the Back input and in the cloze Text input goes to Fields.
func TestTabInBackGoesToFields(t *testing.T) {
	t.Run("basic", func(t *testing.T) {
		a, root := popApp(t)
		popOpen(t, a)
		popBasic(t, a, "F", "B")
		popTab(t, a)
		popType(t, a, "zzz") // goes to the Fields input, not to the Back input
		popSave(t, a)
		popSaved(t, a)
		_, page := popOnlyPage(t, root)
		if got := popLines(page); got[len(got)-1] != "B" {
			t.Errorf("last page line = %q, want \"B\": the Tab did not leave the Back input", got[len(got)-1])
		}
	})
	t.Run("cloze", func(t *testing.T) {
		a, root := popApp(t)
		popOpen(t, a)
		popChooseType(t, a, "cloze")
		popType(t, a, "{{c1::x}} y")
		popTab(t, a)
		popType(t, a, "zzz")
		popSave(t, a)
		popSaved(t, a)
		_, page := popOnlyPage(t, root)
		if got := popLines(page); got[len(got)-1] != "{{c1::x}} y" {
			t.Errorf("last page line = %q, want the cloze text with no change", got[len(got)-1])
		}
	})
}

// AC57: "Make cloze" wraps the visual selection in the next free cloze mark.
func TestMakeClozeOnSelection(t *testing.T) {
	a, root := popApp(t)
	a.prefs.VimMode = true
	popOpen(t, a)
	popChooseType(t, a, "cloze")
	popType(t, a, "{{c1::a}} b")
	popEsc(t, a)                    // normal mode, the cursor is on "b"
	popPress(t, a, vim.R('v'))      // select "b"
	popPress(t, a, popMakeClozeKey) // run "Make cloze"
	popSave(t, a)
	popSaved(t, a)
	_, page := popOnlyPage(t, root)
	if got := popLines(page); got[len(got)-1] != "{{c1::a}} {{c2::b}}" {
		t.Errorf("cloze text = %q, want %q", got[len(got)-1], "{{c1::a}} {{c2::b}}")
	}
}

// AC58: Ctrl+S writes the page with the frontmatter and the three body lines.
func TestCtrlSWritesBasicPage(t *testing.T) {
	a, root := popApp(t)
	popOpen(t, a)
	popBasic(t, a, "F", "B")
	popSave(t, a)
	popSaved(t, a)
	rel, page := popOnlyPage(t, root)
	if rel != "flashcards/F.md" {
		t.Errorf("page path = %q, want flashcards/F.md", rel)
	}
	want := []string{"---", "flashcard: basic", "---", "F", "?", "B"}
	if got := popLines(page); !slices.Equal(got, want) {
		t.Errorf("page lines = %q, want %q", got, want)
	}
}

// AC58, with the field of the example. The Fields step is complete only
// after the step that builds it.
func TestCtrlSWritesBasicPageWithField(t *testing.T) {
	t.Skip("the Fields step of the popup comes in the next commit")
	a, root := popApp(t)
	popOpen(t, a)
	popBasic(t, a, "F", "B")
	popTab(t, a)
	popAddField(t, a, "field", "thermodynamics")
	popSave(t, a)
	popSaved(t, a)
	_, page := popOnlyPage(t, root)
	want := []string{"---", "flashcard: basic", "field: thermodynamics", "---", "F", "?", "B"}
	if got := popLines(page); !slices.Equal(got, want) {
		t.Errorf("page lines = %q, want %q", got, want)
	}
}

// AC59: Ctrl+S saves from the Type, Content and Fields steps.
func TestCtrlSSavesFromEachStep(t *testing.T) {
	steps := map[string]func(t *testing.T, a *App){
		"Content": func(t *testing.T, a *App) {},
		"Fields":  func(t *testing.T, a *App) { popTab(t, a) },
		"Type": func(t *testing.T, a *App) {
			popTab(t, a)
			for i := 0; i < 4; i++ {
				popShiftTab(t, a)
				if strings.Contains(popShown(a), "reversed") {
					return
				}
			}
			t.Fatal("Shift+Tab does not reach the Type step with content kept")
		},
	}
	for name, goTo := range steps {
		t.Run(name, func(t *testing.T) {
			a, root := popApp(t)
			popOpen(t, a)
			popBasic(t, a, "F", "B")
			goTo(t, a)
			popSave(t, a)
			popSaved(t, a)
			_, page := popOnlyPage(t, root)
			want := []string{"---", "flashcard: basic", "---", "F", "?", "B"}
			if got := popLines(page); !slices.Equal(got, want) {
				t.Errorf("page lines = %q, want %q", got, want)
			}
		})
	}
}

// AC60: Ctrl+E saves, closes the popup and opens the page in the full editor.
func TestCtrlEOpensFullEditor(t *testing.T) {
	a, root := popApp(t)
	popOpen(t, a)
	popBasic(t, a, "F", "B")
	popOpenEditor(t, a)
	popSettle(t, a)
	rel, page := popOnlyPage(t, root)
	if want := "---\nflashcard: basic\n---\nF\n?\nB\n"; strings.TrimRight(page, "\n")+"\n" != want {
		t.Errorf("page text = %q, want %q", page, want)
	}
	if a.overlay != nil {
		t.Errorf("overlay = %T after Ctrl+E, want none", a.overlay)
	}
	tab := a.activeTab()
	if tab == nil || tab.path != rel {
		got := "none"
		if tab != nil {
			got = tab.path
		}
		t.Errorf("active tab = %q, want the new page %q", got, rel)
	}
}

// AC61 through the popup: the fields keep the chosen order, and the values
// use the YAMLValue quoting. The page has no flashcard-id.
func TestPopupFieldOrderOnSave(t *testing.T) {
	t.Skip("the Fields step of the popup comes in the next commit")
	a, root := popApp(t)
	popOpen(t, a)
	popBasic(t, a, "F", "B")
	popTab(t, a)
	popAddField(t, a, "field", "physics")
	popAddField(t, a, "level", "a: b")
	popSave(t, a)
	popSaved(t, a)
	_, page := popOnlyPage(t, root)
	want := []string{"---", "flashcard: basic", "field: " + vault.YAMLValue("physics"), "level: " + vault.YAMLValue("a: b"), "---", "F", "?", "B"}
	if got := popLines(page); !slices.Equal(got, want) {
		t.Errorf("page lines = %q, want %q", got, want)
	}
	if strings.Contains(page, "flashcard-id") {
		t.Error("the new page holds a flashcard-id")
	}
}

// AC62, AC63 and AC64: the file name comes from the front or the cloze text.
func TestPopupFileNames(t *testing.T) {
	t.Run("long front and bad characters", func(t *testing.T) {
		a, root := popApp(t)
		front := strings.TrimSpace(strings.Repeat("alpha beta gamma ", 6))
		popOpen(t, a)
		popBasic(t, a, front, "B")
		popSave(t, a)
		popSaved(t, a)
		rel, _ := popOnlyPage(t, root)
		name := strings.TrimSuffix(filepath.Base(rel), ".md")
		if utf8.RuneCountInString(name) > 60 {
			t.Errorf("file name %q has %d characters, want at most 60", name, utf8.RuneCountInString(name))
		}
		if !strings.HasPrefix(front, name) || strings.HasSuffix(name, " ") || name == "" {
			t.Errorf("file name %q is not a prefix of the front %q", name, front)
		}
		if rest := front[len(name):]; !strings.HasPrefix(rest, " ") {
			t.Errorf("file name %q ends inside a word of the front", name)
		}
		if len(name) < 40 {
			t.Errorf("file name %q is cut too short", name)
		}
	})
	t.Run("characters a file name cannot hold", func(t *testing.T) {
		a, root := popApp(t)
		popOpen(t, a)
		popBasic(t, a, `What: is "a/b"?`, "B")
		popSave(t, a)
		popSaved(t, a)
		rel, _ := popOnlyPage(t, root)
		name := strings.TrimSuffix(filepath.Base(rel), ".md")
		if filepath.Dir(rel) != "flashcards" {
			t.Errorf("page path = %q, want the file at the top of flashcards/", rel)
		}
		if strings.ContainsAny(name, `/\:*?"<>|`) || name == "" {
			t.Errorf("file name %q holds a character that a file name cannot hold", name)
		}
		if !strings.Contains(name, "What") || !strings.Contains(name, "is") {
			t.Errorf("file name %q does not come from the front", name)
		}
	})
	t.Run("cloze text without marks", func(t *testing.T) {
		a, root := popApp(t)
		popOpen(t, a)
		popChooseType(t, a, "cloze")
		popType(t, a, "The {{c1::mitochondrion}} makes ATP")
		popSave(t, a)
		popSaved(t, a)
		rel, _ := popOnlyPage(t, root)
		if rel != "flashcards/The mitochondrion makes ATP.md" {
			t.Errorf("page path = %q, want %q", rel, "flashcards/The mitochondrion makes ATP.md")
		}
	})
	t.Run("a name in use", func(t *testing.T) {
		a, root := popApp(t)
		old := "---\nflashcard: basic\n---\nF\n?\nold back\n"
		fcWriteFile(t, root, "flashcards/F.md", old)
		popOpen(t, a)
		popBasic(t, a, "F", "B")
		popSave(t, a)
		popSaved(t, a)
		pages := popPages(t, root)
		if len(pages) != 2 {
			t.Fatalf("card pages = %v, want two", pages)
		}
		b, _ := os.ReadFile(filepath.Join(root, "flashcards", "F.md"))
		if string(b) != old {
			t.Errorf("F.md changed:\n%s", b)
		}
		for _, p := range pages {
			if p == "flashcards/F.md" {
				continue
			}
			nb, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
			if !strings.HasSuffix(strings.TrimSpace(string(nb)), "B") {
				t.Errorf("new page %s does not hold the new card:\n%s", p, nb)
			}
		}
	})
}

// AC65: an empty back gives the message, goes to the Back input and writes nothing.
func TestEmptyBackGoesToBack(t *testing.T) {
	a, root := popApp(t)
	popOpen(t, a)
	popChooseType(t, a, "basic")
	popType(t, a, "F")
	popEnter(t, a)
	popTab(t, a) // the Fields step, with an empty back
	popSave(t, a)
	popSettle(t, a)
	if !strings.Contains(popShown(a), "The back is empty.") {
		t.Errorf("no message \"The back is empty.\":\n%s", popShown(a))
	}
	if got := popPages(t, root); len(got) != 0 {
		t.Fatalf("an empty back wrote %v", got)
	}
	popType(t, a, "B") // must go to the Back input
	popSave(t, a)
	popSaved(t, a)
	_, page := popOnlyPage(t, root)
	if got := popLines(page); got[len(got)-1] != "B" {
		t.Errorf("last page line = %q, want \"B\": the popup did not go to the Back input", got[len(got)-1])
	}
}

// AC66: an empty front, or a cloze text with no cloze, goes to that step.
func TestEmptyFrontOrNoClozeGoesToStep(t *testing.T) {
	t.Run("empty front", func(t *testing.T) {
		a, root := popApp(t)
		popOpen(t, a)
		popSave(t, a) // at the Type step, with no content
		popSettle(t, a)
		if !strings.Contains(popShown(a), "The front is empty.") {
			t.Errorf("no message \"The front is empty.\":\n%s", popShown(a))
		}
		if got := popPages(t, root); len(got) != 0 {
			t.Fatalf("an empty front wrote %v", got)
		}
		popType(t, a, "F") // must go to the Front input
		popEnter(t, a)
		popType(t, a, "B")
		popSave(t, a)
		popSaved(t, a)
		_, page := popOnlyPage(t, root)
		want := []string{"---", "flashcard: basic", "---", "F", "?", "B"}
		if got := popLines(page); !slices.Equal(got, want) {
			t.Errorf("page lines = %q, want %q", got, want)
		}
	})
	t.Run("no cloze", func(t *testing.T) {
		a, root := popApp(t)
		popOpen(t, a)
		popChooseType(t, a, "cloze")
		popType(t, a, "plain text")
		popSave(t, a)
		popSettle(t, a)
		if !strings.Contains(popShown(a), "The text has no cloze.") {
			t.Errorf("no message \"The text has no cloze.\":\n%s", popShown(a))
		}
		if got := popPages(t, root); len(got) != 0 {
			t.Fatalf("a text with no cloze wrote %v", got)
		}
		popType(t, a, " {{c1::x}}")
		popSave(t, a)
		popSaved(t, a)
		_, page := popOnlyPage(t, root)
		if got := popLines(page); got[len(got)-1] != "plain text {{c1::x}}" {
			t.Errorf("cloze text = %q, want %q", got[len(got)-1], "plain text {{c1::x}}")
		}
	})
}

// AC67: a failed write keeps the popup and the content, and shows the error.
func TestWriteErrorKeepsPopup(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the root user can write in a read-only folder")
	}
	a, root := popApp(t)
	popOpen(t, a)
	popBasic(t, a, "F", "B")
	dir := filepath.Join(root, "flashcards")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	popSave(t, a)
	popSettle(t, a)
	if a.overlay == nil {
		t.Fatal("the popup closed after a failed write")
	}
	shown := strings.ToLower(popShown(a))
	if !a.messageErr && !strings.Contains(shown, "permission") && !strings.Contains(shown, "denied") {
		t.Errorf("no error shown after a failed write:\n%s", popShown(a))
	}
	if strings.Contains(popShown(a), "Card saved") {
		t.Error("the popup shows \"Card saved\" after a failed write")
	}

	// The content is still in the popup: a second save writes it.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	popSave(t, a)
	popSaved(t, a)
	_, page := popOnlyPage(t, root)
	want := []string{"---", "flashcard: basic", "---", "F", "?", "B"}
	if got := popLines(page); !slices.Equal(got, want) {
		t.Errorf("page lines after the retry = %q, want %q", got, want)
	}
}

// AC68: Esc with typed content asks, and "no" keeps the content.
func TestEscAsksToDiscard(t *testing.T) {
	a, root := popApp(t)
	popOpen(t, a)
	popChooseType(t, a, "basic")
	popType(t, a, "F")
	popEsc(t, a)
	c, ok := a.overlay.(*confirmDialog)
	if !ok {
		t.Fatalf("overlay = %T after Esc with content, want a confirmation", a.overlay)
	}
	if !strings.Contains(c.message, "Discard this card?") {
		t.Errorf("confirmation = %q, want \"Discard this card?\"", c.message)
	}
	popPress(t, a, vim.R('n'))
	if a.overlay == nil {
		t.Fatal("the popup closed after \"no\"")
	}
	if _, isConfirm := a.overlay.(*confirmDialog); isConfirm {
		t.Fatal("the confirmation stays after \"no\"")
	}
	popEnter(t, a)
	popType(t, a, "B")
	popSave(t, a)
	popSaved(t, a)
	_, page := popOnlyPage(t, root)
	want := []string{"---", "flashcard: basic", "---", "F", "?", "B"}
	if got := popLines(page); !slices.Equal(got, want) {
		t.Errorf("page lines = %q, want %q: \"no\" did not keep the content", got, want)
	}

	// "yes" closes the popup and writes nothing.
	a2, root2 := popApp(t)
	popOpen(t, a2)
	popChooseType(t, a2, "basic")
	popType(t, a2, "F")
	popEsc(t, a2)
	popPress(t, a2, vim.R('y'))
	if a2.overlay != nil {
		t.Errorf("overlay = %T after \"yes\", want none", a2.overlay)
	}
	if got := popPages(t, root2); len(got) != 0 {
		t.Errorf("a discarded card wrote %v", got)
	}
}

// AC69: a second Ctrl+S while the write runs writes no second page.
func TestSecondCtrlSDuringWriteIsIgnored(t *testing.T) {
	a, root := popApp(t)
	popOpen(t, a)
	popBasic(t, a, "F", "B")
	popSave(t, a)
	popSave(t, a) // before any queued command runs
	popSettle(t, a)
	popSave(t, a) // also after the write
	popSettle(t, a)
	if pages := popPages(t, root); len(pages) != 1 {
		t.Errorf("card pages = %v, want exactly one", pages)
	}
}

// AC70: the popup saves a card page when the state folder is read-only.
func TestPopupSavesWithReadOnlyStateFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the root user can write in a read-only folder")
	}
	a, root := popApp(t)
	state := filepath.Join(root, ".zennotes", "flashcards")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(state, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(state, 0o755) })

	popOpen(t, a)
	popBasic(t, a, "F", "B")
	popSave(t, a)
	popSaved(t, a)
	if a.messageErr {
		t.Errorf("error message after the save: %q", a.message)
	}
	if got := popPages(t, root); !slices.Equal(got, []string{"flashcards/F.md"}) {
		t.Errorf("card pages = %v, want flashcards/F.md", got)
	}
	entries, _ := os.ReadDir(state)
	if len(entries) != 0 {
		t.Errorf("the save wrote %d files in the state folder", len(entries))
	}
}

// AC81: Esc on the "Card saved" line closes the popup and writes no other file.
func TestEscAfterSavedClosesPopup(t *testing.T) {
	a, root := popApp(t)
	popOpen(t, a)
	popBasic(t, a, "F", "B")
	popSave(t, a)
	popSaved(t, a)
	before := popTree(t, root)
	popEsc(t, a)
	popSettle(t, a)
	if a.overlay != nil {
		t.Errorf("overlay = %T after Esc, want none", a.overlay)
	}
	after := popTree(t, root)
	if len(after) != len(before) {
		t.Errorf("Esc changed the files: before %d, after %d", len(before), len(after))
	}
	for p, text := range before {
		if after[p] != text {
			t.Errorf("file %s changed after Esc", p)
		}
	}
	if !bytes.Contains([]byte(before["flashcards/F.md"]), []byte("flashcard: basic")) {
		t.Errorf("the saved page is not in the vault:\n%s", before["flashcards/F.md"])
	}
}

// A keymap override of flashcards.makeCloze moves the action to the new key.
// The old key then goes back to Vim and does not wrap the selection.
func TestMakeClozeKeyIsRemappable(t *testing.T) {
	setup := func(t *testing.T) (*App, string) {
		a, root := popApp(t)
		a.keymap = keymaps.NewResolver(map[string]string{"flashcards.makeCloze": "K"})
		a.prefs.VimMode = true
		popOpen(t, a)
		popChooseType(t, a, "cloze")
		popType(t, a, "{{c1::a}} b")
		popEsc(t, a)
		popPress(t, a, vim.R('v'))
		return a, root
	}

	// The new key wraps the selection.
	a, root := setup(t)
	popPress(t, a, vim.R('K'))
	popSave(t, a)
	popSaved(t, a)
	_, page := popOnlyPage(t, root)
	got := popLines(page)
	if last := got[len(got)-1]; last != "{{c1::a}} {{c2::b}}" {
		t.Errorf("with the key K, cloze text = %q, want %q", last, "{{c1::a}} {{c2::b}}")
	}

	// The old key goes back to Vim: C changes the selected lines.
	a, _ = setup(t)
	popPress(t, a, vim.R('C'))
	p := a.overlay.(*flashcardPopup)
	if text := p.text.Text(); strings.Contains(text, "{{c") || strings.Contains(text, "b") {
		t.Errorf("after the remap, C left the text %q, want the selected line changed and no mark", text)
	}
	if p.text.Mode() != vim.ModeInsert {
		t.Errorf("after the remap, C left mode %v, want insert mode", p.text.Mode())
	}
}
