//go:build !linux && !darwin

// TODO(port): Windows MoveFileEx without MOVEFILE_REPLACE_EXISTING.

package hostfs

import "errors"

func renameNoReplaceAt(int, string, int, string) error { return errors.ErrUnsupported }
