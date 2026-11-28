# Flashcards

Flashcards are off by default. A vault that does not use them shows only one
row in `:settings`. Turn them on in one of these ways:

- Use the Flashcards row in `:settings`.
- Run `:flashcards enable` in the app.
- Run `zn flashcard enable` in a shell.

`flashcards/` is the card folder. It sits next to `archive/`. If it holds notes
that are not card pages, zn asks first. `zn flashcard enable --adopt` answers
yes: zn keeps those notes as notes. Card pages stay out of the notes tree,
search, tags and Tasks.

## Card pages

A card page is a note with a `flashcard:` key in its frontmatter. The value is
the card type: `basic`, `reversed` or `cloze`. In a `basic` page the front is
the text above a line that holds only `?`, and the back is the text below it.
A `reversed` page makes two cards: front to back, and back to front. A `cloze`
page has no `?` line. It has marks in its text:

```text
{{c1::text}}
{{c1::text::hint}}
```

Each number (`c1`, `c2`) makes one card. The card hides the marked text and
shows the hint. The same number in more than one mark hides all of them in one
card.

An example of a `basic` page:

```markdown
---
flashcard: basic
field: thermodynamics
level: [exam, basics]
---
What is the unit of entropy?
?
Joule per kelvin.
```

## Make a card

Make a card with `:flashcard new`, or with `Move to flashcards` in the note
actions. The popup has three steps: Type, Content and Fields. `Ctrl+S` saves
the card. `Ctrl+E` saves it and opens the page in the editor. In the Content
step of a `cloze` card, press `C` in visual mode to make a cloze from the
selection (`Make cloze`). The popup uses the next free number.

## Fields and groups

A field is a frontmatter key with a value, for example
`field: thermodynamics`. Fields group and filter the cards. The list shows
groups. Press `c` to choose the group key: the default is `field`, and
`folder` is also available. In the filter, write `key:value` terms. A term
`-key:value` removes the cards that match.

## Keys

List keys (the defaults):

- `n` new card, `c` group key, `/` filter, `s` sort order.
- `Enter` open the card or fold the group, `e` edit, `d` move to the trash.
- `r` review the group or the filter.

Review keys (the defaults):

- `Space` shows the back.
- `1`, `2`, `3`, `4` grade the card Again, Hard, Good or Easy.
- `u` undoes the last grade. `e` edits the card.

Each key has an id that starts with `flashcards.` (for example
`flashcards.reviewGood`). Change a key with `[keymaps]` in `config.toml`;
`:keymaps` lists the ids. The help (`:help`) shows the keys that are in use.

## Command line

The CLI has four commands. They show in `zn help` only when the vault is local
and has flashcards on:

```bash
zn flashcard enable [--adopt]
zn flashcard disable
zn flashcard list [--due] [--filter <terms>] [--json]
zn flashcard new --type basic|reversed|cloze --front <t> --back <t>|- --text <t> --field key=value
```

## State and settings

The state of each page is in `.zennotes/flashcards/<id>.json`. The `flashcard-id`
key in the page names the file. The file holds the schedule and a log of the
last 20 reviews of each card. zn removes the state of a page that is gone after
30 days.

The schedule is FSRS, from go-fsrs v4. The vault settings (`.zennotes/vault.json`,
object `flashcards`) hold `groupBy`, `newPerDay`, `reviewsPerDay`,
`dayStartHour` and the `fsrs.*` values `desiredRetention`,
`maximumIntervalDays`, `weights`, `learningSteps` and `relearningSteps`. The
Settings view shows them when flashcards are on.

When you turn flashcards off, zn keeps the folder, the pages and the state. The
cards are not shown, and they come back when you turn flashcards on again.
Flashcards need a local vault. A server vault does not support them.
