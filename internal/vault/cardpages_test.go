package vault

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The tests in this file use the card page API of the vault. The API takes
// and gives vault-relative paths with forward slashes, as the note API does.
//
//	ListCardPages() ([]string, error)
//	ReadCardPage(rel string) (string, error)
//	WriteCardPage(rel, text string) error
//	CreateCardPage(subpath, title, text string) (string, error)
//	RenameCardPage(rel, title string) (string, error)
//	TrashCardPage(rel string) (string, error)
//	MoveNoteToCardFolder(rel, cardType string) (string, error)
//	MoveCardPageToInbox(rel string) (string, error)
//	InsertFrontmatterLine(text, line string) string

const cardEnabled = `{"primaryNotesLocation":"inbox","flashcards":{"enabled":true}}`

func readFileT(t *testing.T, abs string) string {
	t.Helper()
	b, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func fileExists(abs string) bool {
	_, err := os.Lstat(abs)
	return err == nil
}

// The card page file API lists pages at any depth, skips dot folders and
// files that are not Markdown, and reads and writes only inside the card
// folder.
func TestCardPageReadWriteStaysInCardFolder(t *testing.T) {
	v, root := cardVault(t, cardEnabled, map[string]string{
		"flashcards/A.md":            "---\nflashcard: basic\n---\nA\n?\nB\n",
		"flashcards/Sub/Deep/C.md":   "---\nflashcard: basic\n---\nC\n?\nD\n",
		"flashcards/.hidden/E.md":    "---\nflashcard: basic\n---\nE\n?\nF\n",
		"flashcards/readme.txt":      "not a page",
		"inbox/Note.md":              "# Note\n",
		".zennotes/secret.md":        "secret",
		"flashcardsX/Other.md":       "other",
		"outside.md":                 "outside",
		"trash/Gone.md":              "gone",
		"flashcards/Sub/.dot/Hid.md": "hid",
	})

	t.Run("list finds pages at any depth and skips dot folders", func(t *testing.T) {
		got, err := v.ListCardPages()
		if err != nil {
			t.Fatalf("ListCardPages returned an error: %v", err)
		}
		want := []string{"flashcards/A.md", "flashcards/Sub/Deep/C.md"}
		gotSorted := append([]string{}, got...)
		sortStrings(gotSorted)
		if !reflect.DeepEqual(gotSorted, want) {
			t.Fatalf("ListCardPages = %v, want %v", got, want)
		}
	})

	t.Run("read gives the page text", func(t *testing.T) {
		got, err := v.ReadCardPage("flashcards/Sub/Deep/C.md")
		if err != nil {
			t.Fatal(err)
		}
		if got != "---\nflashcard: basic\n---\nC\n?\nD\n" {
			t.Fatalf("ReadCardPage = %q", got)
		}
	})

	t.Run("write replaces the text under the card folder", func(t *testing.T) {
		const next = "---\nflashcard: basic\n---\nA2\n?\nB2\n"
		if err := v.WriteCardPage("flashcards/A.md", next); err != nil {
			t.Fatal(err)
		}
		if got := readFileT(t, filepath.Join(root, "flashcards", "A.md")); got != next {
			t.Fatalf("file text = %q, want %q", got, next)
		}
	})

	t.Run("write may make a new page in a new sub-folder", func(t *testing.T) {
		if err := v.WriteCardPage("flashcards/New/Z.md", "z\n"); err != nil {
			t.Fatal(err)
		}
		if got := readFileT(t, filepath.Join(root, "flashcards", "New", "Z.md")); got != "z\n" {
			t.Fatalf("file text = %q", got)
		}
	})

	for _, bad := range []string{
		"inbox/Note.md",
		".zennotes/secret.md",
		"flashcardsX/Other.md",
		"outside.md",
		"../outside.md",
		"flashcards/../outside.md",
		"flashcards/../inbox/Note.md",
		"/etc/passwd",
		"trash/Gone.md",
	} {
		bad := bad
		t.Run("refuses "+bad, func(t *testing.T) {
			before := map[string]string{}
			for _, rel := range []string{"inbox/Note.md", ".zennotes/secret.md", "flashcardsX/Other.md", "outside.md", "trash/Gone.md"} {
				before[rel] = readFileT(t, filepath.Join(root, filepath.FromSlash(rel)))
			}
			if _, err := v.ReadCardPage(bad); err == nil {
				t.Errorf("ReadCardPage(%q) gave no error", bad)
			}
			if err := v.WriteCardPage(bad, "changed"); err == nil {
				t.Errorf("WriteCardPage(%q) gave no error", bad)
			}
			for rel, want := range before {
				if got := readFileT(t, filepath.Join(root, filepath.FromSlash(rel))); got != want {
					t.Errorf("%s changed to %q", rel, got)
				}
			}
		})
	}
}

// A rename keeps the page in its own sub-folder, under the card folder, and
// leaves the state file of the page as it is.
func TestRenameCardPageKeepsFolder(t *testing.T) {
	const state = `{"version":1,"id":"fc-aaaaaaaaaa","cards":{"front":{"due":"2026-01-02T03:04:05Z"}}}`
	v, root := cardVault(t, cardEnabled, map[string]string{
		"flashcards/Sub/Old.md":                   "---\nflashcard: basic\nflashcard-id: fc-aaaaaaaaaa\n---\nQ\n?\nA\n",
		".zennotes/flashcards/fc-aaaaaaaaaa.json": state,
	})
	got, err := v.RenameCardPage("flashcards/Sub/Old.md", "New name")
	if err != nil {
		t.Fatalf("RenameCardPage returned an error: %v", err)
	}
	if got != "flashcards/Sub/New name.md" {
		t.Fatalf("RenameCardPage = %q, want %q", got, "flashcards/Sub/New name.md")
	}
	if fileExists(filepath.Join(root, "flashcards", "Sub", "Old.md")) {
		t.Error("the old file still exists")
	}
	if !strings.Contains(readFileT(t, filepath.Join(root, "flashcards", "Sub", "New name.md")), "flashcard-id: fc-aaaaaaaaaa") {
		t.Error("the new file lost its text")
	}
	if got := readFileT(t, filepath.Join(root, ".zennotes", "flashcards", "fc-aaaaaaaaaa.json")); got != state {
		t.Errorf("the state file changed: %q", got)
	}
	if _, err := v.RenameCardPage("inbox/Note.md", "X"); err == nil {
		t.Error("RenameCardPage accepted a path outside the card folder")
	}
}

// A page in trash is out of the card folder, and its state file stays.
func TestTrashCardPage(t *testing.T) {
	const state = `{"version":1,"id":"fc-bbbbbbbbbb","cards":{}}`
	v, root := cardVault(t, cardEnabled, map[string]string{
		"flashcards/Sub/T.md":                     "---\nflashcard: basic\nflashcard-id: fc-bbbbbbbbbb\n---\nQ\n?\nA\n",
		".zennotes/flashcards/fc-bbbbbbbbbb.json": state,
	})
	got, err := v.TrashCardPage("flashcards/Sub/T.md")
	if err != nil {
		t.Fatalf("TrashCardPage returned an error: %v", err)
	}
	if folder, ok := v.FolderOf(got); !ok || folder != FolderTrash {
		t.Fatalf("the page %q is not in trash (folder %q, ok %v)", got, folder, ok)
	}
	if !fileExists(filepath.Join(root, filepath.FromSlash(got))) {
		t.Errorf("no file at %q", got)
	}
	if fileExists(filepath.Join(root, "flashcards", "Sub", "T.md")) {
		t.Error("the page is still in the card folder")
	}
	pages, err := v.ListCardPages()
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 0 {
		t.Errorf("ListCardPages = %v, want none", pages)
	}
	if got := readFileT(t, filepath.Join(root, ".zennotes", "flashcards", "fc-bbbbbbbbbb.json")); got != state {
		t.Errorf("the state file changed: %q", got)
	}
	if _, err := v.TrashCardPage("inbox/Note.md"); err == nil {
		t.Error("TrashCardPage accepted a path outside the card folder")
	}
}

// A note moves into the card folder with one new frontmatter line and no
// other change. The notes tree does not show it afterwards.
func TestMoveNoteToCardFolderAddsType(t *testing.T) {
	const plain = "# Plain\nBody line\n"
	const withFM = "---\ntitle: Kept\ntopic: heat\n---\nBody\n"
	v, root := cardVault(t, cardEnabled, map[string]string{
		"inbox/Plain.md":  plain,
		"inbox/WithFM.md": withFM,
	})

	got, err := v.MoveNoteToCardFolder("inbox/Plain.md", "basic")
	if err != nil {
		t.Fatalf("MoveNoteToCardFolder returned an error: %v", err)
	}
	if got != "flashcards/Plain.md" {
		t.Fatalf("MoveNoteToCardFolder = %q, want flashcards/Plain.md", got)
	}
	text := readFileT(t, filepath.Join(root, "flashcards", "Plain.md"))
	if !strings.HasPrefix(text, "---\n") || !strings.Contains(text, "\nflashcard: basic\n") {
		t.Fatalf("the page has no flashcard: basic line: %q", text)
	}
	if !strings.HasSuffix(text, "---\n"+plain) || strings.Count(text, "---\n") != 2 {
		t.Errorf("the page changed other lines: %q", text)
	}
	if fileExists(filepath.Join(root, "inbox", "Plain.md")) {
		t.Error("the note is still in the inbox")
	}

	got, err = v.MoveNoteToCardFolder("inbox/WithFM.md", "cloze")
	if err != nil {
		t.Fatal(err)
	}
	text = readFileT(t, filepath.Join(root, filepath.FromSlash(got)))
	if strings.Count(text, "flashcard: cloze\n") != 1 {
		t.Fatalf("the page needs one flashcard: cloze line: %q", text)
	}
	if rest := strings.Replace(text, "flashcard: cloze\n", "", 1); rest != withFM {
		t.Errorf("the page changed other lines: %q", rest)
	}

	paths := notePathsOf(t, v)
	if hasPathPrefix(paths, "flashcards") {
		t.Errorf("the notes tree shows a card page: %v", paths)
	}
	if _, err := v.MoveNoteToCardFolder("flashcards/Plain.md", "basic"); err == nil {
		t.Error("a page that is in the card folder was moved again without an error")
	}
	if _, err := v.MoveNoteToCardFolder("inbox/Plain.md", "quiz"); err == nil {
		t.Error("an unknown card type was accepted")
	}
}

// A card page, also one in a sub-folder, goes to the inbox as a note that the
// notes tree shows.
func TestMoveCardPageToInbox(t *testing.T) {
	const page = "---\nflashcard: basic\n---\nQ\n?\nA\n"
	v, root := cardVault(t, cardEnabled, map[string]string{
		"flashcards/Sub/Mv.md": page,
		"flashcards/Top.md":    "Not a card\n",
	})
	for _, rel := range []string{"flashcards/Sub/Mv.md", "flashcards/Top.md"} {
		got, err := v.MoveCardPageToInbox(rel)
		if err != nil {
			t.Fatalf("MoveCardPageToInbox(%q) returned an error: %v", rel, err)
		}
		if folder, ok := v.FolderOf(got); !ok || folder != FolderInbox {
			t.Errorf("%q is not in the inbox (folder %q, ok %v)", got, folder, ok)
		}
		if fileExists(filepath.Join(root, filepath.FromSlash(rel))) {
			t.Errorf("%q is still in the card folder", rel)
		}
		found := false
		for _, p := range notePathsOf(t, v) {
			if p == got {
				found = true
			}
		}
		if !found {
			t.Errorf("the notes tree does not show %q", got)
		}
	}
	if _, err := v.MoveCardPageToInbox("trash/Gone.md"); err == nil {
		t.Error("MoveCardPageToInbox accepted a path outside the card folder")
	}
}

// A new page with a used name gets another name. The first file stays as it
// was.
func TestCreateCardPageUsesUniqueName(t *testing.T) {
	const first = "---\nflashcard: basic\n---\nF\n?\nOld\n"
	v, root := cardVault(t, cardEnabled, map[string]string{"flashcards/F.md": first})

	const next = "---\nflashcard: basic\n---\nF\n?\nNew\n"
	got, err := v.CreateCardPage("", "F", next)
	if err != nil {
		t.Fatalf("CreateCardPage returned an error: %v", err)
	}
	if got == "flashcards/F.md" || !strings.HasPrefix(got, "flashcards/") || !strings.HasSuffix(got, ".md") {
		t.Fatalf("CreateCardPage = %q, want another name under flashcards/", got)
	}
	if text := readFileT(t, filepath.Join(root, "flashcards", "F.md")); text != first {
		t.Errorf("F.md changed: %q", text)
	}
	if text := readFileT(t, filepath.Join(root, filepath.FromSlash(got))); text != next {
		t.Errorf("the new file holds %q, want %q", text, next)
	}

	got2, err := v.CreateCardPage("Sub/Deep", "G", "g\n")
	if err != nil {
		t.Fatal(err)
	}
	if got2 != "flashcards/Sub/Deep/G.md" {
		t.Errorf("CreateCardPage with a sub-folder = %q", got2)
	}
	if _, err := v.CreateCardPage("../escape", "H", "h\n"); err == nil {
		t.Error("CreateCardPage accepted a sub-folder that leaves the card folder")
	}
	if fileExists(filepath.Join(root, "escape", "H.md")) {
		t.Error("CreateCardPage wrote outside the card folder")
	}
}

// One inserted line changes nothing else, whatever the line ends are.
func TestInsertFrontmatterLineChangesNothingElse(t *testing.T) {
	const line = "flashcard-id: fc-0123456789"
	cases := []struct {
		name, text, eol string
		hasFM           bool
	}{
		{"no frontmatter", "Body\nsecond line\n", "\n", false},
		{"frontmatter", "---\nflashcard: basic\nfield: physics\nlevel: [a, b]\n---\nBody\n?\nBack\n", "\n", true},
		{"keys after the insert point", "---\nflashcard: basic\nzzz: last\naaa: first\n---\nBody\n", "\n", true},
		{"CRLF no frontmatter", "Body\r\nsecond\r\n", "\r\n", false},
		{"CRLF frontmatter", "---\r\nflashcard: basic\r\nfield: x\r\n---\r\nBody\r\n", "\r\n", true},
		{"no final newline", "---\nflashcard: basic\n---\nBody", "\n", true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			got := InsertFrontmatterLine(tc.text, line)
			if strings.Count(got, line) != 1 {
				t.Fatalf("the line shows %d times in %q", strings.Count(got, line), got)
			}
			if tc.eol == "\r\n" && strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
				t.Errorf("the result has a bare line feed: %q", got)
			}
			if tc.hasFM {
				if rest := strings.Replace(got, line+tc.eol, "", 1); rest != tc.text {
					t.Errorf("other text changed:\n got %q\nwant %q", rest, tc.text)
				}
				open := strings.Index(got, "---"+tc.eol)
				at := strings.Index(got, line)
				closeAt := strings.Index(got[open+3+len(tc.eol):], "---"+tc.eol)
				if open != 0 || at < 0 || closeAt < 0 || at > open+3+len(tc.eol)+closeAt {
					t.Errorf("the line is not inside the frontmatter: %q", got)
				}
				return
			}
			header := "---" + tc.eol + line + tc.eol + "---" + tc.eol
			if got != header+tc.text {
				t.Errorf("got %q, want %q", got, header+tc.text)
			}
		})
	}
}

// The note API does not read or write card pages.
func TestNoteAPIsStillRefuseCardPages(t *testing.T) {
	const page = "---\nflashcard: basic\n---\nQ\n?\nA\n"
	v, root := cardVault(t, cardEnabled, map[string]string{
		"flashcards/A.md":     page,
		"flashcards/Sub/B.md": page,
	})
	for _, rel := range []string{"flashcards/A.md", "flashcards/Sub/B.md"} {
		if _, err := v.ReadNote(rel); err == nil {
			t.Errorf("ReadNote(%q) gave no error", rel)
		}
		if _, err := v.WriteNote(rel, "changed"); err == nil {
			t.Errorf("WriteNote(%q) gave no error", rel)
		}
		if got := readFileT(t, filepath.Join(root, filepath.FromSlash(rel))); got != page {
			t.Errorf("%s changed to %q", rel, got)
		}
	}
	if _, err := v.WriteNote("flashcards/New.md", "x"); err == nil {
		t.Error("WriteNote made a new page in the card folder")
	}
	if fileExists(filepath.Join(root, "flashcards", "New.md")) {
		t.Error("a new file exists in the card folder")
	}
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
