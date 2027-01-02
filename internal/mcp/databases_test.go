package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/database"
)

// The values an assistant sends become the cells the app's grid would store.
// The shared fixture holds the common cases; these are the edges.
func TestCellForStoresWhatTheGridStores(t *testing.T) {
	field := func(typ string) database.Field { return database.Field{ID: "f", Name: "F", Type: typ} }
	for _, tc := range []struct {
		typ     string
		current string
		in      any
		cell    string
		options []string
		err     string
	}{
		{typ: "text", in: "  kept as is ", cell: "  kept as is "},
		{typ: "text", in: 3.0, cell: "3"},
		{typ: "text", in: true, cell: "true"},
		{typ: "text", in: nil, cell: ""},
		{typ: "number", in: 12.25, cell: "12.25"},
		{typ: "number", in: " -0.5 ", cell: "-0.5"},
		{typ: "number", in: ".5e3", cell: ".5e3"},
		{typ: "number", in: "", cell: ""},
		{typ: "number", in: "1,000", err: `F takes a number, not "1,000".`},
		{typ: "number", in: "Infinity", err: `F takes a number, not "Infinity".`},
		{typ: "number", in: "0x10", err: `F takes a number, not "0x10".`},
		{typ: "checkbox", in: " Checked ", cell: "true"},
		{typ: "checkbox", in: "no", cell: "false"},
		{typ: "checkbox", in: "", cell: "false"},
		{typ: "checkbox", in: nil, cell: "false"},
		{typ: "checkbox", in: 1.0, err: `F takes true or false, not "1".`},
		{typ: "date", in: "2024-02-29", cell: "2024-02-29"},
		{typ: "date", in: "2025-02-29", err: `F takes a date as YYYY-MM-DD, not "2025-02-29".`},
		{typ: "date", in: "2025-1-2", err: `F takes a date as YYYY-MM-DD, not "2025-1-2".`},
		{typ: "select", in: " a, b ", cell: "a  b", options: []string{"a  b"}},
		{typ: "select", in: "", cell: ""},
		{typ: "multiSelect", in: "web, api, web,, ", cell: "web, api", options: []string{"web", "api"}},
		{typ: "multiSelect", in: []any{"x,y", "z"}, cell: "x y, z", options: []string{"x y", "z"}},
		{typ: "multiSelect", in: nil, cell: "", options: []string{}},
		{typ: "note", in: "[[Plan|the plan]]", cell: "[[Plan|the plan]]"},
		{typ: "note", in: " [[ Plan | the plan ]] ", cell: "[[Plan|the plan]]"},
		{typ: "note", in: `Plan\|the plan`, cell: "[[Plan|the plan]]"},
		{typ: "note", in: []any{"Plan|the plan"}, cell: "[[Plan|the plan]]"},
		{typ: "note", in: "Plan|", cell: "[[Plan]]"},
		{typ: "note", in: "[[|the plan]]", err: `F takes note titles or paths, not "[[|the plan]]".`},
		{typ: "note", in: "Plan|a]", err: `F takes note titles or paths, not "Plan|a]".`},
		{typ: "note", in: "Projects/Plan.md", cell: "[[Projects/Plan.md]]"},
		{typ: "note", in: []any{}, cell: ""},
		{typ: "note", in: []any{"A", "B"}, err: "F takes one note link, not 2."},
		{typ: "noteMulti", in: "[[A]] [[B]]", cell: "[[A]] [[B]]"},
		{typ: "noteMulti", in: "[[A]], [[B]]", err: `F takes note titles or paths, not "[[A]], [[B]]".`},
		{typ: "noteMulti", in: []any{"A", "[[B]]", " "}, cell: "[[A]] [[B]]"},
		{typ: "noteMulti", in: "[[A|x]] [[B]]", cell: "[[A|x]] [[B]]"},
		{typ: "noteMulti", in: []any{"A|x", "[[B|y|z]]"}, cell: "[[A|x]] [[B|y|z]]"},
		{typ: "noteMulti", in: "A|x, B|y", err: `F takes note titles or paths, not "A|x, B|y".`},
		// What a read answered, written back, keeps the text each link shows.
		{typ: "note", current: "[[A|x]]", in: "A", cell: "[[A|x]]"},
		{typ: "note", current: "[[A|x]]", in: "B", cell: "[[B]]"},
		{typ: "note", current: "[[A|x]]", in: "A|", cell: "[[A]]"},
		{typ: "noteMulti", current: "[[A|x]] [[A|y]] [[B]]", in: []any{"A", "A", "B", "C"}, cell: "[[A|x]] [[A|y]] [[B]] [[C]]"},
		{typ: "noteMulti", current: "[[A|x]] [[B]]", in: "[[B]] [[A]]", cell: "[[B]] [[A|x]]"},
		{typ: "noteMulti", current: "[[A|x]]", in: []any{"A|z"}, cell: "[[A|z]]"},
		{typ: "noteMulti", in: "a]b", err: `F takes note titles or paths, not "a]b".`},
		{typ: "date", in: []any{"2024-01-01"}, err: "F takes one value, not a list."},
		{typ: "multiSelect", in: map[string]any{}, err: "F takes one value, not an object."},
	} {
		cell, options, err := cellFor(field(tc.typ), tc.in, tc.current)
		in, _ := json.Marshal(tc.in)
		if tc.err != "" {
			if err == nil || err.Error() != tc.err {
				t.Errorf("%s %s: error %v, want %q", tc.typ, in, err, tc.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s %s: %v", tc.typ, in, err)
			continue
		}
		if cell != tc.cell {
			t.Errorf("%s %s: cell %q, want %q", tc.typ, in, cell, tc.cell)
		}
		if tc.options != nil && !reflect.DeepEqual(options, tc.options) {
			t.Errorf("%s %s: options %q, want %q", tc.typ, in, options, tc.options)
		}
	}
}

// A cell written by hand reads as what it holds, never as a guess.
func TestCellValueReadsWhatIsThere(t *testing.T) {
	for _, tc := range []struct {
		typ, cell string
		want      any
	}{
		{"number", "abc", "abc"},
		{"number", " 7 ", 7.0},
		{"number", "", nil},
		{"checkbox", "X", true},
		{"checkbox", "nope", false},
		{"note", "text without a link", nil},
		{"noteMulti", "", []string{}},
		{"multiSelect", "", []string{}},
	} {
		if got := cellValue(database.Field{Type: tc.typ}, tc.cell); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s %q: got %#v, want %#v", tc.typ, tc.cell, got, tc.want)
		}
	}
}

func seedDatabases(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files[".zennotes/vault.json"] = `{"primaryNotesLocation":"root"}`
	for rel, body := range files {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const pickedSchema = `{"version":1,"idFieldId":"f-id","fields":[{"id":"f-id","name":"id","type":"text"},{"id":"f-name","name":"Name","type":"text"},{"id":"f-n","name":"N","type":"number"}],
"views":[{"id":"v1","name":"Mine","type":"table","pickedRowIds":["r1"]},{"id":"v2","name":"All","type":"table"}],"activeViewId":"v1",
"pages":{"r1":"Shared.md","r2":"Shared.md"}}`

func vaultFile(t *testing.T, root, rel string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// A record added while the database opens on a view of picked rows joins them,
// as + Row does, or the user would not see it there.
func TestCreateRecordJoinsThePickedRowsOfTheActiveView(t *testing.T) {
	root := seedDatabases(t, map[string]string{
		"T.base/data.csv":    "id,Name,N\nr1,One,1\n",
		"T.base/schema.json": pickedSchema,
	})
	cs := runScoped(t, root, nil)
	var created struct{ ID string }
	if err := json.Unmarshal([]byte(mustCall(t, cs, "create_record", map[string]any{"database": "T", "values": map[string]any{"Name": "Two"}})), &created); err != nil || created.ID == "" {
		t.Fatalf("created %v %v", created, err)
	}
	if schema := vaultFile(t, root, "T.base/schema.json"); !strings.Contains(schema, `"pickedRowIds": [`) || !strings.Contains(schema, created.ID) {
		t.Fatalf("the new row is not among the view's picks:\n%s", schema)
	}
}

// Every value is checked before any is written: one bad value changes nothing.
func TestABadValueWritesNothing(t *testing.T) {
	csv := "id,Name,N\nr1,One,1\n"
	root := seedDatabases(t, map[string]string{"T.base/data.csv": csv, "T.base/schema.json": pickedSchema})
	cs := runScoped(t, root, nil)
	got := mustFail(t, cs, "update_record", map[string]any{"database": "T", "id": "r1", "values": map[string]any{"Name": "Renamed", "N": "lots"}})
	if got != `Error: N takes a number, not "lots".` {
		t.Fatalf("got %s", got)
	}
	if after := vaultFile(t, root, "T.base/data.csv"); after != csv {
		t.Fatalf("data.csv changed:\n%s", after)
	}
}

// A page two records map is neither of theirs to change when one goes: only the
// row and its mapping leave.
func TestDeletingARecordLeavesASharedPageAlone(t *testing.T) {
	page := "# Shared\n\nboth rows point here\n"
	root := seedDatabases(t, map[string]string{
		"T.base/data.csv":    "id,Name,N\nr1,One,1\nr2,Two,2\n",
		"T.base/schema.json": pickedSchema,
		"T.base/Shared.md":   page,
	})
	cs := runScoped(t, root, nil)
	got := mustCall(t, cs, "delete_record", map[string]any{"database": "T", "id": "r1", "trashPage": true})
	if !strings.Contains(got, `"pageTrashed": false`) || !strings.Contains(got, `"page": "T.base/Shared.md"`) {
		t.Fatalf("got %s", got)
	}
	if after := vaultFile(t, root, "T.base/Shared.md"); after != page {
		t.Fatalf("the shared page changed:\n%s", after)
	}
	var schema struct{ Pages map[string]string }
	if err := json.Unmarshal([]byte(vaultFile(t, root, "T.base/schema.json")), &schema); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(schema.Pages, map[string]string{"r2": "Shared.md"}) {
		t.Fatalf("pages map: %v", schema.Pages)
	}
}

func TestDatabaseReferences(t *testing.T) {
	schema := `{"version":1,"idFieldId":"f-id","fields":[{"id":"f-id","name":"id","type":"text"},{"id":"f-name","name":"Name","type":"text"}],"views":[{"id":"v","name":"T","type":"table"}],"activeViewId":"v"}`
	root := seedDatabases(t, map[string]string{
		"A/Tasks.base/data.csv":    "id,Name\na1,From A\n",
		"A/Tasks.base/schema.json": schema,
		"B/Tasks.base/data.csv":    "id,Name\nb1,From B\n",
		"B/Tasks.base/schema.json": schema,
	})
	cs := runScoped(t, root, nil)
	if got := mustFail(t, cs, "read_record", map[string]any{"database": "tasks", "id": "a1"}); got != `Error: "tasks" names more than one database. Use its path from list_databases.` {
		t.Fatalf("an ambiguous title: %s", got)
	}
	for _, ref := range []string{"B/Tasks.base", `B\Tasks.base\`, "B/Tasks.base/data.csv"} {
		if got := mustCall(t, cs, "read_record", map[string]any{"database": ref, "id": "b1"}); !strings.Contains(got, "From B") {
			t.Fatalf("%s: %s", ref, got)
		}
	}
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"limit": 0.0}, "Error: limit must be a whole number from 1 to 1000"},
		{map[string]any{"limit": 1001.0}, "Error: limit must be a whole number from 1 to 1000"},
		{map[string]any{"limit": 1.5}, "Error: limit must be a whole number from 1 to 1000"},
		{map[string]any{"offset": -1.0}, "Error: offset must be a whole number, 0 or more"},
	} {
		tc.args["database"] = "A/Tasks.base"
		if got := mustFail(t, cs, "list_records", tc.args); got != tc.want {
			t.Errorf("%v: %s", tc.args, got)
		}
	}
	if got := mustCall(t, cs, "list_records", map[string]any{"database": "A/Tasks.base", "offset": 5.0}); !strings.Contains(got, `"records": []`) {
		t.Fatalf("an offset past the end: %s", got)
	}
}

const budgetSchema = `{"version":1,"idFieldId":"f-id","fields":[{"id":"f-id","name":"id","type":"text"},{"id":"f-name","name":"Name","type":"text"},{"id":"f-b","name":"Budget","type":"number"},{"id":"f-a","name":"Actual","type":"number"},{"id":"f-r","name":"Remaining","type":"number","formula":"={@f-b}-{@f-a}"},{"id":"f-t","name":"Total","type":"number","formula":{"not":"one"},"cellFormulas":{"r1":"=SUM({f-r})"}}],
"views":[{"id":"v1","name":"All","type":"table"}],"activeViewId":"v1"}`

// An assistant's change reaches the results that depend on it, in its answer,
// in data.csv and on the record's page.
func TestRecordToolsWorkFormulasOut(t *testing.T) {
	root := seedDatabases(t, map[string]string{
		"Budget.base/data.csv":    "id,Name,Budget,Actual,Remaining,Total\nr1,Rent,1200,1250,-50,-50\n",
		"Budget.base/schema.json": budgetSchema,
	})
	cs := runScoped(t, root, nil)
	csv := func() string { return vaultFile(t, root, "Budget.base/data.csv") }

	if got := mustCall(t, cs, "describe_database", map[string]any{"database": "Budget"}); !strings.Contains(got, `"formula": "=[@Budget]-[@Actual]"`) || strings.Count(got, `"formula"`) != 1 {
		t.Errorf("describe_database: %s", got)
	}
	if got := mustCall(t, cs, "update_record", map[string]any{"database": "Budget", "id": "r1", "values": map[string]any{"Actual": 1000}}); !strings.Contains(got, `"Remaining": 200`) {
		t.Errorf("update_record: %s", got)
	}
	if got := csv(); got != "id,Name,Budget,Actual,Remaining,Total\nr1,Rent,1200,1000,200,200\n" {
		t.Errorf("data.csv after update_record:\n%s", got)
	}
	mustCall(t, cs, "create_record", map[string]any{"database": "Budget", "values": map[string]any{"Name": "Food", "Budget": 600, "Actual": 480}, "page": true})
	if got := csv(); !strings.Contains(got, "r1,Rent,1200,1000,200,320\n") || !strings.Contains(got, ",Food,600,480,120,\n") {
		t.Errorf("data.csv after create_record:\n%s", got)
	}
	if page := vaultFile(t, root, "Budget.base/Food.md"); !strings.Contains(page, "Remaining: 120\n") {
		t.Errorf("the page does not have the result:\n%s", page)
	}
	// A value set over a formula takes its place in that record.
	mustCall(t, cs, "update_record", map[string]any{"database": "Budget", "id": "r1", "values": map[string]any{"Remaining": 5}})
	if got := csv(); !strings.Contains(got, "r1,Rent,1200,1000,5,125\n") {
		t.Errorf("data.csv after setting a formula cell:\n%s", got)
	}
	if schema := vaultFile(t, root, "Budget.base/schema.json"); !strings.Contains(schema, `"formula": "={@f-b}-{@f-a}"`) || !strings.Contains(schema, `"r1": null`) {
		t.Errorf("schema.json:\n%s", schema)
	}
	mustCall(t, cs, "delete_record", map[string]any{"database": "Budget", "id": "r1"})
	if got := csv(); strings.Contains(got, "r1,") || !strings.Contains(got, ",Food,600,480,120,\n") {
		t.Errorf("data.csv after delete_record:\n%s", got)
	}
}
