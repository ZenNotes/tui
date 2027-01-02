package database

import (
	"regexp"
	"strings"

	"github.com/ZenNotes/tui/internal/vault"
)

const (
	// FormDirSuffix marks a database folder.
	FormDirSuffix = ".base"
	// FormDataFile and FormSchemaFile are the fixed names inside it.
	FormDataFile   = "data.csv"
	FormSchemaFile = "schema.json"
	// EmptyGroup is the board column for rows whose group-by cell is empty.
	EmptyGroup = "__empty__"
)

// Field is one typed column.
type Field struct {
	ID      string
	Name    string
	Type    string
	Options []SelectOption
	Hidden  bool
	// OptionsSource, when set, discovers select options from notes instead
	// of the explicit list: every note, a folder's notes, or a tag's.
	OptionsSource *OptionsSource
	raw           *Object
}

// OptionsSource names where a select field's options come from.
type OptionsSource struct {
	Kind string // notes, folder, tag
	Path string // folder: vault-relative directory
	Tag  string // tag: without the #
}

// Describe is the source's display text.
func (s *OptionsSource) Describe() string {
	if s == nil {
		return "manual"
	}
	switch s.Kind {
	case "folder":
		return "notes in " + s.Path
	case "tag":
		return "notes tagged #" + s.Tag
	}
	return "all notes"
}

// SelectOption is one pickable value of a select field.
type SelectOption struct {
	ID    string
	Value string
	Label string
	Color string
}

// Row is one record; cells are raw CSV strings keyed by field id.
type Row struct {
	ID    string
	Cells map[string]string
}

// FilterRule is one view filter.
type FilterRule struct {
	FieldID string
	Op      string
	Value   string
}

// SortRule is one view sort.
type SortRule struct {
	FieldID   string
	Direction string
}

// View is a saved table or board configuration.
type View struct {
	ID                string
	Name              string
	Type              string
	Filters           []FilterRule
	FilterConjunction string
	Sorts             []SortRule
	ColumnOrder       []string
	HiddenFieldIDs    []string
	GroupByFieldID    string
	BoardColumnOrder  []string
	// CardFieldIDs lists the fields a board card shows under its title;
	// empty means every field.
	CardFieldIDs []string
}

// Doc is a fully hydrated database.
type Doc struct {
	// Path is the vault-relative `data.csv` path: the database's identity.
	Path  string
	Title string
	// Sidecar is the normalized schema.json with pages made vault-relative.
	Sidecar      *Object
	IDFieldID    string
	Fields       []Field
	Views        []View
	ActiveViewID string
	// Pages maps row id to the record page's vault-relative path.
	Pages map[string]string
	Rows  []Row
	// PageHasContent says whether a row's page has body beyond its heading.
	PageHasContent map[string]bool
}

// Summary is a listing entry.
type Summary struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	// Folder is the system folder the database sits in.
	Folder vault.NoteFolder `json:"-"`
}

func toPosix(p string) string { return strings.ReplaceAll(p, "\\", "/") }

func lastSegment(p string) string {
	s := toPosix(p)
	return s[strings.LastIndex(s, "/")+1:]
}

// IsFormDirName is true for a `<Name>.base` folder name or path.
func IsFormDirName(nameOrPath string) bool {
	return strings.HasSuffix(strings.ToLower(lastSegment(nameOrPath)), FormDirSuffix)
}

// FormDirFromCSVPath is the database folder for a `data.csv` path, or "".
func FormDirFromCSVPath(csvPath string) string {
	p := toPosix(csvPath)
	slash := strings.LastIndex(p, "/")
	if slash < 0 {
		return ""
	}
	dir, file := p[:slash], p[slash+1:]
	if strings.ToLower(file) != FormDataFile || !IsFormDirName(dir) {
		return ""
	}
	return dir
}

// CSVPathForFormDir is `<dir>/data.csv`.
func CSVPathForFormDir(formDir string) string {
	return toPosix(formDir) + "/" + FormDataFile
}

// SidecarSuffix follows a loose `.csv` to name its schema file:
// `Books.csv` keeps its schema in `Books.csv.base.json`.
const SidecarSuffix = ".base.json"

// SchemaPathFor is `<dir>/schema.json` for a `.base` folder's data.csv,
// `<file>.csv.base.json` for a loose CSV, or "" for anything else.
func SchemaPathFor(csvPath string) string {
	if dir := FormDirFromCSVPath(csvPath); dir != "" {
		return dir + "/" + FormSchemaFile
	}
	if IsLooseCSVPath(csvPath) {
		return toPosix(csvPath) + SidecarSuffix
	}
	return ""
}

// IsSidecarPath is true for a loose CSV's schema file.
func IsSidecarPath(rel string) bool {
	return strings.HasSuffix(strings.ToLower(toPosix(rel)), ".csv"+SidecarSuffix)
}

// IsLooseInternalPath is true for what a loose CSV keeps beside it that is not
// the user's: its schema file and the backups of either.
func IsLooseInternalPath(rel string) bool {
	p := strings.ToLower(toPosix(rel))
	return IsSidecarPath(p) || strings.HasSuffix(p, ".csv.bak") || strings.HasSuffix(p, ".csv"+SidecarSuffix+".bak")
}

// IsLooseCSVPath is true for a `.csv` outside any `.base` folder.
func IsLooseCSVPath(rel string) bool {
	p := strings.ToLower(toPosix(rel))
	if !strings.HasSuffix(p, ".csv") || IsSidecarPath(p) {
		return false
	}
	return FormDirContaining(rel) == ""
}

// HasRecordPages is true when a database can own record pages: only
// `.base` folders have a pages directory.
func HasRecordPages(csvPath string) bool {
	return FormDirFromCSVPath(csvPath) != ""
}

// FormDirContaining is the `.base` folder a path lives in, or "".
func FormDirContaining(relPath string) string {
	parts := strings.Split(toPosix(relPath), "/")
	for i, part := range parts {
		if strings.HasSuffix(strings.ToLower(part), FormDirSuffix) {
			return strings.Join(parts[:i+1], "/")
		}
	}
	return ""
}

// TitleFromDir is the display title of a database folder.
func TitleFromDir(nameOrPath string) string {
	name := lastSegment(nameOrPath)
	if strings.HasSuffix(strings.ToLower(name), FormDirSuffix) {
		return name[:len(name)-len(FormDirSuffix)]
	}
	return name
}

// TitleFromCSVPath is the display title from a data.csv path.
func TitleFromCSVPath(csvPath string) string {
	if dir := FormDirFromCSVPath(csvPath); dir != "" {
		return TitleFromDir(dir)
	}
	base := lastSegment(csvPath)
	return strings.TrimSuffix(strings.TrimSuffix(base, ".csv"), ".CSV")
}

// FieldByID finds a field.
func (d *Doc) FieldByID(id string) *Field {
	for i := range d.Fields {
		if d.Fields[i].ID == id {
			return &d.Fields[i]
		}
	}
	return nil
}

// TitleFieldID is the first non-id field: the record title column.
func (d *Doc) TitleFieldID() string {
	for _, f := range d.Fields {
		if f.ID != d.IDFieldID {
			return f.ID
		}
	}
	return ""
}

// RecordTitle is a row's display title: the title field's value or Untitled.
func (d *Doc) RecordTitle(row Row) string {
	if id := d.TitleFieldID(); id != "" {
		if v := strings.TrimSpace(row.Cells[id]); v != "" {
			return v
		}
	}
	return "Untitled"
}

// ComposePageBody composes a record page: the row's properties as flat YAML
// frontmatter (id and title fields omitted) followed by body. A row with no
// properties to mirror gets no frontmatter block at all.
func (d *Doc) ComposePageBody(row Row, body string) string {
	titleID := d.TitleFieldID()
	lines := []string{"---"}
	for _, f := range d.Fields {
		if f.ID == d.IDFieldID || f.ID == titleID {
			continue
		}
		v := row.Cells[f.ID]
		if v != "" {
			lines = append(lines, f.Name+": "+pageProperty(f.Name, v))
		} else {
			lines = append(lines, f.Name+":")
		}
	}
	if len(lines) == 1 {
		return strings.TrimLeft(body, "\n")
	}
	lines = append(lines, "---")
	return strings.Join(lines, "\n") + "\n" + strings.TrimLeft(body, "\n")
}

// PageProperties are the names a database writes on its record pages: every field but
// the id and the title. Anything else on a page is a person's own.
func (d *Doc) PageProperties() []string {
	names, titleID := []string{}, d.TitleFieldID()
	for _, f := range d.Fields {
		if f.ID != d.IDFieldID && f.ID != titleID {
			names = append(names, f.Name)
		}
	}
	return names
}

// writesProperty is the one of names that a line of a page's properties sets, or "".
func writesProperty(line string, names []string) string {
	for _, name := range names {
		if strings.HasPrefix(line, name+":") {
			return name
		}
	}
	return ""
}

// ownProperties are the lines of a page's properties that are not the database's, whose
// names are given, and the page's text.
func ownProperties(text string, names []string) (own []string, body string) {
	block, body, _ := vault.Frontmatter(text)
	keep := false
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if writesProperty(line, names) != "" {
			keep = false
		} else if strings.TrimSpace(line) != "" && !strings.ContainsAny(line[:1], " \t-") {
			// An indented line or a list item goes with the property above it.
			keep = true
		}
		if keep {
			own = append(own, line)
		}
	}
	return own, body
}

// TakenProperty is the field whose name is a property someone added to this page, and
// whose value would take its place, or "". names are the database's properties as they
// were.
func (d *Doc) TakenProperty(names []string, text string) string {
	own, _ := ownProperties(text, names)
	fields := d.PageProperties()
	for _, line := range own {
		if taken := writesProperty(line, fields); taken != "" {
			return taken
		}
	}
	return ""
}

// PageAfterDesign is a record's page after a change to the fields. Its database
// properties are written anew, and a property the database did not write is someone's
// own, so it stays: one call reaches every page. names are the database's properties as
// they were. False when a field would take the place of a person's own (TakenProperty).
// Mirrors pageAfterDesign in the app's shared-domain database-design.ts.
func (d *Doc) PageAfterDesign(names []string, row Row, text string) (string, bool) {
	if d.TakenProperty(names, text) != "" {
		return "", false
	}
	own, body := ownProperties(text, names)
	if len(own) == 0 {
		return d.ComposePageBody(row, body), true
	}
	properties := strings.TrimSuffix(d.ComposePageBody(row, ""), "---\n")
	if properties == "" {
		properties = "---\n"
	}
	return properties + strings.Join(own, "\n") + "\n---\n" + strings.TrimLeft(body, "\n"), true
}

var (
	pageNameBad = regexp.MustCompile(`[\\/:\x00-\x1f*?"<>|]`)
	spaceRun    = regexp.MustCompile(`\s+`)
)

// RecordPageCandidates lists where a record's page may already be without
// being mapped to its row: a note named after the record in the database
// folder, or in its `pages/` subfolder, under each name a page gets. The
// app names a local page by its note-title rules, the server path and zn
// only replace slashes, and a script someone wrote to make the pages likely
// used the title as it is. Mirrors recordPageCandidates in the app's
// shared-domain database-records.ts, name for name.
func (d *Doc) RecordPageCandidates(title string) []string {
	formDir := FormDirFromCSVPath(toPosix(d.Path))
	raw := strings.TrimSpace(title)
	if formDir == "" || raw == "" {
		return nil
	}
	names := []string{}
	add := func(name string) {
		if name == "" {
			return
		}
		for _, existing := range names {
			if existing == name {
				return
			}
		}
		names = append(names, name)
	}
	app := strings.TrimSpace(spaceRun.ReplaceAllString(pageNameBad.ReplaceAllString(raw, "-"), " "))
	if runes := []rune(app); len(runes) > 200 {
		app = string(runes[:200])
	}
	add(app)
	add(strings.NewReplacer("\\", "-", "/", "-").Replace(raw))
	if !strings.ContainsAny(raw, `\/`) {
		add(raw)
	}
	out := []string{}
	for _, dir := range []string{formDir, formDir + "/pages"} {
		for _, name := range names {
			out = append(out, dir+"/"+name+".md")
		}
	}
	return out
}

// RecordPageToAdopt is the unmapped page file a record should be linked to,
// or "": the first of its candidates that exists and no row maps. Before
// this, opening a record whose page file was there but unmapped wrote a
// `Title 2.md` beside it. A record with an empty title has no name to match.
func (d *Doc) RecordPageToAdopt(row Row, exists func(notePath string) (bool, error), taken map[string]bool) (string, error) {
	titleID := d.TitleFieldID()
	if titleID == "" {
		return "", nil
	}
	if taken == nil {
		taken = map[string]bool{}
		for _, page := range d.Pages {
			taken[page] = true
		}
	}
	for _, candidate := range d.RecordPageCandidates(row.Cells[titleID]) {
		if taken[candidate] {
			continue
		}
		ok, err := exists(candidate)
		if err != nil {
			return "", err
		}
		if ok {
			return candidate, nil
		}
	}
	return "", nil
}

// AdoptedPage is a record linked to a page file that was already there.
type AdoptedPage struct {
	Row  Row
	Page string
}

// RecordPagePlan is what giving every record its page would do.
type RecordPagePlan struct {
	// Missing are the records with no page, or whose page is gone, in row order.
	Missing []Row
	// Adopt are the records whose page file is already there, unmapped:
	// linked, not written.
	Adopt []AdoptedPage
	// Existing counts the records whose page is mapped and still there.
	Existing int
	// Untitled counts the records with an empty title field, left without a page.
	Untitled int
}

// PlanRecordPages plans `zn base pages` with the desktop app's rules for
// "Create pages for all records" (planRecordPages in the app's
// shared-domain database-records.ts). A record is a note links can reach
// only once it has a page. One whose page is mapped and still exists keeps
// it; one whose page was deleted gets a new one, as opening it would; one
// with an empty title is left out, since its page would only be "Untitled"
// and nothing could link to it by name. A record whose page file is already
// in the folder but not mapped (written by a script, or left by an older
// map) is linked to that file instead of getting a `Title 2.md` beside it;
// a file another row maps, or an earlier record took, is never taken twice.
func (d *Doc) PlanRecordPages(exists func(notePath string) (bool, error)) (RecordPagePlan, error) {
	plan := RecordPagePlan{}
	titleID := d.TitleFieldID()
	// Every mapped page belongs to its row, even one that is gone for now.
	taken := map[string]bool{}
	for _, page := range d.Pages {
		taken[page] = true
	}
	for _, row := range d.Rows {
		if page := d.Pages[row.ID]; page != "" {
			ok, err := exists(page)
			if err != nil {
				return plan, err
			}
			if ok {
				plan.Existing++
				continue
			}
		}
		if titleID == "" || strings.TrimSpace(row.Cells[titleID]) == "" {
			plan.Untitled++
			continue
		}
		found, err := d.RecordPageToAdopt(row, exists, taken)
		if err != nil {
			return plan, err
		}
		if found != "" {
			taken[found] = true
			plan.Adopt = append(plan.Adopt, AdoptedPage{Row: row, Page: found})
			continue
		}
		plan.Missing = append(plan.Missing, row)
	}
	return plan, nil
}

// SetCell writes one cell. A value written over a formula takes its place in
// that cell, or the next recalculation would undo it; formulaReplaced then says
// schema.json changed too, since a rows-only write leaves it alone.
func (d *Doc) SetCell(rowID, fieldID, value string) (formulaReplaced bool) {
	if f := d.FieldByID(fieldID); f != nil && f.cellFormula(rowID) != "" {
		d.dropCellFormula(f, rowID)
		formulaReplaced = true
	}
	for i := range d.Rows {
		if d.Rows[i].ID == rowID {
			if d.Rows[i].Cells == nil {
				d.Rows[i].Cells = map[string]string{}
			}
			d.Rows[i].Cells[fieldID] = value
		}
	}
	return formulaReplaced
}

// AddRow appends an empty row and returns it.
func (d *Doc) AddRow() Row {
	id := GenID()
	cells := map[string]string{}
	for _, f := range d.Fields {
		cells[f.ID] = ""
	}
	cells[d.IDFieldID] = id
	row := Row{ID: id, Cells: cells}
	d.Rows = append(d.Rows, row)
	return row
}

// AddRowInView appends an empty row while viewID is the view being looked
// at. A view whose schema.json entry has a pickedRowIds list shows only
// those rows in the app, so the new row joins that list, or it would be
// missing from the view it was added in; picksChanged then says schema.json
// changed too, since a rows-only write leaves it alone. Other views keep
// their picks: a curated view nobody is looking at does not collect every
// row added elsewhere. Mirrors addRowInView in the app's shared-domain
// database-records.ts: the TUI passes the view on screen, `zn base add` the
// database's active view.
func (d *Doc) AddRowInView(viewID string) (row Row, picksChanged bool) {
	row = d.AddRow()
	view := d.viewObject(viewID)
	if view == nil {
		return row, false
	}
	value, _ := view.Get("pickedRowIds")
	picked, ok := value.([]any)
	if !ok {
		return row, false
	}
	next := make([]any, 0, len(picked)+1)
	next = append(append(next, picked...), row.ID)
	view.Set("pickedRowIds", next)
	return row, true
}

// DeleteRow removes a row.
func (d *Doc) DeleteRow(rowID string) {
	out := d.Rows[:0]
	for _, r := range d.Rows {
		if r.ID != rowID {
			out = append(out, r)
		}
	}
	d.Rows = out
}

// RowByID finds a row.
func (d *Doc) RowByID(id string) *Row {
	for i := range d.Rows {
		if d.Rows[i].ID == id {
			return &d.Rows[i]
		}
	}
	return nil
}

// EnsureSelectOption mints an option for a select field when the value is
// new. Option values may not contain commas (the multiSelect separator).
// Returns true when the schema changed.
func (d *Doc) EnsureSelectOption(fieldID, rawValue string) bool {
	value := strings.ReplaceAll(strings.TrimSpace(rawValue), ",", " ")
	if value == "" {
		return false
	}
	field := d.FieldByID(fieldID)
	if field == nil {
		return false
	}
	for _, o := range field.Options {
		if o.Value == value {
			return false
		}
	}
	opt := SelectOption{ID: GenID(), Value: value}
	field.Options = append(field.Options, opt)
	if field.raw != nil {
		options := field.raw.Array("options")
		entry := NewObject()
		entry.Set("id", opt.ID)
		entry.Set("value", opt.Value)
		field.raw.Set("options", append(options, entry))
	}
	return true
}

// SplitMultiSelect splits a multiSelect cell ("a, b") into values.
func SplitMultiSelect(cell string) []string {
	out := []string{}
	for _, s := range strings.Split(cell, ",") {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// JoinMultiSelect composes a multiSelect cell.
func JoinMultiSelect(values []string) string {
	return strings.Join(values, ", ")
}

// IsCheckboxTrue reads a checkbox cell.
func IsCheckboxTrue(cell string) bool {
	return boolTrue[strings.ToLower(strings.TrimSpace(cell))]
}
