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
	onlyLinksRe  = regexp.MustCompile(`^[,\[\]` + vault.JSSpace + `]*$`)
	linkListRe   = regexp.MustCompile(`^\[([` + vault.JSSpace + `]*\[\[.*\]\][` + vault.JSSpace + `]*)\]$`)
	// What YAML reads as a comment, and a list would lose.
	commentRe = regexp.MustCompile(`[` + vault.JSSpace + `]#`)
)

// pageProperty is a cell as its property on the record's page. Frontmatter wants
// quotes around a link and brackets around a list, so people type them in the
// cell as well, and quoting that text again gave `"\"[[Sam]]\""` and
// `"[\"Sam\", \"Samwise\"]"`: doubled quotes, and aliases no reader could use. A
// cell of links drops the quotes it was typed with, and a list typed into
// `aliases` or `tags` is written as that list. So are aliases typed
// `Sam, D'Artagnan`: quoted as one text they would read as one name. The cell
// itself keeps its text.
// Mirrors pageProperty in packages/shared-domain/src/database-records.ts.
// (ZenNotes/zennotes#1219)
func pageProperty(name, cell string) string {
	value := vault.TrimJS(cell)
	key := strings.ToLower(vault.TrimJS(name))
	isAlias := key == "aliases" || key == "alias"
	typedList := (isAlias || key == "tags") && typedListRe.MatchString(value)
	quotedNames := isAlias && strings.Contains(value, ",") && !commentRe.MatchString(value) && vault.YAMLValue(cell) != cell
	if typedList || quotedNames {
		return vault.YAMLInlineList(vault.YAMLListItems(value))
	}
	links := quotedLinkRe.ReplaceAllString(value, "$1$2")
	if links != value && onlyLinksRe.MatchString(pageLinkRe.ReplaceAllString(links, "")) {
		return vault.YAMLValue(vault.TrimJS(linkListRe.ReplaceAllString(links, "$1")))
	}
	return vault.YAMLValue(cell)
}
