package flashcards

import (
	"errors"
	"strings"
	"unicode"

	"github.com/ZenNotes/tui/internal/vault"
)

// maxFileNameRunes is the longest file name that Compose makes, in runes.
const maxFileNameRunes = 60

// Field is one chosen field. A key that appears more than once in
// Draft.Fields makes a list value, in the order given.
type Field struct{ Key, Value string }

// Draft is the input of a new card. Type is "basic", "reversed" or "cloze".
// Front and Back are for basic and reversed. Text is for cloze.
type Draft struct {
	Type        string
	Front, Back string
	Text        string
	Fields      []Field
}

// badFileChars are the characters that Compose does not keep in a file name.
const badFileChars = "/\\:*?\"<>|"

// validFieldKey tells if a key is safe in a card page. It refuses the keys
// that the card parser uses, and the keys that break a frontmatter line.
func validFieldKey(key string) bool {
	if key == "" {
		return false
	}
	lower := strings.ToLower(key)
	if lower == "flashcard" || strings.HasPrefix(lower, "flashcard-") || lower == "tags" || lower == "folder" {
		return false
	}
	for _, r := range key {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(":#\"'[]{},", r) {
			return false
		}
	}
	return true
}

// fileNameFrom makes a file name without .md from the text of a card.
func fileNameFrom(text string) string {
	var b strings.Builder
	for _, r := range text {
		if strings.ContainsRune(badFileChars, r) || unicode.IsSpace(r) || unicode.IsControl(r) {
			r = ' '
		}
		b.WriteRune(r)
	}
	name := strings.Join(strings.Fields(b.String()), " ")
	runes := []rune(name)
	if len(runes) > maxFileNameRunes {
		head := string(runes[:maxFileNameRunes])
		// Cut at a word end when the cut is inside a word.
		if runes[maxFileNameRunes] != ' ' {
			if i := strings.LastIndex(head, " "); i > 0 {
				head = head[:i]
			}
		}
		name = strings.TrimSpace(head)
	}
	if name == "" {
		return "Untitled"
	}
	return name
}

// clozeToPlain gives a cloze text without the marks and without the hints.
func clozeToPlain(text string) string {
	var b strings.Builder
	last := 0
	for _, m := range findClozes(text) {
		b.WriteString(text[last:m.start])
		b.WriteString(m.text)
		last = m.end
	}
	b.WriteString(text[last:])
	return b.String()
}

// Compose gives the file name without .md and the complete page text,
// frontmatter included. It reads and writes no file.
func Compose(d Draft) (title, page string, err error) {
	var body, nameSource string
	switch d.Type {
	case "basic", "reversed":
		front, back := strings.TrimSpace(d.Front), strings.TrimSpace(d.Back)
		if front == "" {
			return "", "", errors.New("The front is empty.")
		}
		if back == "" {
			return "", "", errors.New("The back is empty.")
		}
		body, nameSource = front+"\n?\n"+back, front
	case "cloze":
		text := strings.TrimSpace(d.Text)
		if text == "" {
			return "", "", errors.New("The text is empty.")
		}
		if len(clozeCards(text)) == 0 {
			return "", "", errors.New("The text has no cloze.")
		}
		body, nameSource = text, clozeToPlain(text)
	default:
		return "", "", errors.New("The card type is not known.")
	}

	// Keep the first-seen order of the keys. A key that comes again adds a value.
	var keys []string
	values := map[string][]string{}
	for _, f := range d.Fields {
		if !validFieldKey(f.Key) {
			return "", "", errors.New("The field name is not allowed.")
		}
		if _, ok := values[f.Key]; !ok {
			keys = append(keys, f.Key)
		}
		values[f.Key] = append(values[f.Key], f.Value)
	}

	var b strings.Builder
	b.WriteString("---\nflashcard: " + d.Type + "\n")
	for _, k := range keys {
		vs := values[k]
		if len(vs) == 1 {
			b.WriteString(k + ": " + vault.YAMLValue(vs[0]) + "\n")
			continue
		}
		quoted := make([]string, len(vs))
		for i, v := range vs {
			quoted[i] = vault.YAMLValue(v)
		}
		b.WriteString(k + ": [" + strings.Join(quoted, ", ") + "]\n")
	}
	b.WriteString("---\n" + body + "\n")
	return fileNameFrom(nameSource), b.String(), nil
}

// Create writes the page in the card folder under a name that no page uses,
// and gives its vault-relative path. It writes no state file.
func Create(v *vault.Vault, d Draft) (rel string, err error) {
	title, page, err := Compose(d)
	if err != nil {
		return "", err
	}
	return v.CreateCardPage("", title, page)
}
