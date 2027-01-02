package tui

import (
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/vim"
)

func TestLeaderAppearsImmediatelyAndTimedSequenceExpires(t *testing.T) {
	a, _ := newFeatureTestApp(t)
	a.handleKey(vim.R(' '))
	if a.leader == nil || !a.leader.showHints {
		t.Fatal("leader hints must appear on the first key")
	}
	seq := a.leader.seq
	a.Update(leaderHintMsg{seq: seq})
	if a.leader != nil {
		t.Fatal("timed expiry must disarm the sequence")
	}
}

func TestLeaderSubmenuIgnoresPreviousExpiry(t *testing.T) {
	a, _ := newFeatureTestApp(t)
	a.handleKey(vim.R(' '))
	seq := a.leader.seq
	a.handleKey(vim.R('l'))
	a.Update(leaderHintMsg{seq: seq})
	if a.leader == nil || !a.leader.showHints {
		t.Fatal("old timeout closed the submenu")
	}
	a.Update(leaderHintMsg{seq: a.leader.seq})
	if a.leader != nil {
		t.Fatal("submenu timeout did not expire")
	}
}

func TestStickyLeaderDismissesWithLeaderKey(t *testing.T) {
	a, _ := newFeatureTestApp(t)
	a.prefs.WhichKeyHintMode = "sticky"
	a.handleKey(vim.R(' '))
	if a.leader == nil || !a.leader.showHints {
		t.Fatal("sticky hints must appear immediately")
	}
	a.handleKey(vim.R(' '))
	if a.leader != nil || a.messageErr || a.message != "" {
		t.Fatal("leader should quietly dismiss sticky hints")
	}
}

func TestCommandAliasesAreUnique(t *testing.T) {
	a, _ := newFeatureTestApp(t)
	seen := map[string]string{}
	for _, c := range a.commandTable() {
		for _, n := range c.names {
			if prev, ok := seen[n]; ok {
				t.Errorf("%s belongs to both %s and %s", n, prev, c.title)
			}
			seen[n] = c.title
		}
	}
}

// clipboardApp is a feature app whose clipboard goes through the test seam,
// capturing what the leader actions write and feeding what they read.
func clipboardApp(t *testing.T) (*App, *string) {
	t.Helper()
	a, _ := newFeatureTestApp(t)
	copied := new(string)
	a.writeClipboard = func(text string) bool { *copied = text; return true }
	a.readClipboard = func() (string, bool) { return "clipped\n", true }
	return a, copied
}

func TestLeaderClipboardYankCopiesTheLine(t *testing.T) {
	a, copied := clipboardApp(t)
	a.openNote("note.md", true)
	buf := a.activeBuffer()
	buf.ed.SetCursor(vim.Pos{Line: 0, Col: 0})
	a.handleKey(vim.R(' '))
	a.handleKey(vim.R('y'))
	if *copied != "# Note\n" {
		t.Fatalf("Space y with nothing selected copied %q, want the line", *copied)
	}
}

func TestLeaderClipboardYankCopiesTheSelection(t *testing.T) {
	a, copied := clipboardApp(t)
	a.openNote("note.md", true)
	buf := a.activeBuffer()
	buf.ed.Feed("vl") // select the first two characters
	a.handleKey(vim.R(' '))
	a.handleKey(vim.R('y'))
	if *copied != "# " {
		t.Fatalf("Space y on a selection copied %q, want %q", *copied, "# ")
	}

}

func TestLeaderClipboardYankSelectionOnHelixEngine(t *testing.T) {
	a, copied := clipboardApp(t)
	a.prefs.Motions = "helix"
	a.rawPref.Motions = "helix"
	a.openNote("note.md", true)
	buf := a.activeBuffer()
	buf.ed.Feed("vl")
	a.handleKey(vim.R(' '))
	a.handleKey(vim.R('y'))
	if *copied != "# " {
		t.Fatalf("Space y on the helix engine copied %q, want %q", *copied, "# ")
	}
}

func TestLeaderClipboardPasteAfterCursor(t *testing.T) {
	a, _ := clipboardApp(t)
	a.openNote("note.md", true)
	buf := a.activeBuffer()
	buf.ed.SetCursor(vim.Pos{Line: 0, Col: 0})
	a.handleKey(vim.R(' '))
	a.handleKey(vim.R('P'))
	if got := buf.ed.Text(); got != "# Note\nclipped\n\nOriginal\n" {
		t.Fatalf("Space P gave %q", got)
	}
}

func TestLeaderClipboardPasteFromAView(t *testing.T) {
	a, _ := clipboardApp(t)
	a.openNote("note.md", true)
	_ = a.openTasksMode("list")
	a.handleKey(vim.R(' '))
	a.handleKey(vim.R('P'))
	if a.message == "" || !strings.Contains(a.message, "needs the note editor") {
		t.Fatalf("pasting from a view should say so, got %q", a.message)
	}
}
