//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly || windows)

package catalog

import "os"

func tryLock(f *os.File) (bool, error) { return false, errLockUnsupported }

func unlock(f *os.File) {}
