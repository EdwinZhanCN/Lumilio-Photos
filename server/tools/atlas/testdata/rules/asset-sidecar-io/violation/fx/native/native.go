package native

import (
	"os"

	"fx/storage"
)

// Export hands a native tool a host path, which code outside the sidecar package may do.
func Export(files *storage.RepositoryFS) error {
	local, err := files.LocalPrivatePath("x")
	if err != nil {
		return err
	}
	return os.WriteFile(local, nil, 0o644)
}
