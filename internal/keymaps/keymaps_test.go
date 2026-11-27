package keymaps

import (
	"strings"
	"testing"
)

// flashcardDefaults lists each flashcards action id with its default key.
// The ids are zn-only. The desktop has no flashcards ids.
var flashcardDefaults = []struct {
	id    string
	scope string
	key   string
}{
	{"flashcards.listNew", "list", "n"},
	{"flashcards.listGroupKey", "list", "c"},
	{"flashcards.listFilter", "list", "/"},
	{"flashcards.listSort", "list", "s"},
	{"flashcards.listOpen", "list", "Enter"},
	{"flashcards.listEdit", "list", "e"},
	{"flashcards.listTrash", "list", "d"},
	{"flashcards.listReview", "list", "r"},
	{"flashcards.reviewShowBack", "review", "Space"},
	{"flashcards.reviewAgain", "review", "1"},
	{"flashcards.reviewHard", "review", "2"},
	{"flashcards.reviewGood", "review", "3"},
	{"flashcards.reviewEasy", "review", "4"},
	{"flashcards.reviewUndo", "review", "u"},
	{"flashcards.reviewEdit", "review", "e"},
	{"flashcards.makeCloze", "popup", "C"},
}

func firstKey(binding string) string {
	f := strings.Fields(binding)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

func entryByID(id string) (Entry, bool) {
	for _, e := range Catalog {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// AC128, AC129, AC158, AC159, AC160, AC130, AC131, AC132, AC133 (key part).
func TestFlashcardKeysDefaults(t *testing.T) {
	r := NewResolver(nil)
	for _, want := range flashcardDefaults {
		e, ok := entryByID(want.id)
		if !ok {
			t.Errorf("the catalog has no id %s", want.id)
			continue
		}
		if got := r.Binding(want.id); got != want.key {
			t.Errorf("the default key of %s is %q, want %q", want.id, got, want.key)
		}
		if e.Group != "flashcards" {
			t.Errorf("the group of %s is %q, want %q", want.id, e.Group, "flashcards")
		}
		if strings.TrimSpace(e.Title) == "" {
			t.Errorf("the entry %s has no title", want.id)
		}
	}
}

// AC134: a remap of the grade Good to j and of the list filter to f.
func TestFlashcardKeysRemap(t *testing.T) {
	r := NewResolver(map[string]string{
		"flashcards.reviewGood": "j",
		"flashcards.listFilter": "f",
	})
	if got := r.Binding("flashcards.reviewGood"); got != "j" {
		t.Errorf("the key of flashcards.reviewGood is %q, want %q", got, "j")
	}
	if got := r.Binding("flashcards.listFilter"); got != "f" {
		t.Errorf("the key of flashcards.listFilter is %q, want %q", got, "f")
	}
	// The other flashcards keys keep their defaults.
	if got := r.Binding("flashcards.reviewEasy"); got != "4" {
		t.Errorf("the key of flashcards.reviewEasy is %q, want %q", got, "4")
	}
	// The remap does not change the key of a navigation action.
	if got := r.Binding("nav.filter"); got != "/" {
		t.Errorf("the key of nav.filter is %q, want %q", got, "/")
	}
	// After the remap, no flashcards action keeps the key 3.
	for _, e := range r.Entries() {
		if e.Group == "flashcards" && e.DefaultBinding == "3" {
			t.Errorf("%s still has the key 3", e.ID)
		}
	}
}

// AC161: a remap of the list review action to v.
func TestFlashcardKeysRemapListReview(t *testing.T) {
	r := NewResolver(map[string]string{"flashcards.listReview": "v"})
	if got := r.Binding("flashcards.listReview"); got != "v" {
		t.Errorf("the key of flashcards.listReview is %q, want %q", got, "v")
	}
	for _, e := range r.Entries() {
		if e.Group == "flashcards" && e.ID != "flashcards.listReview" && e.DefaultBinding == "v" {
			t.Errorf("%s also has the key v", e.ID)
		}
		if e.Group == "flashcards" && e.DefaultBinding == "r" {
			t.Errorf("%s still has the key r", e.ID)
		}
	}
}

// An override of an unknown flashcards id has no effect, and Set refuses it.
func TestFlashcardKeysUnknownIDRefused(t *testing.T) {
	r := NewResolver(map[string]string{"flashcards.doesNotExist": "x"})
	if r.Known("flashcards.doesNotExist") {
		t.Error("an unknown id is known")
	}
	if r.Set("flashcards.doesNotExist", "x") {
		t.Error("Set accepts an unknown id")
	}
}

// A flashcards action can be unbound with an empty override.
func TestFlashcardKeysUnbind(t *testing.T) {
	r := NewResolver(map[string]string{"flashcards.listTrash": Unbound})
	if !r.IsUnbound("flashcards.listTrash") {
		t.Error("flashcards.listTrash is not unbound")
	}
	if got := r.Binding("flashcards.listTrash"); got != "" {
		t.Errorf("the key of flashcards.listTrash is %q, want an empty key", got)
	}
}

// AC179: the key g g stays nav.jumpTop. No flashcards default starts with g.
func TestFlashcardKeysLeaveGForJumpTop(t *testing.T) {
	r := NewResolver(nil)
	if got := r.Binding("nav.jumpTop"); got != "g g" {
		t.Fatalf("the key of nav.jumpTop is %q, want %q", got, "g g")
	}
	for _, e := range r.Entries() {
		if e.Group == "flashcards" && firstKey(e.DefaultBinding) == "g" {
			t.Errorf("%s has the key %q, which starts with g", e.ID, e.DefaultBinding)
		}
	}
	if got := r.Binding("flashcards.listGroupKey"); got != "c" {
		t.Errorf("the key of flashcards.listGroupKey is %q, want %q", got, "c")
	}
}

// AC180 (key part): the review show-back key and the leader key are both
// Space. The review view reads its key before the leader.
func TestFlashcardKeysShowBackAndLeaderBothSpace(t *testing.T) {
	r := NewResolver(nil)
	if got := r.Binding("flashcards.reviewShowBack"); got != "Space" {
		t.Errorf("the key of flashcards.reviewShowBack is %q, want %q", got, "Space")
	}
	if got := r.Binding("vim.leaderPrefix"); got != "Space" {
		t.Errorf("the key of vim.leaderPrefix is %q, want %q", got, "Space")
	}
}

// The plan names these collisions with other groups. Each one acts in
// another view, and the flashcards views do not resolve the other id.
var plannedCollisions = map[string][]string{
	"flashcards.reviewShowBack": {"vim.leaderPrefix"},
	"flashcards.listFilter":     {"nav.filter"},
	"flashcards.listNew":        {"nav.newQuickNote"},
	"flashcards.listReview":     {"nav.restore"},
	"flashcards.reviewUndo":     {"nav.unarchive"},
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestFlashcardKeysHaveNoUnplannedCollision(t *testing.T) {
	r := NewResolver(nil)
	// Inside one scope, no two actions share a first key.
	seen := map[string]string{}
	for _, want := range flashcardDefaults {
		if !r.Known(want.id) {
			t.Errorf("the catalog has no id %s", want.id)
			continue
		}
		k := want.scope + "\x00" + firstKey(r.Binding(want.id))
		if other, dup := seen[k]; dup {
			t.Errorf("%s and %s both use the key %q in the %s scope",
				other, want.id, r.Binding(want.id), want.scope)
		}
		seen[k] = want.id
	}
	// Against the other catalog entries, only the planned collisions exist.
	for _, want := range flashcardDefaults {
		for _, e := range Catalog {
			if e.Group == "flashcards" {
				continue
			}
			// A vim.* key other than the leader key acts only after the leader,
			// a pane prefix or a fold prefix. It is not a first key in a list.
			if strings.HasPrefix(e.ID, "vim.") && e.ID != "vim.leaderPrefix" {
				continue
			}
			if firstKey(e.DefaultBinding) != want.key {
				continue
			}
			if !contains(plannedCollisions[want.id], e.ID) {
				t.Errorf("%s (key %q) collides with %s (key %q), and the plan does not list this collision",
					want.id, want.key, e.ID, e.DefaultBinding)
			}
		}
	}
}

// The popup action "Make cloze" is a zn-only id in the flashcards group. Its
// default key is C, and it acts only in Vim visual mode in the popup.
func TestFlashcardMakeClozeKey(t *testing.T) {
	e, ok := entryByID("flashcards.makeCloze")
	if !ok {
		t.Fatal("the catalog has no id flashcards.makeCloze")
	}
	if e.Group != "flashcards" {
		t.Errorf("the group of flashcards.makeCloze is %q, want %q", e.Group, "flashcards")
	}
	if e.DefaultBinding != "C" {
		t.Errorf("the default key of flashcards.makeCloze is %q, want %q", e.DefaultBinding, "C")
	}
	if got := NewResolver(nil).Binding("flashcards.makeCloze"); got != "C" {
		t.Errorf("the key of flashcards.makeCloze is %q, want %q", got, "C")
	}
	if got := NewResolver(map[string]string{"flashcards.makeCloze": "K"}).Binding("flashcards.makeCloze"); got != "K" {
		t.Errorf("the remapped key is %q, want %q", got, "K")
	}
}
