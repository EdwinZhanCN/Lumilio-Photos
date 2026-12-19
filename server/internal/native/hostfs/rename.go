package hostfs

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

// RenameNoReplace renames fromDir/fromName to toDir/toName and fails when
// toName exists. Names are single path elements; the directories are held
// open for the call, so no path string is resolved outside them.
func RenameNoReplace(fromDir *os.File, fromName string, toDir *os.File, toName string) error {
	if fromDir == nil || toDir == nil {
		return &os.LinkError{Op: "renameat", Old: fromName, New: toName, Err: fs.ErrInvalid}
	}
	if !singleElement(fromName) || !singleElement(toName) {
		return &os.LinkError{Op: "renameat", Old: fromName, New: toName, Err: fs.ErrInvalid}
	}
	fromRaw, err := fromDir.SyscallConn()
	if err != nil {
		return &os.LinkError{Op: "renameat", Old: fromName, New: toName, Err: err}
	}
	toRaw, err := toDir.SyscallConn()
	if err != nil {
		return &os.LinkError{Op: "renameat", Old: fromName, New: toName, Err: err}
	}
	var callErr error
	outer := fromRaw.Control(func(fromFd uintptr) {
		inner := toRaw.Control(func(toFd uintptr) {
			callErr = renameNoReplaceAt(int(fromFd), fromName, int(toFd), toName)
		})
		if inner != nil {
			callErr = inner
		}
	})
	if outer != nil {
		callErr = outer
	}
	if callErr == nil {
		return nil
	}
	return &os.LinkError{Op: "renameat", Old: fromName, New: toName, Err: classifyRename(callErr)}
}

func singleElement(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsRune(name, '/') && !strings.ContainsRune(name, 0)
}

type wrapped struct {
	err  error
	kind error
}

func (w wrapped) Error() string   { return w.err.Error() }
func (w wrapped) Unwrap() []error { return []error{w.err, w.kind} }

func classifyRename(err error) error {
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		return err
	case errors.Is(err, syscall.EEXIST):
		return wrapped{err, fs.ErrExist}
	case errors.Is(err, syscall.EINVAL), errors.Is(err, syscall.ENOSYS),
		errors.Is(err, syscall.ENOTSUP), errors.Is(err, syscall.EOPNOTSUPP):
		return wrapped{err, errors.ErrUnsupported}
	}
	return err
}
