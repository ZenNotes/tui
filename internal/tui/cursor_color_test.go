package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ZenNotes/tui/internal/themes"
	"github.com/ZenNotes/tui/internal/vim"
)

// resetColor hands the cursor color back to the terminal (OSC 112).
const resetColor = "\x1b]112\x07"

// setColor is the OSC 12 that sets the cursor to color.
func setColor(color string) string { return ansi.SetCursorColor(color) }

func TestCursorOutSetColorWritesOncePerChange(t *testing.T) {
	f := &fakeTerm{}
	w := newCursorOut(f)
	w.SetColor("#3c3836")
	if got, want := f.all(), "\x1b]12;#3c3836\x07"; got != want {
		t.Fatalf("SetColor wrote %q, want %q", got, want)
	}
	f.clear()
	w.SetColor("#3c3836")
	if got := f.all(); got != "" {
		t.Fatalf("an unchanged color wrote %q", got)
	}
	_, _ = w.Write([]byte("frame text"))
	if got := f.all(); strings.Contains(got, "\x1b]12;") {
		t.Fatalf("a frame repeated the color: %q", got)
	}
	f.clear()
	w.SetColor("#ebdbb2")
	if got := f.all(); got != setColor("#ebdbb2") {
		t.Fatalf("a new color wrote %q", got)
	}
}

func TestCursorOutResetRestoresColorOnlyWhenSet(t *testing.T) {
	f := &fakeTerm{}
	w := newCursorOut(f)
	w.Reset()
	if got := f.all(); strings.Contains(got, resetColor) {
		t.Fatalf("Reset with no color set wrote OSC 112: %q", got)
	}
	w.SetColor("#3c3836")
	f.clear()
	w.Reset()
	if got := f.all(); !strings.Contains(got, resetColor) || !strings.Contains(got, defaultShape) {
		t.Fatalf("Reset after a color = %q, want the default shape and OSC 112", got)
	}
}

func TestCursorOutReleasedColorWaitsForHold(t *testing.T) {
	f := &fakeTerm{}
	w := newCursorOut(f)
	w.Set(cursorState{visible: true, x: 1, y: 1, shape: cursorShapeBar})
	w.SetColor("#3c3836")
	w.Reset()
	w.Release()
	f.clear()
	w.SetColor("#282828")
	if got := f.all(); got != "" {
		t.Fatalf("a released wrapper wrote %q", got)
	}
	w.Hold()
	got := f.all()
	if !strings.Contains(got, setColor("#282828")) || !strings.Contains(got, steadyBar) {
		t.Fatalf("Hold wrote %q, want the color and the bar again", got)
	}
}

// TestCursorColorFollowsLightTheme is issue #72: a light theme in a terminal
// set up for dark left the insert bar in the terminal's near-white cursor
// color. The bar now takes the theme's text color, which is dark on a light
// theme and light on a dark one.
func TestCursorColorFollowsLightTheme(t *testing.T) {
	for _, tc := range []struct {
		mode string
		dark bool
	}{{"light", false}, {"dark", true}} {
		t.Run(tc.mode, func(t *testing.T) {
			a, buf := cursorApp(t, "hello world\n", 80)
			if err := a.setTheme(themes.Selection{Family: "gruvbox", Mode: tc.mode}); err != nil {
				t.Fatal(err)
			}
			if a.theme.Dark != tc.dark {
				t.Fatalf("theme %q: Dark = %v", tc.mode, a.theme.Dark)
			}
			term := &fakeTerm{}
			a.cursorOut = newCursorOut(term)
			buf.ed.SetCursor(vim.Pos{Line: 0, Col: 3})
			a.View()
			fg := string(a.theme.Fg)
			if !strings.Contains(term.all(), setColor(fg)) {
				t.Fatalf("insert mode wrote %q, want the cursor color %s", term.all(), fg)
			}
			bg := string(a.theme.Bg)
			if themes.Contrast(mustHex(t, fg), mustHex(t, bg)) < 4.5 {
				t.Fatalf("cursor %s on background %s is not legible", fg, bg)
			}
		})
	}
}

// TestCursorColorFollowsThemeSwitch keeps the bar legible across :theme.
func TestCursorColorFollowsThemeSwitch(t *testing.T) {
	a, buf := cursorApp(t, "hello world\n", 80)
	term := &fakeTerm{}
	a.cursorOut = newCursorOut(term)
	buf.ed.SetCursor(vim.Pos{Line: 0, Col: 3})
	a.View()
	before := string(a.theme.Fg)
	if err := a.setTheme(themes.Selection{Family: "gruvbox", Mode: "light"}); err != nil {
		t.Fatal(err)
	}
	after := string(a.theme.Fg)
	if before == after {
		t.Fatalf("light and dark share the text color %s", after)
	}
	term.clear()
	a.View()
	if got := term.all(); !strings.Contains(got, setColor(after)) {
		t.Fatalf("after :theme the view wrote %q, want the cursor color %s", got, after)
	}
}

// TestCursorRestoreColorOnQuit hands the terminal's cursor color back on exit.
func TestCursorRestoreColorOnQuit(t *testing.T) {
	a, _ := cursorApp(t, "hello", 80)
	r := startRestoreRun(t, a)
	waitFor(t, func() bool { return strings.Contains(r.term.all(), "\x1b]12;") })
	for _, k := range []tea.KeyMsg{
		{Type: tea.KeyEsc},
		{Type: tea.KeyRunes, Runes: []rune(":")},
		{Type: tea.KeyRunes, Runes: []rune("q")},
		{Type: tea.KeyEnter},
	} {
		a.program.Send(k)
	}
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	out := r.term.all()
	reset := strings.LastIndex(out, resetColor)
	if reset < 0 {
		t.Fatalf("no OSC 112 on exit (tail %q)", tail(out))
	}
	if strings.LastIndex(out, "\x1b]12;") > reset {
		t.Fatal("a cursor color was written after the reset")
	}
}

// TestCursorSuspendResetsColor gives the shell or the external editor the
// terminal's own cursor color, and takes zn's back on return.
func TestCursorSuspendResetsColor(t *testing.T) {
	allowSuspend(t, true)
	a, _, term := suspendApp(t)
	a.Update(tea.KeyMsg{Type: tea.KeyCtrlZ})
	if !strings.Contains(term.all(), resetColor) {
		t.Fatalf("Ctrl+Z wrote %q, want OSC 112", term.all())
	}
	term.clear()
	a.resumeCursor()
	if got := term.all(); !strings.Contains(got, setColor(string(a.theme.Fg))) {
		t.Fatalf("resume wrote %q, want the cursor color again", got)
	}
}

func mustHex(t *testing.T, s string) themes.RGB {
	t.Helper()
	c, ok := themes.ParseColor(s)
	if !ok {
		t.Fatalf("not a color: %q", s)
	}
	return c
}
