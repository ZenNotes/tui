package vault

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSharedOneLineContract(t *testing.T) {
	data, err := os.ReadFile("testdata/one-line.json")
	if err != nil {
		t.Fatal(err)
	}
	type stamp struct {
		Time  *string `json:"time"`
		Place *string `json:"place"`
	}
	var fixture struct {
		SchemaVersion int    `json:"schemaVersion"`
		DefaultFolder string `json:"defaultFolder"`
		Read          []struct {
			ID     string            `json:"id"`
			Year   int               `json:"year"`
			Body   string            `json:"body"`
			Lines  map[string]string `json:"lines"`
			Stamps map[string]stamp  `json:"stamps"`
		} `json:"read"`
		Write []struct {
			ID       string `json:"id"`
			Body     string `json:"body"`
			ISO      string `json:"iso"`
			Text     string `json:"text"`
			Stamp    stamp  `json:"stamp"`
			Expected string `json:"expected"`
		} `json:"write"`
		Merge []struct {
			ID, Current, Previous, Next, Expected string
		} `json:"merge"`
		Rebase []struct {
			ID, Sent, Stored, Typed, Expected string
		} `json:"rebase"`
		Names []struct {
			Typed    string  `json:"typed"`
			Expected *string `json:"expected"`
		} `json:"names"`
		Folders []struct {
			Setting  any     `json:"setting"`
			Expected *string `json:"expected"`
		} `json:"folders"`
		Taken []struct {
			Folder   string         `json:"folder"`
			Settings map[string]any `json:"settings"`
			Expected bool           `json:"expected"`
		} `json:"taken"`
		Rename []struct {
			ID       string     `json:"id"`
			Folder   *string    `json:"folder"`
			Area     NoteFolder `json:"area"`
			From     string     `json:"from"`
			To       string     `json:"to"`
			Expected *string    `json:"expected"`
		} `json:"rename"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.SchemaVersion != 1 || len(fixture.Read) == 0 || len(fixture.Write) == 0 || len(fixture.Merge) == 0 ||
		len(fixture.Names) == 0 || len(fixture.Folders) == 0 || len(fixture.Rename) == 0 ||
		len(fixture.Rebase) == 0 || len(fixture.Taken) == 0 {
		t.Fatal("unsupported or empty one-line contract fixture")
	}
	var provenance struct{ Sha256 string }
	source, err := os.ReadFile("testdata/one-line.json.source.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(source, &provenance); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != provenance.Sha256 {
		t.Fatal("shared fixture checksum differs")
	}
	// "" is this package's word for the contract's null.
	or := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	if fixture.DefaultFolder != OneLineDefaultFolder {
		t.Errorf("default folder %q, want %q", OneLineDefaultFolder, fixture.DefaultFolder)
	}
	for _, tc := range fixture.Read {
		t.Run("reads "+tc.ID, func(t *testing.T) {
			lines, stamps := ParseOneLines(tc.Body, tc.Year)
			want := map[string]OneLineStamp{}
			for iso, s := range tc.Stamps {
				want[iso] = OneLineStamp{Time: or(s.Time), Place: or(s.Place)}
			}
			if !reflect.DeepEqual(lines, tc.Lines) || !reflect.DeepEqual(stamps, want) {
				t.Errorf("got %v %v, want %v %v", lines, stamps, tc.Lines, want)
			}
		})
	}
	for _, tc := range fixture.Write {
		t.Run("writes "+tc.ID, func(t *testing.T) {
			if got := SetOneLine(tc.Body, tc.ISO, tc.Text, or(tc.Stamp.Time), tc.Stamp.Place); got != tc.Expected {
				t.Errorf("got %q, want %q", got, tc.Expected)
			}
		})
	}
	for _, tc := range fixture.Merge {
		t.Run("merges "+tc.ID, func(t *testing.T) {
			if got := MergeOneLine(tc.Current, tc.Previous, tc.Next); got != tc.Expected {
				t.Errorf("got %q, want %q", got, tc.Expected)
			}
		})
	}
	for _, tc := range fixture.Rebase {
		t.Run("rebases "+tc.ID, func(t *testing.T) {
			if got := RebaseOneLine(tc.Sent, tc.Stored, tc.Typed); got != tc.Expected {
				t.Errorf("got %q, want %q", got, tc.Expected)
			}
		})
	}
	for _, tc := range fixture.Names {
		if got := NormalizeOneLineName(tc.Typed); got != or(tc.Expected) {
			t.Errorf("name %q: got %q, want %q", tc.Typed, got, or(tc.Expected))
		}
	}
	for _, tc := range fixture.Folders {
		if got := ParseSettings(map[string]any{"oneLine": tc.Setting}).OneLineFolder; got != or(tc.Expected) {
			t.Errorf("setting %v: got %q, want %q", tc.Setting, got, or(tc.Expected))
		}
	}
	for _, tc := range fixture.Taken {
		tc.Settings["oneLine"] = map[string]any{"folder": tc.Folder}
		s := ParseSettings(tc.Settings)
		if got := s.OneLineFolderTaken(tc.Folder, s.ExplicitPrimary); got != tc.Expected {
			t.Errorf("%s with %v taken = %v, want %v", tc.Folder, tc.Settings, got, tc.Expected)
		}
		want := tc.Folder
		if tc.Expected {
			want = OneLineDefaultFolder
		}
		if got := s.OneLinePath(s.ExplicitPrimary); got != want {
			t.Errorf("%s with %v is kept in %q, want %q", tc.Folder, tc.Settings, got, want)
		}
	}
	for _, tc := range fixture.Rename {
		t.Run("renames "+tc.ID, func(t *testing.T) {
			if got := rewriteOneLineForRename(or(tc.Folder), tc.Area, tc.From, tc.To); got != or(tc.Expected) {
				t.Errorf("got %q, want %q", got, or(tc.Expected))
			}
		})
	}
}

// The cases of one-line.test.ts in shared-domain that the contract leaves out.
func TestStepOneLine(t *testing.T) {
	order := []string{"2026-12-19", "2026-06-09", "2026-06-01", "2026-01-02", "2025-12-21", "2025-01-02", "2024-02-29"}
	for _, tc := range []struct {
		from  string
		by    OneLineStep
		older bool
		want  string
	}{
		{"2026-01-02", OneLineByLine, true, "2025-12-21"},
		{"2026-12-19", OneLineByLine, false, "2026-12-19"},
		{"2024-02-29", OneLineByLine, true, "2024-02-29"},
		{"2026-12-19", OneLineByMonth, true, "2026-06-09"},
		{"2026-01-02", OneLineByMonth, false, "2026-06-09"},
		{"2026-12-19", OneLineByYear, true, "2025-12-21"},
		{"2024-02-29", OneLineByYear, false, "2025-01-02"},
		{"2024-02-29", OneLineByYear, true, "2024-02-29"},
	} {
		if got := StepOneLine(order, tc.from, tc.by, tc.older); got != tc.want {
			t.Errorf("step %d from %s, older %v: got %s, want %s", tc.by, tc.from, tc.older, got, tc.want)
		}
	}
	if got := NearestOneLine(order, 2026, OneLineDayOfYear("2026-05-20")); got != "2026-06-01" {
		t.Errorf("nearest = %s", got)
	}
	if got := NearestOneLine(order, 2023, 10); got != "" {
		t.Errorf("nearest in an empty year = %s", got)
	}
	for iso, want := range map[string]string{"2026-12-21": "2026-12-19", "2020-01-01": "2024-02-29"} {
		if got := OneLineLookBackFrom(order, iso); got != want {
			t.Errorf("look back from %s = %s, want %s", iso, got, want)
		}
	}
	if got := OneLineLookBackFrom(nil, "2026-12-20"); got != "" {
		t.Errorf("look back with nothing written = %s", got)
	}
	if first, last := OneLineDayOfYear("2025-01-01"), OneLineDayOfYear("2025-12-31"); first != 0 || last != 365 {
		t.Errorf("the year runs %d to %d", first, last)
	}
}

func TestRenameFolderCarriesOneLine(t *testing.T) {
	for _, tc := range []struct {
		name, settings, folder, from, to, want string
		area                                   NoteFolder
	}{
		{"the default folder", `{}`, "One line a day", "One line a day", "Diary", "Diary", FolderInbox},
		{"back to the default", `{"oneLine":{"folder":"Diary"}}`, "Diary", "Diary", "One line a day", "", FolderInbox},
		{"a folder around it", `{"oneLine":{"folder":"Me/Diary","later":1}}`, "Me/Diary", "Me", "Life/Me", "Life/Me/Diary", FolderInbox},
		{"the vault root", `{"primaryNotesLocation":"root"}`, "One line a day", "One line a day", "Diary", "Diary", FolderInbox},
		{"a remapped inbox", `{"systemFolderPaths":{"inbox":"Notes"}}`, "One line a day", "One line a day", "Diary", "Diary", FolderInbox},
		{"the same name in the archive", `{}`, "One line a day", "One line a day", "Diary", "", FolderArchive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			settingsFile := filepath.Join(root, ".zennotes", "vault.json")
			writeFile(t, settingsFile, tc.settings)
			v, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(v.FolderRoot(tc.area), filepath.FromSlash(tc.folder), "2026.md"), "- 2026-01-01 A\n")
			if _, err := v.RenameFolder(tc.area, tc.from, tc.to); err != nil {
				t.Fatal(err)
			}
			if got := v.Settings().OneLineFolder; got != tc.want {
				t.Errorf("OneLineFolder = %q, want %q", got, tc.want)
			}
			raw, err := os.ReadFile(settingsFile)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" && strings.Contains(string(raw), "oneLine") {
				t.Errorf("the default folder is spelled out: %s", raw)
			}
			if strings.Contains(tc.settings, "later") && !strings.Contains(string(raw), "later") {
				t.Errorf("another key under oneLine was dropped: %s", raw)
			}
		})
	}
}

// Midnight on 2026-09-06 does not exist in Santiago, and the day still does.
func TestOneLineDayOnADayWithNoMidnight(t *testing.T) {
	santiago, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skip(err)
	}
	local := time.Local
	time.Local = santiago
	t.Cleanup(func() { time.Local = local })
	day, ok := OneLineDay("2026-09-06")
	if got := day.Format("2006-01-02"); !ok || got != "2026-09-06" {
		t.Errorf("read as %s", got)
	}
	if got := day.AddDate(0, 0, -1).Format("2006-01-02"); got != "2026-09-05" {
		t.Errorf("the day before is %s", got)
	}
}

// A letter and its other case need not take as many bytes.
func TestRewriteOneLineForRenameWithoutCase(t *testing.T) {
	if got := rewriteOneLineForRename("K\u212a/Diary", FolderInbox, "kk", "New"); got != "New/Diary" {
		t.Errorf("got %q", got)
	}
}
