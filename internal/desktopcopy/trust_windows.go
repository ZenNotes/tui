//go:build windows

package desktopcopy

import (
	"os"

	"golang.org/x/sys/windows"
)

// trusted reports whether the sidecar comes from someone who could already
// change zn itself. Without this, anyone who may create files beside zn but
// not replace it (a folder under C:\ProgramData, whose default ACL lets every
// user add files) could plant a sidecar whose appPath `zn open` would then
// run. The owner must be the user running zn, the owner of zn.exe, the
// Administrators group (the owner of what an elevated process creates) or
// SYSTEM. A file system that records no owner, such as FAT, has no
// permissions to bypass, so it passes; an owner that cannot be read does not.
func trusted(f *os.File, _ os.FileInfo, executable string) bool {
	sd, err := windows.GetSecurityInfo(windows.Handle(f.Fd()), windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return false
	}
	if owner == nil {
		return true
	}
	var allowed []*windows.SID
	if user, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
		allowed = append(allowed, user.User.Sid)
	}
	if exe, err := windows.GetNamedSecurityInfo(executable, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION); err == nil {
		if exeOwner, _, err := exe.Owner(); err == nil && exeOwner != nil {
			allowed = append(allowed, exeOwner)
		}
	}
	for _, known := range []windows.WELL_KNOWN_SID_TYPE{windows.WinBuiltinAdministratorsSid, windows.WinLocalSystemSid} {
		if sid, err := windows.CreateWellKnownSid(known); err == nil {
			allowed = append(allowed, sid)
		}
	}
	return ownerAllowed(owner, allowed)
}

func ownerAllowed(owner *windows.SID, allowed []*windows.SID) bool {
	for _, sid := range allowed {
		if owner.Equals(sid) {
			return true
		}
	}
	return false
}
