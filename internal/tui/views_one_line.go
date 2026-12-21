package tui

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ZenNotes/tui/internal/termsafe"
	"github.com/ZenNotes/tui/internal/vault"
	"github.com/ZenNotes/tui/internal/vim"
)

// The One line a day page: a date, a line, and the last couple of lines before
// it. While a line is typed there is only the date and the line. Older lines
// have a page of their own, looking back, so that writing never happens in
// front of them; it is in views_one_line_lookback.go.

type oneLineField int

const (
	oneLineNoField oneLineField = iota
	oneLineText
	oneLinePlaceField
)

// Where finishing a line goes when it was opened from somewhere else.
type oneLineOrigin int

const (
	oneLineFromDay oneLineOrigin = iota
	oneLineFromToday
	oneLineFromLookBack
)

const (
	oneLineAutosave = 600 * time.Millisecond
	oneLineRetry    = 2 * time.Second
	oneLineRetryMax = 30 * time.Second
	oneLineWidth    = 76
)

// oneLineDraft is what was typed for a day and is not in its note yet.
type oneLineDraft struct {
	// before is the stored line the typing started from.
	before, text string
	// clock is when a new line was started, for a line about that same day.
	clock string
	// place is nil while a written line's own place stands.
	place *string
}

type oneLineView struct {
	name   string
	loaded bool
	today  string
	day    string

	days   map[string]string
	stamps map[string]vault.OneLineStamp
	order  []string
	// readErr names a year note that could not be read.
	readErr string
	// sources says which text days and stamps were read from.
	sources map[string]oneLineSource

	pending map[string]*oneLineDraft
	// out is the write on its way: there is one at a time. again is set when
	// a line became due behind it, and tried holds the days the round is done
	// with.
	out   *oneLineWrite
	again bool
	tried map[string]bool
	// failed is the day whose line could not be written, and why.
	failed    string
	failedErr error
	retries   int
	saveSeq   int
	// unlisted is set once a write has changed notes the index has not seen.
	unlisted bool

	field oneLineField
	line  textInput
	place textInput
	// placeTyped is set once the place itself was changed on this day.
	placeTyped bool
	// writing hides everything but the date and the line, from the first key
	// typed until the line is finished.
	writing bool
	// lookSaving is set when Look back was opened with a line still being saved,
	// at the day lookedAt.
	lookSaving bool
	lookedAt   string
	// settling is set from Enter or Esc until the line is saved.
	settling bool
	// wanted takes the line as soon as the vault has loaded.
	wanted bool
	origin oneLineOrigin

	// at is the line being read while looking back, "" on the writing page.
	at string
}

// oneLineSource is one version of a year note's text.
type oneLineSource struct {
	body  string
	buf   *noteBuffer
	edits int
}

func newOneLineView() *oneLineView {
	today := oneLineNow().Format(isoDate)
	return &oneLineView{name: vault.OneLineDefaultFolder, today: today, day: today, pending: map[string]*oneLineDraft{}, tried: map[string]bool{}}
}

func (v *oneLineView) title() string { return v.name }

func (v *oneLineView) hint(a *App) string {
	if v.writing {
		return ""
	}
	hint := a.keysHint(v.hintPairs(a))
	if !a.prefs.VimMode && v.field == oneLineNoField {
		hint += " · F2 actions"
	}
	return hint
}

func (v *oneLineView) hintPairs(a *App) []hintPair {
	vimMode := a.prefs.VimMode
	pick := func(withVim, without string) string {
		if vimMode {
			return withVim
		}
		return without
	}
	switch {
	case v.field != oneLineNoField:
		return []hintPair{{"key:Enter", "finish"}, {"key:Tab", map[bool]string{true: "line", false: "place"}[v.field == oneLinePlaceField]}}
	case v.at != "":
		return []hintPair{{pick("nav.moveDown|nav.moveUp", "key:↑/↓"), "line"}, {pick("nav.moveLeft|nav.moveRight", "key:←/→"), "month"}, {pick("key:H/L", "key:PgDn/PgUp"), "year"}, {"key:Enter", "edit"}, {"key:Esc", "today"}}
	}
	write := "write"
	if v.text(v.day) != "" {
		write = "edit"
	}
	pairs := []hintPair{{"key:Enter", write}, {"key:Tab", "place"}, {pick("nav.moveLeft|nav.moveRight", "key:←/→"), "day"}, {pick("key:t", "key:Home"), "today"}}
	if vimMode {
		pairs = append(pairs, hintPair{"key:b", "look back"})
	}
	return pairs
}

// refresh takes in the vault as the index has it now.
func (v *oneLineView) refresh(a *App) {
	if a.idx != nil {
		v.name = a.oneLineName()
	}
	v.sync(a)
}

// sync rereads the year notes whose text changed. A note open in a tab is read
// from there, edits not saved yet included, since that is what is written to.
func (v *oneLineView) sync(a *App) {
	if a.idx == nil || a.idx.oneLine == nil {
		return
	}
	dir := a.oneLineDir()
	sources := map[string]oneLineSource{}
	readErr := ""
	for rel, note := range a.idx.oneLine.notes {
		if _, ok := oneLineYearNote(rel, dir); !ok {
			continue
		}
		if note.err != nil {
			readErr = termsafe.Line(rel + ": " + note.err.Error())
		}
		sources[rel] = oneLineSource{body: note.body}
	}
	for rel, buf := range a.buffers {
		if _, ok := oneLineYearNote(rel, dir); ok && !buf.loading && buf.loadErr == nil {
			sources[rel] = oneLineSource{buf: buf, edits: buf.ed.Version()}
		}
	}
	v.readErr = readErr
	if v.loaded && sameSources(sources, v.sources) {
		return
	}
	v.days, v.stamps = map[string]string{}, map[string]vault.OneLineStamp{}
	for rel, source := range sources {
		year, _ := oneLineYearNote(rel, dir)
		body := source.body
		if source.buf != nil {
			body = source.buf.ed.Text()
		}
		days, stamps := vault.ParseOneLines(body, year)
		for iso, text := range days {
			v.days[iso] = text
		}
		for iso, stamp := range stamps {
			v.stamps[iso] = stamp
		}
	}
	v.sources = sources
	v.order = vault.OneLineOrder(v.days)
	first := !v.loaded
	v.loaded = true
	// A line taken out elsewhere while it was read: go to one still there.
	if v.at != "" && v.days[v.at] == "" {
		v.at = vault.OneLineLookBackFrom(v.order, v.at)
	}
	// The field shows the stored line, except while it holds something newer.
	if v.field != oneLineNoField && v.pending[v.day] == nil {
		if vault.NormalizeOneLine(v.line.String()) != v.days[v.day] {
			v.line = newTextInput(v.days[v.day])
		}
		if !v.placeTyped && v.place.String() != v.shownPlace() {
			v.place = newTextInput(v.shownPlace())
		}
	}
	if first && v.wanted {
		v.takeToday()
	}
}

func sameSources(a, b map[string]oneLineSource) bool {
	if len(a) != len(b) {
		return false
	}
	for rel, source := range a {
		if known, ok := b[rel]; !ok || known != source {
			return false
		}
	}
	return true
}

// text is a day's line as the page shows it: typed, or else stored.
func (v *oneLineView) text(iso string) string {
	if d := v.pending[iso]; d != nil {
		return vault.NormalizeOneLine(d.text)
	}
	return v.days[iso]
}

func (v *oneLineView) stamp(iso string) vault.OneLineStamp {
	stamp := v.stamps[iso]
	if d := v.pending[iso]; d != nil {
		if stamp.Time == "" {
			stamp.Time = d.clock
		}
		if d.place != nil {
			stamp.Place = vault.NormalizeOneLinePlace(*d.place)
		}
	}
	return stamp
}

// shownPlace is the place a day starts with. A new line for today takes the
// place of the last line written on its own day, which is the one with a time.
func (v *oneLineView) shownPlace() string {
	if d := v.pending[v.day]; d != nil && d.place != nil {
		return *d.place
	}
	if v.days[v.day] != "" {
		return v.stamps[v.day].Place
	}
	if v.day != v.today {
		return ""
	}
	for _, iso := range v.order {
		if iso < v.today && v.stamps[iso].Time != "" {
			return v.stamps[iso].Place
		}
	}
	return ""
}

// --- moving ---

func shiftIso(iso string, by int) string {
	day, _ := vault.OneLineDay(iso)
	return day.AddDate(0, 0, by).Format(isoDate)
}

func (v *oneLineView) openToday(a *App) {
	v.goTo(a, v.today)
	v.takeToday()
}

// takeToday puts the cursor in today's line when it is still to be written.
func (v *oneLineView) takeToday() {
	v.wanted = !v.loaded
	if v.loaded && v.at == "" && v.day == v.today && v.text(v.day) == "" {
		v.write(oneLineText)
	}
}

// goTo shows a day's page, but none still to come: only one that has a line,
// written in a time zone ahead of this one. A line that could not be
// written is kept, and every page says so.
func (v *oneLineView) goTo(a *App, iso string) bool {
	v.today = oneLineNow().Format(isoDate)
	if iso > v.today && v.days[iso] == "" {
		return false
	}
	v.finish(a)
	v.at, v.day, v.origin, v.wanted, v.lookSaving = "", iso, oneLineFromDay, false, false
	return true
}

// write lifts the day's line into the field.
func (v *oneLineView) write(field oneLineField) {
	if !v.loaded {
		v.wanted = true
		return
	}
	if v.field == oneLineNoField {
		text := v.days[v.day]
		if d := v.pending[v.day]; d != nil {
			text = d.text
		}
		v.line, v.place, v.placeTyped = newTextInput(text), newTextInput(v.shownPlace()), false
	}
	v.field = field
}

// edit opens another day's line, to come back here when it is done.
func (v *oneLineView) edit(a *App, iso string) {
	origin := oneLineFromToday
	switch {
	case v.at != "":
		origin = oneLineFromLookBack
	case iso == v.day:
		origin = v.origin
	case v.day != v.today:
		origin = oneLineFromDay
	}
	if v.goTo(a, iso) {
		v.origin = origin
		v.write(oneLineText)
	}
}

func (v *oneLineView) lookBack(a *App) {
	v.finish(a)
	v.origin, v.wanted = oneLineFromDay, false
	v.showLookBack()
	// The line just finished joins the list when it is saved.
	v.lookSaving, v.lookedAt = v.out != nil, v.at
}

func (v *oneLineView) showLookBack() {
	if len(v.order) > 0 {
		v.at = vault.OneLineLookBackFrom(v.order, v.day)
	}
}

// followToday moves a page left on today along when the day changes, unless
// its line is still being typed.
func (v *oneLineView) followToday() {
	today := oneLineNow().Format(isoDate)
	if today == v.today {
		return
	}
	if v.day == v.today && v.pending[v.day] == nil && !v.writing {
		wasOpen := v.field
		v.day, v.field = today, oneLineNoField
		v.today = today
		if wasOpen != oneLineNoField {
			v.write(wasOpen)
		}
	}
	v.today = today
}

// --- writing ---

// typed records what the fields hold as the day's unsaved line.
func (v *oneLineView) typed(a *App) {
	d := v.pending[v.day]
	if d == nil {
		d = &oneLineDraft{before: v.days[v.day]}
		if now := oneLineNow(); d.before == "" && now.Format(isoDate) == v.day {
			d.clock = now.Format("15:04")
		}
		v.pending[v.day] = d
	}
	d.text = v.line.String()
	if place := v.place.String(); v.placeTyped || d.before == "" {
		d.place = &place
	}
	v.writing, v.settling, v.retries = true, false, 0
	v.saveSeq++
	a.queueOneLineSave(v.saveSeq, oneLineAutosave)
}

// save starts a round of writing every unsaved line, one at a time and off the
// Update loop. What is typed meanwhile stays, on top of what was stored.
func (v *oneLineView) save(a *App) {
	if v.out != nil {
		v.again = true
		return
	}
	clear(v.tried)
	v.proceed(a)
}

// proceed writes the next line, or ends the round when there is none.
func (v *oneLineView) proceed(a *App) {
	finished := v.field == oneLineNoField || v.settling
	if v.start(a, finished) {
		return
	}
	v.rest(a, finished)
	if v.failedErr != nil && v.retries == 1 && !a.oneLineFocused() {
		a.notifyError(v.failure(v.failedErr))
	}
}

// flush writes every unsaved line and waits for it.
func (v *oneLineView) flush(a *App) error {
	if v.again = v.out != nil; !v.again {
		clear(v.tried)
	}
	for v.out != nil || v.start(a, true) {
		v.take(a)
	}
	v.rest(a, true)
	return v.failedErr
}

// start sends one unsaved line on its way, and is false when this round has
// none left. Until the line is finished an empty one is left alone: it is being
// typed again, not taken out.
func (v *oneLineView) start(a *App, finished bool) bool {
	for _, iso := range slices.Sorted(maps.Keys(v.pending)) {
		d := v.pending[iso]
		empty := vault.NormalizeOneLine(d.text) == ""
		if v.tried[iso] || empty && !finished && iso == v.day {
			continue
		}
		if empty && v.days[iso] == "" {
			v.saved(iso)
			continue
		}
		w, err := a.newOneLineWrite(iso, *d)
		if err != nil {
			v.notSaved(iso, err)
			continue
		}
		v.out = w
		go func() {
			w.result = w.run(context.Background())
			close(w.done)
		}()
		a.queue(func() tea.Msg {
			<-w.done
			return oneLineSavedMsg{w}
		})
		return true
	}
	return false
}

// take settles the write that is out, waiting for it when it is not done.
func (v *oneLineView) take(a *App) {
	w := v.out
	<-w.done
	again := v.again
	v.out, v.again = nil, false
	a.takeOneLineWrite(w)
	if w.result.err != nil {
		v.notSaved(w.iso, w.result.err)
		return
	}
	v.unlisted = true
	d, stored := v.pending[w.iso], w.result.stored
	if d.text == w.draft.text && samePlace(d.place, w.draft.place) {
		v.saved(w.iso)
		if w.iso == v.day && v.field != oneLineNoField && stored != vault.NormalizeOneLine(d.text) {
			v.line = newTextInput(stored)
		}
		return
	}
	text := vault.RebaseOneLine(w.draft.text, stored, d.text)
	if w.iso == v.day && v.field != oneLineNoField {
		added := len([]rune(text)) - len(v.line.runes)
		v.line = textInput{runes: []rune(text), cursor: v.line.cursor + added}
	}
	d.before, d.text = stored, text
	// Taken out and typed again: a new line, with a time of its own.
	if now := oneLineNow(); stored == "" && d.clock == "" && now.Format(isoDate) == w.iso {
		d.clock = now.Format("15:04")
	}
	if v.failed == w.iso {
		v.failed, v.failedErr = "", nil
	}
	// The newer text has a pause of its own to wait for, or is already due.
	v.tried[w.iso] = !again
}

func samePlace(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

func (v *oneLineView) saved(iso string) {
	delete(v.pending, iso)
	if v.failed == iso {
		v.failed, v.failedErr = "", nil
	}
}

func (v *oneLineView) notSaved(iso string, err error) {
	v.failed, v.failedErr, v.tried[iso] = iso, err, true
}

// rest ends a round: what failed is tried again later, and a finished line
// takes its place in the list.
func (v *oneLineView) rest(a *App, finished bool) {
	v.sync(a)
	if v.failedErr != nil {
		v.settling = false
		v.saveSeq++
		a.queueOneLineSave(v.saveSeq, min(oneLineRetry<<min(v.retries, 4), oneLineRetryMax))
		v.retries++
		return
	}
	v.retries = 0
	if v.lookSaving && v.at == v.lookedAt {
		v.showLookBack()
	}
	v.lookSaving = false
	if finished && v.unlisted {
		v.unlisted = false
		a.refreshIndex()
	}
	if v.settling {
		v.settled(a)
	}
}

// autosave is a timer started by a key or a failed write. Only the latest
// one counts.
func (v *oneLineView) autosave(a *App, seq int) {
	if seq == v.saveSeq {
		v.save(a)
	}
}

// finish ends the typing and saves it, without going anywhere.
func (v *oneLineView) finish(a *App) {
	v.writing, v.settling, v.field = false, false, oneLineNoField
	v.save(a)
}

// settle is Enter or Esc: the line is done, and takes its place in the list
// once it is saved. With keep, the field stays open until then.
func (v *oneLineView) settle(a *App, keep bool) {
	if !keep {
		v.writing, v.field = false, oneLineNoField
	}
	v.settling = true
	v.save(a)
}

func (v *oneLineView) settled(a *App) {
	origin := v.origin
	v.writing, v.settling, v.field, v.origin = false, false, oneLineNoField, oneLineFromDay
	switch origin {
	case oneLineFromLookBack:
		v.at = vault.OneLineLookBackFrom(v.order, v.day)
		if v.at == "" {
			v.goTo(a, v.today)
		}
	case oneLineFromToday:
		v.openToday(a)
	}
}

// failure says which line is not in the vault yet.
func (v *oneLineView) failure(err error) string {
	// A failed write names the temporary file it was making, which says
	// nothing to a person.
	var file *fs.PathError
	if errors.As(err, &file) {
		err = file.Err
	}
	reason := termsafe.Line(err.Error())
	if v.failed == v.day && v.at == "" {
		return "This line isn't saved yet: " + reason
	}
	day, _ := vault.OneLineDay(v.failed)
	return "The line for " + day.Format("January 2") + " isn't saved yet: " + reason
}

// --- keys ---

// takesText is true while keys are typed into the page.
func (v *oneLineView) takesText() bool { return v.field != oneLineNoField }

func (v *oneLineView) handleKey(a *App, k vim.Key) bool {
	v.sync(a)
	switch {
	case v.field != oneLineNoField:
		return v.fieldKey(a, k)
	case v.at != "":
		return v.lookBackKey(a, k)
	}
	switch {
	case k.Is("enter"):
		v.write(oneLineText)
	case k.Is("tab"):
		v.write(oneLinePlaceField)
	case k.Is("left"):
		v.goTo(a, shiftIso(v.day, -1))
	case k.Is("right"):
		v.goTo(a, shiftIso(v.day, 1))
	case k.Is("home"):
		v.goTo(a, v.today)
	case !a.listKeyAllowed(k):
		return false
	default:
		id, pending := a.resolveAction(k, "nav.moveLeft", "nav.moveRight", "nav.openResult", "nav.contextMenu", "nav.localEx")
		switch {
		case pending:
		case id == "nav.moveLeft":
			v.goTo(a, shiftIso(v.day, -1))
		case id == "nav.moveRight":
			v.goTo(a, shiftIso(v.day, 1))
		case id == "nav.openResult" || k.IsRune('i') || k.IsRune('a'):
			v.write(oneLineText)
		case k.IsRune('t'):
			v.goTo(a, v.today)
		case k.IsRune('b'):
			v.lookBack(a)
		default:
			return v.commonKey(a, k, id)
		}
	}
	return true
}

// commonKey is what both pages share.
func (v *oneLineView) commonKey(a *App, k vim.Key, id string) bool {
	switch {
	case id == "nav.contextMenu":
		v.menu(a)
	case id == "nav.localEx":
		a.openLocalEx()
	case k.IsRune('?'):
		a.openKeyHelp()
	default:
		return false
	}
	return true
}

func (v *oneLineView) fieldKey(a *App, k vim.Key) bool {
	input := &v.line
	if v.field == oneLinePlaceField {
		input = &v.place
	}
	switch {
	case k.Is("enter"):
		// A place with no line yet: on to the line.
		if v.field == oneLinePlaceField && strings.TrimSpace(v.line.String()) == "" && v.days[v.day] == "" {
			v.field = oneLineText
			return true
		}
		v.settle(a, true)
		return true
	case k.Is("esc") || k.IsCtrl('c'):
		v.settle(a, false)
		return true
	case k.Is("tab"):
		v.field = oneLineText + oneLinePlaceField - v.field
		return true
	case k.Is("down"):
		v.field = oneLinePlaceField
		return true
	case k.Is("up"):
		v.field = oneLineText
		return true
	}
	// A paste may hold line breaks, and a day has one line.
	if k.Printable() && (k.Rune == '\n' || k.Rune == '\r' || k.Rune == '\t') {
		k.Rune = ' '
	}
	before := input.String()
	if !input.handle(k) {
		return false
	}
	if input.String() != before {
		v.placeTyped = v.placeTyped || v.field == oneLinePlaceField
		v.typed(a)
	}
	return true
}

func (v *oneLineView) menu(a *App) {
	items := []menuItem{}
	add := func(key, label string, run func(a *App)) {
		items = append(items, menuItem{key: key, label: label, run: run})
	}
	if v.at != "" {
		add("e", "Edit this line", func(a *App) { v.edit(a, v.at) })
	} else {
		if v.text(v.day) == "" {
			add("e", "Write", func(a *App) { v.write(oneLineText) })
		} else {
			add("e", "Edit", func(a *App) { v.write(oneLineText) })
		}
		add("l", "Place", func(a *App) { v.write(oneLinePlaceField) })
		if len(v.order) > 0 {
			add("b", "Look back", v.lookBack)
		}
		add("p", "Previous day", func(a *App) { v.goTo(a, shiftIso(v.day, -1)) })
		if v.day < v.today {
			add("n", "Next day", func(a *App) { v.goTo(a, shiftIso(v.day, 1)) })
		}
	}
	if v.at != "" || v.day != v.today {
		add("t", "Today", func(a *App) { v.goTo(a, v.today) })
	}
	if a.canRenameOneLine() {
		add("r", "Rename", func(a *App) { a.renameOneLinePrompt() })
	}
	a.showMenu(v.name, items)
}

// --- the page ---

// oneLineHit is a part of the page that answers to a click. x is the column
// inside it.
type oneLineHit struct {
	x, y, w, h int
	run        func(a *App, x, y int)
}

type oneLinePage struct {
	lines  []string
	hits   []oneLineHit
	cursor cursorState
	left   int
}

func (p *oneLinePage) add(line string) {
	p.lines = append(p.lines, strings.Repeat(" ", p.left)+line)
}

func (p *oneLinePage) hit(y, w, h int, run func(a *App, x, y int)) {
	p.hits = append(p.hits, oneLineHit{x: p.left, y: y, w: w, h: h, run: run})
}

func (v *oneLineView) render(a *App, w, h int, _ bool) string {
	return fitBlock(strings.Join(v.page(a, w, h).lines, "\n"), w, h)
}

func (v *oneLineView) page(a *App, w, h int) *oneLinePage {
	v.sync(a)
	width := max(1, min(w-min(4, w/20), oneLineWidth))
	p := &oneLinePage{left: max(0, (w-width)/2)}
	if v.at != "" {
		v.lookBackPage(a, p, width, h)
	} else {
		v.dayPage(a, p, width, h)
	}
	return p
}

func (v *oneLineView) dayPage(a *App, p *oneLinePage, width, h int) {
	th := a.theme
	for range min(5, max(1, h/7)) {
		p.add("")
	}
	day, _ := vault.OneLineDay(v.day)
	heading := day.Format("Monday, January 2")
	if v.day[:4] != v.today[:4] {
		heading = day.Format("Monday, January 2, 2006")
	}
	p.add(th.Dim.Render(heading))
	p.add("")
	settled := v.field == oneLineNoField && v.text(v.day) != ""
	switch {
	case !v.loaded:
	case settled:
		done := "This day is written."
		if v.day == v.today {
			done = "Today is written."
		}
		if v.pending[v.day] == nil {
			p.add(th.Muted.Render(done))
		}
	default:
		v.fieldLines(a, p, width)
	}
	v.failureLines(a, p, width)
	if v.writing || !v.loaded {
		return
	}
	listed := []string{}
	if settled {
		listed = append(listed, v.day)
	}
	for _, iso := range v.order {
		if iso < v.day && v.text(iso) != "" && len(listed) < 2+boolInt(settled) {
			listed = append(listed, iso)
		}
	}
	if len(listed) > 0 {
		p.add("")
		p.add("")
		rows := oneLineRows(a, v, listed, width, 0, v.agoLabel)
		for i, row := range rows.rows {
			if i > 0 {
				p.add("")
			}
			style := th.Dim
			if row.iso == v.day {
				style = th.Base
			}
			p.hit(len(p.lines), width, len(row.lines), func(a *App, _, _ int) { v.edit(a, row.iso) })
			for _, line := range rows.draw(th, row, th.Muted, style) {
				p.add(line)
			}
		}
	}
	links := []string{}
	if len(v.order) > 0 {
		links = append(links, "Look back")
	}
	if v.day != v.today {
		links = append(links, "Today")
	}
	if len(links) == 0 {
		return
	}
	p.add("")
	p.add("")
	v.linkLine(a, p, links)
}

// linkLine draws the page's few words that can be clicked.
func (v *oneLineView) linkLine(a *App, p *oneLinePage, links []string) {
	x, y := p.left, len(p.lines)
	drawn := []string{}
	for _, link := range links {
		run := func(a *App, _, _ int) { v.goTo(a, v.today) }
		if link == "Look back" {
			run = func(a *App, _, _ int) { v.lookBack(a) }
		}
		p.hits = append(p.hits, oneLineHit{x: x, y: y, w: cellWidth(link), h: 1, run: run})
		x += cellWidth(link) + 3
		drawn = append(drawn, a.theme.Muted.Render(link))
	}
	p.add(strings.Join(drawn, "   "))
}

// fieldLines draws the line and the place under it, and places the cursor.
func (v *oneLineView) fieldLines(a *App, p *oneLinePage, width int) {
	th := a.theme
	line, place := v.line, v.place
	if v.field == oneLineNoField {
		line, place = newTextInput(""), newTextInput(v.shownPlace())
	}
	prompt := "One line about this day"
	if v.day == v.today {
		prompt = "One line about today"
	}
	draw := func(field oneLineField, in textInput, prompt string, style lipgloss.Style) {
		top := len(p.lines)
		text := []rune(termsafe.Line(in.String()))
		segs := wrapLine(text, width)
		if len(text) == 0 {
			p.add(th.Muted.Render(truncateCells(prompt, width)))
		} else {
			for _, s := range segs {
				p.add(style.Render(string(text[s.start:s.end])))
			}
		}
		if v.field == field {
			row, col := 0, len([]rune(termsafe.Line(string(in.runes[:in.cursor]))))
			for row < len(segs)-1 && col >= segs[row].end {
				row++
			}
			x := cellWidth(string(text[segs[row].start:min(col, len(text))]))
			p.cursor = cursorState{visible: true, x: p.left + min(x, width-1), y: top + row, shape: cursorShapeBar}
		}
		p.hit(top, width, len(segs), func(a *App, x, y int) {
			v.write(field)
			at := &v.line
			if field == oneLinePlaceField {
				at = &v.place
			}
			if y < len(segs) && len(text) == len(at.runes) {
				at.cursor = segs[y].start
				for cells := 0; at.cursor < segs[y].end; at.cursor++ {
					if cells += runeWidth(text[at.cursor]); cells > x {
						break
					}
				}
			}
		})
	}
	draw(oneLineText, line, prompt, th.Bold)
	draw(oneLinePlaceField, place, "Add a place", th.Dim)
}

func (v *oneLineView) failureLines(a *App, p *oneLinePage, width int) {
	problems := []string{}
	if v.failedErr != nil {
		problems = append(problems, v.failure(v.failedErr))
	}
	if v.readErr != "" {
		problems = append(problems, "Could not read "+v.readErr)
	}
	for _, problem := range problems {
		p.add("")
		text := []rune(problem)
		for _, s := range wrapLine(text, width) {
			p.add(a.theme.StatusError.Render(string(text[s.start:s.end])))
		}
	}
}

// agoLabel is what to call a day already behind us, seen from today.
func (v *oneLineView) agoLabel(iso string) string {
	day, _ := vault.OneLineDay(iso)
	switch {
	case iso == v.today:
		return "Today"
	case iso == shiftIso(v.today, -1):
		return "Yesterday"
	case iso < v.today && iso > shiftIso(v.today, -7):
		return day.Format("Monday")
	case iso[:4] == v.today[:4]:
		return day.Format("Jan 2")
	}
	return day.Format("Jan 2, 2006")
}

// clockLabel shows a stored HH:MM in the time format the app uses.
func (a *App) clockLabel(clock string) string {
	at, err := time.Parse("15:04", clock)
	if err != nil || a.prefs.TimeFormat != "12h" {
		return clock
	}
	return at.Format("3:04 PM")
}

func (a *App) stampLabel(stamp vault.OneLineStamp) string {
	clock := a.clockLabel(stamp.Time)
	place := truncateCells(termsafe.Line(stamp.Place), 24-cellWidth(clock)-1)
	return strings.TrimSpace(place + " " + clock)
}

// --- rows of lines ---

type oneLineRow struct {
	iso, label, stamp string
	lines             []string
}

// oneLineTable is a set of rows sharing their columns: the day, the text, and
// at the far right where and when. On a narrow page there is no room for the
// last column, which then goes under the text.
type oneLineTable struct {
	rows                  []oneLineRow
	labelW, textW, stampW int
	under                 bool
}

const oneLineGap = 3

// oneLineRows lays out the lines of isos. stampW is the least width of the last
// column.
func oneLineRows(a *App, v *oneLineView, isos []string, width, stampW int, label func(iso string) string) oneLineTable {
	t := oneLineTable{rows: make([]oneLineRow, 0, len(isos)), stampW: stampW}
	for _, iso := range isos {
		row := oneLineRow{iso: iso, label: label(iso), stamp: a.stampLabel(v.stamp(iso))}
		t.labelW, t.stampW = max(t.labelW, cellWidth(row.label)), max(t.stampW, cellWidth(row.stamp))
		t.rows = append(t.rows, row)
	}
	t.textW = width - t.labelW - oneLineGap
	if t.stampW > 0 {
		if beside := t.textW - t.stampW - oneLineGap; beside >= 28 {
			t.textW = beside
		} else {
			t.under = true
		}
	}
	t.textW = max(1, t.textW)
	for i := range t.rows {
		row := &t.rows[i]
		text := []rune(termsafe.Line(v.text(row.iso)))
		for _, s := range wrapLine(text, t.textW) {
			row.lines = append(row.lines, strings.TrimRight(string(text[s.start:s.end]), " "))
		}
		if t.under && row.stamp != "" {
			row.lines = append(row.lines, truncateCells(row.stamp, t.textW))
		}
	}
	return t
}

func (t oneLineTable) draw(th Theme, row oneLineRow, label, text lipgloss.Style) []string {
	out := []string{}
	for i, line := range row.lines {
		name, style := "", text
		if i == 0 {
			name = row.label
		}
		if t.under && row.stamp != "" && i == len(row.lines)-1 {
			style = th.Muted
		}
		drawn := label.Render(padRight(name, t.labelW+oneLineGap)) + style.Render(padRight(line, t.textW))
		if i == 0 && !t.under && row.stamp != "" {
			drawn += strings.Repeat(" ", oneLineGap+t.stampW-cellWidth(row.stamp)) + th.Muted.Render(row.stamp)
		}
		out = append(out, drawn)
	}
	return out
}

// --- cursor and mouse ---

func (v *oneLineView) pageCursor(a *App, p *pane) cursorState {
	if v.field == oneLineNoField {
		return cursorState{}
	}
	rc := a.contentRect(p)
	c := v.page(a, rc.w, rc.h).cursor
	if c.y >= rc.h {
		return cursorState{}
	}
	c.x, c.y = c.x+rc.x, c.y+rc.y
	return c
}

func (v *oneLineView) click(a *App, p *pane, x, y int, m tea.MouseMsg, _ bool) {
	rc := a.contentRect(p)
	for _, h := range v.page(a, rc.w, rc.h).hits {
		if x < h.x || x >= h.x+h.w || y < h.y || y >= h.y+h.h {
			continue
		}
		if m.Button == tea.MouseButtonRight {
			break
		}
		h.run(a, x-h.x, y-h.y)
		return
	}
	if m.Button == tea.MouseButtonRight {
		v.menu(a)
	} else if v.field != oneLineNoField && v.text(v.day) != "" {
		v.settle(a, true) // clicking the empty page also says the line is done
	}
}

func (v *oneLineView) scrollBy(_ *App, delta int) {
	for range max(delta, -delta) {
		if v.at != "" {
			v.at = vault.StepOneLine(v.order, v.at, vault.OneLineByLine, delta > 0)
		}
	}
}
