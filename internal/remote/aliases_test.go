package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// A server sends each note's aliases with it. (ZenNotes/zennotes#1219)
func TestListNotesKeepsAliases(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"path":"inbox/Samwise Gamgee.md","title":"Samwise Gamgee","folder":"inbox","aliases":["Sam","Samwise"]}]`))
	}))
	defer srv.Close()
	notes, err := NewClient(srv.URL, "").ListNotes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || !slices.Equal(notes[0].Aliases, []string{"Sam", "Samwise"}) {
		t.Fatalf("notes = %+v", notes)
	}
}
