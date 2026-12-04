package vault

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// cardTypes are the values that the flashcard key can have.
var cardTypes = map[string]bool{"basic": true, "reversed": true, "cloze": true}

var flashcardKeyRe = regexp.MustCompile(`(?m)^flashcard:[^\r\n]*`)

// cardPagePath checks a vault-relative card page path. The path must be
// under the card folder, must name a Markdown file, and must not use a dot
// segment or "..". It gives the absolute path and the path from the card
// folder.
func (v *Vault) cardPagePath(rel string) (abs, sub string, err error) {
	dir, err := v.FlashcardsDir()
	if err != nil {
		return "", "", err
	}
	norm := strings.ReplaceAll(rel, "\\", "/")
	if norm == "" || strings.HasPrefix(norm, "/") || filepath.IsAbs(rel) {
		return "", "", fmt.Errorf("Not a card page path: %s", rel)
	}
	segs := strings.Split(norm, "/")
	if segs[0] != filepath.Base(dir) || len(segs) < 2 {
		return "", "", fmt.Errorf("Not in the card folder: %s", rel)
	}
	for _, s := range segs[1:] {
		if s == "" || strings.HasPrefix(s, ".") {
			return "", "", fmt.Errorf("Not a card page path: %s", rel)
		}
	}
	if !strings.EqualFold(filepath.Ext(norm), ".md") {
		return "", "", fmt.Errorf("Not a Markdown card page: %s", rel)
	}
	sub = strings.Join(segs[1:], "/")
	abs, err = SafeJoin(dir, sub)
	if err != nil {
		return "", "", err
	}
	return abs, sub, nil
}

// cardSubDir checks a sub-folder path under the card folder and gives its
// absolute path. An empty sub-folder is the card folder.
func (v *Vault) cardSubDir(subpath string) (string, error) {
	dir, err := v.FlashcardsDir()
	if err != nil {
		return "", err
	}
	clean := cleanSubpath(subpath)
	if clean == "" {
		return dir, nil
	}
	for _, s := range strings.Split(clean, "/") {
		if s == "" || strings.HasPrefix(s, ".") {
			return "", fmt.Errorf("Not a card folder path: %s", subpath)
		}
	}
	return SafeJoin(dir, clean)
}

// ListCardPages gives the Markdown files under the card folder at any depth.
// It skips dot folders. The paths are vault-relative with forward slashes.
func (v *Vault) ListCardPages() ([]string, error) {
	dir, err := v.FlashcardsDir()
	if err != nil {
		return nil, err
	}
	pages := []string{}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if p == dir && errors.Is(walkErr, os.ErrNotExist) {
				return filepath.SkipAll
			}
			return walkErr
		}
		if d.IsDir() {
			if p != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && strings.EqualFold(filepath.Ext(d.Name()), ".md") && !strings.HasPrefix(d.Name(), ".") {
			pages = append(pages, v.relPosix(p))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(pages)
	return pages, nil
}

// ReadCardPage gives the text of a card page.
func (v *Vault) ReadCardPage(rel string) (string, error) {
	abs, _, err := v.cardPagePath(rel)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// WriteCardPage replaces the text of a card page. It makes the page and its
// folders when they do not exist.
func (v *Vault) WriteCardPage(rel, text string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	abs, _, err := v.cardPagePath(rel)
	if err != nil {
		return err
	}
	return writeFileAtomic(abs, []byte(text), v.fileMode, v.dirMode)
}

// CreateCardPage makes a new card page in a sub-folder of the card folder.
// It picks a name that no page uses, and it gives the path of the new page.
func (v *Vault) CreateCardPage(subpath, title, text string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	dir, err := v.cardSubDir(subpath)
	if err != nil {
		return "", err
	}
	if title == "" {
		title = "Untitled"
	}
	if err := os.MkdirAll(dir, v.dirMode); err != nil {
		return "", err
	}
	name, err := uniqueTitle(dir, SanitizeTitle(title))
	if err != nil {
		return "", err
	}
	abs := filepath.Join(dir, name+".md")
	if err := writeFileAtomic(abs, []byte(text), v.fileMode, v.dirMode); err != nil {
		return "", err
	}
	return v.relPosix(abs), nil
}

// RenameCardPage renames a card page in its own folder. The state file does
// not change.
func (v *Vault) RenameCardPage(rel, title string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	abs, _, err := v.cardPagePath(rel)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(abs); err != nil {
		return "", err
	}
	base := SanitizeTitle(title)
	if base+".md" == filepath.Base(abs) {
		return v.relPosix(abs), nil
	}
	name, err := uniqueTitle(filepath.Dir(abs), base)
	if err != nil {
		return "", err
	}
	next := filepath.Join(filepath.Dir(abs), name+".md")
	if err := v.relocateWithMetadata(abs, next, false); err != nil {
		return "", err
	}
	return v.relPosix(next), nil
}

// TrashCardPage moves a card page to trash and keeps its sub-folder. The
// state file stays where it is.
func (v *Vault) TrashCardPage(rel string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	abs, sub, err := v.cardPagePath(rel)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(abs); err != nil {
		return "", err
	}
	subDir := ""
	if d := path.Dir(sub); d != "." {
		subDir = d
	}
	return v.moveCardPageTo(abs, FolderTrash, subDir)
}

// MoveCardPageToInbox moves a card page to the inbox as a note.
func (v *Vault) MoveCardPageToInbox(rel string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	abs, _, err := v.cardPagePath(rel)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(abs); err != nil {
		return "", err
	}
	return v.moveCardPageTo(abs, FolderInbox, "")
}

func (v *Vault) moveCardPageTo(abs string, target NoteFolder, subpath string) (string, error) {
	destDir, err := v.bucketDir(target, subpath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(destDir, v.dirMode); err != nil {
		return "", err
	}
	base := strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
	name, err := uniqueTitle(destDir, base)
	if err != nil {
		return "", err
	}
	destAbs := filepath.Join(destDir, name+".md")
	if err := v.relocateWithMetadata(abs, destAbs, false); err != nil {
		return "", err
	}
	v.invalidateLayout()
	return v.relPosix(destAbs), nil
}

// MoveNoteToCardFolder moves a note to the top of the card folder and sets
// its flashcard type. Other lines of the note do not change.
func (v *Vault) MoveNoteToCardFolder(rel, cardType string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !cardTypes[cardType] {
		return "", fmt.Errorf("The card type is not known: %s", cardType)
	}
	abs, _, err := v.notePath(rel)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(abs), ".md") {
		return "", fmt.Errorf("Not a Markdown note: %s", rel)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	dir, err := v.FlashcardsDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, v.dirMode); err != nil {
		return "", err
	}
	base := strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
	name, err := uniqueTitle(dir, base)
	if err != nil {
		return "", err
	}
	destAbs := filepath.Join(dir, name+".md")
	if err := v.relocateWithMetadata(abs, destAbs, false); err != nil {
		return "", err
	}
	v.invalidateLayout()
	_ = v.moveNoteComments(v.relPosix(abs), v.relPosix(destAbs))
	_ = v.moveAgentEdit(v.relPosix(abs), v.relPosix(destAbs))
	text := setFlashcardType(string(data), cardType)
	if err := writeFileAtomic(destAbs, []byte(text), v.fileMode, v.dirMode); err != nil {
		return "", err
	}
	return v.relPosix(destAbs), nil
}

// setFlashcardType gives the page the flashcard key. An existing flashcard
// line gets the new value. Otherwise the function inserts one line.
func setFlashcardType(text, cardType string) string {
	if m := frontmatterRe.FindStringSubmatchIndex(text); m != nil && m[2] >= 0 {
		block := text[m[2]:m[3]]
		if loc := flashcardKeyRe.FindStringIndex(block); loc != nil {
			return text[:m[2]+loc[0]] + "flashcard: " + cardType + text[m[2]+loc[1]:]
		}
	}
	return InsertFrontmatterLine(text, "flashcard: "+cardType)
}

// InsertFrontmatterLine adds one line at the end of the frontmatter. A page
// with no frontmatter gets a new block at the top. The function keeps the
// line ends of the page and changes no other byte.
func InsertFrontmatterLine(text, line string) string {
	eol := "\n"
	if i := strings.Index(text, "\n"); i > 0 && text[i-1] == '\r' {
		eol = "\r\n"
	}
	m := frontmatterRe.FindStringSubmatchIndex(text)
	if m == nil {
		return "---" + eol + line + eol + "---" + eol + text
	}
	if m[2] < 0 {
		at := 3 + len(eol)
		return text[:at] + line + eol + text[at:]
	}
	return text[:m[3]] + eol + line + text[m[3]:]
}
