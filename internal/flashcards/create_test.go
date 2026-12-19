package flashcards

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// These tests check how a draft card becomes a card page and a file name.
// The popup and the CLI share this code. The tests need this surface in
// package flashcards:
//
//	// Field is one chosen field. A key that appears more than once in
//	// Draft.Fields makes a list value, in the order given.
//	type Field struct{ Key, Value string }
//
//	// Draft is the input of a new card. Type is "basic", "reversed" or
//	// "cloze". Front and Back are for basic and reversed. Text is for cloze.
//	type Draft struct {
//	    Type        string
//	    Front, Back string
//	    Text        string
//	    Fields      []Field
//	}
//
//	// Compose gives the file name without .md and the complete page text,
//	// frontmatter included. It reads and writes no file.
//	func Compose(d Draft) (title, page string, err error)
//
//	// Create writes the page in the card folder under a name that no page
//	// uses, and gives its vault-relative path. It writes no state file.
//	func Create(v *vault.Vault, d Draft) (rel string, err error)

// crSplit gives the frontmatter lines and the body of a composed page.
func crSplit(t *testing.T, page string) (front []string, body string) {
	t.Helper()
	lines := strings.Split(page, "\n")
	if len(lines) < 3 || lines[0] != "---" {
		t.Fatalf("the page has no frontmatter:\n%s", page)
	}
	for i := 1; i < len(lines); i++ {
		if lines[i] == "---" {
			return lines[1:i], strings.TrimSuffix(strings.Join(lines[i+1:], "\n"), "\n")
		}
	}
	t.Fatalf("the frontmatter has no end:\n%s", page)
	return nil, ""
}

func crCompose(t *testing.T, d Draft) (string, string) {
	t.Helper()
	title, page, err := Compose(d)
	if err != nil {
		t.Fatalf("Compose(%+v) gave an error: %v", d, err)
	}
	return title, page
}

func TestComposeBasicPage(t *testing.T) {
	title, page := crCompose(t, Draft{
		Type: "basic", Front: "F", Back: "B",
		Fields: []Field{{Key: "field", Value: "thermodynamics"}},
	})
	front, body := crSplit(t, page)
	if want := []string{"flashcard: basic", "field: thermodynamics"}; !reflect.DeepEqual(front, want) {
		t.Fatalf("frontmatter = %q, want %q", front, want)
	}
	if body != "F\n?\nB" {
		t.Fatalf("body = %q, want %q", body, "F\n?\nB")
	}
	if title != "F" {
		t.Fatalf("title = %q, want %q", title, "F")
	}
}

func TestComposeKeepsManyLinesInTheBack(t *testing.T) {
	_, page := crCompose(t, Draft{Type: "basic", Front: "F", Back: "line one\n\nline two"})
	_, body := crSplit(t, page)
	if body != "F\n?\nline one\n\nline two" {
		t.Fatalf("body = %q", body)
	}
}

func TestComposeReversedPageHasTheBasicBody(t *testing.T) {
	_, page := crCompose(t, Draft{Type: "reversed", Front: "F", Back: "B"})
	front, body := crSplit(t, page)
	if want := []string{"flashcard: reversed"}; !reflect.DeepEqual(front, want) {
		t.Fatalf("frontmatter = %q, want %q", front, want)
	}
	if body != "F\n?\nB" {
		t.Fatalf("body = %q, want %q", body, "F\n?\nB")
	}
}

func TestComposeClozePageHoldsTheText(t *testing.T) {
	text := "The {{c1::mitochondrion}} makes {{c2::ATP::a molecule}}"
	_, page := crCompose(t, Draft{Type: "cloze", Text: text})
	front, body := crSplit(t, page)
	if want := []string{"flashcard: cloze"}; !reflect.DeepEqual(front, want) {
		t.Fatalf("frontmatter = %q, want %q", front, want)
	}
	if body != text {
		t.Fatalf("body = %q, want %q", body, text)
	}
}

func TestComposeFieldOrderAndQuotes(t *testing.T) {
	_, page := crCompose(t, Draft{
		Type: "basic", Front: "F", Back: "B",
		Fields: []Field{
			{Key: "field", Value: "physics"},
			{Key: "level", Value: "exam"},
			{Key: "level", Value: "basics"},
			{Key: "source", Value: "week 3: heat"},
		},
	})
	front, _ := crSplit(t, page)
	want := []string{
		"flashcard: basic",
		"field: physics",
		"level: [exam, basics]",
		`source: "week 3: heat"`,
	}
	if !reflect.DeepEqual(front, want) {
		t.Fatalf("frontmatter = %q, want %q", front, want)
	}
	if strings.Contains(page, "flashcard-id") {
		t.Fatal("a new page must not hold a flashcard-id")
	}
}

func TestComposeKeepsFirstSeenKeyOrderWhenAKeyComesBack(t *testing.T) {
	_, page := crCompose(t, Draft{
		Type: "basic", Front: "F", Back: "B",
		Fields: []Field{
			{Key: "level", Value: "exam"},
			{Key: "field", Value: "physics"},
			{Key: "level", Value: "basics"},
		},
	})
	front, _ := crSplit(t, page)
	want := []string{"flashcard: basic", "level: [exam, basics]", "field: physics"}
	if !reflect.DeepEqual(front, want) {
		t.Fatalf("frontmatter = %q, want %q", front, want)
	}
}

func TestComposedPageParsesBack(t *testing.T) {
	fields := []Field{
		{Key: "field", Value: "physics"},
		{Key: "level", Value: "exam"},
		{Key: "level", Value: "x: y"},
		{Key: "note", Value: "has # hash"},
	}
	wantFields := map[string][]string{
		"field": {"physics"},
		"level": {"exam", "x: y"},
		"note":  {"has # hash"},
	}
	cases := []struct {
		name  string
		draft Draft
		cards []Card
	}{
		{"basic", Draft{Type: "basic", Front: "Front", Back: "Back\nmore"},
			[]Card{{Key: "front", Front: "Front", Back: "Back\nmore"}}},
		{"reversed", Draft{Type: "reversed", Front: "Front", Back: "Back"},
			[]Card{{Key: "front", Front: "Front", Back: "Back"}, {Key: "back", Front: "Back", Back: "Front"}}},
		{"cloze", Draft{Type: "cloze", Text: "A {{c1::b}} and {{c2::c}}"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.draft.Fields = fields
			title, page := crCompose(t, c.draft)
			p := ParsePage(title+".md", page)
			if p.Problem != "" {
				t.Fatalf("the page has a problem: %q\n%s", p.Problem, page)
			}
			if !p.IsCard || p.Type != c.draft.Type {
				t.Fatalf("IsCard = %v, Type = %q, want a %s card page", p.IsCard, p.Type, c.draft.Type)
			}
			if !reflect.DeepEqual(p.Fields, wantFields) {
				t.Fatalf("Fields = %v, want %v", p.Fields, wantFields)
			}
			if c.cards != nil && !reflect.DeepEqual(p.Cards, c.cards) {
				t.Fatalf("Cards = %+v, want %+v", p.Cards, c.cards)
			}
			if c.name == "cloze" {
				if len(p.Cards) != 2 || p.Cards[0].Key != "c1" || p.Cards[1].Key != "c2" {
					t.Fatalf("Cards = %+v, want the keys c1 and c2", p.Cards)
				}
			}
			if p.ID != "" || p.Suspended {
				t.Fatalf("ID = %q, Suspended = %v, want a plain new page", p.ID, p.Suspended)
			}
		})
	}
}

func TestComposeRefusesKeysThatBreakTheParse(t *testing.T) {
	for _, key := range []string{"flashcard", "flashcard-id", "flashcard-suspended", "flashcard-x", "tags", "folder", "my key", ""} {
		_, _, err := Compose(Draft{
			Type: "basic", Front: "F", Back: "B",
			Fields: []Field{{Key: key, Value: "v"}},
		})
		if err == nil {
			t.Errorf("Compose accepted the field key %q", key)
		}
	}
}

func TestFileNameFromLongFront(t *testing.T) {
	// Six words of 9 characters and 5 spaces are 59 characters. The next
	// word would end at 69.
	front := strings.TrimSpace(strings.Repeat("abcdefghi ", 10))
	title, _ := crCompose(t, Draft{Type: "basic", Front: front, Back: "B"})
	want := strings.TrimSpace(strings.Repeat("abcdefghi ", 6))
	if title != want {
		t.Fatalf("title = %q (%d characters), want %q", title, len(title), want)
	}
}

func TestFileNameNeverPassesSixtyCharacters(t *testing.T) {
	cases := []string{
		strings.Repeat("word ", 40),
		strings.Repeat("x", 200),
		strings.Repeat("é", 100),
		strings.Repeat("ab ", 30) + "end",
	}
	for _, front := range cases {
		title, _ := crCompose(t, Draft{Type: "basic", Front: front, Back: "B"})
		if n := len([]rune(title)); n == 0 || n > 60 {
			t.Errorf("front of %d runes gave a title of %d runes: %q", len([]rune(front)), n, title)
		}
		if title != strings.TrimSpace(title) {
			t.Errorf("title %q has a space at an end", title)
		}
	}
}

func TestFileNameLeavesOutBadCharacters(t *testing.T) {
	title, _ := crCompose(t, Draft{Type: "basic", Front: "What is a/b: the \"ratio\"? <x> | y\\z *", Back: "B"})
	if strings.ContainsAny(title, "/\\:*?\"<>|\n") {
		t.Fatalf("title %q holds a character that a file name cannot hold", title)
	}
	if !strings.Contains(title, "ratio") || !strings.HasPrefix(title, "What is") {
		t.Fatalf("title %q lost its words", title)
	}
}

func TestFileNameFromFrontWithManyLinesStaysOnOneLine(t *testing.T) {
	title, _ := crCompose(t, Draft{Type: "reversed", Front: "Line one\nline two", Back: "B"})
	if strings.ContainsAny(title, "\r\n") {
		t.Fatalf("title %q holds a line break", title)
	}
}

func TestFileNameFromClozeText(t *testing.T) {
	title, _ := crCompose(t, Draft{Type: "cloze", Text: "The {{c1::mitochondrion}} makes ATP"})
	if title != "The mitochondrion makes ATP" {
		t.Fatalf("title = %q, want %q", title, "The mitochondrion makes ATP")
	}
	title, _ = crCompose(t, Draft{Type: "cloze", Text: "{{c1::ATP::a molecule}} is made in {{c2::cells}}"})
	if title != "ATP is made in cells" {
		t.Fatalf("title = %q, want %q (no marks, no hint)", title, "ATP is made in cells")
	}
}

func TestComposeRefusesEmptyParts(t *testing.T) {
	_, _, err := Compose(Draft{Type: "basic", Front: "F"})
	if err == nil || err.Error() != "The back is empty." {
		t.Fatalf("empty back: err = %v, want %q", err, "The back is empty.")
	}
	_, _, err = Compose(Draft{Type: "reversed", Front: "F", Back: "  \n "})
	if err == nil || err.Error() != "The back is empty." {
		t.Fatalf("blank back: err = %v, want %q", err, "The back is empty.")
	}

	problems := map[string]Draft{
		"empty basic front":    {Type: "basic", Back: "B"},
		"empty reversed front": {Type: "reversed", Front: " ", Back: "B"},
		"cloze with no cloze":  {Type: "cloze", Text: "Plain text"},
		"empty cloze text":     {Type: "cloze"},
		"unknown type":         {Type: "quiz", Front: "F", Back: "B"},
		"no type":              {Front: "F", Back: "B"},
	}
	seen := map[string]string{}
	for name, d := range problems {
		_, _, err := Compose(d)
		if err == nil || err.Error() == "" {
			t.Errorf("%s: Compose gave no error", name)
			continue
		}
		if err.Error() == "The back is empty." {
			t.Errorf("%s: the error names the back, not this problem", name)
		}
		seen[name] = err.Error()
	}
	if seen["empty basic front"] == seen["cloze with no cloze"] {
		t.Errorf("an empty front and a cloze with no cloze give the same message: %q", seen["empty basic front"])
	}
}

func TestComposeIgnoresTheTextOfAnotherType(t *testing.T) {
	_, page := crCompose(t, Draft{Type: "basic", Front: "F", Back: "B", Text: "{{c1::x}}"})
	_, body := crSplit(t, page)
	if body != "F\n?\nB" {
		t.Fatalf("body = %q, want the basic body only", body)
	}
}

func crList(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			names = append(names, filepath.ToSlash(rel))
		}
		return nil
	})
	return names
}

func TestCreateWritesThePageInTheCardFolder(t *testing.T) {
	v, root := scVault(t)
	d := Draft{
		Type: "basic", Front: "F", Back: "B",
		Fields: []Field{{Key: "field", Value: "thermodynamics"}},
	}
	rel, err := Create(v, d)
	if err != nil {
		t.Fatal(err)
	}
	if rel != "flashcards/F.md" {
		t.Fatalf("rel = %q, want %q", rel, "flashcards/F.md")
	}
	data, err := os.ReadFile(filepath.Join(root, "flashcards", "F.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, want := crCompose(t, d)
	if string(data) != want {
		t.Fatalf("file = %q, want the composed page %q", data, want)
	}
	if got := crList(t, filepath.Join(root, ".zennotes", "flashcards")); len(got) != 0 {
		t.Fatalf("Create wrote state files: %v", got)
	}
}

func TestCreateDoesNotOverwrite(t *testing.T) {
	v, root := scVault(t)
	const old = "---\nflashcard: basic\n---\nOld\n?\nOld back\n"
	scWrite(t, root, "flashcards/F.md", old)

	rel, err := Create(v, Draft{Type: "basic", Front: "F", Back: "B"})
	if err != nil {
		t.Fatal(err)
	}
	if rel == "flashcards/F.md" {
		t.Fatal("Create reused the name of an existing page")
	}
	if !strings.HasPrefix(rel, "flashcards/") || !strings.HasSuffix(rel, ".md") {
		t.Fatalf("rel = %q, want a page in flashcards/", rel)
	}
	data, err := os.ReadFile(filepath.Join(root, "flashcards", "F.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != old {
		t.Fatalf("F.md changed: %q", data)
	}
	created, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	if p := ParsePage(rel, string(created)); p.Problem != "" || len(p.Cards) != 1 || p.Cards[0].Back != "B" {
		t.Fatalf("the new page is wrong: %+v", p)
	}
}

func TestCreateRefusesAnEmptyBackAndWritesNothing(t *testing.T) {
	v, root := scVault(t)
	_, err := Create(v, Draft{Type: "basic", Front: "F"})
	if err == nil || err.Error() != "The back is empty." {
		t.Fatalf("err = %v, want %q", err, "The back is empty.")
	}
	if got := crList(t, filepath.Join(root, "flashcards")); len(got) != 0 {
		t.Fatalf("Create wrote files: %v", got)
	}
}
