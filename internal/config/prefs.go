package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

// Prefs is the slice of the portable preferences the CLI and the terminal UI
// honor. Defaults match the desktop's PORTABLE_DEFAULTS; a missing file or
// key keeps the default.
type Prefs struct {
	VimWrappedLineMotions string
	IgnoredKeys           []string
	VimMode               bool
	VimInsertEscape       string
	VimYankToClipboard    bool
	Motions               string         // vim or helix: the editing engine (prefs_helix.go)
	HelixKeys             map[string]any // [keys] tables for the helix engine (prefs_helix.go)
	WhichKeyHints         bool
	WhichKeyHintMode      string
	WhichKeyHintTimeoutMs int

	SyncTitleHeadingOnRename bool
	EditorTabSize            int
	EditorScrollOff          int
	WordWrap                 bool
	DefaultPaneMode          string
	LineNumberMode           string
	CompletedTaskStyle       string
	TimeFormat               string
	AutoPairs                bool
	AutoPairQuotesInProse    bool
	TabsEnabled              bool
	WrapTabs                 bool
	RetainViewMode           bool
	MarkdownSnippets         bool
	HideBuiltinTemplates     bool
	TextReplacementsEnabled  bool
	TextReplacements         map[string]string

	// ThemeFamily, ThemeMode and ThemeID are the desktop's theme selection;
	// ThemeTweaks its Quick tweaks (accent and syntax hues, by slug).
	ThemeFamily    string
	ThemeMode      string
	ThemeID        string
	ThemeTweaks    map[string]string
	UnifiedSidebar bool

	NoteSortOrder           string
	GroupByKind             bool
	NestedTags              bool
	QuickNoteDateTitle      bool
	QuickNoteTitlePrefix    string
	CalendarWeekStart       string
	CalendarShowWeekNumbers bool
	TasksViewMode           string
	TasksListOrder          string // note | priority: the desktop's Order menu above the Tasks list (#989)
	ShowArchivedTasks       bool
	KanbanGroupBy           string
	KanbanFolderRoot        string
	SavedTaskFilters        map[string]string
	KanbanStatuses          []string
	KanbanColumnTitles      map[string]string
	SystemFolderLabels      map[string]string
	WorkflowsEnabled        bool
	AtlasEnabled            bool
	OneLineEnabled          bool

	KeymapOverrides map[string]string

	// Terminal-only preferences, from [terminal] in config.toml. The desktop
	// app ignores the table.
	TerminalMouse bool
	// Autosave writes notes shortly after typing stops and when they close.
	// Off, a note reaches the disk only when saved by name, such as with :w.
	Autosave     bool
	PreviewStyle string
	// TerminalImages is auto, kitty or off: whether the preview paints
	// pictures with the Kitty graphics protocol.
	TerminalImages string
	// TerminalTheme names a theme for zn alone: a family, a theme id or a
	// custom theme. Empty follows the desktop's [appearance] selection.
	TerminalTheme string
	// TerminalMath is typst or latex: the engine for display math. Anything
	// else loads as typst; zn doctor reports it.
	TerminalMath string
	// TerminalViewModeField names the frontmatter field that picks a note's
	// pane mode when it opens in a new tab. Empty turns the feature off.
	TerminalViewModeField string
	// ViewModeRules maps "<key>=<value>" to a pane mode, from
	// [terminal.view_mode_rules]. Entries are raw; see ViewModeRuleEntries.
	ViewModeRules map[string]string
	// RenderTimeout (seconds) bounds one external render; RenderConcurrency
	// caps how many run at once. Non-positive values load as the defaults.
	RenderTimeout     int
	RenderConcurrency int
	// KanbanHideEmptyColumns leaves a Tasks board column off the screen while
	// it holds no card. The column still exists: a card can be moved into it.
	KanbanHideEmptyColumns bool
	// KanbanCardTitleLines is how many rows a board card's title may wrap
	// over, 1 to 3. Anything else loads as 1.
	KanbanCardTitleLines int
	// KanbanCardFields names the frontmatter fields a board card lists under
	// its title, lower-cased, in the order written.
	KanbanCardFields []string
	// PreviewFrontmatter is raw, collapsed or hidden: how the preview shows a
	// note's frontmatter. Anything else loads as raw.
	PreviewFrontmatter string
}

// DefaultPrefs are the shipped defaults.
func DefaultPrefs() Prefs {
	return Prefs{
		VimMode:                  true,
		Motions:                  "vim",
		VimWrappedLineMotions:    "display",
		TabsEnabled:              true,
		SavedTaskFilters:         map[string]string{},
		WhichKeyHints:            true,
		WhichKeyHintMode:         "timed",
		WhichKeyHintTimeoutMs:    900,
		SyncTitleHeadingOnRename: true,
		EditorTabSize:            4,
		EditorScrollOff:          0,
		WordWrap:                 true,
		DefaultPaneMode:          "edit",
		LineNumberMode:           "off",
		CompletedTaskStyle:       "none",
		TimeFormat:               "24h",
		AutoPairs:                true,
		MarkdownSnippets:         true,
		TextReplacementsEnabled:  true,
		TextReplacements:         map[string]string{"->": "→"},
		ThemeFamily:              "gruvbox",
		ThemeMode:                "dark",
		ThemeID:                  "dark-hard",
		ThemeTweaks:              map[string]string{},
		PreviewStyle:             "auto",
		TerminalMouse:            true,
		Autosave:                 true,
		TerminalMath:             "typst",
		ViewModeRules:            map[string]string{},
		RenderTimeout:            10,
		RenderConcurrency:        2,
		KanbanCardTitleLines:     1,
		KanbanCardFields:         []string{},
		PreviewFrontmatter:       "raw",
		UnifiedSidebar:           true,
		NoteSortOrder:            "none",
		GroupByKind:              true,
		NestedTags:               true,
		QuickNoteTitlePrefix:     "Quick Note",
		CalendarWeekStart:        "monday",
		CalendarShowWeekNumbers:  true,
		TasksViewMode:            "list",
		TasksListOrder:           "note",
		KanbanGroupBy:            "status",
		KanbanStatuses:           []string{},
		KanbanColumnTitles:       map[string]string{},
		SystemFolderLabels:       map[string]string{},
		AtlasEnabled:             true,
		KeymapOverrides:          map[string]string{},
	}
}

// LoadPrefs reads config.toml. A missing file is not an error: the defaults
// come back, with the path the file would live at.
func LoadPrefs() (Prefs, string, error) {
	prefs := DefaultPrefs()
	path := ConfigTomlPath()
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return prefs, path, nil
		}
		return prefs, path, err
	}
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return prefs, path, err
	}
	if err := validateKnownValues(doc, false); err != nil {
		return prefs, path, err
	}
	applyPrefs(&prefs, doc)
	applyHelixPrefs(&prefs, doc)
	return prefs, path, nil
}

func applyPrefs(p *Prefs, doc map[string]any) {
	section := func(name string) map[string]any {
		m, _ := doc[name].(map[string]any)
		return m
	}
	vim := section("vim")
	setBool(vim, "enabled", &p.VimMode)
	setString(vim, "wrapped_line_motions", &p.VimWrappedLineMotions)
	setString(vim, "insert_escape", &p.VimInsertEscape)
	setBool(vim, "yank_to_clipboard", &p.VimYankToClipboard)
	setBool(vim, "which_key_hints", &p.WhichKeyHints)
	setString(vim, "which_key_hint_mode", &p.WhichKeyHintMode)
	setInt(vim, "which_key_hint_timeout_ms", &p.WhichKeyHintTimeoutMs)

	editor := section("editor")
	setBool(editor, "sync_title_heading_on_rename", &p.SyncTitleHeadingOnRename)
	setInt(editor, "tab_size", &p.EditorTabSize)
	setInt(editor, "scroll_off", &p.EditorScrollOff)
	setBool(editor, "word_wrap", &p.WordWrap)
	setString(editor, "default_view_mode", &p.DefaultPaneMode)
	setString(editor, "line_number_mode", &p.LineNumberMode)
	setString(editor, "completed_task_style", &p.CompletedTaskStyle)
	setString(editor, "time_format", &p.TimeFormat)
	setBool(editor, "auto_pairs", &p.AutoPairs)
	setBool(editor, "auto_pair_quotes_in_prose", &p.AutoPairQuotesInProse)
	setBool(editor, "tabs_enabled", &p.TabsEnabled)
	setBool(editor, "wrap_tabs", &p.WrapTabs)
	setBool(editor, "keep_view_mode_across_notes", &p.RetainViewMode)
	if list, ok := editor["ignored_keys"].([]any); ok {
		for _, v := range list {
			if key, ok := v.(string); ok {
				p.IgnoredKeys = append(p.IgnoredKeys, key)
			}
		}
	}
	setBool(editor, "markdown_snippets", &p.MarkdownSnippets)
	setBool(editor, "hide_builtin_templates", &p.HideBuiltinTemplates)
	setBool(editor, "text_replacements_enabled", &p.TextReplacementsEnabled)

	appearance := section("appearance")
	setString(appearance, "theme_family", &p.ThemeFamily)
	setString(appearance, "theme_mode", &p.ThemeMode)
	setString(appearance, "theme_id", &p.ThemeID)
	setBool(appearance, "unified_sidebar", &p.UnifiedSidebar)

	view := section("view")
	setString(view, "note_sort_order", &p.NoteSortOrder)
	setBool(view, "group_by_kind", &p.GroupByKind)
	setBool(view, "nested_tags", &p.NestedTags)
	setBool(view, "quick_note_date_title", &p.QuickNoteDateTitle)
	setString(view, "quick_note_title_prefix", &p.QuickNoteTitlePrefix)
	setString(view, "calendar_week_start", &p.CalendarWeekStart)
	setBool(view, "calendar_show_week_numbers", &p.CalendarShowWeekNumbers)
	setString(view, "tasks_view_mode", &p.TasksViewMode)
	setString(view, "tasks_list_order", &p.TasksListOrder)
	if p.TasksListOrder != "priority" {
		p.TasksListOrder = "note"
	}
	setBool(view, "show_archived_tasks", &p.ShowArchivedTasks)
	setString(view, "kanban_group_by", &p.KanbanGroupBy)
	setString(view, "kanban_folder_root", &p.KanbanFolderRoot)
	p.SavedTaskFilters = mergeStringTable(map[string]string{}, section("saved_filters"))
	setBool(view, "workflows_enabled", &p.WorkflowsEnabled)
	setBool(view, "atlas_enabled", &p.AtlasEnabled)
	setBool(view, "one_line_enabled", &p.OneLineEnabled)
	if list, ok := view["kanban_statuses"].([]any); ok {
		p.KanbanStatuses = []string{}
		for _, e := range list {
			if s, ok := e.(string); ok && strings.TrimSpace(s) != "" {
				p.KanbanStatuses = append(p.KanbanStatuses, strings.TrimSpace(s))
			}
		}
	}
	terminal := section("terminal")
	setBool(terminal, "mouse", &p.TerminalMouse)
	setBool(terminal, "autosave", &p.Autosave)
	setString(terminal, "preview_style", &p.PreviewStyle)
	setString(terminal, "images", &p.TerminalImages)
	setString(terminal, "theme", &p.TerminalTheme)
	setString(terminal, "math", &p.TerminalMath)
	setString(terminal, "view_mode_field", &p.TerminalViewModeField)
	if rules, ok := terminal["view_mode_rules"].(map[string]any); ok {
		p.ViewModeRules = map[string]string{}
		for k, v := range rules {
			// A mode that is not a string is kept as text, so the rule is
			// listed as invalid and can be removed instead of vanishing.
			s, isString := v.(string)
			if !isString {
				s = fmt.Sprint(v)
			}
			p.ViewModeRules[k] = s
		}
	}
	setInt(terminal, "render_timeout", &p.RenderTimeout)
	setInt(terminal, "render_concurrency", &p.RenderConcurrency)
	setBool(terminal, "kanban_hide_empty_columns", &p.KanbanHideEmptyColumns)
	setInt(terminal, "kanban_card_title_lines", &p.KanbanCardTitleLines)
	if list, ok := terminal["kanban_card_fields"].([]any); ok {
		p.KanbanCardFields = []string{}
		seen := map[string]bool{}
		for _, e := range list {
			s, _ := e.(string)
			if s = strings.ToLower(strings.TrimSpace(s)); s != "" && !seen[s] {
				seen[s] = true
				p.KanbanCardFields = append(p.KanbanCardFields, s)
			}
		}
	}
	setString(terminal, "preview_frontmatter", &p.PreviewFrontmatter)
	if p.KanbanCardTitleLines < 1 || p.KanbanCardTitleLines > 3 {
		p.KanbanCardTitleLines = 1
	}
	switch p.PreviewFrontmatter = strings.ToLower(strings.TrimSpace(p.PreviewFrontmatter)); p.PreviewFrontmatter {
	case "collapsed", "hidden":
	default:
		p.PreviewFrontmatter = "raw"
	}
	if strings.TrimSpace(p.PreviewStyle) == "" {
		p.PreviewStyle = "auto"
	}
	if strings.EqualFold(strings.TrimSpace(p.TerminalMath), "latex") {
		p.TerminalMath = "latex"
	} else {
		p.TerminalMath = "typst"
	}
	if p.RenderTimeout <= 0 {
		p.RenderTimeout = 10
	}
	if p.RenderConcurrency <= 0 {
		p.RenderConcurrency = 2
	}

	p.KeymapOverrides = mergeStringTable(p.KeymapOverrides, section("keymaps"))
	p.SystemFolderLabels = mergeStringTable(p.SystemFolderLabels, section("folder_labels"))
	p.KanbanColumnTitles = mergeStringTable(p.KanbanColumnTitles, section("kanban_column_titles"))
	p.ThemeTweaks = mergeStringTable(p.ThemeTweaks, section("tweaks"))
	if table := section("text_replacements"); table != nil {
		p.TextReplacements = mergeStringTable(map[string]string{}, table)
	}
	if p.WhichKeyHintMode == "instant" {
		p.WhichKeyHintMode = "sticky"
	}
	if p.WhichKeyHintMode != "sticky" {
		p.WhichKeyHintMode = "timed"
	}
	p.WhichKeyHintTimeoutMs = max(400, min(3000, p.WhichKeyHintTimeoutMs))
	if p.EditorTabSize < 1 || p.EditorTabSize > 8 {
		p.EditorTabSize = 4
	}
	if p.EditorScrollOff < 0 {
		p.EditorScrollOff = 0
	}
}

func mergeStringTable(base map[string]string, table map[string]any) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range table {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out
}

func setBool(m map[string]any, key string, dst *bool) {
	if v, ok := m[key].(bool); ok {
		*dst = v
	}
}

func setString(m map[string]any, key string, dst *string) {
	if v, ok := m[key].(string); ok {
		*dst = v
	}
}

func setInt(m map[string]any, key string, dst *int) {
	switch v := m[key].(type) {
	case int64:
		*dst = int(v)
	case float64:
		*dst = int(v)
	case int:
		*dst = v
	}
}

// DefaultConfigTOML is the commented starter file `zn config` writes when
// no config.toml exists yet. Every key matches the desktop app's names.
const DefaultConfigTOML = `# ZenNotes portable preferences. Shared by the desktop app and zn.

[vim]
enabled = true
motions = "vim" # or "helix": select first, then act
insert_escape = "jk"
yank_to_clipboard = true
which_key_hints = true
which_key_hint_mode = "timed"
which_key_hint_timeout_ms = 900

[editor]
tab_size = 4
scroll_off = 0
word_wrap = true
default_view_mode = "edit"
line_number_mode = "off"
completed_task_style = "none"
auto_pairs = true
text_replacements_enabled = true
sync_title_heading_on_rename = true

[appearance]
# The same color schemes as the desktop app: apple, gruvbox, catppuccin,
# github, solarized, one, nord, tokyo-night, kanagawa, black-metal, rose-pine,
# or custom with theme_id = "custom-<folder>" for a theme under themes/.
theme_family = "gruvbox"
# light, dark, or auto (follows the terminal background in zn tui)
theme_mode = "auto"
# The variant within the family, e.g. dark-hard or catppuccin-mocha. The
# desktop app keeps it in step with the family and the mode.
theme_id = "dark-hard"

[view]
note_sort_order = "none"
nested_tags = true
quick_note_title_prefix = "Quick Note"
calendar_week_start = "monday"
calendar_show_week_numbers = true
tasks_view_mode = "list"
show_archived_tasks = false
kanban_group_by = "status"

[terminal]
# zn tui only. preview_style is a Glamour style name (auto, dark, light,
# dracula, tokyo-night, pink, ascii, notty), a path to a Glamour JSON style,
# or "zen" for the built-in renderer.
preview_style = "auto"
# images = auto | kitty | off: paint pictures in the preview with the Kitty
# graphics protocol (Kitty and Ghostty; inside tmux, set allow-passthrough on).
images = "auto"
mouse = true
# autosave = false: notes are written only when you save them (:w, Ctrl+S), and
# :q and :qa ask before dropping unsaved edits.
autosave = true
# A theme for zn alone: a family, a theme id or a custom theme. Empty follows
# [appearance], so the terminal matches the desktop app.
theme = ""
# math = typst | latex: the engine for display math in the preview. latex
# runs TeX on this computer, which zn does not include: install pdftex
# (TeX Live, MacTeX or MiKTeX) and pdftocairo (poppler) yourself; zn doctor
# prints the commands. Its packages come from preamble.tex next to this file.
math = "typst"
# Seconds one diagram or math render may take, and how many run at once.
render_timeout = 10
render_concurrency = 2
# The Tasks board. kanban_hide_empty_columns = true leaves a column off the
# screen while it holds no card (H and L still move a card into it).
# kanban_card_title_lines = 1 | 2 | 3 lets a card's title wrap instead of
# being cut. kanban_card_fields lists frontmatter fields a card shows under
# its title, e.g. ["owner", "sprint"].
kanban_hide_empty_columns = false
kanban_card_title_lines = 1
kanban_card_fields = []
# preview_frontmatter = raw | collapsed | hidden: how the preview shows a
# note's frontmatter. collapsed is one row, "▸ 15 fields"; Enter on it or
# Space z f opens and closes it.
preview_frontmatter = "raw"

[keymaps]
# "action.id" = "keys"   (an empty string unbinds an action)

[text_replacements]
"->" = "→"
`
