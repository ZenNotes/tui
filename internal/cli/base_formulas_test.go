package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const budgetSchema = `{
  "version": 1,
  "idFieldId": "f_id",
  "fields": [
    {"id": "f_id", "name": "id", "type": "text", "hidden": true},
    {"id": "f_name", "name": "Name", "type": "text"},
    {"id": "f_b", "name": "Budget", "type": "number"},
    {"id": "f_a", "name": "Actual", "type": "number"},
    {"id": "f_r", "name": "Remaining", "type": "number", "formula": "={@f_b}-{@f_a}"},
    {"id": "f_t", "name": "Total", "type": "text", "formula": 7, "cellFormulas": {"r1": "=SUM({f_r})", "r2": ["=1"]}}
  ],
  "views": [{"id": "all", "name": "All", "type": "table", "filters": [], "sorts": []}],
  "activeViewId": "all"
}
`

func budgetVault(t *testing.T) (root, base string) {
	t.Helper()
	isolatedCLI(t)
	root = t.TempDir()
	base = filepath.Join(root, "inbox", "Budget.base")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"schema.json": budgetSchema,
		"data.csv":    "id,Name,Budget,Actual,Remaining,Total\nr1,Rent,1200,1250.5,-50.5,69.5\nr2,Food,600,480,120,\n",
	} {
		if err := os.WriteFile(filepath.Join(base, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, base
}

func runBase(t *testing.T, root string, args ...string) string {
	t.Helper()
	full := append(append([]string{"base"}, args...), "--vault", root)
	return captureOutput(t, func() {
		if code := Main(full); code != 0 {
			t.Errorf("zn %v exited %d", full, code)
		}
	})
}

func TestBaseSetWorksFormulasOut(t *testing.T) {
	root, base := budgetVault(t)
	out := runBase(t, root, "set", "Budget", "Rent", "--set", "Actual=1000", "--json")
	var got struct{ Cells map[string]string }
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got.Cells["Remaining"] != "200" || got.Cells["Total"] != "320" {
		t.Errorf("answered %v", got.Cells)
	}
	if csv := readFile(t, filepath.Join(base, "data.csv")); csv != "id,Name,Budget,Actual,Remaining,Total\nr1,Rent,1200,1000,200,320\nr2,Food,600,480,120,\n" {
		t.Errorf("data.csv:\n%s", csv)
	}
	if schema := readFile(t, filepath.Join(base, "schema.json")); schema != budgetSchema {
		t.Errorf("schema.json changed:\n%s", schema)
	}
}

// As in the app and its own command line, a value set over a formula takes its
// place in that cell, and what depends on it follows.
func TestBaseSetOverAFormulaReplacesItThere(t *testing.T) {
	root, base := budgetVault(t)
	runBase(t, root, "set", "Budget", "Rent", "--set", "Remaining=5")
	if csv := readFile(t, filepath.Join(base, "data.csv")); csv != "id,Name,Budget,Actual,Remaining,Total\nr1,Rent,1200,1250.5,5,125\nr2,Food,600,480,120,\n" {
		t.Errorf("data.csv:\n%s", csv)
	}
	runBase(t, root, "set", "Budget", "Rent", "--set", "Budget=9999")
	if csv := readFile(t, filepath.Join(base, "data.csv")); !strings.Contains(csv, "\nr1,Rent,9999,1250.5,5,125\n") {
		t.Errorf("the value typed over the formula did not stay:\n%s", csv)
	}
	schema := readFile(t, filepath.Join(base, "schema.json"))
	if !strings.Contains(schema, `"formula": "={@f_b}-{@f_a}"`) || !strings.Contains(schema, `"r1": null`) {
		t.Errorf("schema.json:\n%s", schema)
	}
}

// Another program changed a cell and left the old results: reading shows the
// right ones and writes nothing.
func TestBaseRowsWorksOutStaleResults(t *testing.T) {
	root, base := budgetVault(t)
	stale := "id,Name,Budget,Actual,Remaining,Total\nr1,Rent,1200,200,-50.5,69.5\nr2,Food,600,480,120,\n"
	if err := os.WriteFile(filepath.Join(base, "data.csv"), []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	out := runBase(t, root, "rows", "Budget", "--json")
	if !strings.Contains(out, `"Remaining": "1000"`) || !strings.Contains(out, `"Total": "1120"`) {
		t.Errorf("rows: %s", out)
	}
	if csv := readFile(t, filepath.Join(base, "data.csv")); csv != stale {
		t.Errorf("a read wrote data.csv:\n%s", csv)
	}
}

func TestBaseAddWithAPageMirrorsTheResults(t *testing.T) {
	root, base := budgetVault(t)
	runBase(t, root, "add", "Budget", "--set", "Name=Travel", "--set", "Budget=100", "--set", "Actual=30", "--page")
	if page := readFile(t, filepath.Join(base, "Travel.md")); !strings.Contains(page, "Remaining: 70\n") {
		t.Errorf("the page does not have the result:\n%s", page)
	}
	if csv := readFile(t, filepath.Join(base, "data.csv")); !strings.Contains(csv, "r1,Rent,1200,1250.5,-50.5,139.5\n") || !strings.Contains(csv, ",Travel,100,30,70,\n") {
		t.Errorf("data.csv:\n%s", csv)
	}
}
