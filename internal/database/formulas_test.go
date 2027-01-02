package database

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

type fixtureRow struct {
	ID    string            `json:"id"`
	Cells map[string]string `json:"cells"`
}

func rowsOf(given []fixtureRow) []Row {
	rows := []Row{}
	for _, r := range given {
		rows = append(rows, Row{ID: r.ID, Cells: maps.Clone(r.Cells)})
	}
	return rows
}

func formulaDoc(t *testing.T, idFieldID string, rows []Row, fields ...json.RawMessage) *Doc {
	t.Helper()
	list, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	sidecar, err := ParseObject(fmt.Sprintf(`{"version":1,"idFieldId":%q,"fields":%s,"views":[{"id":"v","name":"Table","type":"table"}],"activeViewId":"v"}`, idFieldID, list))
	if err != nil {
		t.Fatal(err)
	}
	d := &Doc{Path: "T.base/data.csv", Sidecar: sidecar, Rows: rows}
	if err := d.Resync(); err != nil {
		t.Fatal(err)
	}
	return d
}

func field(format string, args ...any) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(format, args...))
}

func cellsOf(rows []Row) []map[string]string {
	out := []map[string]string{}
	for _, r := range rows {
		out = append(out, r.Cells)
	}
	return out
}

// The desktop runs the same file against the engine this one is a port of.
func TestSharedDatabaseFormulasContract(t *testing.T) {
	data, err := os.ReadFile("testdata/database-formulas.cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		SchemaVersion int    `json:"schemaVersion"`
		Today         string `json:"today"`
		Table         struct {
			IDFieldID string            `json:"idFieldId"`
			Fields    []json.RawMessage `json:"fields"`
			Rows      []fixtureRow      `json:"rows"`
		} `json:"table"`
		Formulas []struct {
			Formula, Row, Type, Result string
		} `json:"formulas"`
		Databases []struct {
			Name      string              `json:"name"`
			IDFieldID string              `json:"idFieldId"`
			Fields    []json.RawMessage   `json:"fields"`
			Rows      []fixtureRow        `json:"rows"`
			Results   []map[string]string `json:"results"`
		} `json:"databases"`
		Shown []struct {
			Stored, Shown string
		} `json:"shown"`
		Entered []struct {
			Typed, Stored string
			Problem       *string
		} `json:"entered"`
		TypedOver []struct {
			Name  string          `json:"name"`
			Field json.RawMessage `json:"field"`
			Row   string          `json:"row"`
			After json.RawMessage `json:"after"`
			Cells []string        `json:"cells"`
		} `json:"typedOver"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.SchemaVersion != 1 || len(fixture.Formulas) == 0 || len(fixture.Databases) == 0 ||
		len(fixture.Shown) == 0 || len(fixture.Entered) == 0 || len(fixture.TypedOver) == 0 {
		t.Fatal("unsupported or empty database formulas contract fixture")
	}
	var provenance struct{ Sha256 string }
	source, err := os.ReadFile("testdata/database-formulas.cases.json.source.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(source, &provenance); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != provenance.Sha256 {
		t.Fatal("shared fixture checksum differs")
	}
	today, err := time.ParseInLocation("2006-01-02 15", fixture.Today+" 12", time.Local)
	if err != nil {
		t.Fatal(err)
	}

	called := ""
	for _, tc := range fixture.Formulas {
		called += tc.Formula + "\n"
		t.Run(tc.Formula, func(t *testing.T) {
			formula, _ := json.Marshal(tc.Formula)
			out := field(`{"id":"out","name":"Result","type":%q,"cellFormulas":{%q:%s}}`, tc.Type, tc.Row, formula)
			d := formulaDoc(t, fixture.Table.IDFieldID, rowsOf(fixture.Table.Rows), append(fixture.Table.Fields[:len(fixture.Table.Fields):len(fixture.Table.Fields)], out)...)
			for _, r := range d.Rows {
				r.Cells["out"] = "typed"
			}
			d.Rows = RecalcRows(d.Fields, d.IDFieldID, d.Rows, today)
			if got := d.RowByID(tc.Row).Cells["out"]; got != tc.Result {
				t.Errorf("in a %s cell of %s: got %q, want %q", tc.Type, tc.Row, got, tc.Result)
			}
		})
	}
	for name := range formulaFunctions {
		if !strings.Contains(called, name+"(") {
			t.Errorf("no case calls %s", name)
		}
	}
	for _, tc := range fixture.Databases {
		t.Run(tc.Name, func(t *testing.T) {
			d := formulaDoc(t, tc.IDFieldID, rowsOf(tc.Rows), tc.Fields...)
			if got := cellsOf(RecalcRows(d.Fields, d.IDFieldID, d.Rows, today)); !reflect.DeepEqual(got, tc.Results) {
				t.Errorf("got %v, want %v", got, tc.Results)
			}
		})
	}
	table := formulaDoc(t, fixture.Table.IDFieldID, nil, fixture.Table.Fields...)
	for _, tc := range fixture.Shown {
		if got := showFormula(tc.Stored, table.Fields); got != tc.Shown {
			t.Errorf("%s shows as %s, want %s", tc.Stored, got, tc.Shown)
		}
	}
	for _, tc := range fixture.Entered {
		if got := storeFormula(tc.Typed, table.Fields); got != tc.Stored {
			t.Errorf("%s is stored as %s, want %s", tc.Typed, got, tc.Stored)
		}
		want := ""
		if tc.Problem != nil {
			want = *tc.Problem
		}
		if got := formulaProblem(tc.Stored, table.Fields); got != want {
			t.Errorf("%s: problem %q, want %q", tc.Stored, got, want)
		}
	}
	for _, tc := range fixture.TypedOver {
		t.Run("typed "+tc.Name, func(t *testing.T) {
			rows := []Row{}
			for _, id := range []string{"r1", "r2"} {
				rows = append(rows, Row{ID: id, Cells: map[string]string{"id": id, "x": "old"}})
			}
			d := formulaDoc(t, "id", rows, field(`{"id":"id","name":"id","type":"text"}`), tc.Field)
			replaced := d.SetCell(tc.Row, "x", "9")
			got, err := json.Marshal(d.fieldObject("x"))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(tc.After) {
				t.Errorf("the field is %s, want %s", got, tc.After)
			}
			if want := string(tc.Field) != string(tc.After); replaced != want {
				t.Errorf("formula replaced %v, want %v", replaced, want)
			}
			cells := []string{}
			for _, r := range RecalcRows(d.Fields, d.IDFieldID, d.Rows, today) {
				cells = append(cells, r.Cells["x"])
			}
			if !reflect.DeepEqual(cells, tc.Cells) {
				t.Errorf("cells %v, want %v", cells, tc.Cells)
			}
		})
	}
}

// Callers keep the rows they passed, and a table without formulas costs
// nothing.
func TestRecalcCopiesOnlyWhatChanges(t *testing.T) {
	rows := []Row{{ID: "r1", Cells: map[string]string{"n": "1", "x": "2"}}, {ID: "r2", Cells: map[string]string{"n": "2", "x": "old"}}}
	n := field(`{"id":"n","name":"N","type":"number"}`)
	plain := formulaDoc(t, "id", rows, field(`{"id":"id","name":"id","type":"text"}`), n)
	if got := RecalcRows(plain.Fields, "id", rows, time.Now()); &got[0] != &rows[0] {
		t.Error("rows without formulas were copied")
	}
	d := formulaDoc(t, "id", rows, n, field(`{"id":"x","name":"X","type":"number","formula":"={@n}*2"}`))
	got := RecalcRows(d.Fields, "id", rows, time.Now())
	if rows[1].Cells["x"] != "old" || got[1].Cells["x"] != "4" {
		t.Errorf("before %v, after %v", rows[1].Cells, got[1].Cells)
	}
	if again := RecalcRows(d.Fields, "id", got, time.Now()); &again[0] != &got[0] {
		t.Error("rows already worked out were copied")
	}
}

// TODAY is the day where the user is, not in UTC.
func TestTodayIsTheLocalDay(t *testing.T) {
	d := formulaDoc(t, "id", []Row{{ID: "r1"}}, field(`{"id":"x","name":"X","type":"date","formula":"=TODAY()"}`))
	late := time.Date(2026, 12, 22, 23, 30, 0, 0, time.FixedZone("behind", -8*3600))
	if got := RecalcRows(d.Fields, "id", d.Rows, late)[0].Cells["x"]; got != "2026-12-22" {
		t.Errorf("got %s", got)
	}
}

// schema.json may come from anywhere: whatever it holds answers, soon.
func TestHostileFormulasAnswer(t *testing.T) {
	calc := func(rows int, fields ...json.RawMessage) string {
		t.Helper()
		given := make([]Row, rows)
		for i := range given {
			given[i] = Row{ID: fmt.Sprintf("r%d", i), Cells: map[string]string{"s": "x"}}
		}
		d := formulaDoc(t, "id", given, append(fields, field(`{"id":"s","name":"S","type":"text"}`))...)
		return RecalcRows(d.Fields, "id", d.Rows, time.Now())[0].Cells["f0"]
	}
	one := func(formula string) string {
		text, _ := json.Marshal(formula)
		return calc(1, field(`{"id":"f0","name":"F0","type":"text","formula":%s}`, text))
	}
	if got := one("=1" + strings.Repeat("%", 8000)); got != errSyntax {
		t.Errorf("8000 percent signs: %q", got)
	}
	if got := one("=1" + strings.Repeat("+1", 4000)); got != errSyntax {
		t.Errorf("4000 additions: %q", got)
	}
	chain := func(n int, formula string) []json.RawMessage {
		fields := []json.RawMessage{}
		for i := range n {
			next := fmt.Sprintf("f%d", i+1)
			if i == n-1 {
				next = "s"
			}
			fields = append(fields, field(`{"id":"f%d","name":"F%d","type":"text","formula":%q}`, i, i, strings.ReplaceAll(formula, "NEXT", next)))
		}
		return fields
	}
	if got := calc(1, chain(40, "={@NEXT}&{@NEXT}")...); got != errValue {
		t.Errorf("a text doubled 40 times: %d bytes", len(got))
	}
	if got := calc(1, chain(14, "={@NEXT}&{@NEXT}")...); len(got) != 1<<14 {
		t.Errorf("a text doubled 14 times: %d bytes", len(got))
	}
	if got := calc(1, chain(15, "={@NEXT}&{@NEXT}")...); got != errValue {
		t.Errorf("a text doubled 15 times: %d bytes", len(got))
	}
	if got := calc(1, chain(1000, "={@NEXT}")...); got != "x" {
		t.Errorf("1000 columns that read each other: %q", got)
	}
	if got := calc(1, chain(1001, "={@NEXT}")...); got != errSyntax {
		t.Errorf("1001 columns that read each other: %q", got)
	}
	calc(1, chain(30000, "={@NEXT}")...)
	// The circle cuts one side of the sum short, and the other is as long as
	// the table.
	if got := calc(3, field(`{"id":"f0","name":"F0","type":"text","formula":"=SUM({f0}+{s})"}`)); got != errCircular {
		t.Errorf("a circle beside a column: %q", got)
	}
}

// 5,000 rows that each look their own kind up go through the column once.
func TestCriteriaOverThousandsOfRows(t *testing.T) {
	rows := make([]Row, 5000)
	for i := range rows {
		rows[i] = Row{ID: fmt.Sprintf("r%d", i), Cells: map[string]string{"k": fmt.Sprintf("Kind %d", i%7), "b": fmt.Sprint(i), "a": "1"}}
	}
	d := formulaDoc(t, "id", rows, field(`{"id":"k","name":"Kind","type":"text"}`), field(`{"id":"b","name":"Budget","type":"number"}`),
		field(`{"id":"a","name":"Actual","type":"number"}`),
		field(`{"id":"x","name":"X","type":"number","formula":"=SUMIF([Kind],[@Kind],[Actual])+COUNTIF([Budget],\">\"&[@Budget])"}`))
	start := time.Now()
	got := RecalcRows(d.Fields, "id", d.Rows, start)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %v", took)
	}
	if got[0].Cells["x"] != "5714" || got[4999].Cells["x"] != "715" {
		t.Errorf("got %s and %s", got[0].Cells["x"], got[4999].Cells["x"])
	}
}

func TestSchemaEditsKeepFormulas(t *testing.T) {
	d := formulaDoc(t, "id", []Row{
		{ID: "r1", Cells: map[string]string{"id": "r1", "n": "1", "x": "5"}},
		{ID: "r2", Cells: map[string]string{"id": "r2", "n": "2", "x": "9"}},
	}, field(`{"id":"id","name":"id","type":"text"}`), field(`{"id":"n","name":"N","type":"number"}`),
		field(`{"id":"x","name":"X","type":"number","formula":"={@n}*2","format":{"bold":true},"cellFormulas":{"r1":null,"r2":"={@n}+7"},"cellFormats":{"r1":{"italic":true}}}`))
	totals, _ := ParseObject(`{"n":"sum","x":"average"}`)
	d.viewObject("v").Set("totals", totals)

	copied, _ := d.DuplicateRow("r1")
	d.Recalc()
	if got := d.RowByID(copied.ID).Cells["x"]; got != "5" {
		t.Errorf("the copy of a value typed over the formula became %s", got)
	}
	own, _ := d.DuplicateRow("r2")
	d.SetCell(own.ID, "n", "3")
	d.Recalc()
	if got := d.RowByID(own.ID).Cells["x"]; got != "10" {
		t.Errorf("the copy of a cell with its own formula reads %s", got)
	}
	if _, err := d.AddField("Kind", "select"); err != nil {
		t.Fatal(err)
	}
	d.EnsureSelectOption(d.Fields[len(d.Fields)-1].ID, "Big")
	if err := d.RenameField("n", "Number"); err != nil {
		t.Fatal(err)
	}
	if got := d.ColumnFormula("x"); got != "=[@Number]*2" {
		t.Errorf("the column formula shows as %s", got)
	}
	d.DeleteRow("r2")
	added := d.AddRow()
	d.SetCell(added.ID, "n", "21")
	d.Recalc()
	if got := d.RowByID(added.ID).Cells["x"]; got != "42" {
		t.Errorf("a new row reads %s", got)
	}
	x, _ := json.Marshal(d.fieldObject("x"))
	for _, kept := range []string{`"format":{"bold":true}`, `"r1":{"italic":true}`, `"` + copied.ID + `":{"italic":true}`, `"` + copied.ID + `":null`} {
		if !strings.Contains(string(x), kept) {
			t.Errorf("%s is gone from %s", kept, x)
		}
	}
	if err := d.DeleteField("n"); err != nil {
		t.Fatal(err)
	}
	d.Recalc()
	if got := d.RowByID(added.ID).Cells["x"]; got != errRef {
		t.Errorf("a formula on a deleted column reads %s", got)
	}
	left, _ := json.Marshal(d.viewObject("v").Object("totals"))
	if string(left) != `{"x":"average"}` {
		t.Errorf("totals %s", left)
	}
}
