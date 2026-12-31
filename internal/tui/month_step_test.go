package tui

import (
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/periodic"
	"github.com/ZenNotes/tui/internal/vim"
)

// monthsFrom counts calendar months, whatever the day.
func monthsFrom(a, b time.Time) int {
	return (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
}

// Every day of a leap year and the next, so each month end is tried both ways.
func TestAddMonthsAlwaysLandsInTheMonthAsked(t *testing.T) {
	for day := calDate(2028, time.January, 1); day.Year() < 2030; day = day.AddDate(0, 0, 1) {
		for _, n := range []int{-13, -12, -1, 0, 1, 2, 12} {
			got := addMonths(day, n)
			if monthsFrom(day, got) != n {
				t.Fatalf("%s plus %d months = %s", day.Format("2006-01-02"), n, got.Format("2006-01-02"))
			}
			if got.Day() != day.Day() && got.AddDate(0, 0, 1).Day() != 1 {
				t.Fatalf("%s plus %d months = %s, want the same day or the month's last", day.Format("2006-01-02"), n, got.Format("2006-01-02"))
			}
		}
	}
}

func TestMonthKeysOnTheLastDayOfAMonth(t *testing.T) {
	for _, c := range []struct {
		from time.Time
		dir  int
		want string
	}{
		{calDate(2026, time.December, 31), -1, "2026-11-30"},
		{calDate(2027, time.January, 31), 1, "2027-02-28"},
		{calDate(2027, time.March, 30), -1, "2027-02-28"},
		{calDate(2026, time.December, 15), -1, "2026-11-15"},
	} {
		keys := []vim.Key{vim.R(']'), vim.R('L'), vim.Ctrl('d')}
		panelKeys := []vim.Key{vim.R(']'), vim.R('L'), vim.Special("pgdn")}
		if c.dir < 0 {
			keys = []vim.Key{vim.R('['), vim.R('H'), vim.Ctrl('u')}
			panelKeys = []vim.Key{vim.R('['), vim.R('H'), vim.Special("pgup")}
		}
		for i := range keys {
			a, tv := calTestApp(t, nil)
			a.prefs.VimMode = true
			tv.selectDay(a, c.from)
			tv.handleKey(a, keys[i])
			requireDay(t, tv, c.want, "Tasks calendar")
			if tv.month.Format("2006-01") != c.want[:7] {
				t.Errorf("Tasks calendar shows %s, want %s", tv.month.Format("2006-01"), c.want[:7])
			}

			p := a.calendar
			p.day, p.month = c.from, calDate(c.from.Year(), c.from.Month(), 1)
			p.handleKey(a, panelKeys[i])
			if got := p.day.Format("2006-01-02"); got != c.want || p.month.Format("2006-01") != c.want[:7] {
				t.Errorf("calendar panel: day %s in %s, want %s", got, p.month.Format("2006-01"), c.want)
			}
		}
	}
}

func TestMonthStepsOutsideTheCalendarsOnThe31st(t *testing.T) {
	dec31 := calDate(2026, time.December, 31)
	if got := shiftPeriod(periodic.Monthly, dec31, -1); got.Month() != time.November {
		t.Errorf("previous monthly note on Dec 31 = %s", got.Format("2006-01-02"))
	}
	jan31 := calDate(2027, time.January, 31)
	for text, want := range map[string]string{"next month": "2027-02-28", "+1m": "2027-02-28", "-2m": "2026-11-30", "+1y": "2028-01-31"} {
		if got, ok := parseDateInput(text, jan31); !ok || got != want {
			t.Errorf("%q on Jan 31 = %q, want %s", text, got, want)
		}
	}
}
