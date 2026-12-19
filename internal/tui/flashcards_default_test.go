package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/flashcards"
	"github.com/ZenNotes/tui/internal/vault"
)

const fcOnVaultJSON = `{"flashcards": {"enabled": true}}`

// fcWriteFile writes a file under the vault and makes the folders.
func fcWriteFile(t testing.TB, root, rel, text string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fcFixedClock sets the clock of the review view to the fixed time rvNow.
// The clock goes back to the real one when the test ends.
func fcFixedClock(t *testing.T) {
	t.Helper()
	old := flashcardsNow
	flashcardsNow = func() time.Time { return rvNow }
	t.Cleanup(func() { flashcardsNow = old })
}

// fcLoadTasks loads the task scan, as the queued command does.
func fcLoadTasks(t *testing.T, a *App) {
	t.Helper()
	m := a.loadTasksCmd()().(tasksLoadedMsg)
	if m.err != nil {
		t.Fatal(m.err)
	}
	a.idx.tasks = m.tasks
	a.idx.tasksAt = time.Now()
}

// fcOnApp makes an app over a vault with the feature on.
func fcOnApp(t testing.TB) (*App, string) {
	t.Helper()
	a, root := newFeatureTestApp(t)
	fcWriteVaultJSON(t, root, fcOnVaultJSON)
	fcReload(t, a)
	a.layout()
	return a, root
}

func fcSidebarLabels(a *App) []string {
	a.sidebar.rebuild(a)
	out := []string{}
	for _, r := range a.sidebar.rows {
		out = append(out, r.kind+"|"+r.label)
	}
	return out
}

func fcFlashcardsRow(a *App) (sidebarRow, int, bool) {
	a.sidebar.rebuild(a)
	for i, r := range a.sidebar.rows {
		// A plain folder named flashcards is a folder row, not this row.
		if r.kind != "folder" && r.kind != "favorite-folder" && r.kind != "note" && strings.EqualFold(r.label, "Flashcards") {
			return r, i, true
		}
	}
	return sidebarRow{}, -1, false
}

func fcPaletteLabels(a *App) []string {
	a.openCommandPalette()
	p, ok := a.overlay.(*palette)
	if !ok {
		return nil
	}
	out := []string{}
	for _, it := range p.items {
		out = append(out, it.label)
	}
	a.overlay = nil
	return out
}

func fcHasFlashcardText(lines []string) bool {
	for _, l := range lines {
		if strings.Contains(strings.ToLower(l), "flashcard") {
			return true
		}
	}
	return false
}

func fcSearchTitles(a *App, query string) []string {
	a.openNoteSearch("")
	p, ok := a.overlay.(*palette)
	if !ok {
		return nil
	}
	out := []string{}
	for _, it := range p.source(a, query) {
		out = append(out, it.label+"|"+it.id+"|"+it.detail)
	}
	a.overlay = nil
	return out
}

// fcNoteMenuLabels gives the labels of the actions of a note.
func fcNoteMenuLabels(t *testing.T, a *App, path string) []string {
	t.Helper()
	a.noteContextMenu(path)
	m, ok := a.overlay.(*menu)
	if !ok {
		t.Fatalf("overlay = %T, want the note actions menu", a.overlay)
	}
	out := []string{}
	for _, it := range m.items {
		if !it.sep {
			out = append(out, it.label)
		}
	}
	a.overlay = nil
	return out
}

func fcMenuItem(m *menu, label string) (menuItem, bool) {
	for _, it := range m.items {
		if strings.EqualFold(it.label, label) {
			return it, true
		}
	}
	return menuItem{}, false
}

const fcBasicPage = "---\nflashcard: basic\n---\nFront\n\n?\n\nBack\n"

// The state folder gets a file whose access time is old. A read of the file
// changes the time on a volume that records it.
func fcTrapStateFile(t *testing.T, root string) (string, time.Time) {
	t.Helper()
	rel := ".zennotes/flashcards/trap.json"
	fcWriteFile(t, root, rel, `{"version":1,"id":"trap","path":"flashcards/x.md","cards":{}}`)
	abs := filepath.Join(root, filepath.FromSlash(rel))
	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(abs, old, old); err != nil {
		t.Fatal(err)
	}
	return abs, old
}

func TestNoFeatureObjectChangesNothing(t *testing.T) {
	a, root := newFeatureTestApp(t)
	fcWriteFile(t, root, "flashcards/Plain.md", "# Plain\n\n#exam\n\n- [ ] read\n")
	fcWriteFile(t, root, "inbox/Other.md", "# Other\n\nbody\n")
	trap, old := fcTrapStateFile(t, root)
	// The hook counts each read under .zennotes/flashcards/. The access-time
	// check below proves nothing on a volume with atime off.
	var reads []string
	restore := vault.SetFlashcardStateReadHook(func(p string) { reads = append(reads, p) })
	defer restore()
	fcReload(t, a)
	fcLoadTasks(t, a)
	a.layout()

	// The notes tree, note search, tags and Tasks show the plain folder.
	paths := []string{}
	for _, n := range a.idx.notes {
		paths = append(paths, n.Path)
	}
	if !slices.Contains(paths, "flashcards/Plain.md") {
		t.Errorf("notes %q miss flashcards/Plain.md", paths)
	}
	if got := fcSearchTitles(a, "Plain"); len(got) == 0 {
		t.Error("note search does not find the note in the plain flashcards folder")
	}
	foundTag := false
	for _, tc := range a.idx.tags {
		if tc.tag == "exam" {
			foundTag = true
		}
	}
	if !foundTag {
		t.Error("the tag list misses #exam from the plain folder")
	}
	foundTask := false
	for _, task := range a.displayTasks() {
		if strings.HasPrefix(task.SourcePath, "flashcards/") {
			foundTask = true
		}
	}
	if !foundTask {
		t.Error("Tasks miss the task of the plain folder")
	}

	// The sidebar and the palette have no flashcards item.
	if _, _, ok := fcFlashcardsRow(a); ok {
		t.Errorf("the sidebar shows a Flashcards row with no feature object: %q", fcSidebarLabels(a))
	}
	if labels := fcPaletteLabels(a); fcHasFlashcardText(labels) {
		t.Errorf("the palette shows a flashcards item with no feature object: %q", labels)
	}

	// The note actions have no flashcards item.
	if labels := fcNoteMenuLabels(t, a, "inbox/Other.md"); fcHasFlashcardText(labels) {
		t.Errorf("the note actions show a flashcards item: %q", labels)
	}

	// No file under the state folder was read, with no object and with the
	// feature off.
	if len(reads) != 0 {
		t.Errorf("zn read the state folder with no feature object: %q", reads)
	}
	fcWriteVaultJSON(t, root, `{"flashcards": {"enabled": false}}`)
	fcReload(t, a)
	fcLoadTasks(t, a)
	a.layout()
	fcSidebarLabels(a)
	fcPaletteLabels(a)
	fcNoteMenuLabels(t, a, "inbox/Other.md")
	helpLines(a, "")
	if len(reads) != 0 {
		t.Errorf("zn read the state folder with the feature off: %q", reads)
	}
	st, err := os.Stat(trap)
	if err != nil {
		t.Fatal(err)
	}
	if st.ModTime().Equal(old) == false {
		t.Errorf("the state file changed: mtime %v, want %v", st.ModTime(), old)
	}
	if at := fcAccessTime(st); !at.IsZero() && !at.Equal(old) {
		t.Errorf("zn read the state file: access time %v, want %v", at, old)
	}
}

func TestHelpHasNoFlashcardsWhenOff(t *testing.T) {
	none, _ := newFeatureTestApp(t)
	base := helpLines(none, "")
	if fcHasFlashcardText(base) {
		t.Error("the help names flashcards with no feature object")
	}
	off, root := newFeatureTestApp(t)
	fcWriteVaultJSON(t, root, `{"flashcards": {"enabled": false}}`)
	fcReload(t, off)
	if got := helpLines(off, ""); !slices.Equal(got, base) {
		t.Errorf("the help with the feature off differs from the help with no object:\n%q\nwant\n%q", got, base)
	}
	bare := &App{}
	bare.keymap = newTestResolver()
	if fcHasFlashcardText(helpLines(bare, "")) {
		t.Error("the help names flashcards for an app with no vault index")
	}
}

func TestHelpHasFlashcardsWhenOn(t *testing.T) {
	a, _ := fcOnApp(t)
	heading := false
	for _, l := range helpLines(a, "") {
		if strings.HasPrefix(l, "## ") && strings.Contains(strings.ToLower(l), "flashcard") {
			heading = true
		}
	}
	if !heading {
		t.Error("the help has no flashcards section with the feature on")
	}
	if got := helpLines(a, "flashcard"); len(got) == 0 {
		t.Error("the help filter flashcard keeps no line with the feature on")
	}
}

func TestSidebarFlashcardsRowWithDueCount(t *testing.T) {
	fcFixedClock(t)
	a, root := fcOnApp(t)
	if r, _, ok := fcFlashcardsRow(a); !ok || r.count != 0 {
		t.Fatalf("with no cards: row %+v present %v, want a row with count 0", r, ok)
	}
	// Four cards with a state that is due in the past.
	v, err := backend.FlashcardVault(a.backend)
	if err != nil {
		t.Fatal(err)
	}
	store := flashcards.NewStore(v)
	past := rvNow.Add(-48 * time.Hour)
	for _, id := range []string{"cardone", "cardtwo", "cardthree", "cardfour"} {
		page := "---\nflashcard: basic\nflashcard-id: " + id + "\n---\n" + id + "\n\n?\n\nBack\n"
		fcWriteFile(t, root, "flashcards/"+id+".md", page)
		err := store.Save(flashcards.PageState{ID: id, Path: "flashcards/" + id + ".md", Cards: map[string]flashcards.CardRecord{
			"front": {State: flashcards.CardState{Phase: flashcards.PhaseReview, Due: past, LastReview: past.Add(-72 * time.Hour), Reps: 2, Stability: 3, Difficulty: 5, ScheduledDays: 1}},
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	fcReload(t, a)
	a.layout()
	row, at, ok := fcFlashcardsRow(a)
	if !ok {
		t.Fatalf("no Flashcards row in %q", fcSidebarLabels(a))
	}
	if row.count != 4 {
		t.Errorf("Flashcards row count = %d, want 4", row.count)
	}
	// The row sits in the block with Quick, Archive and Trash.
	kinds := map[string]int{}
	for i, r := range a.sidebar.rows {
		switch {
		case r.kind == "quick", r.kind == "trash":
			kinds[r.kind] = i
		case r.kind == "folder" && r.folder == vault.FolderArchive:
			// The Archive row is a folder row of the Archive bucket.
			kinds["archive"] = i
		}
	}
	if len(kinds) != 3 {
		t.Fatalf("sidebar rows %q miss Quick, Archive or Trash", fcSidebarLabels(a))
	}
	lo, hi := min(kinds["quick"], kinds["archive"], kinds["trash"]), max(kinds["quick"], kinds["archive"], kinds["trash"])
	if at < lo-1 || at > hi+1 {
		t.Errorf("Flashcards row at %d, want next to the block of rows %d to %d", at, lo, hi)
	}
	for _, r := range a.sidebar.rows[min(lo, at) : max(hi, at)+1] {
		if r.kind == "gap" {
			t.Errorf("a gap separates the Flashcards row from the block: %q", fcSidebarLabels(a))
		}
	}
	// The row shows in the drawn sidebar with its count.
	// The sidebar draws built-in rows in lowercase, as it does for Quick
	// Notes and Trash. The row line holds the count before the border.
	shown := false
	for _, line := range strings.Split(stripAnsi(a.View()), "\n") {
		side, _, _ := strings.Cut(line, "│")
		if strings.Contains(side, "flashcards") {
			shown = true
			if !strings.HasSuffix(strings.TrimSpace(side), "4") {
				t.Errorf("the drawn Flashcards row %q does not end with the count 4", side)
			}
		}
	}
	if !shown {
		t.Error("the drawn screen does not show the Flashcards row")
	}
}

func TestSidebarFlashcardsRowOnlyWithLocalFeatureOn(t *testing.T) {
	off, root := newFeatureTestApp(t)
	fcWriteVaultJSON(t, root, `{"flashcards": {"enabled": false}}`)
	fcReload(t, off)
	if _, _, ok := fcFlashcardsRow(off); ok {
		t.Error("the sidebar shows a Flashcards row with the feature off")
	}
	srv, sroot := fcServerApp(t)
	fcWriteVaultJSON(t, sroot, fcOnVaultJSON)
	fcReload(t, srv)
	srv.idx.settings.FlashcardsEnabled = true
	if _, _, ok := fcFlashcardsRow(srv); ok {
		t.Error("the sidebar shows a Flashcards row for a server vault")
	}
	if labels := fcPaletteLabels(srv); fcHasFlashcardText(labels) {
		t.Errorf("the palette shows flashcards items for a server vault: %q", labels)
	}
}

func TestPaletteHasFlashcardEntriesOnlyWhenOn(t *testing.T) {
	a, _ := fcOnApp(t)
	labels := fcPaletteLabels(a)
	for _, want := range []string{"Review flashcards", "New flashcard"} {
		if !slices.ContainsFunc(labels, func(l string) bool { return strings.EqualFold(l, want) }) {
			t.Errorf("palette %q misses %q with the feature on", labels, want)
		}
	}
	a.idx.settings.FlashcardsEnabled = false
	if labels := fcPaletteLabels(a); fcHasFlashcardText(labels) {
		t.Errorf("the palette shows flashcards items with the feature off: %q", labels)
	}
}

func TestCardPagesHiddenFromTreeSearchTagsTasks(t *testing.T) {
	a, root := fcOnApp(t)
	fcWriteFile(t, root, "flashcards/Card.md", "---\nflashcard: basic\n---\nZebrafront #exam\n\n- [ ] read\n\n?\n\nBack\n")
	fcWriteFile(t, root, "flashcards/sub/Deep.md", "---\nflashcard: basic\n---\nDeepfront #exam\n\n?\n\nBack\n")
	fcWriteFile(t, root, "inbox/Link.md", "# Link\n\n[[Card]]\n")
	fcReload(t, a)
	fcLoadTasks(t, a)

	for _, n := range a.idx.notes {
		if strings.HasPrefix(n.Path, "flashcards/") {
			t.Errorf("the notes tree holds the card page %q", n.Path)
		}
	}
	for _, q := range []string{"Zebrafront", "Card", "Deepfront"} {
		for _, r := range fcSearchTitles(a, q) {
			if strings.Contains(r, "flashcards/") {
				t.Errorf("note search %q gives the card page: %q", q, r)
			}
		}
	}
	for _, tc := range a.idx.tags {
		if tc.tag == "exam" {
			t.Errorf("the tag list holds #exam from a card page, count %d", tc.count)
		}
	}
	for _, task := range a.displayTasks() {
		if strings.HasPrefix(task.SourcePath, "flashcards/") {
			t.Errorf("Tasks hold the task of the card page %q", task.SourcePath)
		}
	}
	// A path in the card folder is no note for the default-path code.
	if _, ok := a.noteMeta("flashcards/Card.md"); ok {
		t.Error("noteMeta finds the card page as a note")
	}
}

func TestCardPagesStayHiddenWhenOff(t *testing.T) {
	a, root := newFeatureTestApp(t)
	fcWriteVaultJSON(t, root, `{"flashcards": {"enabled": false}}`)
	fcWriteFile(t, root, "flashcards/Card.md", "---\nflashcard: basic\n---\nFront #exam\n\n?\n\nBack\n")
	fcReload(t, a)
	for _, n := range a.idx.notes {
		if strings.HasPrefix(n.Path, "flashcards/") {
			t.Errorf("the notes tree holds %q with the feature off", n.Path)
		}
	}
}

func TestMoveToFlashcardsFromNoteActions(t *testing.T) {
	a, root := fcOnApp(t)
	fcWriteFile(t, root, "inbox/Idea.md", "# Idea\n\nbody\n")
	fcReload(t, a)
	a.noteContextMenu("inbox/Idea.md")
	m, ok := a.overlay.(*menu)
	if !ok {
		t.Fatalf("overlay = %T, want the note actions menu", a.overlay)
	}
	item, ok := fcMenuItem(m, "Move to flashcards")
	if !ok {
		t.Fatalf("the note actions miss Move to flashcards: %+v", m.items)
	}
	a.overlay = nil
	item.run(a)
	// The action asks for the card type. Choose basic.
	switch o := a.overlay.(type) {
	case *palette:
		idx := slices.IndexFunc(o.items, func(it paletteItem) bool {
			return strings.EqualFold(it.label, "basic") || strings.EqualFold(it.id, "basic")
		})
		if idx < 0 {
			t.Fatalf("the type list %+v has no basic", o.items)
		}
		a.overlay = nil
		o.onSelect(a, o.items[idx])
	case *menu:
		pick, ok := fcMenuItem(o, "basic")
		if !ok {
			t.Fatalf("the type menu %+v has no basic", o.items)
		}
		a.overlay = nil
		pick.run(a)
	default:
		t.Fatalf("overlay = %T after Move to flashcards, want a type choice", a.overlay)
	}
	data, err := os.ReadFile(filepath.Join(root, "flashcards", "Idea.md"))
	if err != nil {
		t.Fatalf("the note is not in flashcards/: %v", err)
	}
	if !strings.Contains(string(data), "flashcard: basic") {
		t.Errorf("the moved note has no flashcard: basic line:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(root, "inbox", "Idea.md")); !os.IsNotExist(err) {
		t.Errorf("the note stays in the inbox: %v", err)
	}
	fcReload(t, a)
	for _, n := range a.idx.notes {
		if strings.HasPrefix(n.Path, "flashcards/") {
			t.Errorf("the notes tree shows the moved note %q", n.Path)
		}
	}
}

func TestNoMoveToFlashcardsWhenOffOrServer(t *testing.T) {
	off, root := newFeatureTestApp(t)
	fcWriteVaultJSON(t, root, `{"flashcards": {"enabled": false}}`)
	fcWriteFile(t, root, "inbox/Idea.md", "# Idea\n")
	fcReload(t, off)
	if labels := fcNoteMenuLabels(t, off, "inbox/Idea.md"); fcHasFlashcardText(labels) {
		t.Errorf("the note actions show a flashcards item with the feature off: %q", labels)
	}
	srv, sroot := fcServerApp(t)
	fcWriteVaultJSON(t, sroot, fcOnVaultJSON)
	fcWriteFile(t, sroot, "inbox/Idea.md", "# Idea\n")
	fcReload(t, srv)
	srv.idx.settings.FlashcardsEnabled = true
	if labels := fcNoteMenuLabels(t, srv, "inbox/Idea.md"); fcHasFlashcardText(labels) {
		t.Errorf("the note actions show a flashcards item for a server vault: %q", labels)
	}
}

// fcAccessTime gives the access time of a file, or the zero time when the
// system gives none.
func fcAccessTime(st os.FileInfo) time.Time {
	sys := reflect.ValueOf(st.Sys())
	if sys.Kind() == reflect.Pointer {
		sys = sys.Elem()
	}
	if sys.Kind() != reflect.Struct {
		return time.Time{}
	}
	for _, name := range []string{"Atimespec", "Atim"} {
		f := sys.FieldByName(name)
		if !f.IsValid() {
			continue
		}
		sec, nsec := f.FieldByName("Sec"), f.FieldByName("Nsec")
		if sec.IsValid() && nsec.IsValid() {
			return time.Unix(sec.Int(), nsec.Int())
		}
	}
	return time.Time{}
}

// The positive control: the same scan reads the state folder when the
// feature is on, so the zero counts above show real absence.
func TestStateReadHookCountsReadsWhenOn(t *testing.T) {
	a, root := fcOnApp(t)
	fcTrapStateFile(t, root)
	reads := 0
	restore := vault.SetFlashcardStateReadHook(func(string) { reads++ })
	defer restore()
	fcReload(t, a)
	if reads == 0 {
		t.Error("the scan with the feature on read nothing under the state folder")
	}
}

// The count is the reviewed cards that are due now. A new card, a card due in
// the future and a card of a suspended page do not count.
func TestSidebarDueCountSkipsNewFutureAndSuspended(t *testing.T) {
	fcFixedClock(t)
	a, root := fcOnApp(t)
	v, err := backend.FlashcardVault(a.backend)
	if err != nil {
		t.Fatal(err)
	}
	store := flashcards.NewStore(v)
	now := rvNow
	reviewed := func(due time.Time) map[string]flashcards.CardRecord {
		return map[string]flashcards.CardRecord{"front": {State: flashcards.CardState{Phase: flashcards.PhaseReview, Due: due, LastReview: now.Add(-72 * time.Hour), Reps: 2, Stability: 3, Difficulty: 5, ScheduledDays: 1}}}
	}
	add := func(id, extra string, due *time.Time) {
		fcWriteFile(t, root, "flashcards/"+id+".md", "---\nflashcard: basic\nflashcard-id: "+id+"\n"+extra+"---\n"+id+"\n\n?\n\nBack\n")
		if due == nil {
			return
		}
		if err := store.Save(flashcards.PageState{ID: id, Path: "flashcards/" + id + ".md", Cards: reviewed(*due)}); err != nil {
			t.Fatal(err)
		}
	}
	past, future := now.Add(-time.Hour), now.Add(48*time.Hour)
	add("duecard", "", &past)
	add("futurecard", "", &future)
	add("suspended", "flashcard-suspended: true\n", &past)
	add("newcard", "", nil)
	fcReload(t, a)
	row, _, ok := fcFlashcardsRow(a)
	if !ok || row.count != 1 {
		t.Errorf("Flashcards row = %+v present %v, want count 1", row, ok)
	}
}

// With the feature on, a link to a path in the card folder makes no note.
func TestLinkIntoCardFolderMakesNoNote(t *testing.T) {
	a, root := fcOnApp(t)
	fcWriteFile(t, root, "inbox/Link.md", "# Link\n")
	fcReload(t, a)
	if _, _, _, ok := a.hrefNoteLocation("inbox/Link.md", "../flashcards/New.md"); ok {
		t.Error("the link into the card folder offers to make a note")
	}
	off, _ := newFeatureTestApp(t)
	if _, _, _, ok := off.hrefNoteLocation("inbox/Link.md", "../flashcards/New.md"); !ok {
		t.Error("with no feature object, the link into flashcards/ must stay as in the current release")
	}
}

func TestSavedFlashcardsTabDoesNotOpenWhenOff(t *testing.T) {
	saved := func() *sessionPane {
		return &sessionPane{Active: 0, Tabs: []sessionTab{
			{Path: tabHome, Mode: string(modeEdit)},
			{Path: tabFlashcards, Mode: string(modeEdit)},
			{Path: tabFlashcardsReview, Mode: string(modeEdit)},
		}}
	}
	tabPaths := func(a *App) []string {
		n := a.restoreSessionPane(saved(), 0)
		out := []string{}
		for _, tb := range n.leaf.tabs {
			out = append(out, tb.path)
		}
		return out
	}
	// The Home tab is the control: it opens, and the flashcards tabs do not.
	want := []string{tabHome}

	none, _ := newFeatureTestApp(t)
	if got := tabPaths(none); !slices.Equal(got, want) {
		t.Errorf("no feature object: restored tabs %q, want %q", got, want)
	}
	off, root := newFeatureTestApp(t)
	fcWriteVaultJSON(t, root, `{"flashcards": {"enabled": false}}`)
	fcReload(t, off)
	if got := tabPaths(off); !slices.Equal(got, want) {
		t.Errorf("feature off: restored tabs %q, want %q", got, want)
	}
	srv, sroot := fcServerApp(t)
	fcWriteVaultJSON(t, sroot, fcOnVaultJSON)
	fcReload(t, srv)
	srv.idx.settings.FlashcardsEnabled = true
	if got := tabPaths(srv); !slices.Equal(got, want) {
		t.Errorf("server vault: restored tabs %q, want %q", got, want)
	}
	// The direct open does nothing either.
	before := fcTabState(off)
	for _, path := range []string{tabFlashcards, tabFlashcardsReview} {
		off.openVirtualByPath(path)
		if got := fcTabState(off); got != before {
			t.Errorf("saved tab %q opened a tab with the feature off: %s, want %s", path, got, before)
		}
	}
}
