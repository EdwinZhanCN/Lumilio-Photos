//go:build !darwin && !linux && !windows

package hostfs

import (
	"context"
	"fmt"
	"os"
)

func platformAcquireFileLock(context.Context, *os.File, bool) error {
	return fmt.Errorf("%w: platform has no supported implementation", ErrLockUnsupported)
}

func platformReleaseFileLock(*os.File) error { return nil }
