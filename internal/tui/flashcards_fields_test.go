package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/search"
	"github.com/ZenNotes/tui/internal/vim"
)

// The tests in this file use the helpers of flashcards_popup_test.go. They
// use only keys and screen text. A list row shows its name and its count on
// one line, for example "field  4".

// fldCardPage writes one card page with the frontmatter lines and a body.
func fldCardPage(t testing.TB, root, name, front, body string) {
	t.Helper()
	text := "---\nflashcard: basic\n" + front + "---\n" + body
	p := filepath.Join(root, "flashcards", name+".md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fldPage writes a card page with the one field line and a plain body.
func fldPage(t testing.TB, root, name, front string) {
	t.Helper()
	fldCardPage(t, root, name, front, "Q\n?\nA\n")
}

// fldOpenFields opens the popup, fills a basic card and goes to the Fields
// step with Tab.
func fldOpenFields(t testing.TB, a *App) {
	t.Helper()
	popOpen(t, a)
	popBasic(t, a, "F", "B")
	popTab(t, a)
	popSettle(t, a)
}

// fldCount finds the row of a list that shows the name and then a count.
func fldCount(shown, name string) (int, bool) {
	re := regexp.MustCompile(`(?:^|[\s│▸(])` + regexp.QuoteMeta(name) + `\s+\(?(\d+)\)?(?:[\s│)]|$)`)
	for _, line := range strings.Split(shown, "\n") {
		if m := re.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n, true
		}
	}
	return 0, false
}

// fldWantCount fails when the list does not show the name with the count.
func fldWantCount(t *testing.T, shown, name string, want int) {
	t.Helper()
	got, ok := fldCount(shown, name)
	if !ok {
		t.Errorf("the list has no row %q with a count:\n%s", name, shown)
		return
	}
	if got != want {
		t.Errorf("count of %q = %d, want %d", name, got, want)
	}
}

// fldNoRow fails when the list shows a row for the name with a count.
func fldNoRow(t *testing.T, shown, name string) {
	t.Helper()
	if n, ok := fldCount(shown, name); ok {
		t.Errorf("the list shows a row %q with the count %d, want none:\n%s", name, n, shown)
	}
}

// fldSavedPage saves the popup and gives the lines of the one card page.
func fldSavedPage(t *testing.T, a *App, root string) []string {
	t.Helper()
	before := popPages(t, root)
	popSave(t, a)
	popSaved(t, a)
	for _, p := range popPages(t, root) {
		if slices.Contains(before, p) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		return popLines(string(b))
	}
	t.Fatal("the save made no new card page")
	return nil
}

// AC71: the key list shows the keys of the card pages with their counts,
// the most used first. A note outside flashcards/ does not count.
func TestFieldsKeyListCounts(t *testing.T) {
	a, root := popApp(t)
	for i, v := range []string{"thermodynamics", "thermodynamics", "thermodynamics"} {
		fldPage(t, root, fmt.Sprintf("t%d", i), "field: "+v+"\n")
	}
	fldPage(t, root, "b1", "field: biology\n")
	fldPage(t, root, "e1", "level: exam\n")
	fldPage(t, root, "e2", "level: exam\n")
	if err := os.WriteFile(filepath.Join(root, "other.md"), []byte("---\ntopic: other\n---\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fldOpenFields(t, a)
	shown := popShown(a)
	fldWantCount(t, shown, "field", 4)
	fldWantCount(t, shown, "level", 2)
	if fldRow(shown, "field") > fldRow(shown, "level") {
		t.Errorf("the key level comes before the key field:\n%s", shown)
	}
	if strings.Contains(shown, "topic") {
		t.Errorf("the key list shows topic of a note outside flashcards/:\n%s", shown)
	}
	fldNoRow(t, shown, "flashcard")
	if regexp.MustCompile(`flashcard-\w+`).MatchString(shown) {
		t.Errorf("the key list shows a flashcard-* key:\n%s", shown)
	}
}

// AC72: the keys tags and folder, and inline tags, are not fields.
func TestFieldsLeaveOutTagsAndFolder(t *testing.T) {
	a, root := popApp(t)
	fldCardPage(t, root, "p1", "tags: [exam]\nfield: physics\n", "Q #exam\n?\nA\n")
	fldCardPage(t, root, "p2", "folder: physics\nfield: physics\n", "Q #exam\n?\nA\n")
	fldOpenFields(t, a)
	shown := popShown(a)
	fldWantCount(t, shown, "field", 2)
	fldNoRow(t, shown, "tags")
	fldNoRow(t, shown, "folder")
	if strings.Contains(shown, "exam") {
		t.Errorf("the key list shows exam:\n%s", shown)
	}
	popType(t, a, "field")
	popEnter(t, a) // choose the key field, the value list shows
	shown = popShown(a)
	if !strings.Contains(shown, "physics") {
		t.Fatalf("the value list does not show physics:\n%s", shown)
	}
	if strings.Contains(shown, "exam") {
		t.Errorf("the value list shows exam:\n%s", shown)
	}
}

// AC73: typed text filters the keys with the fuzzy match of the other popups.
func TestFieldsFuzzyKeyMatch(t *testing.T) {
	if search.Fuzzy("lvl", "level") <= 0 || search.Fuzzy("lvl", "field") > 0 || search.Fuzzy("lvl", "topic") > 0 {
		t.Fatal("the precondition of the test fails: lvl must match only level")
	}
	a, root := popApp(t)
	fldPage(t, root, "p1", "field: physics\nlevel: exam\ntopic: heat\n")
	fldOpenFields(t, a)
	shown := popShown(a)
	for _, k := range []string{"field", "level", "topic"} {
		if _, ok := fldCount(shown, k); !ok {
			t.Fatalf("before the filter the key list has no row %q:\n%s", k, shown)
		}
	}
	popType(t, a, "lvl")
	shown = popShown(a)
	fldWantCount(t, shown, "level", 1)
	fldNoRow(t, shown, "field")
	fldNoRow(t, shown, "topic")
}

// AC74: the values of a key merge in any case. The first spelling stays.
func TestFieldsValueListMergesCase(t *testing.T) {
	a, root := popApp(t)
	fldPage(t, root, "a1", "field: thermodynamics\n")
	fldPage(t, root, "a2", "field: thermodynamics\n")
	fldPage(t, root, "b1", "field: Thermodynamics\n")
	fldPage(t, root, "c1", "field: biology\n")
	fldOpenFields(t, a)
	popType(t, a, "field")
	popEnter(t, a)
	shown := popShown(a)
	fldWantCount(t, shown, "thermodynamics", 3)
	fldWantCount(t, shown, "biology", 1)
	if strings.Contains(shown, "Thermodynamics") {
		t.Errorf("the value list shows a second spelling Thermodynamics:\n%s", shown)
	}
	popType(t, a, "thermo")
	popEnter(t, a) // choose the value
	if shown = popShown(a); !strings.Contains(shown, "field: thermodynamics") {
		t.Errorf("the chosen fields do not show %q:\n%s", "field: thermodynamics", shown)
	}
	if got := fldSavedPage(t, a, root); !slices.Contains(got, "field: thermodynamics") {
		t.Errorf("page lines = %q, want the line %q", got, "field: thermodynamics")
	}
}

// AC75: a new key and a new value make a chosen field.
func TestAddNewFieldAndValue(t *testing.T) {
	a, root := popApp(t)
	fldOpenFields(t, a)
	popType(t, a, "topic")
	if shown := popShown(a); !strings.Contains(shown, "+ Add the new field") {
		t.Fatalf("the list has no row \"+ Add the new field\":\n%s", shown)
	}
	popEnter(t, a)
	popType(t, a, "heat")
	if shown := popShown(a); !strings.Contains(shown, "+ Add the new value") {
		t.Fatalf("the list has no row \"+ Add the new value\":\n%s", shown)
	}
	popEnter(t, a)
	if shown := popShown(a); !strings.Contains(shown, "topic: heat") {
		t.Errorf("the chosen fields do not show %q:\n%s", "topic: heat", shown)
	}
	want := []string{"---", "flashcard: basic", "topic: heat", "---", "F", "?", "B"}
	if got := fldSavedPage(t, a, root); !slices.Equal(got, want) {
		t.Errorf("page lines = %q, want %q", got, want)
	}
}

// AC76: a key chosen a second time makes a list.
func TestSecondValueMakesList(t *testing.T) {
	a, root := popApp(t)
	fldOpenFields(t, a)
	popAddField(t, a, "topic", "heat")
	popAddField(t, a, "topic", "entropy")
	want := []string{"---", "flashcard: basic", "topic: [heat, entropy]", "---", "F", "?", "B"}
	if got := fldSavedPage(t, a, root); !slices.Equal(got, want) {
		t.Errorf("page lines = %q, want %q", got, want)
	}
}

// AC77: a key that is not valid shows a message and adds nothing.
func TestInvalidKeyRefused(t *testing.T) {
	for _, key := range []string{"flashcard-id", "flashcard-x", "flashcard", "my key"} {
		t.Run(key, func(t *testing.T) {
			a, root := popApp(t)
			fldOpenFields(t, a)
			popType(t, a, key)
			popEnter(t, a)
			shown := popShown(a)
			if !strings.Contains(strings.ToLower(shown), "valid") {
				t.Errorf("the popup does not say that the key is not valid:\n%s", shown)
			}
			if strings.Contains(shown, key+":") {
				t.Errorf("the chosen fields show the key %q:\n%s", key, shown)
			}
			want := []string{"---", "flashcard: basic", "---", "F", "?", "B"}
			if got := fldSavedPage(t, a, root); !slices.Equal(got, want) {
				t.Errorf("page lines = %q, want %q", got, want)
			}
		})
	}
}

// AC162: the keys tags and folder get a short message and add nothing.
func TestTagsAndFolderKeysRefused(t *testing.T) {
	for _, key := range []string{"tags", "folder"} {
		t.Run(key, func(t *testing.T) {
			a, root := popApp(t)
			fldOpenFields(t, a)
			popType(t, a, key)
			popEnter(t, a)
			shown := popShown(a)
			want := "zn does not use the key " + key + " for fields."
			if !strings.Contains(shown, want) {
				t.Errorf("the popup does not show %q:\n%s", want, shown)
			}
			if strings.Contains(shown, key+":") {
				t.Errorf("the chosen fields show the key %q:\n%s", key, shown)
			}
			wantPage := []string{"---", "flashcard: basic", "---", "F", "?", "B"}
			if got := fldSavedPage(t, a, root); !slices.Equal(got, wantPage) {
				t.Errorf("page lines = %q, want %q", got, wantPage)
			}
		})
	}
}

// AC78: Backspace on an empty input removes the last chosen field.
func TestBackspaceRemovesLastField(t *testing.T) {
	a, root := popApp(t)
	fldOpenFields(t, a)
	popAddField(t, a, "field", "physics")
	popAddField(t, a, "level", "exam")
	popPress(t, a, vim.Key{Name: "backspace"})
	shown := popShown(a)
	if !strings.Contains(shown, "field: physics") {
		t.Errorf("the first field went away:\n%s", shown)
	}
	if strings.Contains(shown, "level: exam") {
		t.Errorf("the last field stays after Backspace:\n%s", shown)
	}
	want := []string{"---", "flashcard: basic", "field: physics", "---", "F", "?", "B"}
	if got := fldSavedPage(t, a, root); !slices.Equal(got, want) {
		t.Errorf("page lines = %q, want %q", got, want)
	}
}

// AC79: Shift+Tab on an empty input goes back one step and keeps the
// content and the chosen fields.
func TestShiftTabGoesBack(t *testing.T) {
	a, root := popApp(t)
	fldPage(t, root, "p1", "field: physics\n")
	fldOpenFields(t, a)
	popAddField(t, a, "level", "exam")
	popShiftTab(t, a)
	if shown := popShown(a); !strings.Contains(shown, "Back") || strings.Contains(shown, "level: exam") {
		t.Errorf("the popup is not at the Content step:\n%s", shown)
	}
	popTab(t, a)
	if shown := popShown(a); !strings.Contains(shown, "level: exam") {
		t.Errorf("the chosen field is lost after the way back:\n%s", shown)
	}
	popSave(t, a)
	popSaved(t, a)
	pages := popPages(t, root)
	var made string
	for _, p := range pages {
		if p != "flashcards/p1.md" {
			made = p
		}
	}
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(made)))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"---", "flashcard: basic", "level: exam", "---", "F", "?", "B"}
	if got := popLines(string(b)); !slices.Equal(got, want) {
		t.Errorf("page lines = %q, want %q", got, want)
	}
}

// AC80: "Add another card with the same fields" opens the Content step
// with the same type and the same fields, and with empty text.
func TestAddAnotherWithSameFields(t *testing.T) {
	a, root := popApp(t)
	popOpen(t, a)
	popChooseType(t, a, "cloze")
	popType(t, a, "{{c1::first}} text")
	popTab(t, a)
	popSettle(t, a)
	popAddField(t, a, "field", "biology")
	popSave(t, a)
	popSaved(t, a)
	popEnter(t, a) // "Add another card with the same fields"
	shown := popShown(a)
	if !strings.Contains(shown, "Text") || strings.Contains(shown, "first") {
		t.Fatalf("the popup is not at the Content step with empty text:\n%s", shown)
	}
	popType(t, a, "{{c1::second}} text")
	popTab(t, a)
	popSettle(t, a)
	if shown = popShown(a); !strings.Contains(shown, "field: biology") {
		t.Errorf("the chosen fields do not show %q:\n%s", "field: biology", shown)
	}
	popSave(t, a)
	popSaved(t, a)
	pages := popPages(t, root)
	if len(pages) != 2 {
		t.Fatalf("card pages = %v, want two", pages)
	}
	for _, p := range pages {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		lines := popLines(string(b))
		if len(lines) < 4 || lines[1] != "flashcard: cloze" || lines[2] != "field: biology" {
			t.Errorf("page %s lines = %q, want type cloze and field: biology", p, lines)
		}
	}
}

// AC157 popup part: 10,000 card pages and one key with 1,000 values. The
// lists render in a bounded height and the filter works.
func TestFieldsListsStayUsableWithLargeIndex(t *testing.T) {
	if testing.Short() {
		t.Skip("the large index takes a long time to write")
	}
	a, root := popApp(t)
	for i := 0; i < 10000; i++ {
		fldPage(t, root, fmt.Sprintf("c%05d", i), fmt.Sprintf("field: value%04d\nlevel: l%d\n", i%1000, i%3))
	}
	start := time.Now()
	fldOpenFields(t, a)
	shown := popShown(a)
	fldWantCount(t, shown, "field", 10000)
	fldWantCount(t, shown, "level", 10000)
	popType(t, a, "field")
	popEnter(t, a)
	shown = popShown(a)
	if got := strings.Count(ansiStrip(a.overlay.render(a, a.width, a.height)), "\n") + 1; got > a.height {
		t.Errorf("the popup has %d lines, want at most %d", got, a.height)
	}
	if !strings.Contains(shown, "value0") {
		t.Fatalf("the value list shows no value:\n%s", shown)
	}
	popType(t, a, "value0999")
	shown = popShown(a)
	fldWantCount(t, shown, "value0999", 10)
	if strings.Contains(shown, "value0001") {
		t.Errorf("the filter keeps value0001:\n%s", shown)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("the Fields step took %v with a large index, want less than 20 s", d)
	}
}

// fldRow gives the line number of the row of a name, or -1.
func fldRow(shown, name string) int {
	re := regexp.MustCompile(`(?:^|[\s│▸(])` + regexp.QuoteMeta(name) + `\s+\(?\d+\)?(?:[\s│)]|$)`)
	for i, line := range strings.Split(shown, "\n") {
		if re.MatchString(line) {
			return i
		}
	}
	return -1
}
