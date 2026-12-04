package flashcards

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests check how flashcards turn on and off. They need this surface
// in package flashcards:
//
//	// Inspection tells what is in the card folder before the feature turns on.
//	type Inspection struct {
//	    Folder     string // absolute path of the card folder
//	    PlainNotes int    // notes under the folder that are not card pages
//	}
//
//	// Inspect reads the card folder. It writes no file and it makes no folder.
//	// It gives the error of vault.FlashcardsDir when the folder name is not
//	// usable. A folder that does not exist gives PlainNotes 0.
//	func Inspect(v *vault.Vault) (Inspection, error)
//
//	// Enable makes the card folder when it is absent and then stores
//	// enabled: true. When the folder has plain notes and adopt is false, it
//	// gives an error that names the count and it changes nothing. It never
//	// changes or deletes a file that exists.
//	func Enable(v *vault.Vault, adopt bool) error
//
//	// Disable stores enabled: false. It deletes no file.
//	func Disable(v *vault.Vault) error

// enSnapshot gives the bytes of every file under dir, by relative path.
// A folder has the value nil.
func enSnapshot(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			out[rel+"/"] = nil
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[rel] = data
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func enSameSnapshot(t *testing.T, before, after map[string][]byte, what string) {
	t.Helper()
	for rel, want := range before {
		got, ok := after[rel]
		if !ok {
			t.Errorf("%s: %s was deleted", what, rel)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: %s changed:\nbefore %q\nafter  %q", what, rel, want, got)
		}
	}
}

func enSettingsBytes(t *testing.T, root string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".zennotes", "vault.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	return data
}

func enWriteSettings(t *testing.T, root, text string) {
	t.Helper()
	scWrite(t, root, ".zennotes/vault.json", text)
}

const enPlain = "---\ntitle: Plain\n---\nJust a note.\n"

func enThreePlain(t *testing.T, root string) {
	t.Helper()
	scWrite(t, root, "flashcards/A.md", enPlain)
	scWrite(t, root, "flashcards/Sub/B.md", "B note\n")
	scWrite(t, root, "flashcards/C.md", "# C\n\n- [ ] task\n")
}

func TestEnableCreatesFolderAndObject(t *testing.T) {
	v, root := scVault(t)
	if err := Enable(v, false); err != nil {
		t.Fatalf("Enable gave an error: %v", err)
	}
	info, err := os.Stat(filepath.Join(root, "flashcards"))
	if err != nil || !info.IsDir() {
		t.Fatalf("the card folder does not exist after Enable: %v", err)
	}
	s := v.Settings()
	if !s.FlashcardsObject || !s.FlashcardsEnabled {
		t.Errorf("settings after Enable = object %v, enabled %v, want both true", s.FlashcardsObject, s.FlashcardsEnabled)
	}
}

func TestEnableKeepsOtherSettingsKeys(t *testing.T) {
	v, root := scVault(t)
	enWriteSettings(t, root, `{"favorites": ["inbox/X.md"], "mystery": {"a": 1}}`)
	if err := Enable(v, false); err != nil {
		t.Fatal(err)
	}
	data := string(enSettingsBytes(t, root))
	for _, want := range []string{"favorites", "inbox/X.md", "mystery"} {
		if !strings.Contains(data, want) {
			t.Errorf("vault.json lost %q after Enable:\n%s", want, data)
		}
	}
}

func TestEnableKeepsCardPageBytes(t *testing.T) {
	v, root := scVault(t)
	scWrite(t, root, "flashcards/One.md", scBasic("fc-en0000000a"))
	scWrite(t, root, "flashcards/Deep/Er/Two.md", scCloze("fc-en0000000b", 1, 2))
	before := enSnapshot(t, filepath.Join(root, "flashcards"))

	if err := Enable(v, false); err != nil {
		t.Fatalf("Enable gave an error: %v", err)
	}
	enSameSnapshot(t, before, enSnapshot(t, filepath.Join(root, "flashcards")), "Enable")
	if !v.Settings().FlashcardsEnabled {
		t.Error("the feature is off after Enable")
	}
}

func TestEnableAcceptsEmptyFolderWithNoAdopt(t *testing.T) {
	v, root := scVault(t)
	if err := os.MkdirAll(filepath.Join(root, "flashcards"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Enable(v, false); err != nil {
		t.Fatalf("Enable on an empty card folder gave an error: %v", err)
	}
	if !v.Settings().FlashcardsEnabled {
		t.Error("the feature is off after Enable")
	}
}

func TestEnableUsesCaseVariant(t *testing.T) {
	v, root := scVault(t)
	scWrite(t, root, "Flashcards/One.md", scBasic("fc-en0000000c"))
	if _, err := os.Stat(filepath.Join(root, "flashcards")); err != nil {
		t.Skip("the volume tells apart the names Flashcards and flashcards")
	}
	before := enSnapshot(t, filepath.Join(root, "Flashcards"))

	if err := Enable(v, false); err != nil {
		t.Fatalf("Enable gave an error: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if strings.EqualFold(e.Name(), "flashcards") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the vault root has %d card folders after Enable, want 1", n)
	}
	enSameSnapshot(t, before, enSnapshot(t, filepath.Join(root, "Flashcards")), "Enable")
	if !v.Settings().FlashcardsEnabled {
		t.Error("the feature is off after Enable")
	}
}

func TestEnableRefusesFileLinkAndRemap(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, root string)
	}{
		{"file", func(t *testing.T, root string) {
			scWrite(t, root, "flashcards", "not a folder")
		}},
		{"link", func(t *testing.T, root string) {
			if err := os.Symlink(t.TempDir(), filepath.Join(root, "flashcards")); err != nil {
				t.Skipf("no symbolic link: %v", err)
			}
		}},
		{"remap", func(t *testing.T, root string) {
			enWriteSettings(t, root, `{"systemFolderPaths": {"archive": "Flashcards"}}`)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, root := scVault(t)
			enWriteSettings(t, root, `{"favorites": []}`)
			tc.setup(t, root)
			before := enSettingsBytes(t, root)
			path := filepath.Join(root, "flashcards")

			err := Enable(v, true)
			if err == nil {
				t.Fatal("Enable gave no error")
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("the error %q does not name the path %s", err, path)
			}
			if after := enSettingsBytes(t, root); !bytes.Equal(before, after) {
				t.Errorf("vault.json changed:\nbefore %s\nafter  %s", before, after)
			}
			if _, ierr := Inspect(v); ierr == nil {
				t.Error("Inspect gave no error for the same folder")
			}
		})
	}
}

func TestEnableFolderCreateErrorKeepsObject(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the root user can write in a read-only folder")
	}
	v, root := scVault(t)
	enWriteSettings(t, root, `{"flashcards": {"enabled": false, "newPerDay": 7}}`)
	before := enSettingsBytes(t, root)
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })

	if err := Enable(v, false); err == nil {
		t.Fatal("Enable gave no error for a read-only vault root")
	}
	if after := enSettingsBytes(t, root); !bytes.Equal(before, after) {
		t.Errorf("vault.json changed after a folder error:\nbefore %s\nafter  %s", before, after)
	}
	if v.Settings().FlashcardsEnabled {
		t.Error("the feature is on after a folder error")
	}
	if _, err := os.Stat(filepath.Join(root, "flashcards")); err == nil {
		t.Error("the card folder exists after a folder error")
	}
}

func TestInspectCountsPlainNotes(t *testing.T) {
	v, root := scVault(t)
	enThreePlain(t, root)
	scWrite(t, root, "flashcards/Card.md", scBasic("fc-en0000000d"))
	scWrite(t, root, "flashcards/Deep/Cloze.md", scCloze("fc-en0000000e", 1))
	before := enSnapshot(t, root)

	got, err := Inspect(v)
	if err != nil {
		t.Fatalf("Inspect gave an error: %v", err)
	}
	if got.PlainNotes != 3 {
		t.Errorf("PlainNotes = %d, want 3", got.PlainNotes)
	}
	if want := filepath.Join(root, "flashcards"); got.Folder != want {
		t.Errorf("Folder = %q, want %q", got.Folder, want)
	}
	after := enSnapshot(t, root)
	enSameSnapshot(t, before, after, "Inspect")
	if len(after) != len(before) {
		t.Error("Inspect made a file or a folder")
	}
}

func TestInspectWithNoFolderMakesNothing(t *testing.T) {
	v, root := scVault(t)
	got, err := Inspect(v)
	if err != nil {
		t.Fatalf("Inspect gave an error: %v", err)
	}
	if got.PlainNotes != 0 {
		t.Errorf("PlainNotes = %d, want 0", got.PlainNotes)
	}
	if _, err := os.Stat(filepath.Join(root, "flashcards")); err == nil {
		t.Error("Inspect made the card folder")
	}
}

func TestEnableWithoutAdoptRefusesPlainNotes(t *testing.T) {
	v, root := scVault(t)
	enThreePlain(t, root)
	enWriteSettings(t, root, `{"favorites": []}`)
	before := enSnapshot(t, root)

	err := Enable(v, false)
	if err == nil {
		t.Fatal("Enable gave no error for a folder with plain notes and no adopt")
	}
	if !strings.Contains(err.Error(), "3") {
		t.Errorf("the error %q does not name the count 3", err)
	}
	after := enSnapshot(t, root)
	enSameSnapshot(t, before, after, "Enable without adopt")
	if len(after) != len(before) {
		t.Errorf("Enable without adopt made a file: %d entries before, %d after", len(before), len(after))
	}
	if v.Settings().FlashcardsEnabled {
		t.Error("the feature is on after the refusal")
	}
}

func TestEnableWithAdoptKeepsNoteBytes(t *testing.T) {
	v, root := scVault(t)
	enThreePlain(t, root)
	before := enSnapshot(t, filepath.Join(root, "flashcards"))

	if err := Enable(v, true); err != nil {
		t.Fatalf("Enable with adopt gave an error: %v", err)
	}
	enSameSnapshot(t, before, enSnapshot(t, filepath.Join(root, "flashcards")), "Enable with adopt")
	if !v.Settings().FlashcardsEnabled {
		t.Error("the feature is off after Enable with adopt")
	}
}

func TestDisableKeepsFiles(t *testing.T) {
	v, root := scVault(t)
	scWrite(t, root, "flashcards/One.md", scBasic("fc-en0000000f"))
	scWrite(t, root, "flashcards/Note.md", enPlain)
	scSeed(t, v, "fc-en0000000f", "flashcards/One.md", map[string]CardRecord{"front": scRecord(scDays(5))})
	if err := Enable(v, true); err != nil {
		t.Fatal(err)
	}
	before := enSnapshot(t, root)
	delete(before, filepath.Join(".zennotes", "vault.json"))

	if err := Disable(v); err != nil {
		t.Fatalf("Disable gave an error: %v", err)
	}
	s := v.Settings()
	if !s.FlashcardsObject || s.FlashcardsEnabled {
		t.Errorf("settings after Disable = object %v, enabled %v, want object true and enabled false", s.FlashcardsObject, s.FlashcardsEnabled)
	}
	enSameSnapshot(t, before, enSnapshot(t, root), "Disable")
}

func TestEnableAfterDisableKeepsState(t *testing.T) {
	v, root := scVault(t)
	due := scDays(12)
	scWrite(t, root, "flashcards/Off.md", scBasic("fc-en00000010"))
	scSeed(t, v, "fc-en00000010", "flashcards/Off.md", map[string]CardRecord{"front": scRecord(due)})
	if err := Enable(v, false); err != nil {
		t.Fatal(err)
	}
	scScan(t, v, scT0)
	stateBefore := scRaw(t, v, "fc-en00000010")

	if err := Disable(v); err != nil {
		t.Fatal(err)
	}
	if err := Enable(v, false); err != nil {
		t.Fatalf("Enable after Disable gave an error: %v", err)
	}
	d := scScan(t, v, scDays(1))
	c, ok := scCard(d, "flashcards/Off.md", "front")
	if !ok || !c.HasState || !c.State.Due.Equal(due) {
		t.Errorf("card after off and on = %+v (found %v), want due %s", c.State, ok, due)
	}
	if after := scRaw(t, v, "fc-en00000010"); !bytes.Equal(stateBefore, after) {
		t.Errorf("the state file changed over off and on:\nbefore %s\nafter  %s", stateBefore, after)
	}
}
