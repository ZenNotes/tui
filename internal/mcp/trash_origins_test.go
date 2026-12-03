package mcp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/vault"
)

func plantNote(t *testing.T, root, rel string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte("# Planted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func plantOrigins(t *testing.T, root string, origins vault.TrashOrigins) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(vault.TrashOriginsPath))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(vault.SerializeTrashOrigins(origins)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// move_to_trash and restore_from_trash put a note from the Archive back in
// the Archive, with its subfolder.
func TestMCPRestoreFromTrashGoesBackToTheArchive(t *testing.T) {
	root := seedLinkedVault(t, nil)
	plantNote(t, root, "archive/Projects/Old.md")
	cs := runScoped(t, root, nil)
	if text, failed := contractCall(cs, "move_to_trash", map[string]any{"path": "archive/Projects/Old.md"}); failed {
		t.Fatalf("move_to_trash: %s", text)
	}
	if text, failed := contractCall(cs, "restore_from_trash", map[string]any{"path": "trash/Projects/Old.md"}); failed {
		t.Fatalf("restore_from_trash: %s", text)
	}
	if _, err := os.Stat(filepath.Join(root, "archive", "Projects", "Old.md")); err != nil {
		t.Fatal("not back in the Archive:", err)
	}
}

// A scoped client's restore is checked where the note will land: back to the
// Archive is the lifecycle move archive_note makes, so a client that may
// write in the Archive and the trash but not the notes area can make it, and
// one whose destination goes through a link is refused as archive_note is.
func TestScopedRestoreFromTrashIsCheckedWhereItLands(t *testing.T) {
	t.Run("back to the Archive", func(t *testing.T) {
		root := seedLinkedVault(t, nil)
		plantNote(t, root, "trash/Projects/Old.md")
		plantOrigins(t, root, vault.TrashOrigins{"trash/Projects/Old.md": vault.FolderArchive})
		cs := runScoped(t, root, testScope(t, "write", []string{"archive", "trash"}, nil))
		if text, failed := contractCall(cs, "restore_from_trash", map[string]any{"path": "trash/Projects/Old.md"}); failed {
			t.Fatalf("restore_from_trash: %s", text)
		}
		if _, err := os.Stat(filepath.Join(root, "archive", "Projects", "Old.md")); err != nil {
			t.Fatal("not back in the Archive:", err)
		}
	})
	t.Run("through a link", func(t *testing.T) {
		root := seedLinkedVault(t, map[string]string{"archive/Projects": "../Journal"})
		plantNote(t, root, "trash/Projects/Planted.md")
		plantOrigins(t, root, vault.TrashOrigins{"trash/Projects/Planted.md": vault.FolderArchive})
		cs := runScoped(t, root, testScope(t, "write", nil, []string{"Journal"}))
		text, _ := contractCall(cs, "restore_from_trash", map[string]any{"path": "trash/Projects/Planted.md"})
		if want := "Error: This assistant cannot put notes there."; text != want {
			t.Errorf("got %q, want %q", text, want)
		}
		if got := journalNames(t, root); got != "Diary.md" {
			t.Errorf("Journal holds %s", got)
		}
	})
	t.Run("no record: the notes area, checked as before", func(t *testing.T) {
		root := seedLinkedVault(t, nil)
		plantNote(t, root, "trash/Elsewhere/Planted.md")
		cs := runScoped(t, root, testScope(t, "write", []string{"Projects", "trash"}, nil))
		text, _ := contractCall(cs, "restore_from_trash", map[string]any{"path": "trash/Elsewhere/Planted.md"})
		if want := "Error: This assistant can create and move notes only inside: Projects, trash."; text != want {
			t.Errorf("got %q, want %q", text, want)
		}
	})
}

// A server keeps the trash origins record to itself, so a scoped client's
// restore is checked where the note landed: one the server put back in the
// Archive, outside what the client may see, goes back to the trash and the
// client gets the usual refusal. The fake server here is a vault on this
// machine behind a wrapper, so the scoped backend cannot read its record.
func TestScopedRestoreOnAServerThatLandsOutOfScopeIsUndone(t *testing.T) {
	root := seedLinkedVault(t, nil)
	plantNote(t, root, "trash/Projects/Old.md")
	plantOrigins(t, root, vault.TrashOrigins{"trash/Projects/Old.md": vault.FolderArchive})
	local, err := backend.New(backend.Target{Kind: backend.KindLocal, Root: root}, backend.Options{})
	if err != nil {
		t.Fatal(err)
	}
	server := struct{ Backend }{local}
	scope := testScope(t, "write", []string{"Projects", "trash"}, nil)
	_, err = CallToolScoped(context.Background(), "restore_from_trash", map[string]any{"path": "trash/Projects/Old.md"}, server, scope)
	if want := "This assistant can create and move notes only inside: Projects, trash."; err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
	if _, err := os.Stat(filepath.Join(root, "archive", "Projects", "Old.md")); err == nil {
		t.Fatal("the note stayed in the Archive, outside the scope")
	}
	if _, err := os.Stat(filepath.Join(root, "trash", "Projects", "Old.md")); err != nil {
		t.Fatal("the note is not back in the trash:", err)
	}
	// Back in the trash it still remembers the Archive.
	data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(vault.TrashOriginsPath)))
	if got := vault.ParseTrashOrigins(string(data)); got["trash/Projects/Old.md"] != vault.FolderArchive {
		t.Fatalf("record %v", got)
	}

	// The same restore by a client that can see the Archive stands.
	wide := testScope(t, "write", []string{"Projects", "trash", "archive"}, nil)
	if _, err := CallToolScoped(context.Background(), "restore_from_trash", map[string]any{"path": "trash/Projects/Old.md"}, struct{ Backend }{local}, wide); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "archive", "Projects", "Old.md")); err != nil {
		t.Fatal("not restored to the Archive:", err)
	}
}
