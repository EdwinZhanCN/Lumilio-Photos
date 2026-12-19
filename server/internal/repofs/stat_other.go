//go:build !linux && !darwin

package repofs

import "io/fs"

// recorded: the change time and file identity are unknown off linux and
// darwin, so an entry records neither (amendment 471; legacy: all nil).
func recorded(fs.FileInfo) (*int64, *string) { return nil, nil }
