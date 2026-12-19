package vault

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const (
	cardPageText = "---\nflashcard: basic\nfield: physics\n---\nWhat is a zebrafish #exam\n?\nA small fish [[Plain]]\n- [ ] read\n"
	plainText    = "# Plain\nA plain note about a zebrafish #bio\n- [ ] write\n"
)

// cardVault writes a vault.json and the given files under a new temporary
// directory, and opens the vault. An empty settings string writes no file.
func cardVault(t *testing.T, settings string, files map[string]string) (*Vault, string) {
	t.Helper()
	root := t.TempDir()
	if settings != "" {
		files = mergeFiles(files, map[string]string{".zennotes/vault.json": settings})
	}
	for rel, body := range files {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	v, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return v, root
}

func mergeFiles(a, b map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func notePathsOf(t *testing.T, v *Vault) []string {
	t.Helper()
	notes, err := v.ListNotes()
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, n := range notes {
		out = append(out, n.Path)
	}
	sort.Strings(out)
	return out
}

func hasPathPrefix(paths []string, prefix string) bool {
	for _, p := range paths {
		if strings.HasPrefix(strings.ToLower(p), strings.ToLower(prefix)) {
			return true
		}
	}
	return false
}

// A vault with no flashcards object treats a top-level flashcards folder as
// any other folder: listing, search, tags and tasks show its pages, in the
// root layout and in the inbox layout.
func TestPlainFlashcardsFolderIsNotesWithNoObject(t *testing.T) {
	layouts := []struct{ name, settings, dir string }{
		{"root layout", `{"primaryNotesLocation":"root"}`, "flashcards"},
		{"inbox layout", `{"primaryNotesLocation":"inbox"}`, "inbox/flashcards"},
	}
	for _, tc := range layouts {
		t.Run(tc.name, func(t *testing.T) {
			plain := "Plain.md"
			if tc.dir != "flashcards" {
				plain = "inbox/Plain.md"
			}
			v, _ := cardVault(t, tc.settings, map[string]string{
				plain:            plainText,
				tc.dir + "/c.md": cardPageText,
			})
			card := tc.dir + "/c.md"
			if paths := notePathsOf(t, v); !cardListHas(paths, card) {
				t.Fatalf("ListNotes = %v, want %s in the notes", paths, card)
			}
			matches, err := v.SearchText("zebrafish", 50)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, m := range matches {
				if m.Path == card {
					found = true
				}
			}
			if !found {
				t.Errorf("SearchText does not find the page %s: %+v", card, matches)
			}
			tasks, err := v.ScanTasks(ParseTasksOptions{})
			if err != nil {
				t.Fatal(err)
			}
			found = false
			for _, task := range tasks {
				if task.SourcePath == card {
					found = true
				}
			}
			if !found {
				t.Errorf("ScanTasks does not find the task in %s", card)
			}
			notes, _ := v.ListNotes()
			tagged := false
			for _, n := range notes {
				if n.Path == card && cardListHas(n.Tags, "exam") {
					tagged = true
				}
			}
			if !tagged {
				t.Errorf("the tags of %s do not hold exam", card)
			}
			back, err := v.Backlinks(plain)
			if err != nil {
				t.Fatal(err)
			}
			linked := false
			for _, b := range back {
				if b.Path == card {
					linked = true
				}
			}
			if !linked {
				t.Errorf("Backlinks of %s does not hold %s", plain, card)
			}
		})
	}
}

// With no object, the mode switch moves the folder as it moves any other
// folder: into the inbox, and back to the root.
func TestPlainFlashcardsFolderMovesWithModeSwitch(t *testing.T) {
	v, root := cardVault(t, `{"primaryNotesLocation":"root"}`, map[string]string{
		"Plain.md":         plainText,
		"flashcards/c.md":  cardPageText,
		"other/control.md": cardPageText,
	})
	if _, err := v.SwitchPrimaryMode(PrimaryNotesInbox); err != nil {
		t.Fatal(err)
	}
	cardMustExist(t, filepath.Join(root, "inbox", "flashcards", "c.md"))
	cardMustExist(t, filepath.Join(root, "inbox", "other", "control.md"))
	cardMustNotExist(t, filepath.Join(root, "flashcards"))
	if _, err := v.SwitchPrimaryMode(PrimaryNotesRoot); err != nil {
		t.Fatal(err)
	}
	cardMustExist(t, filepath.Join(root, "flashcards", "c.md"))
	cardMustNotExist(t, filepath.Join(root, "inbox", "flashcards"))
}

// When the object exists, on or off, the card folder is not a note folder:
// no listing, search, tag, task, folder list or backlink shows its pages.
func TestCardFolderHiddenWhenObjectExists(t *testing.T) {
	objects := []struct{ name, object string }{
		{"on", `{"flashcards":{"enabled":true}`},
		{"off", `{"flashcards":{"enabled":false}`},
		{"object with no enabled key", `{"flashcards":{}`},
	}
	layouts := []struct{ name, extra string }{
		{"root layout", `,"primaryNotesLocation":"root"}`},
		{"inbox layout", `,"primaryNotesLocation":"inbox"}`},
	}
	for _, o := range objects {
		for _, l := range layouts {
			t.Run(o.name+", "+l.name, func(t *testing.T) {
				files := map[string]string{
					"flashcards/c.md":             cardPageText,
					"flashcards/sub/deeper.md":    cardPageText,
					"flashcards/sub/not-card.md":  "# Not a card\nzebrafish #exam\n- [ ] read\n",
					"flashcards/.hidden/dot.md":   cardPageText,
					"inbox/Plain.md":              plainText,
					"inbox/Other/inbox-note.md":   "# Inbox note\n",
					"Plain.md":                    plainText,
					"Other/root-mode-note.md":     "# Root note\n",
					"archive/old.md":              "# Old\n",
					"quick/q.md":                  "# Quick\n",
					"flashcards/sub/inner/zzz.md": cardPageText,
				}
				if strings.Contains(l.extra, "inbox") {
					delete(files, "Plain.md")
					delete(files, "Other/root-mode-note.md")
				} else {
					delete(files, "inbox/Plain.md")
					delete(files, "inbox/Other/inbox-note.md")
				}
				v, _ := cardVault(t, o.object+l.extra, files)
				paths := notePathsOf(t, v)
				if hasPathPrefix(paths, "flashcards/") || hasPathPrefix(paths, "inbox/flashcards/") {
					t.Errorf("ListNotes shows card folder pages: %v", paths)
				}
				if len(paths) == 0 {
					t.Fatalf("ListNotes is empty; the other notes must stay")
				}
				notes, _ := v.ListNotes()
				for _, n := range notes {
					if cardListHas(n.Tags, "exam") {
						t.Errorf("the tag list holds exam from %s", n.Path)
					}
				}
				matches, err := v.SearchText("zebrafish", 100)
				if err != nil {
					t.Fatal(err)
				}
				for _, m := range matches {
					if strings.Contains(m.Path, "flashcards/") {
						t.Errorf("SearchText shows %s", m.Path)
					}
				}
				if len(matches) == 0 {
					t.Errorf("SearchText finds nothing; Plain.md holds the word")
				}
				tasks, err := v.ScanTasks(ParseTasksOptions{IncludeExcluded: true})
				if err != nil {
					t.Fatal(err)
				}
				for _, task := range tasks {
					if strings.Contains(task.SourcePath, "flashcards/") {
						t.Errorf("ScanTasks shows a task of %s", task.SourcePath)
					}
				}
				if len(tasks) == 0 {
					t.Errorf("ScanTasks finds nothing; Plain.md holds a task")
				}
				folders, err := v.ListFolders()
				if err != nil {
					t.Fatal(err)
				}
				for _, f := range folders {
					if strings.EqualFold(strings.SplitN(f.Subpath, "/", 2)[0], "flashcards") {
						t.Errorf("ListFolders shows %+v", f)
					}
				}
				plain := "Plain.md"
				if strings.Contains(l.extra, "inbox") {
					plain = "inbox/Plain.md"
				}
				back, err := v.Backlinks(plain)
				if err != nil {
					t.Fatal(err)
				}
				for _, b := range back {
					if strings.Contains(b.Path, "flashcards/") {
						t.Errorf("Backlinks shows %s", b.Path)
					}
				}
			})
		}
	}
}

// A wikilink does not resolve to a card page, by title or by path, and a
// note with the same title as a card page still resolves.
func TestWikilinkDoesNotResolveToCardPage(t *testing.T) {
	v, _ := cardVault(t, `{"primaryNotesLocation":"root","flashcards":{"enabled":true}}`, map[string]string{
		"Plain.md":                  plainText,
		"flashcards/Card One.md":    cardPageText,
		"flashcards/sub/Deep.md":    cardPageText,
		"flashcards/Shared name.md": cardPageText,
		"Shared name.md":            "# Shared name\nA note\n",
	})
	notes, err := v.ListNotes()
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"Card One", "Deep", "flashcards/Card One", "flashcards/sub/Deep.md"} {
		if n, ok := ResolveWikilink(notes, target); ok {
			t.Errorf("[[%s]] resolves to %s", target, n.Path)
		}
	}
	n, ok := ResolveWikilink(notes, "Shared name")
	if !ok || n.Path != "Shared name.md" {
		t.Errorf("[[Shared name]] = %q, %v; want the note Shared name.md", n.Path, ok)
	}
}

// The mode switch leaves the card folder at the vault top level in both
// directions, and keeps the object in vault.json.
func TestModeSwitchKeepsCardFolderAtTop(t *testing.T) {
	for _, enabled := range []string{"true", "false"} {
		t.Run("enabled "+enabled, func(t *testing.T) {
			v, root := cardVault(t, `{"primaryNotesLocation":"root","flashcards":{"enabled":`+enabled+`}}`, map[string]string{
				"Plain.md":                plainText,
				"Notes/n.md":              "# n\n",
				"flashcards/c.md":         cardPageText,
				"flashcards/sub/d.md":     cardPageText,
				"flashcards/.hidden/e.md": cardPageText,
			})
			before := map[string]string{}
			for _, rel := range []string{"flashcards/c.md", "flashcards/sub/d.md", "flashcards/.hidden/e.md"} {
				before[rel] = cardReadFile(t, filepath.Join(root, filepath.FromSlash(rel)))
			}
			if _, err := v.SwitchPrimaryMode(PrimaryNotesInbox); err != nil {
				t.Fatal(err)
			}
			cardMustExist(t, filepath.Join(root, "inbox", "Plain.md"))
			cardMustExist(t, filepath.Join(root, "inbox", "Notes", "n.md"))
			cardMustNotExist(t, filepath.Join(root, "inbox", "flashcards"))
			for rel, want := range before {
				if got := cardReadFile(t, filepath.Join(root, filepath.FromSlash(rel))); got != want {
					t.Errorf("%s changed in the switch to inbox", rel)
				}
			}
			if _, err := v.SwitchPrimaryMode(PrimaryNotesRoot); err != nil {
				t.Fatal(err)
			}
			cardMustExist(t, filepath.Join(root, "Plain.md"))
			cardMustNotExist(t, filepath.Join(root, "inbox", "flashcards"))
			for rel, want := range before {
				if got := cardReadFile(t, filepath.Join(root, filepath.FromSlash(rel))); got != want {
					t.Errorf("%s changed in the switch to root", rel)
				}
			}
			raw := cardReadFile(t, filepath.Join(root, ".zennotes", "vault.json"))
			if !strings.Contains(raw, `"flashcards"`) || !strings.Contains(raw, enabled) {
				t.Errorf("vault.json lost the flashcards object: %s", raw)
			}
		})
	}
}

// A card folder at the top level of an inbox-layout vault stays there when
// the switch to root moves the inbox notes.
func TestModeSwitchToRootDoesNotMoveCardFolderFromInbox(t *testing.T) {
	v, root := cardVault(t, `{"primaryNotesLocation":"inbox","flashcards":{"enabled":true}}`, map[string]string{
		"inbox/Plain.md":  plainText,
		"flashcards/c.md": cardPageText,
	})
	if _, err := v.SwitchPrimaryMode(PrimaryNotesRoot); err != nil {
		t.Fatal(err)
	}
	cardMustExist(t, filepath.Join(root, "Plain.md"))
	cardMustExist(t, filepath.Join(root, "flashcards", "c.md"))
	notes := notePathsOf(t, v)
	if hasPathPrefix(notes, "flashcards/") {
		t.Errorf("ListNotes shows card pages: %v", notes)
	}
}

// The folder resolves to the existing top-level directory.
func TestCardFolderResolvesExistingFolder(t *testing.T) {
	v, root := cardVault(t, `{"flashcards":{"enabled":true}}`, map[string]string{
		"flashcards/c.md": cardPageText,
	})
	got, err := v.FlashcardsDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "flashcards")
	gi, err1 := os.Stat(got)
	wi, err2 := os.Stat(want)
	if err1 != nil || err2 != nil || !os.SameFile(gi, wi) {
		t.Errorf("FlashcardsDir = %q, want the directory %q", got, want)
	}
}

// On a case-insensitive volume a case variant is the same folder: zn makes no
// second folder and hides the variant like the folder itself.
func TestCardFolderCaseVariant(t *testing.T) {
	probe := t.TempDir()
	if !caseInsensitive(t, probe) {
		t.Skip("the temporary directory is case-sensitive")
	}
	v, root := cardVault(t, `{"primaryNotesLocation":"root","flashcards":{"enabled":true}}`, map[string]string{
		"Plain.md":          plainText,
		"Flashcards/c.md":   cardPageText,
		"Flashcards/s/d.md": cardPageText,
	})
	got, err := v.FlashcardsDir()
	if err != nil {
		t.Fatal(err)
	}
	variant, err1 := os.Stat(filepath.Join(root, "Flashcards"))
	resolved, err2 := os.Stat(got)
	if err1 != nil || err2 != nil || !os.SameFile(variant, resolved) {
		t.Errorf("FlashcardsDir = %q, want the folder Flashcards", got)
	}
	count := 0
	for _, name := range names(t, root) {
		if strings.EqualFold(name, "flashcards") {
			count++
		}
	}
	if count != 1 {
		t.Errorf("the vault root holds %d card folders, want 1: %v", count, names(t, root))
	}
	paths := notePathsOf(t, v)
	if hasPathPrefix(paths, "flashcards/") {
		t.Errorf("ListNotes shows pages of the case variant: %v", paths)
	}
}

// A regular file, a symbolic link or a remapped system folder at the name of
// the card folder is refused. The error names the path.
func TestCardFolderRefusesFileLinkAndRemap(t *testing.T) {
	t.Run("regular file", func(t *testing.T) {
		v, root := cardVault(t, `{"flashcards":{"enabled":false}}`, map[string]string{"flashcards": "I am a file\n"})
		dir, err := v.FlashcardsDir()
		if err == nil {
			t.Fatalf("FlashcardsDir = %q, want an error", dir)
		}
		if !strings.Contains(err.Error(), filepath.Join(root, "flashcards")) && !strings.Contains(err.Error(), "flashcards") {
			t.Errorf("the error does not name the path: %v", err)
		}
	})
	t.Run("symbolic link", func(t *testing.T) {
		v, root := cardVault(t, `{"flashcards":{"enabled":false}}`, map[string]string{"elsewhere/c.md": cardPageText})
		if err := os.Symlink(filepath.Join(root, "elsewhere"), filepath.Join(root, "flashcards")); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
		dir, err := v.FlashcardsDir()
		if err == nil {
			t.Fatalf("FlashcardsDir = %q, want an error", dir)
		}
		if !strings.Contains(err.Error(), "flashcards") {
			t.Errorf("the error does not name the path: %v", err)
		}
	})
	t.Run("remapped system folder", func(t *testing.T) {
		v, _ := cardVault(t, `{"systemFolderPaths":{"archive":"Flashcards"},"flashcards":{"enabled":false}}`, map[string]string{"Flashcards/old.md": "# Old\n"})
		dir, err := v.FlashcardsDir()
		if err == nil {
			t.Fatalf("FlashcardsDir = %q, want an error", dir)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "flashcards") {
			t.Errorf("the error does not name the path: %v", err)
		}
	})
}

func cardListHas(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func cardReadFile(t *testing.T, abs string) string {
	t.Helper()
	b, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func cardMustExist(t *testing.T, abs string) {
	t.Helper()
	if _, err := os.Lstat(abs); err != nil {
		t.Errorf("%s is missing: %v", abs, err)
	}
}

func cardMustNotExist(t *testing.T, abs string) {
	t.Helper()
	if _, err := os.Lstat(abs); err == nil {
		t.Errorf("%s exists", abs)
	}
}
