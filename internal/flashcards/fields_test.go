package flashcards

import "testing"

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
