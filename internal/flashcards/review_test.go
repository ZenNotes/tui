package flashcards

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/vault"
)

// These tests check the review session: the grade, the durable write, the
// first flashcard-id and the undo. They use the helpers of queue_test.go and
// scan_test.go. The tests need this surface in package flashcards:
//
//	// NewSession starts a review of the queue. The first card of the queue
//	// shows first. The scheduler gives the next state of a grade.
//	func NewSession(v *vault.Vault, s Settings, sch Scheduler, queue []DeckCard) *Session
//
//	// Show gives the card that the user reviews at now. ok is false when no
//	// card is left to show. A card that a grade left in the Learning or
//	// Relearning phase stays in the session. It shows when its due point is at
//	// or before now. When only such cards are left and none is due, Show gives
//	// the one with the earliest due point if that point is at most 20 minutes
//	// after now (learn ahead). A card with a later due point leaves the
//	// session. A card that a grade moved to the Review phase leaves the
//	// session. A due card of the queue shows before a learn-ahead card.
//	func (s *Session) Show(now time.Time) (card DeckCard, ok bool)
//
//	// Grade grades the shown card at now. It writes the new state of the card
//	// to the state file before it returns, and then the next card shows. A
//	// card with no flashcard-id on its page gets a new id first, and the page
//	// changes in no other line. A card whose page has the id of another page
//	// that already has a schedule also gets a new id. A write that fails
//	// gives an error, keeps the old state, and keeps the card shown.
//	// While a grade runs, a second Grade does nothing.
//	func (s *Session) Grade(g Grade, now time.Time) error
//
//	// Undo puts back the state of the card that the last Grade graded, and
//	// removes the log entry of that grade. The card shows again. The write
//	// is not merged by LastReview.
//	func (s *Session) Undo() error
//
//	// Busy reports that a grade or an undo runs.
//	func (s *Session) Busy() bool

var rvIDRe = regexp.MustCompile(`^flashcard-id: ([A-Za-z0-9_-]{1,64})$`)

func rvSession(t *testing.T, v *vault.Vault, s Settings, queue []DeckCard) *Session {
	t.Helper()
	return NewSession(v, s, NewFSRS(s.FSRS), queue)
}

// rvCard finds one card of a scan.
func rvCard(t *testing.T, d Deck, path, key string) DeckCard {
	t.Helper()
	c, ok := scCard(d, path, key)
	if !ok {
		t.Fatalf("the scan has no card %s#%s", path, key)
	}
	return c
}

func rvShown(t *testing.T, s *Session, now time.Time) DeckCard {
	t.Helper()
	c, ok := s.Show(now)
	if !ok {
		t.Fatal("Show gave no card")
	}
	return c
}

func rvLoad(t *testing.T, v *vault.Vault, id string) PageState {
	t.Helper()
	st, err := NewStore(v).Load(id)
	if err != nil {
		t.Fatalf("Load of state %q: %v", id, err)
	}
	return st
}

func rvSameState(a, b CardState) bool {
	return a.Phase == b.Phase && a.Due.Equal(b.Due) && a.LastReview.Equal(b.LastReview) &&
		a.Reps == b.Reps && a.Lapses == b.Lapses && a.Stability == b.Stability &&
		a.Difficulty == b.Difficulty && a.ScheduledDays == b.ScheduledDays &&
		a.RemainingSteps == b.RemainingSteps
}

func rvSameEntry(a, b LogEntry) bool {
	return a.Grade == b.Grade && a.Review.Equal(b.Review) && a.Phase == b.Phase &&
		a.Due.Equal(b.Due) && a.ScheduledDays == b.ScheduledDays && a.Stability == b.Stability &&
		a.Difficulty == b.Difficulty && a.RemainingSteps == b.RemainingSteps
}

func rvReadPage(t *testing.T, v *vault.Vault, rel string) string {
	t.Helper()
	text, err := v.ReadCardPage(rel)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestFirstGradeStoresFSRSState(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
	set := quSettings(20, 200)
	s := rvSession(t, v, set, quDeck(t, v, now).Cards)

	if err := s.Grade(GradeGood, now); err != nil {
		t.Fatalf("Grade gave an error: %v", err)
	}

	wantState, wantEntry, err := NewFSRS(set.FSRS).Next(CardState{}, GradeGood, now)
	if err != nil {
		t.Fatal(err)
	}
	rec, ok := rvLoad(t, v, "fc-A").Cards["front"]
	if !ok {
		t.Fatal("the state file has no record for the card front")
	}
	if !rvSameState(rec.State, wantState) {
		t.Errorf("the stored state is\n  %+v\nwant the go-fsrs result for the same inputs\n  %+v", rec.State, wantState)
	}
	if rec.State.Stability == 0 || rec.State.Difficulty == 0 || rec.State.Due.IsZero() {
		t.Errorf("the stored state has no FSRS fields: %+v", rec.State)
	}
	if len(rec.Log) != 1 || !rvSameEntry(rec.Log[0], wantEntry) {
		t.Errorf("the stored log is %+v, want the one entry %+v", rec.Log, wantEntry)
	}
}

func TestGradeOneReversedCardKeepsOther(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/R.md",
		"---\nflashcard: reversed\nflashcard-id: fc-R\n---\nF\n?\nB\n")
	other := quRecord(now.Add(-time.Hour), quEntry(PhaseReview, now.Add(-73*time.Hour)))
	quSeed(t, v, "fc-R", "flashcards/R.md", "back", other)
	d := quDeck(t, v, now)
	front := rvCard(t, d, "flashcards/R.md", "front")
	if front.HasState {
		t.Fatal("the front card must be new for this test")
	}
	s := rvSession(t, v, quSettings(20, 200), []DeckCard{front})

	if err := s.Grade(GradeGood, now); err != nil {
		t.Fatalf("Grade gave an error: %v", err)
	}

	st := rvLoad(t, v, "fc-R")
	if _, ok := st.Cards["front"]; !ok {
		t.Error("the front card has no state after the grade")
	}
	back, ok := st.Cards["back"]
	if !ok {
		t.Fatal("the state of the other card is gone")
	}
	if !rvSameState(back.State, other.State) || len(back.Log) != 1 || !rvSameEntry(back.Log[0], other.Log[0]) {
		t.Errorf("the state of the other card changed to %+v with log %+v", back.State, back.Log)
	}
}

func TestGradeWritesStateBeforeNextCard(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
	scWrite(t, root, "flashcards/B.md", quPage("fc-B", "physics"))
	quSeed(t, v, "fc-A", "flashcards/A.md", "front", quRecord(now.Add(-2*time.Hour)))
	quSeed(t, v, "fc-B", "flashcards/B.md", "front", quRecord(now.Add(-time.Hour)))
	set := quSettings(20, 200)
	s := rvSession(t, v, set, quQueue(t, v, set, quDeck(t, v, now).Cards, now))

	if first := rvShown(t, s, now); first.Path != "flashcards/A.md" {
		t.Fatalf("the first card is %s, want flashcards/A.md", first.Path)
	}
	before := rvLoad(t, v, "fc-A").Cards["front"]
	if err := s.Grade(GradeGood, now); err != nil {
		t.Fatalf("Grade gave an error: %v", err)
	}

	if next := rvShown(t, s, now); next.Path != "flashcards/B.md" {
		t.Errorf("the next card is %s, want flashcards/B.md", next.Path)
	}
	if s.Busy() {
		t.Error("the session is busy after Grade returned")
	}
	after := rvLoad(t, v, "fc-A").Cards["front"]
	if !after.State.LastReview.Equal(now) || !after.State.Due.After(now) {
		t.Errorf("the state file of the graded card holds %+v, want the review at %s and a later due point", after.State, now)
	}
	if len(after.Log) != len(before.Log)+1 {
		t.Errorf("the log has %d entries, want %d", len(after.Log), len(before.Log)+1)
	}
}

// rvReadOnlyState makes the state folder not writable. The test skips when
// the process ignores the file mode, for example for root.
func rvReadOnlyState(t *testing.T, root string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("the process runs as root, so a read-only folder does not refuse a write")
	}
	dir := filepath.Join(root, ".zennotes", "flashcards")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	probe := filepath.Join(dir, "probe.tmp")
	if f, err := os.Create(probe); err == nil {
		f.Close()
		os.Remove(probe)
		t.Skip("the folder mode does not stop a write on this file system")
	}
}

func TestGradeErrorKeepsStateAndCard(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
	quSeed(t, v, "fc-A", "flashcards/A.md", "front", quRecord(now.Add(-time.Hour)))
	set := quSettings(20, 200)
	cards := quDeck(t, v, now).Cards
	s := rvSession(t, v, set, quQueue(t, v, set, cards, now))
	before := scRaw(t, v, "fc-A")
	rvReadOnlyState(t, root)

	if err := s.Grade(GradeGood, now); err == nil {
		t.Fatal("Grade gave no error for a state folder that is not writable")
	}

	if after := scRaw(t, v, "fc-A"); !bytes.Equal(before, after) {
		t.Errorf("the state file changed after a failed write\nbefore: %s\nafter:  %s", before, after)
	}
	if c, ok := s.Show(now); !ok || c.Path != "flashcards/A.md" {
		t.Errorf("Show gives %v, %v, want the same card again", c, ok)
	}
	if got := quQueue(t, v, set, cards, now); !quHas(got, "flashcards/A.md") {
		t.Errorf("the queue is %v, want the card to stay in it", quNames(got))
	}
	if s.Busy() {
		t.Error("the session is busy after a failed Grade")
	}
}

func TestFirstGradeWritesFlashcardID(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	original := "---\nflashcard: basic\nfield: physics\nlevel: [exam, basics]\n---\nFront line\n\n?\nBack line\n"
	scWrite(t, root, "flashcards/A.md", original)
	s := rvSession(t, v, quSettings(20, 200), quDeck(t, v, now).Cards)

	if err := s.Grade(GradeGood, now); err != nil {
		t.Fatalf("Grade gave an error: %v", err)
	}

	page := rvReadPage(t, v, "flashcards/A.md")
	var id string
	var rest []string
	for _, line := range strings.Split(page, "\n") {
		if m := rvIDRe.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil && id == "" {
			id = m[1]
			continue
		}
		rest = append(rest, line)
	}
	if id == "" {
		t.Fatalf("the page has no flashcard-id line:\n%s", page)
	}
	if got := strings.Join(rest, "\n"); got != original {
		t.Errorf("a line other than flashcard-id changed\nwant: %q\ngot:  %q", original, got)
	}
	if p := ParsePage("flashcards/A.md", page); p.ID != id || p.Problem != "" {
		t.Errorf("the page parses with id %q and problem %q, want id %q and no problem", p.ID, p.Problem, id)
	}
	if rec, ok := rvLoad(t, v, id).Cards["front"]; !ok || rec.State.LastReview.IsZero() {
		t.Errorf("the state file %q has no graded record for the card", id)
	}
}

func TestDuplicateIDPageGetsNewIDOnGrade(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/A.md", quPage("fc-dup", "physics"))
	scWrite(t, root, "flashcards/B.md", quPage("fc-dup", "physics"))
	rec := quRecord(now.Add(-time.Hour))
	quSeed(t, v, "fc-dup", "flashcards/A.md", "front", rec)
	d := quDeck(t, v, now)
	b := rvCard(t, d, "flashcards/B.md", "front")
	if b.HasState {
		t.Fatal("the page B must have no schedule for this test")
	}
	pageA := rvReadPage(t, v, "flashcards/A.md")
	stateBefore := scRaw(t, v, "fc-dup")
	s := rvSession(t, v, quSettings(20, 200), []DeckCard{b})

	if err := s.Grade(GradeGood, now); err != nil {
		t.Fatalf("Grade gave an error: %v", err)
	}

	pb := ParsePage("flashcards/B.md", rvReadPage(t, v, "flashcards/B.md"))
	if pb.ID == "" || pb.ID == "fc-dup" {
		t.Fatalf("the page B has id %q, want a new id", pb.ID)
	}
	if got := rvReadPage(t, v, "flashcards/A.md"); got != pageA {
		t.Errorf("the page A changed:\n%s", got)
	}
	if after := scRaw(t, v, "fc-dup"); !bytes.Equal(after, stateBefore) {
		t.Errorf("the state of the page A changed:\n%s", after)
	}
	if r, ok := rvLoad(t, v, pb.ID).Cards["front"]; !ok || r.State.LastReview.IsZero() {
		t.Errorf("the state file %q has no graded record for the card B", pb.ID)
	}
}

func TestUndoRestoresEarlierState(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
	scWrite(t, root, "flashcards/B.md", quPage("fc-B", "physics"))
	earlier := quRecord(now.Add(-time.Hour), quEntry(PhaseReview, now.Add(-73*time.Hour)))
	quSeed(t, v, "fc-A", "flashcards/A.md", "front", earlier)
	quSeed(t, v, "fc-B", "flashcards/B.md", "front", quRecord(now.Add(-30*time.Minute)))
	set := quSettings(20, 200)
	s := rvSession(t, v, set, quQueue(t, v, set, quDeck(t, v, now).Cards, now))

	if err := s.Grade(GradeGood, now); err != nil {
		t.Fatalf("Grade gave an error: %v", err)
	}
	if got := rvLoad(t, v, "fc-A").Cards["front"]; len(got.Log) != 2 {
		t.Fatalf("after the grade the log has %d entries, want 2", len(got.Log))
	}
	if err := s.Undo(); err != nil {
		t.Fatalf("Undo gave an error: %v", err)
	}

	got := rvLoad(t, v, "fc-A").Cards["front"]
	if !rvSameState(got.State, earlier.State) {
		t.Errorf("the state after undo is\n  %+v\nwant the earlier state\n  %+v", got.State, earlier.State)
	}
	if len(got.Log) != 1 || !rvSameEntry(got.Log[0], earlier.Log[0]) {
		t.Errorf("the log after undo is %+v, want only the earlier entry", got.Log)
	}
	if c, ok := s.Show(now); !ok || c.Path != "flashcards/A.md" {
		t.Errorf("Show gives %v, %v after undo, want the card A again", c, ok)
	}
}

func TestUndoGivesBackDailyLimit(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/N.md", quPage("fc-N", "physics"))
	set := quSettings(1, 200)
	cards := quDeck(t, v, now).Cards
	s := rvSession(t, v, set, quQueue(t, v, set, cards, now))

	if err := s.Grade(GradeGood, now); err != nil {
		t.Fatalf("Grade gave an error: %v", err)
	}
	if got := quQueue(t, v, set, cards, now); len(got) != 0 {
		t.Fatalf("after the grade the queue holds %v, want no card because the new-card limit is reached", quNames(got))
	}
	if err := s.Undo(); err != nil {
		t.Fatalf("Undo gave an error: %v", err)
	}
	if got := quQueue(t, v, set, cards, now); len(got) != 1 {
		t.Errorf("after undo the queue holds %v, want the new card again", quNames(got))
	}
}

func TestSecondGradeDuringWriteIsIgnored(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
	s := rvSession(t, v, quSettings(20, 200), quDeck(t, v, now).Cards)

	grades := []Grade{GradeAgain, GradeHard, GradeGood, GradeEasy, GradeGood, GradeHard, GradeEasy, GradeAgain}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, g := range grades {
		wg.Add(1)
		go func(g Grade) {
			defer wg.Done()
			<-start
			_ = s.Grade(g, now)
		}(g)
	}
	close(start)
	wg.Wait()

	rec := rvLoad(t, v, "fc-A").Cards["front"]
	if len(rec.Log) != 1 {
		t.Errorf("the log holds %d entries after %d grade keys at once, want 1 entry", len(rec.Log), len(grades))
	}
	if s.Busy() {
		t.Error("the session is busy after all grades returned")
	}
}

// rvSteps gives settings with one learning step and one relearning step.
func rvSteps(learn, relearn time.Duration) Settings {
	s := quSettings(20, 200)
	s.FSRS.LearningSteps = []time.Duration{learn}
	s.FSRS.RelearningSteps = []time.Duration{relearn}
	return s
}

// rvAfter reads the state of the front card of a page after a grade. It stops
// the test when the phase is not the phase that the test needs.
func rvAfter(t *testing.T, v *vault.Vault, id string, phase Phase) CardState {
	t.Helper()
	rec := rvLoad(t, v, id).Cards["front"]
	if rec.State.Phase != phase {
		t.Fatalf("the card is in the phase %s after the grade, want %s", rec.State.Phase, phase)
	}
	return rec.State
}

func TestLearningCardReturnsInSameSession(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
	scWrite(t, root, "flashcards/B.md", quPage("fc-B", "physics"))
	quSeed(t, v, "fc-B", "flashcards/B.md", "front", quRecord(now.Add(-time.Hour)))
	set := rvSteps(5*time.Minute, 10*time.Minute)
	d := quDeck(t, v, now)
	queue := []DeckCard{rvCard(t, d, "flashcards/A.md", "front"), rvCard(t, d, "flashcards/B.md", "front")}
	s := rvSession(t, v, set, queue)

	if err := s.Grade(GradeAgain, now); err != nil {
		t.Fatalf("Grade of A gave an error: %v", err)
	}
	due := rvAfter(t, v, "fc-A", PhaseLearning).Due
	if due.Sub(now) <= 0 || due.Sub(now) > 20*time.Minute {
		t.Fatalf("the learning card is due at %s, the test needs a due point within 20 minutes after %s", due, now)
	}
	if c := rvShown(t, s, now); c.Path != "flashcards/B.md" {
		t.Errorf("the shown card is %s, want the due card B before the learn-ahead card A", c.Path)
	}
	if err := s.Grade(GradeGood, now); err != nil {
		t.Fatalf("Grade of B gave an error: %v", err)
	}
	if c := rvShown(t, s, now); c.Path != "flashcards/A.md" {
		t.Errorf("the shown card is %s, want A again in the same session", c.Path)
	}
	if c := rvShown(t, s, due); c.Path != "flashcards/A.md" {
		t.Errorf("at the due point the shown card is %s, want A", c.Path)
	}
}

func TestLearnAheadWithinTwentyMinutes(t *testing.T) {
	now := quAt(10, 12, 0)
	cases := []struct {
		name  string
		step  time.Duration
		shows bool
	}{
		{"due in 15 minutes shows early", 15 * time.Minute, true},
		{"due in 20 minutes shows early", 20 * time.Minute, true},
		{"due in 30 minutes leaves the session", 30 * time.Minute, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, root := scVault(t)
			scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
			s := rvSession(t, v, rvSteps(tc.step, 10*time.Minute), quDeck(t, v, now).Cards)
			if err := s.Grade(GradeAgain, now); err != nil {
				t.Fatalf("Grade gave an error: %v", err)
			}
			due := rvAfter(t, v, "fc-A", PhaseLearning).Due
			if got := due.Sub(now); got != tc.step {
				t.Fatalf("the learning card is due after %s, the test needs %s", got, tc.step)
			}
			c, ok := s.Show(now)
			if ok != tc.shows {
				t.Errorf("Show gives %v, %v, want a card: %v", c, ok, tc.shows)
			}
		})
	}
}

func TestLearnAheadShowsEarliestDueFirst(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
	scWrite(t, root, "flashcards/C.md", quPage("fc-C", "physics"))
	s := rvSession(t, v, rvSteps(15*time.Minute, 10*time.Minute), quDeck(t, v, now).Cards)
	first := rvShown(t, s, now).Path

	if err := s.Grade(GradeAgain, now); err != nil {
		t.Fatalf("first Grade gave an error: %v", err)
	}
	if err := s.Grade(GradeAgain, now.Add(time.Minute)); err != nil {
		t.Fatalf("second Grade gave an error: %v", err)
	}
	if c := rvShown(t, s, now.Add(2*time.Minute)); c.Path != first {
		t.Errorf("the shown card is %s, want %s because its due point is the earliest", c.Path, first)
	}
}

func TestGraduatedCardLeavesSession(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
	s := rvSession(t, v, quSettings(20, 200), quDeck(t, v, now).Cards)

	if err := s.Grade(GradeEasy, now); err != nil {
		t.Fatalf("Grade gave an error: %v", err)
	}
	rvAfter(t, v, "fc-A", PhaseReview)
	if c, ok := s.Show(now); ok {
		t.Errorf("Show gives %v, want no card because the card graduated to Review", c)
	}
	if c, ok := s.Show(now.Add(10 * time.Minute)); ok {
		t.Errorf("Show gives %v 10 minutes later, want no card", c)
	}
}

func TestRelearningCardReturnsInSameSession(t *testing.T) {
	v, root := scVault(t)
	now := quAt(10, 12, 0)
	scWrite(t, root, "flashcards/A.md", quPage("fc-A", "physics"))
	quSeed(t, v, "fc-A", "flashcards/A.md", "front", quRecord(now.Add(-time.Hour)))
	set := rvSteps(5*time.Minute, 10*time.Minute)
	s := rvSession(t, v, set, quQueue(t, v, set, quDeck(t, v, now).Cards, now))

	if err := s.Grade(GradeAgain, now); err != nil {
		t.Fatalf("Grade gave an error: %v", err)
	}
	due := rvAfter(t, v, "fc-A", PhaseRelearning).Due
	if due.Sub(now) <= 0 || due.Sub(now) > 20*time.Minute {
		t.Fatalf("the relearning card is due at %s, the test needs a due point within 20 minutes after %s", due, now)
	}
	if c := rvShown(t, s, now); c.Path != "flashcards/A.md" {
		t.Errorf("the shown card is %s, want A again in the same session", c.Path)
	}
}
