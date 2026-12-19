package flashcards

import (
	"strings"
	"testing"
)

// The test in this file uses this surface of the package:
//
//	func IsFieldKey(key string) bool
//
// A key is a field when it is not flashcard, does not start with flashcard-,
// and is not tags or folder.

func TestIsFieldKey(t *testing.T) {
	want := map[string]bool{
		"field":               true,
		"level":               true,
		"topic":               true,
		"my-key":              true,
		"flashcard":           false,
		"flashcard-id":        false,
		"flashcard-suspended": false,
		"flashcard-anything":  false,
		"tags":                false,
		"folder":              false,
	}
	for key, ok := range want {
		if got := IsFieldKey(key); got != ok {
			t.Errorf("IsFieldKey(%q) = %v, want %v", key, got, ok)
		}
	}
}

// The tests below check the field index. They build a Deck with Scan and use
// this surface of the package:
//
//	// FieldIndex counts the card pages of the deck for each field key and for
//	// each value of a key. Keys and values are in order, most used first.
//	func FieldIndex(d Deck) []IndexKey
//
//	type IndexKey struct {
//	    Key    string       // lower-case field key
//	    Count  int          // card pages that have the key
//	    Values []IndexValue
//	}
//	type IndexValue struct {
//	    Value string        // the spelling of the first page that Scan finds
//	    Count int           // card pages that have the value, any case
//	}

func idxFind(idx []IndexKey, key string) (IndexKey, bool) {
	for _, k := range idx {
		if k.Key == key {
			return k, true
		}
	}
	return IndexKey{}, false
}

func idxKeys(idx []IndexKey) []string {
	var out []string
	for _, k := range idx {
		out = append(out, k.Key)
	}
	return out
}

func TestFieldIndexCountsCardPagesOnly(t *testing.T) {
	v, root := scVault(t)
	page := func(extra string) string {
		return "---\nflashcard: basic\n" + extra + "---\nF\n?\nB\n"
	}
	scWrite(t, root, "flashcards/T1.md", page("field: thermodynamics\n"))
	scWrite(t, root, "flashcards/T2.md", page("field: thermodynamics\nflashcard-id: fc-0000000001\n"))
	scWrite(t, root, "flashcards/T3.md", "---\nflashcard: reversed\nfield: thermodynamics\nlevel: exam\n---\nF\n?\nB\n")
	scWrite(t, root, "flashcards/B1.md", page("field: biology\nlevel: exam\n"))
	scWrite(t, root, "flashcards/Other.md", page("flashcard-suspended: false\n"))
	// A note outside the card folder is not in the index.
	scWrite(t, root, "inbox/Note.md", "---\ntopic: other\nfield: other\n---\nText\n")
	d, err := Scan(v, DefaultSettings(), scT0)
	if err != nil {
		t.Fatal(err)
	}
	idx := FieldIndex(d)
	field, ok := idxFind(idx, "field")
	if !ok || field.Count != 4 {
		t.Fatalf("key field = %+v (found %v), want count 4", field, ok)
	}
	level, ok := idxFind(idx, "level")
	if !ok || level.Count != 2 {
		t.Fatalf("key level = %+v (found %v), want count 2", level, ok)
	}
	if got := idxKeys(idx); len(got) != 2 || got[0] != "field" || got[1] != "level" {
		t.Errorf("keys = %v, want [field level] with the most used first", got)
	}
	if _, ok := idxFind(idx, "topic"); ok {
		t.Error("the index has the key topic of a note outside the card folder")
	}
	for _, k := range idx {
		if strings.HasPrefix(k.Key, "flashcard") {
			t.Errorf("the index has the key %q", k.Key)
		}
	}
}

func TestFieldIndexLeavesOutTagsAndFolder(t *testing.T) {
	v, root := scVault(t)
	scWrite(t, root, "flashcards/physics/A.md",
		"---\nflashcard: basic\ntags: [exam]\nfolder: physics\nfield: heat\n---\nF #exam\n?\nB #exam\n")
	scWrite(t, root, "flashcards/B.md",
		"---\nflashcard: basic\ntags: exam\nfield: heat\n---\nF\n?\nB #exam\n")
	d, err := Scan(v, DefaultSettings(), scT0)
	if err != nil {
		t.Fatal(err)
	}
	idx := FieldIndex(d)
	for _, k := range idx {
		if k.Key == "tags" || k.Key == "folder" {
			t.Errorf("the index has the key %q", k.Key)
		}
		for _, val := range k.Values {
			if strings.EqualFold(val.Value, "exam") {
				t.Errorf("key %q lists the value %q", k.Key, val.Value)
			}
		}
	}
	if _, ok := idxFind(idx, "field"); !ok {
		t.Error("the index does not have the key field")
	}
}

func TestFieldValuesMergeByCase(t *testing.T) {
	v, root := scVault(t)
	page := func(val string) string {
		return "---\nflashcard: basic\nfield: " + val + "\n---\nF\n?\nB\n"
	}
	scWrite(t, root, "flashcards/A.md", page("thermodynamics"))
	scWrite(t, root, "flashcards/B.md", page("Thermodynamics"))
	scWrite(t, root, "flashcards/C.md", page("thermodynamics"))
	scWrite(t, root, "flashcards/D.md", page("biology"))
	d, err := Scan(v, DefaultSettings(), scT0)
	if err != nil {
		t.Fatal(err)
	}
	field, ok := idxFind(FieldIndex(d), "field")
	if !ok {
		t.Fatal("the index does not have the key field")
	}
	if len(field.Values) != 2 {
		t.Fatalf("values = %+v, want 2 entries", field.Values)
	}
	if field.Values[0].Count != 3 || !strings.EqualFold(field.Values[0].Value, "thermodynamics") {
		t.Errorf("first value = %+v, want thermodynamics with 3", field.Values[0])
	}
	if field.Values[1].Value != "biology" || field.Values[1].Count != 1 {
		t.Errorf("second value = %+v, want biology with 1", field.Values[1])
	}
	// The pages are in path order, so the first page found is A.md.
	if field.Values[0].Value != "thermodynamics" {
		t.Errorf("value spelling = %q, want %q (the first page found)", field.Values[0].Value, "thermodynamics")
	}
}
