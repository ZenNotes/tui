package vault

import (
	"regexp"
	"strings"
)

// RewriteTag renames `tag` to `next` in a note body, or removes it when `next`
// is empty: the inline `#tags` and the frontmatter `tags` field. Fenced and
// inline code and the other fields stay as they are, by the rules ExtractTags
// reads them with. Letter case is ignored. A rename takes the tags below it
// along (`old/sub` becomes `next/sub`); removing `old` leaves `old/sub`.
// The app's copy is @shared/tag-rename.
func RewriteTag(body, tag, next string) string {
	swap := func(found string) (string, bool) {
		if strings.EqualFold(found, tag) {
			return next, true
		}
		if next != "" && len(found) > len(tag) && found[len(tag)] == '/' && strings.EqualFold(found[:len(tag)], tag) {
			return next + found[len(tag):], true
		}
		return "", false
	}
	front := frontmatterRe.FindString(body)
	lines := strings.Split(body[len(front):], "\n")
	for i, fenced := range fencedLines(lines) {
		if !fenced {
			lines[i] = rewriteLineTags(lines[i], swap)
		}
	}
	return rewriteFrontmatterTags(front, swap) + strings.Join(lines, "\n")
}

func rewriteLineTags(line string, swap func(string) (string, bool)) string {
	var out strings.Builder
	last := 0
	prose := func(text string) {
		at := 0
		for _, m := range tagRe.FindAllStringSubmatchIndex(text, -1) {
			to, ok := swap(text[m[2]:m[3]])
			if !ok {
				continue
			}
			if to == "" {
				// The space before a removed tag goes with it.
				out.WriteString(strings.TrimRight(text[at:m[2]-1], " "))
			} else {
				out.WriteString(text[at:m[2]] + to)
			}
			at = m[3]
		}
		out.WriteString(text[at:])
	}
	for _, code := range inlineCodeRe.FindAllStringIndex(line, -1) {
		prose(line[last:code[0]])
		out.WriteString(line[code[0]:code[1]])
		last = code[1]
	}
	prose(line[last:])
	return out.String()
}

// gone stands for a removed entry until its separator is cleaned up.
const gone = "\x00"

var (
	tagKeyRe      = regexp.MustCompile(`^([A-Za-z0-9_][\w-]*)\s*:`)
	tagItemRe     = regexp.MustCompile(`^\s+-\s`)
	tagEntryRe    = regexp.MustCompile(`[^\s,\[\]]+`)
	quotedRe      = regexp.MustCompile(`(^|[\s,\[])("[^"]*"|'[^']*')`)
	goneAtEndRe   = regexp.MustCompile(`(?:[ \t]*,?[ \t]*\x00)+(["']|[ \t]*(?:\]|$))`)
	goneInsideRe  = regexp.MustCompile(`\x00[ \t]*,?[ \t]*`)
	onlyGoneChars = "\"' ,\t" + gone
)

// rewriteFrontmatterTags handles `tags: a, b`, `tags: [a, "#b"]` and a `- a`
// list. One pair of quotes may hold several tags (`tags: "a, b"`).
func rewriteFrontmatterTags(front string, swap func(string) (string, bool)) string {
	if front == "" {
		return front
	}
	inTags := false
	out := []string{}
	for _, line := range strings.Split(front, "\n") {
		head := ""
		key := tagKeyRe.FindStringSubmatch(line)
		if key != nil {
			inTags = strings.EqualFold(key[1], "tags")
			head = key[0]
		} else if item := tagItemRe.FindString(line); item != "" {
			head = item[:len(item)-1]
		}
		if !inTags || head == "" {
			out = append(out, line)
			continue
		}
		value := strings.TrimSuffix(line[len(head):], "\r")
		eol := line[len(head)+len(value):]
		next := tagEntryRe.ReplaceAllStringFunc(value, func(entry string) string {
			name := strings.TrimLeft(entry, `"'`)
			open := entry[:len(entry)-len(name)]
			bare := strings.TrimRight(name, `"'`)
			end := name[len(bare):]
			hash := ""
			if strings.HasPrefix(bare, "#") {
				hash, bare = "#", bare[1:]
			}
			to, ok := swap(bare)
			switch {
			case !ok:
				return entry
			case to == "":
				return open + gone + end
			}
			return open + hash + to + end
		})
		if next == value {
			out = append(out, line)
			continue
		}
		if strings.Contains(next, gone) {
			next = dropGone(next)
			// A list item with nothing left goes; an emptied `tags:` key stays.
			if key == nil && next == "" {
				continue
			}
		}
		out = append(out, head+next+eol)
	}
	return strings.Join(out, "\n")
}

// dropGone takes the removed entries out, each with one separator.
func dropGone(value string) string {
	// Quotes around nothing but removed entries go with them.
	value = quotedRe.ReplaceAllStringFunc(value, func(m string) string {
		at := strings.IndexAny(m, `"'`)
		if strings.Contains(m, gone) && strings.Trim(m[at:], onlyGoneChars) == "" {
			return m[:at] + gone
		}
		return m
	})
	// At the end of a list the separator to take is the one before.
	value = goneAtEndRe.ReplaceAllString(value, "$1")
	return goneInsideRe.ReplaceAllString(value, "")
}
