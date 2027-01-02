// Package search is the note-search scoring the app's search palette uses:
// exact and prefix matches first, then word starts, then substrings, then a
// fuzzy subsequence for short queries; `#tag` tokens narrow the set.
package search

import (
	"sort"
	"strings"

	"github.com/ZenNotes/tui/internal/vault"
)

// Entry is a note prepared for scoring.
type Entry struct {
	Note         vault.NoteMeta
	titleLower   string
	pathLower    string
	excerptLower string
	tags         string
	tagsLower    []string
	aliases      []aliasText
}

// aliasText is an alias a link can show, ready to match.
type aliasText struct {
	text, lower string
}

// linkAliases prepares a note's aliases. One that a link cannot hold is left
// out, and so are repeats and the title itself.
func linkAliases(n vault.NoteMeta) []aliasText {
	if len(n.Aliases) == 0 {
		return nil
	}
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(n.Title)): true}
	out := []aliasText{}
	for _, alias := range n.Aliases {
		alias = strings.TrimSpace(alias)
		key := strings.ToLower(alias)
		if alias == "" || seen[key] || strings.ContainsAny(alias, "[]|\r\n") {
			continue
		}
		seen[key] = true
		out = append(out, aliasText{alias, Fold(alias)})
	}
	return out
}

// Index prepares notes for repeated searches.
func Index(notes []vault.NoteMeta) []Entry {
	out := make([]Entry, 0, len(notes))
	for _, n := range notes {
		tagsLower := make([]string, len(n.Tags))
		for i, t := range n.Tags {
			tagsLower[i] = Fold(t)
		}
		out = append(out, Entry{
			Note:         n,
			titleLower:   Fold(n.Title),
			pathLower:    Fold(n.Path),
			excerptLower: Fold(n.Excerpt),
			tags:         strings.Join(tagsLower, " "),
			tagsLower:    tagsLower,
			aliases:      linkAliases(n),
		})
	}
	return out
}

// exactFirstMinQueryChars: at four characters and above, a real substring
// match is strong enough to suppress incidental subsequences.
const exactFirstMinQueryChars = 4

func parseQuery(query string) (freeText string, tagTokens []string) {
	text := []string{}
	for _, token := range strings.Fields(query) {
		if strings.HasPrefix(token, "#") && len(token) > 1 {
			tagTokens = append(tagTokens, Fold(token[1:]))
		} else {
			text = append(text, token)
		}
	}
	return strings.TrimSpace(strings.Join(text, " ")), tagTokens
}

func (e Entry) matchesTags(tokens []string) bool {
	for _, tag := range tokens {
		found := false
		for _, t := range e.tagsLower {
			if t == tag {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func isWordBoundary(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', ':', '_', '-', '/':
		return true
	}
	return false
}

// How well a query fits a text, before the text's length counts.
const (
	fitExact     = 1000
	fitPrefix    = 900
	fitWord      = 700
	fitSubstring = 500
)

func fit(query, text string) float64 {
	if text == query {
		return fitExact
	}
	if strings.HasPrefix(text, query) {
		return fitPrefix
	}
	index := strings.Index(text, query)
	if index == -1 {
		return 0
	}
	for index != -1 {
		if index == 0 || isWordBoundary(text[index-1]) {
			return fitWord
		}
		next := strings.Index(text[index+1:], query)
		if next == -1 {
			break
		}
		index = index + 1 + next
	}
	return fitSubstring
}

func scoreExact(query, text string) float64 {
	if query == "" {
		return 1
	}
	if text == "" {
		return 0
	}
	kind := fit(query, text)
	if kind == 0 || kind == fitExact {
		return kind
	}
	return kind - float64(len(text))*0.5
}

func scoreMatch(query, text string, allowFuzzy bool) float64 {
	exact := scoreExact(query, text)
	if exact > 0 || !allowFuzzy || len(query) > len(text) {
		return exact
	}
	i, gaps, prev := 0, 0, -1
	qr, tr := []rune(query), []rune(text)
	for j := 0; j < len(tr) && i < len(qr); j++ {
		if tr[j] == qr[i] {
			if prev == -1 {
				gaps += j
			} else {
				gaps += j - prev - 1
			}
			prev = j
			i++
		}
	}
	if i == len(qr) {
		return max(1, 200-float64(gaps)*3-float64(len(tr))*0.2)
	}
	return 0
}

func (e Entry) score(query string, allowFuzzy bool) float64 {
	return max(
		scoreMatch(query, e.titleLower, allowFuzzy)*0.7,
		scoreMatch(query, e.pathLower, allowFuzzy)*0.25,
		scoreMatch(query, e.excerptLower, allowFuzzy)*0.2,
		scoreMatch(query, e.tags, allowFuzzy)*0.1,
	)
}

// scoreAlias places an alias a step behind the same kind of title match (see
// score), so an exact one comes before every partial match and after a note
// that really has the name. Its length never counts: a short alias and a long
// one are equally good names. A title is a file name, so its own length costs
// it 90 at most. (ZenNotes/zennotes#1219)
func scoreAlias(query, alias string, allowFuzzy bool) float64 {
	if alias == "" {
		return 0
	}
	switch fit(query, alias) {
	case fitExact:
		return 690
	case fitPrefix:
		return 500
	case fitWord:
		return 360
	case fitSubstring:
		return 255
	}
	return scoreMatch(query, alias, allowFuzzy) * 0.65
}

type scored struct {
	entry Entry
	alias string
	score float64
}

// Link is a note as a link picker offers it: by its title, or by an alias.
type Link struct {
	Note vault.NoteMeta
	// Target is what reaches the note: its title, or its path where the caller
	// knows that another note has the title too (vault.LinkTarget).
	Target string
	// Alias is the name it was found by, "" for the title.
	Alias string
}

// Text is what a link to the note holds between its brackets: the target, and
// the alias as the text to show.
func (l Link) Text() string {
	if l.Alias == "" {
		return l.Target
	}
	return l.Target + "|" + l.Alias
}

// HidesTemplates reports whether a Search notes query leaves the template
// folder's notes out (ZenNotes/zennotes#1024). They are placeholders nobody
// is searching for, so they stay out until the query's free text starts with
// the folder's path and a slash (`Templates/meet`), case-insensitively, which
// is how a template is found to be edited. Mirrors queryNamesTemplateFolder
// in the desktop's note-search.ts.
func HidesTemplates(query, templateFolder string) bool {
	if templateFolder == "" {
		return false
	}
	freeText, _ := parseQuery(query)
	return !strings.HasPrefix(strings.ToLower(freeText), strings.ToLower(templateFolder)+"/")
}

// Notes runs a query over the index. With no free text the live notes come
// back in their given order, tag filters applied; quick notes first and most
// recent first when quickFirst is set. A templateFolder's notes are left out
// unless the query names the folder (HidesTemplates); "" leaves every note in.
func Notes(index []Entry, query string, limit int, quickFirst bool, templateFolder string) []vault.NoteMeta {
	out := []vault.NoteMeta{}
	for _, l := range find(index, query, limit, quickFirst, templateFolder, false) {
		out = append(out, l.Note)
	}
	return out
}

// Links is Notes for a link picker: every alias that matches is an entry of its
// own, beside the title's.
func Links(index []Entry, query string, limit int) []Link {
	return find(index, query, limit, false, "", true)
}

func find(index []Entry, query string, limit int, quickFirst bool, templateFolder string, aliases bool) []Link {
	freeText, tagTokens := parseQuery(query)
	if limit <= 0 {
		return nil
	}
	hidden := ""
	if HidesTemplates(query, templateFolder) {
		hidden = templateFolder
	}
	if freeText == "" {
		live := []Entry{}
		for _, e := range index {
			if e.Note.Folder != vault.FolderTrash && e.matchesTags(tagTokens) && !vault.IsPathInTemplateFolder(e.Note.Path, hidden) {
				live = append(live, e)
			}
		}
		if quickFirst {
			sort.SliceStable(live, func(i, j int) bool {
				a, b := live[i].Note, live[j].Note
				if (a.Folder == vault.FolderQuick) != (b.Folder == vault.FolderQuick) {
					return a.Folder == vault.FolderQuick
				}
				return a.UpdatedAt > b.UpdatedAt
			})
		}
		out := []Link{}
		for i, e := range live {
			if i >= limit {
				break
			}
			out = append(out, Link{Note: e.Note, Target: e.Note.Title})
		}
		return out
	}
	prepared := Fold(freeText)
	collect := func(allowFuzzy bool) []scored {
		matches := []scored{}
		for _, e := range index {
			if e.Note.Folder == vault.FolderTrash || !e.matchesTags(tagTokens) || vault.IsPathInTemplateFolder(e.Note.Path, hidden) {
				continue
			}
			if s := e.score(prepared, allowFuzzy); s > 0 {
				matches = append(matches, scored{e, "", s})
			}
			if !aliases {
				continue
			}
			for _, alias := range e.aliases {
				if s := scoreAlias(prepared, alias.lower, allowFuzzy); s > 0 {
					matches = append(matches, scored{e, alias.text, s})
				}
			}
		}
		sort.SliceStable(matches, func(i, j int) bool {
			if matches[i].score != matches[j].score {
				return matches[i].score > matches[j].score
			}
			return matches[i].entry.Note.UpdatedAt > matches[j].entry.Note.UpdatedAt
		})
		return matches
	}
	var matches []scored
	if len([]rune(prepared)) >= exactFirstMinQueryChars {
		matches = collect(false)
	}
	if len(matches) == 0 {
		matches = collect(true)
	}
	out := []Link{}
	for i, m := range matches {
		if i >= limit {
			break
		}
		out = append(out, Link{Note: m.entry.Note, Target: m.entry.Note.Title, Alias: m.alias})
	}
	return out
}

// Fuzzy is a general-purpose scorer for palettes over arbitrary labels:
// exact, prefix, word-start, substring, then subsequence. 0 means no match.
func Fuzzy(query, label string) float64 {
	q := Fold(strings.TrimSpace(query))
	if q == "" {
		return 1
	}
	return scoreMatch(q, Fold(label), true)
}
