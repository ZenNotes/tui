package vault

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

// Lists written on one line of a note's frontmatter. Mirrors yamlListItems and
// yamlScalarText in packages/shared-domain/src/frontmatter.ts of
// ZenNotes/zennotes, held to them by database/testdata/aliases.cases.json.

var (
	yamlDoubleRe      = regexp.MustCompile(`^("(?:[^"\\]|\\.)*")[` + jsSpace + `]*(?:#.*)?$`)
	yamlSingleRe      = regexp.MustCompile(`^'((?:[^']|'')*)'[` + jsSpace + `]*(?:#.*)?$`)
	yamlCommentRe     = regexp.MustCompile(`[` + jsSpace + `]+#.*$`)
	yamlListCommentRe = regexp.MustCompile(`^(\[.*\])[` + jsSpace + `]+#.*$`)
)

// JSSpace is what JavaScript's \s matches, for a character class.
const JSSpace = jsSpace

// TrimJS is JavaScript's trim().
func TrimJS(s string) string { return trimJS(s) }

func trimJS(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return r >= '\t' && r <= '\r' || r == '\ufeff' || unicode.Is(unicode.Z, r)
	})
}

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

// YAMLListItems is the comma-separated items of an inline list (or of a bare
// `a, b`), as text. A comma inside a quoted item belongs to the item.
func YAMLListItems(value string) []string {
	inner := yamlListCommentRe.ReplaceAllString(trimJS(value), "$1")
	if len(inner) >= 2 && inner[0] == '[' && inner[len(inner)-1] == ']' {
		inner = inner[1 : len(inner)-1]
	}
	items := []string{}
	add := func(raw string) {
		if text := yamlScalarText(raw); text != "" {
			items = append(items, text)
		}
	}
	// Every character that matters here is one byte, so the rest passes through.
	start := 0
	var quote byte
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		switch {
		case quote != 0:
			// An escaped quote, `\"` or `''`, does not end the text.
			if (ch == '\\' && quote == '"') || (ch == '\'' && quote == '\'' && i+1 < len(inner) && inner[i+1] == '\'') {
				i++
			} else if ch == quote {
				quote = 0
			}
		case (ch == '"' || ch == '\'') && trimJS(inner[start:i]) == "":
			quote = ch
		case ch == ',':
			add(inner[start:i])
			start = i + 1
		}
	}
	add(inner[start:])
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
