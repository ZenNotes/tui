package tui

import (
	"strings"
	"time"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/flashcards"
	"github.com/ZenNotes/tui/internal/vault"
)

// This file holds the entry points of the feature in the app: the sidebar
// row, the note action and the guards. It adds nothing when the feature is
// off.

// flashcardsLocalOn tells if the open vault is local and has the feature on.
// The sidebar row, the palette entries, the help section and the note action
// need both.
func (a *App) flashcardsLocalOn() bool {
	if _, err := backend.FlashcardVault(a.backend); err != nil {
		return false
	}
	return a.flashcardsOn()
}

// scanFlashcards runs the flashcards scan for a new index. It does nothing,
// and it reads no file under the state folder, unless the vault is local and
// the feature is on.
func (idx *index) scanFlashcards(b backend.Backend) {
	if !idx.settings.FlashcardsEnabled {
		return
	}
	v, err := backend.FlashcardVault(b)
	if err != nil {
		return
	}
	s, _ := flashcards.ParseSettings(idx.settings.Raw)
	now := flashcardsNow()
	deck, err := flashcards.Scan(v, s, now)
	if err != nil {
		return
	}
	idx.deck = &deck
	idx.flashcardsDue = dueFlashcards(v, s, deck, now)
}

// dueFlashcards counts the reviewed cards that are due now. It counts the
// cards of the review queue, so the daily review limit and the suspended
// pages apply. A new card has no due point, so it does not count.
func dueFlashcards(v *vault.Vault, s flashcards.Settings, deck flashcards.Deck, now time.Time) int {
	queue, err := flashcards.BuildQueue(v, s, deck.Cards, now)
	if err != nil {
		return 0
	}
	n := 0
	for _, c := range queue {
		if c.HasState {
			n++
		}
	}
	return n
}

// flashcardsDueCount gives the count for the sidebar row.
func (a *App) flashcardsDueCount() int {
	if a.idx == nil {
		return 0
	}
	return a.idx.flashcardsDue
}

// openFlashcards opens the flashcards list.
func (a *App) openFlashcards() {
	ok, err := a.flashcardsGate()
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	if ok {
		a.openVirtual(tabFlashcards, func() view { return &flashcardsView{} })
	}
}

// isCardFolderPath tells if a vault-relative path is in the card folder of a
// vault that has the feature on. A link must not make a note there.
func (a *App) isCardFolderPath(rel string) bool {
	if !a.flashcardsLocalOn() {
		return false
	}
	top, _, _ := strings.Cut(strings.ReplaceAll(rel, "\\", "/"), "/")
	return strings.EqualFold(top, vault.CardFolderName)
}

// flashcardsHelp is the flashcards section of the manual. The manual shows it
// only for a local vault with the feature on. It names the keys through keyOf,
// so a remapped key shows in the manual.
func (a *App) flashcardsHelp() []string {
	k := a.keyOf
	return []string{
		"## Flashcards",
		"Flashcards row in the sidebar\tOpen the flashcards. The count is the number of cards due now.",
		"Review flashcards, New flashcard\tCommands in the palette (Ctrl+G), also :flashcards review and :flashcard new",
		"Move to flashcards\tNote action: choose the card type. zn moves the note to the flashcards/ folder.",
		":flashcards enable|disable\tTurn the feature on or off. A card stays in flashcards/ when you turn it off.",
		"Card pages\tNotes in the flashcards/ folder. The notes tree, search, tags and Tasks do not show them.",
		k("flashcards.listNew") + " / " + k("flashcards.listGroupKey") + " / " + k("flashcards.listFilter") + " / " + k("flashcards.listSort") + "\tIn the list: new card, group key, filter, sort order",
		k("flashcards.listOpen") + " / " + k("flashcards.listEdit") + " / " + k("flashcards.listTrash") + " / " + k("flashcards.listReview") + "\tIn the list: open, edit, move to the trash, review the group or the filter",
		k("flashcards.reviewShowBack") + "\tIn a review: show the back of the card",
		k("flashcards.reviewAgain") + " / " + k("flashcards.reviewHard") + " / " + k("flashcards.reviewGood") + " / " + k("flashcards.reviewEasy") + "\tIn a review: grade the card Again, Hard, Good or Easy",
		k("flashcards.reviewUndo") + " / " + k("flashcards.reviewEdit") + "\tIn a review: undo the last grade, edit the card",
		k("flashcards.makeCloze") + "\tIn the Content step, in visual mode: make a cloze from the selection",
		"",
	}
}

// withFlashcardsHelp puts the flashcards section before the Databases section.
func (a *App) withFlashcardsHelp(all []string) []string {
	section := a.flashcardsHelp()
	for i, l := range all {
		if l == "## Databases" {
			out := append([]string{}, all[:i]...)
			out = append(out, section...)
			return append(out, all[i:]...)
		}
	}
	return append(all, section...)
}

var flashcardMoveTypes = []string{"basic", "reversed", "cloze"}

// moveToFlashcards asks for the card type of a note. Then it moves the note
// to the card folder.
func (a *App) moveToFlashcards(path string) {
	if !a.flashcardsLocalOn() {
		return
	}
	items := make([]paletteItem, len(flashcardMoveTypes))
	for i, t := range flashcardMoveTypes {
		items[i] = paletteItem{label: t, id: t}
	}
	a.overlay = &palette{title: "Card type", placeholder: "Type", items: items, filtered: items, onSelect: func(a *App, it paletteItem) {
		a.moveNoteToFlashcards(path, it.id)
	}}
}

func (a *App) moveNoteToFlashcards(path, cardType string) {
	v, err := backend.FlashcardVault(a.backend)
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	if buf, ok := a.buffers[path]; ok {
		if err := a.saveBuffer(buf); err != nil {
			a.notifyError(err.Error())
			return
		}
	}
	next, err := v.MoveNoteToCardFolder(path, cardType)
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	a.dropNote(path)
	a.notify("Moved to flashcards: " + next)
	a.refreshIndex()
}

// cardPageVault gives the local vault when rel is a card page of a vault
// that has a flashcards object. The note API refuses such a page, so the
// editor reads and writes it through the card page API. It gives nil for any
// other path.
func cardPageVault(b backend.Backend, rel string) *vault.Vault {
	v, err := backend.FlashcardVault(b)
	if err != nil || !v.Settings().FlashcardsObject {
		return nil
	}
	top, _, _ := strings.Cut(strings.ReplaceAll(rel, "\\", "/"), "/")
	if top != vault.CardFolderName {
		return nil
	}
	return v
}
