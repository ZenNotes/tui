package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/flashcards"
	"github.com/ZenNotes/tui/internal/search"
	"github.com/ZenNotes/tui/internal/termsafe"
	"github.com/ZenNotes/tui/internal/vim"
)

// The Fields step of the popup. The user chooses a key, and then a value
// for the key. The lists come from the field index of the card pages.

const (
	addFieldRow = "+ Add the new field"
	addValueRow = "+ Add the new value"

	// maxChosenShown is the largest number of chosen fields that the step shows.
	maxChosenShown = 5
)

// fieldRow is one row of the key list or the value list.
type fieldRow struct {
	label string
	count int
	add   bool // the row that adds a new key or a new value
}

// fieldsState is the state of the Fields step.
type fieldsState struct {
	index  []flashcards.IndexKey // built once, when the popup opens
	input  textInput
	key    string // the chosen key; empty while the user chooses a key
	cursor int
	msg    string // the message about the last key that was refused
}

// load builds the field index. It reads the card pages one time for each
// popup. A scan that fails gives an empty index.
func (s *fieldsState) load(a *App) {
	s.index = nil
	v, err := backend.FlashcardVault(a.backend)
	if err != nil || a.idx == nil {
		return
	}
	set, _ := flashcards.ParseSettings(a.idx.settings.Raw)
	deck, err := flashcards.Scan(v, set, time.Now())
	if err != nil {
		return
	}
	s.index = flashcards.FieldIndex(deck)
}

// reset goes back to the key list with an empty input.
func (s *fieldsState) reset() {
	s.input = newTextInput("")
	s.key, s.cursor, s.msg = "", 0, ""
}

// rows gives the rows of the key list, or of the value list when a key is
// chosen. An exact match is first. The row that adds a new item is last.
func (s *fieldsState) rows() []fieldRow {
	q := strings.TrimSpace(s.input.String())
	var out []fieldRow
	exact := false
	add := func(label string, count int) {
		if q != "" && search.Fuzzy(q, label) <= 0 {
			return
		}
		r := fieldRow{label: label, count: count}
		if strings.EqualFold(label, q) {
			exact = true
			out = append([]fieldRow{r}, out...)
			return
		}
		out = append(out, r)
	}
	if s.key == "" {
		for _, k := range s.index {
			add(k.Key, k.Count)
		}
	} else {
		for _, k := range s.index {
			if k.Key != s.key {
				continue
			}
			for _, v := range k.Values {
				add(v.Value, v.Count)
			}
		}
	}
	if q != "" && !exact {
		label := addFieldRow
		if s.key != "" {
			label = addValueRow
		}
		out = append(out, fieldRow{label: label, add: true})
	}
	return out
}

// fieldKeyProblem gives the message for a key that fields cannot use, or an
// empty string when the key is valid.
func fieldKeyProblem(key string) string {
	lower := strings.ToLower(key)
	switch lower {
	case "tags", "folder":
		return "zn does not use the key " + lower + " for fields."
	case "flashcard":
		return "The key is not valid."
	}
	if strings.HasPrefix(lower, "flashcard-") {
		return "The key is not valid."
	}
	for _, r := range key {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(":#\"'[]{},", r) {
			return "The key is not valid."
		}
	}
	return ""
}

func (p *flashcardPopup) fieldsKey(a *App, k vim.Key) {
	s := &p.fi
	s.msg = ""
	rows := s.rows()
	switch {
	case k.Is("esc"):
		if s.key != "" {
			s.reset()
			return
		}
		p.cancel(a)
	case k.Is("shift+tab"):
		s.reset()
		p.step = popupContent
		if p.cardType == "cloze" {
			p.focus = focusText
		} else {
			p.focus = focusBack
		}
	case k.Is("down") || k.IsCtrl('n') || k.IsCtrl('j') || k.Is("tab"):
		if len(rows) > 0 {
			s.cursor = (s.cursor + 1) % len(rows)
		}
	case k.Is("up") || k.IsCtrl('p') || k.IsCtrl('k'):
		if len(rows) > 0 {
			s.cursor = (s.cursor - 1 + len(rows)) % len(rows)
		}
	case k.Is("enter"):
		p.fieldsChoose(rows)
	case k.Is("backspace") && s.input.String() == "":
		if s.key != "" {
			s.reset()
		} else if n := len(p.fields); n > 0 {
			p.fields = p.fields[:n-1]
		}
	default:
		if s.input.handle(k) {
			s.cursor = 0
		}
	}
}

// fieldsChoose handles Enter on the row under the cursor.
func (p *flashcardPopup) fieldsChoose(rows []fieldRow) {
	s := &p.fi
	text := strings.TrimSpace(s.input.String())
	if s.cursor < 0 || s.cursor >= len(rows) {
		return
	}
	row := rows[s.cursor]
	if s.key == "" {
		key := row.label
		if row.add {
			key = text
			if msg := fieldKeyProblem(key); msg != "" {
				s.msg = msg
				return
			}
			key = strings.ToLower(key)
		}
		s.key = key
		s.input = newTextInput("")
		s.cursor = 0
		return
	}
	value := row.label
	if row.add {
		value = text
	}
	p.fields = append(p.fields, flashcards.Field{Key: s.key, Value: value})
	s.reset()
}

// renderFields draws the Fields step. It uses at most budget lines.
func (p *flashcardPopup) renderFields(a *App, inner, budget int, at func(col, row int) cursorState) []string {
	th := a.theme
	s := &p.fi
	prompt := "› "
	fieldW := inner - lipgloss.Width(prompt)
	head := ""
	if s.key != "" {
		head = s.key + ": "
		fieldW -= lipgloss.Width(head)
	}
	lines := []string{prompt + th.Muted.Render(head) + s.input.render(fieldW)}
	p.cur = at(lipgloss.Width(prompt)+lipgloss.Width(head)+s.input.cell(fieldW), 0)
	lines = append(lines, th.Muted.Render(strings.Repeat("─", inner)))

	// The chosen fields, the message and the hint come after the list.
	var tail []string
	from := max(0, len(p.fields)-maxChosenShown)
	if from > 0 {
		tail = append(tail, th.Muted.Render(fmt.Sprintf("%d more fields", from)))
	}
	if len(p.fields) == 0 {
		tail = append(tail, th.Muted.Render("The card has no fields."))
	}
	for _, f := range p.fields[from:] {
		tail = append(tail, truncateCells(termsafe.Line(f.Key+": "+f.Value), inner))
	}
	if s.msg != "" {
		tail = append(tail, th.StatusError.Render(truncateCells(s.msg, inner)))
	}
	tail = append(tail, th.Muted.Render(truncateCells("Enter: choose · Backspace: remove · Shift+Tab: back · Ctrl+S: save", inner)))

	rows := s.rows()
	visible := max(1, budget-len(lines)-len(tail))
	if len(rows) == 0 {
		lines = append(lines, th.Muted.Render(padRight("No matches", inner)))
	}
	start := 0
	if s.cursor >= visible {
		start = s.cursor - visible + 1
	}
	for i := start; i < len(rows) && i < start+visible; i++ {
		r := rows[i]
		text := r.label
		if !r.add {
			text = fmt.Sprintf("%s  %d", termsafe.Line(r.label), r.count)
		}
		text = truncateCells(text, inner-2)
		if i == s.cursor {
			lines = append(lines, th.SelectedFocus.Render(padRight("▸ "+text, inner)))
		} else {
			lines = append(lines, padRight("  "+text, inner))
		}
	}
	return append(lines, tail...)
}
