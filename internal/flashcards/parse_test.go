package flashcards

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

// The tests in this file use this surface of the package:
//
//	func ParsePage(rel, text string) Page
//	type Page struct {
//	    Path      string              // rel, as given
//	    IsCard    bool                // false when there is no flashcard key
//	    Type      string              // the value of the flashcard key
//	    Title     string              // the file name without .md
//	    ID        string              // flashcard-id, empty when absent or not valid
//	    Suspended bool                // flashcard-suspended is true
//	    Fields    map[string][]string // lower-case keys, see IsFieldKey
//	    Cards     []Card              // empty when Problem is not empty
//	    Problem   string              // the reason, empty when the page is valid
//	}
//	type Card struct{ Key, Front, Back string }

// cardPage joins frontmatter lines and a body into a page text.
func cardPage(front []string, body string) string {
	if len(front) == 0 {
		return body
	}
	return "---\n" + strings.Join(front, "\n") + "\n---\n" + body
}

func wantOneCard(t *testing.T, p Page) Card {
	t.Helper()
	if p.Problem != "" {
		t.Fatalf("unexpected problem: %q", p.Problem)
	}
	if len(p.Cards) != 1 {
		t.Fatalf("got %d cards, want 1: %+v", len(p.Cards), p.Cards)
	}
	return p.Cards[0]
}

func TestUnknownCardTypeIsAProblem(t *testing.T) {
	p := ParsePage("Quiz.md", cardPage([]string{"flashcard: quiz"}, "Q\n?\nA\n"))
	if !p.IsCard {
		t.Fatal("a page with a flashcard key must count as a card page")
	}
	if p.Problem != "The card type is not known: quiz" {
		t.Fatalf("Problem = %q, want %q", p.Problem, "The card type is not known: quiz")
	}
	if len(p.Cards) != 0 {
		t.Fatalf("a problem page must give no card: %+v", p.Cards)
	}
}

func TestNoFlashcardKeyIsNotACard(t *testing.T) {
	p := ParsePage("Plain.md", cardPage([]string{"field: physics"}, "Some text\n"))
	if p.IsCard {
		t.Fatal("a page with no flashcard key must not be a card page")
	}
	if p.Problem != "" || len(p.Cards) != 0 {
		t.Fatalf("a page that is not a card has no problem and no card: %+v", p)
	}
}

func TestEmptyBackAndNoClozeAreProblems(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{"basic with a question line and no back", cardPage([]string{"flashcard: basic"}, "Front\n?\n")},
		{"basic with a question line and a blank back", cardPage([]string{"flashcard: basic"}, "Front\n?\n   \n\n")},
		{"basic with an empty body", cardPage([]string{"flashcard: basic"}, "")},
		{"cloze with no mark", cardPage([]string{"flashcard: cloze"}, "Plain text with no mark\n")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := ParsePage("P.md", tc.text)
			if !p.IsCard {
				t.Fatal("the page must count as a card page")
			}
			if p.Problem == "" {
				t.Fatal("Problem is empty, want one reason")
			}
			if strings.Contains(p.Problem, "\n") {
				t.Fatalf("Problem must be one reason: %q", p.Problem)
			}
			if len(p.Cards) != 0 {
				t.Fatalf("a problem page must give no card: %+v", p.Cards)
			}
		})
	}
}

func TestQuestionLineSplitsFrontAndBack(t *testing.T) {
	text := cardPage([]string{"flashcard: basic"}, "What is entropy?\nSecond front line\n?\nA measure of disorder.\n?\nMore back\n")
	c := wantOneCard(t, ParsePage("Entropy.md", text))
	if c.Key != "front" {
		t.Fatalf("Key = %q, want front", c.Key)
	}
	if c.Front != "What is entropy?\nSecond front line" {
		t.Fatalf("Front = %q", c.Front)
	}
	if c.Back != "A measure of disorder.\n?\nMore back" {
		t.Fatalf("Back = %q: only the first question line splits the page", c.Back)
	}
}

func TestNoQuestionLineUsesTitle(t *testing.T) {
	text := cardPage([]string{"flashcard: basic"}, "The answer text.\n")
	p := ParsePage("physics/Second law.md", text)
	if p.Title != "Second law" {
		t.Fatalf("Title = %q, want %q", p.Title, "Second law")
	}
	c := wantOneCard(t, p)
	if c.Front != "Second law" {
		t.Fatalf("Front = %q, want the title", c.Front)
	}
	if c.Back != "The answer text." {
		t.Fatalf("Back = %q, want the body", c.Back)
	}
}

func TestQuestionLineInFenceIsBack(t *testing.T) {
	body := "Use this code:\n```\nwhat\n?\nmore\n```\n"
	p := ParsePage("Code.md", cardPage([]string{"flashcard: basic"}, body))
	c := wantOneCard(t, p)
	if c.Front != "Code" {
		t.Fatalf("Front = %q, want the title", c.Front)
	}
	if c.Back != strings.TrimSpace(body) {
		t.Fatalf("Back = %q, want the whole body with the fenced question line", c.Back)
	}
}

func TestReversedPageGivesTwoCards(t *testing.T) {
	p := ParsePage("Pair.md", cardPage([]string{"flashcard: reversed"}, "Question\n?\nAnswer\n"))
	if p.Problem != "" {
		t.Fatalf("unexpected problem: %q", p.Problem)
	}
	want := []Card{
		{Key: "front", Front: "Question", Back: "Answer"},
		{Key: "back", Front: "Answer", Back: "Question"},
	}
	if !reflect.DeepEqual(p.Cards, want) {
		t.Fatalf("Cards = %+v, want %+v", p.Cards, want)
	}
}

func TestClozeNumbersGiveCards(t *testing.T) {
	body := "{{c1::Alpha}} and {{c2::Beta}} and {{c1::Gamma}}\n"
	p := ParsePage("C.md", cardPage([]string{"flashcard: cloze"}, body))
	if p.Problem != "" {
		t.Fatalf("unexpected problem: %q", p.Problem)
	}
	if len(p.Cards) != 2 || p.Cards[0].Key != "c1" || p.Cards[1].Key != "c2" {
		t.Fatalf("want the cards c1 and c2, got %+v", p.Cards)
	}
	c1 := p.Cards[0]
	if strings.Contains(c1.Front, "Alpha") || strings.Contains(c1.Front, "Gamma") {
		t.Fatalf("c1 must hide both of its parts together: %q", c1.Front)
	}
	if !strings.Contains(c1.Front, "Beta") {
		t.Fatalf("c1 must show the c2 text: %q", c1.Front)
	}
	for _, s := range []string{"Alpha", "Beta", "Gamma"} {
		if !strings.Contains(c1.Back, s) {
			t.Fatalf("the back of c1 must show %q: %q", s, c1.Back)
		}
	}
	if strings.Contains(c1.Back, "{{") || strings.Contains(c1.Front, "{{c2") {
		t.Fatalf("no cloze mark may stay in the output: front %q back %q", c1.Front, c1.Back)
	}
	if strings.Contains(p.Cards[1].Front, "Beta") {
		t.Fatalf("c2 must hide its text: %q", p.Cards[1].Front)
	}
}

func TestClozeHintAndOtherClozeText(t *testing.T) {
	body := "{{c1::ATP}} comes from {{c2::cellular respiration::a process}}\n"
	p := ParsePage("C.md", cardPage([]string{"flashcard: cloze"}, body))
	if p.Problem != "" || len(p.Cards) != 2 {
		t.Fatalf("want 2 cards and no problem: %+v", p)
	}
	c2 := p.Cards[1]
	if c2.Key != "c2" {
		t.Fatalf("Key = %q, want c2", c2.Key)
	}
	if strings.Contains(c2.Front, "cellular respiration") {
		t.Fatalf("c2 must hide its text: %q", c2.Front)
	}
	if !strings.Contains(c2.Front, "a process") {
		t.Fatalf("c2 must show the hint: %q", c2.Front)
	}
	if !strings.Contains(c2.Front, "ATP") {
		t.Fatalf("c2 must show the c1 text: %q", c2.Front)
	}
	if !strings.Contains(c2.Back, "cellular respiration") || strings.Contains(c2.Back, "{{") {
		t.Fatalf("the back of c2 must show its text with no mark: %q", c2.Back)
	}
}

func TestClozeInCodeIsNotACloze(t *testing.T) {
	t.Run("only marks in code give a problem", func(t *testing.T) {
		body := "Use `{{c1::x}}` here.\n```\n{{c2::y}}\n```\n"
		p := ParsePage("C.md", cardPage([]string{"flashcard: cloze"}, body))
		if p.Problem == "" || len(p.Cards) != 0 {
			t.Fatalf("marks in code must not count: %+v", p)
		}
	})
	t.Run("a mark in code stays as text", func(t *testing.T) {
		body := "{{c1::real}} and `{{c2::code}}`\n```\n{{c3::fenced}}\n```\n"
		p := ParsePage("C.md", cardPage([]string{"flashcard: cloze"}, body))
		c := wantOneCard(t, p)
		if c.Key != "c1" {
			t.Fatalf("Key = %q, want c1", c.Key)
		}
		if strings.Contains(c.Front, "real") {
			t.Fatalf("c1 must hide its text: %q", c.Front)
		}
		for _, s := range []string{"{{c2::code}}", "{{c3::fenced}}"} {
			if !strings.Contains(c.Front, s) || !strings.Contains(c.Back, s) {
				t.Fatalf("the code text %q must stay as it is: front %q back %q", s, c.Front, c.Back)
			}
		}
	})
}

func TestInlineTagIsTextNotField(t *testing.T) {
	p := ParsePage("T.md", cardPage([]string{"flashcard: basic", "field: physics"}, "Front\n?\nSee #exam today\n"))
	c := wantOneCard(t, p)
	if !strings.Contains(c.Back, "#exam") {
		t.Fatalf("the back must show #exam as text: %q", c.Back)
	}
	if _, ok := p.Fields["exam"]; ok {
		t.Fatalf("an inline tag must not give a field: %v", p.Fields)
	}
	if _, ok := p.Fields["tags"]; ok {
		t.Fatalf("an inline tag must not give a tags field: %v", p.Fields)
	}
	if !reflect.DeepEqual(p.Fields, map[string][]string{"field": {"physics"}}) {
		t.Fatalf("Fields = %v", p.Fields)
	}
}

func TestFolderKeyIsNotAField(t *testing.T) {
	p := ParsePage("physics/F.md", cardPage([]string{"flashcard: basic", "folder: biology", "field: physics"}, "Q\n?\nA\n"))
	if _, ok := p.Fields["folder"]; ok {
		t.Fatalf("the key folder must not be a field: %v", p.Fields)
	}
	if !reflect.DeepEqual(p.Fields["field"], []string{"physics"}) {
		t.Fatalf("Fields = %v", p.Fields)
	}
}

func TestTagsAndFlashcardKeysAreNotFields(t *testing.T) {
	front := []string{
		"flashcard: basic",
		"flashcard-id: fc-0123456789",
		"flashcard-suspended: false",
		"flashcard-extra: yes",
		"tags: [exam, physics]",
		"folder: x",
		"field: thermodynamics",
		"level: [exam, basics]",
		"topic: heat",
	}
	p := ParsePage("F.md", cardPage(front, "Q\n?\nA\n"))
	var keys []string
	for k := range p.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if !reflect.DeepEqual(keys, []string{"field", "level", "topic"}) {
		t.Fatalf("field keys = %v, want [field level topic]", keys)
	}
	if !reflect.DeepEqual(p.Fields["level"], []string{"exam", "basics"}) {
		t.Fatalf("a list value keeps its items in order: %v", p.Fields["level"])
	}
}

func TestSuspendedFlag(t *testing.T) {
	cases := []struct {
		name  string
		front []string
		want  bool
	}{
		{"true", []string{"flashcard: basic", "flashcard-suspended: true"}, true},
		{"false", []string{"flashcard: basic", "flashcard-suspended: false"}, false},
		{"absent", []string{"flashcard: basic"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := ParsePage("S.md", cardPage(tc.front, "Q\n?\nA\n"))
			if p.Suspended != tc.want {
				t.Fatalf("Suspended = %v, want %v", p.Suspended, tc.want)
			}
			if len(p.Cards) != 1 {
				t.Fatalf("a suspended page still gives its cards, so the state stays: %+v", p.Cards)
			}
		})
	}
}

func TestPageIDMustMatchPattern(t *testing.T) {
	cases := []struct {
		id   string
		want string
	}{
		{"fc-0123456789", "fc-0123456789"},
		{"../x", ""},
		{"a/b", ""},
		{strings.Repeat("a", 65), ""},
	}
	for _, tc := range cases {
		p := ParsePage("I.md", cardPage([]string{"flashcard: basic", "flashcard-id: " + tc.id}, "Q\n?\nA\n"))
		if p.ID != tc.want {
			t.Errorf("flashcard-id %q: ID = %q, want %q", tc.id, p.ID, tc.want)
		}
	}
}
