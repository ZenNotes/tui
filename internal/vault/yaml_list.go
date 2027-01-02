package vault

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Lists in a note's frontmatter, and the aliases they hold. Mirrors
// yamlListItems, yamlScalarText and frontmatterAliases in
// packages/shared-domain/src/frontmatter.ts of ZenNotes/zennotes, held to them
// by database/testdata/aliases.cases.json.

var (
	yamlDoubleRe  = regexp.MustCompile(`^("(?:[^"\\]|\\.)*")[` + jsSpace + `]*(?:#.*)?$`)
	yamlSingleRe  = regexp.MustCompile(`^'((?:[^']|'')*)'[` + jsSpace + `]*(?:#.*)?$`)
	yamlCommentRe = regexp.MustCompile(`[` + jsSpace + `]+#.*$`)
	yamlQuotedRe  = regexp.MustCompile(`^(?:"(?:[^"\\]|\\.)*"|'(?:[^']|'')*')$`)
	yamlListEndRe = regexp.MustCompile(`^(?:[` + jsSpace + `]+#.*)?$`)
	aliasItemRe   = regexp.MustCompile(`^[` + jsSpace + `]*-[` + jsSpace + `]+(.*)$`)
	aliasFieldRe  = regexp.MustCompile(`^(?i:(alias(?:es)?))[` + jsSpace + `]*:(.*)$`)
	yamlFoldRe    = regexp.MustCompile(`[` + jsSpace + `]*\n[` + jsSpace + `]*`)
)

// JSSpace is what JavaScript's \s matches, for a character class.
const JSSpace = jsSpace

// TrimJS is JavaScript's trim().
func TrimJS(s string) string { return trimJS(s) }

func isJSSpace(r rune) bool {
	return r >= '\t' && r <= '\r' || r == '\ufeff' || unicode.Is(unicode.Z, r)
}

func trimJS(s string) string { return strings.TrimFunc(s, isJSSpace) }

// yamlScalarText is a YAML scalar's text. A double-quoted one is JSON-compatible
// the way YAMLValue writes it, a single-quoted one doubles its quotes, and only
// an unquoted one can carry a trailing `# comment`.
func yamlScalarText(raw string) string {
	trimmed := trimJS(raw)
	if m := yamlDoubleRe.FindStringSubmatch(trimmed); m != nil {
		var text string
		if json.Unmarshal([]byte(m[1]), &text) == nil {
			return trimJS(text)
		}
		return trimJS(m[1][1 : len(m[1])-1])
	}
	if m := yamlSingleRe.FindStringSubmatch(trimmed); m != nil {
		return trimJS(strings.ReplaceAll(m[1], "''", "'"))
	}
	text := yamlCommentRe.ReplaceAllString(trimmed, "")
	if n := len(text); n >= 2 && (text[0] == '"' || text[0] == '\'') && text[0] == text[n-1] {
		return text[1 : n-1]
	}
	return text
}

// scanList reads `[a, "b, c"]` or a bare `a, "b, c"` item by item. closed says whether an
// opening bracket was closed, with nothing but a comment behind it. In a note
// (comments) a ` # comment` runs to the end of its line, but brackets on one line
// keep it: closed behind it, it is part of a name.
func scanList(value string, comments bool) (items []string, closed bool) {
	text := trimJS(value)
	bracketed := strings.HasPrefix(text, "[")
	skipComments := comments && (!bracketed || strings.Contains(text, "\n"))
	items = []string{}
	item := []byte{}
	add := func() {
		text := yamlFoldRe.ReplaceAllString(trimJS(string(item)), " ")
		if yamlQuotedRe.MatchString(text) {
			text = yamlScalarText(text)
		}
		if text != "" {
			items = append(items, text)
		}
		item = item[:0]
	}
	// Every character that matters here is one byte, so the rest passes through.
	i := 0
	var quote byte
	closed = !bracketed
	if bracketed {
		i = 1
	}
scan:
	for ; i < len(text); i++ {
		ch := text[i]
		switch {
		case quote != 0:
			// An escaped quote stays with its item: `\"`, or `''` in single quotes.
			if i+1 < len(text) && (quote == '"' && ch == '\\' || quote == '\'' && ch == '\'' && text[i+1] == '\'') {
				item = append(item, ch)
				i++
				ch = text[i]
			} else if ch == quote {
				quote = 0
			}
		case (ch == '"' || ch == '\'') && trimJS(string(item)) == "":
			quote = ch
		case ch == ',':
			add()
			continue
		case bracketed && ch == ']' && yamlListEndRe.MatchString(text[i+1:]):
			closed = true
			break scan
		case skipComments && ch == '#' && endsInSpace(text[:i]):
			end := strings.IndexByte(text[i:], '\n')
			if end < 0 {
				break scan
			}
			i += end
			ch = '\n'
		}
		item = append(item, ch)
	}
	add()
	return items, closed
}

func endsInSpace(s string) bool {
	last, _ := utf8.DecodeLastRuneInString(s)
	return isJSSpace(last)
}

// YAMLListItems is the items of a list someone typed as text, `[a, b]` or a bare
// `a, b`. A comma inside a quoted item belongs to the item, and a ` #` is just text.
func YAMLListItems(value string) []string {
	items, _ := scanList(value, false)
	return items
}

// YAMLInlineList writes items as one `[a, b]` list, quoting the ones that hold
// what separates or ends a list.
func YAMLInlineList(items []string) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if strings.ContainsAny(item, ",[]{}") {
			parts = append(parts, jsonQuote(item))
		} else {
			parts = append(parts, YAMLValue(item))
		}
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// ExtractAliases is the note's other names, from `aliases` (or the older
// `alias`): a YAML list, indented or not, an inline list, or one value. An
// unquoted `Sam, Samwise` is two names, as in Obsidian; quotes keep a comma
// inside a name. A value that holds a whole list as text, which record pages were
// given when a database cell held `["Sam", "Samwise"]`, is read as that list.
// (ZenNotes/zennotes#1219)
func ExtractAliases(body string) []string {
	block, _, ok := Frontmatter(body)
	if !ok {
		return nil
	}
	found := map[string][]string{}
	listKey := ""
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if trimmed := trimJS(line); trimmed == "" || trimmed[0] == '#' {
			continue
		}
		if item := aliasItemRe.FindStringSubmatch(line); listKey != "" && item != nil {
			found[listKey] = append(found[listKey], yamlScalarText(item[1]))
			continue
		}
		listKey = ""
		field := aliasFieldRe.FindStringSubmatch(line)
		if field == nil {
			continue
		}
		key, value := strings.ToLower(field[1]), trimJS(field[2])
		switch {
		case value == "" || value[0] == '#':
			// Bare key: the list is on the lines that follow.
			listKey = key
			found[key] = nil
		case yamlDoubleRe.MatchString(value) || yamlSingleRe.MatchString(value):
			if text := yamlScalarText(value); isListAsText(text) {
				found[key] = YAMLListItems(text)
			} else {
				found[key] = []string{text}
			}
		default:
			found[key] = YAMLListItems(value)
		}
	}
	names, ok := found["aliases"]
	if !ok {
		names = found["alias"]
	}
	var out []string
	for _, name := range names {
		if name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// isListAsText is true for a whole list typed as one value: `[Sam, "The
// gardener"]`, or quoted items.
func isListAsText(text string) bool {
	if len(text) < 2 {
		return false
	}
	first, last := text[0], text[len(text)-1]
	return (first == '[' && last == ']' && text[1] != '[') || ((first == '"' || first == '\'') && first == last)
}
