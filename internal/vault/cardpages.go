package vault

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CardFolderName is the top-level directory that holds card pages.
const CardFolderName = "flashcards"

// FlashcardsDir resolves the card folder to an absolute path. A directory
// with a case variant of the name is the card folder on a volume that does
// not tell the two names apart. A regular file, a symbolic link or a system
// folder that uses the name gives an error that names the path. The folder
// does not need to exist.
func (v *Vault) FlashcardsDir() (string, error) {
	want := filepath.Join(v.root, CardFolderName)
	if _, ok := SystemFolderForDirName(CardFolderName, v.Settings().SystemFolderPaths); ok {
		return "", fmt.Errorf("%s is the path of a system folder in systemFolderPaths", want)
	}
	entries, err := os.ReadDir(v.root)
	if err != nil {
		return "", err
	}
	name := ""
	for _, e := range entries {
		if e.Name() == CardFolderName {
			name = e.Name()
			break
		}
		if name == "" && strings.EqualFold(e.Name(), CardFolderName) && v.isSameAsCardFolder(e.Name()) {
			name = e.Name()
		}
	}
	if name == "" {
		return want, nil
	}
	abs := filepath.Join(v.root, name)
	info, err := os.Lstat(abs)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%s is a symbolic link", abs)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is a file, not a folder", abs)
	}
	return abs, nil
}

// isSameAsCardFolder reports whether a top-level name is the same directory
// as flashcards/ on disk.
func (v *Vault) isSameAsCardFolder(name string) bool {
	info, err := os.Lstat(filepath.Join(v.root, name))
	if err != nil {
		return false
	}
	canon, err := os.Lstat(filepath.Join(v.root, CardFolderName))
	if err != nil {
		return false
	}
	return os.SameFile(info, canon)
}

// isCardTopName reports whether a top-level name is the reserved card folder.
// The folder is reserved only while vault.json has a flashcards object, and
// never when a system folder uses the name.
func (v *Vault) isCardTopName(name string, paths map[string]string) bool {
	if !v.Settings().FlashcardsObject || !strings.EqualFold(name, CardFolderName) {
		return false
	}
	if _, system := SystemFolderForDirName(name, paths); system {
		return false
	}
	return name == CardFolderName || v.isSameAsCardFolder(name)
}
