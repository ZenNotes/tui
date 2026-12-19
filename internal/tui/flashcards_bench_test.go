package tui

import (
	"fmt"
	"testing"
)

// These benchmarks measure the speed of the popup. They are not pass-or-fail gates. A normal
// "go test" does not run them. They run only with -bench. Each benchmark
// builds its fixture in a temporary folder before the timer starts. The
// fixture is 2,000 card pages with three frontmatter keys.

// benchCardPages writes n card pages under the card folder.
func benchCardPages(b *testing.B, root string, n int) {
	b.Helper()
	for i := 0; i < n; i++ {
		front := fmt.Sprintf("field: topic%d\nlevel: level%d\ncourse: course%d\n", i%40, i%5, i%12)
		fldCardPage(b, root, fmt.Sprintf("d%02d/card-%04d", i%20, i), front, "Q\n?\nA\n")
	}
}

// benchFieldsApp makes an app with the fixture and a popup that shows the
// Fields step. The field index is loaded.
func benchFieldsApp(b *testing.B) *App {
	b.Helper()
	a, root := popApp(b)
	benchCardPages(b, root, 2000)
	fldOpenFields(b, a)
	return a
}

// BenchmarkFieldsStepList measures the build and the draw of the key list in
// the Fields step (30 ms at p95). The index load at the open of the
// popup is one scan, and the scan benchmark measures it.
func BenchmarkFieldsStepList(b *testing.B) {
	a := benchFieldsApp(b)
	p, ok := a.overlay.(*flashcardPopup)
	if !ok {
		b.Fatal("the overlay is not the flashcard popup")
	}
	if len(p.fi.rows()) == 0 {
		b.Fatal("the key list has no row")
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.fi.reset()
		_ = p.fi.rows()
		_ = p.render(a, a.width, a.height)
	}
}

// BenchmarkPopupCtrlS measures Ctrl+S in the popup: the key, the write of the
// card page, and the result that returns to the app (50 ms at p95).
// Each run uses a new popup, which is made while the timer is stopped.
func BenchmarkPopupCtrlS(b *testing.B) {
	a, root := popApp(b)
	benchCardPages(b, root, 2000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		popOpen(b, a)
		popBasic(b, a, fmt.Sprintf("Front %d", i), "Back")
		popTab(b, a)
		a.pendingCmds = nil
		b.StartTimer()

		popSave(b, a)
		cmds := a.pendingCmds
		a.pendingCmds = nil
		if len(cmds) == 0 {
			b.Fatal("Ctrl+S queued no write")
		}
		for _, c := range cmds {
			if msg := c(); msg != nil {
				a.Update(msg)
			}
		}
		if p, ok := a.overlay.(*flashcardPopup); !ok || !p.saved {
			b.Fatal("the popup did not save the card")
		}
	}
}
