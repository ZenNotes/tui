package tui

import (
	"strings"
	"testing"

	xansi "github.com/charmbracelet/x/ansi"
)

const zh = "使用本地文件记录每天的想法，不需要网络，也不会把内容上传到任何地方。所有笔记都是普通的文本文件，可以用任何编辑器打开，方便备份和同步。"

func TestReadingViewWrapsTextWithoutSpaces(t *testing.T) {
	long := "https://example.com/" + strings.Repeat("a-very/long/path/", 9)
	ja := strings.Repeat("ローカルのファイルに毎日の考えを書き留めます。", 5)
	cases := map[string]string{
		"paragraph":  zh,
		"mixed":      "使用 ZenNotes 写笔记，" + zh,
		"list":       "- " + zh + "\n- 第二项\n",
		"task":       "- [ ] " + zh,
		"quote":      "> " + zh,
		"heading":    "## " + zh,
		"bold":       "前面**" + zh + "**后面" + zh,
		"link":       zh + "[链接文字很长也没关系](https://example.com/中文/路径)" + zh,
		"wikilink":   zh + "[[另一篇笔记]]" + zh,
		"japanese":   ja,
		"korean":     strings.Repeat("로컬파일에매일의생각을기록합니다", 6),
		"address":    "See " + long,
		"list link":  "- " + long,
		"quote link": "> " + long,
		"tag":        "#标签 " + zh,
	}
	for _, style := range []string{"auto", "zen", "dark", "notty"} {
		a := mermaidTestApp()
		if err := a.setPreviewStyle(style); err != nil {
			t.Fatal(err)
		}
		for name, src := range cases {
			for _, width := range []int{70, 24} {
				var rows []previewLine
				if style == "zen" {
					rows = a.renderPreviewLines(src, width)
				} else {
					var err error
					if rows, err = a.renderGlamourLines(src, width); err != nil {
						t.Fatal(err)
					}
				}
				text := ""
				for _, row := range rows {
					if w := xansi.StringWidth(row.text); w > width {
						t.Errorf("%s/%s at %d: a row is %d wide: %q", style, name, width, w, xansi.Strip(row.text))
					}
					text += xansi.Strip(row.text)
				}
				if strings.Contains(src, zh) && !strings.Contains(flat(text), flat(zh)) {
					t.Errorf("%s/%s at %d: text changed: %q", style, name, width, text)
				}
			}
		}
	}
}

// flat leaves the characters, without spacing or a quote's bars.
func flat(s string) string {
	return strings.NewReplacer(" ", "", "▍", "", "│", "", "|", "", "\u00a0", "").Replace(s)
}

func TestReadingViewFillsRowsAroundPunctuation(t *testing.T) {
	a := mermaidTestApp()
	rows, err := a.renderGlamourLines("使用 ZenNotes 写笔记，"+zh, 40)
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range rows {
		plain := strings.TrimSpace(xansi.Strip(row.text))
		if first := []rune(plain)[0]; strings.ContainsRune("，。、", first) {
			t.Errorf("row %d starts with %q", i, first)
		}
		if i < len(rows)-1 && cellWidth(plain) < 32 {
			t.Errorf("row %d is only %d of 40 wide: %q", i, cellWidth(plain), plain)
		}
	}
}

func TestWrappedRowsHangAndKeepTheirStyle(t *testing.T) {
	a := mermaidTestApp()
	for name, c := range map[string]struct{ src, hang string }{
		"list":  {"- " + zh, "  "},
		"quote": {"> " + zh, "▍ "},
	} {
		rows, err := a.renderGlamourLines(c.src, 40)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) < 3 {
			t.Fatalf("%s: %d rows", name, len(rows))
		}
		for i, row := range rows[1:] {
			if !strings.HasPrefix(xansi.Strip(row.text), c.hang) {
				t.Errorf("%s row %d does not hang: %q", name, i+1, xansi.Strip(row.text))
			}
			if row.srcLine != rows[0].srcLine {
				t.Errorf("%s row %d is on line %d", name, i+1, row.srcLine)
			}
		}
	}
}

func TestEnglishKeepsGlamoursWrap(t *testing.T) {
	src := "One paragraph of plain English that is long enough to wrap over a few rows of a narrow pane."
	if wrapsItself(mdBlock{kind: "para", start: 0, end: 1}, []string{src}) {
		t.Error("a block with spaces was taken from Glamour")
	}
}
