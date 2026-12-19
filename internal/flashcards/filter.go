package flashcards

import "strings"

// FilterCards gives the cards of the deck that match every term of the text.
// A term is key:value, or -key:value for a card that does not match. The key
// and the value are not case-sensitive. The key folder matches the folder of
// the page and its sub-folders. The keys tags and flashcard match no card.
// The order of the result is the order of d.Cards.
func FilterCards(d Deck, terms string) []DeckCard {
	type term struct {
		key, value string
		negate     bool
	}
	var list []term
	for _, f := range strings.Fields(terms) {
		t := term{}
		if strings.HasPrefix(f, "-") {
			t.negate, f = true, f[1:]
		}
		i := strings.Index(f, ":")
		if i <= 0 {
			continue
		}
		t.key = strings.ToLower(f[:i])
		t.value = strings.ToLower(strings.TrimSpace(f[i+1:]))
		list = append(list, t)
	}
	matches := func(c DeckCard, t term) bool {
		if t.key != folderKey && !IsFieldKey(t.key) {
			return false
		}
		for _, v := range cardValues(d, c, t.key) {
			v = strings.ToLower(v)
			if v == t.value {
				return true
			}
			if t.key == folderKey && strings.HasPrefix(v, t.value+"/") {
				return true
			}
		}
		return false
	}
	var out []DeckCard
	for _, c := range d.Cards {
		ok := true
		for _, t := range list {
			if matches(c, t) == t.negate {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, c)
		}
	}
	return out
}
