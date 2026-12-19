package cli

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/flashcards"
	"github.com/ZenNotes/tui/internal/vault"
)

// fcNow is the fixed clock of the flashcard commands in these tests.
var fcNow = time.Date(2026, time.March, 10, 12, 0, 0, 0, time.UTC)

// Vault settings used by these tests. The feature object is the only
// difference between them.
const (
	fcSettingsNone = `{"primaryNotesLocation":"root"}`
	fcSettingsOff  = `{"primaryNotesLocation":"root","flashcards":{"enabled":false}}`
	fcSettingsOn   = `{"primaryNotesLocation":"root","flashcards":{"enabled":true}}`
)

// fcVault makes a vault with the given vault.json text.
func fcVault(t *testing.T, settings string) string {
	t.Helper()
	root := isolatedCLI(t)
	writeVaultFile(t, root, ".zennotes/vault.json", settings)
	return root
}

// fcSnapshot maps each path under root to its bytes. A folder maps to "<dir>".
func fcSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			tree[rel] = "<dir>"
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		tree[rel] = string(raw)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func fcRun(t *testing.T, args ...string) (int, string) {
	t.Helper()
	old := flashcardsNow
	flashcardsNow = func() time.Time { return fcNow }
	t.Cleanup(func() { flashcardsNow = old })
	code := 0
	out := captureOutput(t, func() { code = Main(args) })
	return code, out
}

// fcEnabled reads the enabled flag of the feature object from vault.json.
func fcEnabled(t *testing.T, root string) bool {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, ".zennotes", "vault.json"))
	if err != nil {
		t.Fatal(err)
	}
	var top struct {
		Flashcards struct {
			Enabled bool `json:"enabled"`
		} `json:"flashcards"`
	}
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	return top.Flashcards.Enabled
}

// fcPlainNotes writes three notes that are not card pages in flashcards/.
func fcPlainNotes(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{"A", "B", "C"} {
		writeVaultFile(t, root, "flashcards/"+name+".md", "# "+name+"\n\nPlain note "+name+".\n")
	}
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Without --adopt, enable refuses a folder with plain notes.
func TestFlashcardEnableNeedsAdopt(t *testing.T) {
	root := fcVault(t, fcSettingsNone)
	fcPlainNotes(t, root)
	before := fcSnapshot(t, root)
	code, out := fcRun(t, "flashcard", "enable", "--vault", root)
	if code == 0 {
		t.Fatalf("enable without --adopt must exit non-zero: %s", out)
	}
	if !strings.Contains(out, "3") {
		t.Fatalf("the message must name the count 3: %s", out)
	}
	if after := fcSnapshot(t, root); !reflect.DeepEqual(before, after) {
		t.Fatalf("enable without --adopt changed a file:\nbefore %v\nafter  %v", before, after)
	}
}

// With --adopt, enable turns the feature on and keeps the notes.
func TestFlashcardEnableAdopt(t *testing.T) {
	root := fcVault(t, fcSettingsNone)
	fcPlainNotes(t, root)
	notes := map[string]string{}
	for _, name := range []string{"A", "B", "C"} {
		rel := filepath.Join("flashcards", name+".md")
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		notes[rel] = string(raw)
	}
	code, out := fcRun(t, "flashcard", "enable", "--adopt", "--vault", root)
	if code != 0 {
		t.Fatalf("enable --adopt exited %d: %s", code, out)
	}
	if !fcEnabled(t, root) {
		t.Fatal("the feature object must hold enabled: true")
	}
	for rel, want := range notes {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil || string(raw) != want {
			t.Fatalf("%s must keep its bytes: %q, %v", rel, raw, err)
		}
	}
}

// Enable --json names the card folder and turns the feature on.
func TestFlashcardEnableJSON(t *testing.T) {
	root := fcVault(t, fcSettingsOff)
	code, out := fcRun(t, "flashcard", "enable", "--json", "--vault", root)
	if code != 0 {
		t.Fatalf("enable --json exited %d: %s", code, out)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("the output is not a JSON object: %v\n%s", err, out)
	}
	named := false
	for _, value := range doc {
		if s, ok := value.(string); ok && filepath.Base(s) == "flashcards" {
			named = true
		}
	}
	if !named {
		t.Fatalf("the JSON must hold the card folder path as a value: %s", out)
	}
	if !fcEnabled(t, root) {
		t.Fatal("the feature object must hold enabled: true")
	}
	if info, err := os.Stat(filepath.Join(root, "flashcards")); err != nil || !info.IsDir() {
		t.Fatalf("the card folder must exist: %v", err)
	}
}

// Disable turns the feature off, deletes nothing and says
// that the cards stay.
func TestFlashcardDisable(t *testing.T) {
	root := fcVault(t, fcSettingsOn)
	writeVaultFile(t, root, "flashcards/Card.md", "---\nflashcard: basic\n---\nF\n?\nB\n")
	code, out := fcRun(t, "flashcard", "disable", "--vault", root)
	if code != 0 {
		t.Fatalf("disable exited %d: %s", code, out)
	}
	if fcEnabled(t, root) {
		t.Fatal("the feature object must hold enabled: false")
	}
	if _, err := os.Stat(filepath.Join(root, "flashcards", "Card.md")); err != nil {
		t.Fatalf("disable must delete no file: %v", err)
	}
	if !strings.Contains(strings.ToLower(out), "stay") {
		t.Fatalf("the message must say that the cards stay in flashcards/: %s", out)
	}
}

// Each flashcard command refuses a server vault.
func TestFlashcardCommandsRefuseServerVault(t *testing.T) {
	isolatedCLI(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/notes" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	for _, args := range [][]string{
		{"flashcard", "enable"},
		{"flashcard", "disable"},
		{"flashcard", "list"},
		{"flashcard", "new", "--type", "basic", "--front", "F", "--back", "B"},
	} {
		full := append(append([]string{}, args...), "--server", server.URL, "--token", "t")
		code, out := fcRun(t, full...)
		if code == 0 {
			t.Errorf("zn %v on a server vault must exit non-zero: %s", args, out)
		}
		if !strings.Contains(out, "Flashcards need a local vault.") {
			t.Errorf("zn %v: the server message is missing: %s", args, out)
		}
	}
}

// List and new need the feature on. They exit non-zero and write no file.
func TestFlashcardListAndNewNeedFeatureOn(t *testing.T) {
	for name, settings := range map[string]string{"no object": fcSettingsNone, "off": fcSettingsOff} {
		t.Run(name, func(t *testing.T) {
			root := fcVault(t, settings)
			before := fcSnapshot(t, root)
			for _, args := range [][]string{
				{"flashcard", "list"},
				{"flashcard", "new", "--type", "basic", "--front", "F", "--back", "B"},
			} {
				full := append(append([]string{}, args...), "--vault", root)
				code, out := fcRun(t, full...)
				if code == 0 {
					t.Errorf("zn %v with the feature off must exit non-zero: %s", args, out)
				}
				if !strings.Contains(strings.ToLower(out), "off") {
					t.Errorf("zn %v: the message must say that the feature is off: %s", args, out)
				}
			}
			if after := fcSnapshot(t, root); !reflect.DeepEqual(before, after) {
				t.Fatalf("a refused command changed a file:\nbefore %v\nafter  %v", before, after)
			}
		})
	}
}

// fcDueCard writes a card page and a state that is due since two days.
func fcDueCard(t *testing.T, root, name, id, fieldValue string) {
	t.Helper()
	writeVaultFile(t, root, "flashcards/"+name+".md",
		"---\nflashcard: basic\nflashcard-id: "+id+"\nfield: "+fieldValue+"\n---\nFront "+name+"\n?\nBack "+name+"\n")
	v, err := vault.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	due := fcNow.Add(-48 * time.Hour)
	err = flashcards.NewStore(v).Save(flashcards.PageState{
		ID: id, Path: name + ".md",
		Cards: map[string]flashcards.CardRecord{"front": {State: flashcards.CardState{
			Phase: flashcards.PhaseReview, Due: due, LastReview: due.Add(-72 * time.Hour),
			Reps: 2, Stability: 5, Difficulty: 5, ScheduledDays: 3,
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// List --due --filter --json gives only the due cards that match, and
// it changes no file.
func TestFlashcardListDueFilterJSON(t *testing.T) {
	root := fcVault(t, fcSettingsOn)
	fcDueCard(t, root, "Due X", "fc-aaaaaaaaaa", "x")
	fcDueCard(t, root, "Due Y", "fc-bbbbbbbbbb", "y")
	writeVaultFile(t, root, "flashcards/New X.md", "---\nflashcard: basic\nfield: x\n---\nF\n?\nB\n")
	before := fcSnapshot(t, root)
	code, out := fcRun(t, "flashcard", "list", "--due", "--filter", "field:x", "--json", "--vault", root)
	if code != 0 {
		t.Fatalf("list exited %d: %s", code, out)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("the output is not a JSON array: %v\n%s", err, out)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d cards, want only the due card with field x: %s", len(rows), out)
	}
	row := rows[0]
	if path, _ := row["path"].(string); !strings.HasSuffix(path, "Due X.md") {
		t.Fatalf("path = %v, want the page Due X.md", row["path"])
	}
	if fields, ok := row["fields"]; !ok || !strings.Contains(toJSON(t, fields), `"x"`) {
		t.Fatalf("the card must give its fields with field x: %s", out)
	}
	if !strings.Contains(out, "front") {
		t.Fatalf("the card must give its card key: %s", out)
	}
	if !strings.Contains(strings.ToLower(out), "due") {
		t.Fatalf("the card must give its due point: %s", out)
	}
	if after := fcSnapshot(t, root); !reflect.DeepEqual(before, after) {
		t.Fatalf("list changed a file:\nbefore %v\nafter  %v", before, after)
	}
}

// New --json gives the new path, and the page has the type and the field.
func TestFlashcardNewBasicJSON(t *testing.T) {
	root := fcVault(t, fcSettingsOn)
	code, out := fcRun(t, "flashcard", "new", "--type", "basic", "--front", "F", "--back", "B",
		"--field", "field=x", "--json", "--vault", root)
	if code != 0 {
		t.Fatalf("new exited %d: %s", code, out)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("the output is not a JSON object: %v\n%s", err, out)
	}
	if path, _ := doc["path"].(string); !strings.HasSuffix(path, "F.md") {
		t.Fatalf("path = %v, want a path that ends with F.md", doc["path"])
	}
	raw, err := os.ReadFile(filepath.Join(root, "flashcards", "F.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"flashcard: basic", "field: x"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the page must hold %q:\n%s", want, raw)
		}
	}
}

// A basic card with no back is refused.
func TestFlashcardNewEmptyBack(t *testing.T) {
	root := fcVault(t, fcSettingsOn)
	before := fcSnapshot(t, root)
	code, out := fcRun(t, "flashcard", "new", "--type", "basic", "--front", "F", "--vault", root)
	if code == 0 {
		t.Fatalf("new with no back must exit non-zero: %s", out)
	}
	if !strings.Contains(out, "The back is empty.") {
		t.Fatalf("the message must be \"The back is empty.\": %s", out)
	}
	if after := fcSnapshot(t, root); !reflect.DeepEqual(before, after) {
		t.Fatalf("a refused new changed a file:\nbefore %v\nafter  %v", before, after)
	}
}

// An unknown type and a field with no "=" are refused, with a reason.
func TestFlashcardNewBadTypeOrField(t *testing.T) {
	for name, extra := range map[string][]string{
		"unknown type":    {"--type", "quiz", "--front", "F", "--back", "B"},
		"field with no =": {"--type", "basic", "--front", "F", "--back", "B", "--field", "level"},
	} {
		t.Run(name, func(t *testing.T) {
			root := fcVault(t, fcSettingsOn)
			before := fcSnapshot(t, root)
			args := append([]string{"flashcard", "new", "--vault", root}, extra...)
			code, out := fcRun(t, args...)
			if code == 0 {
				t.Fatalf("new must exit non-zero: %s", out)
			}
			if strings.Contains(out, "unknown command") {
				t.Fatalf("the command must be known and refuse the value, not the parser: %s", out)
			}
			lower := strings.ToLower(out)
			if !strings.Contains(lower, "type") && !strings.Contains(lower, "field") {
				t.Fatalf("new must print the reason, and the reason must name the type or the field: %s", out)
			}
			if after := fcSnapshot(t, root); !reflect.DeepEqual(before, after) {
				t.Fatalf("a refused new changed a file:\nbefore %v\nafter  %v", before, after)
			}
		})
	}
}

// --back - reads the back from stdin.
func TestFlashcardNewBackFromStdin(t *testing.T) {
	root := fcVault(t, fcSettingsOn)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString("Text from stdin\n"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	prev := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = prev; _ = r.Close() }()
	code, out := fcRun(t, "flashcard", "new", "--type", "basic", "--front", "F", "--back", "-", "--vault", root)
	if code != 0 {
		t.Fatalf("new exited %d: %s", code, out)
	}
	raw, err := os.ReadFile(filepath.Join(root, "flashcards", "F.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "?\nText from stdin") {
		t.Fatalf("the back must be the stdin text:\n%s", raw)
	}
}

// helpOutput runs `zn help` with no colour.
func helpOutput(t *testing.T, args ...string) string {
	t.Helper()
	t.Setenv("NO_COLOR", "1")
	t.Setenv("FORCE_COLOR", "")
	code, out := fcRun(t, append([]string{"help"}, args...)...)
	if code != 0 {
		t.Fatalf("zn help %v exited %d: %s", args, code, out)
	}
	return out
}

// With the feature off, with no object, with no vault and
// with a server vault, the help is the help of the current release.
func TestHelpWithFeatureOffIsUnchanged(t *testing.T) {
	root := fcVault(t, fcSettingsNone)
	reference := helpOutput(t)
	if strings.Contains(strings.ToLower(reference), "flashcard") {
		t.Fatalf("the help with no vault must have no flashcards section:\n%s", reference)
	}
	offRoot := fcVault(t, fcSettingsOff)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	for name, args := range map[string][]string{
		"no object":    {"--vault", root},
		"feature off":  {"--vault", offRoot},
		"server vault": {"--server", server.URL, "--token", "t"},
	} {
		if got := helpOutput(t, args...); got != reference {
			t.Errorf("%s: the help differs from the help with no vault:\n%s", name, got)
		}
	}
	if out := captureOutput(t, func() { _ = Main([]string{"__complete", "--", "fl"}) }); strings.Contains(out, "flashcard") {
		t.Errorf("shell completion must not list zn flashcard: %q", out)
	}
}

// The typo hint names flashcard only when the help does.
func TestTypoHintNamesFlashcardOnlyWhenOn(t *testing.T) {
	none := fcVault(t, fcSettingsNone)
	off := fcVault(t, fcSettingsOff)
	on := fcVault(t, fcSettingsOn)
	for name, args := range map[string][]string{
		"no vault":  {"flashcrd"},
		"no object": {"flashcrd", "--vault", none},
		"off":       {"--vault", off, "flashcrd"},
	} {
		code, out := fcRun(t, args...)
		if code == 0 || strings.Contains(out, "\"flashcard\"") {
			t.Errorf("%s: want a refusal with no flashcard hint, got %d: %s", name, code, out)
		}
	}
	code, out := fcRun(t, "--vault", on, "flashcrd")
	if code == 0 || !strings.Contains(out, "Did you mean \"flashcard\"") {
		t.Errorf("feature on: want the flashcard hint, got %d: %s", code, out)
	}
}

// With the feature on in a local vault, the help has a
// flashcards section with the four commands.
func TestHelpWithFeatureOnHasFlashcards(t *testing.T) {
	root := fcVault(t, fcSettingsOn)
	out := helpOutput(t, "--vault", root)
	for _, row := range []string{"flashcard enable", "flashcard disable", "flashcard list", "flashcard new"} {
		if !strings.Contains(out, row) {
			t.Errorf("the help must have the row %q:\n%s", row, out)
		}
	}
}
