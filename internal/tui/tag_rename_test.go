package tui

import (
	"context"
	"testing"

	"github.com/ZenNotes/tui/internal/config"
)

// The Tags view's rename and remove, through the index and onto the disk.
func TestRewriteTagAcrossNotes(t *testing.T) {
	read := func(a *App, path string) string {
		t.Helper()
		note, err := a.backend.ReadNote(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		return note.Body
	}
	a, _ := newTagTestApp(t, config.Prefs{}, "#काम and #project-x\n")

	a.rewriteTag("project", "plan")
	if got := read(a, "Roadmap.md"); got != "---\ntags: [plan, Idea]\n---\n# Roadmap\n" {
		t.Errorf("frontmatter: %q", got)
	}
	if got := read(a, "Plan.md"); got != "# Plan\n\n#plan #work/deep\n" {
		t.Errorf("inline: %q", got)
	}
	a.rewriteTag("काम", "work")
	if got := read(a, "Draft.md"); got != "#work and #project-x\n" {
		t.Errorf("a tag ending in a vowel sign or letter outside ASCII: %q", got)
	}
	a.rewriteTag("work", "")
	if got := read(a, "Plan.md"); got != "# Plan\n\n#plan #work/deep\n" {
		t.Errorf("removing #work touched the tag below it: %q", got)
	}
}
