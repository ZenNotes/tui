package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/flashcards"
	"github.com/ZenNotes/tui/internal/vault"
	"github.com/ZenNotes/tui/internal/vim"
)

// flashcardsNow is the clock of the review. Tests set it to a fixed time.
var flashcardsNow = time.Now

// reviewGrades lists the four grades with their names and their key ids, in
// the order that the review shows them.
var reviewGrades = []struct {
	grade flashcards.Grade
	name  string
	id    string
}{
	{flashcards.GradeAgain, "Again", "flashcards.reviewAgain"},
	{flashcards.GradeHard, "Hard", "flashcards.reviewHard"},
	{flashcards.GradeGood, "Good", "flashcards.reviewGood"},
	{flashcards.GradeEasy, "Easy", "flashcards.reviewEasy"},
}

// reviewGradedMsg is the result of the write of one grade.
type reviewGradedMsg struct {
	view  *flashcardsReviewView
	grade flashcards.Grade
	id    string
	err   error
}

// reviewUndoneMsg is the result of one undo.
type reviewUndoneMsg struct {
	view *flashcardsReviewView
	err  error
}

// reviewGradeRecord is one grade that the session holds, for the summary and
// for the position of the card.
type reviewGradeRecord struct {
	id    string
	grade flashcards.Grade
}

// flashcardsReviewView is the review of the cards that are due.
type flashcardsReviewView struct {
	v      *vault.Vault
	sess   *flashcards.Session
	sch    flashcards.Scheduler
	filter string
	total  int // the cards in the queue at the start

	cur      flashcards.DeckCard
	hasCur   bool
	front    string
	back     string
	cloze    bool
	revealed bool
	scroll   int

	pending  bool // a grade or an undo is in a write
	finished bool // no card is left
	ended    bool // the user pressed the end key

	records []reviewGradeRecord
	seen    map[string]int // the position of each card that has a grade

	nextDue time.Time // the earliest due time, for an empty queue
	hasNext bool
}

// reviewCardID names one card for the position count.
func reviewCardID(c flashcards.DeckCard) string { return c.Path + "#" + c.Key }

// openFlashcardsReview starts a review of the cards that match the filter.
// The caller has checked flashcardsGate. An empty filter takes every card.
func (a *App) openFlashcardsReview(filter string) {
	a.startFlashcardsReview(filter, func(deck flashcards.Deck) []flashcards.DeckCard {
		if filter == "" {
			return deck.Cards
		}
		return flashcards.FilterCards(deck, filter)
	})
}

// startFlashcardsReview starts a review of the cards that pick gives. The
// label is the text that the review shows as its filter.
func (a *App) startFlashcardsReview(filter string, pick func(flashcards.Deck) []flashcards.DeckCard) {
	v, err := backend.FlashcardVault(a.backend)
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	var raw map[string]any
	if a.idx != nil {
		raw = a.idx.settings.Raw
	}
	s, _ := flashcards.ParseSettings(raw)
	now := flashcardsNow()
	deck, err := flashcards.Scan(v, s, now)
	if err != nil {
		a.notifyError("zn cannot read the cards: " + err.Error())
		return
	}
	cards := pick(deck)
	queue, err := flashcards.BuildQueue(v, s, cards, now)
	if err != nil {
		a.notifyError("zn cannot build the review: " + err.Error())
		return
	}
	sch := flashcards.NewFSRS(s.FSRS)
	rv := &flashcardsReviewView{
		v: v, sch: sch, filter: filter, total: len(queue),
		sess: flashcards.NewSession(v, s, sch, queue),
		seen: map[string]int{},
	}
	if len(queue) == 0 {
		rv.finished = true
		for _, c := range cards {
			if c.Suspended || !c.HasState || !c.State.Due.After(now) {
				continue
			}
			if !rv.hasNext || c.State.Due.Before(rv.nextDue) {
				rv.nextDue, rv.hasNext = c.State.Due, true
			}
		}
	} else {
		rv.next(a)
	}
	pane := a.activePane
	if idx := pane.findTab(tabFlashcardsReview); idx >= 0 {
		// A new review replaces the review that is open.
		pane.tabs[idx].view = rv
		pane.active = idx
		a.focus = focusPane
		a.markSessionDirty()
		return
	}
	a.openVirtual(tabFlashcardsReview, func() view { return rv })
}

// activeReview gives the review view of the active tab, or nil.
func (a *App) activeReview() *flashcardsReviewView {
	if a.focus != focusPane {
		return nil
	}
	t := a.activeTab()
	if t == nil {
		return nil
	}
	rv, _ := t.view.(*flashcardsReviewView)
	return rv
}

func (v *flashcardsReviewView) title() string { return "Review" }

func (v *flashcardsReviewView) hint(a *App) string {
	return a.keysHint([]hintPair{
		{"flashcards.reviewShowBack", "show the back"},
		{"flashcards.reviewAgain|flashcards.reviewHard|flashcards.reviewGood|flashcards.reviewEasy", "grade"},
		{"flashcards.reviewUndo", "undo"},
		{"flashcards.reviewEdit", "edit"},
		{"key:Esc", "end"},
	})
}

// refresh reads the page of the shown card again. The index changes when the
// user saves the page in the editor. The review keeps the card.
func (v *flashcardsReviewView) refresh(a *App) {
	if !v.hasCur || v.pending {
		return
	}
	if reason := v.read(v.cur); reason != "" {
		v.skip(a, reason)
		v.next(a)
	}
}

// read reads the page of a card, and keeps the text of the card. It gives the
// reason when the card cannot show.
func (v *flashcardsReviewView) read(c flashcards.DeckCard) string {
	text, err := v.v.ReadCardPage(c.Path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "The page is deleted."
		}
		return "zn cannot read the page: " + err.Error()
	}
	pg := flashcards.ParsePage(c.Path, text)
	switch {
	case !pg.IsCard:
		return "The page is not a card page now."
	case pg.Problem != "":
		return "The page has a problem: " + pg.Problem
	case pg.Suspended:
		return "The page is suspended."
	}
	for _, card := range pg.Cards {
		if card.Key == c.Key {
			v.front, v.back = card.Front, card.Back
			v.cloze = strings.HasPrefix(c.Key, "c")
			return ""
		}
	}
	return "The card is not in the page now."
}

// skip drops the shown card from the session and tells the user.
func (v *flashcardsReviewView) skip(a *App, reason string) {
	_ = v.sess.Skip(flashcardsNow())
	a.notify("Card skipped. " + reason)
}

// next shows the next card of the session. It reads the page of each card
// first. It skips a card whose page is deleted or changed so that the card is
// gone.
func (v *flashcardsReviewView) next(a *App) {
	for {
		now := flashcardsNow()
		card, ok := v.sess.Show(now)
		if !ok {
			v.hasCur, v.finished = false, true
			return
		}
		if reason := v.read(card); reason != "" {
			v.skip(a, reason)
			continue
		}
		v.cur, v.hasCur, v.finished = card, true, false
		v.revealed, v.scroll = false, 0
		return
	}
}

// position gives the number of the shown card in the queue.
func (v *flashcardsReviewView) position() int {
	if n, ok := v.seen[reviewCardID(v.cur)]; ok {
		return n
	}
	return min(len(v.seen)+1, max(v.total, 1))
}

// handleKey reads the review keys. It reads them before the Vim leader, so
// Space shows the back.
func (v *flashcardsReviewView) handleKey(a *App, k vim.Key) bool {
	switch {
	case k.Is("esc"):
		v.endOrClose(a)
		return true
	case a.bound(k, "flashcards.reviewShowBack"):
		if v.hasCur && !v.ended {
			v.revealed = true
		}
		return true
	case a.bound(k, "flashcards.reviewUndo"):
		v.undo(a)
		return true
	case a.bound(k, "flashcards.reviewEdit"):
		if v.hasCur && !v.ended {
			a.openNote(v.cur.Path, true)
		}
		return true
	case k.Is("down"):
		v.scroll++
		return true
	case k.Is("up"):
		v.scroll = max(0, v.scroll-1)
		return true
	}
	for _, g := range reviewGrades {
		if a.bound(k, g.id) {
			v.grade(a, g.grade)
			return true
		}
	}
	// The command line and the key help work as in the other views.
	if a.listKeyAllowed(k) {
		switch {
		case a.bound(k, "nav.localEx"):
			a.openLocalEx()
			return true
		case k.IsRune('?'):
			a.openKeyHelp()
			return true
		}
	}
	return false
}

// endOrClose ends the review. A second press closes the tab.
func (v *flashcardsReviewView) endOrClose(a *App) {
	if v.ended || v.finished {
		if pane := a.activePane; pane != nil {
			if idx := pane.findTab(tabFlashcardsReview); idx >= 0 {
				a.closeTab(pane, idx)
			}
		}
		return
	}
	v.ended = true
	// The grades are on disk. The sidebar count needs a new scan.
	a.refreshIndex()
}

// grade writes one grade. A key that comes while a write runs does nothing.
func (v *flashcardsReviewView) grade(a *App, g flashcards.Grade) {
	if v.pending || v.ended || !v.hasCur || !v.revealed || v.sess.Busy() {
		return
	}
	v.pending = true
	now, sess, id := flashcardsNow(), v.sess, reviewCardID(v.cur)
	a.queue(func() tea.Msg {
		return reviewGradedMsg{view: v, grade: g, id: id, err: sess.Grade(g, now)}
	})
}

// finishGrade handles the result of the write of a grade.
func (v *flashcardsReviewView) finishGrade(a *App, m reviewGradedMsg) {
	v.pending = false
	if m.err != nil {
		if !errors.Is(m.err, flashcards.ErrBusy) {
			a.notifyError("The grade is not saved: " + m.err.Error())
		}
		return
	}
	v.records = append(v.records, reviewGradeRecord{id: m.id, grade: m.grade})
	if _, ok := v.seen[m.id]; !ok {
		v.seen[m.id] = len(v.seen) + 1
	}
	if v.ended {
		return
	}
	v.next(a)
	if v.finished {
		a.refreshIndex()
	}
}

// undo puts back the last grade. The card shows again.
func (v *flashcardsReviewView) undo(a *App) {
	if v.pending || v.ended || v.sess.Busy() {
		return
	}
	v.pending = true
	sess := v.sess
	a.queue(func() tea.Msg { return reviewUndoneMsg{view: v, err: sess.Undo()} })
}

// finishUndo handles the result of an undo.
func (v *flashcardsReviewView) finishUndo(a *App, m reviewUndoneMsg) {
	v.pending = false
	if m.err != nil {
		if errors.Is(m.err, flashcards.ErrNoCard) {
			a.notify("No grade to undo.")
		} else if !errors.Is(m.err, flashcards.ErrBusy) {
			a.notifyError("The undo is not saved: " + m.err.Error())
		}
		return
	}
	if n := len(v.records); n > 0 {
		last := v.records[n-1]
		v.records = v.records[:n-1]
		again := false
		for _, r := range v.records {
			if r.id == last.id {
				again = true
			}
		}
		if !again {
			delete(v.seen, last.id)
		}
	}
	if !v.ended {
		v.next(a)
	}
}

// --- display ---

func (v *flashcardsReviewView) render(a *App, w, h int, focused bool) string {
	th := a.theme
	head := " Review"
	if v.filter != "" {
		head += " · " + v.filter
	}
	header := []string{padRight(th.Title.Render(head), w), ""}
	if v.hasCur && !v.ended {
		header[0] = padRight(th.Title.Render(head)+th.Muted.Render(fmt.Sprintf("   %d of %d", v.position(), max(v.total, 1))), w)
		return v.renderCard(a, w, h, header)
	}
	lines := append(header, v.summaryLines(a, w)...)
	return fitBlock(strings.Join(lines, "\n"), w, h)
}

// renderCard draws the front, and after Space the back with the four grades.
func (v *flashcardsReviewView) renderCard(a *App, w, h int, header []string) string {
	th := a.theme
	text := func(s string) []string {
		out := []string{}
		for _, r := range a.renderPreviewLines(s, max(w-2, 10)) {
			out = append(out, padRight(" "+r.text, w))
		}
		return out
	}
	body := text(v.front)
	bottom := []string{}
	if v.revealed {
		if v.cloze {
			body = text(v.back)
		} else {
			body = append(body, "", padRight(" "+th.Muted.Render(strings.Repeat("╌", max(min(w-2, 40), 1))), w), "")
			body = append(body, text(v.back)...)
		}
		bottom = append(bottom, "")
		now := flashcardsNow()
		var cur flashcards.CardState
		if v.cur.HasState {
			cur = v.cur.State
		}
		for _, g := range reviewGrades {
			when := "?"
			if next, _, err := v.sch.Next(cur, g.grade, now); err == nil {
				when = reviewInterval(next.Due.Sub(now))
			}
			key := a.keyOf(g.id)
			bottom = append(bottom, padRight(fmt.Sprintf("   %s  %s  %s", th.KeyHint.Render(padRight(key, 3)), th.Base.Render(padRight(g.name, 6)), th.Muted.Render(when)), w))
		}
	} else {
		bottom = append(bottom, "", padRight(" "+th.Muted.Render(a.keyOf("flashcards.reviewShowBack")+" shows the back"), w))
	}
	room := max(h-len(header)-len(bottom), 1)
	start := min(v.scroll, max(len(body)-room, 0))
	v.scroll = start
	end := min(start+room, len(body))
	shown := append([]string{}, body[start:end]...)
	for len(shown) < room {
		shown = append(shown, "")
	}
	lines := append(append(header, shown...), bottom...)
	return fitBlock(strings.Join(lines, "\n"), w, h)
}

// summaryLines gives the screen for a review with no card to show.
func (v *flashcardsReviewView) summaryLines(a *App, w int) []string {
	th := a.theme
	if v.total == 0 {
		lines := []string{" " + th.Base.Render("No cards are due.")}
		if v.hasNext {
			now := flashcardsNow()
			lines = append(lines, " "+th.Muted.Render(fmt.Sprintf("Next card due: %s (%s)",
				v.nextDue.In(now.Location()).Format("2006-01-02 15:04"), reviewIn(v.nextDue.Sub(now)))))
		} else {
			lines = append(lines, " "+th.Muted.Render("No card has a due time."))
		}
		return lines
	}
	title := "Review finished."
	if v.ended {
		title = "Review ended."
	}
	counts := map[flashcards.Grade]int{}
	for _, r := range v.records {
		counts[r.grade]++
	}
	lines := []string{
		" " + th.Base.Render(title),
		" " + th.Base.Render(fmt.Sprintf("Cards graded: %d", len(v.records))),
		"",
	}
	for _, g := range reviewGrades {
		lines = append(lines, "   "+th.Base.Render(padRight(g.name, 6))+th.Muted.Render(fmt.Sprint(counts[g.grade])))
	}
	lines = append(lines, "", " "+th.Muted.Render("Esc closes the review."))
	return lines
}

// reviewInterval writes a time span for a grade choice: "10 min", "4 d".
func reviewInterval(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d min", max(int((d+30*time.Second)/time.Minute), 1))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h", int((d+30*time.Minute)/time.Hour))
	}
	days := int((d + 12*time.Hour) / (24 * time.Hour))
	switch {
	case days < 31:
		return fmt.Sprintf("%d d", days)
	case days < 365:
		return fmt.Sprintf("%d mo", (days+15)/30)
	}
	return fmt.Sprintf("%d y", (days+182)/365)
}

// reviewIn writes the time until a due point: "in 3 days".
func reviewIn(d time.Duration) string {
	plural := func(n int, unit string) string {
		if n == 1 {
			return fmt.Sprintf("in 1 %s", unit)
		}
		return fmt.Sprintf("in %d %ss", n, unit)
	}
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return plural(int(d/time.Minute), "minute")
	case d < 24*time.Hour:
		return plural(int(d/time.Hour), "hour")
	}
	return plural(int(d/(24*time.Hour)), "day")
}
