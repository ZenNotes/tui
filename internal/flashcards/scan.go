package flashcards

import (
	"fmt"
	"sort"
	"time"

	"github.com/ZenNotes/tui/internal/vault"
)

// orphanRetention is the time that state stays on disk after its page or its
// card is missing. The scan removes the state after a longer time.
const orphanRetention = 30 * 24 * time.Hour

// Deck is the result of one scan of the card folder.
type Deck struct {
	Cards    []DeckCard    // one for each card of each valid page
	NotCards []string      // paths of pages with no flashcard key
	Problems []DeckProblem // pages that have a problem
	Orphans  []Orphan      // state with no page, or with no card

	// pages holds each valid page by path. The groups, the filters and the
	// sorts read the fields and the title from it.
	pages map[string]Page
}

// DeckCard is one card of a valid page.
type DeckCard struct {
	Path      string    // vault-relative path of the page
	Key       string    // "front", "back" or "cN"
	Suspended bool      // the page has flashcard-suspended: true
	HasState  bool      // false for a card that has no schedule
	State     CardState // the stored state, when HasState is true
}

// DeckProblem is a card page that zn cannot use.
type DeckProblem struct{ Path, Reason string }

// Orphan is state that no page or no card uses. Card is empty for the state
// of a whole page.
type Orphan struct {
	ID   string
	Card string
}

// Scan reads every card page under the card folder at any depth, and every
// state file. It writes a state file only to set or clear missingSince and to
// prune old state. It never writes or removes a file with an unknown version.
func Scan(v *vault.Vault, _ Settings, now time.Time) (Deck, error) {
	deck := Deck{pages: map[string]Page{}}
	paths, err := v.ListCardPages()
	if err != nil {
		return deck, err
	}

	type found struct {
		page Page
		ok   bool // the page is valid and gives cards
	}
	byID := map[string][]found{}
	var valid []Page
	for _, rel := range paths {
		text, err := v.ReadCardPage(rel)
		if err != nil {
			deck.Problems = append(deck.Problems, DeckProblem{Path: rel, Reason: err.Error()})
			continue
		}
		pg := ParsePage(rel, text)
		switch {
		case !pg.IsCard:
			deck.NotCards = append(deck.NotCards, rel)
			continue
		case pg.Problem != "":
			deck.Problems = append(deck.Problems, DeckProblem{Path: rel, Reason: pg.Problem})
		default:
			valid = append(valid, pg)
		}
		if pg.ID != "" {
			byID[pg.ID] = append(byID[pg.ID], found{page: pg, ok: pg.Problem == ""})
		}
	}

	ids, err := v.ListFlashcardStates()
	if err != nil {
		return deck, err
	}
	sort.Strings(ids)
	states := map[string]PageState{}
	owner := map[string]string{} // id to the path of the page that has the state
	for _, id := range ids {
		raw, err := v.ReadFlashcardState(id)
		if err != nil {
			continue
		}
		st, err := decodeState(raw)
		if err != nil {
			// A file with an unknown version or bad content is left alone.
			continue
		}
		st.ID = id
		changed, remove := false, false
		pages := byID[id]
		if len(pages) == 0 {
			deck.Orphans = append(deck.Orphans, Orphan{ID: id})
			switch {
			case st.MissingSince.IsZero():
				st.MissingSince, changed = now, true
			case now.Sub(st.MissingSince) > orphanRetention:
				remove = true
			}
		} else {
			if !st.MissingSince.IsZero() {
				st.MissingSince, changed = time.Time{}, true
			}
			// The state follows the page that it names. With no such page,
			// the first page in path order has it.
			chosen := pages[0]
			for _, f := range pages {
				if f.page.Path == st.Path {
					chosen = f
					break
				}
			}
			owner[id] = chosen.page.Path
			if chosen.ok {
				live := map[string]bool{}
				for _, c := range chosen.page.Cards {
					live[c.Key] = true
				}
				keys := make([]string, 0, len(st.Cards))
				for k := range st.Cards {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					rec := st.Cards[k]
					if live[k] {
						if !rec.MissingSince.IsZero() {
							rec.MissingSince, changed = time.Time{}, true
							st.Cards[k] = rec
						}
						continue
					}
					switch {
					case rec.MissingSince.IsZero():
						rec.MissingSince, changed = now, true
						st.Cards[k] = rec
						deck.Orphans = append(deck.Orphans, Orphan{ID: id, Card: k})
					case now.Sub(rec.MissingSince) > orphanRetention:
						delete(st.Cards, k)
						changed = true
					default:
						deck.Orphans = append(deck.Orphans, Orphan{ID: id, Card: k})
					}
				}
			}
			states[id] = st
		}
		if remove {
			if err := v.RemoveFlashcardState(id); err != nil {
				return deck, err
			}
			continue
		}
		if changed {
			out, err := encodeState(st)
			if err != nil {
				return deck, err
			}
			if err := v.WriteFlashcardState(id, out); err != nil {
				return deck, fmt.Errorf("write the flashcard state %s: %w", id, err)
			}
		}
	}

	for _, pg := range valid {
		deck.pages[pg.Path] = pg
		var rec map[string]CardRecord
		if pg.ID != "" {
			if st, ok := states[pg.ID]; ok && owner[pg.ID] == pg.Path {
				rec = st.Cards
			}
		}
		for _, c := range pg.Cards {
			dc := DeckCard{Path: pg.Path, Key: c.Key, Suspended: pg.Suspended}
			if r, ok := rec[c.Key]; ok {
				dc.HasState, dc.State = true, r.State
			}
			deck.Cards = append(deck.Cards, dc)
		}
	}
	return deck, nil
}
