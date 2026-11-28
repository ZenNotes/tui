package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/config"
	"github.com/ZenNotes/tui/internal/keymaps"
	"github.com/ZenNotes/tui/internal/vault"
	"github.com/ZenNotes/tui/internal/vim"
)

// The tests in this file drive the flashcards list with keys, and they read
// the screen text, the overlays, the tabs and the files on disk. They use the
// helpers of the review tests (rvApp, rvPress, rvScreen) and the fixed clock
// of those tests.
//
// Assumptions about the list, for these tests:
//   - The rows are the groups, then "Not a card", then "Problems".
//   - Groups sort by name, and "No field" is last.
//   - A group starts with its cards hidden.
//   - A group row shows its new, due and total counts in this order, as the
//     last numbers of the row.
//   - A card row shows the title of the page. Each test gives a page the same
//     name as its front, so the name is the text to look for.
//   - F2 opens the actions menu of the selected row. The menu has the items
//     "Rename" and "Move to inbox".

// lsEnter is the Enter key.
var lsEnter = vim.KeyEnter

// lsOpen opens the list with the sidebar entry point, and settles.
func lsOpen(t *testing.T, a *App) {
	t.Helper()
	a.message, a.messageErr = "", false
	a.openFlashcards()
	rvSettle(t, a)
}

// lsKeys sends each rune as one key.
func lsKeys(t *testing.T, a *App, keys string) {
	t.Helper()
	for _, r := range keys {
		rvPress(t, a, vim.R(r))
	}
}

// lsTypeEnter types text in the open overlay, and then presses Enter.
func lsTypeEnter(t *testing.T, a *App, text string) {
	t.Helper()
	if a.overlay == nil {
		t.Fatalf("no overlay to type %q in (message %q)", text, a.message)
	}
	for _, r := range text {
		rvPress(t, a, vim.R(r))
	}
	rvPress(t, a, lsEnter)
}

// lsPage gives the text of a basic card page. The name and the front are the
// same text. Extra is more frontmatter text, such as "field: physics".
func lsPage(name, id, extra string) string {
	text := "---\nflashcard: basic\n"
	if id != "" {
		text += "flashcard-id: " + id + "\n"
	}
	if extra != "" {
		text += extra + "\n"
	}
	return text + "---\n" + name + "\n?\nBack of " + name + "\n"
}

// lsAdd writes a basic card page in the card folder.
func lsAdd(t *testing.T, root, name, extra string) {
	t.Helper()
	fcWriteFile(t, root, "flashcards/"+name+".md", lsPage(name, "", extra))
}

// lsAddIn writes a card page in a sub-folder of the card folder.
func lsAddIn(t *testing.T, root, folder, name, extra string) {
	t.Helper()
	fcWriteFile(t, root, "flashcards/"+folder+"/"+name+".md", lsPage(name, "", extra))
}

// lsAddDue writes a card page with a stored schedule that is due at the time.
func lsAddDue(t *testing.T, v *vault.Vault, root, name, id, extra string, due time.Time) {
	t.Helper()
	rvAddDue(t, v, root, name, id, name, "Back of "+name, due)
	fcWriteFile(t, root, "flashcards/"+name+".md", lsPage(name, id, extra))
}

// lsLine gives the first screen line that holds the text.
func lsLine(screen, text string) string {
	for _, l := range strings.Split(screen, "\n") {
		if strings.Contains(l, text) {
			return l
		}
	}
	return ""
}

// lsNumbers gives the whole numbers of a line, in order.
func lsNumbers(line string) []int {
	var out []int
	for _, m := range regexp.MustCompile(`\d+`).FindAllString(line, -1) {
		n, _ := strconv.Atoi(m)
		out = append(out, n)
	}
	return out
}

// lsCounts gives the last three numbers of the row of a group: new, due, total.
func lsCounts(t *testing.T, a *App, group string) []int {
	t.Helper()
	line := lsLine(rvScreen(a), group)
	if line == "" {
		t.Fatalf("the list shows no row for %q:\n%s", group, rvScreen(a))
	}
	n := lsNumbers(line)
	if len(n) < 3 {
		t.Fatalf("the row of %q has fewer than three counts: %q", group, line)
	}
	return n[len(n)-3:]
}

// lsMenu opens the actions menu with F2 and gives it.
func lsMenu(t *testing.T, a *App) *menu {
	t.Helper()
	rvPress(t, a, vim.Special("f2"))
	m, ok := a.overlay.(*menu)
	if !ok {
		t.Fatalf("F2 in the list opened %T, want the actions menu\n%s", a.overlay, rvScreen(a))
	}
	return m
}

// lsConfirm answers yes if a confirm dialog is open.
func lsConfirm(t *testing.T, a *App) {
	t.Helper()
	if _, ok := a.overlay.(*confirmDialog); ok {
		rvPress(t, a, vim.R('y'))
	}
}

// lsFindFile finds a file with this base name outside the card folder, with
// the text under in its lower-case path.
func lsFindFile(t *testing.T, root, base, under string) string {
	t.Helper()
	found := ""
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if filepath.Base(p) == base && !strings.HasPrefix(rel, "flashcards/") && strings.Contains(strings.ToLower(rel), under) {
			found = rel
		}
		return nil
	})
	return found
}

// lsRestart makes a new app over the same vault, as a restart does.
func lsRestart(t *testing.T, root string) *App {
	t.Helper()
	target := backend.Target{Kind: backend.KindLocal, Root: root}
	b, err := backend.New(target, backend.Options{})
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(context.Background(), Options{Backend: b, Target: target}, config.DefaultPrefs(), true)
	m := a.loadIndexCmd()().(indexLoadedMsg)
	if m.err != nil {
		t.Fatal(m.err)
	}
	a.idx = m.idx
	a.width, a.height, a.ready = 120, 40, true
	a.layout()
	a.prefs.VimMode = true
	return a
}

// lsShowCards presses Enter on the first row when no card text is on screen.
func lsShowCards(t *testing.T, a *App, token string) {
	t.Helper()
	if !strings.Contains(rvScreen(a), token) {
		rvPress(t, a, lsEnter)
	}
}

func TestListOpensWithCommand(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "OpenCardOne", "field: physics")
	fcReload(t, a)

	fcEx(a, "flashcards", "")
	rvSettle(t, a)

	if strings.Contains(rvShown(a), "not in this version yet") {
		t.Fatalf(":flashcards still gives the placeholder message:\n%s", rvShown(a))
	}
	if !strings.Contains(rvScreen(a), "physics") {
		t.Errorf(":flashcards does not show the list with the group physics:\n%s", rvScreen(a))
	}
}

func TestSavedFlashcardsTabRestoresWhenOn(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "RestoreCardOne", "field: physics")
	fcReload(t, a)
	n := a.restoreSessionPane(&sessionPane{Active: 0, Tabs: []sessionTab{
		{Path: tabHome, Mode: string(modeEdit)},
		{Path: tabFlashcards, Mode: string(modeEdit)},
	}}, 0)
	got := []string{}
	for _, tb := range n.leaf.tabs {
		got = append(got, tb.path)
	}
	if len(got) != 2 || got[1] != tabFlashcards {
		t.Errorf("restored tabs %q, want the Home tab and %q", got, tabFlashcards)
	}
}

// The list shows "Not a card" with the count 3.
func TestListShowsNotACardCount(t *testing.T) {
	a, root := newFeatureTestApp(t)
	a.prefs.VimMode = true
	notes := map[string]string{
		"flashcards/PlainA.md":     "# Plain A\n\nBody A\n",
		"flashcards/PlainB.md":     "# Plain B\n\nBody B\n",
		"flashcards/sub/PlainC.md": "# Plain C\n\nBody C\n",
	}
	for rel, text := range notes {
		fcWriteFile(t, root, rel, text)
	}
	fcEx(a, "flashcards", "enable")
	if _, ok := a.overlay.(*confirmDialog); !ok {
		t.Fatalf(":flashcards enable asked no confirmation, overlay %T", a.overlay)
	}
	rvPress(t, a, vim.R('y'))
	fcReload(t, a)
	if !a.flashcardsOn() {
		t.Fatalf("the feature is not on after the confirmation: %q", a.message)
	}

	lsOpen(t, a)

	for rel, text := range notes {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil || string(b) != text {
			t.Errorf("note %s changed: %q, %v", rel, b, err)
		}
	}
	for _, l := range fcSidebarLabels(a) {
		if strings.Contains(l, "PlainA") || strings.Contains(l, "Plain A") {
			t.Errorf("the notes tree shows a note of the card folder: %q", l)
		}
	}
	line := lsLine(rvScreen(a), "Not a card")
	if line == "" {
		t.Fatalf("the list shows no \"Not a card\" row:\n%s", rvScreen(a))
	}
	if n := lsNumbers(line); len(n) == 0 || n[len(n)-1] != 3 {
		t.Errorf("the \"Not a card\" row = %q, want the count 3", line)
	}
}

// "Move to inbox" on a note under "Not a card", in both layouts.
func TestMoveToInboxFromNotACard(t *testing.T) {
	run := func(t *testing.T, inboxLayout bool) {
		a, _, root := rvApp(t)
		want := "PlainMover.md"
		if inboxLayout {
			fcWriteVaultJSON(t, root, `{"primaryNotesLocation": "inbox", "flashcards": {"enabled": true}}`)
			fcWriteFile(t, root, "inbox/Seed.md", "# Seed\n\nBody\n")
			want = "inbox/PlainMover.md"
		}
		fcWriteFile(t, root, "flashcards/PlainMover.md", "# Plain mover\n\nBody\n")
		if inboxLayout {
			a = lsRestart(t, root) // the vault reads the layout when it opens
		}
		fcReload(t, a)
		lsOpen(t, a)
		rvPress(t, a, lsEnter) // show the notes of the first row, "Not a card"
		rvPress(t, a, vim.R('j'))

		m := lsMenu(t, a)
		it, ok := fcMenuItem(m, "Move to inbox")
		if !ok {
			t.Fatalf("the actions menu has no \"Move to inbox\" item: %+v", m.items)
		}
		a.overlay = nil
		it.run(a)
		rvSettle(t, a)
		lsConfirm(t, a)
		rvSettle(t, a)

		if _, err := os.Stat(filepath.Join(root, "flashcards", "PlainMover.md")); err == nil {
			t.Error("the note is still in the card folder")
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(want))); err != nil {
			t.Errorf("the note is not at %s: %v", want, err)
		}
		fcReload(t, a)
		found := false
		for _, l := range fcSidebarLabels(a) {
			if strings.Contains(l, "PlainMover") {
				found = true
			}
		}
		if !found {
			t.Errorf("the notes tree does not show the moved note: %q", fcSidebarLabels(a))
		}
	}
	t.Run("root layout", func(t *testing.T) { run(t, false) })
	t.Run("inbox layout", func(t *testing.T) { run(t, true) })
}

// Edit a card page from the list and save.
func TestEditCardPageSavesInCardFolder(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "EditableCard", "field: physics")
	fcReload(t, a)
	lsOpen(t, a)
	rvPress(t, a, lsEnter)
	rvPress(t, a, vim.R('j'))

	rvPress(t, a, vim.R('e'))

	tab := a.activeTab()
	if tab == nil || tab.path != "flashcards/EditableCard.md" {
		t.Fatalf("e opened the tab %+v, want the page flashcards/EditableCard.md", tab)
	}
	buf := a.activeBuffer()
	if buf == nil {
		t.Fatal("the editor has no buffer for the card page")
	}
	buf.ed.SetText(buf.ed.Text() + "Edited line\n")
	if err := a.saveBuffer(buf); err != nil {
		t.Fatalf("save of the card page failed: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(root, "flashcards", "EditableCard.md"))
	if err != nil || !strings.Contains(string(b), "Edited line") {
		t.Errorf("the save did not write the page under flashcards: %q, %v", b, err)
	}
	if other := lsFindFile(t, root, "EditableCard.md", ""); other != "" {
		t.Errorf("the save made a copy outside the card folder: %s", other)
	}
}

// Rename from the list keeps the due points.
func TestRenameFromListKeepsDuePoints(t *testing.T) {
	a, v, root := rvApp(t)
	due := rvNow.Add(-time.Hour)
	lsAddDue(t, v, root, "OldNameCard", "fc-rename0001", "field: physics", due)
	fcReload(t, a)
	lsOpen(t, a)
	rvPress(t, a, lsEnter)
	rvPress(t, a, vim.R('j'))

	m := lsMenu(t, a)
	it, ok := fcMenuItem(m, "Rename")
	if !ok {
		t.Fatalf("the actions menu has no \"Rename\" item: %+v", m.items)
	}
	a.overlay = nil
	it.run(a)
	p, ok := a.overlay.(*prompt)
	if !ok {
		t.Fatalf("Rename opened %T, want a prompt", a.overlay)
	}
	a.overlay = nil
	p.onSubmit(a, "NewNameCard")
	rvSettle(t, a)

	if _, err := os.Stat(filepath.Join(root, "flashcards", "NewNameCard.md")); err != nil {
		t.Fatalf("the renamed page is not under flashcards: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "flashcards", "OldNameCard.md")); err == nil {
		t.Error("the old page name still exists")
	}
	rec, ok := rvRecord(t, v, "fc-rename0001")
	if !ok || !rec.State.Due.Equal(due) {
		t.Errorf("the card lost its due point: %v, %v, want %v", rec.State.Due, ok, due)
	}
	fcReload(t, a)
	found := false
	for _, c := range a.idx.deck.Cards {
		if c.Path == "flashcards/NewNameCard.md" {
			found = true
			if !c.HasState || !c.State.Due.Equal(due) {
				t.Errorf("the card of the renamed page has state %+v, want due %v", c.State, due)
			}
		}
	}
	if !found {
		t.Error("the deck has no card for the renamed page")
	}
}

// Trash from the list keeps the state file.
func TestTrashFromListKeepsState(t *testing.T) {
	a, v, root := rvApp(t)
	lsAddDue(t, v, root, "TrashedCard", "fc-trash00001", "field: physics", rvNow.Add(-time.Hour))
	lsAdd(t, root, "KeptCard", "field: chemistry")
	fcReload(t, a)
	lsOpen(t, a)
	// The groups are chemistry and physics. Show the cards of physics.
	rvPress(t, a, vim.R('j'))
	rvPress(t, a, lsEnter)
	rvPress(t, a, vim.R('j'))

	rvPress(t, a, vim.R('d'))
	lsConfirm(t, a)
	rvSettle(t, a)

	if _, err := os.Stat(filepath.Join(root, "flashcards", "TrashedCard.md")); err == nil {
		t.Error("the page is still in the card folder")
	}
	if p := lsFindFile(t, root, "TrashedCard.md", "trash"); p == "" {
		t.Error("the page is not in the trash")
	}
	if _, ok := rvRecord(t, v, "fc-trash00001"); !ok {
		t.Error("the state file of the trashed page is gone")
	}
	if screen := rvScreen(a); strings.Contains(screen, "TrashedCard") {
		t.Errorf("the list still shows the trashed card:\n%s", screen)
	}
}

// A new card from a selected group has the field of the group.
func TestNewCardFromGroupHasField(t *testing.T) {
	a, _, root := rvApp(t)
	a.prefs.AutoPairs = false
	a.prefs.TextReplacementsEnabled = false
	lsAdd(t, root, "ThermoExisting", "field: thermodynamics")
	fcReload(t, a)
	lsOpen(t, a)

	rvPress(t, a, vim.R('n'))

	if _, ok := a.overlay.(*flashcardPopup); !ok {
		t.Fatalf("n opened %T, want the new-card popup", a.overlay)
	}
	a.prefs.VimMode = false
	popBasic(t, a, "FromGroupFront", "FromGroupBack")
	popSave(t, a)
	popSaved(t, a)
	b, err := os.ReadFile(filepath.Join(root, "flashcards", "FromGroupFront.md"))
	if err != nil {
		t.Fatalf("the popup wrote no page: %v (pages %v)", err, popPages(t, root))
	}
	if !strings.Contains(string(b), "field: thermodynamics") {
		t.Errorf("the new page has no field thermodynamics:\n%s", b)
	}
}

// A new card from an active filter has the fields of the filter.
func TestNewCardFromFilterHasFields(t *testing.T) {
	a, _, root := rvApp(t)
	a.prefs.AutoPairs = false
	a.prefs.TextReplacementsEnabled = false
	lsAdd(t, root, "ExamPhysics", "field: physics\nlevel: exam")
	fcReload(t, a)
	lsOpen(t, a)
	rvPress(t, a, vim.R('/'))
	lsTypeEnter(t, a, "field:physics level:exam")

	rvPress(t, a, vim.R('n'))

	if _, ok := a.overlay.(*flashcardPopup); !ok {
		t.Fatalf("n opened %T, want the new-card popup", a.overlay)
	}
	a.prefs.VimMode = false
	popBasic(t, a, "FromFilterFront", "FromFilterBack")
	popSave(t, a)
	popSaved(t, a)
	b, err := os.ReadFile(filepath.Join(root, "flashcards", "FromFilterFront.md"))
	if err != nil {
		t.Fatalf("the popup wrote no page: %v (pages %v)", err, popPages(t, root))
	}
	for _, want := range []string{"field: physics", "level: exam"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the new page lacks %q:\n%s", want, b)
		}
	}
}

// Groups and counts, and the group key.
func TestListGroupsAndCounts(t *testing.T) {
	t.Run("two groups with counts", func(t *testing.T) {
		a, v, root := rvApp(t)
		lsAdd(t, root, "ThermoNew", "field: thermodynamics")
		lsAddDue(t, v, root, "ThermoDue", "fc-grpdue0001", "field: thermodynamics", rvNow.Add(-time.Hour))
		lsAdd(t, root, "BioNew", "field: biology")
		fcReload(t, a)

		lsOpen(t, a)

		if got := lsCounts(t, a, "thermodynamics"); got[0] != 1 || got[1] != 1 || got[2] != 2 {
			t.Errorf("thermodynamics counts (new, due, total) = %v, want [1 1 2]", got)
		}
		if got := lsCounts(t, a, "biology"); got[0] != 1 || got[1] != 0 || got[2] != 1 {
			t.Errorf("biology counts (new, due, total) = %v, want [1 0 1]", got)
		}
	})
	t.Run("no field group", func(t *testing.T) {
		a, _, root := rvApp(t)
		lsAdd(t, root, "NoKeyCard", "")
		lsAdd(t, root, "EmptyKeyCard", "field:")
		lsAdd(t, root, "PhysicsCard", "field: physics")
		fcReload(t, a)

		lsOpen(t, a)

		if got := lsCounts(t, a, "No field"); got[2] != 2 {
			t.Errorf("No field total = %d, want 2", got[2])
		}
	})
	t.Run("list value in each group", func(t *testing.T) {
		a, _, root := rvApp(t)
		lsAdd(t, root, "TwoFieldCard", "field: [physics, chemistry]")
		lsAdd(t, root, "OnlyPhysicsCard", "field: physics")
		fcReload(t, a)

		lsOpen(t, a)

		if got := lsCounts(t, a, "physics"); got[2] != 2 {
			t.Errorf("physics total = %d, want 2", got[2])
		}
		if got := lsCounts(t, a, "chemistry"); got[2] != 1 {
			t.Errorf("chemistry total = %d, want 1", got[2])
		}
	})
	t.Run("folder key", func(t *testing.T) {
		a, _, root := rvApp(t)
		lsAddIn(t, root, "physics", "FolderPhysicsCard", "")
		lsAddIn(t, root, "biology", "FolderBiologyCard", "")
		fcReload(t, a)
		lsOpen(t, a)

		rvPress(t, a, vim.R('c'))
		lsTypeEnter(t, a, "folder")
		rvSettle(t, a)

		for _, g := range []string{"physics", "biology"} {
			if lsLine(rvScreen(a), g) == "" {
				t.Errorf("after the group key folder, the list shows no group %q:\n%s", g, rvScreen(a))
			}
		}
	})
	t.Run("other key", func(t *testing.T) {
		a, _, root := rvApp(t)
		lsAdd(t, root, "ExamCard", "level: exam")
		lsAdd(t, root, "BasicsCard", "level: basics")
		fcReload(t, a)
		lsOpen(t, a)

		rvPress(t, a, vim.R('c'))
		lsTypeEnter(t, a, "level")
		rvSettle(t, a)

		for _, g := range []string{"exam", "basics"} {
			if lsLine(rvScreen(a), g) == "" {
				t.Errorf("after the group key level, the list shows no group %q:\n%s", g, rvScreen(a))
			}
		}
	})
}

// The group key stays after a restart.
func TestGroupKeyPersists(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "ExamCardP", "level: exam")
	lsAdd(t, root, "BasicsCardP", "level: basics")
	fcReload(t, a)
	lsOpen(t, a)

	rvPress(t, a, vim.R('c'))
	lsTypeEnter(t, a, "level")
	rvSettle(t, a)

	var raw map[string]any
	if err := json.Unmarshal(fcVaultBytes(t, root), &raw); err != nil {
		t.Fatal(err)
	}
	obj, _ := raw["flashcards"].(map[string]any)
	if obj["groupBy"] != "level" {
		t.Errorf("vault.json flashcards.groupBy = %v, want \"level\"", obj["groupBy"])
	}
	b := lsRestart(t, root)
	lsOpen(t, b)
	for _, g := range []string{"exam", "basics"} {
		if lsLine(rvScreen(b), g) == "" {
			t.Errorf("after a restart, the list shows no group %q:\n%s", g, rvScreen(b))
		}
	}
}

// The filter terms.
func TestListFilter(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "ThermoPlain", "field: thermodynamics")
	lsAdd(t, root, "ThermoExam", "field: thermodynamics\nlevel: exam")
	lsAdd(t, root, "BiologyPlain", "field: biology")
	fcReload(t, a)
	lsOpen(t, a)

	rvPress(t, a, vim.R('/'))
	lsTypeEnter(t, a, "field:Thermodynamics -level:exam")
	lsShowCards(t, a, "ThermoPlain")

	screen := rvScreen(a)
	if !strings.Contains(screen, "ThermoPlain") {
		t.Errorf("the filtered list does not show the matching card:\n%s", screen)
	}
	for _, bad := range []string{"ThermoExam", "BiologyPlain"} {
		if strings.Contains(screen, bad) {
			t.Errorf("the filtered list shows %q, which the filter excludes:\n%s", bad, screen)
		}
	}
}

// The default keys of the list.
func TestListDefaultKeys(t *testing.T) {
	setup := func(t *testing.T) (*App, string) {
		a, _, root := rvApp(t)
		lsAdd(t, root, "KeyCardOne", "field: physics")
		fcReload(t, a)
		lsOpen(t, a)
		rvPress(t, a, lsEnter)
		rvPress(t, a, vim.R('j')) // the card
		return a, root
	}
	t.Run("n opens the popup", func(t *testing.T) {
		a, _ := setup(t)
		rvPress(t, a, vim.R('n'))
		if _, ok := a.overlay.(*flashcardPopup); !ok {
			t.Errorf("n opened %T, want the new-card popup", a.overlay)
		}
	})
	t.Run("c opens the group key choice", func(t *testing.T) {
		a, _ := setup(t)
		rvPress(t, a, vim.R('c'))
		if _, ok := a.overlay.(*palette); !ok {
			t.Errorf("c opened %T, want a choice list", a.overlay)
		}
	})
	t.Run("slash opens the filter input", func(t *testing.T) {
		a, _ := setup(t)
		rvPress(t, a, vim.R('/'))
		if _, ok := a.overlay.(*prompt); !ok {
			t.Errorf("/ opened %T, want a filter input", a.overlay)
		}
	})
	t.Run("s opens the sort choice", func(t *testing.T) {
		a, _ := setup(t)
		rvPress(t, a, vim.R('s'))
		if a.overlay == nil {
			t.Error("s opened no sort choice")
		}
	})
	t.Run("e opens the card page", func(t *testing.T) {
		a, _ := setup(t)
		rvPress(t, a, vim.R('e'))
		if tab := a.activeTab(); tab == nil || tab.path != "flashcards/KeyCardOne.md" {
			t.Errorf("e opened the tab %+v, want flashcards/KeyCardOne.md", tab)
		}
	})
	t.Run("d moves the page to trash", func(t *testing.T) {
		a, root := setup(t)
		rvPress(t, a, vim.R('d'))
		lsConfirm(t, a)
		rvSettle(t, a)
		if _, err := os.Stat(filepath.Join(root, "flashcards", "KeyCardOne.md")); err == nil {
			t.Error("d left the page in the card folder")
		}
		if lsFindFile(t, root, "KeyCardOne.md", "trash") == "" {
			t.Error("d did not move the page to the trash")
		}
	})
}

// C chooses the group key, and the choice lists the keys of the cards.
func TestFlashcardsListCChoosesGroupKey(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "ChoiceCard", "field: physics\nlevel: exam")
	fcReload(t, a)
	lsOpen(t, a)

	rvPress(t, a, vim.R('c'))

	p, ok := a.overlay.(*palette)
	if !ok {
		t.Fatalf("c opened %T, want a choice list", a.overlay)
	}
	labels := []string{}
	for _, it := range p.items {
		labels = append(labels, strings.ToLower(it.label))
	}
	for _, want := range []string{"folder", "field", "level"} {
		found := false
		for _, l := range labels {
			if l == want {
				found = true
			}
		}
		if !found {
			t.Errorf("the group key choice lacks %q: %q", want, labels)
		}
	}
}

// G g goes to the first row, and the group key choice does not open.
func TestFlashcardsListGGJumpsToFirstRow(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "AlphaCardG", "field: alpha")
	lsAdd(t, root, "BravoCardG", "field: bravo")
	lsAdd(t, root, "CharlieCardG", "field: charlie")
	fcReload(t, a)
	lsOpen(t, a)
	lsKeys(t, a, "jj")

	lsKeys(t, a, "gg")

	if a.overlay != nil {
		t.Fatalf("g g opened %T, want no overlay", a.overlay)
	}
	rvPress(t, a, lsEnter)
	screen := rvScreen(a)
	if !strings.Contains(screen, "AlphaCardG") || strings.Contains(screen, "CharlieCardG") {
		t.Errorf("after g g, Enter did not show the cards of the first group:\n%s", screen)
	}
}

// Enter shows the cards of a group, and a second Enter hides them.
func TestEnterTogglesGroup(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "ToggleCardOne", "field: physics")
	fcReload(t, a)
	lsOpen(t, a)
	if strings.Contains(rvScreen(a), "ToggleCardOne") {
		t.Fatalf("the list shows the cards of a group before Enter:\n%s", rvScreen(a))
	}

	rvPress(t, a, lsEnter)
	if !strings.Contains(rvScreen(a), "ToggleCardOne") {
		t.Errorf("the first Enter did not show the cards:\n%s", rvScreen(a))
	}
	rvPress(t, a, lsEnter)
	if strings.Contains(rvScreen(a), "ToggleCardOne") {
		t.Errorf("the second Enter did not hide the cards:\n%s", rvScreen(a))
	}
}

// Enter on a card opens the card page.
func TestEnterOpensCard(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "OpenableCard", "field: physics")
	fcReload(t, a)
	lsOpen(t, a)
	rvPress(t, a, lsEnter)
	rvPress(t, a, vim.R('j'))

	rvPress(t, a, lsEnter)

	if tab := a.activeTab(); tab == nil || tab.path != "flashcards/OpenableCard.md" {
		t.Errorf("Enter on a card opened the tab %+v, want flashcards/OpenableCard.md", tab)
	}
}

// R reviews the selected group.
func TestRReviewsGroup(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "ThermoRevOne", "field: thermodynamics")
	lsAdd(t, root, "ThermoRevTwo", "field: thermodynamics")
	lsAdd(t, root, "ZooRevOne", "field: zoology")
	fcReload(t, a)
	lsOpen(t, a)

	rvPress(t, a, vim.R('r'))

	if a.activeReview() == nil {
		t.Fatalf("r started no review:\n%s", rvShown(a))
	}
	screen := rvScreen(a)
	if !strings.Contains(screen, "1 of 2") {
		t.Errorf("the review of one group does not show \"1 of 2\":\n%s", screen)
	}
	for i := 0; i < 2; i++ {
		if strings.Contains(rvScreen(a), "ZooRev") {
			t.Fatalf("the review shows a card of another group:\n%s", rvScreen(a))
		}
		rvPress(t, a, rvSpace(t))
		rvPress(t, a, vim.R('4'))
	}
}

// R reviews the filtered cards when a filter is active.
func TestRReviewsFilter(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "BioFilterRev", "field: biology")
	lsAdd(t, root, "PhysFilterRev", "field: physics")
	fcReload(t, a)
	lsOpen(t, a)
	rvPress(t, a, vim.R('/'))
	lsTypeEnter(t, a, "field:biology")

	rvPress(t, a, vim.R('r'))

	if a.activeReview() == nil {
		t.Fatalf("r started no review:\n%s", rvShown(a))
	}
	screen := rvScreen(a)
	if !strings.Contains(screen, "1 of 1") || !strings.Contains(screen, "BioFilterRev") {
		t.Errorf("the review does not hold only the biology card:\n%s", screen)
	}
	if strings.Contains(screen, "PhysFilterRev") {
		t.Errorf("the review shows a card that the filter excludes:\n%s", screen)
	}
}

// The list review action maps to v.
func TestRemappedReviewKey(t *testing.T) {
	a, _, root := rvApp(t)
	a.keymap = keymaps.NewResolver(map[string]string{"flashcards.listReview": "v"})
	lsAdd(t, root, "RemapRevOne", "field: physics")
	fcReload(t, a)
	lsOpen(t, a)

	rvPress(t, a, vim.R('r'))
	if a.activeReview() != nil {
		t.Fatal("r started a review after the remap to v")
	}
	rvPress(t, a, vim.R('v'))

	if a.activeReview() == nil {
		t.Fatalf("v started no review:\n%s", rvShown(a))
	}
	if !strings.Contains(rvScreen(a), "RemapRevOne") {
		t.Errorf("the review of the group does not show its card:\n%s", rvScreen(a))
	}
}

// The list filter maps to f, and the old key stops.
func TestRemappedFilterKey(t *testing.T) {
	a, _, root := rvApp(t)
	a.keymap = keymaps.NewResolver(map[string]string{"flashcards.listFilter": "f"})
	lsAdd(t, root, "RemapFilterOne", "field: physics")
	fcReload(t, a)
	lsOpen(t, a)

	rvPress(t, a, vim.R('/'))
	if a.overlay != nil {
		t.Fatalf("/ opened %T after the remap to f", a.overlay)
	}
	rvPress(t, a, vim.R('f'))

	if _, ok := a.overlay.(*prompt); !ok {
		t.Errorf("f opened %T, want the filter input", a.overlay)
	}
}

// lsHasTab tells whether the active pane has a tab with the path.
func lsHasTab(a *App, path string) bool {
	for _, p := range rvTabPaths(a) {
		if p == path {
			return true
		}
	}
	return false
}

func TestListColonOpensCommandLineAndBdClosesTab(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "ExListCard", "field: physics")
	fcReload(t, a)
	lsOpen(t, a)
	if !lsHasTab(a, tabFlashcards) {
		t.Fatalf("the list is not open: %v", rvTabPaths(a))
	}

	rvPress(t, a, vim.R(':'))
	if _, ok := a.overlay.(*exPrompt); !ok {
		t.Fatalf(": in the list opens no command line, overlay is %T", a.overlay)
	}
	lsTypeEnter(t, a, "bd")
	if lsHasTab(a, tabFlashcards) {
		t.Errorf(":bd does not close the list tab: %v", rvTabPaths(a))
	}
}

func TestListQuestionMarkOpensKeyHelp(t *testing.T) {
	a, _, root := rvApp(t)
	lsAdd(t, root, "HelpListCard", "field: physics")
	fcReload(t, a)
	lsOpen(t, a)

	rvPress(t, a, vim.R('?'))
	if _, ok := a.overlay.(*keyHelpOverlay); !ok {
		t.Errorf("? in the list opens no key help, overlay is %T", a.overlay)
	}
}

func TestReviewColonOpensCommandLineAndBdClosesTab(t *testing.T) {
	a, v, root := rvApp(t)
	rvAddDue(t, v, root, "ExReviewCard", "ex-review-1", "Front ex", "Back ex", rvNow.Add(-time.Hour))
	fcReload(t, a)
	rvStart(t, a, "")
	if !lsHasTab(a, tabFlashcardsReview) {
		t.Fatalf("the review is not open: %v", rvTabPaths(a))
	}

	rvPress(t, a, vim.R(':'))
	if _, ok := a.overlay.(*exPrompt); !ok {
		t.Fatalf(": in the review opens no command line, overlay is %T", a.overlay)
	}
	lsTypeEnter(t, a, "bd")
	if lsHasTab(a, tabFlashcardsReview) {
		t.Errorf(":bd does not close the review tab: %v", rvTabPaths(a))
	}
}

func TestReviewQuestionMarkOpensKeyHelp(t *testing.T) {
	a, v, root := rvApp(t)
	rvAddDue(t, v, root, "HelpReviewCard", "help-review-1", "Front h", "Back h", rvNow.Add(-time.Hour))
	fcReload(t, a)
	rvStart(t, a, "")

	rvPress(t, a, vim.R('?'))
	if _, ok := a.overlay.(*keyHelpOverlay); !ok {
		t.Errorf("? in the review opens no key help, overlay is %T", a.overlay)
	}
}
