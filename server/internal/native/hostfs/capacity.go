package hostfs

import "strings"

// Capacity group key kinds. The kind is part of the key so keys of different
// platforms never compare equal.
const (
	capacityKindLinuxStatfs   = "linux-statfs"
	capacityKindDarwinStatfs  = "darwin-statfs"
	capacityKindWindowsVolume = "windows-volume"
)

// CapacityGroup is one backing capacity pool observed at Repository paths.
// Unknown grouping is never merged: each unproven path is its own group, so
// no aggregate is invented (INV-42).
type CapacityGroup struct {
	Key           string // empty exactly when GroupingKnown is false
	GroupingKnown bool
	CapacityKnown bool
	TotalBytes    uint64 // largest total of the members
	// AvailableBytes is the smallest available figure of the members.
	AvailableBytes uint64
	MemberIndices  []int // input positions, in input order
}

// GroupCapacityByBackingStorage projects sampled paths into one entry per
// proven pool, in first-seen order. One unproven member makes the whole pool
// figure unproven.
func GroupCapacityByBackingStorage(infos []PathInfo) []CapacityGroup {
	groups := make([]CapacityGroup, 0, len(infos))
	position := make(map[string]int, len(infos))
	for i, info := range infos {
		key := strings.TrimSpace(info.CapacityGroupKey)
		if key == "" {
			groups = append(groups, firstMember(i, info))
			continue
		}
		at, seen := position[key]
		if !seen {
			position[key] = len(groups)
			g := firstMember(i, info)
			g.Key, g.GroupingKnown = key, true
			groups = append(groups, g)
			continue
		}
		g := &groups[at]
		g.MemberIndices = append(g.MemberIndices, i)
		switch {
		case !info.CapacityKnown:
			g.CapacityKnown, g.TotalBytes, g.AvailableBytes = false, 0, 0
		case g.CapacityKnown:
			g.TotalBytes = max(g.TotalBytes, info.TotalBytes)
			g.AvailableBytes = min(g.AvailableBytes, info.AvailableBytes)
		}
	}
	return groups
}

func firstMember(i int, info PathInfo) CapacityGroup {
	g := CapacityGroup{MemberIndices: []int{i}}
	if info.CapacityKnown {
		g.CapacityKnown, g.TotalBytes, g.AvailableBytes = true, info.TotalBytes, info.AvailableBytes
	}
	return g
}

// capacityKey builds the statfs proof: kind, filesystem type and a nonzero
// filesystem id. Empty means grouping is not proven.
func capacityKey(kind, filesystemID, filesystemType string) string {
	id := strings.ToLower(strings.TrimSpace(filesystemID))
	fs := strings.ToLower(strings.TrimSpace(filesystemType))
	if kind == "" || id == "" || !capacityGroupingProvable(fs) {
		return ""
	}
	return kind + ":" + fs + ":" + id
}

// capacityGroupingProvable: network, FUSE and VM-shared filesystems assign
// identities outside this host's control, and Btrfs subvolumes and ZFS
// datasets share one pool under identities of their own, so they stay unknown.
func capacityGroupingProvable(fs string) bool {
	switch {
	case fs == "":
		return false
	case IsNetworkFilesystem(fs):
		return false
	case strings.HasPrefix(fs, "nfs"), strings.HasPrefix(fs, "smb"), strings.HasPrefix(fs, "fuse"),
		strings.HasPrefix(fs, "macfuse"), strings.HasPrefix(fs, "osxfuse"):
		return false
	case fs == "webdav", fs == "autofs", fs == "glusterfs", fs == "vboxsf", fs == "prl_fs",
		fs == "vmhgfs", fs == "virtiofs", fs == "drvfs",
		fs == "btrfs", fs == "zfs":
		return false
	default:
		return true
	}
}
