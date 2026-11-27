package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/flashcards"
	"github.com/ZenNotes/tui/internal/keymaps"
	"github.com/ZenNotes/tui/internal/vault"
	"github.com/ZenNotes/tui/internal/vim"
)

// The tests in this file drive the review view with the ex command and with
// keys only, and they read the screen text and the files on disk. Every test
// uses one fixed clock, through the variable flashcardsNow that the review
// view reads for "now". No test reads the wall clock. The learning day starts
// at 04:00, so the fixed time is in the middle of a learning day.

var rvNow = time.Date(2026, time.March, 10, 12, 0, 0, 0, time.UTC)

// rvApp makes an app with the feature on, an empty card folder, and the fixed
// clock. The clock goes back to the real one when the test ends.
func rvApp(t *testing.T) (*App, *vault.Vault, string) {
	t.Helper()
	old := flashcardsNow
	flashcardsNow = func() time.Time { return rvNow }
	t.Cleanup(func() { flashcardsNow = old })
	a, root := fcOnApp(t)
	a.prefs.VimMode = true
	if err := os.MkdirAll(filepath.Join(root, "flashcards"), 0o755); err != nil {
		t.Fatal(err)
	}
	v, err := backend.FlashcardVault(a.backend)
	if err != nil {
		t.Fatal(err)
	}
	return a, v, root
}

// rvPage gives the text of a basic card page with no flashcard-id.
func rvPage(field, front, back string) string {
	var b strings.Builder
	b.WriteString("---\nflashcard: basic\n")
	if field != "" {
		b.WriteString("field: " + field + "\n")
	}
	b.WriteString("---\n" + front + "\n?\n" + back + "\n")
	return b.String()
}

// rvAddNew writes a card page that has no schedule.
func rvAddNew(t *testing.T, root, name, field, front, back string) {
	t.Helper()
	fcWriteFile(t, root, "flashcards/"+name+".md", rvPage(field, front, back))
}

// rvAddDue writes a card page with an id and a stored schedule. The card is
// due at the given time.
func rvAddDue(t *testing.T, v *vault.Vault, root, name, id, front, back string, due time.Time) flashcards.CardRecord {
	t.Helper()
	text := "---\nflashcard: basic\nflashcard-id: " + id + "\n---\n" + front + "\n?\n" + back + "\n"
	fcWriteFile(t, root, "flashcards/"+name+".md", text)
	last := due.Add(-72 * time.Hour)
	rec := flashcards.CardRecord{
		State: flashcards.CardState{
			Phase: flashcards.PhaseReview, Due: due, LastReview: last,
			Reps: 3, Stability: 4.5, Difficulty: 5.25, ScheduledDays: 3,
		},
		Log: []flashcards.LogEntry{{
			Grade: flashcards.GradeGood, Review: last, Phase: flashcards.PhaseReview,
			Due: due, ScheduledDays: 3, Stability: 4.5, Difficulty: 5.25,
		}},
	}
	ps := flashcards.PageState{ID: id, Path: "flashcards/" + name + ".md", Cards: map[string]flashcards.CardRecord{"front": rec}}
	if err := flashcards.NewStore(v).Save(ps); err != nil {
		t.Fatal(err)
	}
	return rec
}

// rvSettle runs the commands that a key or a command queued, and gives their
// results to the app.
func rvSettle(t *testing.T, a *App) {
	t.Helper()
	popSettle(t, a)
}

// rvPress sends one key to the app, as the user does, and settles the
// commands that the key queues.
func rvPress(t *testing.T, a *App, k vim.Key) {
	t.Helper()
	if cmd := a.handleKey(k); cmd != nil {
		a.pendingCmds = append(a.pendingCmds, cmd)
	}
	popSettle(t, a)
}

// rvPressNoSettle sends one key and queues the commands, but does not run
// them. It models a key that comes while a write runs.
func rvPressNoSettle(a *App, k vim.Key) {
	if cmd := a.handleKey(k); cmd != nil {
		a.pendingCmds = append(a.pendingCmds, cmd)
	}
}

// // rvSpace gives the key that the default keymap binds to Space.
func rvSpace(t *testing.T) vim.Key {
	t.Helper()
	keys := bindingKeys("Space")
	if len(keys) != 1 {
		t.Fatalf("the binding Space gives %d keys, want 1", len(keys))
	}
	return keys[0]
}

// rvStart runs :flashcards review with the arguments and settles the result.
func rvStart(t *testing.T, a *App, args string) {
	t.Helper()
	a.message, a.messageErr = "", false
	fcEx(a, "flashcards", strings.TrimSpace("review "+args))
	popSettle(t, a)
}

// rvScreen gives the text on the screen without styles.
func rvScreen(a *App) string { return ansiStrip(a.View()) }

// rvShown gives the screen text and the message.
func rvShown(a *App) string { return a.message + "\n" + rvScreen(a) }

func rvTabPaths(a *App) []string {
	out := []string{}
	for _, p := range a.activePane.tabs {
		out = append(out, p.path)
	}
	return out
}

// rvPageID reads the flashcard-id of a page. It is empty when the page has
// none.
func rvPageID(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "flashcards", name+".md"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^flashcard-id:\s*(\S+)\s*$`).FindSubmatch(b)
	if m == nil {
		return ""
	}
	return string(m[1])
}

// rvRecord loads the stored record of the front card of a page.
func rvRecord(t *testing.T, v *vault.Vault, id string) (flashcards.CardRecord, bool) {
	t.Helper()
	ps, err := flashcards.NewStore(v).Load(id)
	if err != nil {
		return flashcards.CardRecord{}, false
	}
	rec, ok := ps.Cards["front"]
	return rec, ok
}

// rvWhich tells which of the fronts shows on the screen. It fails when the
// screen shows none or more than one.
func rvWhich(t *testing.T, a *App, fronts ...string) string {
	t.Helper()
	screen := rvScreen(a)
	found := ""
	for _, f := range fronts {
		if strings.Contains(screen, f) {
			if found != "" {
				t.Fatalf("the screen shows both %q and %q:\n%s", found, f, screen)
			}
			found = f
		}
	}
	if found == "" {
		t.Fatalf("the screen shows none of %q:\n%s", fronts, screen)
	}
	return found
}

func TestExReviewWithFilter(t *testing.T) {
	a, _, root := rvApp(t)
	rvAddNew(t, root, "Bio", "biology", "Front of the biology card", "Back of the biology card")
	rvAddNew(t, root, "Phy", "physics", "Front of the physics card", "Back of the physics card")
	fcReload(t, a)

	rvStart(t, a, "field:biology")

	screen := rvScreen(a)
	if !strings.Contains(screen, "Front of the biology card") {
		t.Fatalf("the review does not show the matching card:\n%s", screen)
	}
	if !strings.Contains(screen, "1 of 1") {
		t.Errorf("the review does not show the position \"1 of 1\" for one matching card:\n%s", screen)
	}
	rvPress(t, a, rvSpace(t))
	rvPress(t, a, vim.R('4'))
	if got := rvShown(a); strings.Contains(got, "physics card") {
		t.Errorf("the review shows a card that does not match the filter:\n%s", got)
	}
}

func TestReviewOfOneGroup(t *testing.T) {
	a, _, root := rvApp(t)
	rvAddNew(t, root, "T1", "thermodynamics", "Thermo front one", "Thermo back one")
	rvAddNew(t, root, "T2", "thermodynamics", "Thermo front two", "Thermo back two")
	rvAddNew(t, root, "B1", "biology", "Biology front one", "Biology back one")
	fcReload(t, a)

	rvStart(t, a, "field:thermodynamics")

	screen := rvScreen(a)
	if !strings.Contains(screen, "1 of 2") {
		t.Errorf("the queue of one group does not show \"1 of 2\":\n%s", screen)
	}
	if !strings.Contains(screen, "field:thermodynamics") {
		t.Errorf("the review does not name its filter:\n%s", screen)
	}
	for i := 0; i < 2; i++ {
		if strings.Contains(rvScreen(a), "Biology") {
			t.Fatalf("the review shows a card of another group:\n%s", rvScreen(a))
		}
		rvPress(t, a, rvSpace(t))
		rvPress(t, a, vim.R('4'))
	}
}

func TestReviewShowsPositionAndFront(t *testing.T) {
	a, _, root := rvApp(t)
	fcWriteVaultJSON(t, root, `{"flashcards": {"enabled": true, "newPerDay": 30}}`)
	fronts := []string{}
	for i := 1; i <= 25; i++ {
		f := fmt.Sprintf("Question number %02d", i)
		fronts = append(fronts, f)
		rvAddNew(t, root, fmt.Sprintf("Q%02d", i), "quiz", f, fmt.Sprintf("Answer number %02d", i))
	}
	fcReload(t, a)

	rvStart(t, a, "")

	screen := rvScreen(a)
	if !strings.Contains(screen, "1 of 25") {
		t.Errorf("the review does not show the position \"1 of 25\":\n%s", screen)
	}
	rvWhich(t, a, fronts...)
	if strings.Contains(screen, "Answer number") {
		t.Errorf("the review shows a back before the user asks for it:\n%s", screen)
	}
}

func TestBackShowsGradesWithIntervals(t *testing.T) {
	a, _, root := rvApp(t)
	rvAddNew(t, root, "One", "quiz", "The front text", "The back text")
	fcReload(t, a)
	rvStart(t, a, "")

	rvPress(t, a, rvSpace(t))

	screen := rvScreen(a)
	for _, want := range []string{"The front text", "The back text"} {
		if !strings.Contains(screen, want) {
			t.Errorf("after Space the screen does not show %q:\n%s", want, screen)
		}
	}
	interval := regexp.MustCompile(`\d+\s?(min|m|h|d|w|mo|y)\b`)
	names := []string{"Again", "Hard", "Good", "Easy"}
	lines := strings.Split(screen, "\n")
	for i, name := range names {
		var line string
		for _, l := range lines {
			if strings.Contains(l, name) {
				line = l
				break
			}
		}
		if line == "" {
			t.Errorf("the screen has no grade choice %q:\n%s", name, screen)
			continue
		}
		seg := line[strings.Index(line, name):]
		for _, other := range names {
			if other == name {
				continue
			}
			if j := strings.Index(seg[len(name):], other); j >= 0 {
				seg = seg[:len(name)+j]
			}
		}
		key := regexp.MustCompile(fmt.Sprintf(`\b%d\b`, i+1))
		if !key.MatchString(line) {
			t.Errorf("the grade choice %q shows no key number %d: %q", name, i+1, line)
		}
		if !interval.MatchString(seg) {
			t.Errorf("the grade choice %q shows no next interval: %q", name, seg)
		}
		switch name {
		case "Again":
			if !regexp.MustCompile(`\b1\s?(min|m)\b`).MatchString(seg) {
				t.Errorf("a new card graded Again comes back after one minute, but the choice shows %q", seg)
			}
		case "Good":
			if !regexp.MustCompile(`\b10\s?(min|m)\b`).MatchString(seg) {
				t.Errorf("a new card graded Good comes back after ten minutes, but the choice shows %q", seg)
			}
		case "Easy":
			if !regexp.MustCompile(`\d+\s?(d|w|mo|y)\b`).MatchString(seg) {
				t.Errorf("a new card graded Easy goes to a day interval, but the choice shows %q", seg)
			}
		}
	}
}

func TestNoCardsDueShowsNextTime(t *testing.T) {
	a, v, root := rvApp(t)
	rvAddDue(t, v, root, "Later", "fc-later00001", "Later front", "Later back", rvNow.Add(72*time.Hour))
	fcReload(t, a)

	rvStart(t, a, "")

	got := rvShown(a)
	if !strings.Contains(got, "No cards are due") {
		t.Errorf("the review does not say \"No cards are due\":\n%s", got)
	}
	next := regexp.MustCompile(`2026-03-13|13 Mar|Mar 13|in 3 days|3 days|\b3d\b`)
	if !next.MatchString(got) {
		t.Errorf("the review does not show the next due time (three days after the fixed clock):\n%s", got)
	}
	if strings.Contains(got, "Later front") {
		t.Errorf("the review shows a card that is not due:\n%s", got)
	}
}

func TestSummaryAtEnd(t *testing.T) {
	a, _, root := rvApp(t)
	rvAddNew(t, root, "A", "quiz", "Front alpha", "Back alpha")
	rvAddNew(t, root, "B", "quiz", "Front beta", "Back beta")
	fcReload(t, a)
	rvStart(t, a, "")

	for i := 0; i < 2; i++ {
		rvPress(t, a, rvSpace(t))
		rvPress(t, a, vim.R('4'))
	}

	screen := rvScreen(a)
	if strings.Contains(screen, "Front alpha") || strings.Contains(screen, "Front beta") {
		t.Fatalf("the review still shows a card after the last grade:\n%s", screen)
	}
	if !regexp.MustCompile(`\b2\b`).MatchString(screen) {
		t.Errorf("the summary does not show the count of cards (2):\n%s", screen)
	}
	count := func(name string) string {
		for _, l := range strings.Split(screen, "\n") {
			if strings.Contains(l, name) {
				return l
			}
		}
		return ""
	}
	if l := count("Easy"); !regexp.MustCompile(`\b2\b`).MatchString(l) {
		t.Errorf("the summary line for Easy does not show 2: %q\n%s", l, screen)
	}
	if l := count("Again"); l == "" || !regexp.MustCompile(`\b0\b`).MatchString(l) {
		t.Errorf("the summary line for Again does not show 0: %q\n%s", l, screen)
	}
}

func TestCardShowsMathAndCode(t *testing.T) {
	a, _, root := rvApp(t)
	back := "The result:\n\n$$\nE = mc^2\n$$\n\n```go\nfmt.Println(value)\n```"
	rvAddNew(t, root, "Rich", "quiz", "Show the formula", back)
	fcReload(t, a)
	rvStart(t, a, "")
	rvPress(t, a, rvSpace(t))

	screen := rvScreen(a)
	width := a.activePane.rect.w
	if width <= 0 {
		width = a.width
	}
	rows := a.renderPreviewLines(back, width)
	checked := 0
	for _, r := range rows {
		plain := strings.TrimSpace(ansiStrip(r.text))
		if plain == "" {
			continue
		}
		checked++
		if !strings.Contains(screen, plain) {
			t.Errorf("the preview row %q is not on the review screen:\n%s", plain, screen)
		}
	}
	if checked == 0 {
		t.Fatal("the preview gives no rows for the test text")
	}
	if !strings.Contains(screen, "Println") {
		t.Errorf("the review does not show the code block:\n%s", screen)
	}
}

func TestChangedPageReadAgain(t *testing.T) {
	a, _, root := rvApp(t)
	rvAddNew(t, root, "A", "quiz", "Front alpha", "Back alpha")
	rvAddNew(t, root, "B", "quiz", "Front beta", "Back beta")
	fcReload(t, a)
	rvStart(t, a, "")

	first := rvWhich(t, a, "Front alpha", "Front beta")
	other, otherName := "beta", "B"
	if first == "Front beta" {
		other, otherName = "alpha", "A"
	}
	rvAddNew(t, root, otherName, "quiz", "Front changed "+other, "Back changed "+other)

	rvPress(t, a, rvSpace(t))
	rvPress(t, a, vim.R('4'))

	screen := rvScreen(a)
	if !strings.Contains(screen, "Front changed "+other) {
		t.Errorf("the next card does not show the new text of its page:\n%s", screen)
	}
	if strings.Contains(screen, "Front "+other) {
		t.Errorf("the next card shows the old text of its page:\n%s", screen)
	}
}

func TestDeletedPageSkipped(t *testing.T) {
	a, _, root := rvApp(t)
	rvAddNew(t, root, "A", "quiz", "Front alpha", "Back alpha")
	rvAddNew(t, root, "B", "quiz", "Front beta", "Back beta")
	fcReload(t, a)
	rvStart(t, a, "")

	first := rvWhich(t, a, "Front alpha", "Front beta")
	other, otherName := "Front alpha", "A"
	if first == "Front alpha" {
		other, otherName = "Front beta", "B"
	}
	if err := os.Remove(filepath.Join(root, "flashcards", otherName+".md")); err != nil {
		t.Fatal(err)
	}

	rvPress(t, a, rvSpace(t))
	rvPress(t, a, vim.R('4'))

	got := rvShown(a)
	if strings.Contains(got, other) {
		t.Errorf("the review shows a card whose page is deleted:\n%s", got)
	}
	if !regexp.MustCompile(`(?i)skip|deleted|missing|not found|gone`).MatchString(a.message) {
		t.Errorf("the review gives no notice for the skipped card, the message is %q", a.message)
	}
}

func TestEditTabAndBackKeepsCard(t *testing.T) {
	a, _, root := rvApp(t)
	rvAddNew(t, root, "A", "quiz", "Front alpha", "Back alpha")
	rvAddNew(t, root, "B", "quiz", "Front beta", "Back beta")
	fcReload(t, a)
	rvStart(t, a, "")
	first := rvWhich(t, a, "Front alpha", "Front beta")
	page := "flashcards/A.md"
	if first == "Front beta" {
		page = "flashcards/B.md"
	}

	rvPress(t, a, vim.R('e'))

	if tab := a.activeTab(); tab == nil || tab.path != page {
		t.Fatalf("after e the active tab is %v, want the page %q", rvTabPaths(a), page)
	}
	back := -1
	for i, p := range a.activePane.tabs {
		if p.path == tabFlashcardsReview {
			back = i
		}
	}
	if back < 0 {
		t.Fatalf("the review tab is gone after e: %v", rvTabPaths(a))
	}
	a.activePane.active = back
	rvSettle(t, a)

	if got := rvWhich(t, a, "Front alpha", "Front beta"); got != first {
		t.Errorf("after the edit tab the review shows %q, want the same card %q", got, first)
	}
}

func TestUndoShowsCardAgain(t *testing.T) {
	a, v, root := rvApp(t)
	rec := rvAddDue(t, v, root, "Due", "fc-undo000001", "Undo front", "Undo back", rvNow.Add(-time.Hour))
	fcReload(t, a)
	rvStart(t, a, "")
	rvPress(t, a, rvSpace(t))
	rvPress(t, a, vim.R('3'))

	if got, _ := rvRecord(t, v, "fc-undo000001"); len(got.Log) != 2 {
		t.Fatalf("after the grade the log holds %d entries, want 2", len(got.Log))
	}

	rvPress(t, a, vim.R('u'))

	got, ok := rvRecord(t, v, "fc-undo000001")
	if !ok {
		t.Fatal("after undo the state file has no card")
	}
	if !got.State.Due.Equal(rec.State.Due) || got.State.Reps != rec.State.Reps || got.State.Phase != rec.State.Phase {
		t.Errorf("after undo the state is %+v, want the earlier state %+v", got.State, rec.State)
	}
	if len(got.Log) != 1 {
		t.Errorf("after undo the log holds %d entries, want 1", len(got.Log))
	}
	if !strings.Contains(rvScreen(a), "Undo front") {
		t.Errorf("after undo the card does not show again:\n%s", rvScreen(a))
	}
}

func TestEscapeEndsReviewKeepsGrades(t *testing.T) {
	a, v, root := rvApp(t)
	rvAddNew(t, root, "A", "quiz", "Front alpha", "Back alpha")
	rvAddNew(t, root, "B", "quiz", "Front beta", "Back beta")
	fcReload(t, a)
	rvStart(t, a, "")
	first := rvWhich(t, a, "Front alpha", "Front beta")
	firstName, otherName := "A", "B"
	if first == "Front beta" {
		firstName, otherName = "B", "A"
	}
	rvPress(t, a, rvSpace(t))
	rvPress(t, a, vim.R('4'))
	otherBefore, err := os.ReadFile(filepath.Join(root, "flashcards", otherName+".md"))
	if err != nil {
		t.Fatal(err)
	}

	rvPress(t, a, vim.KeyEsc)
	rvPress(t, a, rvSpace(t))
	rvPress(t, a, vim.R('4'))

	id := rvPageID(t, root, firstName)
	if id == "" {
		t.Fatalf("the graded page %s has no flashcard-id after Escape", firstName)
	}
	if rec, ok := rvRecord(t, v, id); !ok || len(rec.Log) != 1 {
		t.Errorf("the grade of the first card is not on disk after Escape: %+v, %v", rec, ok)
	}
	otherAfter, err := os.ReadFile(filepath.Join(root, "flashcards", otherName+".md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(otherAfter) != string(otherBefore) {
		t.Errorf("a key after Escape graded the other card; the page is now %q", otherAfter)
	}
	if strings.Contains(rvScreen(a), "Front alpha") || strings.Contains(rvScreen(a), "Front beta") {
		t.Errorf("the review still shows a card after Escape:\n%s", rvScreen(a))
	}
}

func TestSecondGradeKeyDuringWrite(t *testing.T) {
	a, v, root := rvApp(t)
	rvAddNew(t, root, "One", "quiz", "Only front", "Only back")
	fcReload(t, a)
	rvStart(t, a, "")
	rvPress(t, a, rvSpace(t))

	// Both keys come before the queued commands run.
	rvPressNoSettle(a, vim.R('4'))
	rvPressNoSettle(a, vim.R('1'))
	popSettle(t, a)

	id := rvPageID(t, root, "One")
	if id == "" {
		t.Fatal("the page has no flashcard-id after a grade")
	}
	rec, ok := rvRecord(t, v, id)
	if !ok {
		t.Fatal("the grade left no state")
	}
	if len(rec.Log) != 1 {
		t.Errorf("the card has %d log entries after two grade keys during one write, want 1", len(rec.Log))
	}
}

func TestReviewSpaceShowsBackNotLeader(t *testing.T) {
	a, _, root := rvApp(t)
	if a.keymap.Binding("vim.leaderPrefix") != "Space" {
		t.Fatalf("the default leader is %q, the test needs Space", a.keymap.Binding("vim.leaderPrefix"))
	}
	rvAddNew(t, root, "One", "quiz", "Leader front", "Leader back")
	fcReload(t, a)
	rvStart(t, a, "")

	rvPress(t, a, rvSpace(t))

	if !strings.Contains(rvScreen(a), "Leader back") {
		t.Errorf("Space does not show the back:\n%s", rvScreen(a))
	}
	if a.leader != nil {
		t.Error("Space started the leader")
	}
	if a.overlay != nil {
		t.Errorf("Space opened an overlay: %T", a.overlay)
	}
}

func TestReviewGradeKeys(t *testing.T) {
	cases := []struct {
		key   rune
		grade flashcards.Grade
		name  string
	}{
		{'1', flashcards.GradeAgain, "Again"},
		{'2', flashcards.GradeHard, "Hard"},
		{'3', flashcards.GradeGood, "Good"},
		{'4', flashcards.GradeEasy, "Easy"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, v, root := rvApp(t)
			rvAddNew(t, root, "One", "quiz", "Grade front", "Grade back")
			fcReload(t, a)
			rvStart(t, a, "")
			rvPress(t, a, rvSpace(t))

			rvPress(t, a, vim.R(c.key))

			id := rvPageID(t, root, "One")
			if id == "" {
				t.Fatalf("the key %c wrote no flashcard-id", c.key)
			}
			rec, ok := rvRecord(t, v, id)
			if !ok || len(rec.Log) != 1 {
				t.Fatalf("the key %c wrote no grade: %+v, %v", c.key, rec, ok)
			}
			if rec.Log[0].Grade != c.grade {
				t.Errorf("the key %c wrote the grade %v, want %v", c.key, rec.Log[0].Grade, c.grade)
			}
		})
	}
}

func TestReviewUndoKey(t *testing.T) {
	a, v, root := rvApp(t)
	rvAddDue(t, v, root, "Due", "fc-key0000001", "Key front", "Key back", rvNow.Add(-time.Hour))
	fcReload(t, a)
	rvStart(t, a, "")
	rvPress(t, a, rvSpace(t))
	rvPress(t, a, vim.R('2'))
	if rec, _ := rvRecord(t, v, "fc-key0000001"); len(rec.Log) != 2 {
		t.Fatalf("after the grade the log holds %d entries, want 2", len(rec.Log))
	}

	rvPress(t, a, vim.R('u'))

	if rec, _ := rvRecord(t, v, "fc-key0000001"); len(rec.Log) != 1 {
		t.Errorf("the key u did not undo the grade: the log holds %d entries, want 1", len(rec.Log))
	}
}

func TestReviewEditKey(t *testing.T) {
	a, _, root := rvApp(t)
	rvAddNew(t, root, "Only", "quiz", "Edit front", "Edit back")
	fcReload(t, a)
	rvStart(t, a, "")

	rvPress(t, a, vim.R('e'))

	if tab := a.activeTab(); tab == nil || tab.path != "flashcards/Only.md" {
		t.Errorf("after e the tabs are %v, want the card page open and active", rvTabPaths(a))
	}
}

func TestRemappedGradeKey(t *testing.T) {
	a, v, root := rvApp(t)
	a.keymap = keymaps.NewResolver(map[string]string{"flashcards.reviewGood": "j"})
	rvAddNew(t, root, "One", "quiz", "Remap front", "Remap back")
	fcReload(t, a)
	rvStart(t, a, "")
	rvPress(t, a, rvSpace(t))

	rvPress(t, a, vim.R('3'))
	if id := rvPageID(t, root, "One"); id != "" {
		if _, ok := rvRecord(t, v, id); ok {
			t.Fatal("the key 3 graded the card after the remap to j")
		}
	}

	rvPress(t, a, vim.R('j'))

	id := rvPageID(t, root, "One")
	if id == "" {
		t.Fatal("the key j wrote no flashcard-id")
	}
	rec, ok := rvRecord(t, v, id)
	if !ok || len(rec.Log) != 1 || rec.Log[0].Grade != flashcards.GradeGood {
		t.Errorf("the key j did not grade Good: %+v, %v", rec, ok)
	}
}

func TestGradeErrorInReviewView(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a read-only folder does not stop the root user")
	}
	a, v, root := rvApp(t)
	rec := rvAddDue(t, v, root, "Due", "fc-fail000001", "Failing front", "Failing back", rvNow.Add(-time.Hour))
	fcReload(t, a)
	dir := filepath.Join(root, ".zennotes", "flashcards")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	rvStart(t, a, "")
	rvPress(t, a, rvSpace(t))

	rvPress(t, a, vim.R('3'))

	if !a.messageErr || a.message == "" {
		t.Errorf("the failed write shows no error message: %q, error flag %v", a.message, a.messageErr)
	}
	got, ok := rvRecord(t, v, "fc-fail000001")
	if !ok || !got.State.Due.Equal(rec.State.Due) || len(got.Log) != len(rec.Log) {
		t.Errorf("the failed write changed the state: %+v, want %+v", got, rec)
	}
	if !strings.Contains(rvScreen(a), "Failing front") {
		t.Errorf("the card does not stay in the review after the failed write:\n%s", rvScreen(a))
	}
}
