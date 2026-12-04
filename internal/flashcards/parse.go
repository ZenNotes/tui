package flashcards

import (
	"path"
	"regexp"
	"strings"

	"github.com/ZenNotes/tui/internal/vault"
)

// Card is one card that a page gives.
type Card struct {
	// Key names the card in the state of the page: "front", "back" or "cN".
	Key         string
	Front, Back string
}

// Page is the result of the parse of one card page.
type Page struct {
	Path      string              // the relative path, as given
	IsCard    bool                // false when the page has no flashcard key
	Type      string              // the value of the flashcard key
	Title     string              // the file name without .md
	ID        string              // flashcard-id, empty when absent or not valid
	Suspended bool                // flashcard-suspended is true
	Fields    map[string][]string // lower-case keys, see IsFieldKey
	Cards     []Card              // empty when Problem is not empty
	Problem   string              // the reason, empty when the page is valid
}

var pageIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ParsePage reads the text of a page. It does not touch the disk.
func ParsePage(rel, text string) Page {
	p := Page{
		Path:   rel,
		Title:  strings.TrimSuffix(path.Base(strings.ReplaceAll(rel, `\`, "/")), ".md"),
		Fields: map[string][]string{},
	}
	block, body, hasFront := vault.Frontmatter(text)
	if !hasFront {
		return p
	}
	meta := vault.ParseFrontmatterFields(block)
	typ, ok := meta["flashcard"]
	if !ok {
		return p
	}
	p.IsCard = true
	p.Type = first(typ)
	if id := first(meta["flashcard-id"]); pageIDRe.MatchString(id) {
		p.ID = id
	}
	p.Suspended = strings.EqualFold(first(meta["flashcard-suspended"]), "true")
	for k, v := range meta {
		if IsFieldKey(k) {
			p.Fields[k] = v
		}
	}

	switch strings.ToLower(p.Type) {
	case "basic", "reversed":
		front, back := splitQuestion(body)
		if front == "" {
			front = p.Title
		}
		if back == "" {
			p.Problem = "The back is empty"
			return p
		}
		p.Cards = []Card{{Key: "front", Front: front, Back: back}}
		if strings.EqualFold(p.Type, "reversed") {
			p.Cards = append(p.Cards, Card{Key: "back", Front: back, Back: front})
		}
	case "cloze":
		p.Cards = clozeCards(strings.TrimSpace(body))
		if len(p.Cards) == 0 {
			p.Problem = "The text has no cloze"
		}
	case "":
		p.Problem = "The card type is empty"
	default:
		p.Problem = "The card type is not known: " + p.Type
	}
	return p
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return strings.TrimSpace(v[0])
}

// splitQuestion splits a body at the first line that is exactly "?" and is
// not in a fenced code block. With no such line, the front is empty.
func splitQuestion(body string) (front, back string) {
	lines := strings.Split(body, "\n")
	stripped := strings.Split(vault.StripCodeContent(body), "\n")
	for i, line := range lines {
		if strings.TrimRight(line, "\r") != "?" || i >= len(stripped) || strings.TrimRight(stripped[i], "\r") != "?" {
			continue
		}
		return strings.TrimSpace(strings.Join(lines[:i], "\n")), strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
	}
	return "", strings.TrimSpace(body)
}
