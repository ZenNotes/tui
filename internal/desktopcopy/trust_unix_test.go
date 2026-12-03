//go:build unix

package desktopcopy

import (
	"os"
	"path/filepath"
	"testing"
)

// A sidecar others may rewrite is no better than one they wrote.
func TestReadIgnoresASidecarOthersCanWrite(t *testing.T) {
	for _, mode := range []os.FileMode{0o664, 0o646, 0o666} {
		exe := install(t, sidecarJSON(t, hostAppPath()))
		if err := os.Chmod(filepath.Join(filepath.Dir(exe), FileName), mode); err != nil {
			t.Fatal(err)
		}
		if _, ok := Read(exe); ok {
			t.Fatalf("a sidecar with mode %o was accepted", mode)
		}
	}
}

// Creating a file owned by someone else needs root, so the rule is tested on
// its own: in /tmp anyone may add zn.desktop.json beside a zn they cannot
// replace, and that file must not count.
func TestOwnerAllowed(t *testing.T) {
	const user, other, root = 501, 502, 0
	for _, c := range []struct {
		owner, exeOwner uint32
		want            bool
	}{
		{user, user, true},
		{user, root, true},   // the user's own sidecar beside a system zn
		{root, user, true},   // root could replace zn anyway
		{other, other, true}, // whoever owns zn could replace it
		{other, user, false}, // planted beside the user's zn
		{other, root, false}, // planted beside a system zn
	} {
		if got := ownerAllowed(c.owner, c.exeOwner, user); got != c.want {
			t.Errorf("owner %d, zn owned by %d: got %v, want %v", c.owner, c.exeOwner, got, c.want)
		}
	}
}
