package hostfs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const repositoryLockMetadataOffset int64 = 1

var (
	ErrLockUnavailable = errors.New("repository OS lock is unavailable")
	ErrLockUnsupported = errors.New("filesystem does not provide supported repository lock semantics")
)

type repositoryOSLock struct {
	file *os.File
}

type repositoryLockMetadata struct {
	Holder     string    `json:"holder"`
	AcquiredAt time.Time `json:"acquired_at"`
}

// LockInfo is the holder recorded in a lock file whose advisory lock is held.
// The zero value means no process holds the lock.
type LockInfo struct {
	Holder     string
	AcquiredAt time.Time
}

// AcquireLock takes the OS advisory lock on lockPath, creating the file, and
// records this process as the holder. It fails closed with
// [ErrLockUnsupported] on a network filesystem and waits for a held lock until
// ctx ends ([ErrLockUnavailable]). The returned function releases the lock.
func AcquireLock(ctx context.Context, lockPath string, exclusive bool) (func(), error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: context is required", ErrLockUnavailable)
	}
	parent := filepath.Dir(lockPath)
	info := InspectPathReadOnly(parent)
	if networkFilesystem(info.Filesystem) {
		return nil, fmt.Errorf("%w: %s", ErrLockUnsupported, info.Filesystem)
	}
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("%w: open %s: %v", ErrLockUnavailable, lockPath, err)
	}
	if err := platformAcquireFileLock(ctx, file, exclusive); err != nil {
		_ = file.Close()
		return nil, err
	}
	metadata := repositoryLockMetadata{Holder: fmt.Sprintf("pid:%d", os.Getpid()), AcquiredAt: time.Now().UTC()}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		_ = platformReleaseFileLock(file)
		_ = file.Close()
		return nil, fmt.Errorf("%w: encode lock metadata: %v", ErrLockUnavailable, err)
	}
	if err := file.Truncate(repositoryLockMetadataOffset); err == nil {
		_, err = file.WriteAt(encoded, repositoryLockMetadataOffset)
	}
	if err == nil {
		err = file.Sync()
	}
	if err != nil {
		_ = platformReleaseFileLock(file)
		_ = file.Close()
		return nil, fmt.Errorf("%w: persist lock metadata: %v", ErrLockUnavailable, err)
	}
	lock := &repositoryOSLock{file: file}
	return func() { lock.release() }, nil
}

// InspectLock reports the holder of the advisory lock on lockPath without
// waiting. A missing lock file or a lock no process holds is the zero
// [LockInfo].
func InspectLock(lockPath string) (LockInfo, error) {
	file, err := os.OpenFile(lockPath, os.O_RDWR, 0o600)
	if errors.Is(err, os.ErrNotExist) {
		return LockInfo{}, nil
	}
	if err != nil {
		return LockInfo{}, err
	}
	defer file.Close()

	// The lock file is durable evidence, not proof that a process still owns the
	// advisory lock. Probe the kernel lock before exposing its metadata so a
	// normal release or process crash cannot leave a phantom holder in
	// diagnostics. A pre-cancelled context keeps the probe non-blocking while
	// still allowing platformAcquireFileLock to make one immediate attempt.
	probeCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := platformAcquireFileLock(probeCtx, file, true); err == nil {
		_ = platformReleaseFileLock(file)
		return LockInfo{}, nil
	} else if !errors.Is(err, ErrLockUnavailable) {
		return LockInfo{}, err
	}
	if _, err := file.Seek(repositoryLockMetadataOffset, 0); err != nil {
		return LockInfo{}, err
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return LockInfo{}, err
	}
	var metadata repositoryLockMetadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		return LockInfo{}, fmt.Errorf("decode repository lock metadata: %w", err)
	}
	return LockInfo{Holder: metadata.Holder, AcquiredAt: metadata.AcquiredAt}, nil
}

func (l *repositoryOSLock) release() {
	if l == nil || l.file == nil {
		return
	}
	_ = platformReleaseFileLock(l.file)
	_ = l.file.Close()
	l.file = nil
}

func networkFilesystem(filesystem string) bool {
	value := strings.ToLower(strings.TrimSpace(filesystem))
	for _, prefix := range []string{"nfs", "cifs", "smb", "afp", "sshfs", "fuse.sshfs", "9p", "webdav"} {
		if value == prefix || strings.HasPrefix(value, prefix+".") || strings.HasPrefix(value, prefix+"fs") || (prefix == "nfs" && strings.HasPrefix(value, "nfs")) {
			return true
		}
	}
	return false
}
