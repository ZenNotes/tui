package flashcards

import (
	"sort"
	"time"

	"github.com/ZenNotes/tui/internal/vault"
)

// learnAhead is the time before its due point in which a card in a learning
// step can show when no other card is due.
const learnAhead = 20 * time.Minute

// learningDayStart gives the start of the learning day that holds now. The day
// starts at hour o'clock in the zone of now.
func learningDayStart(now time.Time, hour int) time.Time {
	y, m, d := now.Date()
	if now.Hour() < hour {
		d--
	}
	return time.Date(y, m, d, hour, 0, 0, 0, now.Location())
}

// dayCounts holds the grades that the logs show for one learning day.
type dayCounts struct {
	New     int // grades of cards in the New phase
	Reviews int // grades of cards in the Review phase, also Again
}

// countToday reads the log entries of the learning day of now in all state
// files. A state file that zn cannot read does not count.
func countToday(v *vault.Vault, s Settings, now time.Time) (dayCounts, error) {
	var c dayCounts
	ids, err := v.ListFlashcardStates()
	if err != nil {
		return c, err
	}
	start := learningDayStart(now, s.DayStartHour)
	end := start.AddDate(0, 0, 1)
	store := NewStore(v)
	for _, id := range ids {
		st, err := store.Load(id)
		if err != nil {
			continue
		}
		for _, rec := range st.Cards {
			for _, e := range rec.Log {
				if e.Review.Before(start) || !e.Review.Before(end) {
					continue
				}
				// The phase of an entry is the phase before the grade.
				switch e.Phase {
				case PhaseNew:
					c.New++
				case PhaseReview:
					c.Reviews++
				}
			}
		}
	}
	return c, nil
}

// BuildQueue gives the cards to review at now, from the candidate cards. The
// due cards come first, the oldest due point first. The new cards follow in
// the order of the candidate list. The daily limits cut the queue. A card of
// a suspended page is not in the queue.
func BuildQueue(v *vault.Vault, s Settings, cards []DeckCard, now time.Time) ([]DeckCard, error) {
	used, err := countToday(v, s, now)
	if err != nil {
		return nil, err
	}
	var due, fresh []DeckCard
	for _, c := range cards {
		switch {
		case c.Suspended:
		case !c.HasState:
			fresh = append(fresh, c)
		case !c.State.Due.After(now):
			due = append(due, c)
		}
	}
	sort.SliceStable(due, func(i, j int) bool { return due[i].State.Due.Before(due[j].State.Due) })

	reviewsLeft := s.ReviewsPerDay - used.Reviews
	newLeft := s.NewPerDay - used.New
	queue := make([]DeckCard, 0, len(due)+len(fresh))
	for _, c := range due {
		// Only a card in the Review phase uses the review limit.
		if c.State.Phase == PhaseReview {
			if reviewsLeft <= 0 {
				continue
			}
			reviewsLeft--
		}
		queue = append(queue, c)
	}
	for _, c := range fresh {
		if newLeft <= 0 {
			break
		}
		newLeft--
		queue = append(queue, c)
	}
	return queue, nil
}
