//go:build !windows

package hostfs

import (
	"fmt"
	"os"
)

// ApplyDirectoryMode sets the permission bits of a directory.
func ApplyDirectoryMode(path string, mode os.FileMode) error { return os.Chmod(path, mode) }

// ApplyFileMode sets the permission bits of a file.
func ApplyFileMode(path string, mode os.FileMode) error { return os.Chmod(path, mode) }

// IsPrivate reports whether group and other have no access to path.
func IsPrivate(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return info.Mode().Perm()&0o077 == 0, nil
}

func makePrivateWhereInherited(string) error { return nil }

// InheritAccess does nothing: a file has the mode it was made with.
func InheritAccess(string) error { return nil }

// RequirePrivateDirectory fails unless only this user can reach the existing
// directory path; it changes nothing.
func RequirePrivateDirectory(path string) error {
	private, err := IsPrivate(path)
	if err != nil {
		return err
	}
	if !private {
		return fmt.Errorf("%s must not be accessible by group or others", path)
	}
	return nil
}
