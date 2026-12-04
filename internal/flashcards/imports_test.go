package flashcards

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const goFSRSPath = "github.com/open-spaced-repetition/go-fsrs/v4"

// moduleRoot finds the directory that holds go.mod, from the package folder
// upward.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the package folder")
		}
		dir = parent
	}
}

func TestOnlyOneFileImportsGoFSRS(t *testing.T) {
	root := moduleRoot(t)
	var importers []string
	walk := func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != root && (strings.HasPrefix(name, ".") || name == "ai-factory") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			if p, err := strconv.Unquote(spec.Path.Value); err == nil && p == goFSRSPath {
				rel, _ := filepath.Rel(root, path)
				importers = append(importers, filepath.ToSlash(rel))
			}
		}
		return nil
	}
	if err := filepath.WalkDir(root, walk); err != nil {
		t.Fatal(err)
	}
	want := []string{"internal/flashcards/fsrs.go"}
	if !slices.Equal(importers, want) {
		t.Errorf("files that import go-fsrs: %v, want %v", importers, want)
	}
}

func TestGoFSRSIsPinnedDirect(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(moduleRoot(t), "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "go-fsrs/v3") {
		t.Error("go.mod names go-fsrs v3")
	}
	var found bool
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require "))
		if len(fields) >= 2 && fields[0] == goFSRSPath {
			found = true
			if fields[1] != "v4.0.0" {
				t.Errorf("go.mod pins go-fsrs at %s, want v4.0.0", fields[1])
			}
			if strings.Contains(line, "// indirect") {
				t.Errorf("go.mod marks go-fsrs as indirect: %q", strings.TrimSpace(line))
			}
		}
	}
	if !found {
		t.Errorf("go.mod has no requirement for %s", goFSRSPath)
	}
}
