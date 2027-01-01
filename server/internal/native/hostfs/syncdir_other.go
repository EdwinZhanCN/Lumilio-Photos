//go:build !windows

package hostfs

import (
	"fmt"
	"os"
)

// SyncDirectory makes the entries of an open directory durable.
func SyncDirectory(directory *os.File) error {
	if err := directory.Sync(); err != nil {
		return fmt.Errorf("sync directory: %w", err)
	}
	return nil
}
