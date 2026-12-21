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
)

// One line a day keeps a journal of one line per day, a note per year. This
// file reads and writes those notes and names the journal; the page is in
// views_one_line.go and the format in internal/vault.

// oneLineNow is the clock, replaced by the tests.
var oneLineNow = time.Now

const isoDate = "2006-01-02"

// oneLineJournal is what the index knows of the journal: the text of each
// year note, by path, and whether whoever keeps the vault's settings keeps
// the journal's folder too, so that it can be renamed.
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
	return termsafe.Line(a.idx.settings.OneLineName())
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
	return a.relDirFor(vault.FolderInbox, a.idx.settings.OneLinePath())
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

// writeOneLine puts one day into its year note through the same path every
// other note change takes, and says what the day holds now. before is the line
// the writer was looking at: a different one in the note is kept as well.
func (a *App) writeOneLine(iso, before, text, clock string, place *string) (string, error) {
	day, ok := vault.OneLineDay(iso)
	if !ok || a.idx == nil {
		return "", errors.New("the vault is not loaded yet")
	}
	year := day.Year()
	rel := a.oneLineYearPath(year)
	stored, body := "", ""
	edit := func(current string) (string, bool) {
		days, _ := vault.ParseOneLines(current, year)
		stored = vault.MergeOneLine(days[iso], before, text)
		body = vault.SetOneLine(current, iso, stored, clock, place)
		return body, body != current
	}
	a.oneLineWrites++
	err := a.mutateNote(rel, edit)
	if err != nil && noteMissing(err) {
		if vault.NormalizeOneLine(text) == "" {
			return "", nil
		}
		meta, createErr := a.backend.CreateNote(context.Background(), vault.FolderInbox, fmt.Sprintf("%04d", year), a.idx.settings.OneLinePath(), nil)
		if createErr != nil {
			return "", createErr
		}
		a.ignoreChange(meta.Path)
		a.addNoteToIndex(meta)
		if _, ok := oneLineYearNote(meta.Path, a.oneLineDir()); !ok {
			return "", fmt.Errorf("%s could not be created", rel)
		}
		rel = meta.Path
		err = a.mutateNote(rel, edit)
	}
	// An open note with a conflict keeps the change but could not save it.
	if buf := a.buffers[rel]; err == nil && buf != nil && buf.dirty() {
		err = a.saveBuffer(buf)
	}
	if err != nil {
		return "", err
	}
	if a.idx.oneLine == nil {
		a.idx.oneLine = &oneLineJournal{notes: map[string]oneLineNote{}}
	}
	note := a.idx.oneLine.notes[rel]
	a.idx.oneLine.notes[rel] = oneLineNote{version: note.version, body: body}
	return stored, nil
}

// flushOneLine writes whatever was typed and is not in its note yet. Nothing
// that ends or replaces the vault's session goes on when it fails.
func (a *App) flushOneLine() error {
	if a.oneLine == nil {
		return nil
	}
	return a.oneLine.save(a, true)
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
		if err := v.finish(a); err != nil {
			a.notifyError(v.failure(err))
		}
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
	a.askOneLineName(a.idx.settings.OneLineName(), "Its folder of notes is renamed too.")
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
			return errors.New("That name has nothing a folder can be called.")
		}
	}
	sub := a.idx.settings.OneLinePath()
	if parent := path.Dir(sub); parent != "." {
		next = parent + "/" + next
	}
	if next == sub {
		return nil
	}
	have := false
	for _, f := range a.idx.folders {
		if f.Folder != vault.FolderInbox {
			continue
		}
		if f.Subpath == sub {
			have = true
		} else if strings.EqualFold(f.Subpath, next) && !strings.EqualFold(next, sub) {
			return fmt.Errorf("There is already a folder called %s.", path.Base(next))
		}
	}
	// The year note may have been created since the vault was last listed.
	for rel := range a.idx.oneLine.notes {
		if _, ok := oneLineYearNote(rel, a.oneLineDir()); ok {
			have = true
		}
	}
	if have {
		if err := a.renameFolder(vault.FolderInbox, sub, next); err != nil {
			return err
		}
	}
	if a.idx.settings.OneLinePath() != next {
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
	if a.idx.oneLine != nil && !a.idx.oneLine.canRename {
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
