package vault

import (
	"path/filepath"
	"strings"
	"testing"
)

// The read hook sees each read of a state file and of the state folder. It
// does not see a write. After restore it does not run.
func TestStateReadHookSeesReads(t *testing.T) {
	v, _ := cardVault(t, cardEnabled, nil)
	if err := v.WriteFlashcardState("fc-0000000000", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	var seen []string
	restore := SetFlashcardStateReadHook(func(p string) { seen = append(seen, filepath.Base(p)) })
	if _, err := v.ReadFlashcardState("fc-0000000000"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.ListFlashcardStates(); err != nil {
		t.Fatal(err)
	}
	if err := v.WriteFlashcardState("fc-0000000001", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(seen, ","); got != "fc-0000000000.json,flashcards" {
		t.Errorf("hook saw %q, want one read of the file and one of the folder, and no write", got)
	}
	restore()
	if _, err := v.ReadFlashcardState("fc-0000000000"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 {
		t.Errorf("the hook ran after restore: %q", seen)
	}
}
