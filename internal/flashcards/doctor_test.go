package flashcards

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/vault"
)

func doctorWrite(t *testing.T, root, rel, text string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// DoctorProblems names each problem and it changes no file, also for an
// orphan state file that Scan would mark with missingSince.
func TestDoctorProblemsReadOnly(t *testing.T) {
	root := t.TempDir()
	doctorWrite(t, root, ".zennotes/vault.json", `{"primaryNotesLocation":"root","flashcards":{"enabled":true,"fsrs":{"weights":[1]}}}`)
	doctorWrite(t, root, "flashcards/Moved.md", "---\nflashcard: basic\nfolder: X\n---\nF\n?\nB\n")
	orphan := `{"version":1,"id":"fc-orphan0001","path":"gone.md","cards":{}}`
	doctorWrite(t, root, ".zennotes/flashcards/fc-orphan0001.json", orphan)
	doctorWrite(t, root, ".zennotes/flashcards/fc-future0001.json", `{"version":7}`)
	doctorWrite(t, root, ".zennotes/flashcards/stray.txt", "x")
	v, err := vault.Open(root)
	if err != nil {
		t.Fatal(err)
	}

	problems := DoctorProblems(v)

	var all []string
	for _, p := range problems {
		all = append(all, p.Name+" "+p.Message)
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{"weights", "flashcards/Moved.md", "fc-future0001", "stray.txt"} {
		if !strings.Contains(text, want) {
			t.Errorf("no problem names %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "fc-orphan0001") {
		t.Errorf("a valid orphan state is not a problem:\n%s", text)
	}
	for _, p := range problems {
		if strings.Contains(p.Message, "Moved.md") && !p.Warning {
			t.Errorf("the folder key must be a warning: %+v", p)
		}
	}
	raw, err := os.ReadFile(filepath.Join(root, ".zennotes", "flashcards", "fc-orphan0001.json"))
	if err != nil || string(raw) != orphan {
		t.Errorf("doctor changed the orphan state file: %q, %v", raw, err)
	}
}
