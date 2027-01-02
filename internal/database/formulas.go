package database

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"strconv"
	"strings"
	"time"
)

// Formulas in a database: `={@f-budget}-{@f-actual}`, `=SUM({f-actual})`.
//
// A formula lives on its field in schema.json (`formula` for the column,
// `cellFormulas` for single cells) and its RESULT in data.csv, so a program
// that changes a cell has to work the results out again or it leaves old
// totals behind. This is a port of the desktop's
// packages/shared-domain/src/database-formulas.ts, which is the specification:
// both answer to testdata/database-formulas.cases.json, and a rule changes
// there first. formulas_entry.go reads a formula as a person types it.

const (
	formulaMaxLength = 8192
	formulaMaxDepth  = 64
	// The desktop has these same three limits, so a formula neither program can
	// finish answers the same error in both: how many steps may stand on each
	// other in one formula, the same across the columns formulas read from each
	// other, and the longest text one makes, in UTF-16 units, which is what a
	// spreadsheet cell holds.
	formulaMaxSteps   = 200
	formulaMaxNesting = 1000
	formulaMaxText    = 32767
)

// The error values a formula can answer.
const (
	errDivZero  = "#DIV/0!"
	errName     = "#NAME?"
	errValue    = "#VALUE!"
	errRef      = "#REF!"
	errNum      = "#NUM!"
	errNA       = "#N/A"
	errCircular = "#CIRC!"
	errSyntax   = "#ERROR!"
)

// schemaType is the field's type as schema.json has it: Type reads a missing
// one as text, and such a field takes no formula.
func (f *Field) schemaType() string {
	if f.raw == nil {
		return f.Type
	}
	return f.raw.String("type")
}

// takesFormulas says which fields hold formulas. Selects and note links hold
// picked values, and the id column is the row's identity.
func (f *Field) takesFormulas(idFieldID string) bool {
	if f.ID == idFieldID {
		return false
	}
	switch f.schemaType() {
	case "text", "number", "date", "checkbox":
		return true
	}
	return false
}

// asFormula is a stored value that is a formula, or "": schema.json is a file
// people edit, so anything else there reads as no formula.
func asFormula(v any) string {
	s, ok := v.(string)
	if !ok || !strings.HasPrefix(s, "=") || jsTrim(s) == "=" {
		return ""
	}
	return s
}

// cellFormula is the stored formula behind a cell, its own or its column's, or
// "". A null in cellFormulas is a plain value typed over the column's formula.
func (f *Field) cellFormula(rowID string) string {
	if f.raw == nil {
		return ""
	}
	if own, ok := f.raw.Object("cellFormulas").Get(rowID); ok {
		if own == nil {
			return ""
		}
		if formula := asFormula(own); formula != "" {
			return formula
		}
	}
	formula, _ := f.raw.Get("formula")
	return asFormula(formula)
}

func (f *Field) hasFormulas() bool {
	if f.raw == nil {
		return false
	}
	formula, _ := f.raw.Get("formula")
	return asFormula(formula) != "" || len(f.raw.Object("cellFormulas").Keys()) > 0
}

// CellFormula is the stored formula that works a cell out, or "" for a cell
// that holds a plain value.
func (d *Doc) CellFormula(rowID, fieldID string) string {
	f := d.FieldByID(fieldID)
	if f == nil || !f.takesFormulas(d.IDFieldID) {
		return ""
	}
	return f.cellFormula(rowID)
}

// ColumnFormula is a column's formula with columns named as a person reads
// them (`=[@Budget]-[@Actual]`), or "".
func (d *Doc) ColumnFormula(fieldID string) string {
	f := d.FieldByID(fieldID)
	if f == nil || f.raw == nil || !f.takesFormulas(d.IDFieldID) {
		return ""
	}
	return showFormula(f.raw.String("formula"), d.Fields)
}

// dropCellFormula makes one cell plain: null over its column's formula, or no
// entry where only the cell had one. Entries of rows that are gone go too.
func (d *Doc) dropCellFormula(f *Field, rowID string) {
	old := f.raw.Object("cellFormulas")
	kept := NewObject()
	for _, id := range old.Keys() {
		if id != rowID && d.RowByID(id) != nil {
			v, _ := old.Get(id)
			kept.Set(id, v)
		}
	}
	if _, column := f.raw.Get("formula"); column && d.RowByID(rowID) != nil {
		kept.Set(rowID, nil)
	}
	f.raw.Delete("cellFormulas")
	if len(kept.Keys()) > 0 {
		f.raw.Set("cellFormulas", kept)
	}
}

// Recalc works out every formula of the database into its rows.
func (d *Doc) Recalc() {
	d.Rows = RecalcRows(d.Fields, d.IDFieldID, d.Rows, time.Now())
}

// RecalcRows is rows with their formulas worked out; now says which day TODAY
// is, in its own time zone. It never fails: a formula that cannot be worked
// out answers an error value such as #DIV/0!. The rows given are left as they
// were, and come back themselves when nothing changed.
func RecalcRows(fields []Field, idFieldID string, rows []Row, now time.Time) []Row {
	var calculated []*Field
	for i := range fields {
		if f := &fields[i]; f.takesFormulas(idFieldID) && f.hasFormulas() {
			calculated = append(calculated, f)
		}
	}
	if len(calculated) == 0 {
		return rows
	}
	year, month, day := now.Date()
	c := newCalculation(fields, idFieldID, rows, float64(dayNumber(int64(year), int64(month), int64(day))))
	out := rows
	changed := false
	for i, row := range rows {
		copied := false
		for _, f := range calculated {
			if f.cellFormula(row.ID) == "" {
				continue
			}
			result := writeCell(f, c.cell(f, i))
			if row.Cells[f.ID] == result {
				continue
			}
			if !changed {
				changed = true
				out = append([]Row(nil), rows...)
			}
			if !copied {
				copied = true
				row.Cells = maps.Clone(row.Cells)
				if row.Cells == nil {
					row.Cells = map[string]string{}
				}
				out[i] = row
			}
			row.Cells[f.ID] = result
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Reading a formula
// ---------------------------------------------------------------------------

// What keeps a formula from being read, in the desktop's words.
var (
	errFormulaQuote   = errors.New("A text is missing its closing quote")
	errFormulaBracket = errors.New("A column name is missing its closing bracket")
	errFormulaLong    = errors.New("The formula is too long")
	errFormulaSteps   = errors.New("The formula has too many steps")
	errFormulaDeep    = errors.New("The formula is nested too deep")
	errFormulaShort   = errors.New("The formula ends too soon")
	errFormulaClose   = errors.New("A ) is missing")
	errFormulaBefore  = errors.New("Something is missing before this point")
	errFormulaBetween = errors.New("Something is missing between two parts")
)

func formulaStray(ch rune) error { return fmt.Errorf("\"%c\" does not belong here", ch) }

type tokenKind uint8

const (
	tokNumber tokenKind = iota
	tokText
	tokWord
	tokOp
	tokOpen
	tokClose
	tokComma
	tokRef
)

type formulaToken struct {
	kind tokenKind
	text string
	num  float64
	ref  formulaRef
}

// formulaRef names a column: by field id in braces, or by name in brackets.
type formulaRef struct {
	id, name string
	byID     bool
	thisRow  bool
}

// readBracket reads `[Name]`, `[@Name]` or `[@[Name]]` at at, and where it
// ends. A `'` escapes the character after it, as in Excel.
func readBracket(text []rune, at int) (formulaRef, int, bool) {
	ref := formulaRef{}
	i := at + 1
	is := func(i int, r rune) bool { return i < len(text) && text[i] == r }
	if is(i, '@') {
		ref.thisRow = true
		i++
	}
	nested := is(i, '[')
	if nested {
		i++
	}
	var name strings.Builder
	for ; i < len(text); i++ {
		switch {
		case text[i] == '\'' && i+1 < len(text):
			i++
			name.WriteRune(text[i])
		case text[i] == ']':
			if nested {
				if !is(i+1, ']') {
					return ref, 0, false
				}
				i++
			}
			ref.name = jsTrim(name.String())
			return ref, i + 1, true
		default:
			name.WriteRune(text[i])
		}
	}
	return ref, 0, false
}

// readBrace reads `{field-id}` or `{@field-id}`.
func readBrace(text []rune, at int) (formulaRef, int, bool) {
	for end := at + 1; end < len(text); end++ {
		if text[end] != '}' {
			continue
		}
		id := string(text[at+1 : end])
		ref := formulaRef{byID: true, thisRow: strings.HasPrefix(id, "@")}
		ref.id = strings.TrimPrefix(id, "@")
		return ref, end + 1, ref.id != ""
	}
	return formulaRef{}, 0, false
}

func readReference(text []rune, at int) (formulaRef, int, bool) {
	if text[at] == '[' {
		return readBracket(text, at)
	}
	return readBrace(text, at)
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }
func isWordStart(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// numberEnd is where the number at at ends: digits, a fraction, an exponent.
func numberEnd(text []rune, at int) int {
	digits := func(i int) int {
		for i < len(text) && isDigit(text[i]) {
			i++
		}
		return i
	}
	i := digits(at)
	if i < len(text) && text[i] == '.' {
		end := digits(i + 1)
		if i == at && end == i+1 {
			return at
		}
		i = end
	}
	if i < len(text) && (text[i] == 'e' || text[i] == 'E') {
		j := i + 1
		if j < len(text) && (text[j] == '+' || text[j] == '-') {
			j++
		}
		if end := digits(j); end > j {
			i = end
		}
	}
	return i
}

func tokenizeFormula(source string) ([]formulaToken, error) {
	text := []rune(source)
	out := []formulaToken{}
	i := 0
	if len(text) > 0 && text[0] == '=' {
		i = 1
	}
	for i < len(text) {
		ch := text[i]
		switch {
		case isJSSpace(ch):
			i++
		case ch == '"':
			var value strings.Builder
			for i++; ; i++ {
				if i >= len(text) {
					return nil, errFormulaQuote
				}
				if text[i] == '"' {
					if i+1 >= len(text) || text[i+1] != '"' {
						break
					}
					i++
				}
				value.WriteRune(text[i])
			}
			i++
			out = append(out, formulaToken{kind: tokText, text: value.String()})
		case ch == '[' || ch == '{':
			ref, end, ok := readReference(text, i)
			if !ok {
				return nil, errFormulaBracket
			}
			out = append(out, formulaToken{kind: tokRef, ref: ref})
			i = end
		case isDigit(ch) || ch == '.':
			end := numberEnd(text, i)
			if end == i {
				return nil, formulaStray(ch)
			}
			out = append(out, formulaToken{kind: tokNumber, num: jsNumber(string(text[i:end]))})
			i = end
		case isWordStart(ch):
			start := i
			for i < len(text) && (isWordStart(text[i]) || isDigit(text[i]) || text[i] == '.') {
				i++
			}
			out = append(out, formulaToken{kind: tokWord, text: strings.ToUpper(string(text[start:i]))})
		case ch == '(':
			out = append(out, formulaToken{kind: tokOpen})
			i++
		case ch == ')':
			out = append(out, formulaToken{kind: tokClose})
			i++
		case ch == ',' || ch == ';':
			// A spreadsheet in a locale with decimal commas separates with `;`.
			out = append(out, formulaToken{kind: tokComma})
			i++
		default:
			if i+1 < len(text) {
				if pair := string(text[i : i+2]); pair == "<>" || pair == "<=" || pair == ">=" {
					out = append(out, formulaToken{kind: tokOp, text: pair})
					i += 2
					continue
				}
			}
			if !strings.ContainsRune("+-*/^&=<>%", ch) {
				return nil, formulaStray(ch)
			}
			out = append(out, formulaToken{kind: tokOp, text: string(ch)})
			i++
		}
	}
	return out, nil
}

type nodeKind uint8

const (
	nodeValue nodeKind = iota
	nodeRef
	nodeUnary
	nodeBinary
	nodeCall
)

type formulaNode struct {
	kind  nodeKind
	value scalar
	ref   formulaRef
	// op is the operator, or the name of the function called.
	op   string
	args []*formulaNode

	height int
	// Worked out once for each calculation, which parses its own nodes.
	fixedKnown, fixed bool
	constant          *operand
}

var formulaLevels = [][]string{
	{"=", "<>", "<", ">", "<=", ">="},
	{"&"},
	{"+", "-"},
	{"*", "/"},
	{"^"},
}

type formulaParser struct {
	tokens []formulaToken
	pos    int
	depth  int
}

func parseFormula(text string) (*formulaNode, error) {
	if len(text) > formulaMaxLength && utf16Length(text) > formulaMaxLength {
		return nil, errFormulaLong
	}
	tokens, err := tokenizeFormula(text)
	if err != nil {
		return nil, err
	}
	p := &formulaParser{tokens: tokens}
	node, err := p.level(0)
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.tokens) {
		return nil, errFormulaBetween
	}
	return node, nil
}

func (p *formulaParser) more() bool { return p.pos < len(p.tokens) }

func (p *formulaParser) at(kind tokenKind) bool {
	return p.more() && p.tokens[p.pos].kind == kind
}

// takeOp consumes the next token when it is one of ops.
func (p *formulaParser) takeOp(ops ...string) (string, bool) {
	if !p.at(tokOp) {
		return "", false
	}
	for _, op := range ops {
		if p.tokens[p.pos].text == op {
			p.pos++
			return op, true
		}
	}
	return "", false
}

// onTop makes node stand on its parts. 1+1+1... puts each sum on top of the last
// one, however flat it looks.
func onTop(node *formulaNode) (*formulaNode, error) {
	for _, part := range node.args {
		node.height = max(node.height, part.height)
	}
	node.height++
	if node.height > formulaMaxSteps {
		return nil, errFormulaSteps
	}
	return node, nil
}

func (p *formulaParser) level(n int) (*formulaNode, error) {
	if n == len(formulaLevels) {
		return p.unary()
	}
	left, err := p.level(n + 1)
	if err != nil {
		return nil, err
	}
	for {
		op, ok := p.takeOp(formulaLevels[n]...)
		if !ok {
			return left, nil
		}
		right, err := p.level(n + 1)
		if err != nil {
			return nil, err
		}
		if left, err = onTop(&formulaNode{kind: nodeBinary, op: op, args: []*formulaNode{left, right}}); err != nil {
			return nil, err
		}
	}
}

// unary reads a sign, which binds tighter than ^ as in every spreadsheet:
// -2^2 is 4.
func (p *formulaParser) unary() (*formulaNode, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > formulaMaxDepth {
		return nil, errFormulaDeep
	}
	if op, ok := p.takeOp("-", "+"); ok {
		arg, err := p.unary()
		if err != nil {
			return nil, err
		}
		return onTop(&formulaNode{kind: nodeUnary, op: op, args: []*formulaNode{arg}})
	}
	node, err := p.primary()
	if err != nil {
		return nil, err
	}
	for {
		if _, ok := p.takeOp("%"); !ok {
			return node, nil
		}
		if node, err = onTop(&formulaNode{kind: nodeUnary, op: "%", args: []*formulaNode{node}}); err != nil {
			return nil, err
		}
	}
}

func (p *formulaParser) primary() (*formulaNode, error) {
	if !p.more() {
		return nil, errFormulaShort
	}
	token := p.tokens[p.pos]
	p.pos++
	switch token.kind {
	case tokNumber:
		return &formulaNode{value: number(token.num)}, nil
	case tokText:
		return &formulaNode{value: text(token.text)}, nil
	case tokRef:
		return &formulaNode{kind: nodeRef, ref: token.ref}, nil
	case tokOpen:
		node, err := p.level(0)
		if err != nil {
			return nil, err
		}
		// The last brackets close themselves, as Excel lets them.
		if p.more() {
			if !p.at(tokClose) {
				return nil, errFormulaClose
			}
			p.pos++
		}
		return node, nil
	case tokWord:
		if p.at(tokOpen) {
			p.pos++
			args, err := p.arguments(token.text)
			if err != nil {
				return nil, err
			}
			return onTop(&formulaNode{kind: nodeCall, op: token.text, args: args})
		}
		if token.text == "TRUE" || token.text == "FALSE" {
			return &formulaNode{value: boolean(token.text == "TRUE")}, nil
		}
		return &formulaNode{value: failure(errName)}, nil
	}
	return nil, errFormulaBefore
}

// arguments reads what is between the brackets of the function called name. One left empty
// (`IF(a,,b)`) is a blank.
func (p *formulaParser) arguments(name string) ([]*formulaNode, error) {
	args := []*formulaNode{}
	if p.at(tokClose) {
		p.pos++
		return args, nil
	}
	for p.more() {
		arg := &formulaNode{}
		if !p.at(tokComma) && !p.at(tokClose) {
			var err error
			if arg, err = p.level(0); err != nil {
				return nil, err
			}
		}
		args = append(args, arg)
		if !p.more() {
			break
		}
		after := p.tokens[p.pos].kind
		p.pos++
		if after == tokClose {
			break
		}
		if after != tokComma {
			return nil, fmt.Errorf("%s is missing a comma", name)
		}
		if !p.more() {
			args = append(args, &formulaNode{})
		}
	}
	return args, nil
}

func formulaFieldByName(fields []Field, name string) *Field {
	for i := range fields {
		if fields[i].Name == name {
			return &fields[i]
		}
	}
	lower := jsLower(name)
	for i := range fields {
		if jsLower(jsTrim(fields[i].Name)) == lower {
			return &fields[i]
		}
	}
	return nil
}

var formulaNameEscapes = strings.NewReplacer("'", "''", "[", "'[", "]", "']", "#", "'#", "@", "'@")

// showFormula is a stored formula as a person reads it: columns by name.
func showFormula(stored string, fields []Field) string {
	return mapReferences([]rune(stored), func(ref formulaRef, source string) string {
		if !ref.byID {
			return source
		}
		for _, f := range fields {
			if f.ID == ref.id {
				name := formulaNameEscapes.Replace(f.Name)
				if ref.thisRow {
					return "[@" + name + "]"
				}
				return "[" + name + "]"
			}
		}
		return "[#REF!]"
	})
}

// ---------------------------------------------------------------------------
// Working a database out
// ---------------------------------------------------------------------------

// calculatedColumn is what one calculation knows of a column: the results of
// its formula cells so far, and the whole column once something asked for it.
type calculatedColumn struct {
	done       []scalar
	have       []bool
	running    []bool
	collecting bool
	values     *operand
}

type calculation struct {
	fields    []Field
	idFieldID string
	rows      []Row
	today     float64

	byID    map[string]*Field
	byName  map[string]*Field
	columns map[string]*calculatedColumn
	parsed  map[string]*formulaNode
	// answers holds what the functions with criteria answered, by answerKey.
	answers     map[string]scalar
	columnsSeen int

	circular bool
	nesting  int
}

func newCalculation(fields []Field, idFieldID string, rows []Row, today float64) *calculation {
	c := &calculation{
		fields: fields, idFieldID: idFieldID, rows: rows, today: today,
		byID:    make(map[string]*Field, len(fields)),
		byName:  map[string]*Field{},
		columns: map[string]*calculatedColumn{},
		parsed:  map[string]*formulaNode{},
		answers: map[string]scalar{},
	}
	for i := range fields {
		c.byID[fields[i].ID] = &fields[i]
	}
	return c
}

func (c *calculation) columnOf(f *Field) *calculatedColumn {
	column := c.columns[f.ID]
	if column == nil {
		column = &calculatedColumn{
			done: make([]scalar, len(c.rows)), have: make([]bool, len(c.rows)), running: make([]bool, len(c.rows)),
		}
		c.columns[f.ID] = column
	}
	return column
}

func (c *calculation) cell(f *Field, row int) scalar {
	formula := ""
	if f.takesFormulas(c.idFieldID) {
		formula = f.cellFormula(c.rows[row].ID)
	}
	if formula == "" {
		return readCell(f, c.rows[row].Cells[f.ID])
	}
	column := c.columnOf(f)
	if column.have[row] {
		return column.done[row]
	}
	if column.running[row] {
		return c.circle()
	}
	column.running[row] = true
	result := failure(errSyntax)
	if node := c.parse(formula); node != nil {
		result = c.evaluate(node, row, false).one()
	}
	column.running[row] = false
	column.done[row], column.have[row] = result, true
	return result
}

func (c *calculation) parse(formula string) *formulaNode {
	node, ok := c.parsed[formula]
	if !ok {
		// A formula that does not read stays a nil node, and is not read again.
		node, _ = parseFormula(formula)
		c.parsed[formula] = node
	}
	return node
}

// column is every cell of a column, in row order. Reading one needs each of
// its own cells, which may need the column: stopping there also keeps a column
// of `=SUM([itself])` from going one call deeper for every row.
func (c *calculation) column(f *Field) operand {
	column := c.columnOf(f)
	if column.values != nil {
		return *column.values
	}
	if column.collecting {
		return listOf([]scalar{c.circle()})
	}
	column.collecting = true
	values := make([]scalar, len(c.rows))
	for row := range c.rows {
		values[row] = c.cell(f, row)
	}
	column.collecting = false
	whole := listOf(values)
	column.values = &whole
	return whole
}

func (c *calculation) circle() scalar {
	c.circular = true
	return failure(errCircular)
}

func (c *calculation) named(ref formulaRef) *Field {
	if ref.byID {
		return c.byID[ref.id]
	}
	field, ok := c.byName[ref.name]
	if !ok {
		field = formulaFieldByName(c.fields, ref.name)
		c.byName[ref.name] = field
	}
	return field
}

// isFixed says whether a part of a formula comes out the same on every row, so
// a column of `[@Cost]/SUM([Cost])` adds the column up once, not per row.
func (c *calculation) isFixed(node *formulaNode, asList bool) bool {
	if node.fixedKnown {
		return node.fixed
	}
	fixed := true
	switch node.kind {
	case nodeRef:
		fixed = asList && !node.ref.thisRow
	case nodeUnary, nodeBinary:
		for _, arg := range node.args {
			fixed = fixed && c.isFixed(arg, asList)
		}
	case nodeCall:
		fn, ok := formulaFunctions[node.op]
		fixed = ok
		for i, arg := range node.args {
			fixed = fixed && c.isFixed(arg, fn.takesList(i))
		}
	}
	node.fixedKnown, node.fixed = true, fixed
	return fixed
}

func (c *calculation) evaluate(node *formulaNode, row int, asList bool) operand {
	if node.kind == nodeValue {
		return single(node.value)
	}
	if c.nesting >= formulaMaxNesting {
		return single(failure(errSyntax))
	}
	c.nesting++
	defer func() { c.nesting-- }()
	if node.kind == nodeRef {
		field := c.named(node.ref)
		if field == nil {
			if node.ref.byID || node.ref.name == errRef {
				return single(failure(errRef))
			}
			return single(failure(errName))
		}
		if asList && !node.ref.thisRow {
			return c.column(field)
		}
		return single(c.cell(field, row))
	}
	if !c.isFixed(node, asList) {
		return c.compute(node, row, asList)
	}
	if node.constant != nil {
		return *node.constant
	}
	value := c.compute(node, row, asList)
	// A result cut short by the circle being walked is this walk's alone.
	if !value.has(errCircular) {
		node.constant = &value
	}
	return value
}

func (c *calculation) compute(node *formulaNode, row int, asList bool) operand {
	switch node.kind {
	case nodeUnary:
		arg := c.evaluate(node.args[0], row, asList)
		if !arg.isList {
			return single(unary(node.op, arg.value))
		}
		out := make([]scalar, len(arg.list))
		for i, v := range arg.list {
			out[i] = unary(node.op, v)
		}
		return listOf(out)
	case nodeBinary:
		left := c.evaluate(node.args[0], row, asList)
		right := c.evaluate(node.args[1], row, asList)
		if !left.isList && !right.isList {
			return single(binary(node.op, left.value, right.value))
		}
		out := make([]scalar, max(len(left.list), len(right.list)))
		for i := range out {
			out[i] = binary(node.op, left.broadcast(i), right.broadcast(i))
		}
		return listOf(out)
	}
	return single(c.call(node.op, node.args, row))
}

func (c *calculation) call(name string, args []*formulaNode, row int) scalar {
	fn, ok := formulaFunctions[name]
	if !ok {
		return failure(errName)
	}
	if len(args) < fn.min || len(args) > fn.max {
		return failure(errSyntax)
	}
	value := func(i int) scalar { return c.evaluate(args[i], row, false).one() }
	// These work out only the branch they need: the other may be the very
	// division by zero the test guards against.
	switch name {
	case "IF", "IFS":
		for i := 0; i+1 < len(args); i += 2 {
			truth := toBoolean(value(i))
			if truth.isFailure() {
				return truth
			}
			if truth.b {
				return value(i + 1)
			}
			if name == "IF" {
				if len(args) > 2 {
					return value(2)
				}
				return boolean(false)
			}
		}
		return failure(errNA)
	case "IFERROR":
		first := value(0)
		if first.isFailure() {
			return value(1)
		}
		return first
	}
	values := make([]operand, len(args))
	for i, arg := range args {
		values[i] = c.evaluate(arg, row, fn.takesList(i))
	}
	if !fn.seesErrors {
		for _, v := range values {
			if !v.isList && v.value.isFailure() {
				return v.value
			}
		}
	}
	// A COUNT sees past errors in a column, but not past its own circle.
	if c.circular {
		for _, v := range values {
			if v.has(errCircular) {
				return failure(errCircular)
			}
		}
	}
	if !fn.byCriteria {
		return fn.run(c, values)
	}
	// Rows of one category ask the same thing: the answer is worked out once.
	key := c.answerKey(name, values)
	answer, ok := c.answers[key]
	if !ok {
		answer = fn.run(c, values)
		c.answers[key] = answer
	}
	return answer
}

// answerKey names a question by its function, its columns and its criteria. A
// column goes by a number and not its address, which a later one could reuse.
func (c *calculation) answerKey(name string, args []operand) string {
	key := []byte(name)
	for _, arg := range args {
		if arg.isList {
			if arg.index.id == 0 {
				c.columnsSeen++
				arg.index.id = c.columnsSeen
			}
			key = append(key, '#')
			key = strconv.AppendInt(key, int64(arg.index.id), 10)
			continue
		}
		key = append(key, '|', byte('0'+arg.value.kind))
		key = strconv.AppendBool(key, arg.value.b)
		key = strconv.AppendUint(key, math.Float64bits(arg.value.n), 16)
		key = strconv.AppendQuote(key, arg.value.s)
	}
	return string(key)
}

// ---------------------------------------------------------------------------
// Values
// ---------------------------------------------------------------------------

type scalarKind uint8

const (
	kindBlank scalarKind = iota
	kindNumber
	kindText
	kindBoolean
	// kindDay is a day counted from 1970-01-01, so days subtract and add as
	// numbers.
	kindDay
	kindFailure
)

// scalar is one value: n holds a number or a day, s a text or an error value.
type scalar struct {
	kind scalarKind
	b    bool
	n    float64
	s    string
}

func number(n float64) scalar     { return scalar{kind: kindNumber, n: n} }
func text(s string) scalar        { return scalar{kind: kindText, s: s} }
func boolean(b bool) scalar       { return scalar{kind: kindBoolean, b: b} }
func dayValue(day float64) scalar { return scalar{kind: kindDay, n: day} }
func failure(code string) scalar  { return scalar{kind: kindFailure, s: code} }

func (v scalar) isFailure() bool { return v.kind == kindFailure }
func (v scalar) isNumeric() bool { return v.kind == kindNumber || v.kind == kindDay }

// operand is an argument: one value, or a column of them.
type operand struct {
	value  scalar
	list   []scalar
	isList bool
	// index is shared by every copy of a column, so rows that each look
	// something up in it go through it once.
	index *columnIndex
}

func single(v scalar) operand      { return operand{value: v} }
func listOf(list []scalar) operand { return operand{list: list, isList: true, index: &columnIndex{}} }

// one is the value where a single one goes.
func (o operand) one() scalar {
	if !o.isList {
		return o.value
	}
	return o.at(0)
}

func (o operand) all() []scalar {
	if o.isList {
		return o.list
	}
	return []scalar{o.value}
}

func (o operand) at(i int) scalar {
	if !o.isList && i == 0 {
		return o.value
	}
	if i < len(o.list) {
		return o.list[i]
	}
	return scalar{}
}

// broadcast is the value beside row i of another column: a single value stands
// beside every row. A column cut short by a circle is one error long.
func (o operand) broadcast(i int) scalar {
	if !o.isList {
		return o.value
	}
	return o.at(i)
}

func (o operand) has(code string) bool {
	if !o.isList {
		return o.value.isFailure() && o.value.s == code
	}
	for _, v := range o.list {
		if v.isFailure() && v.s == code {
			return true
		}
	}
	return false
}

// readCell reads a stored cell. A text column whose cell reads `42` holds a
// number to a formula, as a spreadsheet cell would.
func readCell(f *Field, cell string) scalar {
	kind := f.schemaType()
	if kind == "checkbox" {
		return boolean(boolTrue[jsLower(jsTrim(cell))])
	}
	trimmed := jsTrim(cell)
	if trimmed == "" {
		return scalar{}
	}
	switch kind {
	case "number":
		if n, ok := cellNumber(trimmed); ok {
			return number(n)
		}
	case "date":
		if day, ok := dayFromISO(trimmed); ok {
			return dayValue(day)
		}
	default:
		if n, ok := plainNumber(trimmed); ok {
			return number(n)
		}
	}
	return text(cell)
}

// writeCell is a result as the cell stores it.
func writeCell(f *Field, v scalar) string {
	kind := f.schemaType()
	if v.isFailure() {
		return v.s
	}
	if kind == "checkbox" {
		truth := toBoolean(v)
		if truth.isFailure() {
			return truth.s
		}
		return strconv.FormatBool(truth.b)
	}
	switch v.kind {
	case kindBoolean:
		return strconv.FormatBool(v.b)
	case kindText:
		return v.s
	case kindNumber:
		if !isFinite(v.n) {
			return errNum
		}
		if kind != "date" {
			return numberText(v.n)
		}
	case kindBlank:
		return ""
	}
	if iso := isoFromDay(v.n); iso != "" {
		return iso
	}
	return errNum
}

// toNumber is a number value, or the failure that stops it from being one.
func toNumber(v scalar) scalar {
	switch v.kind {
	case kindNumber, kindFailure:
		return v
	case kindDay:
		return number(v.n)
	case kindBoolean:
		if v.b {
			return number(1)
		}
	case kindText:
		trimmed := jsTrim(v.s)
		if n, ok := cellNumber(trimmed); ok {
			return number(n)
		}
		if day, ok := dayFromISO(trimmed); ok {
			return number(day)
		}
		return failure(errValue)
	}
	return number(0)
}

func toText(v scalar) string {
	switch v.kind {
	case kindNumber:
		return numberText(v.n)
	case kindBoolean:
		if v.b {
			return "TRUE"
		}
		return "FALSE"
	case kindDay:
		return isoFromDay(v.n)
	}
	return v.s
}

// toBoolean is a true or false value, or the failure in its place.
func toBoolean(v scalar) scalar {
	if v.kind == kindBoolean {
		return v
	}
	if v.kind == kindText {
		switch jsLower(jsTrim(v.s)) {
		case "true":
			return boolean(true)
		case "false":
			return boolean(false)
		}
		return failure(errValue)
	}
	n := toNumber(v)
	if n.isFailure() {
		return n
	}
	return boolean(n.n != 0)
}

// compareScalars orders two values as a spreadsheet does: numbers before text
// before TRUE and FALSE, text without case, a blank equal to 0, "" and FALSE.
// The answer is a difference and not a sign, since an infinity less itself is
// not a number, which is neither equal, less nor more.
func compareScalars(a, b scalar) float64 {
	if a.kind == kindNumber && b.kind == kindNumber {
		return compareNumbers(a.n, b.n)
	}
	blankAs := func(v, other scalar) scalar {
		if v.kind != kindBlank {
			return v
		}
		switch other.kind {
		case kindText:
			return text("")
		case kindBoolean:
			return boolean(false)
		}
		return number(0)
	}
	x, y := blankAs(a, b), blankAs(b, a)
	l, r := dayBeside(x, y), dayBeside(y, x)
	rank := func(v scalar) float64 {
		switch v.kind {
		case kindBoolean:
			return 2
		case kindText:
			return 1
		}
		return 0
	}
	if rank(l) != rank(r) {
		return rank(l) - rank(r)
	}
	if l.kind == kindText {
		return float64(compareUTF16(jsLower(l.s), jsLower(r.s)))
	}
	return compareNumbers(toNumber(l).n, toNumber(r).n)
}

// dayBeside is v, or the day it names: a date typed as text in a formula
// ("2026-12-04") still meets a date.
func dayBeside(v, other scalar) scalar {
	if v.kind == kindText && other.kind == kindDay {
		if day, ok := dayFromISO(jsTrim(v.s)); ok {
			return dayValue(day)
		}
	}
	return v
}

// compareNumbers finds two numbers equal when their cells would read the same:
// 0.1 + 0.2 is 0.3.
func compareNumbers(x, y float64) float64 {
	apart := x - y
	// Further apart than one step of the 15th digit, they need no rounding.
	if apart == 0 || !(math.Abs(apart) <= 1e-14*math.Max(math.Abs(x), math.Abs(y))) {
		return apart
	}
	return fifteenDigits(x) - fifteenDigits(y)
}

// addNumbers is x + y, and 0 where only the tail binary fractions leave is
// left of it.
func addNumbers(x, y float64) float64 {
	n := x + y
	if math.Abs(n) < 1e-15*math.Max(math.Abs(x), math.Abs(y)) {
		return 0
	}
	return n
}

func unary(op string, v scalar) scalar {
	n := toNumber(v)
	switch {
	case n.isFailure():
		return n
	case op == "-":
		return number(-n.n)
	case op == "%":
		return number(n.n / 100)
	}
	return v
}

func binary(op string, a, b scalar) scalar {
	if a.isFailure() {
		return a
	}
	if b.isFailure() {
		return b
	}
	if op == "&" {
		return join("", toText(a), toText(b))
	}
	if holds, ok := comparison(op, a, b); ok {
		return boolean(holds)
	}
	if op == "+" || op == "-" {
		a, b = dayBeside(a, b), dayBeside(b, a)
	}
	x, y := toNumber(a), toNumber(b)
	if x.isFailure() {
		return x
	}
	if y.isFailure() {
		return y
	}
	switch op {
	case "+", "-":
		if op == "-" {
			y.n = -y.n
		}
		n := addNumbers(x.n, y.n)
		// A date moved by days is a date; two dates apart are a number of days.
		aDay, bDay := a.kind == kindDay, b.kind == kindDay
		if aDay != bDay && !(op == "-" && bDay) {
			return dayValue(n)
		}
		return finite(n)
	case "*":
		return finite(x.n * y.n)
	case "/":
		if y.n == 0 {
			return failure(errDivZero)
		}
		return finite(x.n / y.n)
	}
	return power(x.n, y.n)
}

func power(x, y float64) scalar {
	if x == 0 && y < 0 {
		return failure(errDivZero)
	}
	return finite(jsPow(x, y))
}

// comparison answers one of the six comparing operators; ok is false for any
// other.
func comparison(op string, a, b scalar) (holds, ok bool) {
	switch op {
	case "=":
		return compareScalars(a, b) == 0, true
	case "<>":
		return compareScalars(a, b) != 0, true
	case "<":
		return compareScalars(a, b) < 0, true
	case ">":
		return compareScalars(a, b) > 0, true
	case "<=":
		return compareScalars(a, b) <= 0, true
	case ">=":
		return compareScalars(a, b) >= 0, true
	}
	return false, false
}

func finite(n float64) scalar {
	if isFinite(n) {
		return number(n)
	}
	return failure(errNum)
}

// join is strings.Join, measured before it is made.
func join(separator string, parts ...string) scalar {
	size := utf16Length(separator) * max(0, len(parts)-1)
	for _, part := range parts {
		size += utf16Length(part)
	}
	if size > formulaMaxText {
		return failure(errValue)
	}
	return text(strings.Join(parts, separator))
}
