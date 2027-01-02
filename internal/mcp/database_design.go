package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ZenNotes/tui/internal/database"
	"github.com/ZenNotes/tui/internal/vault"
)

// The tools that shape a database (ZenNotes/znserver#134): create one, and change
// its fields and views. A call is checked and applied in memory and written once,
// so one that is refused writes nothing. The desktop's bundled server has the same
// tools (apps/desktop/src/mcp/database-design-tools.ts in ZenNotes/zennotes), held
// to the same answers by the scoped-access fixture.

var (
	fieldSettings  = []string{"field", "name", "type", "options", "optionColors", "renameOptions", "formula"}
	viewSettings   = []string{"view", "name", "type", "fields", "filters", "match", "sorts", "groupBy"}
	filterSettings = []string{"field", "op", "value"}
	sortSettings   = []string{"field", "direction"}
	viewTypes      = []string{"table", "board"}
)

// --- arguments ---

// designEntry is one object of a list argument, with where it stands for errors.
type designEntry struct {
	where  string
	values map[string]any
}

// designList reads a list of objects that may hold only these settings.
func designList(raw any, where string, settings []string) ([]designEntry, error) {
	if raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a list of objects", where)
	}
	out := make([]designEntry, 0, len(list))
	for i, item := range list {
		values, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s must be a list of objects", where)
		}
		e := designEntry{where: fmt.Sprintf("%s[%d]", where, i), values: values}
		for _, key := range sortedKeys(values) {
			if !slices.Contains(settings, key) {
				return nil, fmt.Errorf("%s has an unknown setting \"%s\". It takes: %s", e.where, key, strings.Join(settings, ", "))
			}
		}
		out = append(out, e)
	}
	return out, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// text reads an optional string setting.
func (e designEntry) text(key string) (string, bool, error) {
	v := e.values[key]
	if v == nil {
		return "", false, nil
	}
	s, ok := v.(string)
	if !ok {
		return "", false, fmt.Errorf("%s.%s must be a string", e.where, key)
	}
	return s, true, nil
}

// texts reads an optional list of strings.
func (e designEntry) texts(key string) ([]string, bool, error) {
	v := e.values[key]
	if v == nil {
		return nil, false, nil
	}
	list, ok := v.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, isText := item.(string)
		ok = ok && isText
		out = append(out, s)
	}
	if !ok {
		return nil, false, fmt.Errorf("%s.%s must be a list of strings", e.where, key)
	}
	return out, true, nil
}

// object reads an optional object.
func (e designEntry) object(key string) (map[string]any, error) {
	v := e.values[key]
	if v == nil {
		return nil, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s.%s must be an object", e.where, key)
	}
	return m, nil
}

// changes says whether an entry gives anything besides what it changes.
func (e designEntry) changes(target string) bool {
	for key := range e.values {
		if key != target {
			return true
		}
	}
	return false
}

// designName is a name as the app keeps one: trimmed, with something in it, on one
// line.
func designName(raw, what string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("A %s needs a name.", what)
	}
	if strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return "", fmt.Errorf("A %s name takes one line.", what)
	}
	return name, nil
}

// --- applying changes ---

// designer applies a call's changes to a database in memory.
type designer struct {
	doc *database.Doc
	// starter is the view a new database begins with, which makes way for the views
	// the call gives; "" in any other call.
	starter string
	notes   []string
}

func (d *designer) note(format string, args ...any) {
	d.notes = append(d.notes, fmt.Sprintf(format, args...))
}

// views are the views a client can name.
func (d *designer) views() []database.View {
	out := []database.View{}
	for _, v := range d.doc.Views {
		if v.ID != d.starter {
			out = append(out, v)
		}
	}
	return out
}

// knownField refuses to touch a field of a type this version does not have: a newer
// one wrote it, and what its settings mean is not known here.
func knownField(f database.Field) error {
	if !slices.Contains(database.FieldTypes, f.Type) {
		return fmt.Errorf("%s is a \"%s\" field, a type this version of ZenNotes does not have, so it is left as it is.", f.Name, f.Type)
	}
	return nil
}

// viewField finds a field a view is to use.
func (d *designer) viewField(key string) (database.Field, error) {
	f, err := findField(d.doc, key)
	if err == nil && f.ID == d.doc.IDFieldID {
		return f, errors.New("A view cannot use the id field.")
	}
	return f, err
}

func (d *designer) findView(key string) (database.View, error) {
	views := d.views()
	var named []database.View
	for _, v := range views {
		if strings.ToLower(v.Name) == strings.ToLower(key) {
			named = append(named, v)
		}
	}
	if len(named) == 1 {
		return named[0], nil
	}
	for _, v := range views {
		if v.ID == key {
			return v, nil
		}
	}
	if len(named) > 1 {
		return database.View{}, fmt.Errorf("\"%s\" names more than one view. Use its id from describe_database.", key)
	}
	names := []string{}
	for _, v := range views {
		names = append(names, v.Name)
	}
	return database.View{}, fmt.Errorf("No view named \"%s\" in %s. Views: %s", key, d.doc.Title, strings.Join(names, ", "))
}

// freeFieldName refuses a name another field has in any case. The app would number
// it instead, but a client names fields by name, so two alike are a mistake.
func (d *designer) freeFieldName(raw, selfID string) (string, error) {
	name, err := designName(raw, "field")
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(name, "---") {
		// On a record page that line would end the properties.
		return "", errors.New("A field name cannot start with ---.")
	}
	for _, f := range d.doc.Fields {
		if f.ID != selfID && strings.ToLower(f.Name) == strings.ToLower(name) {
			return "", fmt.Errorf("%s already has a field named \"%s\".", d.doc.Title, f.Name)
		}
	}
	return name, nil
}

func (d *designer) freeViewName(raw, selfID string) (string, error) {
	name, err := designName(raw, "view")
	if err != nil {
		return "", err
	}
	for _, v := range d.views() {
		if v.ID != selfID && strings.ToLower(v.Name) == strings.ToLower(name) {
			return "", fmt.Errorf("%s already has a view named \"%s\".", d.doc.Title, v.Name)
		}
	}
	return name, nil
}

// pendingFormula waits until every field of the call is in place, so a formula can
// name one that comes after it.
type pendingFormula struct {
	fieldID string
	typed   string
}

func (d *designer) applyFields(entries []designEntry) error {
	circular := d.doc.CircularFields()
	var formulas []pendingFormula
	for _, e := range entries {
		pending, err := d.applyField(e)
		if err != nil {
			return err
		}
		if pending != nil {
			formulas = append(formulas, *pending)
		}
	}
	for _, p := range formulas {
		if err := d.applyFormula(p); err != nil {
			return err
		}
	}
	d.doc.Recalc()
	after := d.doc.CircularFields()
	for _, f := range d.doc.Fields {
		if after[f.ID] && !circular[f.ID] {
			return fmt.Errorf("The formula for %s depends on its own result.", f.Name)
		}
	}
	return nil
}

func (d *designer) applyField(e designEntry) (*pendingFormula, error) {
	key, existing, err := e.text("field")
	if err != nil {
		return nil, err
	}
	name, named, err := e.text("name")
	if err != nil {
		return nil, err
	}
	typ, typed, err := e.text("type")
	if err != nil {
		return nil, err
	}
	if typed && !slices.Contains(database.FieldTypes, typ) {
		return nil, fmt.Errorf("Unknown field type \"%s\". Types: %s", typ, strings.Join(database.FieldTypes, ", "))
	}
	formula, hasFormula, err := e.text("formula")
	if err != nil {
		return nil, err
	}
	raw, given := e.values["formula"]
	noFormula := given && raw == nil

	var f database.Field
	if existing {
		if f, err = findField(d.doc, key); err != nil {
			return nil, err
		}
		if f.ID == d.doc.IDFieldID {
			return nil, errors.New("The id field cannot be changed.")
		}
		if err := knownField(f); err != nil {
			return nil, err
		}
		if !e.changes("field") {
			return nil, fmt.Errorf("%s changes nothing. Give what to change for %s.", e.where, f.Name)
		}
		if named {
			if name, err = d.freeFieldName(name, f.ID); err != nil {
				return nil, err
			}
			if err := d.doc.RenameField(f.ID, name); err != nil {
				return nil, err
			}
		}
		if noFormula {
			d.doc.ClearColumnFormula(f.ID)
		}
		if typed && typ != f.Type {
			if err := d.retype(f.ID, typ, hasFormula); err != nil {
				return nil, err
			}
		}
	} else {
		if name, err = d.freeFieldName(name, ""); err != nil {
			return nil, err
		}
		if !typed {
			typ = "text"
		}
		if f, err = d.doc.AddField(name, typ); err != nil {
			return nil, err
		}
	}
	if err := d.applyOptions(e, f.ID); err != nil {
		return nil, err
	}
	if hasFormula {
		return &pendingFormula{fieldID: f.ID, typed: formula}, nil
	}
	return nil, nil
}

// valueFits says whether a cell with something in it reads as a value of a type.
func valueFits(typ, cell string) bool {
	t := strings.TrimSpace(cell)
	switch typ {
	case "number":
		return numberCell.MatchString(t)
	case "checkbox":
		_, ok := checkboxWords[strings.ToLower(t)]
		return ok
	case "date":
		_, err := time.Parse("2006-01-02", cell)
		return err == nil && dateCell.MatchString(cell)
	case "select":
		return !strings.Contains(cell, ",")
	case "note", "noteMulti":
		links := len(database.SplitNoteLinks(cell))
		return links > 0 && (links == 1 || typ == "noteMulti") && strings.TrimSpace(anyLink.ReplaceAllString(cell, " ")) == ""
	}
	return true
}

// retype changes a field's type as the app does: every stored value stays as it is,
// whether it reads as the new type or not, and what does not is counted.
func (d *designer) retype(fieldID, typ string, newFormula bool) error {
	before := *d.doc.FieldByID(fieldID)
	took, keeps := d.doc.TakesFormulas(fieldID), d.doc.KeepsFormulas(fieldID)
	values, misfits := 0, 0
	for _, row := range d.doc.Rows {
		cell := row.Cells[fieldID]
		if strings.TrimSpace(cell) == "" || d.doc.CellFormula(row.ID, fieldID) != "" {
			continue
		}
		values++
		if !valueFits(typ, cell) {
			misfits++
		}
	}
	if err := d.doc.RetypeField(fieldID, typ); err != nil {
		return err
	}
	takes := d.doc.TakesFormulas(fieldID)
	if keeps && !took && takes && !newFormula && values > 0 {
		return fmt.Errorf("%s still has a formula from before it was a %s field, which would replace its values. Add \"formula\": null to keep the values.", before.Name, before.Type)
	}
	if keeps && took && !takes {
		d.note("%s keeps its formula, which a %s field does not use.", before.Name, typ)
	}
	if misfits > 0 {
		d.note("%d of %d values in %s do not fit a %s field. They are kept as they are.", misfits, values, before.Name, typ)
	}
	for _, v := range d.views() {
		uses := v.Type == "board" && v.GroupByFieldID == fieldID && typ != "select"
		for _, rule := range v.Filters {
			uses = uses || (rule.FieldID == fieldID && !slices.Contains(database.FilterOps(typ), rule.Op))
		}
		if uses {
			d.note("Check the view \"%s\": it filters or groups by %s in a way a %s field does not offer.", v.Name, before.Name, typ)
		}
	}
	return nil
}

func optionNames(f database.Field) string {
	names := make([]string, 0, len(f.Options))
	for _, o := range f.Options {
		names = append(names, o.Value)
	}
	return strings.Join(names, ", ")
}

func hasOption(f database.Field, value string) bool {
	return slices.ContainsFunc(f.Options, func(o database.SelectOption) bool { return o.Value == value })
}

func noSuchOption(f database.Field, value string) error {
	return fmt.Errorf("%s has no option \"%s\". Options: %s", f.Name, value, optionNames(f))
}

func (d *designer) applyOptions(e designEntry, fieldID string) error {
	renames, err := e.object("renameOptions")
	if err != nil {
		return err
	}
	options, hasOptions, err := e.texts("options")
	if err != nil {
		return err
	}
	colors, err := e.object("optionColors")
	if err != nil {
		return err
	}
	if renames == nil && !hasOptions && colors == nil {
		return nil
	}
	f := *d.doc.FieldByID(fieldID)
	if !database.IsSelectType(f.Type) {
		return fmt.Errorf("%s is a %s field, which has no options.", f.Name, f.Type)
	}
	if f.OptionsSource != nil {
		return fmt.Errorf("%s takes its options from notes, which is set in the app.", f.Name)
	}
	if renames != nil && f.Type != "select" {
		return fmt.Errorf("Options are renamed in a select field, and %s is a %s field.", f.Name, f.Type)
	}
	for _, from := range sortedKeys(renames) {
		to, ok := renames[from].(string)
		if !ok {
			return fmt.Errorf("%s.renameOptions must give each option a name", e.where)
		}
		if to = optionValue(to); to == "" {
			return errors.New("An option needs a name.")
		}
		f = *d.doc.FieldByID(fieldID)
		if !hasOption(f, from) {
			return noSuchOption(f, from)
		}
		if to == from {
			continue
		}
		if slices.ContainsFunc(f.Options, func(o database.SelectOption) bool {
			return o.Value != from && (o.Value == to || o.Label == to)
		}) {
			return fmt.Errorf("%s already has an option \"%s\".", f.Name, to)
		}
		if err := d.doc.RenameSelectOption(fieldID, from, to); err != nil {
			return err
		}
	}
	if hasOptions {
		f = *d.doc.FieldByID(fieldID)
		values := []string{}
		for _, raw := range options {
			value := optionValue(raw)
			if value == "" {
				return errors.New("An option needs a name.")
			}
			if slices.Contains(values, value) {
				return fmt.Errorf("%s is given the option \"%s\" twice.", f.Name, value)
			}
			values = append(values, value)
		}
		for _, o := range f.Options {
			if uses := d.doc.OptionUses(fieldID, o.Value); uses > 0 && !slices.Contains(values, o.Value) {
				return fmt.Errorf("The option \"%s\" of %s is still used, by records: %d. Keep it in options, or change those records first.", o.Value, f.Name, uses)
			}
		}
		if err := d.doc.SetSelectOptions(fieldID, values); err != nil {
			return err
		}
	}
	for _, value := range sortedKeys(colors) {
		f = *d.doc.FieldByID(fieldID)
		if !hasOption(f, value) {
			return noSuchOption(f, value)
		}
		color, _ := colors[value].(string)
		if colors[value] != nil && !slices.Contains(database.OptionColors, color) {
			return fmt.Errorf("Unknown option color \"%s\". Colors: %s", shown(colors[value]), strings.Join(database.OptionColors, ", "))
		}
		if err := d.doc.SetOptionColor(fieldID, value, color); err != nil {
			return err
		}
	}
	return nil
}

func (d *designer) applyFormula(p pendingFormula) error {
	f := *d.doc.FieldByID(p.fieldID)
	if !d.doc.TakesFormulas(f.ID) {
		return fmt.Errorf("%s is a %s field, which takes no formula. Formulas go in text, number, date and checkbox fields.", f.Name, f.Type)
	}
	if !strings.HasPrefix(strings.TrimSpace(p.typed), "=") {
		return fmt.Errorf("A formula starts with =, not \"%s\".", p.typed)
	}
	if d.doc.ColumnFormula(f.ID) == "" {
		taken := 0
		for _, row := range d.doc.Rows {
			if strings.TrimSpace(row.Cells[f.ID]) != "" || d.doc.CellFormula(row.ID, f.ID) != "" {
				taken++
			}
		}
		if taken > 0 {
			return fmt.Errorf("%s has values a formula would replace, in records: %d. Put the formula in a new field, or empty those first.", f.Name, taken)
		}
	}
	if problem := d.doc.SetColumnFormula(f.ID, p.typed); problem != "" {
		return fmt.Errorf("The formula for %s does not work: %s.", f.Name, problem)
	}
	return nil
}

func (d *designer) applyViews(entries []designEntry) error {
	for _, e := range entries {
		if err := d.applyView(e); err != nil {
			return err
		}
	}
	return nil
}

func (d *designer) applyView(e designEntry) error {
	key, existing, err := e.text("view")
	if err != nil {
		return err
	}
	name, named, err := e.text("name")
	if err != nil {
		return err
	}
	typ, typed, err := e.text("type")
	if err != nil {
		return err
	}
	if typed && !slices.Contains(viewTypes, typ) {
		return fmt.Errorf("Unknown view type \"%s\". Types: %s", typ, strings.Join(viewTypes, ", "))
	}
	match, hasMatch, err := e.text("match")
	if err != nil {
		return err
	}
	if hasMatch && match != "all" && match != "any" {
		return fmt.Errorf("%s.match must be all or any", e.where)
	}
	group, grouped, err := e.text("groupBy")
	if err != nil {
		return err
	}

	var v database.View
	if existing {
		if v, err = d.findView(key); err != nil {
			return err
		}
		if !e.changes("view") {
			return fmt.Errorf("%s changes nothing. Give what to change for %s.", e.where, v.Name)
		}
		if typed && typ != v.Type {
			return fmt.Errorf("%s is a %s view and stays one. Add a new %s view instead.", v.Name, v.Type, typ)
		}
	} else if !typed {
		typ = "table"
	}
	if named {
		if name, err = d.freeViewName(name, v.ID); err != nil {
			return err
		}
	}
	if !existing {
		// The view the app opens on stays the same: the user may be looking at it.
		active := d.doc.ActiveViewID
		if v, err = d.doc.AddView(typ); err != nil {
			return err
		}
		if err := d.doc.SetActiveView(active); err != nil {
			return err
		}
		if !named {
			name, named = d.unusedViewName(typ, v.ID), true
		}
	}
	if named {
		if err := d.doc.RenameView(v.ID, name); err != nil {
			return err
		}
		v = *d.doc.ViewByID(v.ID)
	}
	if grouped {
		f, err := d.viewField(group)
		if err != nil {
			return err
		}
		if v.Type != "board" {
			return fmt.Errorf("Only a board groups its records, and %s is a %s.", v.Name, v.Type)
		}
		if f.Type != "select" {
			return fmt.Errorf("A board groups by a select field, and %s is a %s field.", f.Name, f.Type)
		}
		if err := d.doc.SetBoardGroup(v.ID, f.ID); err != nil {
			return err
		}
	} else if !existing && v.Type == "board" && d.doc.BoardGroup(v) == nil {
		return fmt.Errorf("A board groups by a select field, and %s has none.", d.doc.Title)
	}
	if err := d.applyViewFields(e, v); err != nil {
		return err
	}
	if err := d.applyFilters(e, v, match); err != nil {
		return err
	}
	return d.applySorts(e, v)
}

// unusedViewName is the name the app gives a new view: Table, Table 2, and so on.
func (d *designer) unusedViewName(typ, selfID string) string {
	base := "Table"
	if typ == "board" {
		base = "Board"
	}
	name := base
	for n := 2; ; n++ {
		if _, err := d.freeViewName(name, selfID); err == nil {
			return name
		}
		name = fmt.Sprintf("%s %d", base, n)
	}
}

func (d *designer) applyViewFields(e designEntry, v database.View) error {
	names, given, err := e.texts("fields")
	if err != nil || !given {
		return err
	}
	ids := []string{}
	for _, name := range names {
		f, err := d.viewField(name)
		if err != nil {
			return err
		}
		if !slices.Contains(ids, f.ID) {
			ids = append(ids, f.ID)
		}
	}
	if len(ids) == 0 {
		return fmt.Errorf("%s needs at least one field to show.", v.Name)
	}
	return d.doc.SetViewFields(v.ID, ids)
}

func (d *designer) applyFilters(e designEntry, v database.View, match string) error {
	if e.values["filters"] != nil {
		entries, err := designList(e.values["filters"], e.where+".filters", filterSettings)
		if err != nil {
			return err
		}
		rules := []database.FilterRule{}
		for _, entry := range entries {
			rule, err := d.filterRule(entry)
			if err != nil {
				return err
			}
			rules = append(rules, rule)
		}
		if err := d.doc.SetViewFilters(v.ID, rules, v.FilterConjunction); err != nil {
			return err
		}
	}
	if match == "" {
		return nil
	}
	return d.doc.SetFilterMatch(v.ID, match == "any")
}

func (d *designer) filterRule(e designEntry) (database.FilterRule, error) {
	none := database.FilterRule{}
	key, ok, err := e.text("field")
	if err != nil {
		return none, err
	}
	if !ok {
		return none, fmt.Errorf("%s needs a field", e.where)
	}
	f, err := d.viewField(key)
	if err != nil {
		return none, err
	}
	if err := knownField(f); err != nil {
		return none, err
	}
	op, _, err := e.text("op")
	if err != nil {
		return none, err
	}
	if ops := database.FilterOps(f.Type); !slices.Contains(ops, op) {
		return none, fmt.Errorf("A %s field such as %s has no filter \"%s\". Filters: %s", f.Type, f.Name, op, strings.Join(ops, ", "))
	}
	raw := e.values["value"]
	if !database.FilterNeedsValue(op) {
		if raw != nil {
			return none, fmt.Errorf("The filter \"%s\" on %s takes no value.", op, f.Name)
		}
		return database.FilterRule{FieldID: f.ID, Op: op}, nil
	}
	// One value, whatever the field holds: an option of a list, or text to look for
	// in a note link.
	as := f
	switch f.Type {
	case "multiSelect":
		as.Type = "select"
	case "note", "noteMulti":
		as.Type = "text"
	}
	value, _, err := cellFor(as, raw, "")
	if err != nil {
		return none, err
	}
	if strings.TrimSpace(value) == "" {
		return none, fmt.Errorf("The filter \"%s\" on %s needs a value.", op, f.Name)
	}
	if database.IsSelectType(f.Type) && f.OptionsSource == nil && !hasOption(f, value) {
		return none, noSuchOption(f, value)
	}
	return database.FilterRule{FieldID: f.ID, Op: op, Value: value}, nil
}

func (d *designer) applySorts(e designEntry, v database.View) error {
	entries, err := designList(e.values["sorts"], e.where+".sorts", sortSettings)
	if err != nil || e.values["sorts"] == nil {
		return err
	}
	rules := []database.SortRule{}
	for _, entry := range entries {
		key, ok, err := entry.text("field")
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%s needs a field", entry.where)
		}
		f, err := d.viewField(key)
		if err != nil {
			return err
		}
		direction, given, err := entry.text("direction")
		if err != nil {
			return err
		}
		if !given {
			direction = "asc"
		}
		if direction != "asc" && direction != "desc" {
			return fmt.Errorf("%s.direction must be asc or desc", entry.where)
		}
		rules = append(rules, database.SortRule{FieldID: f.ID, Direction: direction})
	}
	return d.doc.SetViewSorts(v.ID, rules)
}

// --- writing ---

// needFreeProperties refuses a field named like a property someone added to a record
// page: the page has room for one of the two. names are the database's properties as
// they were.
func needFreeProperties(ctx context.Context, b Backend, visible func(string) bool, names []string, doc *database.Doc) error {
	if !slices.ContainsFunc(doc.PageProperties(), func(name string) bool { return !slices.Contains(names, name) }) {
		return nil
	}
	dir := database.FormDirFromCSVPath(doc.Path)
	for _, row := range doc.Rows {
		page := doc.Pages[row.ID]
		if page == "" || database.FormDirContaining(page) != dir || !pageInReach(ctx, b, visible, page) {
			continue
		}
		note, err := pageBackend(b).ReadNote(ctx, page)
		if err != nil {
			continue
		}
		if taken := doc.TakenProperty(names, note.Body); taken != "" {
			return fmt.Errorf("The record page %s has a property of its own named \"%s\", which the field would replace. Use another name, or take the property off that page first.", page, taken)
		}
	}
	return nil
}

// mirrorPages brings every record page the client may write in step with its row,
// which a changed field changes too. The app does it for each page it opens; an
// assistant reads them without the app. The database is already written by then, so
// a page that cannot be is counted, not an error. names are the database's properties
// as they were.
func mirrorPages(ctx context.Context, b Backend, ops *database.Ops, visible func(string) bool, names []string, doc *database.Doc) (failed int) {
	dir := database.FormDirFromCSVPath(doc.Path)
	for _, row := range doc.Rows {
		page := doc.Pages[row.ID]
		if page == "" || database.FormDirContaining(page) != dir {
			continue
		}
		left := false
		_, err := mirrorPage(ctx, b, ops, visible, page, func(text string) (string, bool) {
			next, ok := doc.PageAfterDesign(names, row, text)
			left = !ok
			return next, ok
		})
		if err != nil || left {
			failed++
		}
	}
	return failed
}

func pagesNote(failed int) string {
	return fmt.Sprintf("Record pages not updated: %d. Each one catches up when it is opened in ZenNotes.", failed)
}

// withNotes adds what the client should know about a change, when there is any.
func withNotes(out orderedResult, notes []string) orderedResult {
	if len(notes) == 0 {
		return out
	}
	return append(out, struct {
		key   string
		value any
	}{"notes", notes})
}

// databaseDestination is where a new database would go: the subpath in the vault's
// spelling, and the last word on its own folder, whose name a counter may change. It
// is a folder create_note could use, scope or no scope, so never the inside of
// another database, a hidden folder, or a link, where no listing would find it.
func databaseDestination(ctx context.Context, b Backend, folder vault.NoteFolder, subpath string) (string, func(string) error, error) {
	sb, ok := b.(*scopedBackend)
	if !ok {
		sb = newScopedBackend(b, Scope{Access: AccessWrite})
	}
	v, err := sb.load(ctx)
	if err != nil {
		return "", nil, err
	}
	sub, err := v.destination(folder, subpath)
	if err != nil {
		return "", nil, err
	}
	return sub, func(formDir string) error {
		if !v.visible(formDir) || v.occupied(formDir) {
			return v.createRefusal()
		}
		return nil
	}, nil
}

// openForDesign opens the database a call changes.
func openForDesign(ctx context.Context, a args, b Backend) (*database.Ops, func(string) bool, *database.Doc, error) {
	ops, visible, err := databaseAccess(ctx, b, AccessWrite)
	if err != nil {
		return nil, nil, nil, err
	}
	ref, err := a.requireString("database")
	if err != nil {
		return nil, nil, nil, err
	}
	doc, err := openDatabase(ops, visible, ref)
	return ops, visible, doc, err
}

const fieldsSchema = `{"type":"array","items":{"type":"object","properties":{
"field":{"type":"string","description":"The existing field to change: its name or id. Leave it out to add a field."},
"name":{"type":"string","description":"Its name, or its new name. Each field of a database has its own."},
"type":{"type":"string","enum":["` + "%s" + `"],"description":"Default for a new field: text. Changing it keeps every stored value."},
"options":{"type":"array","items":{"type":"string"},"description":"select and multiSelect: the whole list of options, in order. An option that records still use cannot be left out."},
"optionColors":{"type":"object","description":"Option to color: ` + "%s" + `. null takes a color off.","additionalProperties":{"type":["string","null"]}},
"renameOptions":{"type":"object","description":"select: old option to new name. The records, filters and board columns using it follow.","additionalProperties":{"type":"string"}},
"formula":{"type":["string","null"],"description":"text, number, date and checkbox: a formula every record works out, such as =[@Price]*[@Quantity] or =SUM([Price]). [@Field] is this record's value and [Field] the whole column. null takes it off and keeps the results."}}}}`

const viewsSchema = `{"type":"array","items":{"type":"object","properties":{
"view":{"type":"string","description":"The existing view to change: its name or id. Leave it out to add a view."},
"name":{"type":"string","description":"Its name, or its new name."},
"type":{"type":"string","enum":["table","board"],"description":"For a new view. Default: table."},
"fields":{"type":"array","items":{"type":"string"},"description":"The fields it shows, in order: a table's columns, or what a board's cards carry."},
"filters":{"type":"array","description":"The whole list of filters; [] shows every record.","items":{"type":"object","properties":{
"field":{"type":"string"},
"op":{"type":"string","description":"text: is, isNot, contains, notContains, isEmpty, isNotEmpty. number: is, isNot, gt, lt, isEmpty, isNotEmpty. date: is, before, after, isEmpty, isNotEmpty. select and multiSelect: is, isNot, isEmpty, isNotEmpty. checkbox: checked, unchecked. note and noteMulti: contains, notContains, isEmpty, isNotEmpty."},
"value":{"type":["string","number"],"description":"What to compare with. isEmpty, isNotEmpty, checked and unchecked take none."}},"required":["field","op"]}},
"match":{"type":"string","enum":["all","any"],"description":"Whether a record must pass all filters or any of them. Default: all."},
"sorts":{"type":"array","description":"The whole list of sorts, the first one deciding first; [] keeps the stored order.","items":{"type":"object","properties":{
"field":{"type":"string"},
"direction":{"type":"string","enum":["asc","desc"],"description":"Default: asc."}},"required":["field"]}},
"groupBy":{"type":"string","description":"board: the select field whose options are its columns. Default for a new board: the first select field."}}}}`

func databaseDesignTools() []toolDef {
	fields := fmt.Sprintf(fieldsSchema, strings.Join(database.FieldTypes, `","`), strings.Join(database.OptionColors, ", "))
	return []toolDef{
		{
			name:        "create_database",
			description: "Create a database: a `.base` folder with its own fields and views. Without `fields` it starts with one text field, Name; without `views`, with one table. The first field names each record, so make it the title. Everything is checked first, and a call that is refused creates nothing. A name already taken gets a number. Returns the new database as describe_database does, with the `path` the other database tools take; add records with create_record.",
			schema: `{"type":"object","properties":{
"title":{"type":"string","description":"The database's name."},
"folder":{"type":"string","enum":["inbox","quick","archive"],"description":"As for create_note. Default: inbox."},
"subpath":{"type":"string","description":"POSIX subpath under the folder, such as Work/Research. Missing parents are created."},
"fields":` + fields + `,
"views":` + viewsSchema + `},"required":["title"]}`,
			handler: func(ctx context.Context, a args, b Backend) (any, error) {
				ops, _, err := databaseAccess(ctx, b, AccessWrite)
				if err != nil {
					return nil, err
				}
				rawTitle, err := a.requireString("title")
				if err != nil {
					return nil, err
				}
				title, err := designName(rawTitle, "database")
				if err != nil {
					return nil, err
				}
				if strings.HasPrefix(title, ".") {
					return nil, errors.New("A database name cannot start with a dot.")
				}
				if len(title) > 240 {
					// A folder name holds 255 bytes, and a number and `.base` may follow.
					return nil, errors.New("That database name is too long.")
				}
				folder := vault.FolderInbox
				if a["folder"] != nil {
					if folder, err = a.requireFolder("folder"); err != nil {
						return nil, err
					}
				}
				if folder == vault.FolderTrash {
					return nil, errors.New("Refusing to create a database in trash/")
				}
				subpath, _, err := a.optionalString("subpath")
				if err != nil {
					return nil, err
				}
				fields, err := designList(a["fields"], "fields", fieldSettings)
				if err != nil {
					return nil, err
				}
				views, err := designList(a["views"], "views", viewSettings)
				if err != nil {
					return nil, err
				}
				sub, allowed, err := databaseDestination(ctx, b, folder, subpath)
				if err != nil {
					return nil, err
				}
				d := &designer{doc: database.NewDoc()}
				d.doc.Title = title
				if len(fields) > 0 {
					// The fields given stand in for the one the app starts with.
					if err := d.doc.DeleteField(d.doc.TitleFieldID()); err != nil {
						return nil, err
					}
					if err := d.applyFields(fields); err != nil {
						return nil, err
					}
				}
				if len(views) > 0 {
					d.starter = d.doc.ActiveViewID
					if err := d.applyViews(views); err != nil {
						return nil, err
					}
					if err := d.doc.RemoveView(d.starter); err != nil {
						return nil, err
					}
				}
				doc, err := ops.CreateDatabaseFrom(folder, sub, title, d.doc, allowed)
				if err != nil {
					return nil, err
				}
				return withNotes(describeResult(doc), d.notes), nil
			},
		},
		{
			name:        "update_database",
			description: "Change a database's fields and views, as the app's column and view menus do. An entry with `field` or `view` changes that one, and only in what it gives; an entry without adds a new one. Entries apply in order, fields before views, and formulas once every field is in place. All of it happens or none: a call that is refused changes nothing and says why. Changing a type never drops a value; `notes` in the answer counts those that do not fit it. Records keep their ids and their pages. Returns the database as describe_database does. To remove a field or view, use delete_field or delete_view.",
			schema: `{"type":"object","properties":{` + databaseArg + `,
"fields":` + fields + `,
"views":` + viewsSchema + `},"required":["database"]}`,
			handler: func(ctx context.Context, a args, b Backend) (any, error) {
				fields, err := designList(a["fields"], "fields", fieldSettings)
				if err != nil {
					return nil, err
				}
				views, err := designList(a["views"], "views", viewSettings)
				if err != nil {
					return nil, err
				}
				ops, visible, doc, err := openForDesign(ctx, a, b)
				if err != nil {
					return nil, err
				}
				if len(fields) == 0 && len(views) == 0 {
					return nil, errors.New("Give fields or views to change.")
				}
				d, names := &designer{doc: doc}, doc.PageProperties()
				if len(fields) > 0 {
					if err := d.applyFields(fields); err != nil {
						return nil, err
					}
				}
				if err := d.applyViews(views); err != nil {
					return nil, err
				}
				if err := needFreeProperties(ctx, b, visible, names, doc); err != nil {
					return nil, err
				}
				written, err := ops.WriteSchema(doc.Path, doc)
				if err != nil {
					return nil, err
				}
				if len(fields) > 0 {
					if failed := mirrorPages(ctx, b, ops, visible, names, written); failed > 0 {
						d.notes = append(d.notes, pagesNote(failed))
					}
				}
				return withNotes(describeResult(written), d.notes), nil
			},
		},
		{
			name:        "delete_field",
			description: "Delete a field of a database and its value in every record. This cannot be undone, so ask the user first when records have values in it. Filters, sorts and grouping that use the field go with it. Refused while another field's formula reads it. Returns the field's name, how many records had a value in it, and the views that used it.",
			schema: `{"type":"object","properties":{` + databaseArg + `,
"field":{"type":"string","description":"The field: its name or id."}},"required":["database","field"]}`,
			handler: func(ctx context.Context, a args, b Backend) (any, error) {
				key, err := a.requireString("field")
				if err != nil {
					return nil, err
				}
				ops, visible, doc, err := openForDesign(ctx, a, b)
				if err != nil {
					return nil, err
				}
				f, err := findField(doc, key)
				if err != nil {
					return nil, err
				}
				if f.ID == doc.IDFieldID {
					return nil, errors.New("The id field cannot be deleted.")
				}
				if err := knownField(f); err != nil {
					return nil, err
				}
				if len(doc.Fields) <= 2 {
					return nil, errors.New("A database keeps at least one field.")
				}
				if readers := doc.FormulaReaders(f.ID); len(readers) > 0 {
					names := []string{}
					for _, r := range readers {
						names = append(names, r.Name)
					}
					return nil, fmt.Errorf("%s is read by the formula of: %s. Change that first.", f.Name, strings.Join(names, ", "))
				}
				values := 0
				for _, row := range doc.Rows {
					if strings.TrimSpace(row.Cells[f.ID]) != "" {
						values++
					}
				}
				used := []string{}
				for _, v := range doc.Views {
					uses := v.Type == "board" && v.GroupByFieldID == f.ID
					for _, rule := range v.Filters {
						uses = uses || rule.FieldID == f.ID
					}
					for _, rule := range v.Sorts {
						uses = uses || rule.FieldID == f.ID
					}
					if uses {
						used = append(used, v.Name)
					}
				}
				names := doc.PageProperties()
				if err := doc.DeleteField(f.ID); err != nil {
					return nil, err
				}
				written, err := ops.WriteSchema(doc.Path, doc)
				if err != nil {
					return nil, err
				}
				var notes []string
				if failed := mirrorPages(ctx, b, ops, visible, names, written); failed > 0 {
					notes = append(notes, pagesNote(failed))
				}
				return withNotes(orderedResult{{"deleted", f.Name}, {"valuesDeleted", values}, {"viewsChanged", used}}, notes), nil
			},
		},
		{
			name:        "delete_view",
			description: "Delete a view of a database. Its records and fields stay. A database keeps at least one view. Returns the view's name.",
			schema: `{"type":"object","properties":{` + databaseArg + `,
"view":{"type":"string","description":"The view: its name or id."}},"required":["database","view"]}`,
			handler: func(ctx context.Context, a args, b Backend) (any, error) {
				key, err := a.requireString("view")
				if err != nil {
					return nil, err
				}
				ops, _, doc, err := openForDesign(ctx, a, b)
				if err != nil {
					return nil, err
				}
				v, err := (&designer{doc: doc}).findView(key)
				if err != nil {
					return nil, err
				}
				if len(doc.Views) <= 1 {
					return nil, errors.New("A database keeps at least one view.")
				}
				if err := doc.RemoveView(v.ID); err != nil {
					return nil, err
				}
				if _, err := ops.WriteSchema(doc.Path, doc); err != nil {
					return nil, err
				}
				return orderedResult{{"deleted", v.Name}}, nil
			},
		},
	}
}
