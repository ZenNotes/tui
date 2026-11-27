package flashcards

import "time"

// Grade is the answer of the user to one card.
type Grade int

// The four grades. Each other value is not valid.
const (
	GradeAgain Grade = iota + 1
	GradeHard
	GradeGood
	GradeEasy
)

// Valid reports whether the grade is one of the four grades.
func (g Grade) Valid() bool { return g >= GradeAgain && g <= GradeEasy }

// Phase is the learning phase of a card. The zero value is PhaseNew.
type Phase int

// The four phases of a card.
const (
	PhaseNew Phase = iota
	PhaseLearning
	PhaseReview
	PhaseRelearning
)

func (p Phase) String() string {
	switch p {
	case PhaseNew:
		return "new"
	case PhaseLearning:
		return "learning"
	case PhaseReview:
		return "review"
	case PhaseRelearning:
		return "relearning"
	}
	return "unknown"
}

// CardState is the schedule of one card. It has no type from the scheduler
// library, so zn can write it to disk as it is.
type CardState struct {
	Phase          Phase
	Due            time.Time
	LastReview     time.Time
	Reps           int
	Lapses         int
	Stability      float64
	Difficulty     float64
	ScheduledDays  int
	RemainingSteps int
}

// LogEntry records one grade. It comes only from the inputs of Next.
type LogEntry struct {
	Grade          Grade
	Review         time.Time
	Phase          Phase
	Due            time.Time
	ScheduledDays  int
	Stability      float64
	Difficulty     float64
	RemainingSteps int
}

// Scheduler computes the state of a card after one grade.
type Scheduler interface {
	// Next returns the state after the grade, and the log entry. It gives an
	// error for a grade that is not valid or for a state that is not valid.
	Next(state CardState, grade Grade, now time.Time) (CardState, LogEntry, error)
}
