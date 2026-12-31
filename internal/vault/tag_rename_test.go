package vault

import (
	"reflect"
	"strings"
	"testing"
)

// Bangla, Hindi, a word held together by a zero-width joiner, and a
// decomposed é: a tag used to stop at the first sign that is not a letter.
func TestTagsKeepCombiningMarks(t *testing.T) {
	want := []string{"বাংলা", "काम", "র\u200d্যালি", "cafe\u0301"}
	line := "#" + strings.Join(want, " #")
	if got := ExtractTags(line + "\n"); !reflect.DeepEqual(got, want) {
		t.Fatalf("tags = %q, want %q", got, want)
	}
	tasks := ParseTasks("inbox/a.md", "a", FolderInbox, "- [ ] plan "+line+"\n", ParseTasksOptions{})
	if len(tasks) != 1 || !reflect.DeepEqual(tasks[0].Tags, want) {
		t.Fatalf("tasks = %+v", tasks)
	}
}

func TestRewriteTag(t *testing.T) {
	front := func(tags string) string { return "---\ntitle: about #old\n" + tags + "\nz: old\n---\nold\n" }
	for _, c := range []struct{ before, tag, next, after string }{
		{"#old #older #old-x x#old #old.", "old", "new", "#new #older #old-x x#old #new."},
		{"#Old and #old/sub", "old", "new", "#new and #new/sub"},
		{"#café plan #काम", "café", "bar", "#bar plan #काम"},
		{"#क plan #काम", "क", "work", "#work plan #काम"},
		{"#old\r\n`#old`\n~~~\n```\n#old\n~~~\n#old\n", "old", "new", "#new\r\n`#old`\n~~~\n```\n#old\n~~~\n#new\n"},
		{"a ` b #old", "old", "new", "a ` b #new"},
		{"a #old b #old/sub", "old", "", "a b #old/sub"},
		{front("tags: [old, older, \"#old\", old/sub]"), "old", "new", front("tags: [new, older, \"#new\", new/sub]")},
		{front("tags: \"old, a\""), "old", "new", front("tags: \"new, a\"")},
		{front("Tags:\n  - old\n  - rock'n'old"), "old", "new", front("Tags:\n  - new\n  - rock'n'old")},
		{front("tags: [old]"), "old", "", front("tags: []")},
		{front("tags: [old, a]"), "old", "", front("tags: [a]")},
		{front("tags: [a, old, \"#old\"]"), "old", "", front("tags: [a]")},
		{front("tags: [\"a \", old, \"b\"]"), "old", "", front("tags: [\"a \", \"b\"]")},
		{front("tags: \"a, old\""), "old", "", front("tags: \"a\"")},
		{front("tags: a, old"), "old", "", front("tags: a")},
		{front("tags:\n  - old\n  - a"), "old", "", front("tags:\n  - a")},
	} {
		if got := RewriteTag(c.before, c.tag, c.next); got != c.after {
			t.Errorf("RewriteTag(%q, %q, %q)\n got %q\nwant %q", c.before, c.tag, c.next, got, c.after)
		}
	}
}
