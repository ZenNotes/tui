package tui

import (
	"context"
	tea "github.com/charmbracelet/bubbletea"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/ZenNotes/tui/internal/periodic"
	"github.com/ZenNotes/tui/internal/search"
	"github.com/ZenNotes/tui/internal/templates"
	"github.com/ZenNotes/tui/internal/vault"
)

// index is the vault as the UI knows it: every note's metadata, the folder
// tree, tags, tasks and settings. It is rebuilt on file changes.
type index struct {
	notes    []vault.NoteMeta
	byPath   map[string]vault.NoteMeta
	folders  []vault.FolderEntry
	tags     []tagCount
	tasks    []vault.Task
	settings vault.VaultSettings
	primary  vault.PrimaryNotesLocation
	search   []search.Entry
	loadedAt time.Time
	tasksAt  time.Time
	// oneLine is nil while One line a day is off.
	oneLine *oneLineJournal
}

type tagCount struct {
	tag   string
	count int
}

type indexLoadedMsg struct {
	epoch *int
	idx   *index
	err   error
	// oneLineWrites is App.oneLineWrites when the load began.
	oneLineWrites int
}

type tasksLoadedMsg struct {
	epoch *int
	tasks []vault.Task
	err   error
}

func (a *App) loadIndexCmd() tea.Cmd {
	b, epoch := a.backend, a.epoch
	oneLine, oneLineWrites := a.prefs.OneLineEnabled, a.oneLineWrites
	var lastJournal *oneLineJournal
	if a.idx != nil && a.idx.oneLine != nil {
		last := *a.idx.oneLine
		last.notes = maps.Clone(last.notes)
		lastJournal = &last
	}
	return func() tea.Msg {
		ctx := context.Background()
		idx := &index{byPath: map[string]vault.NoteMeta{}}
		notes, err := b.ListNotes(ctx)
		if err != nil {
			return indexLoadedMsg{epoch: epoch, err: err}
		}
		folders, err := b.ListFolders(ctx)
		if err != nil {
			return indexLoadedMsg{epoch: epoch, err: err}
		}
		settings, err := b.VaultSettings(ctx)
		if err != nil {
			settings = vault.ParseSettings(nil)
		}
		desc, err := b.Describe(ctx)
		if err != nil {
			return indexLoadedMsg{epoch: epoch, err: err}
		}
		idx.notes = notes
		for _, n := range notes {
			idx.byPath[n.Path] = n
		}
		idx.folders = folders
		idx.settings = settings
		idx.primary = desc.PrimaryNotesLocation
		idx.tags = countTags(notes, settings.TemplateFolder)
		idx.search = search.Index(notes)
		if oneLine {
			dir := dirFor(vault.FolderInbox, settings.OneLinePath(idx.primary), idx.primary == vault.PrimaryNotesRoot, settings.SystemFolderPaths)
			idx.oneLine = loadOneLineJournal(ctx, b, idx, dir, lastJournal)
			if idx.oneLine.dropsName() {
				idx.settings.OneLineFolder = ""
			}
		}
		idx.loadedAt = time.Now()
		return indexLoadedMsg{epoch: epoch, idx: idx, oneLineWrites: oneLineWrites}
	}
}

func (a *App) loadTasksCmd() tea.Cmd {
	b, epoch := a.backend, a.epoch
	return func() tea.Msg {
		tasks, err := b.ScanTasks(context.Background(), vault.ParseTasksOptions{Dialect: vault.DialectApp})
		return tasksLoadedMsg{epoch: epoch, tasks: tasks, err: err}
	}
}

// countTags tallies the tags of live notes. A note in the template folder
// contributes none (ZenNotes/zennotes#1024): the Tags view, the sidebar and
// every tag picker read this list.
func countTags(notes []vault.NoteMeta, templateFolder string) []tagCount {
	counts := map[string]int{}
	for _, n := range notes {
		if n.Folder == vault.FolderTrash || vault.IsPathInTemplateFolder(n.Path, templateFolder) {
			continue
		}
		for _, t := range n.Tags {
			counts[strings.ToLower(t)]++
		}
	}
	out := make([]tagCount, 0, len(counts))
	for tag, c := range counts {
		out = append(out, tagCount{tag, c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].count != out[j].count {
			return out[i].count > out[j].count
		}
		return out[i].tag < out[j].tag
	})
	return out
}

func (a *App) primaryAtRoot() bool {
	return a.idx != nil && a.idx.primary == vault.PrimaryNotesRoot
}

func (a *App) folderPaths() map[string]string {
	if a.idx == nil {
		return nil
	}
	return a.idx.settings.SystemFolderPaths
}

// noteMeta looks a note up in the index.
func (a *App) noteMeta(path string) (vault.NoteMeta, bool) {
	if a.idx == nil {
		return vault.NoteMeta{}, false
	}
	m, ok := a.idx.byPath[path]
	return m, ok
}

// notesIn lists the notes of one bucket, newest first.
func (a *App) notesIn(folder vault.NoteFolder) []vault.NoteMeta {
	if a.idx == nil {
		return nil
	}
	out := []vault.NoteMeta{}
	for _, n := range a.idx.notes {
		if n.Folder == folder {
			out = append(out, n)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
	return out
}

// folderLabel is a bucket's display name, honoring `[folder_labels]`.
func (a *App) folderLabel(folder vault.NoteFolder) string {
	if custom := a.prefs.SystemFolderLabels[string(folder)]; strings.TrimSpace(custom) != "" {
		return custom
	}
	switch folder {
	case vault.FolderInbox:
		if a.primaryAtRoot() {
			return "Notes"
		}
		return "Inbox"
	case vault.FolderQuick:
		return "Quick Notes"
	case vault.FolderArchive:
		return "Archive"
	case vault.FolderTrash:
		return "Trash"
	}
	return string(folder)
}

// relDirFor is the vault-relative directory of a bucket subpath.
func (a *App) relDirFor(folder vault.NoteFolder, subpath string) string {
	return dirFor(folder, subpath, a.primaryAtRoot(), a.folderPaths())
}

func dirFor(folder vault.NoteFolder, subpath string, primaryAtRoot bool, folderPaths map[string]string) string {
	sub := strings.Trim(subpath, "/")
	top := ""
	if !(folder == vault.FolderInbox && primaryAtRoot) {
		top = vault.ResolveFolderPath(folder, folderPaths)
	}
	switch {
	case top == "":
		return sub
	case sub == "":
		return top
	}
	return top + "/" + sub
}

// folderOfPath classifies a vault-relative path with the index's layout.
func (a *App) folderOfPath(rel string) (vault.NoteFolder, string) {
	folder, ok := vault.FolderForRelativePath(rel, a.folderPaths())
	if !ok {
		return vault.FolderInbox, ""
	}
	sub := vault.FolderSubpathOf(rel, folder, a.primaryAtRoot(), a.folderPaths())
	return folder, sub
}

// periodicSettings is what the daily, weekly and monthly commands need.
func (a *App) periodicLocation(kind periodic.Kind, date time.Time) (folder vault.NoteFolder, subpath, title, relPath string) {
	settings := vault.ParseSettings(nil)
	if a.idx != nil {
		settings = a.idx.settings
	}
	loc := periodic.LocationFor(kind, date, settings, a.primaryAtRoot())
	rel := periodic.RelPathFor(kind, date, settings, a.primaryAtRoot(), a.folderPaths())
	return vault.FolderInbox, loc.Subpath, loc.Title, rel
}

func (a *App) periodicEnabled(kind periodic.Kind) bool {
	if a.idx == nil {
		return false
	}
	switch kind {
	case periodic.Weekly:
		return a.idx.settings.WeeklyNotes.Enabled
	case periodic.Monthly:
		return a.idx.settings.MonthlyNotes.Enabled
	}
	return a.idx.settings.DailyNotes.Enabled
}

func (a *App) periodicTemplateID(kind periodic.Kind) string {
	if a.idx == nil {
		return ""
	}
	switch kind {
	case periodic.Weekly:
		return a.idx.settings.WeeklyNotes.TemplateID
	case periodic.Monthly:
		return a.idx.settings.MonthlyNotes.TemplateID
	}
	return a.idx.settings.DailyNotes.TemplateID
}

// dailyDueOf is the date a daily note gives its tasks. ok is false when n is
// not a daily note, or when the vault settings do not give its date to tasks.
func (a *App) dailyDueOf(n vault.NoteMeta) (date string, ok bool) {
	if a.idx == nil || !a.idx.settings.DailyNotes.Enabled || !a.idx.settings.DailyNotes.TasksDueOnNoteDate {
		return "", false
	}
	if n.Folder != vault.FolderInbox {
		return "", false
	}
	_, sub := a.folderOfPath(n.Path)
	d, ok := periodic.DateOf(periodic.Daily, sub, n.Title, a.idx.settings, a.primaryAtRoot())
	if !ok {
		return "", false
	}
	return d.Format("2006-01-02"), true
}

// dailyDueOfPath is dailyDueOf for the note at path, or "" for any other.
func (a *App) dailyDueOfPath(path string) string {
	if a.idx == nil {
		return ""
	}
	n, ok := a.idx.byPath[path]
	if !ok {
		return ""
	}
	date, _ := a.dailyDueOf(n)
	return date
}

// dailyDueByPath maps daily notes to their dates so undated tasks inside
// them land on the calendar for that day.
func (a *App) dailyDueByPath() map[string]string {
	out := map[string]string{}
	if a.idx == nil {
		return out
	}
	for _, n := range a.idx.notes {
		if date, ok := a.dailyDueOf(n); ok {
			out[n.Path] = date
		}
	}
	return out
}

// displayTasks are the tasks the Tasks surfaces show: daily-note due
// inference applied, archived notes retired unless the preference keeps them.
func (a *App) displayTasks() []vault.Task {
	if a.idx == nil {
		return nil
	}
	tasks := vault.InferDailyTaskDueDates(a.idx.tasks, a.dailyDueByPath())
	return vault.FilterTasksForDisplay(tasks, a.prefs.ShowArchivedTasks)
}

// allTemplates merges built-ins with the vault's custom templates.
func (a *App) allTemplates() []templates.Template {
	custom, err := a.backend.ListTemplates(context.Background())
	if err != nil {
		custom = nil
	}
	return templates.All(custom, a.prefs.HideBuiltinTemplates)
}

// favoriteKeys are the pinned notes and folders.
func (a *App) favorites() []string {
	if a.idx == nil {
		return nil
	}
	return a.idx.settings.Favorites
}

func (a *App) isFavorite(key string) bool {
	for _, f := range a.favorites() {
		if f == key {
			return true
		}
	}
	return false
}
