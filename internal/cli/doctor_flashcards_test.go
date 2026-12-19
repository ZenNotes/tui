package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests check the flashcard part of `zn doctor`. They read only the
// output of the command: the text and the JSON report.

// fcDoctor runs `zn doctor --json` on the vault. It gives the raw output and
// the checks. The command can exit non-zero, so it does not check the code.
func fcDoctor(t *testing.T, root string) (string, []diagnosticCheck) {
	t.Helper()
	_, out := fcRun(t, "doctor", "--json", "--vault", root)
	var report struct {
		Checks []diagnosticCheck `json:"checks"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(out, "\n{\"error\"", 2)[0]), &report); err != nil {
		t.Fatalf("doctor json: %v\n%s", err, out)
	}
	return out, report.Checks
}

// fcChecksWith gives the checks that hold every text in their name, message or hint.
// It skips the checks that exist with no feature object, because their
// messages hold temporary paths that carry the test name.
func fcChecksWith(checks []diagnosticCheck, texts ...string) []diagnosticCheck {
	var found []diagnosticCheck
	for _, c := range checks {
		switch c.Name {
		case "configuration", "saved vaults", "installation", "editor", "workspace", "access", "managed servers":
			continue
		}
		whole := c.Name + " " + c.Message + " " + strings.Join(c.Hint, " ")
		all := true
		for _, text := range texts {
			if !strings.Contains(whole, text) {
				all = false
			}
		}
		if all {
			found = append(found, c)
		}
	}
	return found
}

func fcSettingsWith(fsrs string) string {
	return `{"primaryNotesLocation":"root","flashcards":{"enabled":true,"fsrs":{` + fsrs + `}}}`
}

// With no feature object, the flashcard checks add nothing: no check and no
// text of the report mention flashcards, even when the vault has flashcard files.
func TestDoctorUnchangedWithNoObject(t *testing.T) {
	root := fcVault(t, fcSettingsNone)
	writeVaultFile(t, root, "flashcards/Card.md", "---\nflashcard: quiz\nfolder: X\n---\nQ\n")
	writeVaultFile(t, root, "inbox/flashcards/Note.md", "# Note\n")
	writeVaultFile(t, root, ".zennotes/flashcards/fc-aaaaaaaaaa.json", `{"version":2}`)
	writeVaultFile(t, root, ".zennotes/flashcards/stray.txt", "x")

	out, checks := fcDoctor(t, root)

	if strings.Contains(strings.ToLower(out), "flashcard") {
		t.Errorf("doctor output mentions flashcards with no feature object:\n%s", out)
	}
	for _, c := range checks {
		switch c.Name {
		case "configuration", "saved vaults", "installation", "editor", "workspace", "access", "managed servers":
		default:
			if !strings.HasPrefix(c.Name, "server ") {
				t.Errorf("unexpected check %q with no feature object", c.Name)
			}
		}
	}
}

// With the feature on and a clean vault, doctor reports no flashcard problem.
func TestDoctorCleanFlashcardVaultHasNoProblem(t *testing.T) {
	root := fcVault(t, fcSettingsOn)
	writeVaultFile(t, root, "flashcards/Card.md", "---\nflashcard: basic\n---\nFront\n?\nBack\n")
	_, checks := fcDoctor(t, root)
	for _, c := range checks {
		if !c.OK && strings.Contains(strings.ToLower(c.Name+c.Message), "flashcard") {
			t.Errorf("a clean flashcard vault gives the failed check %+v", c)
		}
	}
}

// Each bad fsrs value gives a failing check that names the key.
func TestDoctorReportsBadFlashcardSettings(t *testing.T) {
	cases := []struct{ name, fsrs, key string }{
		{"retention above the range", `"desiredRetention":1.5`, "desiredRetention"},
		{"20 weights", `"weights":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20]`, "weights"},
		{"interval zero", `"maximumIntervalDays":0`, "maximumIntervalDays"},
		{"interval 40000", `"maximumIntervalDays":40000`, "maximumIntervalDays"},
		{"step 0m", `"learningSteps":["0m"]`, "learningSteps"},
		{"negative step", `"learningSteps":["-5m"]`, "learningSteps"},
		{"step 25h", `"relearningSteps":["25h"]`, "relearningSteps"},
		{"step is not a duration", `"learningSteps":["soon"]`, "learningSteps"},
		{"11 steps", `"learningSteps":["1m","2m","3m","4m","5m","6m","7m","8m","9m","10m","11m"]`, "learningSteps"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := fcVault(t, fcSettingsWith(tc.fsrs))
			out, checks := fcDoctor(t, root)
			found := fcChecksWith(checks, tc.key)
			if len(found) == 0 {
				t.Fatalf("no check names %s:\n%s", tc.key, out)
			}
			for _, c := range found {
				if c.OK {
					t.Errorf("the check for %s is OK: %+v", tc.key, c)
				}
			}
		})
	}
}

// Empty step lists are valid. Doctor reports no problem for them, and it
// still reports a bad step in the same position.
func TestDoctorAcceptsEmptyStepLists(t *testing.T) {
	bad := fcVault(t, fcSettingsWith(`"learningSteps":["0m"],"relearningSteps":["0m"]`))
	if _, checks := fcDoctor(t, bad); len(fcChecksWith(checks, "learningSteps")) == 0 {
		t.Fatal("doctor must report a bad step, so that this test can tell a report from no report")
	}

	root := fcVault(t, fcSettingsWith(`"learningSteps":[],"relearningSteps":[]`))
	out, checks := fcDoctor(t, root)
	if strings.Contains(out, "learningSteps") || strings.Contains(out, "relearningSteps") {
		t.Errorf("doctor reports empty step lists:\n%s", out)
	}
	for _, c := range checks {
		if !c.OK && strings.Contains(strings.ToLower(c.Name+c.Message), "flashcard") {
			t.Errorf("empty step lists give the failed check %+v", c)
		}
	}
}

// A state file with an unknown version is reported with its file name, and
// doctor does not change it.
func TestDoctorReportsUnknownStateVersion(t *testing.T) {
	root := fcVault(t, fcSettingsOn)
	writeVaultFile(t, root, "flashcards/Card.md", "---\nflashcard: basic\nflashcard-id: fc-aaaaaaaaaa\n---\nF\n?\nB\n")
	state := `{"version":2,"id":"fc-aaaaaaaaaa","path":"flashcards/Card.md","cards":{}}`
	writeVaultFile(t, root, ".zennotes/flashcards/fc-aaaaaaaaaa.json", state)

	out, checks := fcDoctor(t, root)

	found := fcChecksWith(checks, "fc-aaaaaaaaaa")
	if len(found) == 0 {
		t.Fatalf("no check names the state file:\n%s", out)
	}
	if !strings.Contains(strings.ToLower(found[0].Message), "version") {
		t.Errorf("the message does not name the version: %+v", found[0])
	}
	raw, err := os.ReadFile(filepath.Join(root, ".zennotes", "flashcards", "fc-aaaaaaaaaa.json"))
	if err != nil || string(raw) != state {
		t.Errorf("doctor changed the state file: %q, %v", raw, err)
	}
}

// A card page with the frontmatter key folder gets a warning that names it.
func TestDoctorWarnsFolderKey(t *testing.T) {
	root := fcVault(t, fcSettingsOn)
	writeVaultFile(t, root, "flashcards/Sub/Moved.md", "---\nflashcard: basic\nfolder: Work\n---\nF\n?\nB\n")
	writeVaultFile(t, root, "flashcards/Fine.md", "---\nflashcard: basic\n---\nF\n?\nB\n")

	out, checks := fcDoctor(t, root)

	if len(fcChecksWith(checks, "flashcards/Sub/Moved.md", "folder")) == 0 {
		t.Fatalf("no check warns about the key folder on flashcards/Sub/Moved.md:\n%s", out)
	}
	if len(fcChecksWith(checks, "flashcards/Fine.md")) != 0 {
		t.Errorf("doctor names a page that has no folder key:\n%s", out)
	}
}

// Doctor reports each flashcard problem, in the JSON output and in the text.
func TestDoctorReportsFlashcardProblems(t *testing.T) {
	root := fcVault(t, fcSettingsWith(`"desiredRetention":1.5`))
	writeVaultFile(t, root, "flashcards/Quiz.md", "---\nflashcard: quiz\n---\nQ\n?\nA\n")
	writeVaultFile(t, root, "flashcards/NoBack.md", "---\nflashcard: basic\n---\nQ\n?\n")
	writeVaultFile(t, root, ".zennotes/flashcards/fc-bbbbbbbbbb.json", `{"version":9,"id":"fc-bbbbbbbbbb"}`)
	writeVaultFile(t, root, ".zennotes/flashcards/stray.txt", "x")
	if err := os.MkdirAll(filepath.Join(root, "inbox", "flashcards"), 0o755); err != nil {
		t.Fatal(err)
	}
	wants := []string{"desiredRetention", "fc-bbbbbbbbbb", "stray.txt", "inbox/flashcards", "flashcards/Quiz.md", "flashcards/NoBack.md"}

	jsonOut, checks := fcDoctor(t, root)
	for _, want := range wants {
		if len(fcChecksWith(checks, want)) == 0 {
			t.Errorf("the JSON report has no check that names %q:\n%s", want, jsonOut)
		}
	}

	_, text := fcRun(t, "doctor", "--vault", root)
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("the text output does not name %q:\n%s", want, text)
		}
	}
}
