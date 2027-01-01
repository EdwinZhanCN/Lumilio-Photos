//go:build !linux && !darwin

package repofs

import "io/fs"

// recorded: a FileInfo off linux and darwin carries neither a change time nor
// a file identity, so an entry records neither (amendment 471; legacy: all nil).
func recorded(fs.FileInfo) (*int64, *string) { return nil, nil }
