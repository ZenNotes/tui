package database

import (
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/vault"
)

// memFiles is a FileOps over a map, for what opening a database reads and writes.
type memFiles map[string]string

func (m memFiles) ReadFileTextOrNull(rel string) (*string, error) {
	text, ok := m[rel]
	if !ok {
		return nil, nil
	}
	return &text, nil
}
func (m memFiles) WriteFile(rel, text string) error                              { m[rel] = text; return nil }
func (m memFiles) CreateFolder(vault.NoteFolder, string) error                   { return nil }
func (m memFiles) RenameFolder(vault.NoteFolder, string, string) (string, error) { return "", nil }
func (m memFiles) ListFolders() ([]vault.FolderEntry, error)                     { return nil, nil }
func (m memFiles) VaultLayout() (Layout, error)                                  { return Layout{}, nil }

const (
	houseCSV    = "House.base/data.csv"
	houseSchema = "House.base/schema.json"
	houseRows   = "id,Name\nr1,Roof\n"
)

// A guessed schema must never replace one that is only damaged: every view,
// option and formula would go with it.
func TestDamagedSchemaIsLeftAlone(t *testing.T) {
	for name, damaged := range map[string]string{
		"a missing comma":     `{ "version": 1 "fields": [] }`,
		"a half-written file": `{ "version": 1, "fields": [{ "id": "a", "na`,
		"no usable fields":    `{ "version": 1, "fields": [] }`,
	} {
		t.Run(name, func(t *testing.T) {
			files := memFiles{houseCSV: houseRows, houseSchema: damaged}
			ops := NewOps(files)
			_, err := ops.OpenDatabase(houseCSV)
			if err == nil || !strings.HasPrefix(err.Error(), "House was not opened, because its schema.json is damaged") {
				t.Fatalf("open: %v", err)
			}
			if _, err := ops.HasSchema(houseCSV); err == nil {
				t.Fatal("HasSchema should report the damage")
			}
			if _, err := ops.WriteRows(houseCSV, nil); err == nil {
				t.Fatal("WriteRows should refuse")
			}
			if files[houseSchema] != damaged || files[houseCSV] != houseRows {
				t.Fatalf("files were written: %q %q", files[houseSchema], files[houseCSV])
			}
		})
	}
}

func TestEmptySchemaIsStarted(t *testing.T) {
	files := memFiles{houseCSV: houseRows, houseSchema: "\n"}
	doc, err := NewOps(files).OpenDatabase(houseCSV)
	if err != nil || len(doc.Rows) != 1 {
		t.Fatalf("open: %+v %v", doc, err)
	}
	// Notepad saves a byte order mark in front of a schema that is fine.
	files[houseSchema] = "\ufeff" + files[houseSchema]
	if again, err := NewOps(files).OpenDatabase(houseCSV); err != nil || len(again.Fields) != len(doc.Fields) {
		t.Fatalf("reopen: %+v %v", again, err)
	}
}
