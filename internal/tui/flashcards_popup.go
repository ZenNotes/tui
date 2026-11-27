package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/flashcards"
	"github.com/ZenNotes/tui/internal/termsafe"
	"github.com/ZenNotes/tui/internal/vim"
)

// The creation popup for a new card. It has three steps: Type, Content and
// Fields. Ctrl+S saves the card from any step.

type popupStep int

const (
	popupType popupStep = iota
	popupContent
	popupFields
)

// popupFocus is the input that has the focus in the Content step.
type popupFocus int

const (
	focusFront popupFocus = iota
	focusBack
	focusText
)

// popupEditorRows is the height of the Back and Text editors.
const popupEditorRows = 6

var popupStepNames = []string{"Type", "Content", "Fields"}

// flashcardTypeOrder is the order of the card types when no card was saved.
var flashcardTypeOrder = []string{"basic", "reversed", "cloze"}

type flashcardPopup struct {
	step     popupStep
	focus    popupFocus
	cardType string // the chosen type, empty until a type is chosen

	// The Type step.
	filter     textInput
	typeCursor int
	typeOrder  []string

	// The Content step.
	front textInput
	back  *vim.Editor
	text  *vim.Editor

	// The Fields step. The input is a stub that keeps the chosen fields.
	fields     []flashcards.Field
	fieldInput textInput

	saving    bool
	saved     bool
	savedPath string
	cur       cursorState
}

// flashcardCreatedMsg is the result of the write that a save starts.
type flashcardCreatedMsg struct {
	popup *flashcardPopup
	rel   string
	err   error
	edit  bool
}

// openFlashcardPopup opens the creation popup. It does nothing when the
// feature is off or the vault is on a server.
func (a *App) openFlashcardPopup() {
	ok, err := a.flashcardsGate()
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	if !ok {
		return
	}
	p := &flashcardPopup{step: popupType}
	first := a.flashcardLastType
	if first == "" {
		first = "basic"
	}
	p.typeOrder = []string{first}
	for _, t := range flashcardTypeOrder {
		if t != first {
			p.typeOrder = append(p.typeOrder, t)
		}
	}
	p.resetContent(a)
	a.overlay = p
}

// newPopupEditor makes an empty editor. It starts in insert mode when Vim
// mode is on.
func (a *App) newPopupEditor() *vim.Editor {
	ed := vim.New("", a.editorOptions(), vim.Hooks{})
	ed.SetViewport(popupEditorRows)
	if a.prefs.VimMode {
		ed.HandleKey(vim.R('i'))
	}
	return ed
}

// resetContent clears the three content inputs. The fields stay.
func (p *flashcardPopup) resetContent(a *App) {
	p.front = newTextInput("")
	p.back = a.newPopupEditor()
	p.text = a.newPopupEditor()
}

func (p *flashcardPopup) fieldCursor() cursorState { return p.cur }

// filteredTypes gives the card types that match the text of the Type input.
func (p *flashcardPopup) filteredTypes() []string {
	q := strings.ToLower(strings.TrimSpace(p.filter.String()))
	out := []string{}
	for _, t := range p.typeOrder {
		if q == "" || strings.Contains(t, q) {
			out = append(out, t)
		}
	}
	return out
}

// highlightedType gives the type that the Type list shows as selected.
func (p *flashcardPopup) highlightedType() string {
	list := p.filteredTypes()
	if p.typeCursor < 0 || p.typeCursor >= len(list) {
		return ""
	}
	return list[p.typeCursor]
}

// hasContent tells if the popup holds anything that Esc would lose.
func (p *flashcardPopup) hasContent() bool {
	return strings.TrimSpace(p.front.String()) != "" ||
		strings.TrimSpace(p.back.Text()) != "" ||
		strings.TrimSpace(p.text.Text()) != "" ||
		len(p.fields) > 0
}

// draft gives the card that the inputs describe.
func (p *flashcardPopup) draft() flashcards.Draft {
	return flashcards.Draft{
		Type:   p.cardType,
		Front:  p.front.String(),
		Back:   p.back.Text(),
		Text:   p.text.Text(),
		Fields: append([]flashcards.Field{}, p.fields...),
	}
}

// contentFocus gives the first input of the Content step for the chosen type.
func (p *flashcardPopup) contentFocus() popupFocus {
	if p.cardType == "cloze" {
		return focusText
	}
	return focusFront
}

// focusedEditor gives the editor that has the focus, or nil.
func (p *flashcardPopup) focusedEditor() *vim.Editor {
	if p.step != popupContent {
		return nil
	}
	switch p.focus {
	case focusBack:
		return p.back
	case focusText:
		return p.text
	}
	return nil
}

func (p *flashcardPopup) enterTypeStep() {
	p.step = popupType
	p.filter = newTextInput("")
	p.typeCursor = 0
	for i, t := range p.typeOrder {
		if t == p.cardType {
			p.typeCursor = i
		}
	}
}

func (p *flashcardPopup) enterContentStep() {
	p.step = popupContent
	p.focus = p.contentFocus()
}

func (p *flashcardPopup) handleKey(a *App, k vim.Key) {
	if p.saving {
		return // one write at a time
	}
	if p.saved {
		p.handleSavedKey(a, k)
		return
	}
	switch {
	case k.IsCtrl('s'):
		p.save(a, false)
		return
	case k.IsCtrl('e'):
		p.save(a, true)
		return
	case k.IsCtrl('c'):
		p.cancel(a)
		return
	}
	switch p.step {
	case popupType:
		p.typeKey(a, k)
	case popupContent:
		p.contentKey(a, k)
	default:
		p.fieldsKey(a, k)
	}
}

// cancel closes the popup. It asks first when the popup holds content.
func (p *flashcardPopup) cancel(a *App) {
	if !p.hasContent() {
		a.overlay = nil
		return
	}
	a.confirm("Discard this card? (y/n)", func() { a.overlay = nil })
	if c, ok := a.overlay.(*confirmDialog); ok {
		c.onNo = func() { a.overlay = p }
	}
}

func (p *flashcardPopup) handleSavedKey(a *App, k vim.Key) {
	switch {
	case k.Is("esc") || k.IsCtrl('c'):
		a.overlay = nil
	case k.Is("enter"):
		p.saved = false
		p.savedPath = ""
		p.resetContent(a)
		p.enterContentStep()
	}
}

func (p *flashcardPopup) typeKey(a *App, k vim.Key) {
	list := p.filteredTypes()
	switch {
	case k.Is("esc"):
		p.cancel(a)
	case k.Is("enter"):
		if t := p.highlightedType(); t != "" {
			p.cardType = t
			p.enterContentStep()
		}
	case k.Is("down") || k.IsCtrl('n') || k.IsCtrl('j') || k.Is("tab"):
		if len(list) > 0 {
			p.typeCursor = (p.typeCursor + 1) % len(list)
		}
	case k.Is("up") || k.IsCtrl('p') || k.IsCtrl('k') || k.Is("shift+tab"):
		if len(list) > 0 {
			p.typeCursor = (p.typeCursor - 1 + len(list)) % len(list)
		}
	default:
		if p.filter.handle(k) {
			p.typeCursor = 0
		}
	}
}

func (p *flashcardPopup) contentKey(a *App, k vim.Key) {
	ed := p.focusedEditor()
	// Esc leaves the Vim modes first. It closes the popup only from normal mode.
	if k.Is("esc") && (ed == nil || !a.prefs.VimMode || ed.Mode() == vim.ModeNormal) {
		p.cancel(a)
		return
	}
	switch {
	case k.Is("tab"):
		p.step, p.focus = popupFields, focusFront
		return
	case k.Is("shift+tab"):
		if p.focus == focusBack {
			p.focus = focusFront
			return
		}
		p.enterTypeStep()
		return
	}
	if ed == nil { // the Front input
		switch {
		case k.Is("enter"):
			p.focus = focusBack
		default:
			p.front.handle(k)
		}
		return
	}
	if a.prefs.VimMode && a.bound(k, "flashcards.makeCloze") && p.makeCloze(ed) {
		return
	}
	ed.HandleKey(k)
}

// makeCloze wraps the Vim visual selection in the next free cloze mark. It
// gives false when the editor has no character-wise or line-wise selection.
func (p *flashcardPopup) makeCloze(ed *vim.Editor) bool {
	start, end, mode, ok := ed.VisualRange()
	if !ok || (mode != vim.ModeVisual && mode != vim.ModeVisualLine) {
		return false
	}
	lines := ed.Lines()
	offset := func(line, col int) int {
		n := 0
		for i := 0; i < line && i < len(lines); i++ {
			n += len(lines[i]) + 1
		}
		if line >= len(lines) {
			return n
		}
		runes := []rune(lines[line])
		col = max(0, min(col, len(runes)))
		return n + len(string(runes[:col]))
	}
	text := ed.Text()
	next := flashcards.MakeCloze(text, offset(start.Line, start.Col), offset(end.Line, end.Col+1))
	ed.HandleKey(vim.KeyEsc)
	if next == text {
		return true
	}
	ed.ReplaceText(next)
	// Go on in insert mode, after the closing braces of the new mark. The mark
	// adds "{{cN::" before the selection and "}}" after it.
	last := end.Col + 2
	if start.Line == end.Line {
		last = end.Col + len([]rune(next)) - len([]rune(text))
	}
	ed.SetCursor(vim.Pos{Line: end.Line, Col: last})
	ed.HandleKey(vim.R('a'))
	return true
}

func (p *flashcardPopup) fieldsKey(a *App, k vim.Key) {
	switch {
	case k.Is("esc"):
		p.cancel(a)
	case k.Is("shift+tab"):
		p.step = popupContent
		if p.cardType == "cloze" {
			p.focus = focusText
		} else {
			p.focus = focusBack
		}
	default:
		p.fieldInput.handle(k)
	}
}

// save checks the card and starts the write. A part that is not valid shows
// the message and gets the focus. The write runs in a queued command.
func (p *flashcardPopup) save(a *App, edit bool) {
	if p.saving || p.saved {
		return
	}
	if p.step == popupType {
		if t := p.highlightedType(); t != "" {
			p.cardType = t
		}
	}
	if p.cardType == "" {
		p.cardType = "basic"
	}
	draft := p.draft()
	if _, _, err := flashcards.Compose(draft); err != nil {
		a.notifyError(err.Error())
		p.focusFailing(draft)
		return
	}
	v, err := backend.FlashcardVault(a.backend)
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	p.saving = true
	a.queue(func() tea.Msg {
		rel, err := flashcards.Create(v, draft)
		return flashcardCreatedMsg{popup: p, rel: rel, err: err, edit: edit}
	})
}

// focusFailing moves the focus to the input that Compose refused.
func (p *flashcardPopup) focusFailing(d flashcards.Draft) {
	switch {
	case d.Type == "cloze":
		p.step, p.focus = popupContent, focusText
	case strings.TrimSpace(d.Front) == "":
		p.step, p.focus = popupContent, focusFront
	case strings.TrimSpace(d.Back) == "":
		p.step, p.focus = popupContent, focusBack
	default:
		p.step = popupFields
	}
}

// finishSave handles the result of the write.
func (p *flashcardPopup) finishSave(a *App, m flashcardCreatedMsg) {
	p.saving = false
	if m.err != nil {
		a.notifyError("The card is not saved: " + m.err.Error())
		return
	}
	a.flashcardLastType = p.cardType
	a.refreshIndex()
	if m.edit {
		if a.overlay == p {
			a.overlay = nil
		}
		a.openNote(m.rel, true)
		return
	}
	p.saved = true
	p.savedPath = m.rel
}

func (p *flashcardPopup) render(a *App, w, h int) string {
	th := a.theme
	width := min(w-4, max(50, w*2/3))
	inner := width - 2

	parts := make([]string, len(popupStepNames))
	for i, n := range popupStepNames {
		if popupStep(i) == p.step && !p.saved {
			parts[i] = th.KeyHint.Render(n)
		} else {
			parts[i] = th.Muted.Render(n)
		}
	}
	title := th.OverlayTitle.Render("New flashcard") + "  " + strings.Join(parts, th.Muted.Render(" › "))
	lines := []string{title}
	titleH := lipgloss.Height(lipgloss.NewStyle().Width(inner).Render(title))
	p.cur = cursorState{}
	// at gives the cursor for a column and a row of the body.
	at := func(col, row int) cursorState { return a.fieldAt(col, titleH+row) }

	switch {
	case p.saved:
		lines = append(lines,
			th.Dim.Render(truncateCells("Card saved: "+p.savedPath, inner)),
			"",
			th.KeyHint.Render("Enter")+th.Dim.Render("  Add another card with the same fields"),
			th.KeyHint.Render("Esc")+th.Dim.Render("    Close"),
		)
	case p.step == popupType:
		lines = append(lines, p.renderType(a, inner, at)...)
	case p.step == popupContent:
		lines = append(lines, p.renderContent(a, inner, at)...)
	default:
		lines = append(lines, p.renderFields(a, inner, at)...)
	}
	if p.saving {
		lines = append(lines, th.Muted.Render("Saving the card…"))
	}
	return th.Overlay.Width(width).Render(strings.Join(lines, "\n"))
}

func (p *flashcardPopup) renderType(a *App, inner int, at func(col, row int) cursorState) []string {
	th := a.theme
	prompt := "› "
	fieldW := inner - lipgloss.Width(prompt)
	lines := []string{prompt + p.filter.render(fieldW)}
	p.cur = at(lipgloss.Width(prompt)+p.filter.cell(fieldW), 0)
	if p.filter.String() == "" {
		lines[0] = prompt + " " + th.Muted.Render(padRight("Card type", inner-3))
	}
	lines = append(lines, th.Muted.Render(strings.Repeat("─", inner)))
	list := p.filteredTypes()
	if len(list) == 0 {
		lines = append(lines, th.Muted.Render(padRight("No matches", inner)))
	}
	for i, t := range list {
		row := "  " + t
		if i == p.typeCursor {
			row = th.SelectedFocus.Render(padRight("▸ "+t, inner))
		}
		lines = append(lines, padRight(row, inner))
	}
	lines = append(lines, th.Muted.Render("Enter: choose · Ctrl+S: save · Esc: cancel"))
	return lines
}

func (p *flashcardPopup) renderContent(a *App, inner int, at func(col, row int) cursorState) []string {
	th := a.theme
	var lines []string
	label := func(name string, on bool) string {
		if on {
			return th.KeyHint.Render(name)
		}
		return th.Muted.Render(name)
	}
	editor := func(ed *vim.Editor, focused bool) {
		ed.SetViewport(popupEditorRows)
		ed.EnsureCursorVisible()
		body, c := renderPlainEditor(a, ed, inner, popupEditorRows, focused)
		if focused && c.visible {
			p.cur = at(c.x, len(lines)+c.y)
		}
		lines = append(lines, strings.Split(body, "\n")...)
	}
	if p.cardType != "cloze" {
		lines = append(lines, label("Front", p.focus == focusFront))
		if p.focus == focusFront {
			p.cur = at(p.front.cell(inner), len(lines))
		}
		lines = append(lines, p.front.render(inner))
		lines = append(lines, label("Back", p.focus == focusBack))
		editor(p.back, p.focus == focusBack)
	} else {
		lines = append(lines, label("Text", true))
		editor(p.text, true)
	}
	if ed := p.focusedEditor(); ed != nil {
		mode := ed.Mode().Label()
		if !a.prefs.VimMode {
			mode = "EDIT"
		}
		lines = append(lines, th.Muted.Render(mode))
	}
	hint := "Enter: next · Tab: fields · Ctrl+S: save · Ctrl+E: save and edit · Esc: cancel"
	if p.cardType == "cloze" {
		hint = "Tab: fields · Ctrl+S: save · Ctrl+E: save and edit · Esc: cancel"
	}
	lines = append(lines, th.Muted.Render(truncateCells(hint, inner)))
	return lines
}

func (p *flashcardPopup) renderFields(a *App, inner int, at func(col, row int) cursorState) []string {
	th := a.theme
	prompt := "› "
	fieldW := inner - lipgloss.Width(prompt)
	lines := []string{prompt + p.fieldInput.render(fieldW)}
	p.cur = at(lipgloss.Width(prompt)+p.fieldInput.cell(fieldW), 0)
	lines = append(lines, th.Muted.Render(strings.Repeat("─", inner)))
	if len(p.fields) == 0 {
		lines = append(lines, th.Muted.Render("The card has no fields."))
	}
	for _, f := range p.fields {
		lines = append(lines, truncateCells(termsafe.Line(f.Key+": "+f.Value), inner))
	}
	lines = append(lines, th.Muted.Render("Shift+Tab: back · Ctrl+S: save · Esc: cancel"))
	return lines
}
