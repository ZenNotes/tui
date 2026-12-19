package tui

import (
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/keymaps"
)

func hasFlashcardID(ids []string) bool {
	for _, id := range ids {
		if strings.HasPrefix(id, "flashcards.") {
			return true
		}
	}
	return false
}

func keymapListIDs(a *App) []string {
	a.openKeymapList()
	p, ok := a.overlay.(*palette)
	if !ok {
		return nil
	}
	ids := []string{}
	for _, it := range p.items {
		ids = append(ids, it.id)
	}
	return ids
}

func bindCompletionIDs(a *App) []string {
	_, cands := a.completeEx("bind ")
	return cands
}

func TestKeymapSurfacesHideFlashcardsWhenOff(t *testing.T) {
	a, _ := newFeatureTestApp(t)
	// No flashcards object.
	if hasFlashcardID(keymapListIDs(a)) {
		t.Error("the keymap list shows a flashcards id with no feature object")
	}
	for _, cmd := range []string{"bind ", "map ", "unbind "} {
		if _, cands := a.completeEx(cmd); hasFlashcardID(cands) {
			t.Errorf("the completion of %q shows a flashcards id", cmd)
		}
	}
	// A flashcards object that is off.
	a.idx.settings.FlashcardsObject = true
	a.idx.settings.FlashcardsEnabled = false
	if hasFlashcardID(keymapListIDs(a)) || hasFlashcardID(bindCompletionIDs(a)) {
		t.Error("a flashcards id shows while the feature is off")
	}
}

func TestKeymapSurfacesShowFlashcardsWhenOn(t *testing.T) {
	a, _ := newFeatureTestApp(t)
	a.idx.settings.FlashcardsObject = true
	a.idx.settings.FlashcardsEnabled = true
	if !hasFlashcardID(keymapListIDs(a)) {
		t.Error("the keymap list has no flashcards id with the feature on")
	}
	if !hasFlashcardID(bindCompletionIDs(a)) {
		t.Error("the bind completion has no flashcards id with the feature on")
	}
}

func TestKeymapSurfacesHideFlashcardsOnServerVault(t *testing.T) {
	a, _ := newFeatureTestApp(t)
	a.idx.settings.FlashcardsEnabled = true
	a.opts.Target.Kind = backend.KindRemote
	if hasFlashcardID(keymapListIDs(a)) || hasFlashcardID(bindCompletionIDs(a)) {
		t.Error("a server vault shows a flashcards id")
	}
}

func TestKeymapResolverStillAcceptsFlashcardsOverrideWhenOff(t *testing.T) {
	a, _ := newFeatureTestApp(t)
	a.keymap = keymaps.NewResolver(map[string]string{"flashcards.reviewGood": "j"})
	if got := a.keymap.Binding("flashcards.reviewGood"); got != "j" {
		t.Errorf("the override is %q, want j", got)
	}
}
