package flashcards

import (
	"fmt"
	"time"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
)

// fsrsScheduler is the only type that uses the go-fsrs library.
type fsrsScheduler struct {
	lib *fsrs.FSRS
}

// NewFSRS returns a scheduler with the fuzz on. The fuzz comes from the
// inputs of each call, so the same inputs give the same result.
func NewFSRS(s FSRSSettings) Scheduler { return newFSRS(s, true) }

// newFSRSWithoutFuzz returns a scheduler with the fuzz off. The tests use it
// to replay the reference results of the library.
func newFSRSWithoutFuzz(s FSRSSettings) Scheduler { return newFSRS(s, false) }

func newFSRS(s FSRSSettings, fuzz bool) Scheduler {
	p := fsrs.DefaultParam()
	p.RequestRetention = s.DesiredRetention
	p.MaximumInterval = float64(s.MaximumIntervalDays)
	if len(s.Weights) > 0 {
		// A weights list that the library cannot migrate keeps the defaults.
		if w, err := fsrs.MigrateWeights(s.Weights); err == nil {
			p.W = w
		}
	}
	p.LearningSteps = stepMinutes(s.LearningSteps)
	p.RelearningSteps = stepMinutes(s.RelearningSteps)
	p.EnableShortTerm = true
	p.EnableFuzz = fuzz
	return &fsrsScheduler{lib: fsrs.NewFSRS(p)}
}

func stepMinutes(steps []time.Duration) []float64 {
	out := make([]float64, len(steps))
	for i, d := range steps {
		out[i] = float64(d) / float64(time.Minute)
	}
	return out
}

func (f *fsrsScheduler) Next(state CardState, grade Grade, now time.Time) (CardState, LogEntry, error) {
	if !grade.Valid() {
		return CardState{}, LogEntry{}, fmt.Errorf("flashcards: grade %d is not valid", int(grade))
	}
	if state.Reps < 0 || state.Lapses < 0 || state.ScheduledDays < 0 || state.RemainingSteps < 0 {
		return CardState{}, LogEntry{}, fmt.Errorf("flashcards: the card state has a negative count")
	}
	card := fsrs.Card{
		Due:            state.Due,
		Stability:      state.Stability,
		Difficulty:     state.Difficulty,
		ScheduledDays:  uint64(state.ScheduledDays),
		Reps:           uint64(state.Reps),
		Lapses:         uint64(state.Lapses),
		State:          fsrs.State(state.Phase),
		LastReview:     state.LastReview,
		RemainingSteps: state.RemainingSteps,
	}
	info, err := f.lib.Next(card, now, fsrs.Rating(grade))
	if err != nil {
		return CardState{}, LogEntry{}, err
	}
	next := CardState{
		Phase:          Phase(info.Card.State),
		Due:            info.Card.Due,
		LastReview:     info.Card.LastReview,
		Reps:           int(info.Card.Reps),
		Lapses:         int(info.Card.Lapses),
		Stability:      info.Card.Stability,
		Difficulty:     info.Card.Difficulty,
		ScheduledDays:  int(info.Card.ScheduledDays),
		RemainingSteps: info.Card.RemainingSteps,
	}
	entry := LogEntry{
		Grade:          grade,
		Review:         info.ReviewLog.Review,
		Phase:          Phase(info.ReviewLog.State),
		Due:            info.ReviewLog.Due,
		ScheduledDays:  int(info.ReviewLog.ScheduledDays),
		Stability:      info.ReviewLog.Stability,
		Difficulty:     info.ReviewLog.Difficulty,
		RemainingSteps: info.ReviewLog.RemainingSteps,
	}
	return next, entry, nil
}
