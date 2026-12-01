package mcp

import (
	"os"
	"path/filepath"
	"testing"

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
