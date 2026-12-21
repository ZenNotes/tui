package vault

import (
	"fmt"
	"regexp"
	"slices"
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
// were. A line whose own text opens that way in brackets (`(14:30) dentist`)
// is kept with a Markdown backslash before them. Everything in the note that is
// not one of these bullets (a heading, what the user wrote under a day, a code
// block) is left exactly as it is. testdata/one-line.json is the contract all
// the apps run: change the rules in every one of them together.

// OneLineDefaultFolder holds the year notes, inside the main notes area, until
// the user names it something else. The folder's name is the journal's name.
const OneLineDefaultFolder = "One line a day"

const (
	oneLinePlaceMax = 60 // both counted in code points
	oneLineNameMax  = 64
)

// jsSpace is what JavaScript's \s matches, which is wider than Go's, and jsDot
// what its dot does, which is narrower.
const (
	jsSpace     = `\t\n\v\f\r\p{Z}\x{feff}`
	jsDot       = `[^\n\r\x{2028}\x{2029}]`
	oneLineTime = `(?:[01]\d|2[0-3]):[0-5]\d`
)

var (
	oneLineEntry = regexp.MustCompile(`^([` + jsSpace + `]*[-*+]) (\d{4}-\d{2}-\d{2})` +
		`(?:[ \t]+\((?:(` + oneLineTime + `)(?: @ ([^()]+))?|@ ([^()]+))\))?` +
		`(?:[ \t]+(` + jsDot + `*))?$`)
	// oneLineLikeStamp is text that opens with what would read as a stamp.
	oneLineLikeStamp = regexp.MustCompile(`^\((?:` + oneLineTime + `(?: @ [^()]+)?|@ [^()]+)\)(?: |$)`)
	oneLineFence     = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(" + jsDot + "*)$")
	oneLineIndented  = regexp.MustCompile(`^[ \t]+[^` + jsSpace + `]`)
	oneLineEnd       = regexp.MustCompile(`\r?\n[` + jsSpace + `]*$`)
	oneLineSpaces    = regexp.MustCompile(`[` + jsSpace + `]+`)
	oneLineBrackets  = regexp.MustCompile(`[()` + jsSpace + `]+`)
	oneLineNameChars = regexp.MustCompile(`[\x00-\x1f\x7f<>:"/\\|?*]+`)
	oneLineFile      = regexp.MustCompile(`(?i)^(\d{4})\.md$`)
	// oneLineDevice is a name Windows keeps, with or without an extension.
	oneLineDevice = regexp.MustCompile(`(?i)^(?:con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\.|$)`)
)

// OneLineStamp is when (`HH:MM`) and where a line was written, as far as it
// says; "" is not said.
type OneLineStamp struct {
	Time, Place string
}

// OneLineDay parses a `YYYY-MM-DD`; ok is false for a day that does not exist.
// The time is in UTC, where every day has a midnight to count from.
func OneLineDay(iso string) (day time.Time, ok bool) {
	if len(iso) != len("2006-01-02") {
		return time.Time{}, false
	}
	day, err := time.Parse("2006-01-02", iso)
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
// system, or "" for one that no cleaning up makes usable.
func NormalizeOneLineName(name string) string {
	cleaned := oneLineNameChars.ReplaceAllString(name, " ")
	cleaned = strings.TrimLeft(oneLineSpaces.ReplaceAllString(cleaned, " "), ". ")
	usable := strings.TrimRight(firstRunes(cleaned, oneLineNameMax), ". ")
	if oneLineDevice.MatchString(usable) {
		return ""
	}
	return usable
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

// OneLineFolderTaken says whether a folder in the main notes area is really
// another one: with the notes at the top of the vault, a journal called Trash
// would be the trash.
func (s VaultSettings) OneLineFolderTaken(folder string, primary PrimaryNotesLocation) bool {
	if primary != PrimaryNotesRoot {
		return false
	}
	top, _, _ := strings.Cut(folder, "/")
	_, system := SystemFolderForDirName(top, s.SystemFolderPaths)
	_, reserved := reservedFolderPathNames[strings.ToLower(top)]
	return system || reserved
}

// OneLinePath is the journal's folder inside the main notes area, which primary
// says the place of.
func (s VaultSettings) OneLinePath(primary PrimaryNotesLocation) string {
	if s.OneLineFolder == "" || s.OneLineFolderTaken(s.OneLineFolder, primary) {
		return OneLineDefaultFolder
	}
	return s.OneLineFolder
}

// OneLineName is what the journal is called: its folder's own name.
func (s VaultSettings) OneLineName(primary PrimaryNotesLocation) string {
	path := s.OneLinePath(primary)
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
	if area != FolderInbox || oldSub == "" || newSub == "" {
		return setting
	}
	folder := setting
	if folder == "" {
		folder = OneLineDefaultFolder
	}
	// Without case, as the folder itself is found, and by code point: a letter
	// and its other case need not take as many bytes.
	runes, old := []rune(folder), []rune(oldSub)
	if len(runes) < len(old) || jsLower(string(runes[:len(old)])) != jsLower(oldSub) {
		return setting
	}
	rest := string(runes[len(old):])
	if rest != "" && rest[0] != '/' {
		return setting
	}
	return normalizeOneLineFolder(newSub + rest)
}

// jsLower is JavaScript's toLowerCase, which keeps the dot of a capital İ: a
// disk that ignores case tells İx from ix as well.
func jsLower(s string) string { return strings.ToLower(strings.ReplaceAll(s, "İ", "i\u0307")) }

type oneLineFound struct {
	OneLineStamp
	// bullet is the bullet as it is written, with its indent.
	bullet, iso, text string
}

func oneLineEntryOf(line string, year int) *oneLineFound {
	m := oneLineEntry.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
	if m == nil || oneLineYear(m[2]) != year {
		return nil
	}
	if _, ok := OneLineDay(m[2]); !ok {
		return nil
	}
	// Only one of the two place groups can have matched.
	stamp := OneLineStamp{Time: m[3], Place: NormalizeOneLinePlace(m[4] + m[5])}
	text := NormalizeOneLine(m[6])
	if own, escaped := strings.CutPrefix(text, `\`); escaped && stamp == (OneLineStamp{}) && oneLineLikeStamp.MatchString(own) {
		text = own
	}
	return &oneLineFound{OneLineStamp: stamp, bullet: m[1], iso: m[2], text: text}
}

// oneLineEntries is what each line of a note says, nil for one that is not a
// day's: a bullet in a code block is code. A block that is never closed is not
// taken for one, so a stray fence cannot hide the days under it.
func oneLineEntries(lines []string, year int) []*oneLineFound {
	entries := make([]*oneLineFound, len(lines))
	for i, line := range lines {
		entries[i] = oneLineEntryOf(line, year)
	}
	for i := 0; i < len(lines); i++ {
		if end := oneLineFenceEnd(lines, i); end > i {
			clear(entries[i:end])
			i = end
		}
	}
	return entries
}

// oneLineFenceEnd is the line closing the code block that opens at line at, -1
// when none opens there or it is never closed.
func oneLineFenceEnd(lines []string, at int) int {
	open := oneLineFence.FindStringSubmatch(strings.TrimSuffix(lines[at], "\r"))
	if open == nil || open[1][0] == '`' && strings.Contains(open[2], "`") {
		return -1
	}
	for i := at + 1; i < len(lines); i++ {
		end := oneLineFence.FindStringSubmatch(strings.TrimSuffix(lines[i], "\r"))
		if end != nil && strings.HasPrefix(end[1], open[1]) && isJSBlank(end[2]) {
			return i
		}
	}
	return -1
}

func isJSBlank(s string) bool { return strings.TrimFunc(s, isJSWhitespace) == "" }

// ParseOneLines reads the days written in a year note, and when and where for
// the days that say. A day that appears twice (two devices, each offline, each
// adding its own bullet) reads as both lines together, so neither goes unseen
// and the next edit keeps both.
func ParseOneLines(body string, year int) (days map[string]string, stamps map[string]OneLineStamp) {
	days, stamps = map[string]string{}, map[string]OneLineStamp{}
	for _, entry := range oneLineEntries(strings.Split(body, "\n"), year) {
		if entry == nil || entry.text == "" {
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

// oneLineDayEnd is the line after a day's own: past what the user wrote under it.
func oneLineDayEnd(lines []string, entries []*oneLineFound, at int) int {
	end := at + 1
	for i := end; i < len(lines) && entries[i] == nil; i++ {
		if oneLineIndented.MatchString(lines[i]) {
			end = i + 1
		} else if !isJSBlank(lines[i]) {
			break
		}
	}
	return end
}

// SetOneLine writes one day into a year note, in date order, whichever way the
// note runs. Empty text takes the day out, down to its date if there is more
// under it. clock goes on a new line only: changing a line later keeps the time
// it was written, and does not make one up for a line that never had one. place
// replaces the line's place, or leaves it alone when it is nil.
func SetOneLine(body, iso, text, clock string, place *string) string {
	lines := strings.Split(body, "\n")
	entries := oneLineEntries(lines, oneLineYear(iso))
	entry := NormalizeOneLine(text)
	var own, others []int
	stamp := OneLineStamp{}
	for i, found := range entries {
		switch {
		case found == nil:
		case found.iso == iso:
			own = append(own, i)
			stamp = firstStamp(stamp, found.OneLineStamp)
		default:
			others = append(others, i)
		}
	}
	if len(own) == 0 {
		stamp.Time = clock
	}
	if place != nil {
		stamp.Place = NormalizeOneLinePlace(*place)
	}
	said := stamp.prefix() + entry
	if stamp == (OneLineStamp{}) && oneLineLikeStamp.MatchString(entry) {
		said = `\` + entry
	}
	// ending is the line ending of one line, which a line going by it takes.
	ending := func(i int) string {
		if strings.HasSuffix(lines[i], "\r") {
			return "\r"
		}
		return ""
	}
	written := func(by int) string { return entries[by].bullet + " " + iso + " " + said + ending(by) }

	if len(own) > 0 {
		kept := make([]string, 0, len(lines))
		for i, line := range lines {
			switch {
			case entries[i] == nil || entries[i].iso != iso:
				kept = append(kept, line)
			case i == own[0] && entry != "":
				kept = append(kept, written(i))
			// What is under a day that goes would end up under the one before
			// it, so that day keeps its date.
			case oneLineDayEnd(lines, entries, i) > i+1:
				kept = append(kept, entries[i].bullet+" "+iso+ending(i))
			}
		}
		next := strings.Join(kept, "\n")
		if !strings.HasSuffix(body, "\r") {
			// With the last line gone, half of the ending before it would be left.
			next = strings.TrimSuffix(next, "\r")
		}
		return next
	}
	if entry == "" {
		return body
	}
	if len(others) == 0 {
		eol := "\n"
		if strings.Contains(body, "\r\n") {
			eol = "\r\n"
		}
		kept := ""
		if !isJSBlank(body) {
			kept = oneLineEnd.ReplaceAllString(body, "") + eol + eol
		}
		return kept + "- " + iso + " " + said + eol
	}
	// The line goes before next, or after the day after.
	next, after := -1, others[len(others)-1]
	if entries[others[0]].iso > entries[after].iso { // newest first
		for _, i := range others {
			if entries[i].iso < iso {
				next = i
				break
			}
		}
	} else {
		next = others[0]
		for _, i := range others {
			if entries[i].iso < iso {
				next, after = -1, i
			}
		}
	}
	if next >= 0 {
		return strings.Join(slices.Insert(lines, next, written(next)), "\n")
	}
	at, line := oneLineDayEnd(lines, entries, after), written(after)
	// A last line with nothing after it has no ending of its own to copy.
	if at == len(lines) && strings.Contains(body, "\r\n") && !strings.HasSuffix(lines[at-1], "\r") {
		lines[at-1] += "\r"
	}
	return strings.Join(slices.Insert(lines, at, line), "\n")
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

// RebaseOneLine is what was typed while a save was out, on top of what that save
// stored. It stored more than it was sent when the note had moved on; the newer
// text was typed without seeing that part, and gets it too.
func RebaseOneLine(sent, stored, typed string) string {
	line := NormalizeOneLine(sent)
	if stored == line || line != "" && !strings.HasSuffix(stored, " "+line) {
		return typed
	}
	if line == "" {
		return stored + " " + typed
	}
	return strings.TrimSuffix(stored, line) + typed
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
