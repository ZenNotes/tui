package flashcards

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/vault"
)

// These tests check the review queue and the daily limits. They build a Deck
// with Scan and read the logs from the state files. Each test uses a fixed
// time and a fixed time zone. The tests need this surface in package
// flashcards:
//
//	// BuildQueue gives the cards to review at now, from the candidate cards.
//	// A card is in the queue when its stored due point is at or before now.
//	// A card with no state is a new card. The due cards come first, the
//	// oldest due point first. The new cards follow, in the order of the
//	// candidate list. The daily limits Settings.NewPerDay and
//	// Settings.ReviewsPerDay cut the queue. The counts come from the log
//	// entries of the current learning day in all state files, not only the
//	// state files of the candidate cards. A log entry with Phase PhaseNew
//	// counts as one new card. LogEntry.Phase is the phase of the card BEFORE
//	// the grade. Only a log entry with Phase PhaseReview counts as one review,
//	// also when the grade is Again. A log entry with Phase PhaseLearning or
//	// PhaseRelearning counts for no limit. The learning day starts at Settings.DayStartHour in the zone of
//	// now. The day start does not change which cards are due.
//	func BuildQueue(v *vault.Vault, s Settings, cards []DeckCard, now time.Time) ([]DeckCard, error)

// quZone is the fixed local zone of the queue tests. It is not UTC, so a test
// fails when the code uses UTC for the learning day.
var quZone = time.FixedZone("Test", 2*3600)

// quAt gives a local time in March 2026.
func quAt(day, hour, minute int) time.Time {
	return time.Date(2026, 3, day, hour, minute, 0, 0, quZone)
}

// quPage gives a basic card page. An empty id gives a page with no
// flashcard-id.
func quPage(id, field string) string {
	var b strings.Builder
	b.WriteString("---\nflashcard: basic\n")
	if id != "" {
		b.WriteString("flashcard-id: " + id + "\n")
	}
	if field != "" {
		b.WriteString("field: " + field + "\n")
	}
	b.WriteString("---\nFront\n?\nBack\n")
	return b.String()
}

// quEntry gives a log entry of a grade that was made at review. The phase is
// the phase of the card before the grade.
func quEntry(phase Phase, review time.Time) LogEntry {
	return LogEntry{
		Grade: GradeGood, Review: review, Phase: phase,
		Due: review.Add(72 * time.Hour), ScheduledDays: 3, Stability: 4.5, Difficulty: 5.25,
	}
}

// quRecord gives a reviewed card with a due point and the given log entries.
func quRecord(due time.Time, log ...LogEntry) CardRecord {
	last := due.Add(-72 * time.Hour)
	if n := len(log); n > 0 {
		last = log[n-1].Review
	}
	return CardRecord{
		State: CardState{
			Phase: PhaseReview, Due: due, LastReview: last,
			Reps: 3, Stability: 4.5, Difficulty: 5.25, ScheduledDays: 3,
		},
		Log: log,
	}
}

// quSeed writes a state file for the page that has the id.
func quSeed(t *testing.T, v *vault.Vault, id, path, key string, rec CardRecord) {
	t.Helper()
	scSeed(t, v, id, path, map[string]CardRecord{key: rec})
}

// quDeck scans the vault at now.
func quDeck(t *testing.T, v *vault.Vault, now time.Time) Deck {
	t.Helper()
	return scScan(t, v, now)
}

// quSettings gives the default settings with the limits that the test needs.
func quSettings(newPerDay, reviewsPerDay int) Settings {
	s := DefaultSettings()
	s.Enabled = true
	s.NewPerDay = newPerDay
	s.ReviewsPerDay = reviewsPerDay
	s.DayStartHour = 4
	return s
}

func quQueue(t *testing.T, v *vault.Vault, s Settings, cards []DeckCard, now time.Time) []DeckCard {
	t.Helper()
	q, err := BuildQueue(v, s, cards, now)
	if err != nil {
		t.Fatalf("BuildQueue at %s gave an error: %v", now.Format(time.RFC3339), err)
	}
	return q
}

func quNames(cards []DeckCard) []string {
	out := make([]string, len(cards))
	for i, c := range cards {
		out[i] = c.Path + "#" + c.Key
	}
	return out
}

func quHas(cards []DeckCard, path string) bool {
	for _, c := range cards {
		if c.Path == path {
			return true
		}
	}
	return false
}

func quReverse(cards []DeckCard) []DeckCard {
	out := make([]DeckCard, len(cards))
	for i, c := range cards {
		out[len(cards)-1-i] = c
	}
	return out
}

func quSameList(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestQueueDueFirstOldestFirstThenNew(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	for _, name := range []string{"D1", "D2", "D3", "Later", "N1", "N2"} {
		id := "fc-" + name
		if name[0] == 'N' {
			id = ""
		}
		scWrite(t, root, "flashcards/"+name+".md", quPage(id, "physics"))
	}
	quSeed(t, v, "fc-D1", "flashcards/D1.md", "front", quRecord(now.Add(-5*time.Hour)))
	quSeed(t, v, "fc-D2", "flashcards/D2.md", "front", quRecord(now.Add(-30*time.Hour)))
	quSeed(t, v, "fc-D3", "flashcards/D3.md", "front", quRecord(now.Add(-2*time.Hour)))
	quSeed(t, v, "fc-Later", "flashcards/Later.md", "front", quRecord(now.Add(time.Hour)))

	deck := quDeck(t, v, now)
	input := quReverse(deck.Cards)
	var wantNew []string
	for _, c := range input {
		if !c.HasState {
			wantNew = append(wantNew, c.Path+"#"+c.Key)
		}
	}
	if len(wantNew) != 2 {
		t.Fatalf("the test deck has %d new cards, want 2", len(wantNew))
	}

	got := quNames(quQueue(t, v, quSettings(20, 200), input, now))
	want := append([]string{"flashcards/D2.md#front", "flashcards/D1.md#front", "flashcards/D3.md#front"}, wantNew...)
	if !quSameList(got, want) {
		t.Errorf("the queue is\n  %v\nwant the due cards, oldest first, then the new cards in the order of the list\n  %v", got, want)
	}
}

func TestNewPerDayLimit(t *testing.T) {
	now := quAt(10, 12, 0)
	setup := func(t *testing.T, graded int) (*vault.Vault, []DeckCard) {
		v, root := scVault(t)
		for i := 1; i <= 5; i++ {
			scWrite(t, root, fmt.Sprintf("flashcards/N%d.md", i), quPage("", "physics"))
		}
		for i := 1; i <= graded; i++ {
			id := fmt.Sprintf("fc-G%d", i)
			scWrite(t, root, fmt.Sprintf("flashcards/G%d.md", i), quPage(id, "physics"))
			rec := quRecord(now.Add(48*time.Hour), quEntry(PhaseNew, quAt(10, 6, 0)))
			rec.State.Phase = PhaseLearning
			quSeed(t, v, id, fmt.Sprintf("flashcards/G%d.md", i), "front", rec)
		}
		return v, quDeck(t, v, now).Cards
	}

	t.Run("two new cards in one learning day", func(t *testing.T) {
		v, cards := setup(t, 0)
		var all []string
		for _, c := range cards {
			all = append(all, c.Path+"#"+c.Key)
		}
		got := quNames(quQueue(t, v, quSettings(2, 200), cards, now))
		if !quSameList(got, all[:2]) {
			t.Errorf("the queue is %v, want the first 2 new cards %v", got, all[:2])
		}
	})
	t.Run("a new card that the log shows today uses the limit", func(t *testing.T) {
		v, cards := setup(t, 1)
		got := quQueue(t, v, quSettings(2, 200), cards, now)
		if len(got) != 1 {
			t.Errorf("the queue holds %d cards (%v), want 1 new card because 1 new card was graded today", len(got), quNames(got))
		}
	})
	t.Run("the limit zero gives no new card", func(t *testing.T) {
		v, cards := setup(t, 0)
		if got := quQueue(t, v, quSettings(0, 200), cards, now); len(got) != 0 {
			t.Errorf("the queue holds %v, want no card with newPerDay 0", quNames(got))
		}
	})
}

func TestReviewsPerDayLimit(t *testing.T) {
	now := quAt(10, 12, 0)
	setup := func(t *testing.T, entries ...time.Time) (*vault.Vault, []DeckCard) {
		v, root := scVault(t)
		for i := 1; i <= 5; i++ {
			id := fmt.Sprintf("fc-D%d", i)
			rel := fmt.Sprintf("flashcards/D%d.md", i)
			scWrite(t, root, rel, quPage(id, "physics"))
			quSeed(t, v, id, rel, "front", quRecord(now.Add(-time.Duration(60-i)*time.Hour)))
		}
		if len(entries) > 0 {
			scWrite(t, root, "flashcards/Done.md", quPage("fc-Done", "physics"))
			var log []LogEntry
			for _, at := range entries {
				log = append(log, quEntry(PhaseReview, at))
			}
			quSeed(t, v, "fc-Done", "flashcards/Done.md", "front", quRecord(now.Add(72*time.Hour), log...))
		}
		return v, quDeck(t, v, now).Cards
	}
	oldest := []string{"flashcards/D1.md#front", "flashcards/D2.md#front", "flashcards/D3.md#front"}

	t.Run("three of five due cards", func(t *testing.T) {
		v, cards := setup(t)
		got := quNames(quQueue(t, v, quSettings(20, 3), cards, now))
		if !quSameList(got, oldest) {
			t.Errorf("the queue is %v, want the 3 oldest due cards %v", got, oldest)
		}
	})
	t.Run("reviews of today use the limit", func(t *testing.T) {
		v, cards := setup(t, quAt(10, 5, 0), quAt(10, 9, 0))
		got := quNames(quQueue(t, v, quSettings(20, 3), cards, now))
		if !quSameList(got, oldest[:1]) {
			t.Errorf("the queue is %v, want 1 card because 2 reviews were made today", got)
		}
	})
	t.Run("reviews of the day before do not use the limit", func(t *testing.T) {
		// The learning day starts at 04:00, so 03:59 belongs to the day before.
		v, cards := setup(t, quAt(9, 22, 0), quAt(10, 3, 0), quAt(10, 3, 59))
		got := quNames(quQueue(t, v, quSettings(20, 3), cards, now))
		if !quSameList(got, oldest) {
			t.Errorf("the queue is %v, want 3 cards because the log entries are from the day before", got)
		}
	})
}

func TestNewCardsReturnAtDayStart(t *testing.T) {
	v, root := scVault(t)
	scWrite(t, root, "flashcards/N1.md", quPage("", "physics"))
	scWrite(t, root, "flashcards/N2.md", quPage("", "physics"))
	scWrite(t, root, "flashcards/G.md", quPage("fc-G", "physics"))
	rec := quRecord(quAt(20, 8, 0), quEntry(PhaseNew, quAt(10, 5, 0)))
	rec.State.Phase = PhaseLearning
	quSeed(t, v, "fc-G", "flashcards/G.md", "front", rec)
	cards := quDeck(t, v, quAt(11, 3, 59)).Cards

	s := quSettings(1, 200)
	if got := quQueue(t, v, s, cards, quAt(11, 3, 59)); len(got) != 0 {
		t.Errorf("at 03:59 the queue holds %v, want no new card because the new-card limit is reached", quNames(got))
	}
	if got := quQueue(t, v, s, cards, quAt(11, 4, 0)); len(got) != 1 {
		t.Errorf("at 04:00 the queue holds %d cards (%v), want 1 new card because a new learning day starts", len(got), quNames(got))
	}
}

func TestDueAtThreeThirtyNotQueuedAtThree(t *testing.T) {
	v, root := scVault(t)
	scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
	due := quAt(10, 3, 30)
	quSeed(t, v, "fc-A", "flashcards/A.md", "front", quRecord(due))
	cards := quDeck(t, v, quAt(10, 3, 0)).Cards
	s := quSettings(20, 200)

	if got := quQueue(t, v, s, cards, quAt(10, 3, 0)); len(got) != 0 {
		t.Errorf("at 03:00 the queue holds %v, want no card because the due point is 03:30", quNames(got))
	}
	if got := quQueue(t, v, s, cards, due); len(got) != 1 {
		t.Errorf("at 03:30 the queue holds %d cards, want 1 card because the due point is reached", len(got))
	}
	if got := quQueue(t, v, s, cards, quAt(10, 4, 30)); len(got) != 1 {
		t.Errorf("at 04:30 the queue holds %d cards, want 1 card", len(got))
	}
}

func TestQueueForGroupAndFilter(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	pages := []struct{ name, field string }{
		{"T1", "thermodynamics"}, {"T2", "thermodynamics"}, {"B1", "biology"}, {"B2", "biology"},
	}
	for i, p := range pages {
		scWrite(t, root, "flashcards/"+p.name+".md", quPage("fc-"+p.name, p.field))
		quSeed(t, v, "fc-"+p.name, "flashcards/"+p.name+".md", "front", quRecord(now.Add(-time.Duration(i+1)*time.Hour)))
	}
	deck := quDeck(t, v, now)
	s := quSettings(20, 200)

	var group []DeckCard
	for _, g := range GroupCards(deck, "field", now).Groups {
		if g.Name == "thermodynamics" {
			group = g.Cards
		}
	}
	got := quQueue(t, v, s, group, now)
	if len(got) != 2 || !quHas(got, "flashcards/T1.md") || !quHas(got, "flashcards/T2.md") {
		t.Errorf("the queue for the group is %v, want only T1 and T2", quNames(got))
	}

	got = quQueue(t, v, s, FilterCards(deck, "field:biology"), now)
	if len(got) != 2 || !quHas(got, "flashcards/B1.md") || !quHas(got, "flashcards/B2.md") {
		t.Errorf("the queue for the filter is %v, want only B1 and B2", quNames(got))
	}
}

// quDueCards writes five due review cards and, when entries is not empty, one
// card with a log entry for each element. It gives the scanned cards.
func quDueCards(t *testing.T, now time.Time, entries []LogEntry) (*vault.Vault, []DeckCard) {
	t.Helper()
	v, root := scVault(t)
	for i := 1; i <= 5; i++ {
		id := fmt.Sprintf("fc-D%d", i)
		rel := fmt.Sprintf("flashcards/D%d.md", i)
		scWrite(t, root, rel, quPage(id, "physics"))
		quSeed(t, v, id, rel, "front", quRecord(now.Add(-time.Duration(60-i)*time.Hour)))
	}
	if len(entries) > 0 {
		scWrite(t, root, "flashcards/Done.md", quPage("fc-Done", "physics"))
		quSeed(t, v, "fc-Done", "flashcards/Done.md", "front", quRecord(now.Add(72*time.Hour), entries...))
	}
	return v, quDeck(t, v, now).Cards
}

func TestReviewsPerDayCountsOnlyReviewPhaseGrades(t *testing.T) {
	now := quAt(10, 12, 0)
	// Each entry has the phase of the card before the grade.
	grade := func(phase Phase, g Grade, hour int) LogEntry {
		e := quEntry(phase, quAt(10, hour, 0))
		e.Grade = g
		return e
	}

	t.Run("a grade of a card in the Review phase counts, also Again", func(t *testing.T) {
		v, cards := quDueCards(t, now, []LogEntry{
			grade(PhaseReview, GradeAgain, 5), grade(PhaseReview, GradeEasy, 6),
		})
		if got := quQueue(t, v, quSettings(20, 3), cards, now); len(got) != 1 {
			t.Errorf("the queue holds %d cards (%v), want 1 because 2 grades of Review cards were made today", len(got), quNames(got))
		}
	})
	t.Run("grades in learning and relearning steps do not count", func(t *testing.T) {
		v, cards := quDueCards(t, now, []LogEntry{
			grade(PhaseLearning, GradeGood, 5), grade(PhaseLearning, GradeAgain, 6),
			grade(PhaseRelearning, GradeGood, 7), grade(PhaseRelearning, GradeAgain, 8),
		})
		if got := quQueue(t, v, quSettings(20, 3), cards, now); len(got) != 3 {
			t.Errorf("the queue holds %d cards (%v), want 3 because grades in steps do not count", len(got), quNames(got))
		}
	})
	t.Run("a first grade counts only for the new-card limit", func(t *testing.T) {
		v, cards := quDueCards(t, now, []LogEntry{
			grade(PhaseNew, GradeGood, 5), grade(PhaseNew, GradeAgain, 6), grade(PhaseNew, GradeEasy, 7),
		})
		if got := quQueue(t, v, quSettings(20, 3), cards, now); len(got) != 3 {
			t.Errorf("the queue holds %d cards (%v), want 3 because first grades do not count for reviews", len(got), quNames(got))
		}
	})
}
