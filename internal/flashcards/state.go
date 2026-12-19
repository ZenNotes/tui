package flashcards

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// stamp is a time in a state file. A null value, an empty string and the zero
// time all mean that the value is clear.
type stamp time.Time

func toStamp(t time.Time) *stamp {
	if t.IsZero() {
		return nil
	}
	s := stamp(t)
	return &s
}

func (s stamp) MarshalJSON() ([]byte, error) { return time.Time(s).MarshalJSON() }

func (s *stamp) UnmarshalJSON(b []byte) error {
	if t := strings.TrimSpace(string(b)); t == "null" || t == `""` {
		*s = stamp{}
		return nil
	}
	var t time.Time
	if err := t.UnmarshalJSON(b); err != nil {
		return err
	}
	*s = stamp(t)
	return nil
}

// StateVersion is the version of the page state file that zn reads and writes.
const StateVersion = 1

// MaxLogEntries is the number of log entries that the file keeps for a card.
const MaxLogEntries = 20

// ErrUnknownVersion means that the state file has a version that zn does not
// know. zn does not read or change such a file.
var ErrUnknownVersion = errors.New("flashcard state file has an unknown version")

// CardRecord is the schedule and the log of one card. The log is oldest first.
type CardRecord struct {
	State CardState
	Log   []LogEntry
	// MissingSince is the time of the first scan that did not find the card.
	// The zero time means that the card is not missing.
	MissingSince time.Time
}

// PageState is the state of all the cards of one page. The map key is the
// card key. The state holds no card text.
type PageState struct {
	ID    string
	Path  string
	Cards map[string]CardRecord
	// MissingSince is the time of the first scan that did not find the page.
	// The zero time means that the page is not missing.
	MissingSince time.Time
}

type fileState struct {
	Version      int                 `json:"version"`
	ID           string              `json:"id"`
	Path         string              `json:"path"`
	MissingSince *stamp              `json:"missingSince,omitempty"`
	Cards        map[string]fileCard `json:"cards"`
}

type fileCard struct {
	Phase      string       `json:"phase"`
	Due        time.Time    `json:"due"`
	LastReview time.Time    `json:"lastReview"`
	Reps       int          `json:"reps"`
	Lapses     int          `json:"lapses"`
	FSRS       fileFSRS     `json:"fsrs"`
	Log        []fileLogRow `json:"log"`

	MissingSince *stamp `json:"missingSince,omitempty"`
}

type fileFSRS struct {
	Stability      float64 `json:"stability"`
	Difficulty     float64 `json:"difficulty"`
	ScheduledDays  int     `json:"scheduledDays"`
	RemainingSteps int     `json:"remainingSteps"`
}

type fileLogRow struct {
	Grade          int       `json:"grade"`
	Review         time.Time `json:"review"`
	Phase          string    `json:"phase"`
	Due            time.Time `json:"due"`
	ScheduledDays  int       `json:"scheduledDays"`
	Stability      float64   `json:"stability"`
	Difficulty     float64   `json:"difficulty"`
	RemainingSteps int       `json:"remainingSteps"`
}

func parsePhase(s string) (Phase, error) {
	for p := PhaseNew; p <= PhaseRelearning; p++ {
		if p.String() == s {
			return p, nil
		}
	}
	return PhaseNew, fmt.Errorf("flashcard state file has an unknown phase %q", s)
}

// encodeState gives the bytes of a state file.
func encodeState(p PageState) ([]byte, error) {
	out := fileState{Version: StateVersion, ID: p.ID, Path: p.Path, Cards: map[string]fileCard{}}
	out.MissingSince = toStamp(p.MissingSince)
	for key, rec := range p.Cards {
		c := fileCard{
			Phase:      rec.State.Phase.String(),
			Due:        rec.State.Due,
			LastReview: rec.State.LastReview,
			Reps:       rec.State.Reps,
			Lapses:     rec.State.Lapses,
			FSRS: fileFSRS{
				Stability:      rec.State.Stability,
				Difficulty:     rec.State.Difficulty,
				ScheduledDays:  rec.State.ScheduledDays,
				RemainingSteps: rec.State.RemainingSteps,
			},
			Log:          []fileLogRow{},
			MissingSince: toStamp(rec.MissingSince),
		}
		for _, e := range rec.Log {
			c.Log = append(c.Log, fileLogRow{
				Grade: int(e.Grade), Review: e.Review, Phase: e.Phase.String(), Due: e.Due,
				ScheduledDays: e.ScheduledDays, Stability: e.Stability,
				Difficulty: e.Difficulty, RemainingSteps: e.RemainingSteps,
			})
		}
		out.Cards[key] = c
	}
	return json.MarshalIndent(out, "", "  ")
}

// decodeState reads the bytes of a state file. It checks the version first.
func decodeState(data []byte) (PageState, error) {
	var head struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return PageState{}, fmt.Errorf("flashcard state file is not valid: %w", err)
	}
	if head.Version != StateVersion {
		return PageState{}, fmt.Errorf("%w: version %d", ErrUnknownVersion, head.Version)
	}
	var in fileState
	if err := json.Unmarshal(data, &in); err != nil {
		return PageState{}, fmt.Errorf("flashcard state file is not valid: %w", err)
	}
	out := PageState{ID: in.ID, Path: in.Path, Cards: map[string]CardRecord{}}
	if in.MissingSince != nil {
		out.MissingSince = time.Time(*in.MissingSince)
	}
	for key, c := range in.Cards {
		ph, err := parsePhase(c.Phase)
		if err != nil {
			return PageState{}, err
		}
		rec := CardRecord{State: CardState{
			Phase: ph, Due: c.Due, LastReview: c.LastReview, Reps: c.Reps, Lapses: c.Lapses,
			Stability: c.FSRS.Stability, Difficulty: c.FSRS.Difficulty,
			ScheduledDays: c.FSRS.ScheduledDays, RemainingSteps: c.FSRS.RemainingSteps,
		}}
		if c.MissingSince != nil {
			rec.MissingSince = time.Time(*c.MissingSince)
		}
		for _, r := range c.Log {
			lp, err := parsePhase(r.Phase)
			if err != nil {
				return PageState{}, err
			}
			rec.Log = append(rec.Log, LogEntry{
				Grade: Grade(r.Grade), Review: r.Review, Phase: lp, Due: r.Due,
				ScheduledDays: r.ScheduledDays, Stability: r.Stability,
				Difficulty: r.Difficulty, RemainingSteps: r.RemainingSteps,
			})
		}
		out.Cards[key] = rec
	}
	return out, nil
}
