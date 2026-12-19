package flashcards

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/vault"
)

// These tests check the scan of the card folder. The scan reads the card
// pages and the state files through the vault API, and it is the only code
// that writes missingSince or removes old state. The tests need this surface
// in package flashcards:
//
//	// Scan reads every card page under flashcards/ at any depth, and every
//	// state file. It writes a state file only to set or clear missingSince,
//	// to prune old state, and never for a file with an unknown version.
//	func Scan(v *vault.Vault, s Settings, now time.Time) (Deck, error)
//
//	type Deck struct {
//	    Cards    []DeckCard      // one for each card of each valid page
//	    NotCards []string        // paths of pages with no flashcard key
//	    Problems []DeckProblem   // pages that have a problem
//	    Orphans  []Orphan        // state with no page, or with no card
//	}
//	type DeckCard struct {
//	    Path      string         // vault-relative path of the page, as ListCardPages gives it
//	    Key       string         // "front", "back" or "cN"
//	    Suspended bool
//	    HasState  bool           // false for a card that has no schedule
//	    State     CardState      // the stored state, when HasState is true
//	}
//	type DeckProblem struct{ Path, Reason string }
//	type Orphan struct {
//	    ID   string
//	    Card string              // "" for the state of a whole page
//	}

var scT0 = time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)

func scDays(n int) time.Time { return scT0.Add(time.Duration(n) * 24 * time.Hour) }

func scVault(t *testing.T) (*vault.Vault, string) {
	t.Helper()
	root := t.TempDir()
	v, err := vault.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return v, root
}

func scWrite(t *testing.T, root, rel, text string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func scRemove(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
}

func scBasic(id string) string {
	return "---\nflashcard: basic\nflashcard-id: " + id + "\nfield: physics\n---\nFront\n?\nBack\n"
}

func scCloze(id string, nums ...int) string {
	var b strings.Builder
	b.WriteString("---\nflashcard: cloze\nflashcard-id: " + id + "\n---\n")
	for _, n := range nums {
		fmt.Fprintf(&b, "Part {{c%d::text %d}}\n", n, n)
	}
	return b.String()
}

// scRecord gives a reviewed card whose due point is the given time.
func scRecord(due time.Time) CardRecord {
	return CardRecord{
		State: CardState{
			Phase: PhaseReview, Due: due, LastReview: due.Add(-72 * time.Hour),
			Reps: 3, Stability: 4.5, Difficulty: 5.25, ScheduledDays: 3,
		},
		Log: []LogEntry{{
			Grade: GradeGood, Review: due.Add(-72 * time.Hour), Phase: PhaseReview,
			Due: due, ScheduledDays: 3, Stability: 4.5, Difficulty: 5.25,
		}},
	}
}

// scSeed writes a state file through the Store.
func scSeed(t *testing.T, v *vault.Vault, id, path string, cards map[string]CardRecord) {
	t.Helper()
	if err := NewStore(v).Save(PageState{ID: id, Path: path, Cards: cards}); err != nil {
		t.Fatal(err)
	}
}

func scScan(t *testing.T, v *vault.Vault, now time.Time) Deck {
	t.Helper()
	d, err := Scan(v, Settings{Enabled: true, GroupBy: "field", NewPerDay: 20, ReviewsPerDay: 200, DayStartHour: 4}, now)
	if err != nil {
		t.Fatalf("Scan at %s gave an error: %v", now.Format(time.RFC3339), err)
	}
	return d
}

func scCard(d Deck, path, key string) (DeckCard, bool) {
	for _, c := range d.Cards {
		if c.Path == path && c.Key == key {
			return c, true
		}
	}
	return DeckCard{}, false
}

func scPaths(d Deck) []string {
	seen := map[string]bool{}
	for _, c := range d.Cards {
		seen[c.Path] = true
	}
	out := []string{}
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func scRaw(t *testing.T, v *vault.Vault, id string) []byte {
	t.Helper()
	b, err := v.ReadFlashcardState(id)
	if err != nil {
		t.Fatalf("state file %q: %v", id, err)
	}
	return b
}

func scStateExists(t *testing.T, v *vault.Vault, id string) bool {
	t.Helper()
	ids, err := v.ListFlashcardStates()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// scMissingSince reads the top-level missingSince of a state file. A key that
// is absent, null, empty or the zero time means that the value is clear.
func scMissingSince(t *testing.T, raw []byte) (time.Time, bool) {
	t.Helper()
	var top struct {
		MissingSince json.RawMessage `json:"missingSince"`
	}
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("state file is not JSON: %v\n%s", err, raw)
	}
	s := strings.TrimSpace(string(top.MissingSince))
	if s == "" || s == "null" || s == `""` {
		return time.Time{}, false
	}
	var ts time.Time
	if err := json.Unmarshal(top.MissingSince, &ts); err != nil {
		t.Fatalf("missingSince %s is not a time: %v", s, err)
	}
	if ts.IsZero() {
		return time.Time{}, false
	}
	return ts, true
}

func scCardKeys(t *testing.T, raw []byte) []string {
	t.Helper()
	var top struct {
		Cards map[string]json.RawMessage `json:"cards"`
	}
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("state file is not JSON: %v\n%s", err, raw)
	}
	keys := []string{}
	for k := range top.Cards {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func scHasOrphan(d Deck, id, card string) bool {
	for _, o := range d.Orphans {
		if o.ID == id && o.Card == card {
			return true
		}
	}
	return false
}

func TestScanFindsCardsAtAnyDepth(t *testing.T) {
	v, root := scVault(t)
	scWrite(t, root, "flashcards/Top.md", scBasic("fc-top0000000"))
	scWrite(t, root, "flashcards/Sub/Mid.md", scBasic("fc-mid0000000"))
	scWrite(t, root, "flashcards/Sub/Deep/Low.md", scBasic("fc-low0000000"))
	scWrite(t, root, "flashcards/Rev.md", "---\nflashcard: reversed\n---\nQ\n?\nA\n")
	scWrite(t, root, "flashcards/Clz.md", scCloze("fc-clz0000000", 1, 2))
	scWrite(t, root, "inbox/Plain.md", "---\nflashcard: basic\n---\nQ\n?\nA\n")

	d := scScan(t, v, scT0)

	want := []string{
		"flashcards/Clz.md", "flashcards/Rev.md", "flashcards/Sub/Deep/Low.md",
		"flashcards/Sub/Mid.md", "flashcards/Top.md",
	}
	got := scPaths(d)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("pages in the deck = %v, want %v", got, want)
	}
	for _, c := range []struct{ path, key string }{
		{"flashcards/Top.md", "front"}, {"flashcards/Sub/Deep/Low.md", "front"},
		{"flashcards/Rev.md", "front"}, {"flashcards/Rev.md", "back"},
		{"flashcards/Clz.md", "c1"}, {"flashcards/Clz.md", "c2"},
	} {
		if _, ok := scCard(d, c.path, c.key); !ok {
			t.Errorf("the deck has no card %s of %s", c.key, c.path)
		}
	}
	if len(d.Cards) != 7 {
		t.Errorf("the deck has %d cards, want 7", len(d.Cards))
	}
	for _, c := range d.Cards {
		if c.HasState {
			t.Errorf("card %s of %s has state, but no state file exists", c.Key, c.Path)
		}
	}
}

func TestScanSkipsDotFolders(t *testing.T) {
	v, root := scVault(t)
	scWrite(t, root, "flashcards/Seen.md", scBasic("fc-seen000000"))
	scWrite(t, root, "flashcards/.hidden/Card.md", scBasic("fc-hid0000000"))
	scWrite(t, root, "flashcards/Sub/.deep/Card.md", scBasic("fc-hid1000000"))
	scWrite(t, root, "flashcards/.hidden/Plain.md", "No key here\n")
	scWrite(t, root, "flashcards/.hidden/Bad.md", "---\nflashcard: quiz\n---\nx\n")

	d := scScan(t, v, scT0)

	if got := scPaths(d); len(got) != 1 || got[0] != "flashcards/Seen.md" {
		t.Errorf("pages in the deck = %v, want only flashcards/Seen.md", got)
	}
	for _, p := range d.NotCards {
		if strings.Contains(p, ".hidden") || strings.Contains(p, ".deep") {
			t.Errorf("NotCards holds the page %q of a dot folder", p)
		}
	}
	for _, p := range d.Problems {
		if strings.Contains(p.Path, ".hidden") || strings.Contains(p.Path, ".deep") {
			t.Errorf("Problems holds the page %q of a dot folder", p.Path)
		}
	}
}

func TestPageWithNoTypeIsNotACard(t *testing.T) {
	v, root := scVault(t)
	scWrite(t, root, "flashcards/Note.md", "---\ntitle: x\n---\nJust a note.\n")
	scWrite(t, root, "flashcards/Sub/Bare.md", "No frontmatter.\n")
	scWrite(t, root, "flashcards/Real.md", scBasic("fc-real000000"))

	d := scScan(t, v, scT0)

	sort.Strings(d.NotCards)
	if got := strings.Join(d.NotCards, "|"); got != "flashcards/Note.md|flashcards/Sub/Bare.md" {
		t.Errorf("NotCards = %q, want the two pages with no flashcard key", got)
	}
	if got := scPaths(d); len(got) != 1 || got[0] != "flashcards/Real.md" {
		t.Errorf("pages in the deck = %v, want only flashcards/Real.md", got)
	}
	if len(d.Problems) != 0 {
		t.Errorf("Problems = %v, want none for a page with no flashcard key", d.Problems)
	}
}

func TestScanListsProblemPages(t *testing.T) {
	v, root := scVault(t)
	scWrite(t, root, "flashcards/Quiz.md", "---\nflashcard: quiz\n---\nQ\n?\nA\n")
	scWrite(t, root, "flashcards/NoBack.md", "---\nflashcard: basic\n---\nQ\n?\n")
	scWrite(t, root, "flashcards/NoCloze.md", "---\nflashcard: cloze\n---\nNo mark here\n")

	d := scScan(t, v, scT0)

	if len(d.Cards) != 0 {
		t.Errorf("the deck has %d cards, want none from problem pages", len(d.Cards))
	}
	reasons := map[string]string{}
	for _, p := range d.Problems {
		reasons[p.Path] = p.Reason
	}
	if len(d.Problems) != 3 {
		t.Fatalf("Problems = %v, want 3 pages", d.Problems)
	}
	if reasons["flashcards/Quiz.md"] != "The card type is not known: quiz" {
		t.Errorf("reason for Quiz.md = %q, want %q", reasons["flashcards/Quiz.md"], "The card type is not known: quiz")
	}
	for _, p := range []string{"flashcards/NoBack.md", "flashcards/NoCloze.md"} {
		if strings.TrimSpace(reasons[p]) == "" {
			t.Errorf("the problem of %s has no reason", p)
		}
	}
	if len(d.NotCards) != 0 {
		t.Errorf("NotCards = %v, want none: a page with a card type is a problem page", d.NotCards)
	}
}

func TestSuspendedPageLeavesQueueAndKeepsState(t *testing.T) {
	v, root := scVault(t)
	due := scDays(-1)
	scSeed(t, v, "fc-susp000000", "flashcards/S.md", map[string]CardRecord{"front": scRecord(due)})
	scWrite(t, root, "flashcards/S.md",
		"---\nflashcard: basic\nflashcard-id: fc-susp000000\nflashcard-suspended: true\n---\nFront\n?\nBack\n")
	before := scRaw(t, v, "fc-susp000000")

	d := scScan(t, v, scT0)

	c, ok := scCard(d, "flashcards/S.md", "front")
	if !ok {
		t.Fatal("the deck has no card for the suspended page")
	}
	if !c.Suspended {
		t.Error("the card of a page with flashcard-suspended: true is not marked as suspended")
	}
	if !c.HasState || !c.State.Due.Equal(due) {
		t.Errorf("suspended card state = %+v (HasState %v), want the stored due point %s", c.State, c.HasState, due)
	}
	if after := scRaw(t, v, "fc-susp000000"); !bytes.Equal(before, after) {
		t.Errorf("the scan changed the state file of a suspended page:\nbefore %s\nafter  %s", before, after)
	}
}

func TestUnsuspendedPageKeepsEarlierState(t *testing.T) {
	v, root := scVault(t)
	due := scDays(-2)
	scSeed(t, v, "fc-uns0000000", "flashcards/S.md", map[string]CardRecord{"front": scRecord(due)})
	scWrite(t, root, "flashcards/S.md",
		"---\nflashcard: basic\nflashcard-id: fc-uns0000000\nflashcard-suspended: true\n---\nFront\n?\nBack\n")
	scScan(t, v, scT0)

	scWrite(t, root, "flashcards/S.md", scBasic("fc-uns0000000"))
	d := scScan(t, v, scDays(1))

	c, ok := scCard(d, "flashcards/S.md", "front")
	if !ok {
		t.Fatal("the deck has no card after the page is not suspended")
	}
	if c.Suspended {
		t.Error("the card is still suspended after the user removed the flag")
	}
	if !c.HasState || !c.State.Due.Equal(due) || c.State.Reps != 3 {
		t.Errorf("state after unsuspend = %+v (HasState %v), want the earlier state with due %s", c.State, c.HasState, due)
	}
}

func TestTextAndFieldEditsKeepDuePoints(t *testing.T) {
	v, root := scVault(t)
	dueFront, dueBack := scDays(2), scDays(5)
	scSeed(t, v, "fc-edit000000", "flashcards/E.md", map[string]CardRecord{
		"front": scRecord(dueFront), "back": scRecord(dueBack),
	})
	scWrite(t, root, "flashcards/E.md",
		"---\nflashcard: reversed\nflashcard-id: fc-edit000000\nfield: physics\n---\nOld front\n?\nOld back\n")
	scScan(t, v, scT0)
	before := scRaw(t, v, "fc-edit000000")

	scWrite(t, root, "flashcards/E.md",
		"---\nflashcard: reversed\nflashcard-id: fc-edit000000\nfield: chemistry\nlevel: exam\n---\nNew front text\n\nmore lines\n?\nNew back text\n")
	d := scScan(t, v, scDays(1))

	for key, due := range map[string]time.Time{"front": dueFront, "back": dueBack} {
		c, ok := scCard(d, "flashcards/E.md", key)
		if !ok || !c.HasState || !c.State.Due.Equal(due) {
			t.Errorf("card %s after the edit = %+v (found %v), want due %s", key, c.State, ok, due)
		}
	}
	if after := scRaw(t, v, "fc-edit000000"); !bytes.Equal(before, after) {
		t.Errorf("an edit of text and fields changed the state file:\nbefore %s\nafter  %s", before, after)
	}
}

func TestRemovedClozeBecomesOrphanState(t *testing.T) {
	v, root := scVault(t)
	scSeed(t, v, "fc-clz0000000", "flashcards/C.md", map[string]CardRecord{
		"c1": scRecord(scDays(3)), "c2": scRecord(scDays(4)),
	})
	scWrite(t, root, "flashcards/C.md", scCloze("fc-clz0000000", 1, 2))
	d := scScan(t, v, scT0)
	if _, ok := scCard(d, "flashcards/C.md", "c2"); !ok {
		t.Fatal("the deck has no card c2 before the user removes the mark")
	}

	scWrite(t, root, "flashcards/C.md", scCloze("fc-clz0000000", 1))
	d = scScan(t, v, scDays(1))

	if _, ok := scCard(d, "flashcards/C.md", "c2"); ok {
		t.Error("the deck still has card c2 after the user removed its mark")
	}
	c1, ok := scCard(d, "flashcards/C.md", "c1")
	if !ok || !c1.HasState || !c1.State.Due.Equal(scDays(3)) {
		t.Errorf("card c1 = %+v (found %v), want its due point kept", c1.State, ok)
	}
	if !scHasOrphan(d, "fc-clz0000000", "c2") {
		t.Errorf("Orphans = %v, want the card c2 of fc-clz0000000", d.Orphans)
	}
	keys := scCardKeys(t, scRaw(t, v, "fc-clz0000000"))
	if strings.Join(keys, ",") != "c1,c2" {
		t.Errorf("cards in the state file = %v, want c1 and c2 to stay as orphan state", keys)
	}
}

func TestDuplicateIDStateFollowsNamedPath(t *testing.T) {
	for _, named := range []string{"flashcards/A.md", "flashcards/Sub/B.md"} {
		t.Run(named, func(t *testing.T) {
			v, root := scVault(t)
			due := scDays(6)
			other := "flashcards/Sub/B.md"
			if named == other {
				other = "flashcards/A.md"
			}
			scWrite(t, root, "flashcards/A.md", scBasic("fc-dup0000000"))
			scWrite(t, root, "flashcards/Sub/B.md", scBasic("fc-dup0000000"))
			scSeed(t, v, "fc-dup0000000", named, map[string]CardRecord{"front": scRecord(due)})

			d := scScan(t, v, scT0)

			c, ok := scCard(d, named, "front")
			if !ok || !c.HasState || !c.State.Due.Equal(due) {
				t.Errorf("the page that the state file names = %+v (found %v), want the schedule with due %s", c.State, ok, due)
			}
			o, ok := scCard(d, other, "front")
			if !ok {
				t.Fatalf("the deck has no card for %s", other)
			}
			if o.HasState {
				t.Errorf("the other page %s has state %+v, want a new card", other, o.State)
			}
		})
	}
}

func TestRenameByOtherProgramKeepsDuePoints(t *testing.T) {
	v, root := scVault(t)
	due := scDays(9)
	scSeed(t, v, "fc-ren0000000", "flashcards/Old name.md", map[string]CardRecord{"front": scRecord(due)})
	scWrite(t, root, "flashcards/Moved/New name.md", scBasic("fc-ren0000000"))

	d := scScan(t, v, scT0)

	c, ok := scCard(d, "flashcards/Moved/New name.md", "front")
	if !ok || !c.HasState || !c.State.Due.Equal(due) {
		t.Errorf("renamed page card = %+v (found %v), want the schedule with due %s", c.State, ok, due)
	}
	if raw := scRaw(t, v, "fc-ren0000000"); true {
		if _, missing := scMissingSince(t, raw); missing {
			t.Errorf("a renamed page that the scan found has missingSince set:\n%s", raw)
		}
	}
	if len(d.Orphans) != 0 {
		t.Errorf("Orphans = %v, want none for a page that another program renamed", d.Orphans)
	}
}

// Nothing on disk may grow without bound: the scan removes the state of a
// page that stays missing for more than 30 days.
func TestOrphanStatePrunedAfterThirtyDays(t *testing.T) {
	v, root := scVault(t)
	scSeed(t, v, "fc-gone000000", "flashcards/Gone.md", map[string]CardRecord{"front": scRecord(scDays(2))})
	scSeed(t, v, "fc-live000000", "flashcards/Live.md", map[string]CardRecord{"front": scRecord(scDays(2))})
	scWrite(t, root, "flashcards/Live.md", scBasic("fc-live000000"))

	d := scScan(t, v, scT0)
	if !scHasOrphan(d, "fc-gone000000", "") {
		t.Errorf("Orphans = %v, want the state fc-gone000000", d.Orphans)
	}
	first, ok := scMissingSince(t, scRaw(t, v, "fc-gone000000"))
	if !ok || !first.Equal(scT0) {
		t.Fatalf("missingSince after the first scan = %v (set %v), want %s", first, ok, scT0)
	}

	scScan(t, v, scDays(10))
	again, ok := scMissingSince(t, scRaw(t, v, "fc-gone000000"))
	if !ok || !again.Equal(first) {
		t.Errorf("missingSince after a later scan = %v (set %v), want the first value %s", again, ok, first)
	}

	scScan(t, v, scDays(30))
	if !scStateExists(t, v, "fc-gone000000") {
		t.Error("the scan at day 30 removed the state file, but it is not more than 30 days old")
	}

	scScan(t, v, scDays(31))
	if scStateExists(t, v, "fc-gone000000") {
		t.Error("the state file of a page that is missing for 31 days is still on disk")
	}
	if !scStateExists(t, v, "fc-live000000") {
		t.Error("the prune removed the state file of a page that exists")
	}
	if m, set := scMissingSince(t, scRaw(t, v, "fc-live000000")); set {
		t.Errorf("a page that exists has missingSince %v", m)
	}
}

func TestOrphanStateKeptWithinThirtyDays(t *testing.T) {
	v, root := scVault(t)
	due := scDays(8)
	scSeed(t, v, "fc-back000000", "flashcards/Back.md", map[string]CardRecord{"front": scRecord(due)})

	scScan(t, v, scT0)
	if _, set := scMissingSince(t, scRaw(t, v, "fc-back000000")); !set {
		t.Fatal("the first scan did not write missingSince for a missing page")
	}

	scWrite(t, root, "flashcards/Restored/Back.md", scBasic("fc-back000000"))
	d := scScan(t, v, scDays(29))

	c, ok := scCard(d, "flashcards/Restored/Back.md", "front")
	if !ok || !c.HasState || !c.State.Due.Equal(due) {
		t.Errorf("restored card = %+v (found %v), want the schedule with due %s", c.State, ok, due)
	}
	if m, set := scMissingSince(t, scRaw(t, v, "fc-back000000")); set {
		t.Errorf("missingSince = %v after the page came back, want it clear", m)
	}

	scScan(t, v, scDays(70))
	if !scStateExists(t, v, "fc-back000000") {
		t.Error("the state of a page that came back was pruned later")
	}
}

// A removed cloze card has its own clock, so the state of one card does not
// stay for all time in the file of a page that still exists.
func TestPrunedClozeCardStateAfterThirtyDays(t *testing.T) {
	v, root := scVault(t)
	keep := scDays(3)
	scSeed(t, v, "fc-pc00000000", "flashcards/C.md", map[string]CardRecord{
		"c1": scRecord(keep), "c2": scRecord(scDays(4)),
	})
	scWrite(t, root, "flashcards/C.md", scCloze("fc-pc00000000", 1))

	scScan(t, v, scT0)
	scScan(t, v, scDays(29))
	if keys := scCardKeys(t, scRaw(t, v, "fc-pc00000000")); strings.Join(keys, ",") != "c1,c2" {
		t.Fatalf("cards at day 29 = %v, want c1 and c2", keys)
	}

	d := scScan(t, v, scDays(31))

	if !scStateExists(t, v, "fc-pc00000000") {
		t.Fatal("the scan removed the whole state file of a page that still exists")
	}
	if keys := scCardKeys(t, scRaw(t, v, "fc-pc00000000")); strings.Join(keys, ",") != "c1" {
		t.Errorf("cards at day 31 = %v, want only c1", keys)
	}
	c1, ok := scCard(d, "flashcards/C.md", "c1")
	if !ok || !c1.HasState || !c1.State.Due.Equal(keep) {
		t.Errorf("card c1 = %+v (found %v), want its schedule kept", c1.State, ok)
	}
	if m, set := scMissingSince(t, scRaw(t, v, "fc-pc00000000")); set {
		t.Errorf("a page that exists has missingSince %v", m)
	}
}

func TestPrunedClozeCardKeptWhenMarkReturns(t *testing.T) {
	v, root := scVault(t)
	due := scDays(4)
	scSeed(t, v, "fc-pr00000000", "flashcards/C.md", map[string]CardRecord{
		"c1": scRecord(scDays(3)), "c2": scRecord(due),
	})
	scWrite(t, root, "flashcards/C.md", scCloze("fc-pr00000000", 1))
	scScan(t, v, scT0)

	scWrite(t, root, "flashcards/C.md", scCloze("fc-pr00000000", 1, 2))
	d := scScan(t, v, scDays(29))
	scScan(t, v, scDays(60))

	c2, ok := scCard(d, "flashcards/C.md", "c2")
	if !ok || !c2.HasState || !c2.State.Due.Equal(due) {
		t.Errorf("card c2 after its mark returned = %+v (found %v), want its schedule", c2.State, ok)
	}
	if keys := scCardKeys(t, scRaw(t, v, "fc-pr00000000")); strings.Join(keys, ",") != "c1,c2" {
		t.Errorf("cards at day 60 = %v, want c1 and c2", keys)
	}
}

func TestTurnOffAndOnKeepsDuePoints(t *testing.T) {
	v, root := scVault(t)
	due := scDays(12)
	scSeed(t, v, "fc-off0000000", "flashcards/Off.md", map[string]CardRecord{"front": scRecord(due)})
	scWrite(t, root, "flashcards/Off.md", scBasic("fc-off0000000"))
	scScan(t, v, scT0)
	before := scRaw(t, v, "fc-off0000000")

	// While the feature is off nobody calls Scan. Forty days pass.
	d := scScan(t, v, scDays(40))

	c, ok := scCard(d, "flashcards/Off.md", "front")
	if !ok || !c.HasState || !c.State.Due.Equal(due) {
		t.Errorf("card after turn on = %+v (found %v), want due %s", c.State, ok, due)
	}
	if after := scRaw(t, v, "fc-off0000000"); !bytes.Equal(before, after) {
		t.Errorf("a scan after a long pause changed the state file:\nbefore %s\nafter  %s", before, after)
	}
}

func TestScanSkipsStateFileWithUnknownVersion(t *testing.T) {
	v, root := scVault(t)
	future := []byte(`{"version": 2, "id": "fc-new00000000", "path": "flashcards/New.md", "cards": {"front": {"mystery": 1}}}`)
	orphan := []byte(`{"version": 7, "id": "fc-newgone0000", "path": "flashcards/Gone.md", "cards": {}}`)
	if err := v.WriteFlashcardState("fc-new00000000", future); err != nil {
		t.Fatal(err)
	}
	if err := v.WriteFlashcardState("fc-newgone0000", orphan); err != nil {
		t.Fatal(err)
	}
	scWrite(t, root, "flashcards/New.md", scBasic("fc-new00000000"))
	scSeed(t, v, "fc-ok000000000", "flashcards/Ok.md", map[string]CardRecord{"front": scRecord(scDays(2))})
	scWrite(t, root, "flashcards/Ok.md", scBasic("fc-ok000000000"))

	for _, at := range []time.Time{scT0, scDays(31), scDays(90)} {
		d := scScan(t, v, at)

		c, ok := scCard(d, "flashcards/New.md", "front")
		if !ok {
			t.Fatal("the deck has no card for the page whose state file has an unknown version")
		}
		if c.HasState {
			t.Errorf("the scan read state %+v from a file with an unknown version", c.State)
		}
		ok2, found := scCard(d, "flashcards/Ok.md", "front")
		if !found || !ok2.HasState {
			t.Errorf("a state file with a known version is not read when another file has an unknown version")
		}
		if got := scRaw(t, v, "fc-new00000000"); !bytes.Equal(got, future) {
			t.Errorf("the scan wrote a state file with an unknown version:\n%s", got)
		}
		if !scStateExists(t, v, "fc-newgone0000") {
			t.Fatalf("the scan at %s removed a state file with an unknown version", at.Format(time.RFC3339))
		}
		if got := scRaw(t, v, "fc-newgone0000"); !bytes.Equal(got, orphan) {
			t.Errorf("the scan wrote a state file with an unknown version:\n%s", got)
		}
	}
}

func TestScanSurvivesLargeInputs(t *testing.T) {
	v, root := scVault(t)

	var big strings.Builder
	big.WriteString("---\nflashcard: basic\n---\nBig front\n?\n")
	line := strings.Repeat("x", 99) + "\n"
	for big.Len() < 1<<20 {
		big.WriteString(line)
	}
	scWrite(t, root, "flashcards/Big/Big.md", big.String())

	nums := make([]int, 999)
	for i := range nums {
		nums[i] = i + 1
	}
	scWrite(t, root, "flashcards/Cloze/Many.md", scCloze("fc-many000000", nums...))

	for i := 0; i < 10000; i++ {
		scWrite(t, root, fmt.Sprintf("flashcards/Many/p%02d/c%05d.md", i%100, i),
			fmt.Sprintf("---\nflashcard: basic\n---\nQ%d\n?\nA%d\n", i, i))
	}

	type result struct {
		d   Deck
		err error
	}
	done := make(chan result, 1)
	go func() {
		d, err := Scan(v, Settings{Enabled: true, GroupBy: "field", NewPerDay: 20, ReviewsPerDay: 200, DayStartHour: 4}, scT0)
		done <- result{d, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("Scan gave an error: %v", r.err)
		}
		if _, ok := scCard(r.d, "flashcards/Big/Big.md", "front"); !ok {
			t.Error("the deck has no card for the 1 MB page")
		}
		clozes := 0
		for _, c := range r.d.Cards {
			if c.Path == "flashcards/Cloze/Many.md" {
				clozes++
			}
		}
		if clozes != 999 {
			t.Errorf("the cloze page gave %d cards, want 999", clozes)
		}
		if want := 1 + 999 + 10000; len(r.d.Cards) != want {
			t.Errorf("the deck has %d cards, want %d", len(r.d.Cards), want)
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("Scan did not end within two minutes")
	}
}
