// zn: the standalone ZenNotes command-line interface and terminal UI.
//
// The binary mirrors the `zn` CLI the desktop app bundles (same commands,
// flags, output and JSON shapes) without needing the app installed, and adds
// `zn tui`, a keyboard-first terminal version of ZenNotes with full Vim
// motions. Notes stay plain Markdown files on disk; a vault behind a
// self-hosted ZenNotes server is reached over its HTTP API.
package main

import (
	"os"

	"github.com/ZenNotes/tui/internal/cli"
	"github.com/ZenNotes/tui/internal/desktopcopy"
)

func main() {
	// A copy ZenNotes desktop placed (zn.desktop.json beside it) gets the
	// environment desktop's launcher sets elsewhere, before anything reads it.
	desktopcopy.ApplyEnv()
	os.Exit(cli.Main(os.Args[1:]))
}
