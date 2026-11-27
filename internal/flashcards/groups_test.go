package flashcards

import (
	"sort"
	"testing"
	"time"
)

func TestCardFieldsGivesACopy(t *testing.T) {
	d := Deck{pages: map[string]Page{"a.md": {Fields: map[string][]string{"field": {"x"}}}}}
	got := d.CardFields(DeckCard{Path: "a.md"})
	if len(got["field"]) != 1 || got["field"][0] != "x" {
		t.Fatalf("CardFields = %v, want field x", got)
	}
	got["field"][0] = "changed"
	if d.pages["a.md"].Fields["field"][0] != "x" {
		t.Fatal("CardFields must give a copy")
	}
	if n := len(d.CardFields(DeckCard{Path: "none.md"})); n != 0 {
		t.Fatalf("an unknown card has %d fields, want 0", n)
	}
}

// These tests check the groups and the sorts of the flashcards list. They
// build a Deck with Scan and use this surface of the package:
//
//	// GroupCards puts the cards of the deck in groups by one key. The key is
//	// a field key or the pseudo-key "folder". A card with a list value is in
//	// each group of the list. A card with no value for the key is in the group
//	// NoFieldGroup. New counts the cards with no state. Due counts the cards
//	// with state that are due at now or before it.
//	func GroupCards(d Deck, key string, now time.Time) Grouping
//
//	const NoFieldGroup = "No field"
//
//	type Grouping struct {
//	    Groups []Group
//	    Total  int           // distinct cards, a card of two groups counts once
//	}
//	type Group struct {
//	    Name            string
//	    Cards           []DeckCard
//	    New, Due, Total int
//	}
//
//	// GroupKeys gives the keys the user can choose to group by: the pseudo-key
//	// "folder" and each field key of the deck. It never gives tags.
//	func GroupKeys(d Deck) []string
//
//	// SortCards gives a sorted copy of cards. The key "" and "due" sort by
//	// the due point, "title" sorts by the page title, and any other key sorts
//	// by the value of that field. A list value sorts by its first value.
//	func SortCards(d Deck, cards []DeckCard, key string) []DeckCard
//
// The card fields and the page titles come from the scan, so a DeckCard
// needs no new exported member for these tests.

func gpScan(t *testing.T, files map[string]string) Deck {
	t.Helper()
	v, root := scVault(t)
	for rel, text := range files {
		scWrite(t, root, rel, text)
	}
	d, err := Scan(v, DefaultSettings(), scT0)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func gpBasic(front string) string {
	return "---\nflashcard: basic\n" + front + "---\nF\n?\nB\n"
}

func gpGroup(g Grouping, name string) (Group, bool) {
	for _, x := range g.Groups {
		if x.Name == name {
			return x, true
		}
	}
	return Group{}, false
}

func gpNames(g Grouping) []string {
	var out []string
	for _, x := range g.Groups {
		out = append(out, x.Name)
	}
	sort.Strings(out)
	return out
}

func gpEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestGroupByFieldCounts(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/A.md": gpBasic("field: thermodynamics\n"),
		"flashcards/B.md": gpBasic("field: thermodynamics\n"),
		"flashcards/C.md": gpBasic("field: biology\n"),
	})
	// One thermodynamics card is due, one is new, and the biology card is new.
	for i := range d.Cards {
		if d.Cards[i].Path == "flashcards/A.md" {
			d.Cards[i].HasState = true
			d.Cards[i].State = CardState{Phase: PhaseReview, Due: scT0.Add(-time.Hour)}
		}
	}
	g := GroupCards(d, DefaultSettings().GroupBy, scT0)
	if got := gpNames(g); !gpEqual(got, []string{"biology", "thermodynamics"}) {
		t.Fatalf("groups = %v, want [biology thermodynamics]", got)
	}
	th, _ := gpGroup(g, "thermodynamics")
	if th.Total != 2 || th.New != 1 || th.Due != 1 || len(th.Cards) != 2 {
		t.Errorf("thermodynamics = New %d, Due %d, Total %d, %d cards; want 1, 1, 2, 2",
			th.New, th.Due, th.Total, len(th.Cards))
	}
	bio, _ := gpGroup(g, "biology")
	if bio.Total != 1 || bio.New != 1 || bio.Due != 0 {
		t.Errorf("biology = New %d, Due %d, Total %d; want 1, 0, 1", bio.New, bio.Due, bio.Total)
	}
}

func TestGroupDueIgnoresCardsDueLater(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/A.md": gpBasic("field: x\n"),
	})
	d.Cards[0].HasState = true
	d.Cards[0].State = CardState{Phase: PhaseReview, Due: scT0.Add(time.Hour)}
	g := GroupCards(d, "field", scT0)
	x, ok := gpGroup(g, "x")
	if !ok || x.Due != 0 || x.New != 0 || x.Total != 1 {
		t.Errorf("group x = %+v (found %v), want Due 0, New 0, Total 1", x, ok)
	}
}

func TestNoFieldGroup(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/NoKey.md": gpBasic(""),
		"flashcards/Empty.md": gpBasic("field:\n"),
		"flashcards/Has.md":   gpBasic("field: physics\n"),
	})
	g := GroupCards(d, "field", scT0)
	no, ok := gpGroup(g, NoFieldGroup)
	if !ok || no.Total != 2 {
		t.Fatalf("group %q = %+v (found %v), want 2 cards", NoFieldGroup, no, ok)
	}
	for _, c := range no.Cards {
		if c.Path == "flashcards/Has.md" {
			t.Errorf("group %q has the card %s that has a field", NoFieldGroup, c.Path)
		}
	}
}

func TestListValueInEachGroup(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/Both.md": gpBasic("field: [physics, chemistry]\n"),
		"flashcards/One.md":  gpBasic("field: physics\n"),
	})
	g := GroupCards(d, "field", scT0)
	if got := gpNames(g); !gpEqual(got, []string{"chemistry", "physics"}) {
		t.Fatalf("groups = %v, want [chemistry physics]", got)
	}
	ph, _ := gpGroup(g, "physics")
	ch, _ := gpGroup(g, "chemistry")
	if ph.Total != 2 || ch.Total != 1 {
		t.Errorf("physics has %d and chemistry has %d, want 2 and 1", ph.Total, ch.Total)
	}
	if g.Total != 2 {
		t.Errorf("Total = %d, want 2 (a card of two groups counts once)", g.Total)
	}
}

func TestGroupByFolder(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/physics/A.md": gpBasic(""),
		"flashcards/physics/B.md": gpBasic(""),
		"flashcards/biology/C.md": gpBasic(""),
	})
	g := GroupCards(d, "folder", scT0)
	if got := gpNames(g); !gpEqual(got, []string{"biology", "physics"}) {
		t.Fatalf("groups = %v, want [biology physics]", got)
	}
	if ph, _ := gpGroup(g, "physics"); ph.Total != 2 {
		t.Errorf("physics has %d cards, want 2", ph.Total)
	}
}

func TestGroupByOtherKey(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/A.md": gpBasic("level: exam\n"),
		"flashcards/B.md": gpBasic("level: basics\n"),
	})
	g := GroupCards(d, "level", scT0)
	if got := gpNames(g); !gpEqual(got, []string{"basics", "exam"}) {
		t.Errorf("groups = %v, want [basics exam]", got)
	}
}

func TestFolderGroupIgnoresFolderKey(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/physics/A.md": gpBasic("folder: biology\n"),
	})
	g := GroupCards(d, "folder", scT0)
	if _, ok := gpGroup(g, "biology"); ok {
		t.Error("the card is in the group biology, which comes from the key folder")
	}
	if ph, ok := gpGroup(g, "physics"); !ok || ph.Total != 1 {
		t.Errorf("group physics = %+v (found %v), want 1 card", ph, ok)
	}
}

func TestTagsIsNotAGroupKey(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/A.md": gpBasic("tags: [exam]\nfield: physics\nlevel: exam\n"),
	})
	keys := GroupKeys(d)
	have := map[string]bool{}
	for _, k := range keys {
		have[k] = true
	}
	for _, want := range []string{"folder", "field", "level"} {
		if !have[want] {
			t.Errorf("GroupKeys = %v, want %q in it", keys, want)
		}
	}
	for _, bad := range []string{"tags", "flashcard"} {
		if have[bad] {
			t.Errorf("GroupKeys = %v, must not have %q", keys, bad)
		}
	}
}

func TestSortOrders(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/Charlie.md": gpBasic("field: x\nlevel: b\n"),
		"flashcards/Alpha.md":   gpBasic("field: x\nlevel: c\n"),
		"flashcards/Bravo.md":   gpBasic("field: x\nlevel: a\n"),
	})
	due := map[string]time.Duration{
		"flashcards/Charlie.md": 1 * time.Hour,
		"flashcards/Alpha.md":   3 * time.Hour,
		"flashcards/Bravo.md":   2 * time.Hour,
	}
	for i := range d.Cards {
		d.Cards[i].HasState = true
		d.Cards[i].State = CardState{Phase: PhaseReview, Due: scT0.Add(due[d.Cards[i].Path])}
	}
	order := func(by string) []string {
		var out []string
		for _, c := range SortCards(d, d.Cards, by) {
			out = append(out, c.Path)
		}
		return out
	}
	for _, tc := range []struct {
		by   string
		want []string
	}{
		{"", []string{"flashcards/Charlie.md", "flashcards/Bravo.md", "flashcards/Alpha.md"}},
		{"due", []string{"flashcards/Charlie.md", "flashcards/Bravo.md", "flashcards/Alpha.md"}},
		{"title", []string{"flashcards/Alpha.md", "flashcards/Bravo.md", "flashcards/Charlie.md"}},
		{"level", []string{"flashcards/Bravo.md", "flashcards/Charlie.md", "flashcards/Alpha.md"}},
	} {
		if got := order(tc.by); !gpEqual(got, tc.want) {
			t.Errorf("sort by %q = %v, want %v", tc.by, got, tc.want)
		}
	}
}

func TestSortByListFieldUsesFirstValue(t *testing.T) {
	d := gpScan(t, map[string]string{
		"flashcards/Zed.md":  gpBasic("level: chapter\n"),
		"flashcards/List.md": gpBasic("level: [apple, basics]\n"),
	})
	var got []string
	for _, c := range SortCards(d, d.Cards, "level") {
		got = append(got, c.Path)
	}
	want := []string{"flashcards/List.md", "flashcards/Zed.md"}
	if !gpEqual(got, want) {
		t.Errorf("sort by level = %v, want %v (the list sorts by apple)", got, want)
	}
}
