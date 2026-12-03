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
// which tells this copy of zn that it belongs to the app. The check is the
// same on every platform, so desktop may use it anywhere.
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
	// AppPath is the absolute path to the ZenNotes desktop executable.
	AppPath string
}

// Read returns the sidecar beside executable. Any problem (no file, not a
// regular file, too large, not JSON, an unknown schemaVersion, a missing or
// relative appPath) reports false: a malformed sidecar is ignored, never an
// error, so it cannot stop zn from running.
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
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(raw) > maxBytes {
		return Sidecar{}, false
	}
	return parse(raw)
}

func parse(raw []byte) (Sidecar, bool) {
	// Tolerate a UTF-8 byte order mark, which some Windows tools write.
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	var v struct {
		// Raw so "1" or 1.0 is refused rather than coerced.
		SchemaVersion json.RawMessage `json:"schemaVersion"`
		AppPath       *string         `json:"appPath"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return Sidecar{}, false
	}
	if string(v.SchemaVersion) != "1" || v.AppPath == nil {
		return Sidecar{}, false
	}
	app := *v.AppPath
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
// gives it elsewhere: ZENNOTES_WORKSPACE_SOURCE=app and ZENNOTES_APP_PATH,
// each only when it is unset or empty, as the launcher's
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
	if os.Getenv("ZENNOTES_APP_PATH") == "" {
		os.Setenv("ZENNOTES_APP_PATH", s.AppPath)
	}
}
