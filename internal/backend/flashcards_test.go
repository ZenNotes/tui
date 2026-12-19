package backend

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// These tests check the one seam that keeps flashcards off a server vault.
// They need this surface in package backend:
//
//	// ErrFlashcardsNeedLocalVault has the text "Flashcards need a local vault."
//	var ErrFlashcardsNeedLocalVault error
//
//	// FlashcardVault gives the local vault of a local backend. For a server
//	// backend it gives ErrFlashcardsNeedLocalVault, sends no request, and
//	// writes no file.
//	func FlashcardVault(b Backend) (*vault.Vault, error)

func TestFlashcardVaultRefusesRemote(t *testing.T) {
	var requests int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	b, err := New(Target{Kind: KindRemote, BaseURL: srv.URL, AuthToken: "t"}, Options{})
	if err != nil {
		t.Fatal(err)
	}

	v, err := FlashcardVault(b)
	if err == nil {
		t.Fatal("FlashcardVault gave no error for a server backend")
	}
	if v != nil {
		t.Errorf("FlashcardVault gave a vault %v with an error", v)
	}
	if got, want := err.Error(), "Flashcards need a local vault."; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	if err != ErrFlashcardsNeedLocalVault {
		t.Errorf("error = %v, want ErrFlashcardsNeedLocalVault", err)
	}
	if n := atomic.LoadInt32(&requests); n != 0 {
		t.Errorf("FlashcardVault sent %d requests to the server, want 0", n)
	}
}

func TestFlashcardVaultGivesLocalVault(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "inbox"), 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := New(Target{Kind: KindLocal, Root: root}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	v, err := FlashcardVault(b)
	if err != nil {
		t.Fatalf("FlashcardVault gave an error for a local backend: %v", err)
	}
	if v == nil || v != b.(*Local).Vault() {
		t.Errorf("FlashcardVault = %v, want the vault of the local backend", v)
	}
	if _, err := os.Stat(filepath.Join(root, "flashcards")); err == nil {
		t.Error("FlashcardVault made the card folder")
	}
}
