package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// A row keeps the path beside it when the query underlines part of its label,
// which is how two notes with one title are told apart.
func TestPaletteRowKeepsItsPathBesideAMatch(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })

	a := &App{theme: buildTheme(true), width: 100, height: 30}
	items := []paletteItem{
		{label: "Weekly plan", detail: "work/Weekly plan.md"},
		{label: "Weekly plan", detail: "home/Weekly plan.md"},
	}
	for _, query := range []string{"", "wp", "weekly plan"} {
		p := &palette{title: "Link to note", input: newTextInput(query), filtered: items, highlight: true}
		got := stripAnsi(p.render(a, 100, 30))
		for _, it := range items {
			if !strings.Contains(got, it.detail) {
				t.Errorf("query %q: %s is missing:\n%s", query, it.detail, got)
			}
		}
		for _, line := range strings.Split(got, "\n") {
			if w := cellWidth(line); w != cellWidth(strings.Split(got, "\n")[0]) {
				t.Errorf("query %q: a row is %d cells wide: %q", query, w, line)
			}
		}
	}
}
