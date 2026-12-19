package tui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The editor reads and writes a card page through the card page API, because
// the note API refuses a page in the card folder.
func TestEditorReadsAndWritesCardPage(t *testing.T) {
	a, root := fcOnApp(t)
	old := "---\nflashcard: basic\n---\nF\n?\nB\n"
	fcWriteFile(t, root, "flashcards/F.md", old)

	got, err := readSnapshot(context.Background(), a.backend, "flashcards/F.md")
	if err != nil {
		t.Fatal(err)
	}
	if got.Body != old {
		t.Fatalf("body = %q, want %q", got.Body, old)
	}

	next := "---\nflashcard: basic\n---\nF\n?\nNew back\n"
	if _, err := writeSnapshot(context.Background(), a.backend, "flashcards/F.md", old, next); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "flashcards", "F.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != next {
		t.Errorf("page = %q, want %q", b, next)
	}
}

// With no flashcards object, a note in a folder named flashcards stays a
// note, and the note API reads it.
func TestEditorReadsPlainNoteInFlashcardsFolderWhenOff(t *testing.T) {
	a, _ := newFeatureTestApp(t)
	if v := cardPageVault(a.backend, "flashcards/Plain.md"); v != nil {
		t.Error("a vault with no flashcards object uses the card page API")
	}
}
