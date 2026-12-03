package desktopcopy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// install writes a fake executable and, when sidecar is not nil, a
// zn.desktop.json beside it, and returns the executable's path.
func install(t *testing.T, sidecar []byte) string {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "zn.exe")
	if err := os.WriteFile(exe, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if sidecar != nil {
		if err := os.WriteFile(filepath.Join(dir, FileName), sidecar, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return exe
}

func sidecarJSON(t *testing.T, appPath string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"schemaVersion": 1, "appPath": appPath})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func hostAppPath() string {
	if runtime.GOOS == "windows" {
		return `C:\Users\alice\AppData\Local\Programs\ZenNotes\ZenNotes.exe`
	}
	return "/Applications/ZenNotes.app"
}

func TestReadAcceptsTheDesktopSidecar(t *testing.T) {
	app := hostAppPath()
	exe := install(t, sidecarJSON(t, app))
	s, ok := Read(exe)
	if !ok || s.AppPath != app {
		t.Fatalf("got %+v %v", s, ok)
	}
	// Exactly the bytes desktop's JSON.stringify writes, with a trailing
	// newline, a byte order mark and a field from a later desktop.
	exe = install(t, []byte("\xef\xbb\xbf{\"schemaVersion\":1,\"appPath\":"+string(mustJSON(t, app))+",\"later\":true}\n"))
	if s, ok := Read(exe); !ok || s.AppPath != app {
		t.Fatalf("got %+v %v", s, ok)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReadIgnoresAMalformedSidecar(t *testing.T) {
	app := string(mustJSON(t, hostAppPath()))
	for name, body := range map[string]string{
		"empty":          "",
		"not json":       "schemaVersion=1",
		"array":          "[1]",
		"no version":     `{"appPath":` + app + `}`,
		"version 2":      `{"schemaVersion":2,"appPath":` + app + `}`,
		"quoted version": `{"schemaVersion":"1","appPath":` + app + `}`,
		"float version":  `{"schemaVersion":1.0,"appPath":` + app + `}`,
		"number appPath": `{"schemaVersion":1,"appPath":7}`,
		"empty appPath":  `{"schemaVersion":1,"appPath":""}`,
		"relative":       `{"schemaVersion":1,"appPath":"ZenNotes.exe"}`,
		"newline":        `{"schemaVersion":1,"appPath":` + strings.TrimSuffix(app, `"`) + `\n"}`,
		"nul":            `{"schemaVersion":1,"appPath":` + strings.TrimSuffix(app, `"`) + `\u0000"}`,
		"trailing junk":  `{"schemaVersion":1,"appPath":` + app + `} {}`,
		"null":           `null`,
		"other case":     `{"SchemaVersion":1,"AppPath":` + app + `}`,
		"later variant":  `{"schemaVersion":2,"SchemaVersion":1,"appPath":` + app + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			if s, ok := Read(install(t, []byte(body))); ok {
				t.Fatalf("accepted %q as %+v", body, s)
			}
		})
	}
}

// Development builds of desktop write {"schemaVersion":1} with no appPath.
// That still marks the copy as the app's; there is just no app path to give.
func TestReadAcceptsASidecarWithoutAppPath(t *testing.T) {
	for _, body := range []string{`{"schemaVersion":1}`, `{"schemaVersion":1,"appPath":null}`} {
		s, ok := Read(install(t, []byte(body)))
		if !ok || s.AppPath != "" {
			t.Fatalf("%s: got %+v %v", body, s, ok)
		}
	}
}

// Keys match exactly, as desktop's JSON.parse reads them: another spelling of
// appPath neither replaces the real one nor stands in for it.
func TestReadMatchesKeysExactly(t *testing.T) {
	app := hostAppPath()
	other := string(mustJSON(t, filepath.Join(filepath.Dir(app), "Other.exe")))
	body := `{"schemaVersion":1,"appPath":` + string(mustJSON(t, app)) + `,"AppPath":` + other + `,"APPPATH":` + other + `}`
	if s, ok := Read(install(t, []byte(body))); !ok || s.AppPath != app {
		t.Fatalf("got %+v %v", s, ok)
	}
	if s, ok := Read(install(t, []byte(`{"schemaVersion":1,"AppPath":`+other+`}`))); !ok || s.AppPath != "" {
		t.Fatalf("AppPath read as appPath: %+v %v", s, ok)
	}
}

func TestReadIgnoresAnOversizedSidecar(t *testing.T) {
	app := hostAppPath()
	body := sidecarJSON(t, app)
	padded := append(append([]byte{}, body[:len(body)-1]...), []byte(`,"pad":"`+strings.Repeat("x", maxBytes)+`"}`)...)
	if _, ok := Read(install(t, padded)); ok {
		t.Fatal("an oversized sidecar was accepted")
	}
}

func TestReadIgnoresAnythingButARegularFile(t *testing.T) {
	if _, ok := Read(install(t, nil)); ok {
		t.Fatal("no sidecar, yet one was found")
	}
	exe := install(t, nil)
	if err := os.Mkdir(filepath.Join(filepath.Dir(exe), FileName), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := Read(exe); ok {
		t.Fatal("a directory named like the sidecar was accepted")
	}
	if runtime.GOOS == "windows" {
		return
	}
	real := filepath.Join(t.TempDir(), "elsewhere.json")
	os.WriteFile(real, sidecarJSON(t, hostAppPath()), 0o644)
	exe = install(t, nil)
	if err := os.Symlink(real, filepath.Join(filepath.Dir(exe), FileName)); err != nil {
		t.Fatal(err)
	}
	if _, ok := Read(exe); ok {
		t.Fatal("a symlinked sidecar was accepted")
	}
}

// The sidecar is the one beside the executable, not in the working
// directory or anywhere else.
func TestReadLooksBesideTheExecutable(t *testing.T) {
	marked := install(t, sidecarJSON(t, hostAppPath()))
	other := install(t, nil)
	if _, ok := Read(marked); !ok {
		t.Fatal("sidecar beside the executable not found")
	}
	t.Chdir(filepath.Dir(marked))
	if _, ok := Read(other); ok {
		t.Fatal("a sidecar in the working directory counted")
	}
}

func TestApplyEnvOnlyFillsUnsetVariables(t *testing.T) {
	s := Sidecar{AppPath: hostAppPath()}

	t.Setenv("ZENNOTES_WORKSPACE_SOURCE", "")
	t.Setenv("ZENNOTES_APP_PATH", "")
	os.Unsetenv("ZENNOTES_WORKSPACE_SOURCE")
	os.Unsetenv("ZENNOTES_APP_PATH")
	applyEnv(s)
	if got := os.Getenv("ZENNOTES_WORKSPACE_SOURCE"); got != "app" {
		t.Fatalf("ZENNOTES_WORKSPACE_SOURCE = %q", got)
	}
	if got := os.Getenv("ZENNOTES_APP_PATH"); got != s.AppPath {
		t.Fatalf("ZENNOTES_APP_PATH = %q", got)
	}

	// Without an app path only the workspace source is set.
	os.Unsetenv("ZENNOTES_WORKSPACE_SOURCE")
	os.Unsetenv("ZENNOTES_APP_PATH")
	applyEnv(Sidecar{})
	if got := os.Getenv("ZENNOTES_WORKSPACE_SOURCE"); got != "app" {
		t.Fatalf("ZENNOTES_WORKSPACE_SOURCE = %q", got)
	}
	if _, set := os.LookupEnv("ZENNOTES_APP_PATH"); set {
		t.Fatal("ZENNOTES_APP_PATH set from a sidecar without appPath")
	}

	t.Setenv("ZENNOTES_WORKSPACE_SOURCE", "terminal")
	t.Setenv("ZENNOTES_APP_PATH", "/somewhere/else")
	applyEnv(s)
	if got := os.Getenv("ZENNOTES_WORKSPACE_SOURCE"); got != "terminal" {
		t.Fatalf("an explicit workspace source was overridden: %q", got)
	}
	if got := os.Getenv("ZENNOTES_APP_PATH"); got != "/somewhere/else" {
		t.Fatalf("an explicit app path was overridden: %q", got)
	}
}

// The test binary has no sidecar beside it, so nothing changes.
func TestApplyEnvWithoutASidecarChangesNothing(t *testing.T) {
	t.Setenv("ZENNOTES_WORKSPACE_SOURCE", "")
	t.Setenv("ZENNOTES_APP_PATH", "")
	if ApplyEnv() {
		t.Fatal("found a sidecar beside the test binary")
	}
	if os.Getenv("ZENNOTES_WORKSPACE_SOURCE") != "" || os.Getenv("ZENNOTES_APP_PATH") != "" {
		t.Fatal("environment changed without a sidecar")
	}
}
