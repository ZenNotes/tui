package search

import (
	"slices"
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/vault"
)

func linkTexts(query string, notes ...vault.NoteMeta) []string {
	out := []string{}
	for _, l := range Links(Index(notes), query, 40) {
		out = append(out, l.Text())
	}
	return out
}

func aliased(title string, aliases ...string) vault.NoteMeta {
	return vault.NoteMeta{Title: title, Path: title + ".md", Folder: vault.FolderInbox, Aliases: aliases}
}

// ZenNotes/zennotes#1219
func TestLinksOfferEveryAliasThatMatches(t *testing.T) {
	sam := aliased("Samwise Gamgee", "Samwise the Brave", "Sam", "The gardener", "Mr. Gamgee")
	for _, tc := range []struct {
		name, query string
		notes       []vault.NoteMeta
		want        []string
	}{
		{"the exact one first, the rest beside the title", "sam", []vault.NoteMeta{sam},
			[]string{"Samwise Gamgee|Sam", "Samwise Gamgee", "Samwise Gamgee|Samwise the Brave"}},
		{"only an alias matches", "gardener", []vault.NoteMeta{sam}, []string{"Samwise Gamgee|The gardener"}},
		{"a title with the name comes first", "sam", []vault.NoteMeta{aliased("Samwise Gamgee", "Sam"), aliased("Sam")},
			[]string{"Sam", "Samwise Gamgee|Sam", "Samwise Gamgee"}},
		{"an exact alias comes before a longer title", "strider", []vault.NoteMeta{aliased("Strider the horse"), aliased("Aragorn", "Strider")},
			[]string{"Aragorn|Strider", "Strider the horse"}},
		{"a long alias ranks as a short one", "elf", []vault.NoteMeta{aliased("My elf book"), aliased("Legolas", "Elf "+strings.Repeat("of the wood ", 30))},
			[]string{"Legolas|" + strings.TrimSpace("Elf "+strings.Repeat("of the wood ", 30)), "My elf book"}},
		{"accents and case do not matter", "cafe", []vault.NoteMeta{aliased("Coffee house", "Café")}, []string{"Coffee house|Café"}},
		{"the title, repeats and what a link cannot hold are left out", "sam",
			[]vault.NoteMeta{aliased("Sam", "sam", "Sam|Gamgee", "[Sam]", "Sam G", "sam g")}, []string{"Sam", "Sam|Sam G"}},
		{"nothing typed offers titles only", "", []vault.NoteMeta{sam}, []string{"Samwise Gamgee"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := linkTexts(tc.query, tc.notes...); !slices.Equal(got, tc.want) {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// Note search lists a note once, and not by its aliases.
func TestNotesAreNotListedByAlias(t *testing.T) {
	notes := []vault.NoteMeta{aliased("Samwise Gamgee", "Sam", "The gardener")}
	if got := Notes(Index(notes), "sam", 10, false, ""); len(got) != 1 {
		t.Fatalf("got %d entries", len(got))
	}
	if got := Notes(Index(notes), "gardener", 10, false, ""); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}
