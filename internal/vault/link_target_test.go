package vault

import "testing"

func TestLinkTargetReachesItsNote(t *testing.T) {
	note := func(path, title string, folder NoteFolder) NoteMeta {
		return NoteMeta{Path: path, Title: title, Folder: folder}
	}
	for _, tc := range []struct {
		name   string
		atRoot bool
		notes  []NoteMeta
		// want is the target of each note, in order.
		want []string
	}{
		{"a title of its own", false, []NoteMeta{note("inbox/deep/One.md", "One", FolderInbox), note("inbox/Other.md", "Other", FolderInbox)}, []string{"One", "Other"}},
		{"a shared title, in the inbox folder", false, []NoteMeta{note("inbox/a/Dup.md", "Dup", FolderInbox), note("inbox/b/dup.md", "dup", FolderInbox)}, []string{"/a/Dup", "/b/dup"}},
		{"a shared title, at the vault's root", true, []NoteMeta{note("a/Dup.md", "Dup", FolderInbox), note("b/Dup.md", "Dup", FolderInbox)}, []string{"/a/Dup", "/b/Dup"}},
		{"in another system folder", false, []NoteMeta{note("archive/Dup.md", "Dup", FolderArchive), note("quick/Dup.md", "Dup", FolderQuick)}, []string{"archive/Dup", "quick/Dup"}},
		{"the trash does not count", false, []NoteMeta{note("inbox/Dup.md", "Dup", FolderInbox), note("trash/Dup.md", "Dup", FolderTrash)}, []string{"Dup"}},
		{"a path no link can name keeps the title", true, []NoteMeta{note("Dup.md", "Dup", FolderInbox), note("a/Dup.md", "Dup", FolderInbox)}, []string{"Dup", "/a/Dup"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i, want := range tc.want {
				got := LinkTarget(tc.notes[i], tc.notes, tc.atRoot)
				if got != want {
					t.Errorf("%s: target = %q, want %q", tc.notes[i].Path, got, want)
				}
				if n, ok := ResolveWikilink(tc.notes, got); !ok || n.Path != tc.notes[i].Path {
					t.Errorf("%s: %q opens %q", tc.notes[i].Path, got, n.Path)
				}
			}
		})
	}
}
