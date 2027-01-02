package tui

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ZenNotes/tui/internal/database"
	"github.com/ZenNotes/tui/internal/search"
	"github.com/ZenNotes/tui/internal/vault"
)

// Cell editing is type-aware: checkboxes flip, select fields open option
// pickers, note fields open the note picker, dates accept shorthand, and
// text keeps the `[[` note-link completion the editor has.

func (v *databaseView) editCell(a *App) {
	r := v.selectedRow()
	f := v.currentField()
	if r == nil || f == nil {
		return
	}
	rowID := r.ID
	field := *f
	if v.refuseFormula(a, rowID, field) {
		return
	}
	current := r.Cells[f.ID]
	set := func(a *App, val string) { v.setCellValue(a, rowID, field, val) }
	switch f.Type {
	case "checkbox":
		next := "false"
		if !database.IsCheckboxTrue(current) {
			next = "true"
		}
		set(a, next)
	case "select":
		v.pickSelect(a, field, current, set)
	case "multiSelect":
		v.pickMulti(a, field, current, set)
	case "note":
		v.pickNote(a, field, current, set)
	case "noteMulti":
		v.pickNotes(a, field, current, set)
	case "date":
		a.datePrompt(f.Name, current, set)
	case "number":
		a.numberPrompt(f.Name, current, set)
	default:
		a.textPrompt(f.Name, current, "[[ links a note", set)
	}
}

// refuseFormula says so when a cell works itself out: a key pressed in passing
// must not leave a plain value where a formula was.
func (v *databaseView) refuseFormula(a *App, rowID string, f database.Field) bool {
	if v.doc.CellFormula(rowID, f.ID) == "" {
		return false
	}
	a.notify(f.Name + " holds a formula here. The desktop app edits it.")
	return true
}

// setCellValue writes a cell; select values mint options first.
func (v *databaseView) setCellValue(a *App, rowID string, f database.Field, val string) {
	// A prompt can outlive the cell it was opened on, when the database is
	// read again with a formula there.
	if v.refuseFormula(a, rowID, f) {
		return
	}
	if database.IsSelectType(f.Type) {
		for _, x := range database.SplitMultiSelect(val) {
			v.doc.EnsureSelectOption(f.ID, x)
		}
	}
	v.doc.SetCell(rowID, f.ID, strings.TrimSpace(val))
	v.persist(a)
}

// selectChoices are a field's options plus, when it draws from notes, the
// matching note titles.
func (a *App) selectChoices(f database.Field) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, o := range f.Options {
		if !seen[o.Value] {
			out = append(out, o.Value)
			seen[o.Value] = true
		}
	}
	for _, t := range a.optionsFromSource(f.OptionsSource) {
		if !seen[t] {
			out = append(out, t)
			seen[t] = true
		}
	}
	return out
}

// optionsFromSource lists note titles for a select field's source.
func (a *App) optionsFromSource(src *database.OptionsSource) []string {
	if src == nil || a.idx == nil {
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	folder := strings.Trim(strings.ReplaceAll(src.Path, "\\", "/"), "/")
	for _, n := range a.idx.notes {
		if n.Folder == vault.FolderTrash {
			continue
		}
		switch src.Kind {
		case "folder":
			if folder != "" && !strings.HasPrefix(n.Path, folder+"/") {
				continue
			}
		case "tag":
			// A tag source is a tag search, which skips the template folder (#1024).
			if !hasTag(n.Tags, src.Tag) || vault.IsPathInTemplateFolder(n.Path, a.idx.settings.TemplateFolder) {
				continue
			}
		}
		title := strings.TrimSpace(n.Title)
		if title == "" || seen[title] {
			continue
		}
		seen[title] = true
		out = append(out, title)
	}
	sort.Strings(out)
	return out
}

func hasTag(tags []string, want string) bool {
	want = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(want), "#"))
	for _, t := range tags {
		t = strings.ToLower(strings.TrimPrefix(t, "#"))
		if t == want || strings.HasPrefix(t, want+"/") {
			return true
		}
	}
	return false
}

const clearChoice = "\x00clear"

func (v *databaseView) pickSelect(a *App, f database.Field, current string, set func(a *App, val string)) {
	items := []paletteItem{}
	explicit := map[string]bool{}
	for _, o := range f.Options {
		explicit[o.Value] = true
	}
	for _, val := range a.selectChoices(f) {
		it := paletteItem{label: "● " + val, id: val}
		if !explicit[val] {
			it.detail = "from notes"
		}
		if val == strings.TrimSpace(current) {
			it.hint = "current"
		}
		items = append(items, it)
	}
	if strings.TrimSpace(current) != "" {
		items = append(items, paletteItem{label: "(clear)", id: clearChoice})
	}
	p := &palette{title: f.Name, placeholder: "Option; a new value creates it", items: items, filtered: items}
	p.onSelect = func(a *App, it paletteItem) {
		if it.id == clearChoice {
			set(a, "")
			return
		}
		set(a, it.id)
	}
	p.onEmpty = func(a *App, query string) { set(a, query) }
	p.emptyHint = "No option matches. Enter creates it."
	a.overlay = p
}

func (v *databaseView) pickMulti(a *App, f database.Field, current string, set func(a *App, val string)) {
	items := []pickItem{}
	for _, val := range a.selectChoices(f) {
		items = append(items, pickItem{id: val, label: val})
	}
	p := newPickOverlay(f.Name, "Filter options; Enter on a new value adds it", items, database.SplitMultiSelect(current))
	p.allowNew = true
	p.onDone = func(a *App, ids []string) { set(a, database.JoinMultiSelect(ids)) }
	p.refilter(a)
	a.overlay = p
}

// noteCandidates are the notes a link picker offers: recent notes first
// when there is no query, else the search matches, each alias that matches
// beside the title's.
func (a *App) noteCandidates(query, exclude string) []search.Link {
	if a.idx == nil {
		return nil
	}
	var links []search.Link
	if strings.TrimSpace(query) == "" {
		for _, r := range a.recent {
			if meta, ok := a.noteMeta(r); ok && meta.Path != exclude {
				links = append(links, search.Link{Note: meta})
			}
		}
		for _, n := range a.idx.notes {
			if len(links) >= 30 {
				break
			}
			if n.Folder != vault.FolderTrash && n.Path != exclude {
				links = append(links, search.Link{Note: n})
			}
		}
	} else {
		links = search.Links(a.idx.search, query, 40)
	}
	out := make([]search.Link, 0, len(links))
	seen := map[[2]string]bool{}
	for _, l := range links {
		key := [2]string{l.Note.Path, l.Alias}
		if l.Note.Path == exclude || seen[key] {
			continue
		}
		seen[key] = true
		l.Target = vault.LinkTarget(l.Note, a.idx.notes, a.primaryAtRoot())
		out = append(out, l)
	}
	return out
}

// linkLabel names a link in a picker: its text, and the note when that is an
// alias.
func linkLabel(target, text string) string {
	if text == "" {
		return target
	}
	return text + " (" + target + ")"
}

// notePaletteSource feeds a palette with noteCandidates. Each entry's data is
// its search.Link.
func (a *App) notePaletteSource(exclude string) func(a *App, query string) []paletteItem {
	return func(a *App, query string) []paletteItem {
		links := a.noteCandidates(query, exclude)
		items := make([]paletteItem, 0, len(links))
		for _, l := range links {
			items = append(items, paletteItem{label: linkLabel(l.Note.Title, l.Alias), detail: l.Note.Path, id: l.Note.Path + "|" + l.Alias, data: l})
		}
		return items
	}
}

func (v *databaseView) pickNote(a *App, f database.Field, current string, set func(a *App, val string)) {
	base := a.notePaletteSource("")
	p := &palette{title: f.Name, placeholder: "Note title (Enter links it)", highlight: true}
	p.source = func(a *App, query string) []paletteItem {
		items := base(a, query)
		if strings.TrimSpace(query) == "" && strings.TrimSpace(current) != "" {
			items = append([]paletteItem{{label: "(clear)", id: clearChoice}}, items...)
		}
		return items
	}
	p.onSelect = func(a *App, it paletteItem) {
		if it.id == clearChoice {
			set(a, "")
			return
		}
		set(a, database.JoinNoteLinks([]string{it.data.(search.Link).Text()}))
	}
	p.onEmpty = func(a *App, query string) { set(a, database.JoinNoteLinks([]string{query})) }
	p.emptyHint = "No note matches. Enter links the typed title anyway."
	p.refilter(a)
	a.overlay = p
}

func (v *databaseView) pickNotes(a *App, f database.Field, current string, set func(a *App, val string)) {
	p := newPickOverlay(f.Name, "Note title; Tab checks it, Enter saves", nil, nil)
	// An entry is what its link holds, `target` or `target|text`, so a link the
	// cell has keeps the text it shows. (ZenNotes/zennotes#1219)
	held := map[string][]pickItem{}
	for _, link := range database.NoteCellLinks(current) {
		it := pickItem{id: link.Text(), label: linkLabel(link.Target, link.Label)}
		if !p.checked[it.id] {
			held[link.Target] = append(held[link.Target], it)
			p.check(it.id, it.label)
		}
	}
	p.source = func(a *App, query string) []pickItem {
		links := a.noteCandidates(query, "")
		items := make([]pickItem, 0, len(links))
		offered := map[[2]string]bool{}
		for _, l := range links {
			rows := []pickItem{}
			if l.Alias == "" {
				// The links the cell has to this note, then its plain title.
				rows = append(rows, held[l.Target]...)
			}
			for _, it := range append(rows, pickItem{id: l.Text(), label: linkLabel(l.Target, l.Alias)}) {
				if key := [2]string{l.Note.Path, it.id}; !offered[key] {
					offered[key] = true
					it.detail = l.Note.Path
					items = append(items, it)
				}
			}
		}
		return items
	}
	// Another name of a note the cell links changes what that link reads as.
	p.sameEntry = func(x, y string) bool {
		x, _, _ = strings.Cut(x, "|")
		y, _, _ = strings.Cut(y, "|")
		return x == y
	}
	p.allowNew = true
	p.onDone = func(a *App, ids []string) { set(a, database.JoinNoteLinks(ids)) }
	p.refilter(a)
	a.overlay = p
}

// textPrompt is a prompt whose text may link notes with `[[`.
func (a *App) textPrompt(title, initial, help string, onSubmit func(a *App, text string)) {
	p := &prompt{title: title, input: newTextInput(initial), help: help, onSubmit: onSubmit}
	p.onLink = func(a *App, p *prompt) { a.linkIntoPrompt(p) }
	a.overlay = p
}

// linkIntoPrompt completes a `[[` typed into a prompt, then returns to it.
func (a *App) linkIntoPrompt(p *prompt) {
	pal := &palette{title: "Link to note", placeholder: "Note title", highlight: true}
	pal.source = a.notePaletteSource("")
	insert := func(a *App, text string) {
		p.input.insert(text + "]]")
		a.overlay = p
	}
	pal.onSelect = func(a *App, it paletteItem) { insert(a, it.data.(search.Link).Text()) }
	pal.onEmpty = func(a *App, query string) { insert(a, query) }
	pal.onCancel = func(a *App) { a.overlay = p }
	pal.emptyHint = "No note matches. Enter links the typed title anyway."
	pal.refilter(a)
	a.overlay = pal
}

// datePrompt asks for a date and normalizes shorthand before handing it on.
func (a *App) datePrompt(title, initial string, then func(a *App, val string)) {
	a.promptFor(title, initial, "YYYY-MM-DD · today · tomorrow · fri · +3d · -1w", func(a *App, text string) {
		val, ok := parseDateInput(text, time.Now())
		if !ok {
			a.notifyError("Not a date: " + strings.TrimSpace(text))
			a.datePrompt(title, text, then)
			return
		}
		then(a, val)
	})
}

// numberPrompt asks for a number, refusing anything that does not parse.
func (a *App) numberPrompt(title, initial string, then func(a *App, val string)) {
	a.promptFor(title, initial, "A number, or empty to clear", func(a *App, text string) {
		text = strings.TrimSpace(text)
		if text != "" {
			if _, err := strconv.ParseFloat(strings.ReplaceAll(text, ",", ""), 64); err != nil {
				a.notifyError("Not a number: " + text)
				a.numberPrompt(title, text, then)
				return
			}
		}
		then(a, text)
	})
}
