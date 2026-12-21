package tui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/remote/remotetest"
	"github.com/ZenNotes/tui/internal/vim"
)

const oneLineYesterday = "# 2026\n\n- 2026-12-20 Yesterday.\n"

func newOneLineServerApp(t *testing.T, note string) (*App, *remotetest.Server) {
	t.Helper()
	server := remotetest.New(t, true, map[string]string{conditionalNote: "# Alpha\n", oneLineYearFile: note})
	setOneLineClock(t, "2026-12-21 21:14")
	return showOneLineServer(t, server), server
}

func showOneLineServer(t *testing.T, server *remotetest.Server) *App {
	t.Helper()
	a := newConditionalApp(t, server)
	a.prefs.OneLineEnabled = true
	loadOneLineIndex(t, a)
	a.width, a.height, a.ready = 150, 44, true
	a.layout()
	return a
}

func openOneLineNote(t *testing.T, a *App) *noteBuffer {
	t.Helper()
	a.openNote(oneLineYearFile, true)
	buf := a.activeBuffer()
	if buf.loading {
		a.applyBufferRead(a.readBufferCmd(buf)().(bufferReadMsg))
	}
	return buf
}

func serverOneLine(t *testing.T, server *remotetest.Server) string {
	t.Helper()
	body, ok := server.Body(oneLineYearFile)
	if !ok {
		t.Fatal("the server has no year note")
	}
	return body
}

// within fails instead of hanging when the app waits for a server.
func within(t *testing.T, what string, run func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); run() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s waited for the server", what)
	}
}

func TestOneLineFailedSaveLeavesTheOpenNoteAlone(t *testing.T) {
	a, server := newOneLineServerApp(t, oneLineYesterday)
	buf := openOneLineNote(t, a)
	edited := strings.Replace(oneLineYesterday, "# 2026\n", "# 2026\n\nMy edit.\n", 1)
	buf.ed.ReplaceText(edited)
	server.Answer = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/notes/write" {
			return false
		}
		http.Error(w, "disk full", http.StatusInternalServerError)
		return true
	}
	a.openOneLine()
	typeKeys(a, "Once.")
	for range 3 {
		pauseOneLine(a)
		if got := buf.ed.Text(); got != edited {
			t.Fatalf("the open note after a failed save:\n%s", got)
		}
	}
	doneOneLine(a, vim.KeyEnter)
	wantOneLine(t, "the page", oneLinePageText(a), "Once.", "This line isn't saved yet: ")

	server.Answer = nil
	doneOneLine(a, vim.KeyEnter)
	want := edited + "- 2026-12-21 (21:14) Once.\n"
	if got := serverOneLine(t, server); got != want {
		t.Errorf("on the server:\n%s", got)
	}
	if got := buf.ed.Text(); got != want || buf.dirty() || buf.saving {
		t.Errorf("the open note:\n%s\ndirty %v, saving %v", got, buf.dirty(), buf.saving)
	}
}

func TestOneLineIntoAnOpenNoteChangedElsewhere(t *testing.T) {
	a, server := newOneLineServerApp(t, oneLineYesterday)
	buf := openOneLineNote(t, a)
	theirs := strings.Replace(oneLineYesterday, "Yesterday.", "Yesterday, changed.", 1)
	server.Set(oneLineYearFile, theirs)
	a.openOneLine()
	typeKeys(a, "Mine.")
	doneOneLine(a, vim.KeyEnter)
	want := theirs + "- 2026-12-21 (21:14) Mine.\n"
	if got := serverOneLine(t, server); got != want {
		t.Errorf("on the server:\n%s", got)
	}
	if got := buf.ed.Text(); got != want || buf.dirty() || buf.diskChanged {
		t.Errorf("the open note:\n%s\ndirty %v, conflict %v", got, buf.dirty(), buf.diskChanged)
	}

	// With unsaved edits of its own it is a conflict, and nothing is lost.
	mine := want + "\nMy edit.\n"
	buf.ed.ReplaceText(mine)
	server.Set(oneLineYearFile, theirs)
	doneOneLine(a, vim.KeyEnter)
	typeKeys(a, " More.")
	doneOneLine(a, vim.KeyEnter)
	if got := buf.ed.Text(); got != mine || !buf.diskChanged {
		t.Errorf("the open note with a conflict %v:\n%s", buf.diskChanged, got)
	}
	if got := serverOneLine(t, server); got != theirs {
		t.Errorf("a conflict wrote over:\n%s", got)
	}
	wantOneLine(t, "the page", oneLinePageText(a), "Mine. More.", "isn't saved yet: external edits")
}

func TestOneLineWritesADeletedOpenNoteAgain(t *testing.T) {
	for name, seen := range map[string]bool{"before it is noticed": false, "after": true} {
		t.Run(name, func(t *testing.T) {
			a, root := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineYesterday})
			buf := openOneLineNote(t, a)
			if err := os.Remove(filepath.Join(root, filepath.FromSlash(oneLineYearFile))); err != nil {
				t.Fatal(err)
			}
			if seen {
				a.reloadBuffer(buf)
			}
			a.openOneLine()
			typeKeys(a, "Still here.")
			doneOneLine(a, vim.KeyEnter)
			want := oneLineYesterday + "- 2026-12-21 (21:14) Still here.\n"
			if got := readOneLine(t, root, oneLineYearFile); got != want {
				t.Errorf("the note:\n%s", got)
			}
			if got := buf.ed.Text(); got != want || buf.dirty() || buf.loadErr != nil {
				t.Errorf("the open note (%v):\n%s", buf.loadErr, got)
			}
		})
	}
}

// A server that does not answer holds up neither the keys nor what is typed,
// which joins what the save turns out to have stored.
func TestOneLineTypingWhileASaveIsOut(t *testing.T) {
	a, server := newOneLineServerApp(t, oneLineYesterday)
	server.Set(oneLineYearFile, oneLineYesterday+"- 2026-12-21 (09:00) Theirs.\n")
	gate, release := asyncTestGate(t)
	server.BeforeWrite = func(string) { <-gate }
	a.openOneLine()
	typeKeys(a, "Mine")
	within(t, "the autosave", func() { a.Update(oneLineSaveMsg{epoch: a.epoch, seq: a.oneLine.saveSeq}) })
	typeKeys(a, " and more")
	within(t, "the second autosave", func() { a.Update(oneLineSaveMsg{epoch: a.epoch, seq: a.oneLine.saveSeq}) })
	typeKeys(a, ".")
	release()
	landOneLine(a)
	if got := a.oneLine.line; got.String() != "Theirs. Mine and more." || got.cursor != len(got.runes) {
		t.Fatalf("the field holds %q with the cursor at %d", got.String(), got.cursor)
	}
	doneOneLine(a, vim.KeyEnter)
	want := oneLineYesterday + "- 2026-12-21 (09:00) Theirs. Mine and more.\n"
	if got := serverOneLine(t, server); got != want {
		t.Fatalf("on the server:\n%s", got)
	}
	if writes := server.Writes(); len(writes) != 2 {
		t.Errorf("writes: %+v", writes)
	}
}

func TestOneLineFinishedWhileTheServerIsSlow(t *testing.T) {
	a, server := newOneLineServerApp(t, oneLineYesterday)
	gate, release := asyncTestGate(t)
	server.BeforeWrite = func(string) { <-gate }
	a.openOneLine()
	typeKeys(a, "Slow.")
	within(t, "Enter", func() { a.handleKey(vim.KeyEnter) })
	wantNoOneLine(t, "the page before the answer", oneLinePageText(a), "Today is written.")
	release()
	landOneLine(a)
	wantOneLine(t, "the page after it", oneLinePageText(a), "Today is written.", "Slow.")
}

// Quitting waits for the write that is out, then writes what came after it.
func TestOneLineQuitWhileASaveIsOut(t *testing.T) {
	a, server := newOneLineServerApp(t, oneLineYesterday)
	gate, release := asyncTestGate(t)
	server.BeforeWrite = func(string) { <-gate }
	a.openOneLine()
	typeKeys(a, "Last")
	within(t, "the autosave", func() { a.Update(oneLineSaveMsg{epoch: a.epoch, seq: a.oneLine.saveSeq}) })
	typeKeys(a, " words.")
	time.AfterFunc(20*time.Millisecond, release)
	within(t, "quitting", a.quit)
	if !a.quitting {
		t.Fatalf("did not quit: %s", a.message)
	}
	if got := serverOneLine(t, server); got != oneLineYesterday+"- 2026-12-21 (21:14) Last words.\n" {
		t.Fatalf("on the server:\n%s", got)
	}
}

// What is typed into the year note itself while a line is on its way there
// stays, with the line in it.
func TestOneLineOpenNoteEditedWhileASaveIsOut(t *testing.T) {
	a, server := newOneLineServerApp(t, oneLineYesterday)
	buf := openOneLineNote(t, a)
	gate, release := asyncTestGate(t)
	server.BeforeWrite = func(string) { <-gate }
	a.openOneLine()
	typeKeys(a, "A line.")
	within(t, "Enter", func() { a.handleKey(vim.KeyEnter) })
	buf.ed.ReplaceText(oneLineYesterday + "\nMy edit.\n")
	release()
	landOneLine(a)
	line := "- 2026-12-21 (21:14) A line.\n"
	if got, want := buf.ed.Text(), oneLineYesterday+line+"\nMy edit.\n"; got != want || !buf.dirty() || buf.diskChanged {
		t.Errorf("the open note (conflict %v):\n%s", buf.diskChanged, got)
	}
	if err := a.saveBuffer(buf); err != nil {
		t.Fatal(err)
	}
	wantOneLine(t, "the server's note", serverOneLine(t, server), line, "My edit.")
}

func TestOneLineRenameToAFolderOfZenNotes(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{".zennotes/vault.json": `{"primaryNotesLocation":"root","systemFolderPaths":{"quick":"Fast"}}`})
	for _, name := range []string{"Trash", "archive", "fast", "assets", "Attachements"} {
		if err := a.renameOneLine(name); err == nil || err.Error() != name+" is one of ZenNotes' own folders. Pick another name." {
			t.Errorf("%s: %v", name, err)
		}
	}
	wantNoOneLine(t, "vault.json", readOneLine(t, root, ".zennotes/vault.json"), "oneLine")
	if err := a.renameOneLine("Quick"); err != nil {
		t.Errorf("a name no folder has any more: %v", err)
	}

	// Inside a folder of their own the notes take nobody's place.
	a, _ = newOneLineApp(t, nil)
	if err := a.renameOneLine("Trash"); err != nil {
		t.Errorf("inbox/Trash: %v", err)
	}
}

// Midnight on this day does not exist in Santiago.
func TestOneLineStepsOverAMissingMidnight(t *testing.T) {
	santiago, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skip(err)
	}
	local := time.Local
	time.Local = santiago
	t.Cleanup(func() { time.Local = local })
	if got := shiftIso("2026-09-07", -1); got != "2026-09-06" {
		t.Errorf("the day before is %s", got)
	}
	if got := shiftIso("2026-09-05", 1); got != "2026-09-06" {
		t.Errorf("the day after is %s", got)
	}
}

// A server that could not say what it supports has not said that the journal's
// name means nothing.
func TestOneLineKeepsItsFolderWhenTheServerCannotBeAsked(t *testing.T) {
	server := remotetest.New(t, true, map[string]string{conditionalNote: "# Alpha\n", "inbox/Diary/2026.md": oneLineYesterday})
	setOneLineClock(t, "2026-12-21 21:14")
	answers := http.StatusInternalServerError
	server.Answer = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/capabilities":
			w.WriteHeader(answers)
			_, _ = w.Write([]byte(`{"supportsOneLineFolder":true}`))
		case "/api/vault/settings":
			_, _ = w.Write([]byte(`{"primaryNotesLocation":"inbox","oneLine":{"folder":"Diary"}}`))
		default:
			return false
		}
		return true
	}
	a := showOneLineServer(t, server)
	a.reloadVaultSettings()
	if a.canRenameOneLine() {
		t.Error("offers a rename the server may drop")
	}
	if err := a.renameOneLine("Other"); err == nil || !strings.Contains(err.Error(), "try again") {
		t.Errorf("rename: %v", err)
	}
	a.openOneLine()
	wantOneLine(t, "the page", oneLinePageText(a), "Yesterday.")
	typeKeys(a, "Here.")
	doneOneLine(a, vim.KeyEnter)
	if got, _ := server.Body("inbox/Diary/2026.md"); got != oneLineYesterday+"- 2026-12-21 (21:14) Here.\n" {
		t.Errorf("the note:\n%s", got)
	}
	answers = http.StatusOK
	loadOneLineIndex(t, a)
	if !a.canRenameOneLine() {
		t.Error("did not ask again")
	}
}

// A line written in a time zone ahead is dated after today.
func TestOneLineOpensALineFromTomorrow(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{oneLineYearFile: oneLineYesterday + "- 2026-12-22 From afar.\n"})
	a.openOneLineLookBack()
	a.handleKey(vim.R('k'))
	if a.oneLine.at != "2026-12-22" {
		t.Fatalf("looks back at %s", a.oneLine.at)
	}
	doneOneLine(a, vim.KeyEnter)
	if a.oneLine.day != "2026-12-22" || a.oneLine.field != oneLineText {
		t.Fatalf("Enter opened %s", a.oneLine.day)
	}
	typeKeys(a, " Edited.")
	doneOneLine(a, vim.KeyEnter)
	wantOneLine(t, "the note", readOneLine(t, root, oneLineYearFile), "- 2026-12-22 From afar. Edited.\n")
	doneOneLine(a, vim.KeyEsc)
	a.handleKey(vim.R('l'))
	wantOneLine(t, "tomorrow's page", oneLinePageText(a), "Dec 22      From afar. Edited.")
	a.handleKey(vim.R('l'))
	if a.oneLine.day != "2026-12-22" {
		t.Fatalf("went on to %s, which has no line", a.oneLine.day)
	}
}

// Undo can leave the open note blank. That is not saved with a line in it: the
// note on disk keeps the rest of the year.
func TestOneLineIntoAnOpenNoteThatUndoEmptied(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{oneLineYearFile: ""})
	buf := openOneLineNote(t, a)
	buf.ed.ReplaceText(oneLineYesterday)
	if err := a.saveBuffer(buf); err != nil {
		t.Fatal(err)
	}
	a.handleKey(vim.R('u'))
	if !buf.undoEmptied() {
		t.Fatalf("undo gave %q", buf.ed.Text())
	}
	a.openOneLine()
	typeKeys(a, "More.")
	doneOneLine(a, vim.KeyEnter)
	want := oneLineYesterday + "- 2026-12-21 (21:14) More.\n"
	if got := readOneLine(t, root, oneLineYearFile); got != want {
		t.Errorf("the note:\n%s", got)
	}
	if got := buf.ed.Text(); got != want {
		t.Errorf("the open note:\n%s", got)
	}
}

// Look back was opened before the line it starts from was saved.
func TestOneLineLookBackWhileASaveIsOut(t *testing.T) {
	a, server := newOneLineServerApp(t, oneLineYesterday)
	gate, release := asyncTestGate(t)
	server.BeforeWrite = func(string) { <-gate }
	a.openOneLine()
	typeKeys(a, "Just now.")
	within(t, "looking back", func() { a.oneLine.lookBack(a) })
	if a.oneLine.at != "2026-12-20" {
		t.Fatalf("before the save Look back is at %q", a.oneLine.at)
	}
	release()
	landOneLine(a)
	if a.oneLine.at != "2026-12-21" {
		t.Errorf("after the save Look back is at %q", a.oneLine.at)
	}
}

// A line taken out and typed again before the answer is a new line.
func TestOneLineTakenOutAndTypedAgain(t *testing.T) {
	a, server := newOneLineServerApp(t, oneLineYesterday+"- 2026-12-21 (09:00) Old.\n")
	a.openOneLine()
	a.oneLine.edit(a, "2026-12-21")
	a.oneLine.line = newTextInput("")
	a.oneLine.typed(a)
	gate, release := asyncTestGate(t)
	server.BeforeWrite = func(string) { <-gate }
	within(t, "Enter", func() { a.handleKey(vim.KeyEnter) })
	typeKeys(a, "New.")
	release()
	landOneLine(a)
	doneOneLine(a, vim.KeyEnter)
	if got, want := serverOneLine(t, server), oneLineYesterday+"- 2026-12-21 (21:14) New.\n"; got != want {
		t.Errorf("on the server:\n%s", got)
	}
}

// The folder on disk is spelled another way than the setting says.
func TestOneLineRenameFindsTheFolderWithoutCase(t *testing.T) {
	a, root := newOneLineApp(t, map[string]string{"inbox/one LINE a day/2026.md": oneLineSample})
	if err := a.renameOneLine("Small things"); err != nil {
		t.Fatal(err)
	}
	wantOneLine(t, "the moved note", readOneLine(t, root, "inbox/Small things/2026.md"), "- 2026-")
	if _, err := os.Stat(filepath.Join(root, "inbox", "one LINE a day")); !os.IsNotExist(err) {
		t.Error("the old folder is still there")
	}
}
