package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/ZenNotes/tui/internal/remote/remotetest"
	"github.com/ZenNotes/tui/internal/vault"
)

// A server keeps the journal's name when a client leaves the key out, so the
// default name has to be sent as well.
func TestRemoteSettingsAlwaysNameTheJournal(t *testing.T) {
	stored := `{"primaryNotesLocation":"inbox","oneLine":{"folder":"Diary"}}`
	server := remotetest.New(t, true, nil)
	server.Answer = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/vault/settings" {
			return false
		}
		if r.Method == http.MethodPost {
			var raw json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
				t.Error(err)
			}
			stored = string(raw)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(stored))
		return true
	}
	b, err := New(Target{Kind: KindRemote, BaseURL: server.URL}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		patch func(raw map[string]any)
		want  string
	}{
		{func(raw map[string]any) { raw["favorites"] = []string{"a"} }, `{"folder":"Diary"}`},
		{func(raw map[string]any) { vault.SetOneLineFolder(raw, "") }, `{}`},
		{func(raw map[string]any) { raw["favorites"] = []string{"b"} }, `{}`},
	} {
		if err := b.UpdateVaultSettings(context.Background(), c.patch); err != nil {
			t.Fatal(err)
		}
		var sent map[string]json.RawMessage
		if err := json.Unmarshal([]byte(stored), &sent); err != nil {
			t.Fatal(err)
		}
		if got := string(sent["oneLine"]); got != c.want {
			t.Errorf("sent oneLine %q, want %q", got, c.want)
		}
	}
}
