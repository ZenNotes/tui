package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/config"
	"github.com/ZenNotes/tui/internal/remote/remotetest"
	"github.com/ZenNotes/tui/internal/vault"
	"github.com/ZenNotes/tui/internal/vim"
)

const oneLineYearFile = "inbox/One line a day/2026.md"

func setOneLineClock(t *testing.T, at string) {
	t.Helper()
	now, err := time.ParseInLocation("2006-01-02 15:04", at, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	last := oneLineNow
	oneLineNow = func() time.Time { return now }
	t.Cleanup(func() { oneLineNow = last })
}

func loadOneLineIndex(t *testing.T, a *App) {
	t.Helper()
	m := a.loadIndexCmd()().(indexLoadedMsg)
	if m.err != nil {
		t.Fatal(m.err)
	}
	a.idx = m.idx
	a.sidebar.rebuild(a)
	a.refreshViews()
}

func newOneLineApp(t *testing.T, files map[string]string) (*App, string) {
	t.Helper()
	setOneLineClock(t, "2026-12-21 21:14")
	t.Setenv("ZENNOTES_CONFIG_DIR", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "inbox"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := config.SetValue("view", "one_line_enabled", true); err != nil {
		t.Fatal(err)
	}
	prefs, _, err := config.LoadPrefs()
	if err != nil {
		t.Fatal(err)
	}
	target := backend.Target{Kind: backend.KindLocal, Root: root}
	b, err := backend.New(target, backend.Options{})
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(context.Background(), Options{Backend: b, Target: target}, prefs, true)
	loadOneLineIndex(t, a)
	a.width, a.height, a.ready = 150, 44, true
	a.layout()
	return a, root
}

func readOneLine(t *testing.T, root, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// landOneLine waits for the writes that are out, as their messages would.
func landOneLine(a *App) {
	for a.oneLine != nil && a.oneLine.out != nil {
		w := a.oneLine.out
		<-w.done
		a.Update(oneLineSavedMsg{w})
	}
}

// doneOneLine presses a key that finishes the line and waits for its save.
func doneOneLine(a *App, k vim.Key) {
	a.handleKey(k)
	landOneLine(a)
}

// pauseOneLine is the pause in typing that saves the line.
func pauseOneLine(a *App) {
	a.Update(oneLineSaveMsg{epoch: a.epoch, seq: a.oneLine.saveSeq})
	landOneLine(a)
}

func oneLinePageText(a *App) string {
	rc := a.contentRect(a.activePane)
	return stripAnsi(a.oneLine.render(a, rc.w, rc.h, true))
}

func wantOneLine(t *testing.T, what, got string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(got, part) {
			t.Errorf("%s has no %q:\n%s", what, part, got)
		}
	}
}

func wantNoOneLine(t *testing.T, what, got string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(got, part) {
			t.Errorf("%s has %q:\n%s", what, part, got)
		}
	}
}

const oneLineSample = "# 2026\n\nKept.\n\n- 2026-12-10 (08:00 @ Porto) Older.\n- 2026-12-18 (07:10 @ Lisbon) Third back.\n- 2026-12-19 (21:30 @ Lisbon) Second back.\n- 2026-12-20 Filled in later.\n"

func TestOneLineWritesToday(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineSample})
	a.handleKey(vim.R(' '))
	a.handleKey(vim.R('j'))
	if !a.oneLineFocused() || a.oneLine.field != oneLineText {
		t.Fatal("the leader key did not open today's line for writing")
	}
	page := oneLinePageText(a)
	wantOneLine(t, "the open page", page, "Monday, December 21", "One line about today", "Lisbon", "Yesterday", "Saturday", "Look back")
	wantNoOneLine(t, "the open page", page, "Third back.")
	if c := a.computeCursor(); !c.visible {
		t.Error("the line has no cursor")
	}

	typeKeys(a, "A quiet day.")
	page = oneLinePageText(a)
	wantOneLine(t, "the page while typing", page, "Monday, December 21", "A quiet day.")
	wantNoOneLine(t, "the page while typing", page, "Yesterday", "Look back")
	if hint := a.hintLine(); hint != "" {
		t.Errorf("hint while typing: %q", hint)
	}

	doneOneLine(a, vim.KeyEnter)
	page = oneLinePageText(a)
	wantOneLine(t, "the finished page", page, "Today is written.", "Today       A quiet day.", "Lisbon 21:14", "Yesterday")
	want := oneLineSample + "- 2026-12-21 (21:14 @ Lisbon) A quiet day.\n"
	if got := readOneLine(t, root, oneLineYearFile); got != want {
		t.Fatalf("note:\n%s\nwant:\n%s", got, want)
	}

	// Editing later keeps the first time, and i lifts the line back up.
	setOneLineClock(t, "2026-12-21 23:50")
	a.handleKey(vim.R('i'))
	typeKeys(a, " Really.")
	a.handleKey(vim.Special("tab"))
	a.handleKey(vim.Ctrl('u'))
	doneOneLine(a, vim.KeyEsc)
	if got := readOneLine(t, root, oneLineYearFile); !strings.HasSuffix(got, "- 2026-12-21 (21:14) A quiet day. Really.\n") {
		t.Fatalf("after editing:\n%s", got)
	}

	// Clearing the text takes the day out.
	doneOneLine(a, vim.KeyEnter)
	a.handleKey(vim.Ctrl('u'))
	pauseOneLine(a)
	wantOneLine(t, "the note before finishing", readOneLine(t, root, oneLineYearFile), "2026-12-21")
	doneOneLine(a, vim.KeyEnter)
	if got := readOneLine(t, root, oneLineYearFile); got != oneLineSample {
		t.Fatalf("after clearing:\n%s", got)
	}
}

func TestOneLineCreatesTheYearNote(t *testing.T) {
	a, root := newOneLineApp(t, nil)
	a.openOneLine()
	doneOneLine(a, vim.KeyEnter)
	if _, err := os.Stat(filepath.Join(root, "inbox", "One line a day")); !os.IsNotExist(err) {
		t.Fatal("finishing an empty line made a folder")
	}
	doneOneLine(a, vim.KeyEnter)
	typeKeys(a, "First.\npasted")
	doneOneLine(a, vim.KeyEnter)
	if got, want := readOneLine(t, root, oneLineYearFile), "# 2026\n\n- 2026-12-21 (21:14) First. pasted\n"; got != want {
		t.Fatalf("note %q, want %q", got, want)
	}
}

// The main notes area can be the vault itself, or a folder of another name.
func TestOneLineFollowsTheNotesArea(t *testing.T) {
	for name, c := range map[string]struct{ settings, file string }{
		"root":     {`{"primaryNotesLocation":"root"}`, "One line a day/2026.md"},
		"remapped": {`{"systemFolderPaths":{"inbox":"01 - Entry"}}`, "01 - Entry/One line a day/2026.md"},
		"renamed":  {`{"oneLine":{"folder":"Diaries/Small things"}}`, "inbox/Diaries/Small things/2026.md"},
	} {
		t.Run(name, func(t *testing.T) {
			a, root := newOneLineApp(t, map[string]string{".zennotes/vault.json": c.settings})
			a.openOneLine()
			typeKeys(a, "Here.")
			doneOneLine(a, vim.KeyEnter)
			wantOneLine(t, "the note", readOneLine(t, root, c.file), "- 2026-12-21 (21:14) Here.")
			loadOneLineIndex(t, a)
			wantOneLine(t, "the page after a reload", oneLinePageText(a), "Today is written.", "Here.")
		})
	}
}

func TestOneLineOtherDays(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{oneLineYearFile: "- 2026-12-19 (21:30 @ Lisbon) Kept.\n"})
	a.openOneLine()
	doneOneLine(a, vim.KeyEsc)
	a.handleKey(vim.R('l'))
	if a.oneLine.day != "2026-12-21" {
		t.Fatalf("went past today, to %s", a.oneLine.day)
	}
	a.handleKey(vim.R('h'))
	wantOneLine(t, "yesterday's page", oneLinePageText(a), "Sunday, December 20", "One line about this day", "Add a place")
	doneOneLine(a, vim.KeyEnter)
	typeKeys(a, "Late.")
	doneOneLine(a, vim.KeyEnter)
	wantOneLine(t, "the finished day", oneLinePageText(a), "This day is written.", "Yesterday   Late.")
	wantOneLine(t, "the note", readOneLine(t, root, oneLineYearFile), "- 2026-12-20 Late.\n")
	a.handleKey(vim.R('t'))
	if a.oneLine.day != "2026-12-21" {
		t.Fatalf("t went to %s", a.oneLine.day)
	}
}

func TestOneLineAutosavesAndMergesWithOtherWriters(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineSample})
	a.openOneLine()
	typeKeys(a, "Mine ")
	seq := a.oneLine.saveSeq
	a.handleKey(vim.R('x'))
	a.Update(oneLineSaveMsg{epoch: a.epoch, seq: seq})
	wantNoOneLine(t, "the note after an outdated timer", readOneLine(t, root, oneLineYearFile), "Mine")
	pauseOneLine(a)
	body := readOneLine(t, root, oneLineYearFile)
	wantOneLine(t, "the note after a pause", body, "- 2026-12-21 (21:14 @ Lisbon) Mine x\n")

	// Another device changes the same day and another one meanwhile.
	body = strings.Replace(body, "Mine x", "Theirs.", 1)
	body = strings.Replace(body, "Older.", "Older, changed.", 1)
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(oneLineYearFile)), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	typeKeys(a, "yz")
	doneOneLine(a, vim.KeyEnter)
	wantOneLine(t, "the merged note", readOneLine(t, root, oneLineYearFile), "Older, changed.", "- 2026-12-21 (21:14 @ Lisbon) Theirs. Mine xyz\n")
}

func TestOneLineWritesThroughTheOpenNote(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineSample})
	a.openNote(oneLineYearFile, true)
	buf := a.activeBuffer()
	buf.ed.ReplaceText(strings.Replace(oneLineSample, "Kept.", "Unsaved words.", 1))
	a.openOneLine()
	typeKeys(a, "Both.")
	doneOneLine(a, vim.KeyEnter)
	for what, got := range map[string]string{"the note": readOneLine(t, root, oneLineYearFile), "the open text": buf.ed.Text()} {
		wantOneLine(t, what, got, "Unsaved words.", ") Both.")
	}
	// What is typed in the note shows on the page before it is saved.
	buf.ed.ReplaceText(strings.Replace(buf.ed.Text(), "Both.", "Edited there.", 1))
	wantOneLine(t, "the page", oneLinePageText(a), "Edited there.")
}

func TestOneLineIsSavedOnTheWayOut(t *testing.T) {
	ways := map[string]func(a *App){
		"another tab":  func(a *App) { a.selectTab(1); a.leaveOneLine() },
		"close":        func(a *App) { a.closeTab(a.activePane, a.activePane.active) },
		"quit":         func(a *App) { a.quit() },
		"exit":         func(a *App) { _ = a.shutdown() },
		"sidebar":      func(a *App) { a.focus = focusSidebar; a.afterKey() },
		"turned off":   func(a *App) { p := a.prefs.Prefs; p.OneLineEnabled = false; a.applyPreferences(p) },
		"suspend":      func(a *App) { a.suspend() },
		"ctrl+c":       func(a *App) { a.handleKey(vim.Ctrl('c')) },
		"another view": func(a *App) { a.openTasks(); a.leaveOneLine() },
	}
	for name, leave := range ways {
		t.Run(name, func(t *testing.T) {
			a, root := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineSample})
			a.openHome()
			a.openOneLine()
			typeKeys(a, "On the way out.")
			leave(a)
			if waits := map[string]bool{"close": true, "quit": true, "exit": true, "turned off": true, "suspend": true}; !waits[name] {
				landOneLine(a)
			}
			wantOneLine(t, "the note", readOneLine(t, root, oneLineYearFile), "- 2026-12-21 (21:14 @ Lisbon) On the way out.\n")
		})
	}
}

func TestOneLineKeepsWhatCannotBeWritten(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineSample})
	file := filepath.Join(root, filepath.FromSlash(oneLineYearFile))
	a.openHome()
	a.openOneLine()
	typeKeys(a, "Precious.")
	// A folder in the note's place fails every read and write.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0o755); err != nil {
		t.Fatal(err)
	}
	doneOneLine(a, vim.KeyEnter)
	if a.oneLine.field != oneLineText {
		t.Error("Enter left the field with an unsaved line")
	}
	wantOneLine(t, "the page", oneLinePageText(a), "Precious.", "This line isn't saved yet: ")
	a.quit()
	if a.quitting {
		t.Fatal("quit with an unsaved line")
	}
	a.closeTab(a.activePane, a.activePane.active)
	if a.activeTab() == nil || a.activeTab().path != tabOneLine {
		t.Fatal("closed the tab with an unsaved line")
	}
	doneOneLine(a, vim.KeyEsc)
	page := oneLinePageText(a)
	wantOneLine(t, "the page after Esc", page, "Precious.", "This line isn't saved yet: ")
	wantNoOneLine(t, "the page after Esc", page, "Today is written.")

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(oneLineSample), 0o644); err != nil {
		t.Fatal(err)
	}
	pauseOneLine(a)
	wantOneLine(t, "the note after a retry", readOneLine(t, root, oneLineYearFile), "Precious.")
	wantNoOneLine(t, "the page after a retry", oneLinePageText(a), "isn't saved")
}

func TestOneLineVimOff(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineSample})
	a.prefs.VimMode = false
	a.openOneLine()
	typeKeys(a, "h j b t")
	doneOneLine(a, vim.KeyEnter)
	wantOneLine(t, "the note", readOneLine(t, root, oneLineYearFile), "h j b t")
	typeKeys(a, "hbtia")
	if v := a.oneLine; v.day != "2026-12-21" || v.at != "" || v.field != oneLineNoField {
		t.Fatalf("a letter did something: day %s, at %q, field %d", v.day, v.at, v.field)
	}
	a.handleKey(vim.Special("left"))
	if a.oneLine.day != "2026-12-20" {
		t.Fatalf("left went to %s", a.oneLine.day)
	}
	a.handleKey(vim.Special("home"))
	a.handleKey(vim.Special("f2"))
	a.handleKey(vim.R('b'))
	if a.oneLine.at != "2026-12-21" {
		t.Fatalf("F2 b looks back at %q", a.oneLine.at)
	}
	typeKeys(a, "jHtb")
	if a.oneLine.at != "2026-12-21" {
		t.Fatalf("a letter moved to %q", a.oneLine.at)
	}
	a.handleKey(vim.Special("down"))
	if a.oneLine.at != "2026-12-20" {
		t.Fatalf("down went to %q", a.oneLine.at)
	}
}

func lookBackApp(t *testing.T) (*App, string) {
	return newOneLineApp(t, map[string]string{
		"inbox/One line a day/2024.md": "- 2024-05-02 May.\n- 2024-11-30 Late in the year.\n- 2024-12-25 Christmas.\n",
		"inbox/One line a day/2025.md": "- 2025-12-15 Close to the date.\n",
		oneLineYearFile:                "- 2026-11-03 November.\n- 2026-12-10 Tenth.\n- 2026-12-20 Yesterday.\n",
	})
}

func TestOneLineLookBack(t *testing.T) {
	a, root := lookBackApp(t)
	a.openOneLine()
	doneOneLine(a, vim.KeyEsc)
	a.handleKey(vim.R('b'))
	steps := []struct {
		key  vim.Key
		want string
	}{
		{vim.R('j'), "2026-12-10"}, {vim.R('h'), "2026-11-03"}, {vim.R('l'), "2026-12-20"},
		{vim.R('H'), "2025-12-15"}, {vim.Special("pgdn"), "2024-12-25"}, {vim.R('h'), "2024-11-30"},
		{vim.R('j'), "2024-05-02"}, {vim.R('j'), "2024-05-02"}, {vim.R('k'), "2024-11-30"}, {vim.R('L'), "2025-12-15"},
		{vim.Special("pgup"), "2026-12-20"},
	}
	for i, s := range steps {
		a.handleKey(s.key)
		if a.oneLine.at != s.want {
			t.Fatalf("step %d went to %s, want %s", i, a.oneLine.at, s.want)
		}
	}
	page := oneLinePageText(a)
	wantOneLine(t, "looking back", page, "Sunday, December 20, 2026", "Dec 20   Yesterday.", "Christmas.", "2025  ", "Jan", "┃")

	a.handleKey(vim.R('H'))
	doneOneLine(a, vim.KeyEnter)
	typeKeys(a, " Edited.")
	doneOneLine(a, vim.KeyEnter)
	if a.oneLine.at != "2025-12-15" {
		t.Fatalf("finishing went to %q", a.oneLine.at)
	}
	wantOneLine(t, "the 2025 note", readOneLine(t, root, "inbox/One line a day/2025.md"), "- 2025-12-15 Close to the date. Edited.")
	doneOneLine(a, vim.KeyEsc)
	if a.oneLine.at != "" || a.oneLine.day != "2026-12-21" {
		t.Fatal("Esc did not go back to today")
	}
}

func TestOneLineLookBackMouse(t *testing.T) {
	a, _ := lookBackApp(t)
	a.openOneLineLookBack()
	if a.oneLine.at != "2026-12-20" {
		t.Fatalf("looks back at %q", a.oneLine.at)
	}
	rc := a.contentRect(a.activePane)
	at := func(text string, dx int) tea.MouseMsg {
		t.Helper()
		lines := strings.Split(oneLinePageText(a), "\n")
		// From the bottom: the timeline's year rows, not the list's headings.
		for y := len(lines) - 1; y >= 0; y-- {
			line := lines[y]
			if i := strings.Index(line, text); i >= 0 {
				return tea.MouseMsg{X: rc.x + cellWidth(line[:i]) + dx, Y: rc.y + y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}
			}
		}
		t.Fatalf("no %q on the page", text)
		return tea.MouseMsg{}
	}
	wheel := tea.MouseMsg{X: rc.x + 5, Y: rc.y + 5, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown}
	a.Update(wheel)
	if a.oneLine.at != "2025-12-15" {
		t.Fatalf("the wheel went to %s", a.oneLine.at)
	}
	// The 2024 row, a third of the way in: May is nearest.
	a.Update(at("2024  ", 6+20))
	if a.oneLine.at != "2024-05-02" {
		t.Fatalf("clicking the year row went to %s", a.oneLine.at)
	}
	a.Update(at("May.", 1))
	if a.oneLine.day != "2024-05-02" || a.oneLine.field != oneLineText {
		t.Fatalf("clicking a line opened %s", a.oneLine.day)
	}
}

func TestOneLineRename(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineSample, "inbox/Taken/a.md": "x\n"})
	a.openOneLine()
	typeKeys(a, "Before.")
	if err := a.renameOneLine("taken"); err == nil || !strings.Contains(err.Error(), "already a folder") {
		t.Fatalf("renaming onto another folder: %v", err)
	}
	if err := a.renameOneLine("Small things"); err != nil {
		t.Fatal(err)
	}
	moved := "inbox/Small things/2026.md"
	wantOneLine(t, "the moved note", readOneLine(t, root, moved), "Before.")
	wantOneLine(t, "vault.json", readOneLine(t, root, ".zennotes/vault.json"), `"folder": "Small things"`)
	// Before the vault is listed again, a line already goes to the new folder.
	typeKeys(a, " After.")
	doneOneLine(a, vim.KeyEnter)
	wantOneLine(t, "the moved note", readOneLine(t, root, moved), "Before. After.")
	if _, err := os.Stat(filepath.Join(root, "inbox", "One line a day")); !os.IsNotExist(err) {
		t.Fatal("the old folder is back")
	}
	if got := a.tabTitle(a.activeTab()); got != "Small things" {
		t.Errorf("tab title %q", got)
	}
	a.openCommandPalette()
	labels := []string{}
	for _, it := range a.overlay.(*palette).items {
		labels = append(labels, it.label)
	}
	wantOneLine(t, "the palette", strings.Join(labels, "\n"), "Open Small things", "Rename Small things…")
	a.overlay = nil
	loadOneLineIndex(t, a)
	if err := a.renameOneLine(""); err != nil {
		t.Fatal(err)
	}
	wantOneLine(t, "the note with its default name back", readOneLine(t, root, oneLineYearFile), "Before. After.")
	wantNoOneLine(t, "vault.json", readOneLine(t, root, ".zennotes/vault.json"), "oneLine")
}

func TestOneLineOff(t *testing.T) {
	a, _ := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineSample})
	shown := func() (sidebar, home, leader, command bool) {
		for _, r := range a.sidebar.buildRows(a) {
			sidebar = sidebar || r.kind == "one-line"
		}
		h := &homeView{}
		h.refresh(a)
		for _, it := range h.items {
			home = home || it.kind == "one-line"
		}
		for _, n := range a.leaderTree().children {
			leader = leader || n.key == "j"
		}
		for _, n := range a.exCommandNames() {
			command = command || strings.HasPrefix(n, "oneline")
		}
		return
	}
	if s, h, l, c := shown(); !s || !h || !l || !c {
		t.Fatalf("on: sidebar %v, home %v, leader %v, command %v", s, h, l, c)
	}
	a.openOneLine()
	p := a.prefs.Prefs
	p.OneLineEnabled = false
	a.applyPreferences(p)
	if s, h, l, c := shown(); s || h || l || c {
		t.Fatalf("off: sidebar %v, home %v, leader %v, command %v", s, h, l, c)
	}
	if a.activePane.findTab(tabOneLine) >= 0 {
		t.Error("the tab stayed open")
	}
	a.runCommandLine("oneline")
	if !a.messageErr || !strings.Contains(a.message, "turned off") {
		t.Errorf(":oneline said %q", a.message)
	}
	if config.DefaultPrefs().OneLineEnabled {
		t.Error("on by default")
	}
}

func TestOneLineFollowsMidnight(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineSample})
	a.openOneLine()
	setOneLineClock(t, "2026-12-22 00:01")
	a.oneLine.followToday()
	if a.oneLine.day != "2026-12-22" {
		t.Fatalf("stayed on %s", a.oneLine.day)
	}
	typeKeys(a, "Up late")
	pauseOneLine(a)
	setOneLineClock(t, "2026-12-23 00:01")
	a.oneLine.followToday()
	if a.oneLine.day != "2026-12-22" {
		t.Fatal("left a line being typed")
	}
	typeKeys(a, " again.")
	doneOneLine(a, vim.KeyEnter)
	wantOneLine(t, "the note", readOneLine(t, root, oneLineYearFile), "- 2026-12-22 (00:01 @ Lisbon) Up late again.\n")
}

// A server that does not say it keeps the journal's folder gets no rename, and
// the journal is under its default name.
func TestOneLineOnAServer(t *testing.T) {
	server := remotetest.New(t, true, map[string]string{conditionalNote: "# Alpha\n", oneLineYearFile: "- 2026-12-20 Yesterday.\n"})
	setOneLineClock(t, "2026-12-21 21:14")
	a := newConditionalApp(t, server)
	a.prefs.OneLineEnabled = true
	loadOneLineIndex(t, a)
	if a.canRenameOneLine() || a.renameOneLine("Other") == nil {
		t.Error("offers a rename the server would drop")
	}
	a.openOneLine()
	typeKeys(a, "From afar.")
	doneOneLine(a, vim.KeyEnter)
	if body, _ := server.Body(oneLineYearFile); body != "- 2026-12-20 Yesterday.\n- 2026-12-21 (21:14) From afar.\n" {
		t.Fatalf("on the server: %q", body)
	}
}

func TestOneLineTimeFormatAndLongPlace(t *testing.T) {
	a, _ := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineSample})
	a.prefs.TimeFormat = "12h"
	if got := a.stampLabel(vault.OneLineStamp{Time: "21:14", Place: "A town with a very long name"}); !strings.HasSuffix(got, "… 9:14 PM") || cellWidth(got) > 24 {
		t.Errorf("stamp %q", got)
	}
	a.openOneLine()
	wantOneLine(t, "the page", oneLinePageText(a), "Lisbon 9:30 PM")
}
