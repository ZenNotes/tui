package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/vault"
)

// The desktop runs the same table from packages/shared-domain: a where:
// filter saved in one app has to pick the same tasks in the other.
func TestTaskWhereCases(t *testing.T) {
	data, err := os.ReadFile("testdata/task-where.cases.json")
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile("testdata/task-where.cases.json.source.json")
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		SHA256 string `json:"sha256"`
	}
	if err := json.Unmarshal(source, &meta); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != meta.SHA256 {
		t.Fatalf("the cases differ from the recorded source: %s", got)
	}
	var table struct {
		Today string       `json:"today"`
		Tasks []vault.Task `json:"tasks"`
		Cases []struct {
			Name     string   `json:"name"`
			Query    string   `json:"query"`
			Expected []string `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 || len(table.Tasks) == 0 {
		t.Fatal("no cases")
	}
	// Noon, so the day is the table's whatever zone the test runs in.
	today, err := time.ParseInLocation("2006-01-02 15:04", table.Today+" 12:00", time.Local)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range table.Cases {
		t.Run(c.Name, func(t *testing.T) {
			if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.Query)), "where:") {
				t.Fatalf("not a where: query: %q", c.Query)
			}
			var got []string
			for _, task := range filterTaskQueryAt(table.Tasks, c.Query, today) {
				got = append(got, task.ID)
			}
			if strings.Join(got, ",") != strings.Join(c.Expected, ",") {
				t.Fatalf("%q matched %v, want %v", c.Query, got, c.Expected)
			}
		})
	}
}
