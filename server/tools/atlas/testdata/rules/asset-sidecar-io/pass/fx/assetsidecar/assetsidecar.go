package assetsidecar

import "fx/storage"

// Write publishes through the RepositoryFS.
func Write(files *storage.RepositoryFS, data []byte) error {
	return files.WritePrivateFileAtomic("user/assets/a.jpg.json", data)
}
