package hostfs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrUnavailableCloudPlaceholder: a file whose contents a cloud sync provider
// has not materialized on this host.
var ErrUnavailableCloudPlaceholder = errors.New("repository contains an unavailable cloud placeholder")

// tempPrefix is the reserved temporary prefix of the Repository format
// (contract/repository-format.md 2.6).
const tempPrefix = ".lumilio-tmp-"

// PathInfo describes the filesystem that backs one path, sampled at its
// canonical path. Empty CapacityGroupKey means grouping is not proven; it is
// independent of CapacityKnown.
type PathInfo struct {
	Writable         bool
	CapacityKnown    bool
	TotalBytes       uint64
	AvailableBytes   uint64
	Filesystem       string
	CanonicalPath    string
	CapacityGroupKey string
	MountID          string
	MountSource      string
	MountPath        string
	Device           string
	Inode            uint64
	EffectiveUID     string
	EffectiveGID     string

	CaseBehaviorKnown bool
	CaseSensitive     bool
	MountFingerprint  string
	NetworkFilesystem bool
	RemovableLikely   bool
	CloudSyncProvider string
}

// InspectPath samples the filesystem behind path and probes writability and
// case sensitivity with temporary files.
func InspectPath(path string) PathInfo { return inspectPath(path, true) }

// InspectPathReadOnly is InspectPath without the probe files, so taking a
// cursor never generates its own filesystem event.
func InspectPathReadOnly(path string) PathInfo { return inspectPath(path, false) }

func inspectPath(path string, probe bool) PathInfo {
	var info PathInfo
	if probe {
		info.Writable = directoryWritable(path)
	}
	info.CanonicalPath = canonicalPath(path)
	sample := path
	if info.CanonicalPath != "" {
		sample = info.CanonicalPath
	}
	vol, err := statVolume(sample)
	if err != nil {
		return info
	}
	info.CapacityKnown = true
	info.TotalBytes, info.AvailableBytes, info.Filesystem = vol.Total, vol.Available, vol.Filesystem
	plat := inspectPlatform(sample)
	info.MountID, info.MountSource, info.MountPath = plat.MountID, plat.MountSource, plat.MountPath
	info.Device, info.Inode = plat.Device, plat.Inode
	info.EffectiveUID, info.EffectiveGID = plat.EffectiveUID, plat.EffectiveGID
	if probe {
		info.CaseBehaviorKnown, info.CaseSensitive = caseBehavior(path)
	}
	info.NetworkFilesystem = IsNetworkFilesystem(vol.Filesystem)
	info.CapacityGroupKey = capacityKey(capacityKind, vol.FilesystemID, vol.Filesystem)
	clean := strings.ToLower(strings.ReplaceAll(info.CanonicalPath, `\`, "/"))
	info.RemovableLikely = strings.HasPrefix(clean, "/media/") || strings.HasPrefix(clean, "/run/media/") || strings.HasPrefix(clean, "/volumes/")
	info.CloudSyncProvider = CloudSyncProvider(info.CanonicalPath)
	sum := sha256.Sum256([]byte(strings.Join([]string{plat.MountID, plat.MountSource, plat.Device, vol.Filesystem}, "\x00")))
	info.MountFingerprint = hex.EncodeToString(sum[:])
	return info
}

// volume is what the platform reports for one path.
type volume struct {
	Total, Available uint64
	Filesystem       string
	FilesystemID     string // empty: no proven identity
}

type platformInfo struct {
	MountID, MountSource, MountPath string
	Device                          string
	Inode                           uint64
	EffectiveUID, EffectiveGID      string
}

// canonicalPath makes path absolute before resolving its links, because the
// working directory a relative path starts from may itself be reached through
// one (macOS's /var is /private/var).
func canonicalPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	if c, err := filepath.EvalSymlinks(abs); err == nil && c != "" {
		return c
	}
	return abs
}

func directoryWritable(path string) bool {
	f, err := os.CreateTemp(path, tempPrefix+"permission-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return false
	}
	return os.Remove(name) == nil
}

func caseBehavior(path string) (known, sensitive bool) {
	f, err := os.CreateTemp(path, tempPrefix+"case-probe-*")
	if err != nil {
		return false, false
	}
	name := f.Name()
	defer func() { _ = os.Remove(name) }()
	if err := f.Close(); err != nil {
		return false, false
	}
	_, statErr := os.Stat(filepath.Join(filepath.Dir(name), strings.ToUpper(filepath.Base(name))))
	switch {
	case statErr == nil:
		return true, false
	case errors.Is(statErr, os.ErrNotExist):
		return true, true
	}
	return false, false
}

// RequireWritable fails unless a temporary file can be created in path.
func RequireWritable(path string) error {
	if !directoryWritable(path) {
		return fmt.Errorf("cannot write to directory %q", path)
	}
	return nil
}

// RequireMaterializable rejects provider placeholders before an existing
// Repository is registered. It enumerates directories and never opens file
// contents, so it triggers no download.
func RequireMaterializable(path string) error {
	return filepath.WalkDir(path, func(p string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("%w: inspect %q: %w", ErrUnavailableCloudPlaceholder, p, walkErr)
		}
		if entry.IsDir() {
			return nil
		}
		unavailable, err := placeholderUnavailable(p)
		if err != nil {
			return fmt.Errorf("%w: inspect placeholder attributes for %q: %w", ErrUnavailableCloudPlaceholder, p, err)
		}
		if unavailable {
			return fmt.Errorf("%w: %q must be materialized before opening", ErrUnavailableCloudPlaceholder, p)
		}
		name := strings.ToLower(entry.Name())
		if strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".icloud") {
			return fmt.Errorf("%w: %q must be downloaded before opening", ErrUnavailableCloudPlaceholder, p)
		}
		return nil
	})
}

// SyncDirectory makes the entries of an open directory durable.
func SyncDirectory(directory *os.File) error {
	if err := directory.Sync(); err != nil {
		return fmt.Errorf("sync directory: %w", err)
	}
	return nil
}

// IsLinuxMountPoint reports whether path is itself a mount point. It is false
// off Linux.
func IsLinuxMountPoint(path string) (bool, error) { return isMountPoint(path) }
