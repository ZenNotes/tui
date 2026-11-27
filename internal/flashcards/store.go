package flashcards

import (
	"errors"
	"os"
	"sort"

	"github.com/ZenNotes/tui/internal/vault"
)

// Store reads and writes the page state files through the vault.
type Store struct {
	v *vault.Vault
}

// NewStore gives a Store for the vault.
func NewStore(v *vault.Vault) *Store { return &Store{v: v} }

// Load reads the state file of a page. The error matches os.ErrNotExist for a
// missing file, and ErrUnknownVersion for a version that zn does not know.
func (s *Store) Load(id string) (PageState, error) {
	data, err := s.v.ReadFlashcardState(id)
	if err != nil {
		return PageState{}, err
	}
	return decodeState(data)
}

// Save merges the state with the file and writes the result. It reads the
// file again first, so a later review from another client is not lost. It
// writes nothing when the file has an unknown version.
func (s *Store) Save(p PageState) error {
	merged := PageState{ID: p.ID, Path: p.Path, MissingSince: p.MissingSince, Cards: map[string]CardRecord{}}
	data, err := s.v.ReadFlashcardState(p.ID)
	switch {
	case err == nil:
		disk, derr := decodeState(data)
		if derr != nil {
			return derr
		}
		for key, rec := range disk.Cards {
			merged.Cards[key] = rec
		}
	case errors.Is(err, os.ErrNotExist):
		// A new file has nothing to merge.
	default:
		return err
	}
	for key, mine := range p.Cards {
		merged.Cards[key] = mergeRecord(merged.Cards[key], mine)
	}
	out, err := encodeState(merged)
	if err != nil {
		return err
	}
	return s.v.WriteFlashcardState(p.ID, out)
}

// mergeRecord keeps the state with the later last review. It joins the logs
// by time, drops duplicates, and keeps the newest entries.
func mergeRecord(disk, mine CardRecord) CardRecord {
	out := CardRecord{State: mine.State, MissingSince: mine.MissingSince}
	if disk.State.LastReview.After(mine.State.LastReview) {
		out.State = disk.State
	}
	all := append(append([]LogEntry{}, disk.Log...), mine.Log...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].Review.Before(all[j].Review) })
	for _, e := range all {
		if n := len(out.Log); n > 0 && out.Log[n-1].Review.Equal(e.Review) && out.Log[n-1].Grade == e.Grade {
			continue
		}
		out.Log = append(out.Log, e)
	}
	if len(out.Log) > MaxLogEntries {
		out.Log = out.Log[len(out.Log)-MaxLogEntries:]
	}
	return out
}
