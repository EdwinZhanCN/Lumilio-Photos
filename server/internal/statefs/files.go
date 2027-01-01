// Package statefs writes the files of the state directory other than the
// catalog and the logs: the secret key, backup snapshot pairs, and the small
// durable files other units keep there (DESIGN 4.2).
package statefs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"lumilio.dev/server/internal/native/hostfs"
)

// PrivateDir creates dir (and parents) mode 0700 and makes it private.
func PrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("statefs: create %s: %w", dir, err)
	}
	if err := hostfs.ApplyDirectoryMode(dir, 0o700); err != nil {
		return fmt.Errorf("statefs: secure %s: %w", dir, err)
	}
	return nil
}

// RemoveTree removes dir and everything under it. An absent dir is nil. "",
// "." and a filesystem root are refused and nothing is removed, so no caller's
// value can turn it into the removal of the working or root directory
// (amendment 471; legacy: server/internal/ingest/cloud/sync_service.go:461).
func RemoveTree(dir string) error {
	c := filepath.Clean(dir)
	if dir == "" || c == "." || filepath.Dir(c) == c {
		return fmt.Errorf("statefs: remove %q: refused", dir)
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("statefs: remove %s: %w", dir, err)
	}
	return nil
}

// SyncDir fsyncs a directory so a rename into it is durable.
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("statefs: open directory for sync: %w", err)
	}
	defer func() { _ = d.Close() }()
	if err := hostfs.SyncDirectory(d); err != nil {
		return fmt.Errorf("statefs: %w", err)
	}
	return nil
}

// SyncFile fsyncs an existing file.
func SyncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("statefs: open %s for sync: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	if err := f.Sync(); err != nil {
		return fmt.Errorf("statefs: sync %s: %w", path, err)
	}
	return nil
}

// Exists reports whether path exists; an error other than absence is returned.
func Exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	default:
		return false, err
	}
}

// WriteFileAtomic writes data to path through path+".tmp": written 0600,
// fsynced, renamed into place, then the directory fsynced. A crash leaves the
// old file or the new one, never a part.
func WriteFileAtomic(path string, data []byte) error {
	tmp := path + TmpSuffix
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("statefs: create %s: %w", tmp, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("statefs: write %s: %w", tmp, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("statefs: sync %s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("statefs: close %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("statefs: finalize %s: %w", path, err)
	}
	return SyncDir(filepath.Dir(path))
}

// FileSHA256 is the lower-case hex SHA-256 of a file.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("statefs: open %s for checksum: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("statefs: checksum %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Remove removes the file at path. An absent file is the os error, so a
// caller that must find it can tell (errors.Is os.ErrNotExist).
func Remove(path string) error {
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("statefs: remove %s: %w", path, err)
	}
	return nil
}

// RemoveIfPresent removes the file at path; an absent file, or a path of "",
// is nil.
func RemoveIfPresent(path string) error {
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("statefs: remove %s: %w", path, err)
	}
	return nil
}

// Rename renames from to to and fsyncs the directory of to, so the rename is
// durable when it returns.
func Rename(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return fmt.Errorf("statefs: rename %s: %w", from, err)
	}
	return SyncDir(filepath.Dir(to))
}

// Mkdir creates dir mode 0700; its parent must exist.
func Mkdir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return fmt.Errorf("statefs: create %s: %w", dir, err)
	}
	return nil
}

// CopyNew copies the file at from to a new file at to, mode 0600, and fsyncs
// it; to must not exist. On any error to is removed.
func CopyNew(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return fmt.Errorf("statefs: open %s: %w", from, err)
	}
	defer func() { _ = src.Close() }()
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("statefs: create %s: %w", to, err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = os.Remove(to)
		return fmt.Errorf("statefs: copy to %s: %w", to, err)
	}
	if err := dst.Sync(); err != nil {
		_ = dst.Close()
		_ = os.Remove(to)
		return fmt.Errorf("statefs: sync %s: %w", to, err)
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(to)
		return fmt.Errorf("statefs: close %s: %w", to, err)
	}
	return nil
}
