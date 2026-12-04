package tui

import (
	"fmt"
	"path"
	"strings"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/flashcards"
	"github.com/ZenNotes/tui/internal/vim"
)

// The flashcards list. It shows the cards in groups, then the pages that are
// not cards, then the pages that have a problem.

type fcRowKind int

const (
	fcRowGroup fcRowKind = iota
	fcRowCard
	fcRowNotCards
	fcRowProblems
	fcRowPage    // a page under "Not a card"
	fcRowProblem // a page under "Problems"
)

// fcRow is one row of the list.
type fcRow struct {
	kind  fcRowKind
	key   string // the key of the group that holds the row
	name  string // the group name
	group flashcards.Group
	card  flashcards.DeckCard
	path  string // the page path of a card, a page or a problem
	text  string // the count of a header, or the reason of a problem
}

const (
	fcNotCardsKey = "\x00notcards"
	fcProblemsKey = "\x00problems"
)

// flashcardsView is the list view of the cards.
type flashcardsView struct {
	list     listCursor
	rows     []fcRow
	open     map[string]bool // the groups that show their cards
	filter   string
	sortKey  string
	groupKey string
	height   int
}

func (v *flashcardsView) title() string { return "Flashcards" }

func (v *flashcardsView) hint(a *App) string {
	return a.keysHint([]hintPair{
		{"flashcards.listOpen", "show or open"},
		{"flashcards.listNew", "new"},
		{"flashcards.listReview", "review"},
		{"flashcards.listFilter", "filter"},
		{"flashcards.listGroupKey", "group key"},
		{"flashcards.listSort", "sort"},
		{"flashcards.listEdit", "edit"},
		{"flashcards.listTrash", "trash"},
		{"key:F2", "actions"},
	})
}

// settings gives the flashcards settings of the open vault.
func (v *flashcardsView) settings(a *App) flashcards.Settings {
	var raw map[string]any
	if a.idx != nil {
		raw = a.idx.settings.Raw
	}
	s, _ := flashcards.ParseSettings(raw)
	return s
}

// refresh builds the rows again from the deck of the index. The cursor stays
// on the same row when the row still exists.
func (v *flashcardsView) refresh(a *App) {
	if v.open == nil {
		v.open = map[string]bool{}
	}
	var keep fcRow
	had := v.list.cursor < len(v.rows)
	if had {
		keep = v.rows[v.list.cursor]
	}
	v.groupKey = v.settings(a).GroupBy
	v.rows = nil
	if a.idx == nil || a.idx.deck == nil {
		v.list.clamp(0)
		return
	}
	deck := *a.idx.deck
	if v.filter != "" {
		deck.Cards = flashcards.FilterCards(deck, v.filter)
	}
	grouping := flashcards.GroupCards(deck, v.groupKey, flashcardsNow())
	for _, g := range grouping.Groups {
		key := strings.ToLower(g.Name)
		v.rows = append(v.rows, fcRow{kind: fcRowGroup, key: key, name: g.Name, group: g})
		if !v.open[key] {
			continue
		}
		for _, c := range flashcards.SortCards(deck, g.Cards, v.sortKey) {
			v.rows = append(v.rows, fcRow{kind: fcRowCard, key: key, name: g.Name, card: c, path: c.Path})
		}
	}
	if n := len(a.idx.deck.NotCards); n > 0 && v.filter == "" {
		v.rows = append(v.rows, fcRow{kind: fcRowNotCards, key: fcNotCardsKey, name: "Not a card", text: fmt.Sprint(n)})
		if v.open[fcNotCardsKey] {
			for _, p := range a.idx.deck.NotCards {
				v.rows = append(v.rows, fcRow{kind: fcRowPage, key: fcNotCardsKey, path: p})
			}
		}
	}
	if n := len(a.idx.deck.Problems); n > 0 && v.filter == "" {
		v.rows = append(v.rows, fcRow{kind: fcRowProblems, key: fcProblemsKey, name: "Problems", text: fmt.Sprint(n)})
		if v.open[fcProblemsKey] {
			for _, p := range a.idx.deck.Problems {
				v.rows = append(v.rows, fcRow{kind: fcRowProblem, key: fcProblemsKey, path: p.Path, text: p.Reason})
			}
		}
	}
	if had {
		for i, r := range v.rows {
			if r.kind == keep.kind && r.key == keep.key && r.path == keep.path && r.card.Key == keep.card.Key {
				v.list.cursor = i
				break
			}
		}
	}
	v.list.clamp(len(v.rows))
}

func (v *flashcardsView) selected() *fcRow {
	if v.list.cursor < len(v.rows) {
		return &v.rows[v.list.cursor]
	}
	return nil
}

// pageTitle gives the title of a page: its file name without the extension.
func pageTitle(p string) string {
	return strings.TrimSuffix(path.Base(strings.ReplaceAll(p, `\`, "/")), ".md")
}

func (v *flashcardsView) render(a *App, w, h int, focused bool) string {
	th := a.theme
	header := " " + th.Title.Render("Flashcards") + th.Muted.Render("  group key: "+v.groupKey)
	if v.sortKey != "" {
		header += th.Muted.Render(" · sort: " + v.sortKey)
	}
	if v.filter != "" {
		header += th.Muted.Render(" · filter: ") + th.Tag.Render(v.filter)
	}
	lines := []string{padRight(header, w)}
	v.height = max(1, h-1)
	v.list.ensureVisible(v.height)
	if len(v.rows) == 0 {
		msg := "No cards yet. Press " + a.keyOf("flashcards.listNew") + " to make one."
		if v.filter != "" {
			msg = "No card matches the filter."
		}
		lines = append(lines, "", padRight(" "+th.Muted.Render(msg), w))
	}
	for i := v.list.scroll; i < len(v.rows) && len(lines) < h; i++ {
		plain, styled := v.rowText(a, v.rows[i], w)
		if focused && i == v.list.cursor {
			lines = append(lines, th.BorderFocus.Render("▍")+th.SelectedFocus.Render(padRight(plain, w-1)))
		} else {
			lines = append(lines, padRight(" "+styled, w))
		}
	}
	return fitBlock(strings.Join(lines, "\n"), w, h)
}

// rowText gives the text of a row, once without styles and once with styles.
func (v *flashcardsView) rowText(a *App, r fcRow, w int) (string, string) {
	th := a.theme
	arrow := func(open bool) string {
		if open {
			return "▾ "
		}
		return "▸ "
	}
	switch r.kind {
	case fcRowGroup:
		counts := fmt.Sprintf("%d new  %d due  %d total", r.group.New, r.group.Due, r.group.Total)
		name := truncateCells(r.name, max(w-cellWidth(counts)-8, 8))
		gap := strings.Repeat(" ", max(2, w-cellWidth(name)-cellWidth(counts)-6))
		return arrow(v.open[r.key]) + name + gap + counts, th.Bold.Render(arrow(v.open[r.key])+name) + gap + th.Muted.Render(counts)
	case fcRowNotCards, fcRowProblems:
		s := arrow(v.open[r.key]) + r.name + "  " + r.text
		return s, th.Bold.Render(arrow(v.open[r.key])+r.name) + th.Muted.Render("  "+r.text)
	case fcRowCard:
		title := pageTitle(r.card.Path)
		if r.card.Key != "front" {
			title += " · " + r.card.Key
		}
		state := "new"
		switch {
		case r.card.Suspended:
			state = "suspended"
		case r.card.HasState:
			state = "due " + r.card.State.Due.In(flashcardsNow().Location()).Format("2006-01-02")
		}
		title = truncateCells(title, max(w-cellWidth(state)-8, 8))
		gap := strings.Repeat(" ", max(2, w-cellWidth(title)-cellWidth(state)-8))
		return "    " + title + gap + state, "    " + th.Base.Render(title) + gap + th.Muted.Render(state)
	case fcRowPage:
		s := "    " + truncateCells(pageTitle(r.path), max(w-8, 8))
		return s, th.Base.Render(s)
	}
	s := "    " + truncateCells(pageTitle(r.path)+": "+r.text, max(w-8, 8))
	return s, th.Base.Render(s)
}

func (v *flashcardsView) handleKey(a *App, k vim.Key) bool {
	if a.listNav(&v.list, k, len(v.rows), v.height) {
		return true
	}
	if !a.listKeyAllowed(k) {
		return false
	}
	id, pending := a.resolveAction(k, "flashcards.listOpen", "flashcards.listNew", "flashcards.listGroupKey", "flashcards.listFilter", "flashcards.listSort", "flashcards.listEdit", "flashcards.listTrash", "flashcards.listReview", "nav.localEx")
	if pending {
		return true
	}
	switch id {
	case "flashcards.listOpen":
		v.activate(a)
	case "flashcards.listEdit":
		if r := v.selected(); r != nil && r.path != "" {
			a.openNote(r.path, true)
		}
	case "flashcards.listNew":
		v.newCard(a)
	case "flashcards.listGroupKey":
		v.chooseGroupKey(a)
	case "flashcards.listFilter":
		a.promptFor("Filter flashcards", v.filter, "key:value terms · -key:value removes cards · empty clears", func(a *App, s string) {
			v.filter = strings.TrimSpace(s)
			v.list.cursor = 0
			v.refresh(a)
		})
	case "flashcards.listSort":
		v.chooseSort(a)
	case "flashcards.listTrash":
		v.trash(a)
	case "flashcards.listReview":
		v.review(a)
	case "nav.localEx":
		a.openLocalEx()
	default:
		if !k.IsRune('?') {
			return false
		}
		a.openKeyHelp()
	}
	return true
}

// activate is Enter: it shows or hides a group, and it opens a page.
func (v *flashcardsView) activate(a *App) {
	r := v.selected()
	if r == nil {
		return
	}
	switch r.kind {
	case fcRowGroup, fcRowNotCards, fcRowProblems:
		v.open[r.key] = !v.open[r.key]
		v.refresh(a)
	default:
		a.openNote(r.path, true)
	}
}

// chooseGroupKey lists the keys that the cards can group by.
func (v *flashcardsView) chooseGroupKey(a *App) {
	if a.idx == nil || a.idx.deck == nil {
		return
	}
	var items []paletteItem
	for _, k := range flashcards.GroupKeys(*a.idx.deck) {
		items = append(items, paletteItem{label: k, id: k})
	}
	a.overlay = &palette{title: "Group key", placeholder: "Key", items: items, filtered: items, onSelect: func(a *App, it paletteItem) {
		if err := a.saveFlashcardSetting("groupBy", it.id); err != nil {
			a.notifyError(err.Error())
			return
		}
		v.open = map[string]bool{}
		v.list.cursor = 0
		a.refreshIndex()
	}}
}

// chooseSort lists the sort orders of the cards in a group.
func (v *flashcardsView) chooseSort(a *App) {
	items := []paletteItem{{label: "due", id: "due"}, {label: "title", id: "title"}}
	if a.idx != nil && a.idx.deck != nil {
		for _, k := range flashcards.GroupKeys(*a.idx.deck) {
			items = append(items, paletteItem{label: k, id: k})
		}
	}
	a.overlay = &palette{title: "Sort the cards by", placeholder: "Key", items: items, filtered: items, onSelect: func(a *App, it paletteItem) {
		v.sortKey = it.id
		v.refresh(a)
	}}
}

// newCard opens the creation popup. The fields come from the active filter,
// or else from the selected group.
func (v *flashcardsView) newCard(a *App) {
	var fields []flashcards.Field
	if v.filter != "" {
		for _, term := range strings.Fields(v.filter) {
			key, value, ok := strings.Cut(term, ":")
			if !ok || strings.HasPrefix(key, "-") || value == "" || !flashcards.IsFieldKey(strings.ToLower(key)) {
				continue
			}
			fields = append(fields, flashcards.Field{Key: strings.ToLower(key), Value: value})
		}
	} else if r := v.selected(); r != nil && (r.kind == fcRowGroup || r.kind == fcRowCard) &&
		r.name != flashcards.NoFieldGroup && flashcards.IsFieldKey(strings.ToLower(v.groupKey)) {
		fields = append(fields, flashcards.Field{Key: strings.ToLower(v.groupKey), Value: r.name})
	}
	a.openFlashcardPopupWith(fields)
}

// review starts a review of the filtered cards, or of the selected group.
func (v *flashcardsView) review(a *App) {
	if ok, err := a.flashcardsGate(); err != nil || !ok {
		if err != nil {
			a.notifyError(err.Error())
		}
		return
	}
	if v.filter != "" {
		a.openFlashcardsReview(v.filter)
		return
	}
	r := v.selected()
	if r == nil || (r.kind != fcRowGroup && r.kind != fcRowCard) {
		a.notify("Select a group to review.")
		return
	}
	name, key := r.name, v.groupKey
	a.startFlashcardsReview(key+":"+name, func(deck flashcards.Deck) []flashcards.DeckCard {
		for _, g := range flashcards.GroupCards(deck, key, flashcardsNow()).Groups {
			if strings.EqualFold(g.Name, name) {
				return g.Cards
			}
		}
		return nil
	})
}

// trash moves the selected page to the trash after a question. The state of
// the card stays.
func (v *flashcardsView) trash(a *App) {
	r := v.selected()
	if r == nil || r.path == "" || r.kind == fcRowProblem {
		return
	}
	p := r.path
	a.confirm("Move \""+pageTitle(p)+"\" to the trash?", func() {
		fv, err := backend.FlashcardVault(a.backend)
		if err != nil {
			a.notifyError(err.Error())
			return
		}
		if buf, ok := a.buffers[p]; ok {
			if err := a.saveBuffer(buf); err != nil {
				a.notifyError(err.Error())
				return
			}
		}
		if _, err := fv.TrashCardPage(p); err != nil {
			a.notifyError(err.Error())
			return
		}
		a.dropNote(p)
		a.notify("Moved to the trash.")
		a.refreshIndex()
	})
}

// actions opens the menu of the selected row.
func (v *flashcardsView) actions(a *App) {
	r := v.selected()
	if r == nil || r.path == "" {
		a.showMenu("Flashcards", []menuItem{
			{key: "n", label: "New card", run: func(a *App) { v.newCard(a) }},
			{key: "c", label: "Group key", run: func(a *App) { v.chooseGroupKey(a) }},
			{key: "s", label: "Sort", run: func(a *App) { v.chooseSort(a) }},
		})
		return
	}
	p := r.path
	a.showMenu(pageTitle(p), []menuItem{
		{key: "o", label: "Open", run: func(a *App) { a.openNote(p, true) }},
		{key: "r", label: "Rename", run: func(a *App) { v.rename(a, p) }},
		{key: "m", label: "Move to inbox", run: func(a *App) { v.moveToInbox(a, p) }},
		{key: "d", label: "Move to trash", run: func(a *App) { v.trash(a) }},
	})
}

func (v *flashcardsView) rename(a *App, p string) {
	a.promptFor("Rename page", pageTitle(p), "New title", func(a *App, title string) {
		title = strings.TrimSpace(title)
		if title == "" || title == pageTitle(p) {
			return
		}
		fv, err := backend.FlashcardVault(a.backend)
		if err != nil {
			a.notifyError(err.Error())
			return
		}
		if buf, ok := a.buffers[p]; ok {
			if err := a.saveBuffer(buf); err != nil {
				a.notifyError(err.Error())
				return
			}
		}
		next, err := fv.RenameCardPage(p, title)
		if err != nil {
			a.notifyError(err.Error())
			return
		}
		a.repointNote(p, next)
		a.notify("Renamed.")
		a.refreshIndex()
	})
}

func (v *flashcardsView) moveToInbox(a *App, p string) {
	fv, err := backend.FlashcardVault(a.backend)
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	if buf, ok := a.buffers[p]; ok {
		if err := a.saveBuffer(buf); err != nil {
			a.notifyError(err.Error())
			return
		}
	}
	if _, err := fv.MoveCardPageToInbox(p); err != nil {
		a.notifyError(err.Error())
		return
	}
	a.dropNote(p)
	a.notify("Moved to the inbox.")
	a.refreshIndex()
}
