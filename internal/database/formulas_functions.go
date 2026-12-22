package database

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// The functions a formula can call, in the order and with the rules of
// FUNCTIONS in the desktop's database-formulas.ts.

type formulaFunction struct {
	min, max int
	// lists says which arguments take a whole column. A column anywhere else
	// means this row's cell, as Excel reads one where one value goes.
	lists func(i int) bool
	// seesErrors lets errors in the arguments reach the function instead of
	// being its answer.
	seesErrors bool
	// byCriteria marks the functions that go through whole columns for each
	// row that asks, whose answers a calculation keeps.
	byCriteria bool
	run        func(c *calculation, args []operand) scalar
}

func (f formulaFunction) takesList(i int) bool { return f.lists != nil && f.lists(i) }

func everyArgument(int) bool { return true }

func argumentsAt(at ...int) func(int) bool {
	return func(i int) bool { return slices.Contains(at, i) }
}

const manyArguments = 255

var formulaFunctions = map[string]formulaFunction{
	"SUM":        {min: 1, max: manyArguments, lists: everyArgument, run: total},
	"AVERAGE":    {min: 1, max: manyArguments, lists: everyArgument, run: average},
	"COUNT":      {min: 1, max: manyArguments, lists: everyArgument, seesErrors: true, run: counting(scalar.isNumeric)},
	"COUNTA":     {min: 1, max: manyArguments, lists: everyArgument, seesErrors: true, run: counting(func(v scalar) bool { return v.kind != kindBlank })},
	"COUNTBLANK": {min: 1, max: 1, lists: everyArgument, seesErrors: true, run: counting(func(v scalar) bool { return v.kind == kindBlank || v == text("") })},
	"MIN": {min: 1, max: manyArguments, lists: everyArgument, run: overNumbers(true, func(numbers []float64) scalar {
		return extreme(numbers, math.Min)
	})},
	"MAX": {min: 1, max: manyArguments, lists: everyArgument, run: overNumbers(true, func(numbers []float64) scalar {
		return extreme(numbers, math.Max)
	})},
	"MEDIAN": {min: 1, max: manyArguments, lists: everyArgument, run: overNumbers(false, func(numbers []float64) scalar {
		if len(numbers) == 0 {
			return failure(errNum)
		}
		slices.Sort(numbers)
		middle := len(numbers) / 2
		if len(numbers)%2 == 1 {
			return number(numbers[middle])
		}
		return number((numbers[middle-1] + numbers[middle]) / 2)
	})},
	"PRODUCT": {min: 1, max: manyArguments, lists: everyArgument, run: overNumbers(false, func(numbers []float64) scalar {
		product := 1.0
		for _, n := range numbers {
			product *= n
		}
		return finite(product)
	})},
	"SUMIF": {min: 2, max: 3, byCriteria: true, lists: argumentsAt(0, 2), run: func(c *calculation, args []operand) scalar {
		return total(c, matched(args))
	}},
	"AVERAGEIF": {min: 2, max: 3, byCriteria: true, lists: argumentsAt(0, 2), run: func(c *calculation, args []operand) scalar {
		return average(c, matched(args))
	}},
	"COUNTIF": {min: 2, max: 2, byCriteria: true, lists: argumentsAt(0), seesErrors: true, run: countMatching},
	"SUMIFS": {min: 3, max: manyArguments, byCriteria: true, lists: func(i int) bool { return i == 0 || i%2 == 1 }, run: func(c *calculation, args []operand) scalar {
		return total(c, []operand{pick(args[0], matchingRows(args[1:]))})
	}},
	"COUNTIFS": {min: 2, max: manyArguments, byCriteria: true, lists: func(i int) bool { return i%2 == 0 }, seesErrors: true, run: countMatching},
	"XLOOKUP": {min: 3, max: 4, lists: argumentsAt(1, 2), run: func(_ *calculation, args []operand) scalar {
		want := args[0].one()
		for i, v := range args[1].all() {
			if v.kind != kindBlank && !v.isFailure() && compareScalars(v, want) == 0 {
				return args[2].at(i)
			}
		}
		if len(args) == 4 {
			return args[3].one()
		}
		return failure(errNA)
	}},
	"ROUND":     {min: 1, max: 2, run: rounding(math.Round)},
	"ROUNDUP":   {min: 1, max: 2, run: rounding(math.Ceil)},
	"ROUNDDOWN": {min: 1, max: 2, run: rounding(math.Floor)},
	"INT":       {min: 1, max: 1, run: numeric(func(n []float64) scalar { return number(math.Floor(n[0])) })},
	"ABS":       {min: 1, max: 1, run: numeric(func(n []float64) scalar { return number(math.Abs(n[0])) })},
	"MOD": {min: 2, max: 2, run: numeric(func(n []float64) scalar {
		if n[1] == 0 {
			return failure(errDivZero)
		}
		// The conversion keeps the product from being fused with the
		// subtraction, which rounds once where the desktop rounds twice.
		return finite(n[0] - float64(n[1]*math.Floor(n[0]/n[1])))
	})},
	"POWER": {min: 2, max: 2, run: numeric(func(n []float64) scalar { return power(n[0], n[1]) })},
	"SQRT":  {min: 1, max: 1, run: numeric(func(n []float64) scalar { return finite(math.Sqrt(n[0])) })},
	// The calculation works these three out itself, for the branch they need.
	"IF":      {min: 2, max: 3, seesErrors: true},
	"IFS":     {min: 2, max: manyArguments, seesErrors: true},
	"IFERROR": {min: 2, max: 2, seesErrors: true},
	"AND":     {min: 1, max: manyArguments, lists: everyArgument, run: func(_ *calculation, args []operand) scalar { return logical(args, true) }},
	"OR":      {min: 1, max: manyArguments, lists: everyArgument, run: func(_ *calculation, args []operand) scalar { return logical(args, false) }},
	"NOT": {min: 1, max: 1, run: func(_ *calculation, args []operand) scalar {
		truth := toBoolean(args[0].one())
		if truth.isFailure() {
			return truth
		}
		return boolean(!truth.b)
	}},
	"ISBLANK": {min: 1, max: 1, seesErrors: true, run: func(_ *calculation, args []operand) scalar {
		return boolean(args[0].one().kind == kindBlank)
	}},
	"ISNUMBER": {min: 1, max: 1, seesErrors: true, run: func(_ *calculation, args []operand) scalar {
		return boolean(args[0].one().isNumeric())
	}},
	"CONCAT": {min: 1, max: manyArguments, lists: everyArgument, run: func(_ *calculation, args []operand) scalar {
		return join("", texts(args)...)
	}},
	"TEXTJOIN": {min: 3, max: manyArguments, lists: func(i int) bool { return i >= 2 }, run: func(_ *calculation, args []operand) scalar {
		parts := texts(args[2:])
		if skip := toBoolean(args[1].one()); skip.isFailure() || skip.b {
			parts = slices.DeleteFunc(parts, func(part string) bool { return part == "" })
		}
		return join(toText(args[0].one()), parts...)
	}},
	"LEN": {min: 1, max: 1, run: func(_ *calculation, args []operand) scalar {
		return number(float64(utf8.RuneCountInString(toText(args[0].one()))))
	}},
	"LEFT": {min: 1, max: 2, run: func(_ *calculation, args []operand) scalar {
		return sliced(args[0], args[1:], func(chars []rune, count float64) []rune { return chars[:clip(count, chars)] })
	}},
	"RIGHT": {min: 1, max: 2, run: func(_ *calculation, args []operand) scalar {
		return sliced(args[0], args[1:], func(chars []rune, count float64) []rune { return chars[len(chars)-clip(count, chars):] })
	}},
	"MID": {min: 3, max: 3, run: func(_ *calculation, args []operand) scalar {
		from := toNumber(args[1].one())
		if from.isFailure() {
			return from
		}
		if from.n < 1 {
			return failure(errValue)
		}
		start := math.Trunc(from.n) - 1
		return sliced(args[0], args[2:], func(chars []rune, count float64) []rune {
			return chars[clip(start, chars):clip(start+count, chars)]
		})
	}},
	"UPPER": {min: 1, max: 1, run: func(_ *calculation, args []operand) scalar { return text(jsUpper(toText(args[0].one()))) }},
	"LOWER": {min: 1, max: 1, run: func(_ *calculation, args []operand) scalar { return text(jsLower(toText(args[0].one()))) }},
	"TRIM": {min: 1, max: 1, run: func(_ *calculation, args []operand) scalar {
		words := strings.Split(jsTrim(toText(args[0].one())), " ")
		return text(strings.Join(slices.DeleteFunc(words, func(word string) bool { return word == "" }), " "))
	}},
	"SUBSTITUTE": {min: 3, max: 3, run: func(_ *calculation, args []operand) scalar {
		source, from, to := toText(args[0].one()), toText(args[1].one()), toText(args[2].one())
		if from == "" {
			return text(source)
		}
		return join(to, strings.Split(source, from)...)
	}},
	"TODAY": {min: 0, max: 0, run: func(c *calculation, _ []operand) scalar { return dayValue(c.today) }},
	"DATE": {min: 3, max: 3, run: numeric(func(n []float64) scalar {
		// As in a spreadsheet, DATE(26, ...) is 1926: no cell holds the year 26.
		year := math.Trunc(n[0])
		if n[0] >= 0 && n[0] < 1900 {
			year += 1900
		}
		return dayFromParts(year, math.Trunc(n[1]), math.Trunc(n[2]))
	})},
	"YEAR":    {min: 1, max: 1, run: dayPart(func(year, _, _, _ int64) int64 { return year })},
	"MONTH":   {min: 1, max: 1, run: dayPart(func(_, month, _, _ int64) int64 { return month })},
	"DAY":     {min: 1, max: 1, run: dayPart(func(_, _, date, _ int64) int64 { return date })},
	"WEEKDAY": {min: 1, max: 1, run: dayPart(func(_, _, _, weekday int64) int64 { return weekday + 1 })},
	"DAYS":    {min: 2, max: 2, run: numeric(func(n []float64) scalar { return finite(n[0] - n[1]) })},
	"EDATE":   {min: 2, max: 2, run: numeric(func(n []float64) scalar { return addMonths(n[0], n[1], false) })},
	"EOMONTH": {min: 2, max: 2, run: numeric(func(n []float64) scalar { return addMonths(n[0], n[1], true) })},
}

// numbersIn is the numbers in the arguments, or a failure: text and TRUE or
// FALSE count when written in the formula, not when they sit in a column.
func numbersIn(args []operand) ([]float64, scalar) {
	out := []float64{}
	for _, arg := range args {
		if !arg.isList {
			if arg.value.kind == kindBlank {
				continue
			}
			n := toNumber(arg.value)
			if n.isFailure() {
				return nil, n
			}
			out = append(out, n.n)
			continue
		}
		for _, v := range arg.list {
			if v.isFailure() {
				return nil, v
			}
			if v.isNumeric() {
				out = append(out, v.n)
			}
		}
	}
	return out, scalar{}
}

// onlyDays says whether what went in was dates only, so a MIN of dates is a
// date.
func onlyDays(args []operand) bool {
	seen := false
	for _, arg := range args {
		for _, v := range arg.all() {
			if v.kind == kindNumber {
				return false
			}
			seen = seen || v.kind == kindDay
		}
	}
	return seen
}

func overNumbers(keepDays bool, work func(numbers []float64) scalar) func(*calculation, []operand) scalar {
	return func(_ *calculation, args []operand) scalar {
		numbers, failed := numbersIn(args)
		if failed.isFailure() {
			return failed
		}
		result := work(numbers)
		if keepDays && result.kind == kindNumber && len(numbers) > 0 && onlyDays(args) {
			return dayValue(result.n)
		}
		return result
	}
}

func sum(numbers []float64) float64 {
	out := 0.0
	for _, n := range numbers {
		out += n
	}
	return out
}

var (
	total   = overNumbers(false, func(numbers []float64) scalar { return number(sum(numbers)) })
	average = overNumbers(true, func(numbers []float64) scalar {
		if len(numbers) == 0 {
			return failure(errDivZero)
		}
		return number(sum(numbers) / float64(len(numbers)))
	})
)

func extreme(numbers []float64, choose func(a, b float64) float64) scalar {
	if len(numbers) == 0 {
		return number(0)
	}
	out := numbers[0]
	for _, n := range numbers {
		out = choose(out, n)
	}
	return number(out)
}

func counting(counts func(scalar) bool) func(*calculation, []operand) scalar {
	return func(_ *calculation, args []operand) scalar {
		n := 0
		for _, arg := range args {
			for _, v := range arg.all() {
				if counts(v) {
					n++
				}
			}
		}
		return number(float64(n))
	}
}

// numeric is a function of numbers, one for each argument.
func numeric(work func(n []float64) scalar) func(*calculation, []operand) scalar {
	return func(_ *calculation, args []operand) scalar {
		numbers := make([]float64, len(args))
		for i, arg := range args {
			n := toNumber(arg.one())
			if n.isFailure() {
				return n
			}
			numbers[i] = n.n
		}
		return work(numbers)
	}
}

func rounding(how func(float64) float64) func(*calculation, []operand) scalar {
	return numeric(func(args []float64) scalar {
		n, places := args[0], 0.0
		if len(args) > 1 {
			places = math.Trunc(args[1])
		}
		if math.Abs(places) > 15 {
			return finite(n)
		}
		if math.IsNaN(places) || math.IsNaN(n) {
			return failure(errNum)
		}
		factor := math.Pow10(int(math.Abs(places)))
		scaled := math.Abs(n) * factor
		if places < 0 {
			scaled = math.Abs(n) / factor
		}
		rounded := math.Copysign(how(fifteenDigits(scaled)), n)
		if places < 0 {
			return finite(rounded * factor)
		}
		return finite(rounded / factor)
	})
}

func logical(args []operand, every bool) scalar {
	result := every
	for _, arg := range args {
		for _, v := range arg.all() {
			if arg.isList && (v.kind == kindBlank || v.kind == kindText) {
				continue
			}
			truth := toBoolean(v)
			if truth.isFailure() {
				return truth
			}
			if truth.b != every {
				result = !every
			}
		}
	}
	return boolean(result)
}

func texts(args []operand) []string {
	out := []string{}
	for _, arg := range args {
		for _, v := range arg.all() {
			out = append(out, toText(v))
		}
	}
	return out
}

// sliced takes some of a text's characters; a count left out is one.
func sliced(source operand, count []operand, take func(chars []rune, count float64) []rune) scalar {
	n := 1.0
	if len(count) > 0 {
		given := toNumber(count[0].one())
		if given.isFailure() {
			return given
		}
		if given.n < 0 {
			return failure(errValue)
		}
		n = math.Trunc(given.n)
	}
	return text(string(take([]rune(toText(source.one())), n)))
}

// clip is n as an index into chars.
func clip(n float64, chars []rune) int {
	switch {
	case !(n > 0):
		return 0
	case n >= float64(len(chars)):
		return len(chars)
	}
	return int(n)
}

// --- criteria ---

// matched is the column to add up in SUMIF and AVERAGEIF, only the rows that
// match kept: the third argument, or the first when it is left out.
func matched(args []operand) []operand {
	values := args[0]
	if len(args) > 2 && (args[2].isList || args[2].value.kind != kindBlank) {
		values = args[2]
	}
	return []operand{pick(values, matchingRows(args[:2]))}
}

func countMatching(_ *calculation, args []operand) scalar {
	return number(float64(len(matchingRows(args))))
}

func pick(values operand, rows []int) operand {
	out := make([]scalar, len(rows))
	for i, row := range rows {
		out[i] = values.at(row)
	}
	return listOf(out)
}

// columnIndex is a column as criteria read it: its rows by value, and its
// numbers in a row, with NaN where there is none, which is never greater or
// less than anything.
type columnIndex struct {
	id      int
	byValue map[scalar][]int
	numbers []float64
}

// valueKey is what two values share when a criterion finds them equal.
func valueKey(v scalar) (scalar, bool) {
	switch v.kind {
	case kindText:
		return text(jsLower(v.s)), true
	case kindBoolean:
		return v, true
	case kindNumber, kindDay:
		return number(fifteenDigits(v.n)), true
	}
	return v, false
}

func (o operand) rowsByValue() map[scalar][]int {
	if o.index != nil && o.index.byValue != nil {
		return o.index.byValue
	}
	rows := map[scalar][]int{}
	for i, v := range o.all() {
		if key, ok := valueKey(v); ok {
			rows[key] = append(rows[key], i)
		}
	}
	if o.index != nil {
		o.index.byValue = rows
	}
	return rows
}

func (o operand) numbersByRow() []float64 {
	if o.index != nil && o.index.numbers != nil {
		return o.index.numbers
	}
	values := o.all()
	numbers := make([]float64, len(values))
	for i, v := range values {
		switch v.kind {
		case kindNumber:
			numbers[i] = fifteenDigits(v.n)
		case kindDay:
			numbers[i] = v.n
		default:
			numbers[i] = math.NaN()
		}
	}
	if o.index != nil {
		o.index.numbers = numbers
	}
	return numbers
}

// matchingRows is the rows every (column, criterion) pair lets through.
func matchingRows(pairs []operand) []int {
	var out []int
	for i := 0; i+1 < len(pairs); i += 2 {
		rows := rowsThatMatch(pairs[i], pairs[i+1].one())
		if i == 0 {
			out = rows
			continue
		}
		both := []int{}
		for _, row := range out {
			if _, found := slices.BinarySearch(rows, row); found {
				both = append(both, row)
			}
		}
		out = both
	}
	return out
}

func rowsThatMatch(column operand, raw scalar) []int {
	op, want, test := criterion(raw)
	if test == nil && op == "=" {
		key, _ := valueKey(want)
		return column.rowsByValue()[key]
	}
	out := []int{}
	if test != nil {
		for i, v := range column.all() {
			if test(v) {
				out = append(out, i)
			}
		}
		return out
	}
	n := fifteenDigits(toNumber(want).n)
	for i, v := range column.numbersByRow() {
		holds := v != n
		switch op {
		case "<":
			holds = v < n
		case ">":
			holds = v > n
		case "<=":
			holds = v <= n
		case ">=":
			holds = v >= n
		}
		if holds {
			out = append(out, i)
		}
	}
	return out
}

// criterion is what SUMIF and its kin look for: a value to equal, or text such
// as `">100"`, `"<>Done"` or `"Rent*"`. One without a test compares want: equal
// to a value of any kind, or against a number.
func criterion(raw scalar) (op string, want scalar, test func(scalar) bool) {
	op, want = "=", raw
	switch raw.kind {
	case kindFailure:
		return op, want, func(scalar) bool { return false }
	case kindBlank:
		want = number(0)
	case kindText:
		rest := raw.s
		for _, sign := range []string{"<>", "<=", ">=", "=", "<", ">"} {
			if strings.HasPrefix(rest, sign) {
				op, rest = sign, rest[len(sign):]
				break
			}
		}
		if rest == "" {
			// `"="` finds blanks and `"<>"` everything else.
			return op, want, func(v scalar) bool { return (toText(v) == "") == (op == "=") }
		}
		want = text(rest)
		trimmed := jsTrim(rest)
		if n, ok := plainNumber(trimmed); ok {
			want = number(n)
		} else if day, ok := dayFromISO(trimmed); ok {
			want = dayValue(day)
		} else if lower := strings.ToLower(rest); lower == "true" || lower == "false" {
			want = boolean(lower == "true")
		}
	}
	if want.kind == kindText && (op == "=" || op == "<>") {
		if op == "=" && !strings.ContainsAny(want.s, "*?~") {
			return op, want, nil
		}
		matches := wildcard(jsLower(want.s))
		return op, want, func(v scalar) bool { return (v.kind == kindText && matches(jsLower(v.s))) == (op == "=") }
	}
	if want.kind == kindText || (want.kind == kindBoolean && op != "=") {
		return op, want, func(v scalar) bool {
			if v.kind != want.kind {
				return op == "<>"
			}
			holds, _ := comparison(op, v, want)
			return holds
		}
	}
	return op, want, nil
}

// wildcard matches a pattern where `*` is any characters and `?` one, `~`
// before either to mean it. Two pointers and one step back, never a regular
// expression: the pattern is the user's. A character is a UTF-16 unit, as on
// the desktop, so an emoji takes two `?`.
func wildcard(pattern string) func(string) bool {
	type part struct {
		unit      uint16
		many, one bool
	}
	parts := []part{}
	units := utf16Units(pattern)
	for i := 0; i < len(units); i++ {
		if units[i] == '~' && i+1 < len(units) {
			i++
			parts = append(parts, part{unit: units[i]})
			continue
		}
		parts = append(parts, part{unit: units[i], many: units[i] == '*', one: units[i] == '?'})
	}
	return func(s string) bool {
		source := utf16Units(s)
		p, t, star, mark := 0, 0, -1, 0
		for t < len(source) {
			switch {
			case p < len(parts) && !parts[p].many && (parts[p].one || parts[p].unit == source[t]):
				p++
				t++
			case p < len(parts) && parts[p].many:
				star, mark = p, t
				p++
			case star >= 0:
				p = star + 1
				mark++
				t = mark
			default:
				return false
			}
		}
		for p < len(parts) && parts[p].many {
			p++
		}
		return p == len(parts)
	}
}

// --- dates ---

func dayPart(read func(year, month, date, weekday int64) int64) func(*calculation, []operand) scalar {
	return numeric(func(n []float64) scalar {
		day, ok := wholeDay(n[0])
		if !ok {
			return failure(errNum)
		}
		year, month, date := civilDate(day)
		return number(float64(read(year, month, date, ((day+4)%7+7)%7)))
	})
}

// addMonths is the same day some months on, or the last one a shorter month
// has.
func addMonths(n, months float64, endOfMonth bool) scalar {
	day, ok := wholeDay(n)
	if !ok {
		return failure(errNum)
	}
	year, month, date := civilDate(day)
	last, ok := makeDay(float64(year), float64(month)+math.Trunc(months)+1, 0)
	if !ok {
		return failure(errNum)
	}
	lastYear, lastMonth, lastDate := civilDate(last)
	if !endOfMonth {
		lastDate = min(date, lastDate)
	}
	return dayFromParts(float64(lastYear), float64(lastMonth), float64(lastDate))
}
