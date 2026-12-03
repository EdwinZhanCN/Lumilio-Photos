package hostfs

import "testing"

func TestNetworkFilesystemClassificationFailsClosed(t *testing.T) {
	for _, filesystem := range []string{"nfs", "nfs4", "cifs", "smbfs", "fuse.sshfs", "9p"} {
		if !networkFilesystem(filesystem) {
			t.Errorf("networkFilesystem(%q) = false", filesystem)
		}
	}
	if networkFilesystem("apfs") || networkFilesystem("ext4") {
		t.Fatal("local filesystem classified as network")
	}
}
