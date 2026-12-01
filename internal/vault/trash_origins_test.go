package vault

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type trashOriginsCases struct {
	Path  string `json:"path"`
	Parse []struct {
		Name    string       `json:"name"`
		Text    *string      `json:"text"`
		Origins TrashOrigins `json:"origins"`
	} `json:"parse"`
	Serialize []struct {
		Name    string       `json:"name"`
		Origins TrashOrigins `json:"origins"`
		Text    string       `json:"text"`
	} `json:"serialize"`
	Record []struct {
		Name      string       `json:"name"`
		Origins   TrashOrigins `json:"origins"`
		TrashPath string       `json:"trashPath"`
		From      NoteFolder   `json:"from"`
		After     TrashOrigins `json:"after"`
	} `json:"record"`
	Restore []struct {
		Name      string       `json:"name"`
		Origins   TrashOrigins `json:"origins"`
		TrashPath string       `json:"trashPath"`
		Target    NoteFolder   `json:"target"`
		After     TrashOrigins `json:"after"`
	} `json:"restore"`
	Forget []struct {
		Name      string       `json:"name"`
		Origins   TrashOrigins `json:"origins"`
		TrashPath string       `json:"trashPath"`
		After     TrashOrigins `json:"after"`
	} `json:"forget"`
	ForgetUnder []struct {
		Name    string       `json:"name"`
		Origins TrashOrigins `json:"origins"`
		Dir     string       `json:"dir"`
		After   TrashOrigins `json:"after"`
	} `json:"forgetUnder"`
	Move []struct {
		Name       string       `json:"name"`
		Origins    TrashOrigins `json:"origins"`
		From       string       `json:"from"`
		FromFolder NoteFolder   `json:"fromFolder"`
		To         string       `json:"to"`
		ToFolder   NoteFolder   `json:"toFolder"`
		After      TrashOrigins `json:"after"`
	} `json:"move"`
}

func loadTrashOriginsCases(t *testing.T) trashOriginsCases {
	t.Helper()
	data, err := os.ReadFile("testdata/trash-origins.cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var provenance struct{ Sha256 string }
	source, err := os.ReadFile("testdata/trash-origins.cases.json.source.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(source, &provenance); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != provenance.Sha256 {
		t.Fatal("shared fixture checksum differs")
	}
	var c trashOriginsCases
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Parse) == 0 || len(c.Serialize) == 0 || len(c.Record) == 0 || len(c.Restore) == 0 || len(c.Forget) == 0 || len(c.ForgetUnder) == 0 || len(c.Move) == 0 {
		t.Fatal("a section of the trash origins table is empty")
	}
	return c
}

func sameOrigins(got, want TrashOrigins) bool {
	return len(got) == len(want) && maps.Equal(got, want)
}

// TestSharedTrashOriginsContract runs every case of the table every program
// that moves notes in and out of the trash runs.
func TestSharedTrashOriginsContract(t *testing.T) {
	c := loadTrashOriginsCases(t)
	if c.Path != TrashOriginsPath {
		t.Fatalf("record path %q, table says %q", TrashOriginsPath, c.Path)
	}
	for _, tc := range c.Parse {
		t.Run("parse/"+tc.Name, func(t *testing.T) {
			text := ""
			if tc.Text != nil {
				text = *tc.Text
			}
			if got := ParseTrashOrigins(text); !sameOrigins(got, tc.Origins) {
				t.Fatalf("got %v, want %v", got, tc.Origins)
			}
		})
	}
	for _, tc := range c.Serialize {
		t.Run("serialize/"+tc.Name, func(t *testing.T) {
			if got := SerializeTrashOrigins(tc.Origins); got != tc.Text {
				t.Fatalf("got %q, want %q", got, tc.Text)
			}
			if back := ParseTrashOrigins(tc.Text); !sameOrigins(back, tc.Origins) {
				t.Fatalf("round trip gave %v", back)
			}
		})
	}
	for _, tc := range c.Record {
		t.Run("record/"+tc.Name, func(t *testing.T) {
			before := maps.Clone(tc.Origins)
			if got := RecordTrashed(tc.Origins, tc.TrashPath, tc.From); !sameOrigins(got, tc.After) {
				t.Fatalf("got %v, want %v", got, tc.After)
			}
			if !sameOrigins(tc.Origins, before) {
				t.Fatal("the record passed in was changed")
			}
		})
	}
	for _, tc := range c.Restore {
		t.Run("restore/"+tc.Name, func(t *testing.T) {
			if got := TrashRestoreTarget(tc.Origins, tc.TrashPath); got != tc.Target {
				t.Fatalf("target %q, want %q", got, tc.Target)
			}
			if got := ForgetTrashed(tc.Origins, tc.TrashPath); !sameOrigins(got, tc.After) {
				t.Fatalf("after %v, want %v", got, tc.After)
			}
		})
	}
	for _, tc := range c.Forget {
		t.Run("forget/"+tc.Name, func(t *testing.T) {
			before := maps.Clone(tc.Origins)
			if got := ForgetTrashed(tc.Origins, tc.TrashPath); !sameOrigins(got, tc.After) {
				t.Fatalf("got %v, want %v", got, tc.After)
			}
			if !sameOrigins(tc.Origins, before) {
				t.Fatal("the record passed in was changed")
			}
		})
	}
	for _, tc := range c.ForgetUnder {
		t.Run("forgetUnder/"+tc.Name, func(t *testing.T) {
			before := maps.Clone(tc.Origins)
			if got := ForgetTrashedUnder(tc.Origins, tc.Dir); !sameOrigins(got, tc.After) {
				t.Fatalf("got %v, want %v", got, tc.After)
			}
			if !sameOrigins(tc.Origins, before) {
				t.Fatal("the record passed in was changed")
			}
		})
	}
	for _, tc := range c.Move {
		t.Run("move/"+tc.Name, func(t *testing.T) {
			before := maps.Clone(tc.Origins)
			if got := FollowMove(tc.Origins, tc.From, tc.FromFolder, tc.To, tc.ToFolder); !sameOrigins(got, tc.After) {
				t.Fatalf("got %v, want %v", got, tc.After)
			}
			if !sameOrigins(tc.Origins, before) {
				t.Fatal("the record passed in was changed")
			}
		})
	}
}

// JSON.stringify escapes only the quote, the backslash and control
// characters, and sorts keys by UTF-16 code unit: zn writes what the desktop
// writes for any path.
func TestSerializeTrashOriginsMatchesJavaScript(t *testing.T) {
	got := SerializeTrashOrigins(TrashOrigins{
		"trash/\U0001F600.md": FolderQuick,
		"trash/～.md":          FolderArchive,
		"trash/a<b>&\".md":    FolderArchive,
		"trash/tab\t.md":      FolderQuick,
	})
	want := "{\n  \"version\": 1,\n  \"origins\": {\n" +
		"    \"trash/a<b>&\\\".md\": \"archive\",\n" +
		"    \"trash/tab\\t.md\": \"quick\",\n" +
		"    \"trash/\U0001F600.md\": \"quick\",\n" +
		"    \"trash/～.md\": \"archive\"\n" +
		"  }\n}\n"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// --- on a real vault ---

func readOriginsFile(t *testing.T, v *Vault) (TrashOrigins, bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(v.Root(), ".zennotes", "trash-origins.json"))
	if os.IsNotExist(err) {
		return TrashOrigins{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != SerializeTrashOrigins(ParseTrashOrigins(string(data))) {
		t.Fatalf("the record is not written in the shared shape:\n%s", data)
	}
	return ParseTrashOrigins(string(data)), true
}

func wantOrigins(t *testing.T, v *Vault, want TrashOrigins) {
	t.Helper()
	got, _ := readOriginsFile(t, v)
	if !sameOrigins(got, want) {
		t.Fatalf("record %v, want %v", got, want)
	}
}

func wantFile(t *testing.T, v *Vault, rel string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(v.Root(), filepath.FromSlash(rel))); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
}

func TestTrashAndRestoreFromTheArchiveKeepsTheSubfolder(t *testing.T) {
	v := newTestVault(t)
	writeFile(t, filepath.Join(v.Root(), "archive", "Work", "Plan.md"), "# Plan\n")

	trashed, err := v.MoveToTrash("archive/Work/Plan.md")
	if err != nil {
		t.Fatal(err)
	}
	if trashed.Path != "trash/Work/Plan.md" {
		t.Fatalf("trashed to %s", trashed.Path)
	}
	wantOrigins(t, v, TrashOrigins{"trash/Work/Plan.md": FolderArchive})
	if got := v.TrashRestoreFolder("trash/Work/Plan.md"); got != FolderArchive {
		t.Fatalf("restore folder %s", got)
	}

	restored, err := v.RestoreFromTrash(trashed.Path)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Path != "archive/Work/Plan.md" || restored.Folder != FolderArchive {
		t.Fatalf("restored to %s (%s)", restored.Path, restored.Folder)
	}
	wantFile(t, v, "archive/Work/Plan.md")
	wantOrigins(t, v, TrashOrigins{})
}

func TestTrashAndRestoreFromTheQuickNotes(t *testing.T) {
	v := newTestVault(t)
	writeFile(t, filepath.Join(v.Root(), "quick", "Ideas", "Idea.md"), "# Idea\n")

	trashed, err := v.MoveToTrash("quick/Ideas/Idea.md")
	if err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{"trash/Ideas/Idea.md": FolderQuick})
	restored, err := v.RestoreFromTrash(trashed.Path)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Path != "quick/Ideas/Idea.md" || restored.Folder != FolderQuick {
		t.Fatalf("restored to %s (%s)", restored.Path, restored.Folder)
	}
	wantOrigins(t, v, TrashOrigins{})
}

func TestTrashAndRestoreFromTheNotesAreaWritesNoRecord(t *testing.T) {
	v := newTestVault(t)
	writeFile(t, filepath.Join(v.Root(), "inbox", "Work", "Plan.md"), "# Plan\n")

	trashed, err := v.MoveToTrash("inbox/Work/Plan.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := readOriginsFile(t, v); exists {
		t.Fatal("a note from the notes area wrote a record")
	}
	restored, err := v.RestoreFromTrash(trashed.Path)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Path != "inbox/Work/Plan.md" || restored.Folder != FolderInbox {
		t.Fatalf("restored to %s (%s)", restored.Path, restored.Folder)
	}
	if _, exists := readOriginsFile(t, v); exists {
		t.Fatal("restoring wrote a record")
	}
}

// An older program that restores without reading the record leaves its entry
// behind. A later note trashed from the notes area to the same path must not
// be sent to the Archive by it.
func TestALaterTrashFromTheNotesAreaClearsAStaleEntry(t *testing.T) {
	v := newTestVault(t)
	writeFile(t, filepath.Join(v.Root(), ".zennotes", "trash-origins.json"),
		SerializeTrashOrigins(TrashOrigins{"trash/Plan.md": FolderArchive, "trash/Other.md": FolderQuick}))
	writeFile(t, filepath.Join(v.Root(), "inbox", "Plan.md"), "# Plan\n")

	trashed, err := v.MoveToTrash("inbox/Plan.md")
	if err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{"trash/Other.md": FolderQuick})
	restored, err := v.RestoreFromTrash(trashed.Path)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Path != "inbox/Plan.md" {
		t.Fatalf("restored to %s", restored.Path)
	}
}

func TestDeleteForeverAndEmptyTrashForgetOrigins(t *testing.T) {
	v := newTestVault(t)
	for _, rel := range []string{"archive/A.md", "quick/B.md", "archive/Work/C.md", "inbox/D.md"} {
		writeFile(t, filepath.Join(v.Root(), filepath.FromSlash(rel)), "# x\n")
		if _, err := v.MoveToTrash(rel); err != nil {
			t.Fatal(err)
		}
	}
	wantOrigins(t, v, TrashOrigins{"trash/A.md": FolderArchive, "trash/B.md": FolderQuick, "trash/Work/C.md": FolderArchive})

	if err := v.DeleteNote("trash/A.md"); err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{"trash/B.md": FolderQuick, "trash/Work/C.md": FolderArchive})

	if err := v.DeleteFolder(FolderTrash, "Work"); err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{"trash/B.md": FolderQuick})

	if err := v.EmptyTrash(); err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{})
}

// A permanent delete of a live note never touches the record.
func TestDeletingALiveNoteLeavesTheRecordAlone(t *testing.T) {
	v := newTestVault(t)
	writeFile(t, filepath.Join(v.Root(), "archive", "A.md"), "# A\n")
	if _, err := v.MoveToTrash("archive/A.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(v.Root(), "archive", "A.md"), "# A again\n")
	if err := v.DeleteNote("archive/A.md"); err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{"trash/A.md": FolderArchive})
}

func TestARemappedTrashFolder(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".zennotes", "vault.json"),
		`{"primaryNotesLocation":"inbox","systemFolderPaths":{"trash":"Bin","archive":"History"}}`)
	writeFile(t, filepath.Join(root, "History", "Work", "Plan.md"), "# Plan\n")
	writeFile(t, filepath.Join(root, "History", "Old.md"), "# Old\n")
	v, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}

	trashed, err := v.MoveToTrash("History/Work/Plan.md")
	if err != nil {
		t.Fatal(err)
	}
	if trashed.Path != "Bin/Work/Plan.md" {
		t.Fatalf("trashed to %s", trashed.Path)
	}
	wantOrigins(t, v, TrashOrigins{"Bin/Work/Plan.md": FolderArchive})
	restored, err := v.RestoreFromTrash(trashed.Path)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Path != "History/Work/Plan.md" || restored.Folder != FolderArchive {
		t.Fatalf("restored to %s (%s)", restored.Path, restored.Folder)
	}

	if _, err := v.MoveToTrash("History/Old.md"); err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{"Bin/Old.md": FolderArchive})
	if err := v.EmptyTrash(); err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{})
}

// A note trashed from the Archive in a vault whose notes live at its root
// (Obsidian-style) comes back to the Archive, and one from the root to the root.
func TestRootPrimaryVault(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".zennotes", "vault.json"), `{"primaryNotesLocation":"root"}`)
	writeFile(t, filepath.Join(root, "archive", "Work", "Plan.md"), "# Plan\n")
	writeFile(t, filepath.Join(root, "Work", "Live.md"), "# Live\n")
	v, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ from, trash, back string }{
		{"archive/Work/Plan.md", "trash/Work/Plan.md", "archive/Work/Plan.md"},
		{"Work/Live.md", "trash/Work/Live.md", "Work/Live.md"},
	} {
		trashed, err := v.MoveToTrash(tc.from)
		if err != nil {
			t.Fatal(err)
		}
		if trashed.Path != tc.trash {
			t.Fatalf("trashed to %s, want %s", trashed.Path, tc.trash)
		}
		restored, err := v.RestoreFromTrash(trashed.Path)
		if err != nil {
			t.Fatal(err)
		}
		if restored.Path != tc.back {
			t.Fatalf("restored to %s, want %s", restored.Path, tc.back)
		}
	}
	wantOrigins(t, v, TrashOrigins{})
}

func TestACorruptRecordStillRestoresToTheNotesArea(t *testing.T) {
	for _, text := range []string{"{not json", "[]", `{"version":2,"origins":{"trash/Plan.md":"archive"}}`, ""} {
		v := newTestVault(t)
		writeFile(t, filepath.Join(v.Root(), ".zennotes", "trash-origins.json"), text)
		writeFile(t, filepath.Join(v.Root(), "trash", "Plan.md"), "# Plan\n")
		restored, err := v.RestoreFromTrash("trash/Plan.md")
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if restored.Path != "inbox/Plan.md" {
			t.Fatalf("%q: restored to %s", text, restored.Path)
		}
		// Nothing changed, so the unreadable file is left as it was.
		data, _ := os.ReadFile(filepath.Join(v.Root(), ".zennotes", "trash-origins.json"))
		if string(data) != text {
			t.Fatalf("%q: rewritten to %q", text, data)
		}
	}
}

// A record that cannot be written never fails the trash or the restore.
func TestAnUnwritableRecordDoesNotFailTheMove(t *testing.T) {
	v := newTestVault(t)
	// A directory where the record's file goes: every write of it fails.
	if err := os.MkdirAll(filepath.Join(v.Root(), ".zennotes", "trash-origins.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(v.Root(), "archive", "Plan.md"), "# Plan\n")
	trashed, err := v.MoveToTrash("archive/Plan.md")
	if err != nil {
		t.Fatal(err)
	}
	restored, err := v.RestoreFromTrash(trashed.Path)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Path != "inbox/Plan.md" {
		t.Fatalf("restored to %s", restored.Path)
	}
}

// Moving a note into, out of and around the trash by hand keeps the record
// in step: move_note into the trash records like move_to_trash, out of it
// forgets, and within it the origin follows the note, as it does when the
// note or its folder is renamed there.
func TestMovesAndRenamesInTheTrashCarryTheOrigin(t *testing.T) {
	v := newTestVault(t)
	writeFile(t, filepath.Join(v.Root(), "archive", "Work", "Plan.md"), "# Plan\n")

	moved, err := v.MoveNote("archive/Work/Plan.md", FolderTrash, "Work")
	if err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{"trash/Work/Plan.md": FolderArchive})

	moved, err = v.MoveNote(moved.Path, FolderTrash, "Later")
	if err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{"trash/Later/Plan.md": FolderArchive})

	renamed, err := v.RenameNote(moved.Path, "Roadmap")
	if err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{"trash/Later/Roadmap.md": FolderArchive})

	if _, err := v.RenameFolder(FolderTrash, "Later", "Someday"); err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{"trash/Someday/Roadmap.md": FolderArchive})
	_ = renamed

	restored, err := v.RestoreFromTrash("trash/Someday/Roadmap.md")
	if err != nil {
		t.Fatal(err)
	}
	if restored.Path != "archive/Someday/Roadmap.md" {
		t.Fatalf("restored to %s", restored.Path)
	}

	// Out of the trash by move_note: the entry goes with it.
	writeFile(t, filepath.Join(v.Root(), "quick", "Idea.md"), "# Idea\n")
	trashed, err := v.MoveToTrash("quick/Idea.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.MoveNote(trashed.Path, FolderInbox, ""); err != nil {
		t.Fatal(err)
	}
	wantOrigins(t, v, TrashOrigins{})
}

// Two notes trashed from different folders to the same name each keep their
// own origin: the second gets a unique name in the trash.
func TestCollidingTrashNamesKeepTheirOwnOrigins(t *testing.T) {
	v := newTestVault(t)
	writeFile(t, filepath.Join(v.Root(), "archive", "Plan.md"), "# A\n")
	writeFile(t, filepath.Join(v.Root(), "quick", "Plan.md"), "# Q\n")
	a, err := v.MoveToTrash("archive/Plan.md")
	if err != nil {
		t.Fatal(err)
	}
	q, err := v.MoveToTrash("quick/Plan.md")
	if err != nil {
		t.Fatal(err)
	}
	if a.Path == q.Path {
		t.Fatalf("both trashed to %s", a.Path)
	}
	wantOrigins(t, v, TrashOrigins{a.Path: FolderArchive, q.Path: FolderQuick})
	ra, err := v.RestoreFromTrash(a.Path)
	if err != nil {
		t.Fatal(err)
	}
	rq, err := v.RestoreFromTrash(q.Path)
	if err != nil {
		t.Fatal(err)
	}
	if ra.Folder != FolderArchive || rq.Folder != FolderQuick {
		t.Fatalf("restored to %s and %s", ra.Path, rq.Path)
	}
}

// The record lives in .zennotes and is never a note: not in the listings, not
// in search, not in the folder tree.
func TestTheRecordIsNeverANote(t *testing.T) {
	v := newTestVault(t)
	writeFile(t, filepath.Join(v.Root(), "archive", "Plan.md"), "# Plan\nversion origins archive\n")
	if _, err := v.MoveToTrash("archive/Plan.md"); err != nil {
		t.Fatal(err)
	}
	if _, exists := readOriginsFile(t, v); !exists {
		t.Fatal("no record written")
	}
	notes, err := v.ListNotes()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range notes {
		if strings.Contains(n.Path, "trash-origins") || strings.HasPrefix(n.Path, ".zennotes") {
			t.Fatalf("listed %s", n.Path)
		}
	}
	matches, err := v.SearchText("origins", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range matches {
		if strings.Contains(m.Path, "trash-origins") {
			t.Fatalf("search found %s", m.Path)
		}
	}
	folders, err := v.ListFolders()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range folders {
		if strings.Contains(f.Subpath, ".zennotes") {
			t.Fatalf("folder %+v", f)
		}
	}
	if _, err := v.ReadNote(TrashOriginsPath); err == nil {
		t.Fatal("the record reads as a note")
	}
}

// A note with no entry moved, inside the trash, onto a path a stale entry
// names takes that path without its origin: the stale entry goes.
func TestAMoveInTheTrashOntoAStaleEntryClearsIt(t *testing.T) {
	v := newTestVault(t)
	writeFile(t, filepath.Join(v.Root(), ".zennotes", "trash-origins.json"),
		SerializeTrashOrigins(TrashOrigins{"trash/b.md": FolderQuick}))
	writeFile(t, filepath.Join(v.Root(), "trash", "Work", "b.md"), "# b\n")
	moved, err := v.MoveNote("trash/Work/b.md", FolderTrash, "")
	if err != nil {
		t.Fatal(err)
	}
	if moved.Path != "trash/b.md" {
		t.Fatalf("moved to %s", moved.Path)
	}
	wantOrigins(t, v, TrashOrigins{})
	restored, err := v.RestoreFromTrash(moved.Path)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Path != "inbox/b.md" {
		t.Fatalf("restored to %s", restored.Path)
	}
}
