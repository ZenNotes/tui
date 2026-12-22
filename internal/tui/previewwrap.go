package tui

import (
	"regexp"
	"strings"
	"unicode"

	xansi "github.com/charmbracelet/x/ansi"
)

// Glamour breaks a line only at a space, and Chinese and Japanese are written
// without any, so a paragraph came out as one row that ran past the pane (#76).
// A block that holds them is rendered unwrapped, and fitRows wraps it.

var (
	quoteBarRe = regexp.MustCompile(`^(?:\s*[▍│]\s?)*`)
	rowLeadRe  = regexp.MustCompile(`^(?:\s*[▍│]\s?)*\s*(?:[▌▎]\s|` + itemMarkerPattern + `\s+)?`)
)

// unspaced says whether r belongs to a script that breaks between any two
// characters. Korean is not one: it has spaces.
func unspaced(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) || r == 'ー'
}

// wrapsItself says whether a block's rows are ours to wrap. Glamour lays out a
// table to its width, so a block with one stays with Glamour.
func wrapsItself(b mdBlock, lines []string) bool {
	if b.kind == "fence" || b.kind == "table" {
		return false
	}
	found := false
	for _, line := range lines[b.start:b.end] {
		if strings.Contains(line, "|") && tableSepRe.MatchString(line) {
			return false
		}
		found = found || strings.ContainsFunc(line, unspaced)
	}
	return found
}

// Punctuation that may not start or end a row stays with the text it belongs to.
const (
	noRowStart = "、。，．：；！？）］｝」』】》〉〕〗”’…‥・ー々ぁぃぅぇぉっゃゅょゎァィゥェォッャュョヮヵヶ,.:;!?)]}%"
	noRowEnd   = "（［｛「『【《〈〔〖“‘([{#@"
)

// breaksBetween says whether a row may end after a with b on the next one.
func breaksBetween(a, b rune) bool {
	if a == ' ' {
		return true
	}
	if runeWidth(b) == 0 || strings.ContainsRune(noRowStart, b) || strings.ContainsRune(noRowEnd, a) {
		return false
	}
	wide := func(r rune) bool { return unspaced(r) || runeWidth(r) == 2 && unicode.IsPunct(r) }
	return wide(a) || wide(b)
}

// rowCut is how much of plain goes on a row of room cells: up to the last place
// it may break after its first lead cells, else up to the edge.
func rowCut(plain string, room, lead int) string {
	end, breakAt, prev := 0, 0, rune(-1)
	for i, r := range plain {
		if i > 0 && xansi.StringWidth(plain[:i]) > lead && breaksBetween(prev, r) {
			breakAt = i
		}
		if i > 0 && runeWidth(r) > 0 && r != ' ' && xansi.StringWidth(plain[:i])+runeWidth(r) > room {
			end = i
			break
		}
		prev = r
	}
	switch {
	case end == 0:
		return plain
	case breakAt > 0:
		return plain[:breakAt]
	}
	return plain[:end]
}

// fitRows wraps every row wider than the pane. The rest hangs under the text,
// inside a quote's bar.
func fitRows(rows []previewLine, width int) []previewLine {
	width = max(2, width)
	out := make([]previewLine, 0, len(rows))
	for _, pl := range rows {
		rest := pl.text
		plain := strings.TrimRight(xansi.Strip(rest), " ")
		if xansi.StringWidth(plain) <= width {
			out = append(out, pl)
			continue
		}
		bar := xansi.StringWidth(quoteBarRe.FindString(plain))
		lead := xansi.StringWidth(rowLeadRe.FindString(plain))
		hang := xansi.Truncate(rest, bar, "") + strings.Repeat(" ", lead-bar)
		hangWidth := lead
		if hangWidth > width/2 {
			hang, hangWidth = "", 0
		}
		// Both cuts keep the styling that was on at the cut, so each row draws alone.
		for i := 0; plain != ""; i++ {
			cut := rowCut(plain, width, lead)
			if i > 0 {
				cut = rowCut(plain, width-hangWidth, 0)
				pl.links = nil
			}
			pl.text = xansi.Truncate(rest, xansi.StringWidth(strings.TrimRight(cut, " ")), "")
			if i > 0 {
				pl.text = hang + pl.text
			}
			out = append(out, pl)
			next := strings.TrimLeft(plain[len(cut):], " ")
			rest = xansi.TruncateLeft(rest, xansi.StringWidth(plain[:len(plain)-len(next)]), "")
			plain = next
		}
	}
	return out
}
