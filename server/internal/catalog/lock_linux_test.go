package catalog

import "testing"

func TestNetworkFilesystemTypes(t *testing.T) {
	for name, magic := range map[string]int64{
		"nfs": 0x6969, "smb": 0x517B, "cifs": 0xFF534D42, "smb2": 0xFE534D42,
		"9p": 0x01021997, "fuse (sshfs, davfs, afp)": 0x65735546,
	} {
		if !networkFilesystemType(magic) {
			t.Errorf("%s (%#x) is not classified as a network filesystem", name, magic)
		}
	}
	for name, magic := range map[string]int64{
		"ext4": 0xEF53, "xfs": 0x58465342, "btrfs": 0x9123683E, "tmpfs": 0x01021994, "zero": 0,
	} {
		if networkFilesystemType(magic) {
			t.Errorf("%s (%#x) is classified as a network filesystem", name, magic)
		}
	}
}
