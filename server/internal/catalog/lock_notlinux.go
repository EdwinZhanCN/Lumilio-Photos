//go:build !linux && !windows

package catalog

func networkFilesystem(path string) bool { return false }
