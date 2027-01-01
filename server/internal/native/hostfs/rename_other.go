//go:build !linux && !darwin && !windows

package hostfs

import "errors"

func renameNoReplaceAt(int, string, int, string) error { return errors.ErrUnsupported }
