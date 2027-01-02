package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/database"
	"github.com/ZenNotes/tui/internal/vault"
)

// The database tools (ZenNotes/znserver#109): an assistant reads and changes a
// `.base` database's records the way the app's grid does, so it never has to edit
// data.csv or schema.json by hand. The desktop's bundled server has the same tools
// (apps/desktop/src/mcp/database-tools.ts in ZenNotes/zennotes), held to the same
// answers by the scoped-access fixture.

const (
	recordsDefaultLimit = 200
	recordsMaxLimit     = 1000
)

// databaseAccess is the database code a call may use, which paths it may see, and
// the backend a record page is changed through. A scope answers for itself; an
// unscoped backend sees everything.
func databaseAccess(ctx context.Context, b Backend, a Access) (*database.Ops, func(string) bool, error) {
	if sb, ok := b.(*scopedBackend); ok {
		return sb.databases(ctx, a)
	}
	ops := b.DatabaseOps()
	if ops == nil {
		return nil, nil, errors.New("Databases are not available here.")
	}
	return ops, func(string) bool { return true }, nil
}

// pageBackend is where a record page is rewritten: the backend under any scope,
// since the database's folder has already passed the scope's test.
func pageBackend(b Backend) Backend {
	if sb, ok := b.(*scopedBackend); ok {
		return sb.inner
	}
	return b
}

// visibleDatabases are the `.base` databases a client can see, by path. A loose
// CSV is left out: a server cannot list one, and it has no record pages. So is
// what is in the trash: trashing a record page brings its `.base` folder along,
// which is not a database anyone uses.
func visibleDatabases(ops *database.Ops, visible func(string) bool) ([]database.Summary, error) {
	all, err := ops.ListDatabases()
	if err != nil {
		return nil, err
	}
	out := []database.Summary{}
	for _, d := range all {
		dir := database.FormDirFromCSVPath(d.Path)
		if dir == "" || d.Folder == vault.FolderTrash || !visible(dir) {
			continue
		}
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// resolveDatabase finds the database a client named: by its path, its `.base`
// folder, or a title only one database has. One it cannot see is one that is not
// there.
func resolveDatabase(ops *database.Ops, visible func(string) bool, ref string) (database.Summary, error) {
	all, err := visibleDatabases(ops, visible)
	if err != nil {
		return database.Summary{}, err
	}
	norm := strings.Trim(strings.ReplaceAll(ref, "\\", "/"), "/")
	for _, d := range all {
		if d.Path == norm {
			return d, nil
		}
	}
	for _, d := range all {
		if database.FormDirFromCSVPath(d.Path) == norm {
			return d, nil
		}
	}
	var titled []database.Summary
	for _, d := range all {
		if strings.EqualFold(d.Title, strings.TrimSpace(ref)) {
			titled = append(titled, d)
		}
	}
	switch len(titled) {
	case 1:
		return titled[0], nil
	case 0:
		return database.Summary{}, fmt.Errorf("No database matches %q. Call list_databases to see the databases you can reach.", ref)
	}
	return database.Summary{}, fmt.Errorf("%q names more than one database. Use its path from list_databases.", ref)
}

// openDatabase opens a database the client named, refusing one the app has never
// opened: OpenDatabase would infer its schema and write it, and an assistant's read
// writes nothing.
func openDatabase(ops *database.Ops, visible func(string) bool, ref string) (*database.Doc, error) {
	summary, err := resolveDatabase(ops, visible, ref)
	if err != nil {
		return nil, err
	}
	ok, err := ops.HasSchema(summary.Path)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%s has no schema yet. Open it in ZenNotes once, then try again.", summary.Title)
	}
	return ops.OpenDatabase(summary.Path)
}

func recordByID(doc *database.Doc, id string) (database.Row, error) {
	if row := doc.RowByID(id); row != nil {
		return *row, nil
	}
	return database.Row{}, fmt.Errorf("No record with id %q in %s.", id, doc.Title)
}

// --- values ---

var (
	numberCell = regexp.MustCompile(`^-?(\d+\.?\d*|\.\d+)([eE][-+]?\d+)?$`)
	dateCell   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

var checkboxWords = map[string]string{
	"true": "true", "x": "true", "1": "true", "yes": "true", "checked": "true",
	"false": "false", "": "false", "0": "false", "no": "false", "unchecked": "false",
}

// shown is a value as an error message quotes it: a string as is, anything else
// as its JSON text.
func shown(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

// cellValue reads a cell the way its field's type means it.
func cellValue(f database.Field, cell string) any {
	switch f.Type {
	case "number":
		t := strings.TrimSpace(cell)
		if t == "" {
			return nil
		}
		if numberCell.MatchString(t) {
			if n, err := strconv.ParseFloat(t, 64); err == nil {
				return n
			}
		}
		return cell
	case "checkbox":
		return database.IsCheckboxTrue(cell)
	case "multiSelect":
		return database.SplitMultiSelect(cell)
	case "note":
		if links := database.SplitNoteLinks(cell); len(links) > 0 {
			return links[0]
		}
		return nil
	case "noteMulti":
		return database.SplitNoteLinks(cell)
	}
	return cell
}

// optionValue is a select value as the app keeps it: trimmed, with no commas,
// which separate a multi-select's values.
func optionValue(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, ",", " "))
}

var (
	wrappedLink = regexp.MustCompile(`^\[\[([\s\S]*)\]\]$`)
	anyLink     = regexp.MustCompile(`\[\[([\s\S]*?)\]\]`)
)

// noteLinkText reads what one note link holds: `[[Target]]` or a bare title or
// path, either with the text to show after a bar (`Target|text`, which a Markdown
// table writes as `Target\|text`). What a link cannot hold would break the cell it
// is written into; the error names the value as the client wrote it (shownAs).
// Reads answer with targets alone, so a target without a bar takes the text its
// link shows in held, the cell's links that no value has taken yet; `Target|`
// takes that text off.
func noteLinkText(f database.Field, raw, shownAs string, held *[]database.NoteLink) (string, error) {
	text := strings.TrimSpace(raw)
	if m := wrappedLink.FindStringSubmatch(text); m != nil {
		text = strings.TrimSpace(m[1])
	}
	target, label, labeled := strings.Cut(text, "|")
	if labeled {
		target = strings.TrimSuffix(target, `\`)
	}
	link := database.NoteLink{Target: strings.TrimSpace(target), Label: strings.TrimSpace(label)}
	if strings.ContainsAny(text, "[]\r\n") || (link.Target == "" && labeled) {
		return "", fmt.Errorf("%s takes note titles or paths, not %q.", f.Name, shownAs)
	}
	for i, l := range *held {
		if l.Target == link.Target {
			if !labeled {
				link.Label = l.Label
			}
			*held = slices.Delete(*held, i, i+1)
			break
		}
	}
	return link.Text(), nil
}

// itemText is one item of a list, which must itself be one value. A null item is
// no value.
func itemText(f database.Field, item any) (string, error) {
	switch item.(type) {
	case nil:
		return "", nil
	case []any:
		return "", fmt.Errorf("%s takes one value, not a list.", f.Name)
	case map[string]any:
		return "", fmt.Errorf("%s takes one value, not an object.", f.Name)
	}
	return textOf(item), nil
}

// textOf is a scalar as text: a string as is, a number or boolean as its JSON text.
func textOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

// cellFor turns a client's value into the cell the app would store for it, with
// the select options it needs that the field does not have yet. current is the cell
// it replaces.
func cellFor(f database.Field, v any, current string) (string, []string, error) {
	if _, isObject := v.(map[string]any); isObject {
		return "", nil, fmt.Errorf("%s takes one value, not an object.", f.Name)
	}
	list, isList := v.([]any)
	if isList && f.Type != "multiSelect" && f.Type != "note" && f.Type != "noteMulti" {
		return "", nil, fmt.Errorf("%s takes one value, not a list.", f.Name)
	}
	switch f.Type {
	case "number":
		switch n := v.(type) {
		case nil:
			return "", nil, nil
		case float64:
			return textOf(n), nil, nil
		case string:
			t := strings.TrimSpace(n)
			if t == "" || numberCell.MatchString(t) {
				return t, nil, nil
			}
		}
		return "", nil, fmt.Errorf("%s takes a number, not %q.", f.Name, shown(v))
	case "checkbox":
		switch c := v.(type) {
		case nil:
			return "false", nil, nil
		case bool:
			return strconv.FormatBool(c), nil, nil
		case string:
			if word, ok := checkboxWords[strings.ToLower(strings.TrimSpace(c))]; ok {
				return word, nil, nil
			}
		}
		return "", nil, fmt.Errorf("%s takes true or false, not %q.", f.Name, shown(v))
	case "date":
		switch d := v.(type) {
		case nil:
			return "", nil, nil
		case string:
			if d == "" {
				return "", nil, nil
			}
			if dateCell.MatchString(d) {
				if _, err := time.Parse("2006-01-02", d); err == nil {
					return d, nil, nil
				}
			}
		}
		return "", nil, fmt.Errorf("%s takes a date as YYYY-MM-DD, not %q.", f.Name, shown(v))
	case "select":
		if v == nil {
			return "", nil, nil
		}
		value := optionValue(textOf(v))
		if value == "" {
			return "", nil, nil
		}
		return value, []string{value}, nil
	case "multiSelect":
		var raw []string
		switch {
		case v == nil:
		case isList:
			for _, e := range list {
				text, err := itemText(f, e)
				if err != nil {
					return "", nil, err
				}
				raw = append(raw, text)
			}
		default:
			raw = strings.Split(textOf(v), ",")
		}
		values := []string{}
		seen := map[string]bool{}
		for _, value := range raw {
			value = optionValue(value)
			if value == "" || seen[value] {
				continue
			}
			seen[value] = true
			values = append(values, value)
		}
		return database.JoinMultiSelect(values), values, nil
	case "note":
		if isList && len(list) > 1 {
			return "", nil, fmt.Errorf("%s takes one note link, not %d.", f.Name, len(list))
		}
		raw := ""
		switch {
		case isList && len(list) == 1:
			text, err := itemText(f, list[0])
			if err != nil {
				return "", nil, err
			}
			raw = text
		case !isList && v != nil:
			raw = textOf(v)
		}
		held := database.NoteCellLinks(current)
		link, err := noteLinkText(f, raw, raw, &held)
		if err != nil || link == "" {
			return "", nil, err
		}
		return database.JoinNoteLinks([]string{link}), nil, nil
	case "noteMulti":
		var links []string
		held := database.NoteCellLinks(current)
		switch {
		case v == nil:
		case isList:
			for _, e := range list {
				text, err := itemText(f, e)
				if err != nil {
					return "", nil, err
				}
				link, err := noteLinkText(f, text, text, &held)
				if err != nil {
					return "", nil, err
				}
				links = append(links, link)
			}
		default:
			text := textOf(v)
			if !strings.Contains(text, "[[") {
				// `A|a, B|b` is two links, which only a list can say.
				if strings.Count(text, "|") > 1 {
					return "", nil, fmt.Errorf("%s takes note titles or paths, not %q.", f.Name, text)
				}
				link, err := noteLinkText(f, text, text, &held)
				if err != nil {
					return "", nil, err
				}
				links = []string{link}
				break
			}
			// A cell's own spelling: links, and nothing else between them.
			if strings.TrimSpace(anyLink.ReplaceAllString(text, " ")) != "" {
				return "", nil, fmt.Errorf("%s takes note titles or paths, not %q.", f.Name, text)
			}
			for _, m := range anyLink.FindAllStringSubmatch(text, -1) {
				link, err := noteLinkText(f, m[1], text, &held)
				if err != nil {
					return "", nil, err
				}
				links = append(links, link)
			}
		}
		kept := []string{}
		for _, t := range links {
			if t != "" {
				kept = append(kept, t)
			}
		}
		return database.JoinNoteLinks(kept), nil, nil
	}
	if v == nil {
		return "", nil, nil
	}
	return textOf(v), nil, nil
}

// pendingCell is one validated value, ready to write.
type pendingCell struct {
	fieldID string
	cell    string
	options []string
}

// fieldFor finds the field a client's key names, for its values to be set.
func fieldFor(doc *database.Doc, key string) (database.Field, error) {
	found, err := findField(doc, key)
	if err == nil && found.ID == doc.IDFieldID {
		return database.Field{}, errors.New("The id field cannot be set.")
	}
	return found, err
}

// findField finds the field a client's key names: its exact name, its name in any case,
// else its id. A name two fields share is not guessed at.
func findField(doc *database.Doc, key string) (database.Field, error) {
	var found *database.Field
	var named, exact []*database.Field
	for i := range doc.Fields {
		f := &doc.Fields[i]
		if strings.ToLower(f.Name) == strings.ToLower(key) {
			named = append(named, f)
		}
		if f.Name == key {
			exact = append(exact, f)
		}
	}
	if len(exact) == 1 {
		found = exact[0]
	} else if len(named) == 1 {
		found = named[0]
	}
	if found == nil {
		for i := range doc.Fields {
			if doc.Fields[i].ID == key {
				found = &doc.Fields[i]
				break
			}
		}
	}
	if found == nil && len(named) > 1 {
		return database.Field{}, fmt.Errorf("\"%s\" names more than one field of %s. Use its id from describe_database.", key, doc.Title)
	}
	if found == nil {
		names := []string{}
		for _, f := range doc.Fields {
			if f.ID != doc.IDFieldID {
				names = append(names, f.Name)
			}
		}
		return database.Field{}, fmt.Errorf("No field named %q in %s. Fields: %s", key, doc.Title, strings.Join(names, ", "))
	}
	return *found, nil
}

// prepareValues checks every value before any is written, so a bad one changes
// nothing. Keys are taken in sorted order, so the first error is always the same.
// current holds the record's cells, nil for a new one.
func prepareValues(doc *database.Doc, current map[string]string, values map[string]any) ([]pendingCell, error) {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]pendingCell, 0, len(keys))
	for _, key := range keys {
		field, err := fieldFor(doc, key)
		if err != nil {
			return nil, err
		}
		cell, options, err := cellFor(field, values[key], current[field.ID])
		if err != nil {
			return nil, err
		}
		out = append(out, pendingCell{fieldID: field.ID, cell: cell, options: options})
	}
	return out, nil
}

// applyValues writes prepared cells to a row, making the select options they need.
// It says whether that changed the schema.
func applyValues(doc *database.Doc, rowID string, cells []pendingCell) bool {
	schemaChanged := false
	for _, c := range cells {
		for _, option := range c.options {
			if doc.EnsureSelectOption(c.fieldID, option) {
				schemaChanged = true
			}
		}
		// A value set over a formula takes its place, which the schema records.
		if doc.SetCell(rowID, c.fieldID, c.cell) {
			schemaChanged = true
		}
	}
	return schemaChanged
}

// valuesArg reads the values object of a call.
func valuesArg(a args, required bool) (map[string]any, error) {
	raw, present := a["values"]
	if !present || raw == nil {
		if required {
			return nil, errors.New("Give values to change.")
		}
		return map[string]any{}, nil
	}
	values, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("values must be an object keyed by field name or id")
	}
	if required && len(values) == 0 {
		return nil, errors.New("Give values to change.")
	}
	return values, nil
}

// wholeNumber reads an optional whole-number argument within bounds.
func wholeNumber(a args, key string, fallback, lowest, highest int, rule string) (int, error) {
	n, present, err := a.optionalNumber(key)
	if err != nil {
		return 0, err
	}
	if !present {
		return fallback, nil
	}
	if n != float64(int(n)) || int(n) < lowest || int(n) > highest {
		return 0, fmt.Errorf("%s must be %s", key, rule)
	}
	return int(n), nil
}

// --- answers ---

func recordResult(doc *database.Doc, row database.Row, visible func(string) bool) orderedResult {
	values := orderedResult{}
	for _, f := range doc.Fields {
		if f.ID == doc.IDFieldID {
			continue
		}
		values = append(values, struct {
			key   string
			value any
		}{f.Name, cellValue(f, row.Cells[f.ID])})
	}
	out := orderedResult{
		{"id", row.ID},
		{"title", doc.RecordTitle(row)},
		{"values", values},
	}
	if page := doc.Pages[row.ID]; page != "" && visible(page) {
		out = append(out, struct {
			key   string
			value any
		}{"page", page})
	}
	return out
}

func fieldResult(doc *database.Doc, f database.Field) orderedResult {
	out := orderedResult{{"id", f.ID}, {"name", f.Name}, {"type", f.Type}}
	// Its cells work themselves out; setting one replaces the formula there.
	if formula := doc.ColumnFormula(f.ID); formula != "" {
		out = append(out, struct {
			key   string
			value any
		}{"formula", formula})
	}
	if !database.IsSelectType(f.Type) {
		return out
	}
	if f.OptionsSource != nil {
		// Where the options come from, never which folder or tag: that could name
		// something the client does not see.
		return append(out, struct {
			key   string
			value any
		}{"optionsFrom", f.OptionsSource.Kind})
	}
	options := make([]string, 0, len(f.Options))
	colors := orderedResult{}
	for _, o := range f.Options {
		options = append(options, o.Value)
		if o.Color != "" {
			colors = append(colors, struct {
				key   string
				value any
			}{o.Value, o.Color})
		}
	}
	out = append(out, struct {
		key   string
		value any
	}{"options", options})
	if len(colors) > 0 {
		out = append(out, struct {
			key   string
			value any
		}{"optionColors", colors})
	}
	return out
}

// viewResult is a view as describe_database shows it, in the words
// update_database takes: fields by name, whatever the view stores them as.
func viewResult(doc *database.Doc, v database.View) orderedResult {
	name := func(id string) string {
		if f := doc.FieldByID(id); f != nil {
			return f.Name
		}
		return id
	}
	shown := []string{}
	for _, f := range doc.ViewFields(v.ID) {
		shown = append(shown, f.Name)
	}
	filters := []orderedResult{}
	for _, f := range v.Filters {
		filter := orderedResult{{"field", name(f.FieldID)}, {"op", f.Op}}
		if database.FilterNeedsValue(f.Op) {
			filter = append(filter, struct {
				key   string
				value any
			}{"value", f.Value})
		}
		filters = append(filters, filter)
	}
	match := "all"
	if v.FilterConjunction == "or" {
		match = "any"
	}
	sorts := []orderedResult{}
	for _, s := range v.Sorts {
		sorts = append(sorts, orderedResult{{"field", name(s.FieldID)}, {"direction", s.Direction}})
	}
	out := orderedResult{
		{"id", v.ID},
		{"name", v.Name},
		{"type", v.Type},
		{"fields", shown},
		{"filters", filters},
		{"match", match},
		{"sorts", sorts},
	}
	if group := doc.BoardGroup(v); group != nil {
		out = append(out, struct {
			key   string
			value any
		}{"groupBy", group.Name})
	}
	return out
}

// describeResult is a database as describe_database answers it.
func describeResult(doc *database.Doc) orderedResult {
	fields := []orderedResult{}
	for _, f := range doc.Fields {
		if f.ID != doc.IDFieldID {
			fields = append(fields, fieldResult(doc, f))
		}
	}
	var titleField any
	if f := doc.FieldByID(doc.TitleFieldID()); f != nil && f.ID != doc.IDFieldID {
		titleField = f.Name
	}
	views := []orderedResult{}
	for _, v := range doc.Views {
		views = append(views, viewResult(doc, v))
	}
	return orderedResult{
		{"title", doc.Title},
		{"path", doc.Path},
		{"rowCount", len(doc.Rows)},
		{"titleField", titleField},
		{"fields", fields},
		{"views", views},
	}
}

// persistRecord writes a changed database the cheaper way when its schema did not
// change, as the grid does.
func persistRecord(ops *database.Ops, doc *database.Doc, schemaChanged bool) (*database.Doc, error) {
	if schemaChanged {
		return ops.WriteSchema(doc.Path, doc)
	}
	written, err := ops.WriteRows(doc.Path, doc.Rows)
	if err != nil {
		return nil, err
	}
	// A rows-only write reads the schema back without the pages the open did.
	written.Pages, written.PageHasContent = doc.Pages, doc.PageHasContent
	return written, nil
}

// pageInReach says whether the client may write a record's page. A mapping written by
// hand can lead out of the database's folder.
func pageInReach(ctx context.Context, b Backend, visible func(string) bool, page string) bool {
	if !visible(page) || slices.Contains(strings.Split(page, "/"), "..") {
		return false
	}
	sb, ok := b.(*scopedBackend)
	return !ok || sb.pageWritable(ctx, page)
}

// mirrorPage writes a record's values into its page's frontmatter, keeping the
// page's own text, as the app does when the page is opened. On the version read,
// so a page saved meanwhile keeps what was saved. False, with nothing written,
// for a page that is gone or out of the client's reach, or that compose leaves as it
// is.
func mirrorPage(ctx context.Context, b Backend, ops *database.Ops, visible func(string) bool, page string, compose func(text string) (string, bool)) (bool, error) {
	if !pageInReach(ctx, b, visible, page) {
		return false, nil
	}
	if exists, err := ops.RecordPageExists(page); err != nil || !exists {
		return false, nil
	}
	_, _, err := backend.RewriteNote(ctx, pageBackend(b), page, func(note vault.NoteContent) (string, bool, error) {
		next, ok := compose(note.Body)
		return next, ok && next != note.Body, nil
	})
	return err == nil, err
}

// pageOf writes a record's page anew from its row, keeping the page's own text.
func pageOf(doc *database.Doc, row database.Row) func(string) (string, bool) {
	return func(text string) (string, bool) {
		_, body, _ := vault.Frontmatter(text)
		return doc.ComposePageBody(row, body), true
	}
}

const databaseArg = `"database":{"type":"string","description":"The database: its path from list_databases (or its .base folder), or a title only one database has."}`

func databaseTools() []toolDef {
	return []toolDef{
		{
			name:        "list_databases",
			description: "List the ZenNotes databases you can reach: `.base` folders whose rows live in data.csv and whose field types and views live in schema.json. Returns each database's title and its `path`, the reference the other database tools take. Never edit a database's files with the note or asset tools: read and change records with describe_database, list_records, read_record, create_record, update_record and delete_record, and its fields and views with create_database, update_database, delete_field and delete_view.",
			schema:      `{"type":"object","properties":{}}`,
			handler: func(ctx context.Context, _ args, b Backend) (any, error) {
				ops, visible, err := databaseAccess(ctx, b, AccessRead)
				if err != nil {
					return nil, err
				}
				all, err := visibleDatabases(ops, visible)
				if err != nil {
					return nil, err
				}
				out := make([]orderedResult, 0, len(all))
				for _, d := range all {
					out = append(out, orderedResult{{"title", d.Title}, {"path", d.Path}})
				}
				return out, nil
			},
		},
		{
			name:        "describe_database",
			description: "Describe a database: its fields (id, name, type, and the options of a select or multi-select field), which field is a record's title, how many records it has, and its views with the fields they show, their filters and their sorts. Call this before writing so each value fits its field, and before update_database, which takes the same names. Field types: text, number, checkbox, date (YYYY-MM-DD), select, multiSelect, note (one [[link]]), noteMulti (several [[links]]).",
			schema:      `{"type":"object","properties":{` + databaseArg + `},"required":["database"]}`,
			handler: func(ctx context.Context, a args, b Backend) (any, error) {
				ops, visible, err := databaseAccess(ctx, b, AccessRead)
				if err != nil {
					return nil, err
				}
				ref, err := a.requireString("database")
				if err != nil {
					return nil, err
				}
				doc, err := openDatabase(ops, visible, ref)
				if err != nil {
					return nil, err
				}
				return describeResult(doc), nil
			},
		},
		{
			name:        "list_records",
			description: "List a database's records in their stored order, each with its `id` (stable: use it to read, update or delete the record), its title, its values by field name, and its record page's `path` when it has one. Pages through with limit and offset; `total` is how many records there are.",
			schema: `{"type":"object","properties":{` + databaseArg + `,
"limit":{"type":"number","description":"How many records to return, 1 to 1000. Default: 200."},
"offset":{"type":"number","description":"How many records to skip first. Default: 0."}},"required":["database"]}`,
			handler: func(ctx context.Context, a args, b Backend) (any, error) {
				ops, visible, err := databaseAccess(ctx, b, AccessRead)
				if err != nil {
					return nil, err
				}
				ref, err := a.requireString("database")
				if err != nil {
					return nil, err
				}
				limit, err := wholeNumber(a, "limit", recordsDefaultLimit, 1, recordsMaxLimit, "a whole number from 1 to 1000")
				if err != nil {
					return nil, err
				}
				offset, err := wholeNumber(a, "offset", 0, 0, int(^uint(0)>>1), "a whole number, 0 or more")
				if err != nil {
					return nil, err
				}
				doc, err := openDatabase(ops, visible, ref)
				if err != nil {
					return nil, err
				}
				records := []orderedResult{}
				for i := offset; i < len(doc.Rows) && len(records) < limit; i++ {
					records = append(records, recordResult(doc, doc.Rows[i], visible))
				}
				return orderedResult{
					{"database", doc.Path},
					{"total", len(doc.Rows)},
					{"offset", offset},
					{"records", records},
				}, nil
			},
		},
		{
			name:        "read_record",
			description: "Read one record of a database by its id: its title, its values by field name, and its record page's `path` when it has one (read the page itself with read_note).",
			schema: `{"type":"object","properties":{` + databaseArg + `,
"id":{"type":"string","description":"The record's id, from list_records."}},"required":["database","id"]}`,
			handler: func(ctx context.Context, a args, b Backend) (any, error) {
				ops, visible, err := databaseAccess(ctx, b, AccessRead)
				if err != nil {
					return nil, err
				}
				ref, err := a.requireString("database")
				if err != nil {
					return nil, err
				}
				id, err := a.requireString("id")
				if err != nil {
					return nil, err
				}
				doc, err := openDatabase(ops, visible, ref)
				if err != nil {
					return nil, err
				}
				row, err := recordByID(doc, id)
				if err != nil {
					return nil, err
				}
				return recordResult(doc, row, visible), nil
			},
		},
		{
			name:        "create_record",
			description: "Add a record to a database, as the app's + Row does. `values` maps field names to values: text as a string, number as a number, checkbox as true or false, date as \"YYYY-MM-DD\", select as a string (a new value becomes a new option), multiSelect as a list of strings, note as one title or [[link]] (`Title|text` shows other text), noteMulti as a list of them. Fields left out stay empty. Pass `page: true`, or a `body`, to give the record its page: a note in the database's folder, with the record's values as its properties and the body under its title. Returns the record with its new id.",
			schema: `{"type":"object","properties":{` + databaseArg + `,
"values":{"type":"object","description":"Field names (or ids) to values."},
"page":{"type":"boolean","description":"Create the record's page too."},
"body":{"type":"string","description":"Markdown for the record's page, under its title. Implies page."}},"required":["database"]}`,
			handler: func(ctx context.Context, a args, b Backend) (any, error) {
				ops, visible, err := databaseAccess(ctx, b, AccessWrite)
				if err != nil {
					return nil, err
				}
				ref, err := a.requireString("database")
				if err != nil {
					return nil, err
				}
				values, err := valuesArg(a, false)
				if err != nil {
					return nil, err
				}
				body, hasBody, err := a.optionalString("body")
				if err != nil {
					return nil, err
				}
				wantPage := a.boolIs("page") || hasBody
				doc, err := openDatabase(ops, visible, ref)
				if err != nil {
					return nil, err
				}
				cells, err := prepareValues(doc, nil, values)
				if err != nil {
					return nil, err
				}
				// Into the picked rows of the view the database opens on, if it has
				// picks, or the new record would be missing from that view.
				row, schemaChanged := doc.AddRowInView(doc.ActiveViewID)
				if applyValues(doc, row.ID, cells) {
					schemaChanged = true
				}
				// A page written below mirrors the row, its formulas' results
				// included.
				doc.Recalc()
				if wantPage {
					current := *doc.RowByID(row.ID)
					title := doc.RecordTitle(current)
					pageBody := "# " + title + "\n\n"
					if hasBody && body != "" {
						pageBody += body + "\n"
					}
					page, err := ops.CreateRecordPage(doc.Path, title, doc.ComposePageBody(current, pageBody))
					if err != nil {
						return nil, err
					}
					if doc.Pages == nil {
						doc.Pages = map[string]string{}
					}
					doc.Pages[row.ID] = page
					schemaChanged = true
				}
				written, err := persistRecord(ops, doc, schemaChanged)
				if err != nil {
					return nil, err
				}
				return recordResult(written, *written.RowByID(row.ID), visible), nil
			},
		},
		{
			name:        "update_record",
			description: "Change values of a database record by its id. `values` maps field names to values, by the same rules as create_record; `null` empties a field. Fields left out keep their values. Note links are read as titles alone: one you write back keeps the text it shows, and `Title|` removes that text. The record's page, if it has one, gets the new values as its properties. Returns the record.",
			schema: `{"type":"object","properties":{` + databaseArg + `,
"id":{"type":"string","description":"The record's id, from list_records."},
"values":{"type":"object","description":"Field names (or ids) to new values."}},"required":["database","id","values"]}`,
			handler: func(ctx context.Context, a args, b Backend) (any, error) {
				ops, visible, err := databaseAccess(ctx, b, AccessWrite)
				if err != nil {
					return nil, err
				}
				ref, err := a.requireString("database")
				if err != nil {
					return nil, err
				}
				id, err := a.requireString("id")
				if err != nil {
					return nil, err
				}
				values, err := valuesArg(a, true)
				if err != nil {
					return nil, err
				}
				doc, err := openDatabase(ops, visible, ref)
				if err != nil {
					return nil, err
				}
				row, err := recordByID(doc, id)
				if err != nil {
					return nil, err
				}
				cells, err := prepareValues(doc, row.Cells, values)
				if err != nil {
					return nil, err
				}
				written, err := persistRecord(ops, doc, applyValues(doc, row.ID, cells))
				if err != nil {
					return nil, err
				}
				updated := *written.RowByID(row.ID)
				if page := written.Pages[row.ID]; page != "" {
					if _, err := mirrorPage(ctx, b, ops, visible, page, pageOf(written, updated)); err != nil {
						return nil, err
					}
				}
				return recordResult(written, updated, visible), nil
			},
		},
		{
			name:        "delete_record",
			description: "Delete a database record by its id, as the app's Delete row does. A record page the record had stays as a standalone note with the record's values as its properties, unless `trashPage` is true, which moves it to the trash.",
			schema: `{"type":"object","properties":{` + databaseArg + `,
"id":{"type":"string","description":"The record's id, from list_records."},
"trashPage":{"type":"boolean","description":"Move the record's page to the trash too. Default: keep it as a note."}},"required":["database","id"]}`,
			handler: func(ctx context.Context, a args, b Backend) (any, error) {
				ops, visible, err := databaseAccess(ctx, b, AccessWrite)
				if err != nil {
					return nil, err
				}
				ref, err := a.requireString("database")
				if err != nil {
					return nil, err
				}
				id, err := a.requireString("id")
				if err != nil {
					return nil, err
				}
				doc, err := openDatabase(ops, visible, ref)
				if err != nil {
					return nil, err
				}
				row, err := recordByID(doc, id)
				if err != nil {
					return nil, err
				}
				// Only a page in this database's folder that no other record maps is
				// this record's alone to change: a hand-edited map can point anywhere.
				page := doc.Pages[row.ID]
				own := page != "" && database.FormDirContaining(page) == database.FormDirFromCSVPath(doc.Path)
				for other, p := range doc.Pages {
					if other != row.ID && p == page {
						own = false
					}
				}
				// The page keeps the record's values while the row is still there to
				// read them from, so a failure leaves both.
				standing := false
				if own {
					if standing, err = mirrorPage(ctx, b, ops, visible, page, pageOf(doc, row)); err != nil {
						return nil, err
					}
				}
				doc.DeleteRow(row.ID)
				delete(doc.Pages, row.ID)
				delete(doc.PageHasContent, row.ID)
				if _, err := ops.WriteSchema(doc.Path, doc); err != nil {
					return nil, err
				}
				trashed := false
				if standing && a.boolIs("trashPage") {
					if sb, ok := b.(*scopedBackend); ok {
						_, err = sb.trashUnmappedPage(ctx, page)
					} else {
						_, err = b.MoveToTrash(ctx, page)
					}
					if err != nil {
						return nil, fmt.Errorf("The record is deleted, but its page could not move to the trash: %w", err)
					}
					trashed = true
				}
				out := orderedResult{{"deleted", row.ID}}
				if page != "" && visible(page) {
					out = append(out, struct {
						key   string
						value any
					}{"page", page})
				}
				return append(out, struct {
					key   string
					value any
				}{"pageTrashed", trashed}), nil
			},
		},
	}
}
