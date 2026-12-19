package flashcards

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/vault"
)

// These tests check the page state file through the Store only. The Store
// reads and writes .zennotes/flashcards/<id>.json through the vault API.
//
// The tests need this surface in package flashcards:
//
//	const StateVersion = 1
//	var ErrUnknownVersion error
//	type CardRecord struct {
//	    State CardState
//	    Log   []LogEntry // oldest first
//	}
//	type PageState struct {
//	    ID, Path string
//	    Cards    map[string]CardRecord // keyed by the card key
//	}
//	type Store struct{ ... }
//	func NewStore(v *vault.Vault) *Store
//	// Load reads the file. It gives an error that matches os.ErrNotExist for
//	// a missing file, and one that matches ErrUnknownVersion for a version
//	// that is not StateVersion.
//	func (s *Store) Load(id string) (PageState, error)
//	// Save reads the file again, merges each card with the file by
//	// LastReview and the logs by time, keeps the 20 newest log entries of a
//	// card, and writes the result. It gives ErrUnknownVersion and writes
//	// nothing when the file has another version.
//	func (s *Store) Save(PageState) error

// stBase is the fixed time of the state tests.
var stBase = time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)

// stReview gives the time of the review that is n hours after stBase.
func stReview(n int) time.Time { return stBase.Add(time.Duration(n) * time.Hour) }

// stRecord gives a card record. The state holds the last review of the last
// hour in the list, and the log has one entry for each hour in the list.
func stRecord(hours ...int) CardRecord {
	var rec CardRecord
	for i, h := range hours {
		rec.Log = append(rec.Log, LogEntry{
			Grade:          GradeGood,
			Review:         stReview(h),
			Phase:          PhaseReview,
			Due:            stReview(h).Add(72 * time.Hour),
			ScheduledDays:  3,
			Stability:      3.5 + float64(i),
			Difficulty:     5.25,
			RemainingSteps: 0,
		})
	}
	last := hours[len(hours)-1]
	rec.State = CardState{
		Phase:          PhaseReview,
		Due:            stReview(last).Add(72 * time.Hour),
		LastReview:     stReview(last),
		Reps:           len(hours),
		Lapses:         0,
		Stability:      3.5 + float64(len(hours)-1),
		Difficulty:     5.25,
		ScheduledDays:  3,
		RemainingSteps: 0,
	}
	return rec
}

// stReviews gives the review times of a log.
func stReviews(log []LogEntry) []time.Time {
	out := make([]time.Time, len(log))
	for i, e := range log {
		out[i] = e.Review
	}
	return out
}

func stSameTimes(a, b []time.Time) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].Equal(b[i]) {
			return false
		}
	}
	return true
}

// stHours gives the review times from hour "from" to hour "to", both included.
func stHours(from, to int) []time.Time {
	var out []time.Time
	for h := from; h <= to; h++ {
		out = append(out, stReview(h))
	}
	return out
}

func stStore(t *testing.T) (*Store, *vault.Vault) {
	t.Helper()
	v, err := vault.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(v), v
}

func TestStateFileFieldNames(t *testing.T) {
	s, v := stStore(t)
	// Lapses and remaining steps are zero. The keys must still exist.
	page := PageState{ID: "fc-aaaaaaaaaa", Path: "Maths/Sums.md", Cards: map[string]CardRecord{"front": stRecord(1, 2)}}
	if err := s.Save(page); err != nil {
		t.Fatal(err)
	}
	raw, err := v.ReadFlashcardState("fc-aaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("the state file is not JSON: %v\n%s", err, raw)
	}
	if got, _ := top["version"].(float64); got != 1 {
		t.Errorf("version is %v, want 1", top["version"])
	}
	if top["id"] != "fc-aaaaaaaaaa" {
		t.Errorf("id is %v, want fc-aaaaaaaaaa", top["id"])
	}
	if top["path"] != "Maths/Sums.md" {
		t.Errorf("path is %v, want Maths/Sums.md", top["path"])
	}
	cards, ok := top["cards"].(map[string]any)
	if !ok {
		t.Fatalf("cards is %T, want an object", top["cards"])
	}
	card, ok := cards["front"].(map[string]any)
	if !ok {
		t.Fatalf("cards.front is %T, want an object", cards["front"])
	}
	for _, key := range []string{"phase", "due", "lastReview", "reps", "lapses", "fsrs", "log"} {
		if _, ok := card[key]; !ok {
			t.Errorf("the card has no key %q; keys: %v", key, card)
		}
	}
	fsrs, ok := card["fsrs"].(map[string]any)
	if !ok {
		t.Fatalf("card.fsrs is %T, want an object", card["fsrs"])
	}
	for _, key := range []string{"stability", "difficulty", "scheduledDays", "remainingSteps"} {
		if _, ok := fsrs[key]; !ok {
			t.Errorf("card.fsrs has no key %q; keys: %v", key, fsrs)
		}
	}
	for _, bad := range []string{"elapsedDays", "algorithm", "ElapsedDays", "Algorithm"} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("the state file holds %q:\n%s", bad, raw)
		}
	}
}

func TestStateHoldsNoCardText(t *testing.T) {
	const (
		front = "Zyxwvut front marker"
		back  = "Qponmlk back marker"
		hid   = "Hgfedcb cloze marker"
	)
	text := "---\nflashcard: cloze\nflashcard-id: fc-bbbbbbbbbb\n---\n" +
		front + "\n?\n" + back + "\n\nA {{c1::" + hid + "}} and {{c2::second}} text.\n"
	page := ParsePage("Unique.md", text)
	if len(page.Cards) == 0 {
		t.Fatalf("the test page gave no card: %q", page.Problem)
	}
	sched := NewFSRS(DefaultSettings().FSRS)
	state := PageState{ID: "fc-bbbbbbbbbb", Path: "Unique.md", Cards: map[string]CardRecord{}}
	for i, c := range page.Cards {
		next, entry, err := sched.Next(CardState{Phase: PhaseNew}, GradeGood, stReview(i))
		if err != nil {
			t.Fatal(err)
		}
		state.Cards[c.Key] = CardRecord{State: next, Log: []LogEntry{entry}}
	}
	s, v := stStore(t)
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	raw, err := v.ReadFlashcardState("fc-bbbbbbbbbb")
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{front, back, hid, "second", "Zyxwvut", "Qponmlk", "Hgfedcb"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("the state file holds the card text %q:\n%s", secret, raw)
		}
	}
}
