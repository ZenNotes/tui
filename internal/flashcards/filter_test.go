package flashcards

import "testing"

// These tests check the filter of the flashcards list. They build a Deck with
// Scan and use this surface of the package:
//
//	// FilterCards gives the cards of the deck that match every term of the
//	// text. A term is key:value, or -key:value for a card that does not
//	// match. The key and the value are not case-sensitive. A card with a list
//	// value matches when one value is equal. The key folder matches the
//	// sub-folder of the page and its sub-folders. The keys tags and flashcard
//	// are not fields, so a term with one of them matches no card.
//	func FilterCards(d Deck, terms string) []DeckCard
//
// The order of the result is the order of d.Cards.

func flPaths(cards []DeckCard) []string {
	var out []string
	for _, c := range cards {
		out = append(out, c.Path)
	}
	return out
}

func flSet(cards []DeckCard) map[string]bool {
	out := map[string]bool{}
	for _, c := range cards {
		out[c.Path] = true
	}
	return out
}

func flExpect(t *testing.T, d Deck, terms string, want ...string) {
	t.Helper()
	got := flSet(FilterCards(d, terms))
	if len(got) != len(want) {
		t.Errorf("filter %q = %v, want %v", terms, flPaths(FilterCards(d, terms)), want)
		return
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("filter %q = %v, want %v", terms, flPaths(FilterCards(d, terms)), want)
			return
		}
	}
}

func TestFilterTermsAndNegation(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/ThExam.md":  gpBasic("field: thermodynamics\nlevel: exam\n"),
		"flashcards/ThPlain.md": gpBasic("field: thermodynamics\n"),
		"flashcards/ThBasic.md": gpBasic("field: thermodynamics\nlevel: basics\n"),
		"flashcards/BioExam.md": gpBasic("field: biology\nlevel: exam\n"),
	})
	flExpect(t, d, "field:Thermodynamics -level:exam", "flashcards/ThPlain.md", "flashcards/ThBasic.md")
	flExpect(t, d, "field:thermodynamics", "flashcards/ThExam.md", "flashcards/ThPlain.md", "flashcards/ThBasic.md")
	flExpect(t, d, "FIELD:BIOLOGY level:Exam", "flashcards/BioExam.md")
	flExpect(t, d, "level:exam -field:biology", "flashcards/ThExam.md")
	if got := FilterCards(d, ""); len(got) != len(d.Cards) {
		t.Errorf("an empty filter gives %d cards, want %d", len(got), len(d.Cards))
	}
}

func TestFilterListValueMatchesOneValue(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/List.md":  gpBasic("level: [exam, basics]\n"),
		"flashcards/Other.md": gpBasic("level: chapter\n"),
	})
	flExpect(t, d, "level:basics", "flashcards/List.md")
	flExpect(t, d, "-level:basics", "flashcards/Other.md")
}

func TestTagsFilterMatchesNothing(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/Front.md":  gpBasic("tags: [exam]\nfield: physics\n"),
		"flashcards/Inline.md": "---\nflashcard: basic\nfield: physics\n---\nF #exam\n?\nB #exam\n",
	})
	// The same cards match a real field, so the test is not empty by chance.
	flExpect(t, d, "field:physics", "flashcards/Front.md", "flashcards/Inline.md")
	flExpect(t, d, "tags:exam")
	flExpect(t, d, "tags:#exam")
}

func TestFolderFilterIncludesSubFolders(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/physics/A.md":      gpBasic(""),
		"flashcards/physics/heat/B.md": gpBasic(""),
		"flashcards/biology/C.md":      gpBasic(""),
		"flashcards/physics2/D.md":     gpBasic(""),
		"flashcards/E.md":              gpBasic("folder: physics\n"),
	})
	flExpect(t, d, "folder:physics", "flashcards/physics/A.md", "flashcards/physics/heat/B.md")
	flExpect(t, d, "folder:physics/heat", "flashcards/physics/heat/B.md")
	flExpect(t, d, "-folder:physics", "flashcards/biology/C.md", "flashcards/physics2/D.md", "flashcards/E.md")
}
