package hostfs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows has no mode bits. A mode without group and other bits becomes a
// protected access list: this user, the system and its administrators, and
// nothing from the parent (contract/repository-format.md 11). Any other mode
// leaves what the path inherits.
//
// A volume without access lists (FAT, exFAT) has nothing to change, and who can
// reach a share is its server's to say: this user's account here need not be
// the one the server knows.

// ApplyDirectoryMode makes a directory, and what is in it, private when mode
// is. It refuses the root of a volume, where that would be the whole volume.
func ApplyDirectoryMode(path string, mode os.FileMode) error {
	if mode&0o077 != 0 {
		return requirePresent(path)
	}
	if isVolumeRoot(path) {
		return &os.PathError{Op: "set access of", Path: path, Err: errors.New("the root of a volume cannot be made private")}
	}
	return applyPrivateAccess(path, windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT)
}

// ApplyFileMode makes a file private when mode is.
func ApplyFileMode(path string, mode os.FileMode) error {
	if mode&0o077 != 0 {
		return requirePresent(path)
	}
	return applyPrivateAccess(path, windows.NO_INHERITANCE)
}

// InheritAccess gives a file the access of the directory it is in. A file that
// was linked or renamed into place has kept the access of where it was made.
func InheritAccess(path string) error {
	if !ownsAccess(path) {
		return requirePresent(path)
	}
	empty, err := windows.SecurityDescriptorFromString("D:")
	if err != nil {
		return fmt.Errorf("build the access list: %w", err)
	}
	acl, _, err := empty.DACL()
	if err != nil {
		return fmt.Errorf("build the access list: %w", err)
	}
	return setAccess(path, acl, windows.UNPROTECTED_DACL_SECURITY_INFORMATION)
}

func isVolumeRoot(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return true
	}
	root, err := volumeRoot(abs)
	return err != nil || strings.EqualFold(filepath.Clean(root), abs)
}

// ownsAccess reports whether the access lists of the volume path is on are this
// host's. An unnamed volume is taken for one, so that a list is never left open
// in silence.
func ownsAccess(path string) bool {
	root, err := volumeRoot(path)
	if err != nil {
		return true
	}
	v, err := inspectVolume(root)
	return err != nil || (v.accessLists && !IsNetworkFilesystem(v.filesystem))
}

func requirePresent(path string) error {
	_, err := os.Stat(path)
	return err
}

func applyPrivateAccess(path string, inheritance uint32) error {
	if !ownsAccess(path) {
		return requirePresent(path)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("resolve the current user: %w", err)
	}
	sids := []*windows.SID{user.User.Sid}
	for _, kind := range []windows.WELL_KNOWN_SID_TYPE{windows.WinLocalSystemSid, windows.WinBuiltinAdministratorsSid} {
		sid, err := windows.CreateWellKnownSid(kind)
		if err != nil {
			return fmt.Errorf("resolve a well-known account: %w", err)
		}
		sids = append(sids, sid)
	}
	acl, err := fullControl(inheritance, sids...)
	if err != nil {
		return err
	}
	return setAccess(path, acl, windows.PROTECTED_DACL_SECURITY_INFORMATION)
}

// setAccess replaces the access list of path; protection says whether it also
// takes what the parent hands down.
func setAccess(path string, acl *windows.ACL, protection windows.SECURITY_INFORMATION) error {
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|protection, nil, nil, acl, nil); err != nil {
		return &os.PathError{Op: "set access of", Path: path, Err: err}
	}
	return nil
}

// fullControl is the access list that lets sids do everything.
func fullControl(inheritance uint32, sids ...*windows.SID) (*windows.ACL, error) {
	// A trustee holds its SID as a number the collector does not follow.
	var pin runtime.Pinner
	defer pin.Unpin()
	entries := make([]windows.EXPLICIT_ACCESS, 0, len(sids))
	for _, sid := range sids {
		pin.Pin(sid)
		entries = append(entries, windows.EXPLICIT_ACCESS{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       inheritance,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
				TrusteeValue: windows.TrusteeValueFromSID(sid),
			},
		})
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return nil, fmt.Errorf("build the access list: %w", err)
	}
	return acl, nil
}

// IsPrivate reports whether the access list of path, with what it inherits,
// admits only this user, the system and its administrators.
func IsPrivate(path string) (bool, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false, &os.PathError{Op: "read access of", Path: path, Err: err}
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return false, nil //nolint:nilerr // no access list admits everyone, as on a volume that keeps none
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false, fmt.Errorf("resolve the current user: %w", err)
	}
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return false, fmt.Errorf("read access of %s: %w", path, err)
		}
		switch ace.Header.AceType {
		case windows.ACCESS_DENIED_ACE_TYPE:
			continue
		case windows.ACCESS_ALLOWED_ACE_TYPE:
		default:
			return false, nil
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		// The creator of an entry below is this user again.
		if !sid.Equals(user.User.Sid) && !sid.IsWellKnown(windows.WinLocalSystemSid) &&
			!sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) && !sid.IsWellKnown(windows.WinCreatorOwnerSid) {
			return false, nil
		}
	}
	return true, nil
}

// makePrivateWhereInherited makes a directory private unless its access list,
// inherited or not, already says so.
func makePrivateWhereInherited(path string) error {
	if private, err := IsPrivate(path); err != nil || private {
		return err
	}
	return ApplyDirectoryMode(path, 0o700)
}

// RequirePrivateDirectory makes the existing directory path private, since a
// Windows directory says who can reach it by inheritance, and fails where that
// does not hold: on a volume without access lists. A share is its server's to
// guard.
func RequirePrivateDirectory(path string) error {
	if InspectPathReadOnly(path).NetworkFilesystem {
		return nil
	}
	if err := makePrivateWhereInherited(path); err != nil {
		return err
	}
	private, err := IsPrivate(path)
	if err != nil {
		return err
	}
	if !private {
		return fmt.Errorf("%s is on a volume that cannot keep it private", path)
	}
	return nil
}
