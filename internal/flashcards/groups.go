package flashcards

import (
	"sort"
	"strings"
	"time"
)

// NoFieldGroup is the name of the group of cards that have no value.
const NoFieldGroup = "No field"

// Grouping is the result of GroupCards.
type Grouping struct {
	Groups []Group
	Total  int // distinct cards, a card of two groups counts once
}

// Group is one group of cards.
type Group struct {
	Name            string
	Cards           []DeckCard
	New, Due, Total int
}

// folderKey is the pseudo-key for the folder of the page.
const folderKey = "folder"

// cardFolder gives the folder of a page path below the card folder. It is
// empty for a page in the card folder itself.
func cardFolder(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	i := strings.Index(p, "/")
	if i < 0 {
		return ""
	}
	p = p[i+1:]
	j := strings.LastIndex(p, "/")
	if j < 0 {
		return ""
	}
	return p[:j]
}

// cardValues gives the values of a card for a key. The key folder comes from
// the path, never from the frontmatter. The key must be in lower case.
func cardValues(d Deck, c DeckCard, key string) []string {
	if key == folderKey {
		if f := cardFolder(c.Path); f != "" {
			return []string{f}
		}
		return nil
	}
	var out []string
	for _, v := range d.pages[c.Path].Fields[key] {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// GroupCards puts the cards of the deck in groups by one key. A card with a
// list value is in each group of the list. Values merge by case.
func GroupCards(d Deck, key string, now time.Time) Grouping {
	key = strings.ToLower(key)
	var g Grouping
	index := map[string]int{}
	for _, c := range d.Cards {
		vals := cardValues(d, c, key)
		if len(vals) == 0 {
			vals = []string{NoFieldGroup}
		}
		g.Total++
		seen := map[string]bool{}
		for _, v := range vals {
			low := strings.ToLower(v)
			if seen[low] {
				continue
			}
			seen[low] = true
			i, ok := index[low]
			if !ok {
				i = len(g.Groups)
				index[low] = i
				g.Groups = append(g.Groups, Group{Name: v})
			}
			grp := &g.Groups[i]
			grp.Cards = append(grp.Cards, c)
			grp.Total++
			switch {
			case !c.HasState:
				grp.New++
			case !c.State.Due.After(now):
				grp.Due++
			}
		}
	}
	sort.SliceStable(g.Groups, func(i, j int) bool {
		a, b := g.Groups[i].Name, g.Groups[j].Name
		if (a == NoFieldGroup) != (b == NoFieldGroup) {
			return b == NoFieldGroup
		}
		return strings.ToLower(a) < strings.ToLower(b)
	})
	return g
}

// CardFields gives the fields of the page of a card, with lower-case keys.
// The result is a copy. A card that the deck does not know has no fields.
func (d Deck) CardFields(c DeckCard) map[string][]string {
	out := map[string][]string{}
	for key, values := range d.pages[c.Path].Fields {
		out[key] = append([]string(nil), values...)
	}
	return out
}

// GroupKeys gives the keys that the user can choose to group by: folder and
// each field key of the deck. It never gives tags.
func GroupKeys(d Deck) []string {
	out := []string{folderKey}
	for _, k := range FieldIndex(d) {
		out = append(out, k.Key)
	}
	return out
}

// SortCards gives a sorted copy of cards. The key "" and "due" sort by the
// due point, with a card that has no state last. The key "title" sorts by the
// page title. Any other key sorts by the first value of that field.
func SortCards(d Deck, cards []DeckCard, key string) []DeckCard {
	out := append([]DeckCard(nil), cards...)
	key = strings.ToLower(key)
	var less func(a, b DeckCard) bool
	switch key {
	case "", "due":
		less = func(a, b DeckCard) bool {
			if a.HasState != b.HasState {
				return a.HasState
			}
			return a.HasState && a.State.Due.Before(b.State.Due)
		}
	default:
		text := func(c DeckCard) (string, bool) {
			if key == "title" {
				return strings.ToLower(d.pages[c.Path].Title), true
			}
			if vals := cardValues(d, c, key); len(vals) > 0 {
				return strings.ToLower(vals[0]), true
			}
			return "", false
		}
		less = func(a, b DeckCard) bool {
			x, xok := text(a)
			y, yok := text(b)
			if xok != yok {
				return xok
			}
			return x < y
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if less(out[i], out[j]) {
			return true
		}
		if less(out[j], out[i]) {
			return false
		}
		return out[i].Path < out[j].Path
	})
	return out
}
