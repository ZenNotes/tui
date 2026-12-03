// Package desktopcopy recognises a zn executable that ZenNotes desktop placed
// and manages itself.
//
// On macOS and Linux desktop runs zn through a shell launcher that exports
// ZENNOTES_WORKSPACE_SOURCE=app and ZENNOTES_APP_PATH. Windows has no such
// launcher: desktop puts a real zn.exe in a folder it owns and writes a
// sidecar file beside it,
//
//	zn.desktop.json   {"schemaVersion":1,"appPath":"C:\\...\\ZenNotes.exe"}
//
// which tells this copy of zn that it belongs to the app. Development builds
// of desktop leave appPath out; schemaVersion 1 alone is enough. The check is
// the same on every platform, so desktop may use it anywhere.
package desktopcopy

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// FileName is the sidecar's name, next to the executable.
const FileName = "zn.desktop.json"

// maxBytes bounds the sidecar. A real one is well under a kilobyte; anything
// larger is not one desktop wrote.
const maxBytes = 16 << 10

// Sidecar is the parsed zn.desktop.json.
type Sidecar struct {
	// AppPath is the absolute path to the ZenNotes desktop executable, or ""
	// when the sidecar has none (development builds of desktop omit it).
	AppPath string
}

// Read returns the sidecar beside executable. Any problem (no file, not a
// regular file, too large, written by someone else, not JSON, an unknown
// schemaVersion, an appPath that is present but not an absolute path) reports
// false: a malformed or untrusted sidecar is ignored, never an error, so it
// cannot stop zn from running.
func Read(executable string) (Sidecar, bool) {
	path := filepath.Join(filepath.Dir(executable), FileName)
	// Lstat so a FIFO or device named like the sidecar is never opened, and a
	// symlink cannot point the check at some other file.
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return Sidecar{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return Sidecar{}, false
	}
	defer f.Close()
	// The file read is the file checked, even if the name changed hands
	// between the two calls.
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || !trusted(f, opened, executable) {
		return Sidecar{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(raw) > maxBytes {
		return Sidecar{}, false
	}
	return parse(raw)
}

func parse(raw []byte) (Sidecar, bool) {
	// Tolerate a UTF-8 byte order mark, which some Windows tools write.
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	// A map, not a struct: encoding/json matches struct fields without regard
	// to case, so "SchemaVersion" or "APPPATH" would count, and of two
	// spellings the later would win. Desktop reads the exact names, and so
	// does this.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return Sidecar{}, false
	}
	// Raw so "1" or 1.0 is refused rather than coerced.
	if string(fields["schemaVersion"]) != "1" {
		return Sidecar{}, false
	}
	var appPath *string
	if rawApp, ok := fields["appPath"]; ok {
		if err := json.Unmarshal(rawApp, &appPath); err != nil {
			return Sidecar{}, false
		}
	}
	// No appPath (or null) still marks the copy as the app's; zn open then
	// finds the app the usual way.
	if appPath == nil {
		return Sidecar{}, true
	}
	app := *appPath
	if app == "" || strings.ContainsAny(app, "\x00\r\n") || !filepath.IsAbs(app) {
		return Sidecar{}, false
	}
	return Sidecar{AppPath: app}, true
}

// Running reads the sidecar beside the running executable, after resolving
// symlinks, so a link to the desktop's copy counts and the sidecar is looked
// for next to the real file.
func Running() (Sidecar, bool) {
	exe, err := os.Executable()
	if err != nil {
		return Sidecar{}, false
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return Read(exe)
}

// ApplyEnv gives a desktop-managed copy the environment desktop's launcher
// gives it elsewhere: ZENNOTES_WORKSPACE_SOURCE=app and, when the sidecar
// names the app, ZENNOTES_APP_PATH, each only when it is unset or empty, as the launcher's
// `${VAR:=value}` does. It reports whether a sidecar was found.
func ApplyEnv() bool {
	s, ok := Running()
	if !ok {
		return false
	}
	applyEnv(s)
	return true
}

func applyEnv(s Sidecar) {
	if os.Getenv("ZENNOTES_WORKSPACE_SOURCE") == "" {
		os.Setenv("ZENNOTES_WORKSPACE_SOURCE", "app")
	}
	if s.AppPath != "" && os.Getenv("ZENNOTES_APP_PATH") == "" {
		os.Setenv("ZENNOTES_APP_PATH", s.AppPath)
	}
}
