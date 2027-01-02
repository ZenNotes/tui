package database

import (
	"errors"
	"strings"
	"testing"
)

func designDoc(t *testing.T) *Doc {
	t.Helper()
	d := NewDoc()
	if _, err := d.AddField("Price", "number"); err != nil {
		t.Fatal(err)
	}
	d.Rows = []Row{{ID: "r1", Cells: map[string]string{d.Fields[1].ID: "Lamp", d.Fields[2].ID: "10"}}}
	return d
}

// One call reaches every page, so what a person added to a page must not go with it.
func TestPageAfterDesignKeepsAPersonsOwnProperties(t *testing.T) {
	d := designDoc(t)
	names := []string{"Cost"}
	for _, tc := range []struct{ name, text, want string }{
		{"no properties", "# Lamp\n", "---\nPrice: 10\n---\n# Lamp\n"},
		{"only the database's", "---\nCost: 9\n---\n# Lamp\n", "---\nPrice: 10\n---\n# Lamp\n"},
		{"a list and a comment", "---\naliases:\n  - A\n- B\n# note\nCost: 9\nowner: me\n---\n\n# Lamp\n", "---\nPrice: 10\naliases:\n  - A\n- B\n# note\nowner: me\n---\n# Lamp\n"},
		{"ones named like the id and the title", "---\nid: 42\nName: Long\n---\nx", "---\nPrice: 10\nid: 42\nName: Long\n---\nx"},
		{"an empty block", "---\n---\n# Lamp\n", "---\nPrice: 10\n---\n# Lamp\n"},
		{"a longer name", "---\nCosts: 9\n---\nx", "---\nPrice: 10\nCosts: 9\n---\nx"},
		{"Windows line ends", "---\r\nowner: me\r\nCost: 9\r\n---\r\nx", "---\nPrice: 10\nowner: me\n---\nx"},
	} {
		if got, ok := d.PageAfterDesign(names, d.Rows[0], tc.text); !ok || got != tc.want {
			t.Errorf("%s: %v\n%q, want\n%q", tc.name, ok, got, tc.want)
		}
	}
	if got, ok := d.PageAfterDesign(names, d.Rows[0], "---\nPrice: mine\n---\nx"); ok {
		t.Errorf("a new field took a person's own property: %q", got)
	}
}

func TestSetColumnFormulaRefusesInWordsAndChangesNothing(t *testing.T) {
	d := designDoc(t)
	f, err := d.AddField("Double", "number")
	if err != nil {
		t.Fatal(err)
	}
	if problem := d.SetColumnFormula(f.ID, "=[@Prise]*2"); problem != `No column named "Prise"` || d.ColumnFormula(f.ID) != "" {
		t.Errorf("problem %q, formula %q", problem, d.ColumnFormula(f.ID))
	}
	if problem := d.SetColumnFormula(f.ID, "=[@Price]*2"); problem != "" {
		t.Fatal(problem)
	}
	d.Recalc()
	if got := d.Rows[0].Cells[f.ID]; got != "20" {
		t.Errorf("worked out to %q", got)
	}
	if readers := d.FormulaReaders(d.Fields[2].ID); len(readers) != 1 || readers[0].Name != "Double" {
		t.Errorf("readers of Price: %+v", readers)
	}
	d.ClearColumnFormula(f.ID)
	if d.ColumnFormula(f.ID) != "" || d.Rows[0].Cells[f.ID] != "20" {
		t.Error("the result did not stay behind")
	}
}

// A refused call says what the function takes, so each one must have it in words.
func TestEveryFormulaFunctionSaysWhatItTakes(t *testing.T) {
	for name := range formulaFunctions {
		if _, ok := formulaArguments[name]; !ok {
			t.Errorf("%s has no arguments in words", name)
		}
	}
	for name, args := range formulaArguments {
		if _, ok := formulaFunctions[name]; !ok || strings.TrimSpace(args) != args {
			t.Errorf("%s: %q", name, args)
		}
	}
}

// fullDisk refuses every write of the CSV.
type fullDisk struct{ memFiles }

func (f fullDisk) WriteFile(rel, text string) error {
	if strings.HasSuffix(rel, ".csv") {
		return errors.New("no space left on device")
	}
	return f.memFiles.WriteFile(rel, text)
}

// The CSV names its columns: under a schema that was renamed without it, the column
// read as empty, and the next write made that so.
func TestAFailedWritePutsTheSchemaBack(t *testing.T) {
	const schema = `{"version":1,"idFieldId":"i","fields":[{"id":"i","name":"id","type":"text"},{"id":"n","name":"Name","type":"text"},{"id":"p","name":"Price","type":"number"}],"views":[{"id":"v","name":"All","type":"table"}]}`
	files := memFiles{"T.base/data.csv": "id,Name,Price\nr1,Lamp,10\n", "T.base/schema.json": schema}
	ops := NewOps(fullDisk{files})
	d, err := ops.OpenDatabase("T.base/data.csv")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.RenameField("p", "Cost"); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.WriteSchema(d.Path, d); err == nil {
		t.Fatal("the failed write was not reported")
	}
	if files["T.base/schema.json"] != schema {
		t.Errorf("the schema did not come back:\n%s", files["T.base/schema.json"])
	}
}

func TestAWriteKeepsWhatThisVersionDoesNotRead(t *testing.T) {
	files := memFiles{"T.base/data.csv": "id,Name,Price\nr1,Lamp,10\n", "T.base/schema.json": `{"version":1,"idFieldId":"i","title":"Mine","fields":[{"id":"i","name":"id","type":"text"},{"id":"n","name":"Name","type":"text"},{"id":"p","name":"Price","type":"number"}],"views":[{"id":"v","name":"All","type":"table"},{"id":"c","name":"Month","type":"calendar","by":"p"}]}`}
	ops := NewOps(files)
	for range 2 {
		d, err := ops.OpenDatabase("T.base/data.csv")
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Views) != 1 {
			t.Fatalf("%d views are read", len(d.Views))
		}
		if d.FieldByID("p") != nil {
			if err := d.DeleteField("p"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := ops.WriteSchema(d.Path, d); err != nil {
			t.Fatal(err)
		}
	}
	schema := files["T.base/schema.json"]
	for _, kept := range []string{`"calendar"`, `"by": "p"`, `"title": "Mine"`} {
		if strings.Count(schema, kept) != 1 {
			t.Errorf("%s is there %d times:\n%s", kept, strings.Count(schema, kept), schema)
		}
	}
	// A view without these lists shows every field; an empty list is another thing.
	if strings.Contains(schema, "columnOrder") || strings.Contains(schema, "hiddenFieldIds") {
		t.Errorf("deleting a field gave a view lists it did not have:\n%s", schema)
	}
}
