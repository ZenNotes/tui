package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/vim"
)

// A hidden cloze shows its hint, or "[...]" when it has no hint.
func TestReviewHiddenClozeShowsHintOrDots(t *testing.T) {
	a, _, root := rvApp(t)
	fcWriteFile(t, root, "flashcards/Cloze.md",
		"---\nflashcard: cloze\n---\nA {{c1::cat::animal}} and a {{c2::dog}}.\n")
	fcReload(t, a)
	rvStart(t, a, "")

	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		screen := rvScreen(a)
		switch {
		case strings.Contains(screen, "A [animal] and a dog."):
			seen["hint"] = true
		case strings.Contains(screen, "A cat and a [...]."):
			seen["dots"] = true
		default:
			t.Fatalf("the screen shows no hidden cloze:\n%s", screen)
		}
		if strings.Contains(screen, "{{") {
			t.Errorf("the screen shows a cloze mark:\n%s", screen)
		}
		rvPress(t, a, rvSpace(t))
		rvPress(t, a, vim.R('4'))
	}
	if !seen["hint"] || !seen["dots"] {
		t.Errorf("the review did not show both clozes: %v", seen)
	}
}

// A card that is graded Again comes back in the same review, after the other
// card. The review does not end while a card is in a step.
func TestReviewAgainCardReturnsInSameReview(t *testing.T) {
	a, _, root := rvApp(t)
	rvAddNew(t, root, "A", "quiz", "Front alpha", "Back alpha")
	rvAddNew(t, root, "B", "quiz", "Front beta", "Back beta")
	fcReload(t, a)
	rvStart(t, a, "")
	first := rvWhich(t, a, "Front alpha", "Front beta")

	rvPress(t, a, rvSpace(t))
	rvPress(t, a, vim.R('1'))
	second := rvWhich(t, a, "Front alpha", "Front beta")
	if second == first {
		t.Fatalf("the card %q graded Again shows before the other card", first)
	}
	rvPress(t, a, rvSpace(t))
	rvPress(t, a, vim.R('4'))

	if got := rvWhich(t, a, "Front alpha", "Front beta"); got != first {
		t.Errorf("after the last new card the review shows %q, want the Again card %q", got, first)
	}
	if strings.Contains(rvScreen(a), "Review finished") {
		t.Errorf("the review ended while a card was in a step:\n%s", rvScreen(a))
	}
}

// The review does not open with the feature off, or on a server vault.
func TestReviewDoesNotOpenWhenOffOrServer(t *testing.T) {
	off, root := newFeatureTestApp(t)
	fcWriteVaultJSON(t, root, `{"flashcards": {"enabled": false}}`)
	fcWriteFile(t, root, "flashcards/One.md", rvPage("quiz", "Off front", "Off back"))
	fcReload(t, off)
	srv, sroot := fcServerApp(t)
	fcWriteVaultJSON(t, sroot, fcOnVaultJSON)
	fcReload(t, srv)
	srv.idx.settings.FlashcardsEnabled = true

	for name, a := range map[string]*App{"off": off, "server": srv} {
		fcEx(a, "flashcards", "review")
		popSettle(t, a)
		if a.activeTab() != nil && a.activeTab().path == tabFlashcardsReview {
			t.Errorf("%s: the review opened", name)
		}
		for _, p := range a.activePane.tabs {
			if p.path == tabFlashcardsReview {
				t.Errorf("%s: the tab of the review exists", name)
			}
		}
		if a.message == "" {
			t.Errorf("%s: the command gave no message", name)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".zennotes", "flashcards")); err == nil {
		t.Error("the review with the feature off made a state folder")
	}
}
