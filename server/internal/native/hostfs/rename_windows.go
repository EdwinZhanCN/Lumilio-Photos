package hostfs

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileRenameInformation is FILE_RENAME_INFORMATION with room for the longest
// name of one path element.
type fileRenameInformation struct {
	ReplaceIfExists uint8
	RootDirectory   windows.Handle
	FileNameLength  uint32
	FileName        [windows.MAX_PATH]uint16
}

// renameNoReplaceAt opens from below the directory handle fromFd and renames it
// to to below toFd, both by handle, with ReplaceIfExists off. The handle writes
// through, since no directory can be flushed afterwards.
func renameNoReplaceAt(fromFd int, from string, toFd int, to string) error {
	name, err := windows.NewNTUnicodeString(from)
	if err != nil {
		return err
	}
	attributes := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(fromFd), ObjectName: name, Attributes: windows.OBJ_CASE_INSENSITIVE}
	attributes.Length = uint32(unsafe.Sizeof(attributes))
	var file windows.Handle
	err = windows.NtCreateFile(&file, windows.SYNCHRONIZE|windows.DELETE, &attributes, &windows.IO_STATUS_BLOCK{}, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		windows.FILE_OPEN_REPARSE_POINT|windows.FILE_OPEN_FOR_BACKUP_INTENT|windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_WRITE_THROUGH, 0, 0)
	if err != nil {
		return winError(err)
	}
	defer func() { _ = windows.CloseHandle(file) }()

	target, err := windows.UTF16FromString(to)
	if err != nil {
		return err
	}
	info := fileRenameInformation{RootDirectory: windows.Handle(toFd)}
	if len(target) > len(info.FileName) {
		return windows.ERROR_FILENAME_EXCED_RANGE
	}
	copy(info.FileName[:], target)
	info.FileNameLength = uint32(len(target)-1) * 2
	return winError(windows.NtSetInformationFile(file, &windows.IO_STATUS_BLOCK{},
		(*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), windows.FileRenameInformation))
}

// FileInUse reports that err is the refusal of a file another program has open
// without letting others do what was asked.
func FileInUse(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

// winError is the Win32 error of an NT status, which errors.Is can compare
// with the io/fs errors. A filesystem that does not know the request cannot
// refuse to replace.
func winError(err error) error {
	var status windows.NTStatus
	if !errors.As(err, &status) {
		return err
	}
	if status == windows.STATUS_INVALID_DEVICE_REQUEST || status == windows.STATUS_NOT_IMPLEMENTED || status == windows.STATUS_NOT_SUPPORTED {
		return windows.ERROR_NOT_SUPPORTED
	}
	return status.Errno()
}
