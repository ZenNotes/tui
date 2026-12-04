package flashcards

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/ZenNotes/tui/internal/vault"
)

// ErrBusy means that a grade or an undo runs, so the session ignores the call.
var ErrBusy = errors.New("a grade or an undo is in progress")

// ErrNoCard means that the session has no card to grade or to undo.
var ErrNoCard = errors.New("no card to grade")

// idLineRe finds the flashcard-id line of a page.
var idLineRe = regexp.MustCompile(`(?m)^flashcard-id:[^\r\n]*`)

// item is one card of a session.
type item struct {
	card   DeckCard
	graded bool // the card has a grade in this session and is in a step
	done   bool // the card has left the session
}

// undoRecord holds what Undo needs to put back one grade.
type undoRecord struct {
	index int
	prior item
	id    string
	entry LogEntry
}

// Session is one review of a queue of cards.
type Session struct {
	v     *vault.Vault
	set   Settings
	sch   Scheduler
	store *Store

	mu    sync.Mutex // protects the fields below
	busy  bool
	items []*item
	undo  []undoRecord
}

// NewSession starts a review of the queue. The first card of the queue shows
// first. The scheduler gives the next state of a grade.
func NewSession(v *vault.Vault, s Settings, sch Scheduler, queue []DeckCard) *Session {
	ss := &Session{v: v, set: s, sch: sch, store: NewStore(v)}
	for _, c := range queue {
		ss.items = append(ss.items, &item{card: c})
	}
	return ss
}

// Busy reports that a grade or an undo runs.
func (s *Session) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy
}

// Show gives the card that the user reviews at now. ok is false when no card
// is left. A card in a step that is due shows first, the earliest due point
// first. A card of the queue shows next. When only cards in a step are left,
// the one with the earliest due point shows if it is due at most 20 minutes
// after now.
func (s *Session) Show(now time.Time) (card DeckCard, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.pick(now)
	if i < 0 {
		return DeckCard{}, false
	}
	return s.items[i].card, true
}

// pick gives the index of the item that shows at now, or -1. The caller holds
// the lock.
func (s *Session) pick(now time.Time) int {
	dueStep, ahead, fresh := -1, -1, -1
	for i, it := range s.items {
		if it.done {
			continue
		}
		if !it.graded {
			if fresh < 0 {
				fresh = i
			}
			continue
		}
		due := it.card.State.Due
		switch {
		case !due.After(now):
			if dueStep < 0 || due.Before(s.items[dueStep].card.State.Due) {
				dueStep = i
			}
		case !due.After(now.Add(learnAhead)):
			if ahead < 0 || due.Before(s.items[ahead].card.State.Due) {
				ahead = i
			}
		}
	}
	switch {
	case dueStep >= 0:
		return dueStep
	case fresh >= 0:
		return fresh
	}
	return ahead
}

// Grade grades the shown card at now. It writes the new state to the state
// file before it returns. A write that fails gives an error and changes
// nothing in the session. While a grade or an undo runs, it returns ErrBusy
// and does nothing.
func (s *Session) Grade(g Grade, now time.Time) error {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return ErrBusy
	}
	idx := s.pick(now)
	if idx < 0 {
		s.mu.Unlock()
		return ErrNoCard
	}
	s.busy = true
	prior := *s.items[idx]
	s.mu.Unlock()

	res, err := s.write(prior.card, g, now)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = false
	if err != nil {
		return err
	}
	next := prior
	next.card.HasState, next.card.State = true, res.state
	next.graded = true
	// A card in the Review phase leaves the session. A card due later than
	// the learn-ahead time also leaves it, and shows in a later session.
	if res.state.Phase == PhaseReview || res.state.Due.After(now.Add(learnAhead)) {
		next.done = true
	}
	*s.items[idx] = next
	s.undo = append(s.undo, undoRecord{index: idx, prior: prior, id: res.id, entry: res.entry})
	return nil
}

// Skip drops the card that shows at now from the session. It writes nothing,
// so the card shows again in a later session. The review view uses it for a
// card whose page is deleted or has changed so that the card is gone.
func (s *Session) Skip(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return ErrBusy
	}
	i := s.pick(now)
	if i < 0 {
		return ErrNoCard
	}
	s.items[i].done = true
	return nil
}

// written is the result of the write of one grade.
type written struct {
	id    string
	state CardState
	entry LogEntry
}

// write computes the next state of a card, makes sure that the page has an
// id, and saves the state. The page changes before the state file.
func (s *Session) write(c DeckCard, g Grade, now time.Time) (written, error) {
	var cur CardState
	if c.HasState {
		cur = c.State
	}
	next, entry, err := s.sch.Next(cur, g, now)
	if err != nil {
		return written{}, err
	}
	text, err := s.v.ReadCardPage(c.Path)
	if err != nil {
		return written{}, err
	}
	id := ParsePage(c.Path, text).ID
	if id != "" && !c.HasState && s.otherPageHasSchedule(id, c.Path) {
		id = ""
	}
	if id == "" {
		if id, err = s.newID(); err != nil {
			return written{}, err
		}
		line := "flashcard-id: " + id
		var page string
		if loc := idLineRe.FindStringIndex(text); loc != nil {
			// A duplicate id: replace the line, do not add a second one.
			page = text[:loc[0]] + line + text[loc[1]:]
		} else {
			page = vault.InsertFrontmatterLine(text, line)
		}
		if err := s.v.WriteCardPage(c.Path, page); err != nil {
			return written{}, err
		}
	}
	ps := PageState{
		ID: id, Path: c.Path,
		Cards: map[string]CardRecord{c.Key: {State: next, Log: []LogEntry{entry}}},
	}
	if err := s.store.Save(ps); err != nil {
		return written{}, err
	}
	return written{id: id, state: next, entry: entry}, nil
}

// otherPageHasSchedule reports that the id has a state file for another page
// that still has this id.
func (s *Session) otherPageHasSchedule(id, path string) bool {
	st, err := s.store.Load(id)
	if err != nil || len(st.Cards) == 0 || st.Path == "" || st.Path == path {
		return false
	}
	text, err := s.v.ReadCardPage(st.Path)
	if err != nil {
		return false
	}
	return ParsePage(st.Path, text).ID == id
}

// newID gives a flashcard id that has no state file.
func (s *Session) newID() (string, error) {
	for range 8 {
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		id := "fc-" + hex.EncodeToString(b)
		_, err := s.v.ReadFlashcardState(id)
		if errors.Is(err, os.ErrNotExist) {
			return id, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("no free flashcard id")
}

// Undo puts back the state of the card that the last Grade graded, and removes
// the log entry of that grade. The card shows again. The write does not merge
// by the time of the last review.
func (s *Session) Undo() error {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return ErrBusy
	}
	if len(s.undo) == 0 {
		s.mu.Unlock()
		return ErrNoCard
	}
	rec := s.undo[len(s.undo)-1]
	s.busy = true
	s.mu.Unlock()

	var prior *CardState
	if rec.prior.card.HasState {
		st := rec.prior.card.State
		prior = &st
	}
	err := s.store.Revert(rec.id, rec.prior.card.Path, rec.prior.card.Key, prior, rec.entry)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = false
	if err != nil {
		return err
	}
	*s.items[rec.index] = rec.prior
	s.undo = s.undo[:len(s.undo)-1]
	return nil
}
