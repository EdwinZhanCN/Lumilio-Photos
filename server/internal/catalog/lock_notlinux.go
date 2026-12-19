//go:build !linux

package catalog

func networkFilesystem(path string) bool { return false }
