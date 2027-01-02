package database

import (
	"regexp"
	"strings"

	"github.com/ZenNotes/tui/internal/vault"
)

var (
	// A list typed into a cell: `["Sam", "Samwise"]`, or its quoted items alone.
	typedListRe = regexp.MustCompile(`^(?:\[(?:[^\[\n].*)?\]|["'].*)$`)
	// RE2 has no backreference, so each kind of quote has its own branch.
	quotedLinkRe = regexp.MustCompile(`"(\[\[[^\]\n]+\]\])"|'(\[\[[^\]\n]+\]\])'`)
	pageLinkRe   = regexp.MustCompile(`\[\[[^\]\n]+\]\]`)
	onlyLinksRe  = regexp.MustCompile(`^[\s,\[\]]*$`)
	linkListRe   = regexp.MustCompile(`^\[(\s*\[\[.*\]\]\s*)\]$`)
)

// pageProperty is a cell as its property on the record's page. Frontmatter wants
// quotes around a link and brackets around a list, so people type them in the
// cell as well, and quoting that text again gave `"\"[[Sam]]\""` and
// `"[\"Sam\", \"Samwise\"]"`: doubled quotes, and aliases no reader could use. A
// cell of links drops the quotes it was typed with, and a list typed into
// `aliases` or `tags` is written as that list. The cell itself keeps its text.
// Mirrors pageProperty in packages/shared-domain/src/database-records.ts.
// (ZenNotes/zennotes#1219)
func pageProperty(name, cell string) string {
	value := strings.TrimSpace(cell)
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "aliases", "alias", "tags":
		if typedListRe.MatchString(value) {
			return vault.YAMLInlineList(vault.YAMLListItems(value))
		}
	}
	links := quotedLinkRe.ReplaceAllString(value, "$1$2")
	if links != value && onlyLinksRe.MatchString(pageLinkRe.ReplaceAllString(links, "")) {
		return vault.YAMLValue(strings.TrimSpace(linkListRe.ReplaceAllString(links, "$1")))
	}
	return vault.YAMLValue(cell)
}
