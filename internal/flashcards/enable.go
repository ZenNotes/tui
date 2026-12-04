package flashcards

import (
	"fmt"
	"os"

	"github.com/ZenNotes/tui/internal/vault"
)

// Inspection tells what is in the card folder before the feature turns on.
type Inspection struct {
	Folder     string // absolute path of the card folder
	PlainNotes int    // notes under the folder that are not card pages
}

// Inspect reads the card folder. It writes no file and it makes no folder.
// It gives the error of vault.FlashcardsDir when the folder is not usable.
// A plain note is a Markdown page with no flashcard key, at any depth.
func Inspect(v *vault.Vault) (Inspection, error) {
	dir, err := v.FlashcardsDir()
	if err != nil {
		return Inspection{}, err
	}
	info := Inspection{Folder: dir}
	paths, err := v.ListCardPages()
	if err != nil {
		return info, err
	}
	for _, rel := range paths {
		text, err := v.ReadCardPage(rel)
		if err != nil {
			continue // Scan reports a page that zn cannot read as a problem page.
		}
		if !ParsePage(rel, text).IsCard {
			info.PlainNotes++
		}
	}
	return info, nil
}

// Enable makes the card folder when it is absent, and then stores
// enabled: true. With plain notes in the folder and adopt false, it gives an
// error and it changes nothing. It never changes or deletes a file.
func Enable(v *vault.Vault, adopt bool) error {
	info, err := Inspect(v)
	if err != nil {
		return err
	}
	if info.PlainNotes > 0 && !adopt {
		return fmt.Errorf("%s has %d notes that are not card pages. Adopt the folder to turn flashcards on", info.Folder, info.PlainNotes)
	}
	if err := os.MkdirAll(info.Folder, 0o755); err != nil {
		return err
	}
	return setEnabled(v, true)
}

// Disable stores enabled: false. It deletes no file.
func Disable(v *vault.Vault) error {
	return setEnabled(v, false)
}

// setEnabled stores the enabled value and keeps the other keys.
func setEnabled(v *vault.Vault, on bool) error {
	return v.UpdateSettings(func(raw map[string]any) {
		obj, ok := raw["flashcards"].(map[string]any)
		if !ok {
			obj = map[string]any{}
		}
		obj["enabled"] = on
		raw["flashcards"] = obj
	})
}
