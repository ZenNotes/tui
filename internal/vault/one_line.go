package vault

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// --- one line a day (mirrors shared-domain/one-line.ts) ---
//
// A journal of single lines, kept in one Markdown note per year
// (`One line a day/2026.md`), one bullet per day:
//
//	- 2026-12-21 (21:14 @ Lisbon) Shipped two fixes, then a long walk.
//
// The time is when the line was first written, and is there only for a line
// written on its own day. The place is whatever the writer calls where they
// were. Everything in the note that is not one of these bullets is left
// exactly as it is. testdata/one-line.json is the contract all the apps run:
// change the rules in every one of them together.

// OneLineDefaultFolder holds the year notes, inside the main notes area, until
// the user names it something else. The folder's name is the journal's name.
const OneLineDefaultFolder = "One line a day"

const (
	oneLinePlaceMax = 60 // both counted in code points
	oneLineNameMax  = 64
)

// jsSpace is what JavaScript's \s matches, which is wider than Go's; the last
// group spells out what its dot leaves out.
const jsSpace = `[\t\n\v\f\r\p{Z}\x{feff}]`

var (
	oneLineEntry = regexp.MustCompile(`^` + jsSpace + `*[-*+] (\d{4}-\d{2}-\d{2})` +
		`(?:[ \t]+\((?:((?:[01]\d|2[0-3]):[0-5]\d)(?: @ ([^()]+))?|@ ([^()]+))\))?` +
		`(?:[ \t]+([^\n\r\x{2028}\x{2029}]*))?$`)
	oneLineSpaces    = regexp.MustCompile(jsSpace + `+`)
	oneLineBrackets  = regexp.MustCompile(`[()\t\n\v\f\r\p{Z}\x{feff}]+`)
	oneLineNameChars = regexp.MustCompile(`[\x00-\x1f\x7f<>:"/\\|?*]+`)
	oneLineBreaks    = regexp.MustCompile(`\r?\n`)
	oneLineFile      = regexp.MustCompile(`(?i)^(\d{4})\.md$`)
)

// OneLineStamp is when (`HH:MM`) and where a line was written, as far as it
// says; "" is not said.
type OneLineStamp struct {
	Time, Place string
}

// OneLineDay parses a `YYYY-MM-DD` as local midnight; ok is false for a day
// that does not exist.
func OneLineDay(iso string) (day time.Time, ok bool) {
	if len(iso) != len("2006-01-02") {
		return time.Time{}, false
	}
	day, err := time.ParseInLocation("2006-01-02", iso, time.Local)
	return day, err == nil && day.Year() >= 100
}

// OneLineYearOfFile is the year a note file name stands for (`2026.md`).
func OneLineYearOfFile(name string) (int, bool) {
	m := oneLineFile.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	return oneLineYear(m[1]), true
}

func oneLineYear(iso string) int {
	year, _ := strconv.Atoi(iso[:4])
	return year
}

// NormalizeOneLine is an entry as it can be stored: one line, whatever was
// typed or pasted.
func NormalizeOneLine(text string) string {
	return strings.Trim(oneLineSpaces.ReplaceAllString(text, " "), " ")
}

// NormalizeOneLinePlace is a place as it can be stored: short, on one line and
// free of the brackets that close it. "" when there is nothing left.
func NormalizeOneLinePlace(place string) string {
	cleaned := strings.Trim(oneLineBrackets.ReplaceAllString(place, " "), " ")
	return strings.Trim(firstRunes(cleaned, oneLinePlaceMax), " ")
}

// NormalizeOneLineName is a name the journal's folder can have on every
// system, or "" when nothing usable was typed.
func NormalizeOneLineName(name string) string {
	cleaned := oneLineNameChars.ReplaceAllString(name, " ")
	cleaned = strings.TrimLeft(oneLineSpaces.ReplaceAllString(cleaned, " "), ". ")
	return strings.TrimRight(firstRunes(cleaned, oneLineNameMax), ". ")
}

func firstRunes(s string, n int) string {
	if runes := []rune(s); len(runes) > n {
		return string(runes[:n])
	}
	return s
}

// normalizeOneLineFolder reads `oneLine.folder`: a path inside the main notes
// area, so it holds wherever that area is. "" stands for the default folder,
// which vault.json never spells out, and for a value that cannot be a place
// for notes.
func normalizeOneLineFolder(folder string) string {
	parts := []string{}
	for _, seg := range strings.Split(folder, "/") {
		part := strings.TrimFunc(seg, isJSWhitespace)
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, ".") || strings.Contains(part, `\`) {
			return ""
		}
		parts = append(parts, part)
	}
	cleaned := strings.Join(parts, "/")
	if cleaned == OneLineDefaultFolder {
		return ""
	}
	return cleaned
}

func oneLineFolderOf(raw map[string]any) string {
	return normalizeOneLineFolder(stringOf(mapOf(raw["oneLine"])["folder"]))
}

// OneLinePath is the journal's folder inside the main notes area.
func (s VaultSettings) OneLinePath() string {
	if s.OneLineFolder == "" {
		return OneLineDefaultFolder
	}
	return s.OneLineFolder
}

// OneLineName is what the journal is called: its folder's own name.
func (s VaultSettings) OneLineName() string {
	path := s.OneLinePath()
	return path[strings.LastIndex(path, "/")+1:]
}

// SetOneLineFolder stores the journal's folder in a raw vault.json. The default
// is stored as no folder at all; anything else under `oneLine` stays.
func SetOneLineFolder(raw map[string]any, folder string) {
	section, _ := raw["oneLine"].(map[string]any)
	folder = normalizeOneLineFolder(folder)
	if folder != "" {
		if section == nil {
			section = map[string]any{}
			raw["oneLine"] = section
		}
		section["folder"] = folder
		return
	}
	delete(section, "folder")
	if len(section) == 0 {
		delete(raw, "oneLine")
	}
}

// rewriteOneLineForRename is the setting after a folder is renamed or moved in
// the main notes area: the journal follows its folder, the default one
// included. A folder renamed in another area is not followed.
func rewriteOneLineForRename(setting string, area NoteFolder, oldSub, newSub string) string {
	folder := VaultSettings{OneLineFolder: setting}.OneLinePath()
	if area != FolderInbox || oldSub == "" || newSub == "" {
		return setting
	}
	if folder != oldSub && !strings.HasPrefix(folder, oldSub+"/") {
		return setting
	}
	return normalizeOneLineFolder(newSub + folder[len(oldSub):])
}

type oneLineFound struct {
	OneLineStamp
	iso, text string
}

func oneLineEntryOf(line string, year int) (oneLineFound, bool) {
	m := oneLineEntry.FindStringSubmatch(line)
	if m == nil || oneLineYear(m[1]) != year {
		return oneLineFound{}, false
	}
	if _, ok := OneLineDay(m[1]); !ok {
		return oneLineFound{}, false
	}
	// Only one of the two groups can have matched.
	stamp := OneLineStamp{Time: m[2], Place: NormalizeOneLinePlace(m[3] + m[4])}
	return oneLineFound{OneLineStamp: stamp, iso: m[1], text: NormalizeOneLine(m[5])}, true
}

// ParseOneLines reads the days written in a year note, and when and where for
// the days that say. A day that appears twice (two devices, each offline, each
// adding its own bullet) reads as both lines together, so neither goes unseen
// and the next edit keeps both.
func ParseOneLines(body string, year int) (days map[string]string, stamps map[string]OneLineStamp) {
	days, stamps = map[string]string{}, map[string]OneLineStamp{}
	for _, line := range oneLineBreaks.Split(body, -1) {
		entry, ok := oneLineEntryOf(line, year)
		if !ok || entry.text == "" {
			continue
		}
		if before := days[entry.iso]; before != "" {
			days[entry.iso] = before + " " + entry.text
		} else {
			days[entry.iso] = entry.text
		}
		if stamp := firstStamp(stamps[entry.iso], entry.OneLineStamp); stamp != (OneLineStamp{}) {
			stamps[entry.iso] = stamp
		}
	}
	return days, stamps
}

func firstStamp(a, b OneLineStamp) OneLineStamp {
	if a.Time == "" {
		a.Time = b.Time
	}
	if a.Place == "" {
		a.Place = b.Place
	}
	return a
}

// SetOneLine writes one day into a year note, in date order. Empty text takes
// the day out. clock goes on a new line only: changing a line later keeps the
// time it was written, and does not make one up for a line that never had one.
// place replaces the line's place, or leaves it alone when it is nil.
func SetOneLine(body, iso, text, clock string, place *string) string {
	year := oneLineYear(iso)
	eol := "\n"
	if strings.Contains(body, "\r\n") {
		eol = "\r\n"
	}
	lines := oneLineBreaks.Split(body, -1)
	entry := NormalizeOneLine(text)
	own := map[int]bool{}
	first, before, after := -1, -1, -1
	stamp := OneLineStamp{}
	for i, line := range lines {
		found, ok := oneLineEntryOf(line, year)
		switch {
		case !ok:
		case found.iso == iso:
			if first < 0 {
				first = i
			}
			own[i] = true
			stamp = firstStamp(stamp, found.OneLineStamp)
		case found.iso < iso:
			before = i
		case after < 0:
			after = i
		}
	}
	if first < 0 {
		stamp.Time = clock
	}
	if place != nil {
		stamp.Place = NormalizeOneLinePlace(*place)
	}
	written := ""
	if entry != "" {
		written = "- " + iso + " " + stamp.prefix() + entry
	}
	if first >= 0 {
		next := make([]string, 0, len(lines))
		for i, line := range lines {
			if !own[i] {
				next = append(next, line)
			} else if i == first && written != "" {
				next = append(next, written)
			}
		}
		return strings.Join(next, eol)
	}
	if written == "" {
		return body
	}
	insertAt := func(i int) { lines = append(lines[:i], append([]string{written}, lines[i:]...)...) }
	switch {
	case before >= 0:
		insertAt(before + 1)
	case after >= 0:
		insertAt(after)
	default:
		for len(lines) > 0 && strings.TrimFunc(lines[len(lines)-1], isJSWhitespace) == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, written, "")
	}
	return strings.Join(lines, eol)
}

func (s OneLineStamp) prefix() string {
	switch {
	case s.Time != "" && s.Place != "":
		return fmt.Sprintf("(%s @ %s) ", s.Time, s.Place)
	case s.Time != "":
		return "(" + s.Time + ") "
	case s.Place != "":
		return "(@ " + s.Place + ") "
	}
	return ""
}

// MergeOneLine is what to store when the note may have moved on since it was
// read. previous is the line the writer was looking at; if the note holds a
// different one now (another device, another window), both are kept.
func MergeOneLine(current, previous, next string) string {
	stored, wanted := NormalizeOneLine(current), NormalizeOneLine(next)
	if stored == "" || stored == wanted || stored == NormalizeOneLine(previous) {
		return wanted
	}
	if wanted == "" {
		return stored
	}
	return stored + " " + wanted
}

// OneLineOrder is every written day, newest first: the order lines are read in.
func OneLineOrder(days map[string]string) []string {
	order := make([]string, 0, len(days))
	for iso := range days {
		order = append(order, iso)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(order)))
	return order
}

// OneLineDayOfYear is a date's place in the year, 0 to 365. February 29 always
// has its place, so the same date lines up from one year to the next.
func OneLineDayOfYear(iso string) int {
	day, _ := time.Parse("2006-01-02", "2024"+iso[4:])
	return day.YearDay() - 1
}

// NearestOneLine is the written day of a year nearest a place in it, or "" for
// an empty year.
func NearestOneLine(order []string, year, place int) string {
	best, bestGap := "", 0
	for _, iso := range order {
		if oneLineYear(iso) != year {
			continue
		}
		gap := OneLineDayOfYear(iso) - place
		if gap < 0 {
			gap = -gap
		}
		if best == "" || gap < bestGap {
			best, bestGap = iso, gap
		}
	}
	return best
}

// OneLineStep is how far to read on from a line.
type OneLineStep int

const (
	OneLineByLine OneLineStep = iota
	OneLineByMonth
	OneLineByYear
)

// StepOneLine is the next line, month or year that has one, toward older lines
// or newer ones. It stays put at either end. A month is entered at its newest
// line, a year at the line nearest the same date.
func StepOneLine(order []string, iso string, by OneLineStep, older bool) string {
	at := -1
	for i, day := range order {
		if day == iso {
			at = i
		}
	}
	if by == OneLineByLine {
		if older {
			at++
		} else {
			at--
		}
		if at < 0 || at >= len(order) {
			return iso
		}
		return order[at]
	}
	length := len("2006")
	if by == OneLineByMonth {
		length = len("2006-01")
	}
	next := ""
	for _, day := range order {
		if older && day[:length] < iso[:length] {
			next = day
			break
		}
		if !older && day[:length] > iso[:length] {
			next = day // the last one seen is the nearest
		}
	}
	if next == "" {
		return iso
	}
	if by == OneLineByYear {
		return NearestOneLine(order, oneLineYear(next), OneLineDayOfYear(iso))
	}
	for _, day := range order {
		if day[:length] == next[:length] {
			return day
		}
	}
	return iso
}

// OneLineLookBackFrom is where looking back starts from a day: its own line, or
// the last one before it, or for a day before them all, the first. "" when
// nothing is written.
func OneLineLookBackFrom(order []string, iso string) string {
	for _, day := range order {
		if day <= iso {
			return day
		}
	}
	if len(order) == 0 {
		return ""
	}
	return order[len(order)-1]
}
