package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ZenNotes/tui/internal/backend"
	"github.com/ZenNotes/tui/internal/flashcards"
	"github.com/ZenNotes/tui/internal/vault"
)

// flashcardHelpSection holds the rows of the flashcard commands. The parser
// always knows these commands. RenderHelp shows them only when the opened
// vault is local and has the feature on.
var flashcardHelpSection = helpSection{"FLASHCARDS", []helpRow{
	{"flashcard enable", "Turn flashcards on for the vault. Make the card folder", "--adopt  --json"},
	{"flashcard disable", "Turn flashcards off. The card pages and the state stay", "--json"},
	{"flashcard list", "List the cards of the vault. Use --filter to list only the cards that match", "--due  --filter <terms>  --json"},
	{"flashcard new", "Make a card page. Use --back - to read the back from stdin", "--type basic|reversed|cloze  --front <t>  --back <t>|-  --text <t>  --field key=value …  --json"},
}}

// flashcardsShown tells if the help and the shell completion must show the
// flashcard commands. It is true only for a local vault with the feature on.
// It writes no file.
func flashcardsShown(args Args) bool {
	target, err := ResolveTargetFromArgs(args)
	if err != nil || target.Kind != backend.KindLocal {
		return false
	}
	v, err := vault.Open(target.Root)
	if err != nil {
		return false
	}
	settings, _ := flashcards.ParseSettings(v.Settings().Raw)
	return settings.Enabled
}

// flashcardsOnVault gives the local vault. It refuses a vault where the
// feature is off.
func flashcardsOnVault(b backend.Backend) (*vault.Vault, flashcards.Settings, error) {
	v, err := backend.FlashcardVault(b)
	if err != nil {
		return nil, flashcards.Settings{}, err
	}
	settings, _ := flashcards.ParseSettings(v.Settings().Raw)
	if !settings.Enabled {
		return nil, settings, errors.New("Flashcards are off in this vault. Run `zn flashcard enable` to turn them on.")
	}
	return v, settings, nil
}

func cmdFlashcardEnable(_ context.Context, b backend.Backend, args Args) error {
	v, err := backend.FlashcardVault(b)
	if err != nil {
		return err
	}
	info, err := flashcards.Inspect(v)
	if err != nil {
		return err
	}
	if info.PlainNotes > 0 && !args.Bool("adopt") {
		return fmt.Errorf("The folder %s holds %d notes that are not card pages. Run `zn flashcard enable --adopt` to keep them as notes and turn flashcards on.", info.Folder, info.PlainNotes)
	}
	if err := flashcards.Enable(v, args.Bool("adopt")); err != nil {
		return err
	}
	if args.Bool("json") {
		emitJSON(map[string]any{"enabled": true, "folder": info.Folder, "plainNotes": info.PlainNotes})
		return nil
	}
	emitOK("Flashcards are on. The card folder is " + info.Folder + ".")
	return nil
}

func cmdFlashcardDisable(_ context.Context, b backend.Backend, args Args) error {
	v, err := backend.FlashcardVault(b)
	if err != nil {
		return err
	}
	if err := flashcards.Disable(v); err != nil {
		return err
	}
	if args.Bool("json") {
		emitJSON(map[string]any{"enabled": false})
		return nil
	}
	emitOK("Flashcards are off. The cards stay in flashcards/.")
	return nil
}

// flashcardRow is one card in the output of `zn flashcard list --json`.
type flashcardRow struct {
	Path      string              `json:"path"`
	Card      string              `json:"card"`
	Fields    map[string][]string `json:"fields"`
	New       bool                `json:"new"`
	Suspended bool                `json:"suspended"`
	Due       *time.Time          `json:"due"`
}

// flashcardsNow is the clock of the flashcard commands. Tests set it to a
// fixed time.
var flashcardsNow = time.Now

func cmdFlashcardList(_ context.Context, b backend.Backend, args Args) error {
	v, settings, err := flashcardsOnVault(b)
	if err != nil {
		return err
	}
	now := flashcardsNow()
	deck, err := flashcards.Scan(v, settings, now)
	if err != nil {
		return err
	}
	cards := deck.Cards
	if terms := strings.Join(args.Many("filter"), " "); strings.TrimSpace(terms) != "" {
		cards = flashcards.FilterCards(deck, terms)
	}
	rows := []flashcardRow{}
	for _, c := range cards {
		if args.Bool("due") && (!c.HasState || c.Suspended || c.State.Due.After(now)) {
			continue
		}
		row := flashcardRow{Path: c.Path, Card: c.Key, Fields: deck.CardFields(c), New: !c.HasState, Suspended: c.Suspended}
		if c.HasState {
			due := c.State.Due
			row.Due = &due
		}
		rows = append(rows, row)
	}
	if args.Bool("json") {
		emitJSON(rows)
		return nil
	}
	for _, row := range rows {
		when := "new"
		if row.Due != nil {
			when = "due " + row.Due.Local().Format("2006-01-02 15:04")
		}
		emitLine(row.Path + "\t" + row.Card + "\t" + when)
	}
	return nil
}

func cmdFlashcardNew(_ context.Context, b backend.Backend, args Args) error {
	v, _, err := flashcardsOnVault(b)
	if err != nil {
		return err
	}
	kind := args.Str("type")
	if kind == "" {
		kind = "basic"
	}
	switch kind {
	case "basic", "reversed", "cloze":
	default:
		return fmt.Errorf("The card type %q is not known. Use basic, reversed or cloze.", kind)
	}
	draft := flashcards.Draft{Type: kind, Front: args.Str("front"), Back: args.Str("back"), Text: args.Str("text")}
	if draft.Back == "-" {
		draft.Back = ReadStdin()
	}
	for _, raw := range args.Many("field") {
		key, value, ok := strings.Cut(raw, "=")
		if !ok {
			return fmt.Errorf("The field %q has no \"=\". Write the field as key=value.", raw)
		}
		draft.Fields = append(draft.Fields, flashcards.Field{Key: strings.TrimSpace(key), Value: value})
	}
	rel, err := flashcards.Create(v, draft)
	if err != nil {
		return err
	}
	if args.Bool("json") {
		emitJSON(map[string]string{"path": rel})
		return nil
	}
	emitOK("Created " + rel)
	return nil
}
