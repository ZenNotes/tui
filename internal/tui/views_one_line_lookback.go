package tui

import (
	"strings"
	"time"

	"github.com/ZenNotes/tui/internal/vault"
	"github.com/ZenNotes/tui/internal/vim"
)

// Looking back: every line in one list, newest first, over a timeline of the
// same lines with a row for each year. The two are one position: the line being
// read is the one at the top of the list, and the marker on the timeline.

// oneLinePlaces is how many days a year row has: February 29 is always one.
const oneLinePlaces = 366

// oneLineFull is how long a line is drawn as a full-height mark.
const oneLineFull = 90

var oneLineMarks = []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇"}

func (v *oneLineView) lookBackKey(a *App, k vim.Key) bool {
	step := func(by vault.OneLineStep, older bool) { v.at = vault.StepOneLine(v.order, v.at, by, older) }
	switch {
	case k.Is("down"):
		step(vault.OneLineByLine, true)
	case k.Is("up"):
		step(vault.OneLineByLine, false)
	case k.Is("left"):
		step(vault.OneLineByMonth, true)
	case k.Is("right"):
		step(vault.OneLineByMonth, false)
	case k.Is("pgdn"):
		step(vault.OneLineByYear, true)
	case k.Is("pgup"):
		step(vault.OneLineByYear, false)
	case k.Is("enter"):
		v.edit(a, v.at)
	case k.Is("esc") || k.Is("home"):
		v.goTo(a, v.today)
	case !a.listKeyAllowed(k):
		return false
	default:
		id, pending := a.resolveAction(k, "nav.moveDown", "nav.moveUp", "nav.moveLeft", "nav.moveRight", "nav.jumpTop", "nav.jumpBottom", "nav.openResult", "nav.contextMenu", "nav.localEx")
		switch {
		case pending:
		case id == "nav.moveDown":
			step(vault.OneLineByLine, true)
		case id == "nav.moveUp":
			step(vault.OneLineByLine, false)
		case id == "nav.moveLeft":
			step(vault.OneLineByMonth, true)
		case id == "nav.moveRight":
			step(vault.OneLineByMonth, false)
		case id == "nav.jumpTop":
			v.at = v.order[0]
		case id == "nav.jumpBottom":
			v.at = v.order[len(v.order)-1]
		case id == "nav.openResult":
			v.edit(a, v.at)
		case k.IsRune('H'):
			step(vault.OneLineByYear, true)
		case k.IsRune('L'):
			step(vault.OneLineByYear, false)
		case k.IsRune('t') || k.IsRune('b'):
			v.goTo(a, v.today)
		default:
			return v.commonKey(a, k, id)
		}
	}
	return true
}

func (v *oneLineView) lookBackPage(a *App, p *oneLinePage, width, h int) {
	th := a.theme
	day, _ := vault.OneLineDay(v.at)
	if h >= 16 {
		p.add("")
	}
	p.add(th.Dim.Render(day.Format("Monday, January 2, 2006")))
	p.add("")
	v.failureLines(a, p, width)

	timeline := v.timeline(a, width, max(1, h/4))
	// The timeline has a blank row over it and one, with the way back, under it.
	room := max(1, h-len(p.lines)-len(timeline.lines)-3)
	v.readingList(a, p, width, room)
	p.add("")
	top := len(p.lines)
	for _, line := range timeline.lines {
		p.add(line)
	}
	for i, year := range timeline.years {
		p.hits = append(p.hits, oneLineHit{x: p.left + timeline.left, y: top + 1 + i, w: timeline.cells, h: 1, run: func(_ *App, x, _ int) {
			v.at = vault.NearestOneLine(v.order, year, (2*x+1)*oneLinePlaces/(2*timeline.cells))
		}})
	}
	p.add("")
	v.linkLine(a, p, []string{"Back to today"})
}

// readingList draws the lines from the one being read on, in room rows.
func (v *oneLineView) readingList(a *App, p *oneLinePage, width, room int) {
	th := a.theme
	isos := []string{}
	for i, iso := range v.order {
		if iso > v.at {
			continue
		}
		isos = v.order[i:min(len(v.order), i+room)]
		break
	}
	// The columns fit every line there is, so reading on does not move them.
	stampW := 0
	for _, stamp := range v.stamps {
		stampW = max(stampW, cellWidth(a.stampLabel(stamp)))
	}
	table := oneLineRows(a, v, isos, width, stampW, func(iso string) string {
		day, _ := vault.OneLineDay(iso)
		return padRight(day.Format("Jan 2"), len("Dec 31"))
	})
	last := len(p.lines) + room
	year := ""
	for i, row := range table.rows {
		if row.iso[:4] != year {
			if i > 0 {
				p.add("")
			}
			year = row.iso[:4]
			p.add(th.Muted.Render(year))
		}
		if len(p.lines) >= last {
			break
		}
		label, text := th.Muted, th.Dim
		if row.iso == v.at {
			label, text = th.Base.Foreground(th.Accent), th.Base
		}
		p.hit(len(p.lines), width, min(len(row.lines), last-len(p.lines)), func(a *App, _, _ int) { v.edit(a, row.iso) })
		for _, line := range table.draw(th, row, label, text) {
			p.add(line)
		}
	}
	for len(p.lines) < last {
		p.add("")
	}
	p.lines = p.lines[:last]
}

type oneLineTimeline struct {
	lines []string
	// years are the ones drawn, under the row of months.
	years       []int
	left, cells int
}

// timeline draws the months and a row per year, at most rows of them, with the
// year being read among them.
func (v *oneLineView) timeline(a *App, width, rows int) oneLineTimeline {
	th := a.theme
	t := oneLineTimeline{left: len("2026") + 2}
	t.cells = max(1, min(oneLinePlaces, width-t.left))
	cellOf := func(iso string) int { return vault.OneLineDayOfYear(iso) * t.cells / oneLinePlaces }

	months := []rune(strings.Repeat(" ", t.cells))
	for m := time.January; m <= time.December; m++ {
		first := time.Date(2024, m, 1, 0, 0, 0, 0, time.UTC)
		name := first.Format("Jan")
		if t.cells < 12*4 {
			name = name[:1]
		}
		copy(months[cellOf(first.Format(isoDate)):], []rune(name))
	}
	t.lines = append(t.lines, strings.Repeat(" ", t.left)+th.Muted.Render(string(months)))

	years := []int{}
	written := map[int][]string{}
	for _, iso := range v.order {
		day, _ := vault.OneLineDay(iso)
		if written[day.Year()] == nil {
			years = append(years, day.Year())
		}
		written[day.Year()] = append(written[day.Year()], iso)
	}
	reading, _ := vault.OneLineDay(v.at)
	first := 0
	for i, year := range years {
		if year == reading.Year() {
			first = max(0, i-rows+1)
		}
	}
	t.years = years[first:min(len(years), first+rows)]
	for _, year := range t.years {
		letters, count := make([]int, t.cells), make([]int, t.cells)
		for _, iso := range written[year] {
			cell := cellOf(iso)
			letters[cell] += min(oneLineFull, len([]rune(v.days[iso])))
			count[cell]++
		}
		var b strings.Builder
		for cell := range t.cells {
			switch {
			case count[cell] == 0:
				b.WriteString(" ")
			default:
				b.WriteString(oneLineMarks[letters[cell]*(len(oneLineMarks)-1)/(count[cell]*oneLineFull)])
			}
		}
		label, marks := th.Muted, th.Dim
		row := []rune(b.String())
		if year != reading.Year() {
			t.lines = append(t.lines, label.Render(padRight(yearLabel(year), t.left))+marks.Render(string(row)))
			continue
		}
		at := cellOf(v.at)
		t.lines = append(t.lines, th.Base.Render(padRight(yearLabel(year), t.left))+marks.Render(string(row[:at]))+th.Base.Foreground(th.Accent).Render("┃")+marks.Render(string(row[at+1:])))
	}
	return t
}

func yearLabel(year int) string {
	return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006")
}
