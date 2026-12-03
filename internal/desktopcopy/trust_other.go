//go:build !unix && !windows

package desktopcopy

import "os"

// trusted refuses every sidecar where zn cannot tell who wrote it. ZenNotes
// desktop runs on none of these systems.
func trusted(*os.File, os.FileInfo, string) bool { return false }
