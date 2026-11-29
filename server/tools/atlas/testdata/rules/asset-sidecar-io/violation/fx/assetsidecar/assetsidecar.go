package assetsidecar

import (
	"os"

	"fx/storage"
)

// Write goes around the RepositoryFS through a host path.
func Write(files *storage.RepositoryFS, data []byte) error {
	local, err := files.LocalPrivatePath("user/assets/a.jpg.json")
	if err != nil {
		return err
	}
	return os.WriteFile(local, data, 0o644)
}
