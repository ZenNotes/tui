package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"path"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/remote"
	"github.com/ZenNotes/tui/internal/termsafe"
	"github.com/ZenNotes/tui/internal/vault"
	"github.com/ZenNotes/tui/internal/vim"
)

// One line a day keeps a journal of one line per day, a note per year. This
// file reads and writes those notes and names the journal; the page is in
// views_one_line.go and the format in internal/vault.

// oneLineNow is the clock, replaced by the tests.
var oneLineNow = time.Now

const isoDate = "2006-01-02"

// oneLineJournal is what the index knows of the journal: the text of each
// year note, by path, and whether whoever keeps the vault's settings keeps
// the journal's folder too, so that it can be renamed. A server that could not
// be asked is asked again at the next load.
type oneLineJournal struct {
	notes      map[string]oneLineNote
	canRename  bool
	knowRename bool
}

type oneLineNote struct {
	version int64
	body    string
	err     error
}

// dropsName is true for a server known to drop the journal's folder. It may
// still hold one from another version, and that names a folder nobody uses.
func (j *oneLineJournal) dropsName() bool { return j != nil && j.knowRename && !j.canRename }

// loadOneLineJournal reads the year notes that changed since the last load.
// It runs on the index's goroutine and touches nothing but its arguments.
func loadOneLineJournal(ctx context.Context, b backend.Backend, idx *index, dir string, last *oneLineJournal) *oneLineJournal {
	j := &oneLineJournal{notes: map[string]oneLineNote{}}
	if last != nil {
		j.canRename, j.knowRename = last.canRename, last.knowRename
	}
	if !j.knowRename {
		if r, ok := b.(*backend.Remote); !ok {
			j.canRename, j.knowRename = true, true
		} else if caps, err := r.Capabilities(ctx); err == nil {
			j.canRename, j.knowRename = caps["supportsOneLineFolder"] == true, true
		}
	}
	for _, n := range idx.notes {
		if _, ok := oneLineYearNote(n.Path, dir); !ok {
			continue
		}
		if last != nil {
			if known, ok := last.notes[n.Path]; ok && known.err == nil && known.version == n.UpdatedAt {
				j.notes[n.Path] = known
				continue
			}
		}
		content, err := b.ReadNote(ctx, n.Path)
		j.notes[n.Path] = oneLineNote{version: n.UpdatedAt, body: content.Body, err: err}
	}
	return j
}

// oneLineYearNote is the year a path is the journal's note of. Letter case is
// ignored: a vault on a case-insensitive disk may list the folder either way.
func oneLineYearNote(rel, dir string) (int, bool) {
	if !strings.EqualFold(path.Dir(rel), dir) {
		return 0, false
	}
	return vault.OneLineYearOfFile(path.Base(rel))
}

func (a *App) oneLineName() string {
	if a.idx == nil {
		return vault.OneLineDefaultFolder
	}
	return termsafe.Line(a.idx.settings.OneLineName(a.idx.primary))
}

// oneLineTitle is the name inside a command's title, which is in title case
// unless the journal has a name of its own.
func (a *App) oneLineTitle() string {
	if name := a.oneLineName(); name != vault.OneLineDefaultFolder {
		return name
	}
	return "One Line a Day"
}

func (a *App) oneLineDir() string {
	return a.relDirFor(vault.FolderInbox, a.idx.settings.OneLinePath(a.idx.primary))
}

func (a *App) oneLineYearPath(year int) string {
	dir := a.oneLineDir()
	if a.idx.oneLine != nil {
		for rel := range a.idx.oneLine.notes {
			if y, ok := oneLineYearNote(rel, dir); ok && y == year {
				return rel
			}
		}
	}
	return path.Join(dir, fmt.Sprintf("%04d.md", year))
}

func (a *App) canRenameOneLine() bool {
	return a.prefs.OneLineEnabled && a.idx != nil && a.idx.oneLine != nil && a.idx.oneLine.canRename
}

func (a *App) errOneLineOff() error {
	return errors.New(a.oneLineName() + " is turned off: turn on view.one_line_enabled in Settings")
}

// adoptOneLineJournal settles the journal of a freshly loaded index. A load
// that overlapped a write may have read the note from before it, so what was
// written stays and the vault is listed again.
func (a *App) adoptOneLineJournal(m indexLoadedMsg) {
	if a.idx == nil || a.idx.oneLine == nil || m.idx.oneLine == nil || m.oneLineWrites == a.oneLineWrites {
		return
	}
	for rel, note := range a.idx.oneLine.notes {
		note.version = -1
		m.idx.oneLine.notes[rel] = note
	}
	a.refreshIndex()
}

func noteMissing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || remote.StatusOf(err) == http.StatusNotFound
}

// oneLineWrite is one day on its way into its year note, with all it needs from
// the app, so that the write itself can run off the Update loop.
type oneLineWrite struct {
	backend backend.Backend
	iso     string
	year    int
	draft   oneLineDraft
	// rel is the year note, dir its folder and sub the same as CreateNote wants it.
	rel, dir, sub string
	// buf is the note's buffer when a tab has it open, open its text and saved
	// what it was last saved as, which differ when it is dirty.
	buf         *noteBuffer
	open, saved string
	dirty       bool

	result oneLineResult
	done   chan struct{}
}

type oneLineResult struct {
	rel string
	// body is the note's text now, base the one the line went into, and stored
	// what the day holds in it.
	body, base, stored string
	meta               vault.NoteMeta
	created            vault.NoteMeta
	err                error
}

type oneLineSavedMsg struct{ write *oneLineWrite }

// newOneLineWrite readies a day's draft for writing. The line the writer was
// looking at is in it: a different one in the note is kept as well.
func (a *App) newOneLineWrite(iso string, d oneLineDraft) (*oneLineWrite, error) {
	day, ok := vault.OneLineDay(iso)
	if !ok || a.idx == nil {
		return nil, errors.New("the vault is not loaded yet")
	}
	w := &oneLineWrite{
		backend: a.backend, iso: iso, year: day.Year(), draft: d, rel: a.oneLineYearPath(day.Year()),
		dir: a.oneLineDir(), sub: a.idx.settings.OneLinePath(a.idx.primary), done: make(chan struct{}),
	}
	if buf := a.buffers[w.rel]; buf != nil {
		if buf.loading || buf.saving {
			return nil, errors.New("its note is still being loaded or saved")
		}
		// A note that undo left blank is not written that way.
		dirty := buf.dirty() && !buf.undoEmptied()
		if dirty && buf.diskChanged {
			return nil, errNoteConflict
		}
		w.buf, w.open, w.saved, w.dirty = buf, buf.ed.Text(), buf.savedText, dirty
		buf.saving = true
	}
	return w, nil
}

// into is a note's text with the line in it, and what the day then holds.
func (w *oneLineWrite) into(body string) (next, stored string) {
	days, _ := vault.ParseOneLines(body, w.year)
	stored = vault.MergeOneLine(days[w.iso], w.draft.before, w.draft.text)
	return vault.SetOneLine(body, w.iso, stored, w.draft.clock, w.draft.place), stored
}

// run writes the line. Only a note with unsaved edits in a tab is written as
// that tab has it; any other is read afresh, so that a change made elsewhere is
// no conflict.
func (w *oneLineWrite) run(ctx context.Context) (r oneLineResult) {
	r.rel = w.rel
	rewrite := func(kept string) {
		r.meta, _, r.err = backend.RewriteNote(ctx, w.backend, r.rel, func(note vault.NoteContent) (string, bool, error) {
			from := note.Body
			if r.base = from; kept != "" {
				from, r.base = kept, w.saved
			}
			r.body, r.stored = w.into(from)
			return r.body, r.body != note.Body, nil
		})
	}
	if w.dirty {
		r.base = w.saved
		r.body, r.stored = w.into(w.open)
		r.meta, r.err = writeSnapshot(ctx, w.backend, w.rel, w.saved, r.body)
	} else {
		rewrite("")
	}
	if !noteMissing(r.err) {
		return r
	}
	if vault.NormalizeOneLine(w.draft.text) == "" {
		return oneLineResult{}
	}
	r.created, r.err = w.backend.CreateNote(ctx, vault.FolderInbox, fmt.Sprintf("%04d", w.year), w.sub, nil)
	if r.err != nil {
		return r
	}
	if _, ok := oneLineYearNote(r.created.Path, w.dir); !ok {
		r.err = fmt.Errorf("%s could not be created", w.rel)
		return r
	}
	// A note deleted elsewhere and still open comes back as the tab has it.
	r.rel = r.created.Path
	if w.dirty {
		rewrite(w.open)
	} else {
		rewrite(w.saved)
	}
	return r
}

// takeOneLineWrite brings the app up to date with a finished write. After a
// failed one the open note holds what it held before.
func (a *App) takeOneLineWrite(w *oneLineWrite) {
	r := w.result
	a.oneLineWrites++
	if w.buf != nil {
		w.buf.saving = false
		w.buf.diskChanged = w.buf.diskChanged || errors.Is(r.err, errNoteConflict)
	}
	if r.created.Path != "" {
		a.ignoreChange(r.created.Path)
		a.addNoteToIndex(r.created)
	}
	if r.err != nil || r.rel == "" {
		return
	}
	buf := a.buffers[r.rel]
	// A note opened in the meantime may show the text from before.
	if buf == w.buf {
		a.ignoreChange(r.rel)
	}
	if a.idx.oneLine == nil {
		a.idx.oneLine = &oneLineJournal{notes: map[string]oneLineNote{}}
	}
	a.idx.oneLine.notes[r.rel] = oneLineNote{version: a.idx.oneLine.notes[r.rel].version, body: r.body}
	if buf == nil || buf != w.buf {
		return
	}
	next, now := r.body, buf.ed.Text()
	if now != w.open {
		// Edited while the write was out. The line joins those edits, unless
		// the note had also changed elsewhere, which is a conflict.
		if r.base != w.saved {
			buf.diskChanged = true
			return
		}
		next, _ = w.into(now)
	}
	if vim.NormalizedText(next) != now {
		cur := buf.ed.Cursor()
		buf.ed.ReplaceText(next)
		buf.ed.SetCursor(cur)
	}
	buf.savedText, buf.diskChanged, buf.loadErr = r.body, false, nil
	if r.meta.Path != "" {
		buf.meta = r.meta
	}
	if !buf.dirty() {
		buf.ed.MarkSaved()
		return
	}
	buf.saveAt = time.Now().Add(autosaveDelay)
	a.armAutosave()
}

// flushOneLine writes whatever was typed and is not in its note yet. Nothing
// that ends or replaces the vault's session goes on when it fails, so it waits
// for the write; everything else leaves it to run.
func (a *App) flushOneLine() error {
	if a.oneLine == nil {
		return nil
	}
	return a.oneLine.flush(a)
}

type oneLineSaveMsg struct {
	epoch *int
	seq   int
}

func (a *App) queueOneLineSave(seq int, delay time.Duration) {
	epoch := a.epoch
	a.queue(tea.Tick(delay, func(time.Time) tea.Msg { return oneLineSaveMsg{epoch, seq} }))
}

// openOneLine opens the journal on today, ready to write when today has no
// line yet.
func (a *App) openOneLine() {
	if !a.prefs.OneLineEnabled {
		a.notifyError(a.errOneLineOff().Error())
		return
	}
	a.showOneLine()
	a.oneLine.openToday(a)
}

func (a *App) openOneLineLookBack() {
	if !a.prefs.OneLineEnabled {
		a.notifyError(a.errOneLineOff().Error())
		return
	}
	a.showOneLine()
	a.oneLine.lookBack(a)
}

// showOneLine brings the tab up as it was left, as switching to it does. Every
// tab shows the one view, so two splits never hold two versions of a line.
func (a *App) showOneLine() {
	if a.oneLine == nil {
		a.oneLine = newOneLineView()
	}
	a.openVirtual(tabOneLine, func() view { return a.oneLine })
}

// oneLineFocused is true while keys go to the journal's page.
func (a *App) oneLineFocused() bool {
	t := a.activeTab()
	return a.oneLine != nil && a.focus == focusPane && t != nil && t.view == view(a.oneLine)
}

// leaveOneLine finishes the line when the focus has moved somewhere else.
func (a *App) leaveOneLine() {
	if v := a.oneLine; v != nil && v.field != oneLineNoField && !a.oneLineFocused() {
		v.retries = 0 // so that a line that fails is said here too
		v.finish(a)
	}
}

// closeOneLine takes the journal's tabs away when it is turned off.
func (a *App) closeOneLine() {
	if err := a.flushOneLine(); err != nil {
		a.notifyError(a.oneLine.failure(err))
	}
	if a.oneLine != nil {
		a.oneLine.field, a.oneLine.writing = oneLineNoField, false
	}
	for _, p := range a.panes.leaves() {
		for i := len(p.tabs) - 1; i >= 0; i-- {
			if p.tabs[i].path != tabOneLine {
				continue
			}
			p.tabs = append(p.tabs[:i], p.tabs[i+1:]...)
			if p.active > i || p.active >= len(p.tabs) {
				p.active = max(0, p.active-1)
			}
			a.markSessionDirty()
		}
	}
}

// --- the name ---

func (a *App) renameOneLinePrompt() {
	if err := a.oneLineRenameRefused(); err != nil {
		a.notifyError(err.Error())
		return
	}
	a.askOneLineName(a.idx.settings.OneLineName(a.idx.primary), "Its folder of notes is renamed too.")
}

// askOneLineName asks again, with the reason, when a name cannot be used.
func (a *App) askOneLineName(shown, help string) {
	a.promptFor("Rename "+a.oneLineName(), shown, help, func(a *App, name string) {
		if err := a.renameOneLine(name); err != nil {
			a.askOneLineName(name, termsafe.Line(err.Error()))
		}
	})
}

func (a *App) oneLineRenameRefused() error {
	switch {
	case !a.prefs.OneLineEnabled:
		return a.errOneLineOff()
	case a.idx == nil || a.idx.oneLine == nil:
		return errors.New("the vault is not loaded yet")
	case !a.idx.oneLine.knowRename:
		return errors.New("the server did not say whether it can keep another name for " + a.oneLineName() + "; try again in a moment")
	case !a.canRenameOneLine():
		return errors.New("this server cannot keep another name for " + a.oneLineName())
	}
	return nil
}

// renameOneLine renames the journal and its folder of year notes together.
// The folder rename carries the vault setting along; with no folder yet, only
// the setting changes. An empty name is the default one.
func (a *App) renameOneLine(name string) error {
	if err := a.oneLineRenameRefused(); err != nil {
		return err
	}
	next := vault.OneLineDefaultFolder
	if strings.TrimSpace(name) != "" {
		if next = vault.NormalizeOneLineName(name); next == "" {
			return errors.New("A folder cannot have that name.")
		}
	}
	sub := a.idx.settings.OneLinePath(a.idx.primary)
	if parent := path.Dir(sub); parent != "." {
		next = parent + "/" + next
	}
	// The folder as it is on disk, which may differ in case from the setting.
	from := ""
	for rel := range a.idx.oneLine.notes {
		if _, ok := oneLineYearNote(rel, a.oneLineDir()); ok {
			// The year note may have been created since the vault was last listed.
			parts := strings.Split(path.Dir(rel), "/")
			from = strings.Join(parts[len(parts)-strings.Count(sub, "/")-1:], "/")
		}
	}
	for _, f := range a.idx.folders {
		if f.Folder == vault.FolderInbox && strings.EqualFold(f.Subpath, sub) {
			from = f.Subpath
		}
	}
	if next == sub && (from == "" || from == next) {
		return nil
	}
	if a.idx.settings.OneLineFolderTaken(next, a.idx.primary) {
		return fmt.Errorf("%s is one of ZenNotes' own folders. Pick another name.", path.Base(next))
	}
	// A line on its way may be making the folder right now.
	if err := a.flushOneLine(); err != nil {
		return err
	}
	for _, f := range a.idx.folders {
		if f.Folder == vault.FolderInbox && strings.EqualFold(f.Subpath, next) && !strings.EqualFold(next, sub) {
			return fmt.Errorf("There is already a folder called %s.", path.Base(next))
		}
	}
	if from != "" {
		if err := a.renameFolder(vault.FolderInbox, from, next); err != nil {
			return err
		}
	}
	if a.idx.settings.OneLinePath(a.idx.primary) != next {
		if err := a.backend.UpdateVaultSettings(a.ctx, func(raw map[string]any) { vault.SetOneLineFolder(raw, next) }); err != nil {
			return errors.New("The name could not be saved.")
		}
		a.reloadVaultSettings()
	}
	a.refreshIndex()
	return nil
}

// reloadVaultSettings takes a settings change in at once, ahead of the next
// index load, so a line written in between goes to the right folder.
func (a *App) reloadVaultSettings() {
	if a.idx == nil {
		return
	}
	settings, err := a.backend.VaultSettings(a.ctx)
	if err != nil {
		return
	}
	if a.idx.oneLine.dropsName() {
		settings.OneLineFolder = ""
	}
	a.idx.settings = settings
	a.sidebar.rebuild(a)
	a.refreshViews()
}

// moveOneLineNotes follows a folder rename in the journal's own cache.
func (a *App) moveOneLineNotes(oldDir, newDir string) {
	if a.idx == nil || a.idx.oneLine == nil {
		return
	}
	for rel, note := range maps.Clone(a.idx.oneLine.notes) {
		if strings.HasPrefix(rel, oldDir+"/") {
			delete(a.idx.oneLine.notes, rel)
			a.idx.oneLine.notes[newDir+rel[len(oldDir):]] = note
		}
	}
}
