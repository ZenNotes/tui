package flashcards

import (
	"strings"
	"testing"
)

// The tests in this file use this surface of the package:
//
//	func MakeCloze(text string, start, end int) string
//
// start and end are byte offsets of the selected range, end not included.
// The new mark gets the number after the highest number in the text.

func TestMakeClozeOnRange(t *testing.T) {
	cases := []struct {
		name, text, sel, want string
	}{
		{"next number after one mark", "{{c1::a}} b", "b", "{{c1::a}} {{c2::b}}"},
		{"first number with no mark", "The mitochondrion makes ATP", "mitochondrion", "The {{c1::mitochondrion}} makes ATP"},
		{"highest number plus one", "{{c1::a}} {{c3::b}} c", "c", "{{c1::a}} {{c3::b}} {{c4::c}}"},
		{"a phrase with spaces", "x cellular respiration y", "cellular respiration", "x {{c1::cellular respiration}} y"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start := strings.LastIndex(tc.text, tc.sel)
			if start < 0 {
				t.Fatalf("%q is not in %q", tc.sel, tc.text)
			}
			if got := MakeCloze(tc.text, start, start+len(tc.sel)); got != tc.want {
				t.Fatalf("MakeCloze = %q, want %q", got, tc.want)
			}
		})
	}
}
