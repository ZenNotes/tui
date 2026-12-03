package tui

import (
	"strings"

	"github.com/ZenNotes/tui/internal/config"
)

func configPathInfo() (string, string, error) {
	return config.UserDataDir(), config.ConfigTomlPath(), nil
}

// helpLines is the in-app manual: `# ` and `## ` headings, `key<TAB>desc`
// rows, plain prose. A filter keeps sections with a matching line.
func helpLines(a *App, filter string) []string {
	leader := "Space"
	if a.keymap.Binding("vim.leaderPrefix") != "" {
		leader = a.keymap.Binding("vim.leaderPrefix")
	}
	all := []string{
		"# ZenNotes in the terminal",
		"zn tui is ZenNotes without the window: the same vault, notes, tasks, tags, templates and Vim motions,",
		"driven from the keyboard. Every key below assumes Vim mode ([vim] enabled = true in config.toml).",
		"With Vim mode off, use arrows, Enter and Escape to navigate; F2 opens context actions and Ctrl+G opens commands.",
		"",
		"## Layout",
		"Alt chords on macOS\tTerminals send Option as a character unless told otherwise: Ghostty needs macos-option-as-alt = true, iTerm2 \"Esc+\", Terminal.app \"Use Option as Meta\". Every Alt binding also has a leader or Ctrl+W form.",
		"Alt+H / Alt+L\tFocus the sidebar, panes and side panel left or right",
		"Alt+J / Alt+K\tFocus the pane below or above",
		"Ctrl+B\tShow or hide the sidebar",
		"Alt+.\tZen mode (editor only)",
		"Alt+1 … Alt+9\tJump to tab N",
		"Alt+E / Alt+S / Alt+P\tEditor, split (editor + preview) or preview mode for the tab",
		"[terminal] view_mode_field\tOff by default. A frontmatter field (view-mode is a good name) whose value edit, split or preview sets the mode of a note opened in a new tab; [terminal.view_mode_rules] \"key=value\" = \"mode\" does the same for any field (the field wins). A new note opens in edit; a restored tab and :ref keep theirs",
		"Alt+Z\tToggle word wrap",
		"Alt+Left / Alt+Right\tBack and forward through the jump list",
		"Ctrl+P\tSearch notes (Enter opens; with no match Enter creates the note; Ctrl+D trashes the selected one)",
		"Ctrl+N\tNew note in the current folder",
		"Ctrl+S\tSave now (notes autosave a moment after you stop typing)",
		"[terminal] autosave\tOn by default. false writes a note only when you save it (:w, Ctrl+S); :q and :qa ask before dropping unsaved edits, and :q! or :qa! discards them",
		"Ctrl+C\tEscape in insert or visual mode; quits from normal mode after saving",
		"Ctrl+Z\tSuspend to the shell; fg returns",
		"?\tIn lists and views: the keys of that surface, following your [keymaps] overrides",
		"",
		"## Leader (" + leader + ")",
		leader + " f\tSearch notes",
		leader + " s t\tSearch vault text (full text, all notes)",
		leader + " o\tOpen buffers and recent notes",
		leader + " e\tToggle sidebar",
		leader + " p\tOutline panel",
		leader + " c\tCalendar panel",
		leader + " l f / y / s\tNote actions: format, copy as Markdown, toggle favorite",
		leader + " l r / m / d / a\tRename, move, trash, archive the note",
		leader + " l c / o\tCopy the note link, open the note in the desktop app",
		leader + " l e\tEdit the note in $EDITOR at the cursor line, reload on return (also :editor)",
		leader + " q\tQuick capture (first line becomes the title, Ctrl+S files it under Quick Notes)",
		leader + " t / i\tNew note from a template, insert a template",
		leader + " d / w / m\tToday's daily note, this week's, this month's",
		leader + " h\tHint mode: labels over links and rows, type a label to jump",
		leader + " z p / s / e / v\tView: preview mode, split mode, editor mode, toggle editor and preview (also Alt+P / Alt+S / Alt+E, :tp)",
		leader + " z w / n / z / t\tView: word wrap, line numbers, zen mode, theme",
		leader + " x\tTasks",
		leader + " n\tNew note",
		leader + " ;\tCommand palette (every ex command, searchable)",
		leader + " ?\tThis manual",
		"Leader hints appear immediately; timed expires the sequence, sticky keeps it open (vim.which_key_hint_mode).",
		"",
		"## Editor: motions",
		"h j k l w b e W B E 0 ^ $\tThe usual",
		"gg G { } ( ) H M L\tFile, paragraph, sentence and screen motions",
		"f t F T ; ,\tFind a character on the line",
		"% * # n N / ?\tMatching bracket, word search, pattern search (with incremental highlight)",
		"]] [[ ][ []\tNext and previous Markdown heading",
		"Ctrl+D Ctrl+U Ctrl+F Ctrl+B Ctrl+E Ctrl+Y zt zz zb\tScrolling",
		"Ctrl+O Ctrl+I\tJump list, across notes too",
		"gj gk\tMove by display row when a line wraps",
		"$ $\tOn a wrapped line, $ ends the visible row and a second $ reaches the line end",
		"",
		"## Editor: operators and text objects",
		"d c y > < gu gU g~ = J gq\tOperators; double them for a line (dd, cc, yy, >>)",
		"iw aw iW aW is as ip ap\tWord, sentence and paragraph objects",
		"i( a( i[ a[ i{ a{ i< a< i\" a\" i' a' i` a`\tBracket and quote objects",
		"it at\tTag objects (HTML in notes)",
		"il al\tThe current list item",
		"x X s S r R ~\tCharacter edits",
		"i a I A o O\tEnter insert mode; o continues a list or checkbox",
		"u Ctrl+R .\tUndo, redo, repeat",
		"\"a … \"+ … \"_\tNamed, clipboard and black-hole registers",
		"Space y Space P\tCopy the selection — the line when nothing is selected — to the system clipboard; paste the clipboard after the cursor",
		"qa … q @a @@\tRecord and replay macros",
		"ma 'a `a ''\tMarks",
		"Ctrl+A Ctrl+X\tIncrement or decrement the number under the cursor",
		"v V Ctrl+V gv o\tCharacter, line and block visual modes; block insert with I and A",
		"",
		"## Editor: Markdown",
		"Ctrl+L\tToggle the checkbox on the line (also in insert mode)",
		"gd\tFollow the link under the cursor (wikilink, Markdown link or URL); missing notes are created on confirm",
		"gx\tOpen the URL under the cursor in the browser",
		"gy\tCopy the link under the cursor",
		"zc zo za zM zR\tFold and unfold headings",
		"Ctrl+Q / gqip\tReflow the paragraph",
		"Enter in a list\tContinues the list or checkbox; Enter on an empty item ends it",
		"Tab / Shift+Tab in a list\tIndent or outdent the item",
		"jk\tLeaves insert mode (vim.insert_escape in config.toml)",
		"Auto-pairs, `->` to → and other text replacements follow the editor preferences.",
		"",
		"## Ex commands",
		":qa\tSave all notes and quit ZenNotes",
		":q :bd\tClose the current tab; closing the last tab quits",
		":w :wa :wq :x\tSave, save all, or save and close the current tab",
		":e <note> :new <title> :vs :sp :only\tOpen, create, split",
		":bn :bp ]b [b gt gT\tNext and previous tab, from any view or panel; the calendars keep [ ] for the month and the Kanban board keeps g for its grouping",
		":pin :tabmove -1|+1|first|last\tPin or unpin the tab (pinned tabs sit first and survive :tabonly); reorder tabs",
		":link, or [[ in insert mode\tPick a note and insert a wikilink to it",
		"# and a letter in insert mode\tOffers the vault's tags under the cursor, most used first, as the desktop app does; inside a frontmatter tags: value it completes bare tags. Ctrl+N / Ctrl+P or ↑↓ move, Enter / Tab / Ctrl+Y accept, Ctrl+E dismisses, typing narrows",
		"Ctrl+X Ctrl+O in insert mode\tThe same tag menu on demand (Vim's omni completion; Ctrl+X Ctrl+] and Ctrl+Space also open it): every tag when nothing is typed yet, and a plain word becomes #tag",
		":s/x/y/g :%s :g/pat/d :v :sort :norm\tSubstitute, global, sort and normal, with ranges",
		":move inbox/Work :mv archive\tMove the note to a folder",
		":rename <title> :trashnote :archive :restore :duplicate :favorite\tNote actions",
		":tasks :tags :trash :quick :archived :home :help :settings\tOpen a view",
		":daily [date] :weekly :monthly\tPeriodic notes (yesterday, tomorrow, +2, 2026-03-01)",
		":template <name> :insert <name>\tTemplates",
		":newtask <text> :filter <query>\tTasks",
		":outline :connections :calendar :closepanel :sidebar :zen\tPanels",
		":editmode :splitmode :previewmode\tTab view mode (a manual switch always wins over the note's frontmatter view mode)",
		":fold :unfold :foldall :unfoldall :format :wrap :nu :theme :vim\tEditor state",
		":db <name> :dbnew <name>\tDatabases",
		":bind <id> <keys> :unbind <id> :keymaps\tPersistent keymaps; select an action in :keymaps to change its binding",
		":config :reloadconfig\tEdit config.toml externally or reload it; :settings offers searchable controls; external changes load within a second",
		":comments\tAnchored threads: read, reply, resolve/reopen, edit/delete and jump to source; Enter → Read full thread scrolls long replies",
		":files :assets\tAttachments: import, copy/insert links, usage, sort/filter, open, rename/update references, trash/restore",
		":templates\tTemplate manager: preview, edit body/metadata, duplicate, delete/reset a built-in override",
		":complete :table :formatting\tTag/callout/fence completion, table rows/columns/alignment, formatting actions; Ctrl+Space completes in insert mode",
		":bulk :mark\tMark notes and apply open/move/archive/trash/restore; Ctrl+Space marks rows, Shift+Up/Down extends; folder marks include their notes",
		":filters :savefilter :boardoptions\tShared saved task queries; board grouping/root, column labels and card order",
		":conflict\tResolve external edits: reload, keep local, keep both (the external version as a new note), or save a copy; pending/failed saves keep edits recoverable",
		":vault [name|path] :server [name|url] :local\tSwitch vaults and servers in place; the picker lists what zn and the desktop app know and can add a folder or connect to a server (the token prompt is masked and the token is stored); the vault you switch to becomes the default for the next launch",
		":rollover\tMove the newest earlier daily note's open tasks into today's note and open it",
		":forward :inprogress :cancel\tThe task under the cursor: forward it to today's note, mark it [/], mark it [-]",
		":taskfile [folder]\tA new task note (a note tagged task) in a folder",
		":copypath [abs] :reveal [vault]\tCopy the note's (or the selected folder's) path; show it in the file manager",
		":tabcloseright :tabmenu :ref\tClose the tabs to the right; the active tab's menu; pin the note as a reference in a preview split",
		":unarchive :purge :assets\tBring a note back from the archive; delete a trashed note for good; the attachment files",
		":notesort <order> :donestyle <style> :whichkey :tabs :quickdate :template save|builtins :sidebar tags\tSidebar sort, completed-task style, leader hints, the tab strip, dated quick-note titles, templates, the tags section",
		":website :discord :github :releases :issue\tZenNotes on the web",
		":commands\tThe command palette, with every command the desktop palette has that works in a terminal",
		"Tab / Shift+Tab on the : line\tCycle completions of the command, then of its argument (note titles, folders, styles, templates, views…); ↑↓ recall history",
		"",
		"## Home",
		"j k Enter\tMove through today's note, tasks, recent notes, the week strip, favorites and tags; Enter opens",
		"x\tToggle the selected task",
		"h l\tOn the week strip: pick a day; Enter opens or creates its daily note",
		"",
		"## Sidebar",
		"j k gg G Ctrl+D Ctrl+U\tMove",
		"Enter / l / o\tOpen a note or view; open or toggle a folder",
		"h\tCollapse the folder, or jump to its parent",
		"n / N\tNew note or new folder in the selected folder",
		"r / x / s\tRename, trash (or delete a folder), toggle favorite",
		"m\tContext menu with every action",
		"/\tSearch notes",
		"Esc\tBack to the editor",
		"",
		"## Mouse",
		"click\tFocus and select; double click opens a note, toggles a task, or edits a cell",
		"right click\tThe same menu as m: notes, tasks, tabs, tags",
		"wheel\tScroll the surface under the pointer",
		"drag\tSelect text in the editor (visual mode); drag the sidebar edge or a split divider to resize",
		"Ctrl+click\tFollow the link under the pointer",
		":mouse\tToggle mouse support; off hands selection back to the terminal (Shift or Option also bypass it)",
		"",
		"## Themes and styles",
		"[appearance] in config.toml\tzn draws with the color scheme the desktop app is set to: theme_family, theme_mode and theme_id, custom themes under themes/ and the Quick tweaks colors included",
		":theme dark | light | auto\tMode for this session; auto follows the terminal background. :theme alone flips dark and light within the family",
		":theme <family|id>\tSwitch for this session: a family (apple, gruvbox, catppuccin, github, solarized, one, nord, tokyo-night, kanagawa, black-metal, rose-pine), a variant such as catppuccin-mocha, or a custom theme by folder name. Tab completes",
		":themes (or :colorscheme)\tPick a color scheme from a list that previews each one; Esc puts the old one back",
		"[terminal] theme\tA theme for zn alone, when the terminal should not match the desktop app",
		":style <name|path|zen>\tReading view style: auto (zennotes, matches the palette), dark, light, dracula, tokyo-night, pink, ascii, notty, a Glamour JSON file, or the built-in zen renderer",
		"[terminal] preview_style\tThe same setting in config.toml, next to mouse = true|false",
		"[terminal] math\tEngine for display math: typst (default) or latex. latex runs TeX on this computer, which zn does not include: install pdftex (TeX Live, MacTeX or MiKTeX) and pdftocairo (poppler) yourself; zn doctor prints the commands for your system. It renders $$, \\[ \\], align and tikzpicture blocks and ```tikz fences, with packages from preamble.tex next to config.toml. Leave latex off for vaults you do not trust: a note can show any file you can read",
		"[terminal] render_timeout\tSeconds one diagram or math render may take (default 10); render_concurrency caps how many run at once (default 2, after a restart)",
		"",
		"## Preview mode",
		"Esc / q / i / Ctrl+E\tBack to the editor (i lands on the line under the cursor); Space z e, :editmode and Alt+E do the same",
		"Embeds\tPictures paint inline in Kitty and Ghostty ([terminal] images in config.toml; tmux needs allow-passthrough on); PDF, audio, video, drawings, files and YouTube or Vimeo links are cards, Enter opens them; ![[Note]] renders the note inline; mermaid blocks draw as text, or as pictures with mmdc installed; $$ math renders through typst when installed, or through latex with [terminal] math = \"latex\"",
		"j k gg G Ctrl+D Ctrl+U Ctrl+F PgDn PgUp\tScroll; the highlighted row moves with the view, and at the top and bottom of the note it moves on its own",
		"Enter / gd\tFollow the link on the highlighted row",
		"Space z f / :frontmatter\tOpen or close the note's frontmatter. [terminal] preview_frontmatter = raw | collapsed | hidden sets how every note starts (:frontmatter collapsed sets it from here): collapsed is one row, ▸ 15 fields, and Enter on that row opens it",
		"x\tToggle the task on the highlighted row",
		"i / e\tEdit at that line",
		"",
		"## Tasks",
		"Open it\t:tasks, Space x, or the Tasks row in the sidebar; :tasks kanban, :kanban, Space k and the sidebar's kanban row open the board, :taskcalendar (or the calendar row) the calendar",
		"v\tCycle list, board and calendar",
		"x / Enter\tToggle done; open the task's note at its line",
		"p d w c /\tPriority, due date, waiting, cancelled, in progress",
		"e s < >\tEdit text, set a field, shift the due date by a day",
		"J K\tMove the task up or down inside its note (list in note order)",
		"O / :order\tList order: note order or priority (high first in each group); shared with the desktop's Order menu via tasks_list_order",
		"n f F A\tNew task in the daily note, filter, clear the filter, include archived",
		"m\tTask menu (includes forward to today's daily note)",
		"Board: h l j k\tMove between columns and cards; H L move the card; g cycles the grouping",
		"Board: B e\tHide or show the columns with no cards ([terminal] kanban_hide_empty_columns); H L still move a card into a hidden column, which then appears",
		"Board: B l / B c\tLet card titles wrap over 1, 2 or 3 lines (kanban_card_title_lines); choose frontmatter fields to list on each card, such as owner, sprint (kanban_card_fields). A task note's card is one line: its name is not repeated",
		"Calendar: h j k l [ ] t\tMove days and months, t is today; Esc cycles month, week and day; Enter and Tab move focus to the day's tasks and the No-date strip; o opens the daily note",
		"Calendar task: T @\tMove the focused task to today; pick its due date from a menu",
		"Week and day: j k\tScroll a busy day's column",
		"Filter syntax\tDesktop substring matching: task/note text, !high, #tag, @field:value. Terminal operators require where:, e.g. where: is:open due:today -meeting",
		"Board status\tToday / Upcoming / No due date / In progress / Waiting / Done; custom status uses field:status. Folder boards do not move cards between folders.",
		"F2 / :boardoptions\tView actions, saved filters, grouping, folder root, labels and persistent card order",
		"",
		"## Tags",
		"Tab\tSelect or deselect the tag (multi-select)",
		"a / c\tMatch any or all of the selected tags; clear the selection",
		"l / h / Enter\tMove between the tag list and the notes; open the note",
		"r / x\tRename or remove the tag in every note",
		"",
		"## Quick Notes, Archive, Trash",
		"n\tNew quick note (Quick Notes)",
		"u\tUnarchive (Archive)",
		"r / x / E\tRestore, delete permanently, empty the trash (Trash)",
		"",
		"## Databases",
		"Any .base folder, and any loose .csv file, is a database; a loose file keeps its schema in <name>.csv.base.json and gains record pages once converted to a folder (:dbconvert).",
		"h j k l 0 $ gg G\tMove between cells",
		"i / Enter\tEdit the cell, type-aware: pickers for select, multi-select and note links (Tab toggles, Enter commits), toggles a checkbox, date shorthand for dates",
		"[[ in a text cell\tLink a note from the cell",
		"x / Ctrl+A / Esc\tSelect the row, select every row, clear the selection",
		"a / dd / D\tAdd a row (in a view that shows picked rows, it joins them); delete the selected rows (or the current one); duplicate the row",
		"m\tRow menu: open page, duplicate, delete, copy as CSV",
		"o\tOpen (or create) the record's page; Ctrl+O comes back",
		"k (into the header) / Esc\tEnter and leave the header row",
		"header: i / t / H / L / x / dd / a\tRename, change the type, move left or right, hide, delete, add a field",
		"header: s\tSort by the column (asc, desc, clear), saved into the view",
		"f\tFilters of the view: add, remove, match all or any",
		"V\tViews: switch, new table, new board, rename, delete",
		"board: h l j k / H L / a / A / gb / < >\tMove between cards; move the card to the next column; add a card; add a column; change the group-by field; reorder columns",
		"C\tOn a select cell, a board column, or a select field's header: color the option",
		"yy\tCopy the selected rows (or the current one) as CSV",
		"R\tRaw CSV toggle",
		"",
		"## Panes",
		"Ctrl+W v / s\tSplit right or down",
		"Ctrl+W h j k l\tFocus a neighbor",
		"Ctrl+W q / o / w\tClose the tab, keep only this pane, cycle panes",
		"Ctrl+W < > =\tResize, equalize",
		"",
		"## Configuration",
		"~/.config/zennotes/config.toml\tShared with the desktop app: [vim], [editor], [appearance], [view], [keymaps], [text_replacements]",
		".zennotes/vault.json\tVault settings: system folders, periodic notes, favorites, task exclusions",
		"ZENNOTES_VAULT / ZENNOTES_SERVER / ZENNOTES_REMOTE_TOKEN\tPick a vault or server without flags",
		"ZENNOTES_REMOTE_HEADERS\tExtra headers for a server behind an access gateway, one \"Name: value\" per line",
		"zn tui --vault <name|path>\tOpen a specific vault; --server <name|url> opens a self-hosted server",
		"",
		"## Not in the terminal",
		"Workflows, Atlas, sharing, cloud sync, Harper grammar checks and image resizing stay in the desktop app. Optional terminal renderers handle math/diagrams.",
		"Space l o hands the current note to the desktop app when it is installed.",
	}
	all = append(all, helixHelpLines...)
	if strings.TrimSpace(filter) == "" {
		return all
	}
	q := strings.ToLower(filter)
	out := []string{}
	section := []string{}
	keep := false
	flush := func() {
		if keep {
			out = append(out, section...)
			out = append(out, "")
		}
		section = nil
		keep = false
	}
	for _, line := range all {
		if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "# ") {
			flush()
		}
		if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "# ") {
			section = append(section, line)
			if strings.Contains(strings.ToLower(line), q) {
				keep = true
			}
			continue
		}
		if strings.Contains(strings.ToLower(line), q) {
			keep = true
			section = append(section, line)
		}
	}
	flush()
	if len(out) == 0 {
		return []string{"No manual entry matches \"" + filter + "\""}
	}
	return out
}
