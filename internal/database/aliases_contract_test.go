package database

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/ZenNotes/tui/internal/vault"
)

// The shared alias table, copied from ZenNotes/zennotes
// packages/bridge-contract/fixtures: the aliases a note's frontmatter gives it,
// the line a record page gets for a cell, and the links of a note cell with the
// text each one shows.
func TestSharedAliasesContract(t *testing.T) {
	data, err := os.ReadFile("testdata/aliases.cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var provenance struct{ Sha256 string }
	source, err := os.ReadFile("testdata/aliases.cases.json.source.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(source, &provenance); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != provenance.Sha256 {
		t.Fatal("shared fixture checksum differs")
	}
	var fixture struct {
		Read []struct {
			Name, Body string
			Aliases    []string
		}
		Page []struct {
			Name, Field, Cell, Line string
		}
		Links []struct {
			Name, Cell string
			Links      []struct {
				Target string
				Label  *string
			}
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Read) == 0 || len(fixture.Page) == 0 || len(fixture.Links) == 0 {
		t.Fatal("empty aliases contract fixture")
	}
	for _, tc := range fixture.Read {
		t.Run("read/"+tc.Name, func(t *testing.T) {
			if got := vault.ExtractAliases(tc.Body); !slices.Equal(got, tc.Aliases) {
				t.Fatalf("got %q, want %q", got, tc.Aliases)
			}
		})
	}
	for _, tc := range fixture.Page {
		t.Run("page/"+tc.Name, func(t *testing.T) {
			d := &Doc{IDFieldID: "id", Fields: []Field{
				{ID: "id", Name: "id", Type: "text"}, {ID: "title", Name: "Name", Type: "text"}, {ID: "field", Name: tc.Field, Type: "text"},
			}}
			row := Row{ID: "r1", Cells: map[string]string{"id": "r1", "title": "Sam", "field": tc.Cell}}
			if got, want := d.ComposePageBody(row, "Body\n"), "---\n"+tc.Line+"\n---\nBody\n"; got != want {
				t.Fatalf("got  %q\nwant %q", got, want)
			}
		})
	}
	for _, tc := range fixture.Links {
		t.Run("links/"+tc.Name, func(t *testing.T) {
			want := []NoteLink{}
			for _, link := range tc.Links {
				l := NoteLink{Target: link.Target}
				if link.Label != nil {
					l.Label = *link.Label
				}
				want = append(want, l)
			}
			if got := NoteCellLinks(tc.Cell); !reflect.DeepEqual(got, want) {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}
