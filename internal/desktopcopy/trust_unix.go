//go:build unix

package desktopcopy

import (
	"os"
	"syscall"
)

// trusted reports whether the sidecar comes from someone who could already
// change zn itself. Without this, anyone who may create files beside zn but
// not replace it (a sticky directory such as /tmp) could plant a sidecar whose
// appPath `zn open` would then run. The owner must be the user running zn, the
// executable's owner or root, and no one else may write the file.
func trusted(_ *os.File, sidecar os.FileInfo, executable string) bool {
	st, ok := sidecar.Sys().(*syscall.Stat_t)
	if !ok || sidecar.Mode().Perm()&0o022 != 0 {
		return false
	}
	exe, err := os.Stat(executable)
	if err != nil {
		return false
	}
	exeStat, ok := exe.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return ownerAllowed(uint32(st.Uid), uint32(exeStat.Uid), uint32(os.Geteuid()))
}

func ownerAllowed(owner, exeOwner, user uint32) bool {
	return owner == user || owner == exeOwner || owner == 0
}
