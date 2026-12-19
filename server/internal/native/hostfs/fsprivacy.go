package hostfs

import "os"

// ApplyDirectoryMode sets the permission bits of a directory.
// TODO(port): the old Windows build replaced the ACL instead of calling
// chmod (legacy: foundation/fsprivacy/mode_windows.go); not carried over, so
// on Windows these are the portable os.Chmod and IsPrivate is unproven there.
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
