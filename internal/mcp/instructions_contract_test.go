package mcp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/ZenNotes/tui/internal/backend"
)

// The shared instructions contract: what an MCP client is told when it
// connects is the same whichever program answers, the desktop's bundled server
// or `zn mcp`. The words live in apps/desktop/src/mcp/instructions.ts
// (ZenNotes/zennotes), whose packages/bridge-contract/fixtures/mcp-instructions.md
// this is a copy of: that text followed by one newline. The desktop holds its
// own text to the fixture in apps/desktop/src/mcp/instructions-contract.test.ts;
// see docs/shared-contracts.md. When this fails the desktop's text is the one
// to keep: bring DefaultInstructions to it, never the fixture to zn.

func loadInstructionsContract(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/mcp-instructions.md")
	if err != nil {
		t.Fatal(err)
	}
	var provenance struct{ Sha256 string }
	source, err := os.ReadFile("testdata/mcp-instructions.md.source.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(source, &provenance); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != provenance.Sha256 {
		t.Fatal("shared fixture checksum differs")
	}
	return string(data)
}

// firstDifference names the first line two texts part ways on, so a drift
// reads as a sentence to fix and not as two sixteen-kilobyte strings.
func firstDifference(got, want string) string {
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(gotLines) || i < len(wantLines); i++ {
		g, w := "<no such line>", "<no such line>"
		if i < len(gotLines) {
			g = fmt.Sprintf("%q", gotLines[i])
		}
		if i < len(wantLines) {
			w = fmt.Sprintf("%q", wantLines[i])
		}
		if g != w {
			return fmt.Sprintf("line %d\n   zn: %s\n want: %s", i+1, g, w)
		}
	}
	return "no difference"
}

func TestSharedInstructionsContract(t *testing.T) {
	want := loadInstructionsContract(t)
	if got := DefaultInstructions + "\n"; got != want {
		t.Fatalf("DefaultInstructions differs from the desktop's instructions at %s", firstDifference(got, want))
	}
}

// The constant is only the contract if it is what a client is handed: with no
// override file and no scope, `zn mcp` answers initialize with exactly it.
func TestSharedInstructionsContractIsWhatAClientIsGiven(t *testing.T) {
	want := loadInstructionsContract(t)
	// runServer points ZENNOTES_CONFIG_DIR at an empty directory, so there is
	// no zennotes.mcp-instructions.md to override the compiled default.
	vault := t.TempDir()
	cs := runServer(t, func() (backend.Target, error) {
		return backend.Target{Kind: backend.KindLocal, Root: vault}, nil
	})
	init := cs.InitializeResult()
	if init == nil {
		t.Fatal("no initialize result")
	}
	if got := init.Instructions + "\n"; got != want {
		t.Fatalf("the instructions a client is given differ from the desktop's at %s", firstDifference(got, want))
	}
}
