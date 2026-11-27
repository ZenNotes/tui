package flashcards

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/vault"
)

// These benchmarks measure NFR-002 and NFR-003. They are not acceptance
// gates. A normal "go test" does not run them. They run only with -bench.
// Each benchmark builds its fixture in a temporary folder before the timer
// starts, and it uses a fixed clock.

// benchNow is the fixed clock of the benchmarks.
var benchNow = time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)

// benchVault makes a vault with n card pages in 20 folders. When withState
// is true, each page also has a state file with one reviewed card.
func benchVault(b *testing.B, n int, withState bool) *vault.Vault {
	b.Helper()
	root := b.TempDir()
	v, err := vault.Open(root)
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < n; i++ {
		rel := fmt.Sprintf("flashcards/f%02d/card-%04d.md", i%20, i)
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			b.Fatal(err)
		}
		id := fmt.Sprintf("bench-%04d", i)
		text := "---\nflashcard: basic\nflashcard-id: " + id + "\nfield: topic" + fmt.Sprint(i%10) +
			"\n---\nFront " + fmt.Sprint(i) + "\n?\nBack " + fmt.Sprint(i) + "\n"
		if err := os.WriteFile(abs, []byte(text), 0o644); err != nil {
			b.Fatal(err)
		}
		if !withState {
			continue
		}
		due := benchNow.Add(time.Duration(i%30-15) * 24 * time.Hour)
		ps := PageState{ID: id, Path: rel, Cards: map[string]CardRecord{"front": {
			State: CardState{
				Phase: PhaseReview, Due: due, LastReview: due.Add(-72 * time.Hour),
				Reps: 3, Stability: 4.5, Difficulty: 5.25, ScheduledDays: 3,
			},
			Log: []LogEntry{{
				Grade: GradeGood, Review: due.Add(-72 * time.Hour), Phase: PhaseReview,
				Due: due, ScheduledDays: 3, Stability: 4.5, Difficulty: 5.25,
			}},
		}}}
		if err := NewStore(v).Save(ps); err != nil {
			b.Fatal(err)
		}
	}
	return v
}

// BenchmarkScan2000PagesAnd2000StateFiles measures one scan of 2,000 card
// pages and 2,000 state files (NFR-002, 500 ms at p95).
func BenchmarkScan2000PagesAnd2000StateFiles(b *testing.B) {
	v := benchVault(b, 2000, true)
	set := DefaultSettings()
	set.Enabled = true
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d, err := Scan(v, set, benchNow)
		if err != nil {
			b.Fatal(err)
		}
		if len(d.Cards) < 2000 {
			b.Fatalf("the scan gave %d cards, want at least 2000", len(d.Cards))
		}
	}
}

// BenchmarkGradeToNextCard measures one grade and the show of the next card
// (NFR-003, package part, 100 ms at p95). The queue has 2,000 new cards. When
// the session has no card left, the benchmark starts a new session with the
// timer stopped.
func BenchmarkGradeToNextCard(b *testing.B) {
	v := benchVault(b, 2000, false)
	set := DefaultSettings()
	set.Enabled = true
	deck, err := Scan(v, set, benchNow)
	if err != nil {
		b.Fatal(err)
	}
	queue := deck.Cards
	sch := NewFSRS(set.FSRS)
	s := NewSession(v, set, sch, queue)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, ok := s.Show(benchNow); !ok {
			b.StopTimer()
			s = NewSession(v, set, sch, queue)
			b.StartTimer()
		}
		if err := s.Grade(GradeEasy, benchNow); err != nil {
			b.Fatal(err)
		}
		s.Show(benchNow)
	}
}
