package flashcards

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ZenNotes/tui/internal/vault"
)

// clozeRe finds a cloze mark: {{c1::text}} or {{c1::text::hint}}.
var clozeRe = regexp.MustCompile(`(?s)\{\{c(\d+)::(.+?)\}\}`)

// inlineCodeRe finds inline code on one line.
var inlineCodeRe = regexp.MustCompile("`[^`\n]*`")

// clozeMark is one cloze mark in a text.
type clozeMark struct {
	start, end int
	num        int
	text, hint string
}

// codeMask returns one flag for each byte of text. A flag is true when the
// byte is in a fenced code block or in inline code.
func codeMask(text string) []bool {
	mask := make([]bool, len(text))
	stripped := strings.Split(vault.StripCodeContent(text), "\n")
	pos := 0
	for i, line := range strings.Split(text, "\n") {
		end := pos + len(line)
		if i < len(stripped) && stripped[i] == " " && line != " " {
			for j := pos; j < end; j++ {
				mask[j] = true
			}
		} else {
			for _, m := range inlineCodeRe.FindAllStringIndex(line, -1) {
				for j := pos + m[0]; j < pos+m[1]; j++ {
					mask[j] = true
				}
			}
		}
		pos = end + 1
	}
	return mask
}

// findClozes returns the cloze marks of a text, in order. A mark that starts
// in code is not a cloze.
func findClozes(text string) []clozeMark {
	mask := codeMask(text)
	var marks []clozeMark
	for _, m := range clozeRe.FindAllStringSubmatchIndex(text, -1) {
		if mask[m[0]] {
			continue
		}
		num, err := strconv.Atoi(text[m[2]:m[3]])
		if err != nil {
			continue
		}
		body := text[m[4]:m[5]]
		mark := clozeMark{start: m[0], end: m[1], num: num, text: body}
		if i := strings.Index(body, "::"); i >= 0 {
			mark.text, mark.hint = body[:i], body[i+2:]
		}
		marks = append(marks, mark)
	}
	return marks
}

// clozeCards makes one card for each cloze number in a text. The card hides
// every part with its number and shows the hint, or "[...]" with no hint.
func clozeCards(text string) []Card {
	marks := findClozes(text)
	seen := map[int]bool{}
	var nums []int
	for _, m := range marks {
		if !seen[m.num] {
			seen[m.num] = true
			nums = append(nums, m.num)
		}
	}
	sort.Ints(nums)
	cards := make([]Card, 0, len(nums))
	for _, n := range nums {
		var front, back strings.Builder
		last := 0
		for _, m := range marks {
			front.WriteString(text[last:m.start])
			back.WriteString(text[last:m.start])
			last = m.end
			back.WriteString(m.text)
			switch {
			case m.num != n:
				front.WriteString(m.text)
			case m.hint != "":
				front.WriteString("[" + m.hint + "]")
			default:
				front.WriteString("[...]")
			}
		}
		front.WriteString(text[last:])
		back.WriteString(text[last:])
		cards = append(cards, Card{
			Key:   "c" + strconv.Itoa(n),
			Front: strings.TrimSpace(front.String()),
			Back:  strings.TrimSpace(back.String()),
		})
	}
	return cards
}

// MakeCloze wraps the byte range [start, end) of text in a new cloze mark.
// The mark gets the number after the highest number in the text. A range
// that is not valid gives the text with no change.
func MakeCloze(text string, start, end int) string {
	if start < 0 || end > len(text) || start >= end {
		return text
	}
	next := 1
	for _, m := range findClozes(text) {
		if m.num >= next {
			next = m.num + 1
		}
	}
	return text[:start] + "{{c" + strconv.Itoa(next) + "::" + text[start:end] + "}}" + text[end:]
}
