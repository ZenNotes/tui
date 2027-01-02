package database

import (
	"fmt"
	"slices"
	"strings"
)

// Taking a formula in as a person, or an assistant, types it: columns by name,
// curly quotes and all. Ports of storeFormula, straightenQuotes, formulaProblem
// and setColumnFormula in the desktop's database-formulas.ts, held to the same
// answers by the `entered` cases of testdata/database-formulas.cases.json.

// formulaArguments is what goes between a function's brackets, as the desktop
// shows it while a formula is typed.
var formulaArguments = map[string]string{
	"ABS":        "number",
	"AND":        "test, …",
	"AVERAGE":    "[Column]",
	"AVERAGEIF":  "[Column], criteria, [Average column]",
	"CONCAT":     "text, …",
	"COUNT":      "[Column]",
	"COUNTA":     "[Column]",
	"COUNTBLANK": "[Column]",
	"COUNTIF":    "[Column], criteria",
	"COUNTIFS":   "[Column], criteria, …",
	"DATE":       "year, month, day",
	"DAY":        "date",
	"DAYS":       "end, start",
	"EDATE":      "date, months",
	"EOMONTH":    "date, months",
	"IF":         "test, then, else",
	"IFERROR":    "value, if error",
	"IFS":        "test, value, …",
	"INT":        "number",
	"ISBLANK":    "value",
	"ISNUMBER":   "value",
	"LEFT":       "text, count",
	"LEN":        "text",
	"LOWER":      "text",
	"MAX":        "[Column]",
	"MEDIAN":     "[Column]",
	"MID":        "text, start, count",
	"MIN":        "[Column]",
	"MOD":        "number, divisor",
	"MONTH":      "date",
	"NOT":        "test",
	"OR":         "test, …",
	"POWER":      "number, power",
	"PRODUCT":    "[Column]",
	"RIGHT":      "text, count",
	"ROUND":      "number, digits",
	"ROUNDDOWN":  "number, digits",
	"ROUNDUP":    "number, digits",
	"SQRT":       "number",
	"SUBSTITUTE": "text, old, new",
	"SUM":        "[Column]",
	"SUMIF":      "[Column], criteria, [Sum column]",
	"SUMIFS":     "[Sum column], [Column], criteria, …",
	"TEXTJOIN":   "separator, skip empty, [Column]",
	"TODAY":      "",
	"TRIM":       "text",
	"UPPER":      "text",
	"WEEKDAY":    "date",
	"XLOOKUP":    "value, [Look in], [Return], if missing",
	"YEAR":       "date",
}

func isCurlyQuote(r rune) bool { return r >= '\u201c' && r <= '\u201f' }

// straightenQuotes reads the curly quotes phone keyboards and copied text put
// around a text as straight ones. Inside straight quotes, and in a column's name,
// a curly quote is just text.
func straightenQuotes(source []rune) []rune {
	const (
		outside = iota
		straight
		curly
	)
	out := make([]rune, 0, len(source))
	open := outside
	for i := 0; i < len(source); i++ {
		ch := source[i]
		isCurly := isCurlyQuote(ch)
		asRead := ch
		if isCurly {
			asRead = '"'
		}
		switch {
		case open == straight:
			if ch == '"' {
				open = outside
			}
			out = append(out, ch)
		case open == curly:
			if isCurly || ch == '"' {
				open = outside
			}
			out = append(out, asRead)
		case ch == '[' || ch == '{':
			_, end, ok := readReference(source, i)
			if !ok {
				end = len(source)
			}
			out = append(out, source[i:end]...)
			i = end - 1
		default:
			if isCurly {
				open = curly
			} else if ch == '"' {
				open = straight
			}
			out = append(out, asRead)
		}
	}
	return out
}

// mapReferences is source with each column reference outside quotes replaced.
func mapReferences(source []rune, replace func(ref formulaRef, source string) string) string {
	var out strings.Builder
	for i := 0; i < len(source); {
		switch source[i] {
		case '"':
			end := i + 1
			for end < len(source) && source[end] != '"' {
				end++
			}
			end = min(end+1, len(source))
			out.WriteString(string(source[i:end]))
			i = end
			continue
		case '[', '{':
			if ref, end, ok := readReference(source, i); ok {
				out.WriteString(replace(ref, string(source[i:end])))
				i = end
				continue
			}
		}
		out.WriteRune(source[i])
		i++
	}
	return out.String()
}

// storeFormula is a typed formula as it is stored: columns by id. A name that is
// no column yet stays a name, and starts working when a column gets it.
func storeFormula(typed string, fields []Field) string {
	stored := mapReferences(straightenQuotes([]rune(jsTrim(typed))), func(ref formulaRef, source string) string {
		if ref.byID {
			return source
		}
		field := formulaFieldByName(fields, ref.name)
		if field == nil {
			return source
		}
		if ref.thisRow {
			return "{@" + field.ID + "}"
		}
		return "{" + field.ID + "}"
	})
	tokens, err := tokenizeFormula(stored)
	if err != nil {
		return stored
	}
	open := 0
	for _, token := range tokens {
		switch token.kind {
		case tokOpen:
			open++
		case tokClose:
			open--
		}
	}
	return stored + strings.Repeat(")", max(0, open))
}

const refGone = "Uses a column that was deleted"

// formulaProblem is what stops a stored formula from being worked out, in words,
// or "".
func formulaProblem(stored string, fields []Field) string {
	node, err := parseFormula(stored)
	if err != nil {
		return err.Error()
	}
	return nodeProblem(node, fields)
}

func nodeProblem(node *formulaNode, fields []Field) string {
	switch node.kind {
	case nodeRef:
		if node.ref.byID {
			for _, f := range fields {
				if f.ID == node.ref.id {
					return ""
				}
			}
			return refGone
		}
		if formulaFieldByName(fields, node.ref.name) != nil {
			return ""
		}
		if node.ref.name == errRef {
			return refGone
		}
		return fmt.Sprintf("No column named \"%s\"", node.ref.name)
	case nodeCall:
		fn, ok := formulaFunctions[node.op]
		if !ok {
			return "No function named " + node.op
		}
		if len(node.args) < fn.min || len(node.args) > fn.max {
			takes := formulaArguments[node.op]
			if takes == "" {
				takes = "nothing"
			}
			return node.op + " takes " + takes
		}
	}
	for _, arg := range node.args {
		if problem := nodeProblem(arg, fields); problem != "" {
			return problem
		}
	}
	return ""
}

// SetColumnFormula gives a whole column a typed formula, or says in words why it
// cannot be worked out and changes nothing. Cells with a value or formula of their
// own keep it.
func (d *Doc) SetColumnFormula(fieldID, typed string) (problem string) {
	f := d.FieldByID(fieldID)
	stored := storeFormula(typed, d.Fields)
	if problem := formulaProblem(stored, d.Fields); problem != "" {
		return problem
	}
	f.raw.Set("formula", stored)
	return ""
}

// ClearColumnFormula takes a column's formula away, its cells' own included. The
// results stay behind as plain values.
func (d *Doc) ClearColumnFormula(fieldID string) {
	if f := d.FieldByID(fieldID); f != nil && f.raw != nil {
		f.raw.Delete("formula")
		f.raw.Delete("cellFormulas")
	}
}

// pointFormulasAt stores the formulas that read a field anew, so one that has it by
// name has it by id.
func (d *Doc) pointFormulasAt(id string) {
	follow := func(o *Object, key string) {
		v, _ := o.Get(key)
		if formula := asFormula(v); formula != "" && slices.Contains(formulaReads(formula, d.Fields), id) {
			o.Set(key, storeFormula(formula, d.Fields))
		}
	}
	for _, f := range d.Fields {
		if f.raw == nil {
			continue
		}
		follow(f.raw, "formula")
		if own := f.raw.Object("cellFormulas"); own != nil {
			for _, rowID := range own.Keys() {
				follow(own, rowID)
			}
		}
	}
}

// KeepsFormulas says whether a field has formulas in the schema, its column's or
// its cells', even one of a type that takes none and leaves them unused.
func (d *Doc) KeepsFormulas(fieldID string) bool {
	f := d.FieldByID(fieldID)
	return f != nil && f.hasFormulas()
}

// TakesFormulas says whether a field's type and place let it hold a formula.
func (d *Doc) TakesFormulas(fieldID string) bool {
	f := d.FieldByID(fieldID)
	return f != nil && f.takesFormulas(d.IDFieldID)
}

// formulas are the stored formulas a field works cells out with: its column's,
// and with cells its cells' own.
func (f *Field) formulas(idFieldID string, cells bool) []string {
	if f.raw == nil || !f.takesFormulas(idFieldID) {
		return nil
	}
	out := []string{}
	column, _ := f.raw.Get("formula")
	if formula := asFormula(column); formula != "" {
		out = append(out, formula)
	}
	if own := f.raw.Object("cellFormulas"); cells && own != nil {
		for _, rowID := range own.Keys() {
			v, _ := own.Get(rowID)
			if formula := asFormula(v); formula != "" {
				out = append(out, formula)
			}
		}
	}
	return out
}

// formulaReads are the ids of the columns a stored formula names.
func formulaReads(stored string, fields []Field) []string {
	out := []string{}
	mapReferences([]rune(stored), func(ref formulaRef, source string) string {
		if ref.byID {
			out = append(out, ref.id)
		} else if f := formulaFieldByName(fields, ref.name); f != nil {
			out = append(out, f.ID)
		}
		return source
	})
	return out
}

// FormulaReaders are the other fields with a formula that reads this one, in
// field order.
func (d *Doc) FormulaReaders(fieldID string) []Field {
	out := []Field{}
	for i := range d.Fields {
		f := &d.Fields[i]
		if f.ID == fieldID {
			continue
		}
		for _, formula := range f.formulas(d.IDFieldID, true) {
			if indexOf(formulaReads(formula, d.Fields), fieldID) >= 0 {
				out = append(out, *f)
				break
			}
		}
	}
	return out
}

// CircularFields are the columns that depend on their own result: through the
// column formulas alone, which a database with no records has too, or in a cell
// that works out to #CIRC!. The rows must be worked out.
func (d *Doc) CircularFields() map[string]bool {
	reads := map[string][]string{}
	for i := range d.Fields {
		f := &d.Fields[i]
		for _, formula := range f.formulas(d.IDFieldID, false) {
			reads[f.ID] = formulaReads(formula, d.Fields)
		}
	}
	out := map[string]bool{}
	for start := range reads {
		seen := map[string]bool{}
		next := append([]string{}, reads[start]...)
		for len(next) > 0 && !out[start] {
			id := next[len(next)-1]
			next = next[:len(next)-1]
			if id == start {
				out[start] = true
			} else if !seen[id] {
				seen[id] = true
				next = append(next, reads[id]...)
			}
		}
	}
	for i := range d.Fields {
		f := &d.Fields[i]
		if len(f.formulas(d.IDFieldID, true)) == 0 {
			continue
		}
		for _, row := range d.Rows {
			if row.Cells[f.ID] == errCircular && f.cellFormula(row.ID) != "" {
				out[f.ID] = true
			}
		}
	}
	return out
}
