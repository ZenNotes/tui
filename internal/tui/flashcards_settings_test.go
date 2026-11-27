package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/flashcards"
	"github.com/ZenNotes/tui/internal/vim"
)

const (
	fcOffMessage    = "Flashcards are off. Turn them on in Settings."
	fcServerMessage = "Flashcards need a local vault."
)

func fcVaultPath(root string) string { return filepath.Join(root, ".zennotes", "vault.json") }

// fcWriteVaultJSON writes vault.json with the given text.
func fcWriteVaultJSON(t *testing.T, root, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".zennotes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fcVaultPath(root), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fcVaultBytes reads vault.json. A missing file gives nil.
func fcVaultBytes(t *testing.T, root string) []byte {
	t.Helper()
	b, err := os.ReadFile(fcVaultPath(root))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return b
}

// fcReload loads the index again, as the queued refresh does.
func fcReload(t *testing.T, a *App) {
	t.Helper()
	m := a.loadIndexCmd()().(indexLoadedMsg)
	if m.err != nil {
		t.Fatal(m.err)
	}
	a.idx = m.idx
}

// fcSettings opens a fresh Settings view over the current index.
func fcSettings(t *testing.T, a *App) *settingsView {
	t.Helper()
	fcReload(t, a)
	v := &settingsView{}
	v.refresh(a)
	return v
}

func fcFlashcardLines(v *settingsView) []string {
	out := []string{}
	for _, l := range v.lines {
		if strings.Contains(l, "flashcards") {
			out = append(out, l)
		}
	}
	return out
}

// fcRowIndex finds the row whose name is section.key.
func fcRowIndex(t *testing.T, v *settingsView, name string) int {
	t.Helper()
	for i, s := range v.settings {
		if s.section+"."+s.key == name {
			return i
		}
	}
	t.Fatalf("no Settings row %q in:\n%s", name, strings.Join(v.lines, "\n"))
	return -1
}

func fcRowLine(t *testing.T, v *settingsView, name string) string {
	t.Helper()
	return v.lines[fcRowIndex(t, v, name)]
}

// fcEnter presses Enter on a row.
func fcEnter(t *testing.T, a *App, v *settingsView, name string) {
	t.Helper()
	v.list.cursor = fcRowIndex(t, v, name)
	if !v.handleKey(a, vim.Key{Name: "enter"}) {
		t.Fatalf("Settings did not handle Enter on %q", name)
	}
}

// fcEdit enters a text value in the prompt of a row.
func fcEdit(t *testing.T, a *App, v *settingsView, name, text string) {
	t.Helper()
	fcEnter(t, a, v, name)
	submitPrompt(t, a, text)
}

func fcPlainNotes(t *testing.T, root string) map[string][]byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "flashcards", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	notes := map[string][]byte{
		"flashcards/One.md":   []byte("# One\n\nplain\n"),
		"flashcards/Two.md":   []byte("---\ntitle: Two\n---\nplain two\n"),
		"flashcards/sub/3.md": []byte("# Three\r\n\r\nplain three\r\n"),
	}
	for rel, b := range notes {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return notes
}

func fcNotesUnderFolder(a *App) []string {
	out := []string{}
	for _, n := range a.idx.notes {
		if strings.HasPrefix(n.Path, "flashcards/") {
			out = append(out, n.Path)
		}
	}
	slices.Sort(out)
	return out
}

func fcSavedSettings(t *testing.T, root string) flashcards.Settings {
	t.Helper()
	b := fcVaultBytes(t, root)
	if b == nil {
		return flashcards.DefaultSettings()
	}
	raw := map[string]any{}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	s, _ := flashcards.ParseSettings(raw)
	return s
}

func fcServerApp(t *testing.T) (*App, string) {
	t.Helper()
	a, root := newFeatureTestApp(t)
	a.backend = remoteRefreshBackend{Backend: a.backend}
	a.opts.Backend = a.backend
	a.opts.Target = backend.Target{Kind: backend.KindRemote, BaseURL: "https://remote-vault.invalid"}
	return a, root
}

func fcTabState(a *App) string {
	t := a.activeTab()
	if t == nil {
		return "none"
	}
	return fmt.Sprintf("%d:%T", len(a.activePane.tabs), t.view)
}

func fcEx(a *App, name, args string) {
	_, _ = a.runEx(nil, vim.ExCommand{Name: name, Args: args})
}

// AC3: with no feature object, Settings shows one new row and no other change.
func TestSettingsShowsOneFlashcardRowWhenOff(t *testing.T) {
	a, _ := newFeatureTestApp(t)
	v := fcSettings(t, a)
	lines := fcFlashcardLines(v)
	if len(lines) != 1 {
		t.Fatalf("flashcard rows with no feature object = %q, want one switch row", lines)
	}
	if want := "vault · flashcards.enabled = false"; lines[0] != want {
		t.Errorf("switch row = %q, want %q", lines[0], want)
	}
	// An object that is off shows the same single row.
	a2, root := newFeatureTestApp(t)
	fcWriteVaultJSON(t, root, `{"flashcards": {"enabled": false, "newPerDay": 5}}`)
	v2 := fcSettings(t, a2)
	if got := fcFlashcardLines(v2); len(got) != 1 || got[0] != lines[0] {
		t.Errorf("flashcard rows with the feature off = %q, want %q", got, lines)
	}
	// All other rows equal those of a vault with no object.
	rest := func(v *settingsView) []string {
		out := []string{}
		for _, l := range v.lines {
			if !strings.Contains(l, "flashcards") {
				out = append(out, l)
			}
		}
		return out
	}
	if !slices.Equal(rest(v), rest(v2)) {
		t.Errorf("the other rows changed with an object that is off")
	}
}

// AC6 (Settings part): the switch row turns the feature on.
func TestSettingsSwitchTurnsOnFlashcards(t *testing.T) {
	a, root := newFeatureTestApp(t)
	v := fcSettings(t, a)
	fcEnter(t, a, v, "flashcards.enabled")
	if a.overlay != nil {
		t.Fatalf("overlay = %T after the switch with no plain notes, want none", a.overlay)
	}
	if info, err := os.Stat(filepath.Join(root, "flashcards")); err != nil || !info.IsDir() {
		t.Errorf("the card folder does not exist after the switch: %v", err)
	}
	if !fcSavedSettings(t, root).Enabled {
		t.Errorf("vault.json does not hold enabled: true:\n%s", fcVaultBytes(t, root))
	}
	fcReload(t, a)
	if !a.idx.settings.FlashcardsEnabled {
		t.Error("the index does not show the feature on")
	}
}

// AC7: :flashcards enable turns the feature on.
func TestExEnableTurnsOnFlashcards(t *testing.T) {
	a, root := newFeatureTestApp(t)
	fcEx(a, "flashcards", "enable")
	if a.messageErr {
		t.Fatalf("error message: %q", a.message)
	}
	if info, err := os.Stat(filepath.Join(root, "flashcards")); err != nil || !info.IsDir() {
		t.Errorf("the card folder does not exist: %v", err)
	}
	if !fcSavedSettings(t, root).Enabled {
		t.Errorf("vault.json does not hold enabled: true:\n%s", fcVaultBytes(t, root))
	}
}

// AC13 (TUI part): a folder error shows and keeps the object.
func TestEnableErrorShowsAndKeepsObject(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the root user can write in a read-only folder")
	}
	a, root := newFeatureTestApp(t)
	fcWriteVaultJSON(t, root, `{"flashcards": {"enabled": false, "newPerDay": 7}}`)
	before := fcVaultBytes(t, root)
	v := fcSettings(t, a)
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })

	fcEnter(t, a, v, "flashcards.enabled")
	if !a.messageErr || a.message == "" {
		t.Errorf("no error message after a folder error: %q (error %v)", a.message, a.messageErr)
	}
	if after := fcVaultBytes(t, root); !bytes.Equal(before, after) {
		t.Errorf("vault.json changed:\nbefore %s\nafter  %s", before, after)
	}
	if _, err := os.Stat(filepath.Join(root, "flashcards")); err == nil {
		t.Error("the card folder exists after a folder error")
	}
}

// AC14: plain notes in the folder give a count and a confirmation first.
func TestEnableAsksWithPlainNoteCount(t *testing.T) {
	a, root := newFeatureTestApp(t)
	notes := fcPlainNotes(t, root)
	v := fcSettings(t, a)
	before := fcVaultBytes(t, root)

	fcEnter(t, a, v, "flashcards.enabled")
	c, ok := a.overlay.(*confirmDialog)
	if !ok {
		t.Fatalf("overlay = %T, want a confirmation", a.overlay)
	}
	if !strings.Contains(c.message, "3") {
		t.Errorf("confirmation %q does not show the count 3", c.message)
	}
	if after := fcVaultBytes(t, root); !bytes.Equal(before, after) {
		t.Errorf("vault.json changed before the confirmation:\n%s", after)
	}
	for rel, want := range notes {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s changed before the confirmation", rel)
		}
	}

	// The same flow starts with :flashcards enable.
	a.overlay = nil
	fcEx(a, "flashcards", "enable")
	c, ok = a.overlay.(*confirmDialog)
	if !ok || !strings.Contains(c.message, "3") {
		t.Errorf(":flashcards enable overlay = %T, want a confirmation with the count 3", a.overlay)
	}
}

// AC15: cancel keeps vault.json and the notes tree.
func TestEnableCancelKeepsVault(t *testing.T) {
	a, root := newFeatureTestApp(t)
	fcPlainNotes(t, root)
	v := fcSettings(t, a)
	before := fcVaultBytes(t, root)

	fcEnter(t, a, v, "flashcards.enabled")
	if _, ok := a.overlay.(*confirmDialog); !ok {
		t.Fatalf("overlay = %T, want a confirmation", a.overlay)
	}
	a.overlay.handleKey(a, vim.R('n'))
	if a.overlay != nil {
		t.Errorf("overlay = %T after cancel, want none", a.overlay)
	}
	if after := fcVaultBytes(t, root); !bytes.Equal(before, after) {
		t.Errorf("vault.json changed after cancel:\nbefore %s\nafter  %s", before, after)
	}
	fcReload(t, a)
	want := []string{"flashcards/One.md", "flashcards/Two.md", "flashcards/sub/3.md"}
	slices.Sort(want)
	if got := fcNotesUnderFolder(a); !slices.Equal(got, want) {
		t.Errorf("notes tree under flashcards/ = %v, want %v", got, want)
	}
}

// AC16 (Settings part): confirm turns the feature on, keeps the bytes and
// takes the notes out of the notes tree.
func TestEnableConfirmAdoptsNotes(t *testing.T) {
	a, root := newFeatureTestApp(t)
	notes := fcPlainNotes(t, root)
	v := fcSettings(t, a)

	fcEnter(t, a, v, "flashcards.enabled")
	if _, ok := a.overlay.(*confirmDialog); !ok {
		t.Fatalf("overlay = %T, want a confirmation", a.overlay)
	}
	a.overlay.handleKey(a, vim.R('y'))
	if a.messageErr {
		t.Fatalf("error message: %q", a.message)
	}
	if !fcSavedSettings(t, root).Enabled {
		t.Errorf("vault.json does not hold enabled: true:\n%s", fcVaultBytes(t, root))
	}
	for rel, want := range notes {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s changed after the confirmation: %v", rel, err)
		}
	}
	fcReload(t, a)
	if got := fcNotesUnderFolder(a); len(got) != 0 {
		t.Errorf("notes tree still shows %v", got)
	}
}

// AC21 (TUI part): turn off in Settings and with :flashcards disable.
func TestDisableFromSettingsAndEx(t *testing.T) {
	for _, via := range []string{"settings", "ex"} {
		t.Run(via, func(t *testing.T) {
			a, root := newFeatureTestApp(t)
			fcWriteVaultJSON(t, root, `{"flashcards": {"enabled": true, "newPerDay": 7}}`)
			if err := os.MkdirAll(filepath.Join(root, "flashcards"), 0o755); err != nil {
				t.Fatal(err)
			}
			card := filepath.Join(root, "flashcards", "Keep.md")
			if err := os.WriteFile(card, []byte("keep\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			v := fcSettings(t, a)
			if via == "settings" {
				fcEnter(t, a, v, "flashcards.enabled")
			} else {
				fcEx(a, "flashcards", "disable")
			}
			if a.messageErr {
				t.Fatalf("error message: %q", a.message)
			}
			s := fcSavedSettings(t, root)
			if s.Enabled {
				t.Errorf("vault.json still holds enabled: true:\n%s", fcVaultBytes(t, root))
			}
			if s.NewPerDay != 7 {
				t.Errorf("newPerDay = %d, want 7 kept", s.NewPerDay)
			}
			if b, err := os.ReadFile(card); err != nil || string(b) != "keep\n" {
				t.Errorf("the card file changed or is gone: %v", err)
			}
			if !strings.Contains(a.message, "flashcards/") {
				t.Errorf("message %q does not say that the cards stay in flashcards/", a.message)
			}
			fcReload(t, a)
			if a.idx.settings.FlashcardsEnabled {
				t.Error("the index shows the feature on")
			}
			if lines := fcFlashcardLines(fcSettings(t, a)); len(lines) != 1 {
				t.Errorf("flashcard rows after turn off = %q, want the switch only", lines)
			}
		})
	}
}

// AC24 (TUI part): a server vault gives the server message and no file write.
func TestFlashcardActionsOnServerVault(t *testing.T) {
	a, root := fcServerApp(t)
	v := fcSettings(t, a)
	if lines := fcFlashcardLines(v); len(lines) != 1 {
		t.Fatalf("flashcard rows on a server vault = %q, want the switch row", lines)
	}
	check := func(label string) {
		t.Helper()
		if a.message != fcServerMessage {
			t.Errorf("%s: message = %q, want %q", label, a.message, fcServerMessage)
		}
		if _, err := os.Stat(filepath.Join(root, "flashcards")); err == nil {
			t.Errorf("%s: the card folder exists", label)
		}
		if _, err := os.Stat(fcVaultPath(root)); err == nil {
			t.Errorf("%s: vault.json exists", label)
		}
		if a.overlay != nil {
			t.Errorf("%s: overlay = %T, want none", label, a.overlay)
		}
	}
	fcEnter(t, a, v, "flashcards.enabled")
	check("Settings switch")
	for _, args := range []string{"enable", "", "review"} {
		a.message = ""
		fcEx(a, "flashcards", args)
		check(":flashcards " + args)
	}
	a.message = ""
	fcEx(a, "flashcard", "new")
	check(":flashcard new")
}

// AC25: with the feature off, the commands show the off message and open nothing.
func TestFlashcardCommandsWhenOff(t *testing.T) {
	cases := map[string]string{
		"no object":     "",
		"object is off": `{"flashcards": {"enabled": false}}`,
	}
	for label, vaultJSON := range cases {
		t.Run(label, func(t *testing.T) {
			a, root := newFeatureTestApp(t)
			if vaultJSON != "" {
				fcWriteVaultJSON(t, root, vaultJSON)
			}
			fcReload(t, a)
			before := fcTabState(a)
			beforeJSON := fcVaultBytes(t, root)
			for _, c := range []struct{ name, args string }{
				{"flashcards", ""},
				{"view", "flashcards"},
				{"flashcards", "review"},
				{"flashcard", "new"},
			} {
				a.message, a.messageErr = "", false
				fcEx(a, c.name, c.args)
				if a.message != fcOffMessage {
					t.Errorf(":%s %s: message = %q, want %q", c.name, c.args, a.message, fcOffMessage)
				}
				if a.overlay != nil {
					t.Errorf(":%s %s: overlay = %T, want none", c.name, c.args, a.overlay)
				}
				if got := fcTabState(a); got != before {
					t.Errorf(":%s %s: tabs %q, want %q", c.name, c.args, got, before)
				}
			}
			if after := fcVaultBytes(t, root); !bytes.Equal(beforeJSON, after) {
				t.Errorf("vault.json changed:\n%s", after)
			}
			if _, err := os.Stat(filepath.Join(root, "flashcards")); err == nil {
				t.Error("the card folder exists")
			}
		})
	}
}

const fcOnJSON = `{"flashcards": {"enabled": true, "groupBy": "deck", "newPerDay": 12, "reviewsPerDay": 150, "dayStartHour": 5,
 "fsrs": {"desiredRetention": 0.85, "maximumIntervalDays": 1000, "learningSteps": ["2m"], "relearningSteps": ["5m"]}}}`

// AC108: Settings refuses a value out of range and keeps the earlier value.
func TestSettingsRefusesOutOfRangeValue(t *testing.T) {
	cases := []struct{ name, text string }{
		{"flashcards.fsrs.desiredRetention", "0.5"},
		{"flashcards.fsrs.desiredRetention", "1.2"},
		{"flashcards.fsrs.desiredRetention", "abc"},
		{"flashcards.fsrs.maximumIntervalDays", "0"},
		{"flashcards.fsrs.maximumIntervalDays", "40000"},
		{"flashcards.newPerDay", "-1"},
		{"flashcards.reviewsPerDay", "100000"},
		{"flashcards.dayStartHour", "24"},
		{"flashcards.fsrs.weights", "1, 2, 3"},
	}
	for _, c := range cases {
		t.Run(c.name+"="+c.text, func(t *testing.T) {
			a, root := newFeatureTestApp(t)
			fcWriteVaultJSON(t, root, fcOnJSON)
			before := fcVaultBytes(t, root)
			v := fcSettings(t, a)
			line := fcRowLine(t, v, c.name)
			fcEdit(t, a, v, c.name, c.text)
			if !a.messageErr || a.message == "" {
				t.Errorf("no error message: %q (error %v)", a.message, a.messageErr)
			}
			if after := fcVaultBytes(t, root); !bytes.Equal(before, after) {
				t.Errorf("vault.json changed:\nbefore %s\nafter  %s", before, after)
			}
			if got := fcRowLine(t, fcSettings(t, a), c.name); got != line {
				t.Errorf("row = %q, want the earlier %q", got, line)
			}
		})
	}
}

// AC170: Settings refuses the learning step 30h and keeps the earlier value.
func TestSettingsRefusesThirtyHourStep(t *testing.T) {
	for _, name := range []string{"flashcards.fsrs.learningSteps", "flashcards.fsrs.relearningSteps"} {
		t.Run(name, func(t *testing.T) {
			a, root := newFeatureTestApp(t)
			fcWriteVaultJSON(t, root, fcOnJSON)
			before := fcVaultBytes(t, root)
			v := fcSettings(t, a)
			line := fcRowLine(t, v, name)
			fcEdit(t, a, v, name, "30h")
			if !a.messageErr || a.message == "" {
				t.Errorf("no error message: %q (error %v)", a.message, a.messageErr)
			}
			if after := fcVaultBytes(t, root); !bytes.Equal(before, after) {
				t.Errorf("vault.json changed:\nbefore %s\nafter  %s", before, after)
			}
			if got := fcRowLine(t, fcSettings(t, a), name); got != line {
				t.Errorf("row = %q, want the earlier %q", got, line)
			}
		})
	}
}

// AC109, AC171: with the feature on, Settings shows the switch, the group
// key, the daily limits and the FSRS values, and no algorithm choice.
func TestSettingsShowsFlashcardRowsWhenOn(t *testing.T) {
	a, root := newFeatureTestApp(t)
	fcWriteVaultJSON(t, root, fcOnJSON)
	v := fcSettings(t, a)
	want := map[string]string{
		"flashcards.enabled":                  "true",
		"flashcards.groupBy":                  "deck",
		"flashcards.newPerDay":                "12",
		"flashcards.reviewsPerDay":            "150",
		"flashcards.dayStartHour":             "5",
		"flashcards.fsrs.desiredRetention":    "0.85",
		"flashcards.fsrs.maximumIntervalDays": "1000",
		"flashcards.fsrs.weights":             "",
		"flashcards.fsrs.learningSteps":       "",
		"flashcards.fsrs.relearningSteps":     "",
	}
	for name, value := range want {
		line := fcRowLine(t, v, name)
		if !strings.HasPrefix(line, "vault · "+name+" = ") {
			t.Errorf("row %q does not start with the vault scope and name %q", line, name)
		}
		if value != "" && !strings.HasSuffix(line, " = "+value) {
			t.Errorf("row %q does not end with the value %q", line, value)
		}
	}
	if !strings.Contains(fcRowLine(t, v, "flashcards.fsrs.learningSteps"), "2m") {
		t.Error("the learning steps row does not show 2m")
	}
	if !strings.Contains(fcRowLine(t, v, "flashcards.fsrs.relearningSteps"), "5m") {
		t.Error("the relearning steps row does not show 5m")
	}
	if len(fcFlashcardLines(v)) != len(want) {
		t.Errorf("flashcard rows = %q, want %d rows", fcFlashcardLines(v), len(want))
	}
	for _, l := range v.lines {
		low := strings.ToLower(l)
		if strings.Contains(low, "algorithm") || strings.Contains(low, "scheduler") {
			t.Errorf("row %q is an algorithm choice", l)
		}
	}
}
