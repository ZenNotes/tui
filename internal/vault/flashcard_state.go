package vault

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
)

// flashcardStateDirName is the folder of the state files. It is under the
// internal folder of the vault.
const flashcardStateDirName = "flashcards"

const flashcardStateSuffix = ".json"

// stateReadHook is a seam for tests. It is nil in normal use. A test sets it
// to count the reads under the state folder.
var stateReadHook atomic.Pointer[func(path string)]

// SetFlashcardStateReadHook sets a function that runs before each read of the
// state folder or of a state file. It gives a function that removes the hook.
// Tests use it to show that zn reads no state when the feature is off.
func SetFlashcardStateReadHook(fn func(path string)) (restore func()) {
	prev := stateReadHook.Swap(&fn)
	return func() { stateReadHook.Store(prev) }
}

func noteFlashcardStateRead(path string) {
	if fn := stateReadHook.Load(); fn != nil && *fn != nil {
		(*fn)(path)
	}
}

var flashcardStateIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// flashcardStatePath checks a state id and gives the path of its file. An id
// that is not safe cannot name a file.
func (v *Vault) flashcardStatePath(id string) (string, error) {
	if !flashcardStateIDRe.MatchString(id) {
		return "", fmt.Errorf("Not a safe flashcard state id: %q", id)
	}
	return filepath.Join(v.root, InternalVaultDir, flashcardStateDirName, id+flashcardStateSuffix), nil
}

// ReadFlashcardState gives the bytes of a state file. It gives an error that
// matches os.ErrNotExist when the file is absent.
func (v *Vault) ReadFlashcardState(id string) ([]byte, error) {
	abs, err := v.flashcardStatePath(id)
	if err != nil {
		return nil, err
	}
	noteFlashcardStateRead(abs)
	return os.ReadFile(abs)
}

// WriteFlashcardState replaces a state file in one atomic step.
func (v *Vault) WriteFlashcardState(id string, data []byte) error {
	abs, err := v.flashcardStatePath(id)
	if err != nil {
		return err
	}
	return writeFileAtomic(abs, data, v.fileMode, v.dirMode)
}

// ListFlashcardStates gives the ids of the state files. The ids have no
// extension. A folder that does not exist gives an empty list.
func (v *Vault) ListFlashcardStates() ([]string, error) {
	dir := filepath.Join(v.root, InternalVaultDir, flashcardStateDirName)
	noteFlashcardStateRead(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	ids := []string{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), flashcardStateSuffix) {
			continue
		}
		id := strings.TrimSuffix(e.Name(), flashcardStateSuffix)
		if flashcardStateIDRe.MatchString(id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// RemoveFlashcardState deletes a state file. A file that is absent is not an
// error.
func (v *Vault) RemoveFlashcardState(id string) error {
	abs, err := v.flashcardStatePath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
