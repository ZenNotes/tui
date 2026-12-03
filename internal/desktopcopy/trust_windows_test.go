//go:build windows

package desktopcopy

import (
	"testing"

	"golang.org/x/sys/windows"
)

// Creating a file owned by another account needs a second account, so the
// rule is tested on its own: a sidecar another user planted (beside a zn.exe
// under C:\ProgramData, say) must not count.
func TestOwnerAllowed(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		t.Fatal(err)
	}
	other, err := windows.StringToSid("S-1-5-21-1111111111-2222222222-3333333333-1001")
	if err != nil {
		t.Fatal(err)
	}
	allowed := []*windows.SID{user.User.Sid, admins}
	if !ownerAllowed(user.User.Sid, allowed) || !ownerAllowed(admins, allowed) {
		t.Fatal("the user's or the Administrators' sidecar was refused")
	}
	if ownerAllowed(other, allowed) {
		t.Fatal("another user's sidecar was accepted")
	}
}
