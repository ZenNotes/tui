package vault

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Where a note in the trash came from, so Restore puts it back there.
//
// Moving a note to the trash keeps the subfolder it sat in and drops the top
// folder: `archive/Work/Plan.md` becomes `trash/Work/Plan.md`, exactly as
// `inbox/Work/Plan.md` does. So the vault keeps one small record,
// `.zennotes/trash-origins.json`:
//
//	{ "version": 1, "origins": { "trash/Work/Plan.md": "archive" } }
//
// keyed by the note's vault-relative path in the trash, valued by the folder
// it was trashed from. Only `archive` and `quick` are written: a note with no
// entry came from the notes area.
//
// Five programs move notes in and out of the trash (the desktop app, its
// command line and MCP server, the shared vault code the web app and the
// phones use, the self-hosted server, and zn), and all five read and write
// the record the same way: testdata/trash-origins.cases.json, copied from
// ZenNotes/zennotes' bridge-contract fixtures, is the table each one runs.
// The source of truth is packages/shared-domain/src/trash-origins.ts there.
// The record stays on the device: nothing syncs it.

// TrashOriginsPath is where the record lives, relative to the vault root.
const TrashOriginsPath = InternalVaultDir + "/trash-origins.json"

// TrashOrigins maps a trash path to the folder the note was trashed from,
// FolderArchive or FolderQuick.
type TrashOrigins map[string]NoteFolder

const trashOriginsVersion = 1

func isTrashOrigin(f NoteFolder) bool { return f == FolderArchive || f == FolderQuick }

// ParseTrashOrigins reads the record in text. Anything this version cannot
// read is an empty record, never an error: the worst it can cost is a note
// restored to the notes area, which is what Restore did before.
func ParseTrashOrigins(text string) TrashOrigins {
	out := TrashOrigins{}
	if text == "" {
		return out
	}
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return out
	}
	record, ok := raw.(map[string]any)
	if !ok {
		return out
	}
	if version, ok := record["version"].(float64); !ok || version != trashOriginsVersion {
		return out
	}
	origins, ok := record["origins"].(map[string]any)
	if !ok {
		return out
	}
	for path, value := range origins {
		origin, ok := value.(string)
		if path != "" && ok && isTrashOrigin(NoteFolder(origin)) {
			out[path] = NoteFolder(origin)
		}
	}
	return out
}

// SerializeTrashOrigins is the record as written: keys sorted the way
// JavaScript sorts strings (by UTF-16 code unit), two-space indent and a final
// newline, byte for byte what the desktop app writes.
func SerializeTrashOrigins(origins TrashOrigins) string {
	keys := slices.Collect(maps.Keys(origins))
	slices.SortFunc(keys, compareUTF16)
	var b strings.Builder
	b.WriteString("{\n  \"version\": 1,\n  \"origins\": {")
	for i, key := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("\n    ")
		writeJSONString(&b, key)
		b.WriteString(": ")
		writeJSONString(&b, string(origins[key]))
	}
	if len(keys) > 0 {
		b.WriteString("\n  ")
	}
	b.WriteString("}\n}\n")
	return b.String()
}

// RecordTrashed is the record after a note was moved to trashPath from the
// folder from. A note from the notes area clears any entry left at that path,
// so a stale entry (one an older program left when it restored a note without
// reading the record) cannot send a later note to the Archive.
func RecordTrashed(origins TrashOrigins, trashPath string, from NoteFolder) TrashOrigins {
	next := maps.Clone(origins)
	if next == nil {
		next = TrashOrigins{}
	}
	if isTrashOrigin(from) {
		next[trashPath] = from
	} else {
		delete(next, trashPath)
	}
	return next
}

// TrashRestoreTarget is where the note at trashPath goes back to: its origin,
// or the notes area. The path is matched exactly, case included.
func TrashRestoreTarget(origins TrashOrigins, trashPath string) NoteFolder {
	if origin, ok := origins[trashPath]; ok {
		return origin
	}
	return FolderInbox
}

// ForgetTrashed is the record without the entry for trashPath (restored or
// deleted for good).
func ForgetTrashed(origins TrashOrigins, trashPath string) TrashOrigins {
	if _, ok := origins[trashPath]; !ok {
		return origins
	}
	next := maps.Clone(origins)
	delete(next, trashPath)
	return next
}

// ForgetTrashedUnder is the record without anything at or under dir (the
// trash emptied, or a folder in it deleted). dir is a vault-relative folder
// with no trailing slash.
func ForgetTrashedUnder(origins TrashOrigins, dir string) TrashOrigins {
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	next := TrashOrigins{}
	changed := false
	for path, origin := range origins {
		if path == dir || strings.HasPrefix(path, prefix) {
			changed = true
		} else {
			next[path] = origin
		}
	}
	if !changed {
		return origins
	}
	return next
}

// FollowMove is the record after a note or folder moved from the path from
// in folder fromFolder to the path to in folder toFolder (a rename, a Move,
// an Archive or a trash). Within the trash, every entry at or under from
// moves to the same place under to, and whatever the record said at or under
// to goes; into the trash, the origin is recorded as RecordTrashed does; out
// of the trash, everything at or under from is forgotten; a move that never
// touches the trash leaves the record alone.
func FollowMove(origins TrashOrigins, from string, fromFolder NoteFolder, to string, toFolder NoteFolder) TrashOrigins {
	switch {
	case fromFolder == FolderTrash && toFolder == FolderTrash:
		return moveTrashed(origins, from, to)
	case toFolder == FolderTrash:
		return RecordTrashed(origins, to, fromFolder)
	case fromFolder == FolderTrash:
		return ForgetTrashedUnder(origins, from)
	default:
		return origins
	}
}

func moveTrashed(origins TrashOrigins, from, to string) TrashOrigins {
	if from == to {
		return origins
	}
	under := func(path, dir string) bool { return path == dir || strings.HasPrefix(path, dir+"/") }
	next := TrashOrigins{}
	changed := false
	for path, origin := range origins {
		switch {
		case under(path, from):
			next[to+path[len(from):]] = origin
			changed = true
		case under(path, to):
			changed = true
		default:
			next[path] = origin
		}
	}
	if !changed {
		return origins
	}
	return next
}

// compareUTF16 orders strings the way JavaScript's default sort does.
func compareUTF16(a, b string) int {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return int(ua[i]) - int(ub[i])
		}
	}
	return len(ua) - len(ub)
}

// writeJSONString writes s as JSON.stringify does: only the quote, the
// backslash and control characters are escaped.
func writeJSONString(b *strings.Builder, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteString(`�`)
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(hex[r>>4])
			b.WriteByte(hex[r&0xf])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}

// --- the record on disk ---

func (v *Vault) trashOriginsAbs() string {
	return filepath.Join(v.root, filepath.FromSlash(TrashOriginsPath))
}

// readTrashOrigins is the vault's record; a missing or unreadable file is an
// empty one.
func (v *Vault) readTrashOrigins() TrashOrigins {
	data, err := os.ReadFile(v.trashOriginsAbs())
	if err != nil {
		return TrashOrigins{}
	}
	return ParseTrashOrigins(string(data))
}

// updateTrashOrigins applies change to the record and writes it back, by way
// of a temp file, only when it changed. A failure to write is dropped: the
// trash or restore it follows has already happened, and losing the record
// costs at most a note restored to the notes area. Callers hold v.mu.
func (v *Vault) updateTrashOrigins(change func(TrashOrigins) TrashOrigins) {
	before := v.readTrashOrigins()
	after := change(before)
	if maps.Equal(before, after) {
		return
	}
	_ = writeFileAtomic(v.trashOriginsAbs(), []byte(SerializeTrashOrigins(after)), v.fileMode, v.dirMode)
}

// TrashRestoreFolder is the folder RestoreFromTrash would put the note at
// rel back in: where it was trashed from, or the notes area.
func (v *Vault) TrashRestoreFolder(rel string) NoteFolder {
	abs, folder, err := v.notePath(rel)
	if err != nil || folder != FolderTrash {
		return FolderInbox
	}
	return TrashRestoreTarget(v.readTrashOrigins(), v.relPosix(abs))
}

// trackTrashMove keeps the record in step with a note or folder moved from
// srcRel in folder src to destRel in folder dest.
func (v *Vault) trackTrashMove(srcRel string, src NoteFolder, destRel string, dest NoteFolder) {
	if src != FolderTrash && dest != FolderTrash {
		return
	}
	v.updateTrashOrigins(func(o TrashOrigins) TrashOrigins {
		return FollowMove(o, srcRel, src, destRel, dest)
	})
}
