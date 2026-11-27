package tui

import (
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/flashcards"
	"github.com/ZenNotes/tui/internal/vim"
)

const flashcardsOffMessage = "Flashcards are off. Turn them on in Settings."

// flashcardsOn tells if the open vault has the feature on.
func (a *App) flashcardsOn() bool {
	return a.idx != nil && a.idx.settings.FlashcardsEnabled
}

// flashcardsGate checks that the feature can run. It gives the server error
// first, and then the message for a feature that is off.
func (a *App) flashcardsGate() (ok bool, err error) {
	if _, err := backend.FlashcardVault(a.backend); err != nil {
		return false, err
	}
	if !a.flashcardsOn() {
		a.notify(flashcardsOffMessage)
		return false, nil
	}
	return true, nil
}

// flashcardsCommand runs the :flashcards and :flashcard commands.
func (a *App) flashcardsCommand(cmd vim.ExCommand) error {
	arg := strings.ToLower(strings.TrimSpace(cmd.Args))
	if strings.ToLower(cmd.Name) != "flashcard" {
		switch arg {
		case "enable":
			a.enableFlashcards()
			return nil
		case "disable":
			a.disableFlashcards()
			return nil
		}
	}
	ok, err := a.flashcardsGate()
	if err != nil || !ok {
		return err
	}
	if strings.ToLower(cmd.Name) == "flashcard" && arg == "new" {
		a.openFlashcardPopup()
		return nil
	}
	if fields := strings.Fields(cmd.Args); len(fields) > 0 && strings.ToLower(cmd.Name) != "flashcard" && strings.EqualFold(fields[0], "review") {
		a.openFlashcardsReview(strings.Join(fields[1:], " "))
		return nil
	}
	a.notify(flashcardsViewsMessage)
	return nil
}

// enableFlashcards turns the feature on. It asks first when the card folder
// holds notes that are not card pages.
func (a *App) enableFlashcards() {
	v, err := backend.FlashcardVault(a.backend)
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	info, err := flashcards.Inspect(v)
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	turnOn := func(adopt bool) {
		if err := flashcards.Enable(v, adopt); err != nil {
			a.notifyError(err.Error())
			return
		}
		a.refreshIndex()
		a.notify("Flashcards are on.")
	}
	if info.PlainNotes > 0 {
		a.confirm(fmt.Sprintf("The folder flashcards/ has %d notes that are not card pages. Use the folder for flashcards? zn changes no note. (y/n)", info.PlainNotes), func() { turnOn(true) })
		return
	}
	turnOn(false)
}

// disableFlashcards turns the feature off. It deletes no file.
func (a *App) disableFlashcards() {
	v, err := backend.FlashcardVault(a.backend)
	if err != nil {
		a.notifyError(err.Error())
		return
	}
	if err := flashcards.Disable(v); err != nil {
		a.notifyError(err.Error())
		return
	}
	a.refreshIndex()
	a.notify("Flashcards are off. The cards stay in flashcards/.")
}

// toggleFlashcards is the Enter action of the switch row in Settings.
func (a *App) toggleFlashcards() {
	if a.flashcardsOn() {
		a.disableFlashcards()
		return
	}
	a.enableFlashcards()
}

// flashcardSettingsRows gives the rows for the flashcards section of
// Settings. With the feature off, it gives only the switch.
func (a *App) flashcardSettingsRows() []settingRow {
	rows := []settingRow{{"flashcards", "enabled", a.flashcardsOn(), true}}
	if !a.flashcardsOn() {
		return rows
	}
	s, _ := flashcards.ParseSettings(a.idx.settings.Raw)
	f := s.FSRS
	weights := make([]string, len(f.Weights))
	for i, w := range f.Weights {
		weights[i] = strconv.FormatFloat(w, 'g', -1, 64)
	}
	return append(rows,
		settingRow{"flashcards", "groupBy", s.GroupBy, true},
		settingRow{"flashcards", "newPerDay", s.NewPerDay, true},
		settingRow{"flashcards", "reviewsPerDay", s.ReviewsPerDay, true},
		settingRow{"flashcards", "dayStartHour", s.DayStartHour, true},
		settingRow{"flashcards", "fsrs.desiredRetention", f.DesiredRetention, true},
		settingRow{"flashcards", "fsrs.maximumIntervalDays", f.MaximumIntervalDays, true},
		settingRow{"flashcards", "fsrs.weights", strings.Join(weights, ", "), true},
		settingRow{"flashcards", "fsrs.learningSteps", formatSteps(f.LearningSteps), true},
		settingRow{"flashcards", "fsrs.relearningSteps", formatSteps(f.RelearningSteps), true},
	)
}

func formatSteps(steps []time.Duration) string {
	out := make([]string, len(steps))
	for i, d := range steps {
		if d%time.Hour == 0 {
			out[i] = strconv.Itoa(int(d/time.Hour)) + "h"
		} else {
			out[i] = strconv.Itoa(int(d/time.Minute)) + "m"
		}
	}
	return strings.Join(out, ", ")
}

// editFlashcardSetting handles Enter on a flashcards row of Settings.
func (v *settingsView) editFlashcardSetting(a *App, row settingRow) {
	if row.key == "enabled" {
		a.toggleFlashcards()
		v.refresh(a)
		return
	}
	a.promptFor("flashcards."+row.key, fmt.Sprint(row.value), "Saved immediately · Esc cancels", func(a *App, text string) {
		value, err := flashcardValue(row.key, text)
		if err != nil {
			a.notifyError(err.Error())
			return
		}
		if err := a.saveFlashcardSetting(row.key, value); err != nil {
			a.notifyError(err.Error())
			return
		}
		a.refreshIndex()
		v.refresh(a)
	})
}

// flashcardValue reads the text of a row as the JSON value that vault.json
// holds.
func flashcardValue(key, text string) (any, error) {
	text = strings.TrimSpace(text)
	switch key {
	case "groupBy":
		return text, nil
	case "newPerDay", "reviewsPerDay", "dayStartHour", "fsrs.maximumIntervalDays":
		n, err := strconv.Atoi(text)
		if err != nil {
			return nil, errors.New("Enter a whole number")
		}
		return float64(n), nil
	case "fsrs.desiredRetention":
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, errors.New("Enter a number from 0.7 to 0.99")
		}
		return f, nil
	case "fsrs.weights":
		list := []any{}
		for _, part := range splitList(text) {
			f, err := strconv.ParseFloat(part, 64)
			if err != nil {
				return nil, errors.New("Enter numbers, or nothing for the default weights")
			}
			list = append(list, f)
		}
		return list, nil
	case "fsrs.learningSteps", "fsrs.relearningSteps":
		list := []any{}
		for _, part := range splitList(text) {
			list = append(list, part)
		}
		return list, nil
	}
	return nil, fmt.Errorf("Unknown flashcards setting: %s", key)
}

func splitList(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' })
}

// setFlashcardValue stores one value in the flashcards object of raw. It
// keeps the other keys and it does not change the maps that raw shares.
func setFlashcardValue(raw map[string]any, key string, value any) {
	obj, _ := raw["flashcards"].(map[string]any)
	obj = maps.Clone(obj)
	if obj == nil {
		obj = map[string]any{}
	}
	if rest, ok := strings.CutPrefix(key, "fsrs."); ok {
		f, _ := obj["fsrs"].(map[string]any)
		f = maps.Clone(f)
		if f == nil {
			f = map[string]any{}
		}
		f[rest] = value
		obj["fsrs"] = f
	} else {
		obj[key] = value
	}
	raw["flashcards"] = obj
}

// saveFlashcardSetting checks the value with the rules of
// flashcards.ParseSettings, and then writes it. A refused value changes no
// file.
func (a *App) saveFlashcardSetting(key string, value any) error {
	current := map[string]any{}
	if a.idx != nil {
		current = maps.Clone(a.idx.settings.Raw)
		if current == nil {
			current = map[string]any{}
		}
	}
	setFlashcardValue(current, key, value)
	_, problems := flashcards.ParseSettings(current)
	for _, p := range problems {
		if p.Key == "flashcards."+key {
			return errors.New(p.Reason)
		}
	}
	return a.backend.UpdateVaultSettings(a.ctx, func(raw map[string]any) {
		setFlashcardValue(raw, key, value)
	})
}
