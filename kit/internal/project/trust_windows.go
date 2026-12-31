package project

import (
	"os"

	"golang.org/x/sys/windows"
)

// isMine tells if a file belongs to this user, or to the administrators or the
// system, who can do anything anyway.
func isMine(path string) (bool, error) {
	info, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false, &os.PathError{Op: "owner", Path: path, Err: err}
	}
	owner, _, err := info.Owner()
	if err != nil || owner == nil { // the file system may not know it
		return false, err
	}
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false, err
	}
	return owner.Equals(me.User.Sid) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) || owner.IsWellKnown(windows.WinLocalSystemSid), nil
}

// deviceOf has nothing to tell: a path goes up to its drive and not over it.
func deviceOf(string) (uint64, error) { return 0, nil }
