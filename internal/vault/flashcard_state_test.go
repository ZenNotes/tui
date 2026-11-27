package vault

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The tests in this file use the raw state file API of the vault. The API
// does not read the JSON. It moves bytes.
//
//	ReadFlashcardState(id string) ([]byte, error)    // os.ErrNotExist when absent
//	WriteFlashcardState(id string, data []byte) error // atomic
//	ListFlashcardStates() ([]string, error)          // ids, no extension
//	RemoveFlashcardState(id string) error

func stateDir(root string) string {
	return filepath.Join(root, ".zennotes", "flashcards")
}

func TestStateFileRoundTrip(t *testing.T) {
	v, root := cardVault(t, cardEnabled, nil)

	if _, err := v.ReadFlashcardState("fc-0000000000"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ReadFlashcardState of a missing file = %v, want os.ErrNotExist", err)
	}
	ids, err := v.ListFlashcardStates()
	if err != nil || len(ids) != 0 {
		t.Fatalf("ListFlashcardStates with no folder = %v, %v", ids, err)
	}

	if err := v.WriteFlashcardState("fc-aaaaaaaaaa", []byte(`{"version":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := v.WriteFlashcardState("B_b-9", []byte(`{"version":1,"x":2}`)); err != nil {
		t.Fatal(err)
	}
	if got := readFileT(t, filepath.Join(stateDir(root), "fc-aaaaaaaaaa.json")); got != `{"version":1}` {
		t.Errorf("file text = %q", got)
	}
	got, err := v.ReadFlashcardState("B_b-9")
	if err != nil || string(got) != `{"version":1,"x":2}` {
		t.Errorf("ReadFlashcardState = %q, %v", got, err)
	}

	ids, err = v.ListFlashcardStates()
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != "B_b-9,fc-aaaaaaaaaa" {
		t.Errorf("ListFlashcardStates = %v", ids)
	}

	if err := v.WriteFlashcardState("fc-aaaaaaaaaa", []byte(`{"version":1,"new":true}`)); err != nil {
		t.Fatal(err)
	}
	if got := readFileT(t, filepath.Join(stateDir(root), "fc-aaaaaaaaaa.json")); got != `{"version":1,"new":true}` {
		t.Errorf("the second write left %q", got)
	}

	if err := v.RemoveFlashcardState("fc-aaaaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(stateDir(root), "fc-aaaaaaaaaa.json")) {
		t.Error("the file is still there after the remove")
	}
	if _, err := v.ReadFlashcardState("fc-aaaaaaaaaa"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ReadFlashcardState after remove = %v, want os.ErrNotExist", err)
	}
}

// A write that fails keeps the old file as it was, and a write that works
// leaves no temporary file.
func TestStateWriteIsAtomic(t *testing.T) {
	v, root := cardVault(t, cardEnabled, nil)
	const old = `{"version":1,"old":true}`
	if err := v.WriteFlashcardState("fc-cccccccccc", []byte(old)); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(stateDir(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "fc-cccccccccc.json" || IsAtomicWriteTempPath(e.Name()) {
			t.Errorf("a write leaves the extra file %q", e.Name())
		}
	}

	if os.Geteuid() == 0 {
		t.Skip("the folder permission check does not stop the root user")
	}
	dir := stateDir(root)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	if err := v.WriteFlashcardState("fc-cccccccccc", []byte(`{"version":1,"new":true}`)); err == nil {
		t.Fatal("a write to a read-only state folder gave no error")
	}
	if got := readFileT(t, filepath.Join(dir, "fc-cccccccccc.json")); got != old {
		t.Errorf("the old file changed to %q", got)
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("a failed write left files: %v", names)
	}
}

// An id that is not safe cannot name a file, also not a file outside the
// state folder.
func TestStateIDMustBeSafe(t *testing.T) {
	v, root := cardVault(t, cardEnabled, map[string]string{
		".zennotes/x.json": "keep",
		"x.json":           "keep",
	})
	bad := []string{
		"../x",
		"../../x",
		"a/b",
		`a\b`,
		"",
		strings.Repeat("a", 65),
		"a.b",
		".hidden",
		"with space",
		"x.json/..",
	}
	for _, id := range bad {
		id := id
		t.Run("refuses "+id, func(t *testing.T) {
			if err := v.WriteFlashcardState(id, []byte("bad")); err == nil {
				t.Error("WriteFlashcardState gave no error")
			}
			if _, err := v.ReadFlashcardState(id); err == nil || errors.Is(err, os.ErrNotExist) {
				t.Errorf("ReadFlashcardState error = %v, want a refusal", err)
			}
			if err := v.RemoveFlashcardState(id); err == nil {
				t.Error("RemoveFlashcardState gave no error")
			}
		})
	}
	for _, rel := range []string{".zennotes/x.json", "x.json"} {
		if got := readFileT(t, filepath.Join(root, filepath.FromSlash(rel))); got != "keep" {
			t.Errorf("%s changed to %q", rel, got)
		}
	}

	for _, id := range []string{"fc-0123456789", "A", "a_b-C9", strings.Repeat("z", 64)} {
		if err := v.WriteFlashcardState(id, []byte("{}")); err != nil {
			t.Errorf("WriteFlashcardState(%q) refused a safe id: %v", id, err)
		}
	}
}
