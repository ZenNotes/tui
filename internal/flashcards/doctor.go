package flashcards

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ZenNotes/tui/internal/vault"
)

// DoctorProblem is one flashcard finding that `zn doctor` prints.
type DoctorProblem struct {
	Name    string   // the name of the check
	Message string   // the text that names the key, the file or the page
	Hint    []string // what to do, one line each
	// Warning is true for a finding that does not break the feature. The
	// doctor shows a warning as a check that is OK.
	Warning bool
}

// DoctorProblems lists the flashcard problems of a vault. The caller uses it
// only when vault.json has a flashcards object. It only reads: it never
// writes, moves or removes a file, and it does not call Scan, because Scan
// can write missingSince and prune old state.
func DoctorProblems(v *vault.Vault) []DoctorProblem {
	var out []DoctorProblem

	_, settingsProblems := ParseSettings(v.Settings().Raw)
	for _, p := range settingsProblems {
		out = append(out, DoctorProblem{
			Name:    "flashcard settings",
			Message: p.String(),
			Hint:    []string{"Correct the key in .zennotes/vault.json. Until then zn uses the default value."},
		})
	}

	out = append(out, stateProblems(v)...)
	out = append(out, inboxProblems(v)...)
	out = append(out, pageProblems(v)...)
	return out
}

// stateProblems checks the files in .zennotes/flashcards/.
func stateProblems(v *vault.Vault) []DoctorProblem {
	dir := filepath.Join(v.Root(), vault.InternalVaultDir, "flashcards")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return []DoctorProblem{{Name: "flashcard state", Message: fmt.Sprintf("Cannot read %s: %v", dir, err)}}
	}
	var out []DoctorProblem
	for _, e := range entries {
		name := e.Name()
		rel := vault.InternalVaultDir + "/flashcards/" + name
		id := strings.TrimSuffix(name, ".json")
		if e.IsDir() || !strings.HasSuffix(name, ".json") || !pageIDRe.MatchString(id) {
			out = append(out, DoctorProblem{
				Name:    "flashcard files",
				Message: fmt.Sprintf("%s is not a state file of zn. zn does not use it.", rel),
				Hint:    []string{"Remove the file if you do not need it. Doctor does not change it."},
			})
			continue
		}
		raw, err := v.ReadFlashcardState(id)
		if err != nil {
			out = append(out, DoctorProblem{Name: "flashcard state", Message: fmt.Sprintf("Cannot read %s: %v", rel, err)})
			continue
		}
		if _, err := decodeState(raw); err != nil {
			message := fmt.Sprintf("%s is not usable: %v", rel, err)
			hint := []string{"Doctor does not change the file."}
			if errors.Is(err, ErrUnknownVersion) {
				hint = []string{"A newer version of zn can have written the file. Update zn. Doctor does not change the file."}
			}
			out = append(out, DoctorProblem{Name: "flashcard state", Message: message, Hint: hint})
		}
	}
	return out
}

// inboxProblems finds a folder inbox/flashcards. The card folder is the
// top-level flashcards folder, so a page in that inbox folder is a plain note.
func inboxProblems(v *vault.Vault) []DoctorProblem {
	entries, err := os.ReadDir(filepath.Join(v.Root(), "inbox"))
	if err != nil {
		return nil
	}
	var out []DoctorProblem
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), vault.CardFolderName) {
			out = append(out, DoctorProblem{
				Name:    "flashcard folders",
				Message: fmt.Sprintf("The folder inbox/%s is a plain folder of notes. It is not the card folder.", e.Name()),
				Hint:    []string{"Move card pages to the top-level " + vault.CardFolderName + " folder. Rename the inbox folder if it holds notes."},
			})
		}
	}
	return out
}

// pageProblems reads each card page and reports a page that zn cannot use,
// and a card page that has the frontmatter key folder.
func pageProblems(v *vault.Vault) []DoctorProblem {
	paths, err := v.ListCardPages()
	if err != nil {
		return []DoctorProblem{{Name: "flashcard folders", Message: err.Error()}}
	}
	sort.Strings(paths)
	var out []DoctorProblem
	for _, rel := range paths {
		text, err := v.ReadCardPage(rel)
		if err != nil {
			out = append(out, DoctorProblem{Name: "flashcard pages", Message: fmt.Sprintf("%s: %v", rel, err)})
			continue
		}
		pg := ParsePage(rel, text)
		if !pg.IsCard {
			continue
		}
		if pg.Problem != "" {
			out = append(out, DoctorProblem{
				Name:    "flashcard pages",
				Message: fmt.Sprintf("%s: %s. zn skips this page.", rel, pg.Problem),
				Hint:    []string{"Correct the page."},
			})
		}
		if block, _, has := vault.Frontmatter(text); has {
			if _, ok := vault.ParseFrontmatterFields(block)["folder"]; ok {
				out = append(out, DoctorProblem{
					Name:    "flashcard folder key",
					Message: fmt.Sprintf("%s has the frontmatter key folder. The key does not move a card page.", rel),
					Hint:    []string{"Remove the key, or use another key name for the value."},
					Warning: true,
				})
			}
		}
	}
	return out
}
