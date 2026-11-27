package flashcards

import "strings"

// IsFieldKey reports whether a frontmatter key is a field of a card page.
// The keys flashcard, tags and folder are not fields. A key that starts
// with "flashcard-" is not a field. The key must be in lower case.
func IsFieldKey(key string) bool {
	if key == "" || key != strings.ToLower(key) {
		return false
	}
	switch key {
	case "flashcard", "tags", "folder":
		return false
	}
	return !strings.HasPrefix(key, "flashcard-")
}
