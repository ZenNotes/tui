package flashcards

import "testing"

// Skip drops the shown card from the session and writes no state.
func TestSkipDropsShownCardWithoutWriting(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
	scWrite(t, root, "flashcards/B.md", quPage("fc-B", "physics"))
	s := rvSession(t, v, quSettings(20, 200), quDeck(t, v, now).Cards)
	first := rvShown(t, s, now)

	if err := s.Skip(now); err != nil {
		t.Fatalf("Skip gave an error: %v", err)
	}

	if next := rvShown(t, s, now); next.Path == first.Path {
		t.Errorf("after Skip the session shows the same card %s", first.Path)
	}
	if ids, _ := v.ListFlashcardStates(); len(ids) != 0 {
		t.Errorf("Skip wrote state files: %v", ids)
	}
	if err := s.Skip(now); err != nil {
		t.Fatal(err)
	}
	if err := s.Skip(now); err != ErrNoCard {
		t.Errorf("Skip with no card gave %v, want ErrNoCard", err)
	}
}
