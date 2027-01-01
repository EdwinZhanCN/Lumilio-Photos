package hostfs

import (
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const capacityKind = capacityKindWindowsVolume

// volumeRoot is the mount point of the volume that contains path: `C:\` for a
// drive letter, or the folder a volume is mounted into. The drive letter of
// the path alone would name the wrong volume for the latter.
func volumeRoot(path string) (string, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	// The mount point is a prefix of the path, closed by a backslash.
	buffer := make([]uint16, max(len(path)+2, windows.MAX_PATH+1))
	if err := windows.GetVolumePathName(p, &buffer[0], uint32(len(buffer))); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buffer), nil
}

// windowsVolume is what Windows says about the volume at a mount point.
type windowsVolume struct {
	guid       string // `\\?\Volume{...}\`, empty for a share
	serial     uint32
	filesystem string
	removable  bool
	// accessLists: its files have access lists, which FAT and exFAT have not.
	accessLists bool
}

func inspectVolume(root string) (windowsVolume, error) {
	r, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return windowsVolume{}, err
	}
	var v windowsVolume
	var flags uint32
	name := make([]uint16, windows.MAX_PATH+1)
	if err := windows.GetVolumeInformation(r, nil, 0, &v.serial, nil, &flags, &name[0], uint32(len(name))); err != nil {
		return windowsVolume{}, err
	}
	v.filesystem = strings.ToLower(windows.UTF16ToString(name))
	v.accessLists = flags&windows.FILE_PERSISTENT_ACLS != 0
	switch windows.GetDriveType(r) {
	case windows.DRIVE_REMOTE:
		// A share answers with the name of the filesystem behind it ("ntfs"),
		// whose locks and identities are not this host's.
		v.filesystem = "cifs"
		return v, nil
	case windows.DRIVE_REMOVABLE:
		v.removable = true
	}
	guid := make([]uint16, windows.MAX_PATH+1)
	if err := windows.GetVolumeNameForVolumeMountPoint(r, &guid[0], uint32(len(guid))); err == nil {
		v.guid = windows.UTF16ToString(guid)
	}
	return v, nil
}

func statVolume(path string) (volume, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return volume{}, err
	}
	var v volume
	if err := windows.GetDiskFreeSpaceEx(p, &v.Available, &v.Total, nil); err != nil {
		return volume{}, err
	}
	root, err := volumeRoot(path)
	if err != nil {
		return v, nil //nolint:nilerr // the capacity is known; the filesystem stays unnamed
	}
	if w, err := inspectVolume(root); err == nil {
		v.Filesystem = w.filesystem
		// The name alone is not a proof: it is handed on with a copied disk.
		if w.guid != "" && w.serial != 0 {
			v.FilesystemID = fmt.Sprintf("%s%08x", w.guid, w.serial)
		}
	}
	return v, nil
}

func inspectPlatform(path string) platformInfo {
	var r platformInfo
	if user, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
		r.EffectiveUID = user.User.Sid.String()
	}
	if group, err := windows.GetCurrentProcessToken().GetTokenPrimaryGroup(); err == nil {
		r.EffectiveGID = group.PrimaryGroup.String()
	}
	if f, err := os.Open(path); err == nil {
		if id, ok := handleInformation(f); ok {
			r.Device, r.Inode = fmt.Sprintf("%08x", id.VolumeSerialNumber), fileIndex(id)
		}
		_ = f.Close()
	}
	root, err := volumeRoot(path)
	if err != nil {
		return r
	}
	r.MountPath = root
	if v, err := inspectVolume(root); err == nil {
		r.Removable = v.removable
		// A volume keeps its name when its drive letter changes.
		if r.MountSource = v.guid; r.MountSource == "" {
			r.MountSource = root
		}
	}
	return r
}

// placeholderUnavailable: a sync provider (OneDrive and its kin) marks a file
// whose contents it keeps elsewhere; reading it downloads it.
func placeholderUnavailable(path string) (bool, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	attributes, err := windows.GetFileAttributes(p)
	if err != nil {
		return false, err
	}
	const elsewhere = windows.FILE_ATTRIBUTE_OFFLINE | windows.FILE_ATTRIBUTE_RECALL_ON_OPEN | windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS
	return attributes&elsewhere != 0, nil
}

func isMountPoint(string) (bool, error) { return false, nil }

// handleInformation is the volume serial number and file index of an open
// file, which together name it on this host.
func handleInformation(f *os.File) (windows.ByHandleFileInformation, bool) {
	var info windows.ByHandleFileInformation
	err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info)
	return info, err == nil
}

// FileNumber is the volume serial number and file index of an open file, what
// Windows has for a device and inode; zeros when they cannot be read.
func FileNumber(f *os.File) (volumeSerial, index uint64) {
	info, ok := handleInformation(f)
	if !ok {
		return 0, 0
	}
	return uint64(info.VolumeSerialNumber), fileIndex(info)
}

func fileIndex(info windows.ByHandleFileInformation) uint64 {
	return uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
}

// fileBasicInfo is FILE_BASIC_INFO, whose alignment the call insists on.
type fileBasicInfo struct {
	// Times in units of 100 ns from 1601.
	creationTime, lastAccessTime, lastWriteTime, changeTime int64
	fileAttributes                                          uint32
}

// FileIdentity returns the identity kind, value and change time (ns) of an
// opened file, or nils when none is provable.
func FileIdentity(f *os.File, _ os.FileInfo) (kind, value *string, changeNanos *int64) {
	info, ok := handleInformation(f)
	if !ok {
		return nil, nil, nil
	}
	k := "windows-volume-file-index-v1"
	v := fmt.Sprintf("%d:%d", info.VolumeSerialNumber, fileIndex(info))
	var basic fileBasicInfo
	if err := windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic))); err != nil {
		return &k, &v, nil
	}
	since1601 := windows.Filetime{LowDateTime: uint32(basic.changeTime), HighDateTime: uint32(basic.changeTime >> 32)}
	c := since1601.Nanoseconds()
	return &k, &v, &c
}
