package backend

import (
	"errors"

	"github.com/ZenNotes/tui/internal/vault"
)

// ErrFlashcardsNeedLocalVault is the error for a server vault.
var ErrFlashcardsNeedLocalVault = errors.New("Flashcards need a local vault.")

// FlashcardVault gives the local vault of a local backend. For a server
// backend it gives ErrFlashcardsNeedLocalVault. It sends no request.
func FlashcardVault(b Backend) (*vault.Vault, error) {
	if l, ok := b.(*Local); ok && l != nil {
		return l.Vault(), nil
	}
	return nil, ErrFlashcardsNeedLocalVault
}
