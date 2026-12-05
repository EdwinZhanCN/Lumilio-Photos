package storage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"server/internal/catalog/repo"
	hashutil "server/internal/media/hash"
	"server/internal/storage/access"
	"server/internal/storage/layout"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
)

var (
	ErrRepositoryUnavailable       = ErrRepositoryOffline
	ErrRepositoryMarkerInvalid     = errors.New("repository marker is invalid")
	ErrRepositoryPermission        = errors.New("repository permission denied")
	ErrRepositoryFSClosed          = errors.New("repository filesystem is closed")
	ErrRepositoryFileUnstable      = errors.New("repository file changed during inspection")
	ErrRepositoryEntryUnsupported  = errors.New("repository entry is unsupported")
	ErrRepositoryImmutableConflict = errors.New("immutable repository file conflicts with existing content")
	ErrNestedRepository            = errors.New("nested repository boundary encountered")
)

type EntryKind string

const (
	EntryKindRegular   EntryKind = "regular"
	EntryKindSymlink   EntryKind = "symlink"
	EntryKindDirectory EntryKind = "directory"
)

type HashMode uint8

const (
	HashNone HashMode = iota
	HashQuick
	HashFull
	HashQuickAndFull
)

type FileObservation struct {
	RepositoryID        uuid.UUID
	Path                layout.Path
	EntryKind           EntryKind
	Size                int64
	ModTimeNS           int64
	ChangeTimeNS        *int64
	FileIdentityKind    *string
	FileIdentity        *string
	ObservationToken    string
	QuickFingerprint    *string
	QuickFingerprintVer *string
	ContentHash         *string
	ScanID              uuid.UUID
}

type WalkIssue struct {
	Path   string
	Reason string
	Err    error
}

type RepositoryFSFactory struct {
	identity RepositoryIdentityDetector
	access   *access.RepositoryAccessCoordinator
	queries  *repo.Queries
}

func NewRepositoryFSFactory(coordinator *access.RepositoryAccessCoordinator, queries *repo.Queries) *RepositoryFSFactory {
	if coordinator == nil {
		coordinator = access.NewRepositoryAccessCoordinator()
	}
	return &RepositoryFSFactory{access: coordinator, queries: queries}
}

func (f *RepositoryFSFactory) AccessCoordinator() *access.RepositoryAccessCoordinator {
	if f == nil {
		return nil
	}
	return f.access
}

// OpenContext verifies catalog reachability and the portable repository
// marker before returning any media capability. A Storage Location is an
// authorization scope, not an I/O health gate: the opened repository's own
// path and marker decide access, and parent registration state never
// participates.
//
// The open never waits for a Repository. While a maintenance barrier covers
// the Repository, in memory or in its catalog row, it returns
// ErrRepositoryBusy at once, and the caller retries: a River job snoozes, an
// HTTP request answers with the busy Problem. Otherwise the handle is counted
// before the row is read, so a barrier entered after this point waits for the
// handle to close before it changes the path the handle resolved.
func (f *RepositoryFSFactory) OpenContext(ctx context.Context, repository Repository) (*RepositoryFS, error) {
	if f == nil || f.access == nil {
		return nil, fmt.Errorf("%w: factory is unavailable", ErrRepositoryUnavailable)
	}
	if ctx == nil {
		return nil, errors.New("context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.queries == nil {
		if err := reachabilityAdmitsHandle(repository); err != nil {
			return nil, err
		}
	}
	release, err := f.access.AdmitHandle(repository.RepoID)
	if err != nil {
		return nil, err
	}
	if f.queries != nil {
		current, err := f.queries.GetRepository(ctx, repository.RepoID)
		if err != nil {
			release()
			return nil, fmt.Errorf("%w: refresh repository location: %v", ErrRepositoryUnavailable, err)
		}
		repository = toRepository(current)
		if err := reachabilityAdmitsHandle(repository); err != nil {
			release()
			return nil, err
		}
	}
	if f.access.StorageLocationInMaintenance(repository.StorageLocationID) {
		release()
		return nil, fmt.Errorf("%w: the repository's Storage Location is under maintenance", ErrRepositoryBusy)
	}
	root, err := os.OpenRoot(repository.Path)
	if err != nil {
		release()
		return nil, classifyStorageLocationError(repository.Path, err)
	}
	fail := func(err error) (*RepositoryFS, error) {
		_ = root.Close()
		release()
		return nil, err
	}
	marker, err := root.ReadFile(".lumiliorepo")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fail(fmt.Errorf("%w: .lumiliorepo is missing", ErrRepositoryOffline))
		}
		return fail(classifyStorageLocationError(".lumiliorepo", err))
	}
	if err := f.identities().VerifyMarker(marker, repository.RepoID); err != nil {
		return fail(err)
	}

	return &RepositoryFS{
		repositoryID: repository.RepoID,
		identity:     f.identities(),
		root:         root,
		release:      release,
	}, nil
}

// reachabilityAdmitsHandle refuses a handle on a row that is not active. A
// row in maintenance is a barrier persisted by a lifecycle operation, the
// same busy answer as the in-memory one; the other states are unavailable.
func reachabilityAdmitsHandle(repository Repository) error {
	switch repository.Reachability {
	case storagestate.RepositoryReachabilityActive:
		return nil
	case storagestate.RepositoryReachabilityMaintenance:
		return fmt.Errorf("%w: repository is under maintenance", ErrRepositoryBusy)
	default:
		return fmt.Errorf("%w: reachability=%s", ErrRepositoryUnavailable, repository.Reachability)
	}
}

func classifyStorageLocationError(name string, err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %s: %v", ErrRepositoryOffline, name, err)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("%w: %s: %v", ErrRepositoryPermission, name, err)
	default:
		return fmt.Errorf("%w: %s: %v", ErrRepositoryUnavailable, name, err)
	}
}

func classifyRepositoryEntryError(name string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("%w: %s: %v", ErrRepositoryPermission, name, err)
	}
	return fmt.Errorf("repository entry %s: %w", name, err)
}

// RepositoryFS owns one os.Root and counts as one open handle on its
// Repository until Close, so a maintenance barrier waits for it. Close is
// idempotent and waits for in-flight methods.
type RepositoryFS struct {
	identity     RepositoryIdentityDetector
	mu           sync.RWMutex
	repositoryID uuid.UUID
	root         *os.Root
	release      func()
	closed       bool
}

// RepositoryFile keeps its rooted filesystem handle open for the lifetime of
// a staging file descriptor. Closing it releases both resources exactly once.
type RepositoryFile struct {
	*os.File
	repositoryFS *RepositoryFS
	closeOnce    sync.Once
	closeErr     error
}

func newRepositoryFile(file *os.File, repositoryFS *RepositoryFS) *RepositoryFile {
	return &RepositoryFile{File: file, repositoryFS: repositoryFS}
}

func (f *RepositoryFile) Close() error {
	if f == nil {
		return nil
	}
	f.closeOnce.Do(func() {
		fileErr := f.File.Close()
		rootErr := f.repositoryFS.Close()
		f.closeErr = errors.Join(fileErr, rootErr)
	})
	return f.closeErr
}

func (r *RepositoryFS) RepositoryID() uuid.UUID {
	if r == nil {
		return uuid.Nil
	}
	return r.repositoryID
}

// VerifyIdentity re-reads the marker through the held root immediately before
// a catalog mutation. It detects a replaced mount or repository identity
// change after the handle was opened.
func (r *RepositoryFS) VerifyIdentity() error {
	root, done, err := r.withRoot()
	if err != nil {
		return err
	}
	defer done()
	marker, err := root.ReadFile(".lumiliorepo")
	if err != nil {
		return classifyStorageLocationError(".lumiliorepo", err)
	}
	return r.identities().VerifyMarker(marker, r.repositoryID)
}

func (r *RepositoryFS) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	err := r.root.Close()
	if r.release != nil {
		r.release()
		r.release = nil
	}
	return err
}

func (r *RepositoryFS) withRoot() (*os.Root, func(), error) {
	if r == nil {
		return nil, nil, ErrRepositoryFSClosed
	}
	r.mu.RLock()
	if r.closed || r.root == nil {
		r.mu.RUnlock()
		return nil, nil, ErrRepositoryFSClosed
	}
	return r.root, r.mu.RUnlock, nil
}

func (r *RepositoryFS) OpenMedia(repositoryPath layout.Path) (*os.File, error) {
	if !repositoryPath.IsMedia() {
		return nil, layout.ErrPathNamespace
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return nil, err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return nil, err
	}
	defer done()
	opened, err := root.Open(local)
	if err != nil {
		return nil, classifyRepositoryEntryError(repositoryPath.String(), err)
	}
	info, err := opened.Stat()
	if err != nil {
		_ = opened.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = opened.Close()
		return nil, fmt.Errorf("%w: %s is not a regular file", ErrRepositoryEntryUnsupported, repositoryPath.String())
	}
	return opened, nil
}

func (r *RepositoryFS) OpenPrivate(repositoryPath layout.Path) (*os.File, error) {
	if !repositoryPath.IsPrivate() {
		return nil, layout.ErrPathNamespace
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return nil, err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return nil, err
	}
	defer done()
	return root.Open(local)
}

func (r *RepositoryFS) OpenPrivateFile(repositoryPath layout.Path, flag int, perm fs.FileMode) (*os.File, error) {
	if !repositoryPath.IsPrivate() {
		return nil, layout.ErrPathNamespace
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return nil, err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return nil, err
	}
	defer done()
	return root.OpenFile(local, flag, perm)
}

func (r *RepositoryFS) ReadPrivateFile(repositoryPath layout.Path) ([]byte, error) {
	if !repositoryPath.IsPrivate() {
		return nil, layout.ErrPathNamespace
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return nil, err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return nil, err
	}
	defer done()
	return root.ReadFile(local)
}

// WritePrivateFileAtomic replaces one private-workspace file only after the
// complete stream is durable. A failed write leaves the previous file intact.
func (r *RepositoryFS) WritePrivateFileAtomic(repositoryPath layout.Path, reader io.Reader, perm fs.FileMode) (int64, error) {
	if !repositoryPath.IsPrivate() {
		return 0, layout.ErrPathNamespace
	}
	destination, err := repositoryPath.Local()
	if err != nil {
		return 0, err
	}
	temporary, err := layout.Temp().Local()
	if err != nil {
		return 0, err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return 0, err
	}
	defer done()
	if err := mkdirPrivateTemp(root); err != nil {
		return 0, err
	}
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return 0, err
	}
	cleanup := true
	defer func() {
		_ = file.Close()
		if cleanup {
			_ = root.Remove(temporary)
		}
	}()
	written, err := io.Copy(file, reader)
	if err != nil {
		return written, err
	}
	if written == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	if err := file.Sync(); err != nil {
		return written, err
	}
	if err := file.Close(); err != nil {
		return written, err
	}
	if err := root.Rename(temporary, destination); err != nil {
		return written, err
	}
	cleanup = false
	return written, syncRootDirectory(root, path.Dir(repositoryPath.String()))
}

// linkImmutable gives the complete temporary file its immutable name as a
// second hard link, which the filesystem refuses when the name exists. Tests
// replace it to stand in for a volume without hard links; the filesystem-image
// jobs exercise the real refusal on FAT32 and exFAT.
var linkImmutable = func(root *os.Root, oldname, newname string) error {
	return root.Link(oldname, newname)
}

// WritePrivateFileImmutable publishes a private-workspace file without ever
// replacing an existing destination. A retry may reuse an existing regular
// file only when its complete content is byte-for-byte identical; a different
// file at the immutable path is a conflict and remains untouched.
//
// FAT32 and exFAT have no hard links, so there the name is published by a
// rename after an existence check, the way the trash and staging moves are.
// The asset work fence admits one publisher per artifact identity, so nothing
// can appear at the name between the check and the rename.
func (r *RepositoryFS) WritePrivateFileImmutable(repositoryPath layout.Path, reader io.Reader, perm fs.FileMode) (int64, error) {
	if !repositoryPath.IsPrivate() {
		return 0, layout.ErrPathNamespace
	}
	if reader == nil {
		return 0, errors.New("immutable file reader is required")
	}
	destination, err := repositoryPath.Local()
	if err != nil {
		return 0, err
	}
	temporary, err := layout.Temp().Local()
	if err != nil {
		return 0, err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return 0, err
	}
	defer done()
	if err := mkdirPrivateTemp(root); err != nil {
		return 0, err
	}
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return 0, err
	}
	cleanup := true
	defer func() {
		_ = file.Close()
		if cleanup {
			_ = root.Remove(temporary)
		}
	}()

	digest := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, digest), reader)
	if err != nil {
		return written, err
	}
	if written == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	if err := file.Sync(); err != nil {
		return written, err
	}
	if err := file.Close(); err != nil {
		return written, err
	}

	if err := linkImmutable(root, temporary, destination); err != nil {
		if !errors.Is(err, fs.ErrExist) {
			_, statErr := root.Lstat(destination)
			switch {
			case errors.Is(statErr, fs.ErrNotExist):
				// No hard links on this volume: the name is free, so the
				// complete file takes it by rename.
				if renameErr := root.Rename(temporary, destination); renameErr != nil {
					return written, fmt.Errorf("publish immutable file by rename: %w (link: %v)", renameErr, err)
				}
				cleanup = false
				if err := syncRootDirectory(root, path.Dir(repositoryPath.String())); err != nil {
					return written, err
				}
				return written, nil
			case statErr != nil:
				return written, statErr
			}
			// The name is taken: adopt it only when its content is identical.
		}
		existingSize, existingDigest, compareErr := hashRootRegularFile(root, destination)
		if compareErr != nil {
			return written, compareErr
		}
		if existingSize != written || !equalDigest(existingDigest, digest.Sum(nil)) {
			return written, fmt.Errorf("%w: %s", ErrRepositoryImmutableConflict, repositoryPath.String())
		}
		return existingSize, nil
	}
	if err := syncRootDirectory(root, path.Dir(repositoryPath.String())); err != nil {
		return written, err
	}
	if err := root.Remove(temporary); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return written, err
	}
	cleanup = false
	if err := syncRootDirectory(root, path.Dir(repositoryPath.String())); err != nil {
		return written, err
	}
	return written, nil
}

func hashRootRegularFile(root *os.Root, name string) (int64, []byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return 0, nil, err
	}
	if !info.Mode().IsRegular() {
		return 0, nil, fmt.Errorf("%w: immutable destination is not a regular file", ErrRepositoryImmutableConflict)
	}
	file, err := root.Open(name)
	if err != nil {
		return 0, nil, err
	}
	defer file.Close()
	digest := sha256.New()
	size, err := io.Copy(digest, file)
	if err != nil {
		return 0, nil, err
	}
	return size, digest.Sum(nil), nil
}

func equalDigest(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var difference byte
	for index := range left {
		difference |= left[index] ^ right[index]
	}
	return difference == 0
}

func (r *RepositoryFS) StatPrivate(repositoryPath layout.Path) (fs.FileInfo, error) {
	if !repositoryPath.IsPrivate() {
		return nil, layout.ErrPathNamespace
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return nil, err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return nil, err
	}
	defer done()
	return root.Stat(local)
}

func (r *RepositoryFS) MkdirAllPrivate(repositoryPath layout.Path, perm fs.FileMode) error {
	return r.mkdirAll(repositoryPath, true, perm)
}

func (r *RepositoryFS) MkdirAllMedia(repositoryPath layout.Path, perm fs.FileMode) error {
	return r.mkdirAll(repositoryPath, false, perm)
}

func (r *RepositoryFS) mkdirAll(repositoryPath layout.Path, private bool, perm fs.FileMode) error {
	if (private && !repositoryPath.IsPrivate()) || (!private && !repositoryPath.IsMedia()) {
		return layout.ErrPathNamespace
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return err
	}
	defer done()
	return root.MkdirAll(local, perm)
}

func (r *RepositoryFS) RemovePrivate(repositoryPath layout.Path) error {
	if !repositoryPath.IsPrivate() {
		return layout.ErrPathNamespace
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return err
	}
	defer done()
	return root.Remove(local)
}

// RemoveAllPrivate removes a private directory and everything below it. It
// ends an operation that owns a whole directory, such as an upload session.
func (r *RepositoryFS) RemoveAllPrivate(repositoryPath layout.Path) error {
	if !repositoryPath.IsPrivate() || repositoryPath == layout.Root() {
		return layout.ErrPathNamespace
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return err
	}
	defer done()
	return root.RemoveAll(local)
}

// mkdirPrivateTemp makes sure the atomic-write temporaries directory exists;
// a repository opened before its tree was repaired may lack it.
func mkdirPrivateTemp(root *os.Root) error {
	local, err := layout.TempDir().Local()
	if err != nil {
		return err
	}
	return root.MkdirAll(local, 0o700)
}

// PrivateFile is one regular application-owned file discovered below a
// validated private repository directory. Callers receive repository-relative
// paths only; the rooted filesystem capability never leaks an absolute path.
type PrivateFile struct {
	Path    layout.Path
	Size    int64
	ModTime time.Time
}

// ListPrivateFiles walks one private subtree without following or accepting
// non-regular entries. It is the bounded capability used by artifact garbage
// collection; ordinary media code must not inspect the application-owned tree.
func (r *RepositoryFS) ListPrivateFiles(ctx context.Context, directory layout.Path) ([]PrivateFile, error) {
	if ctx == nil {
		return nil, errors.New("private file walk context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !directory.IsPrivate() {
		return nil, layout.ErrPathNamespace
	}
	root, done, err := r.withRoot()
	if err != nil {
		return nil, err
	}
	defer done()
	files := make([]PrivateFile, 0)
	err = fs.WalkDir(root.FS(), directory.String(), func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) && name == directory.String() {
				return fs.SkipDir
			}
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: private entry %s is not a regular file", ErrRepositoryEntryUnsupported, name)
		}
		privatePath, err := layout.Parse(name)
		if err != nil {
			return err
		}
		files = append(files, PrivateFile{Path: privatePath, Size: info.Size(), ModTime: info.ModTime()})
		return nil
	})
	return files, err
}

func (r *RepositoryFS) StatMedia(repositoryPath layout.Path) (fs.FileInfo, error) {
	if !repositoryPath.IsMedia() {
		return nil, layout.ErrPathNamespace
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return nil, err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return nil, err
	}
	defer done()
	return root.Stat(local)
}

// LocalMediaPath is the only adapter for native tools that require a host
// filename. It verifies the rooted path immediately before deriving it.
func (r *RepositoryFS) LocalMediaPath(repositoryPath layout.Path) (string, error) {
	opened, err := r.OpenMedia(repositoryPath)
	if err != nil {
		return "", err
	}
	if err := opened.Close(); err != nil {
		return "", err
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return "", err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return "", err
	}
	defer done()
	return filepath.Join(root.Name(), local), nil
}

// LocalPrivatePath is the private-workspace equivalent used only when a native
// tool requires a filename instead of an opened file.
func (r *RepositoryFS) LocalPrivatePath(repositoryPath layout.Path) (string, error) {
	opened, err := r.OpenPrivate(repositoryPath)
	if err != nil {
		return "", err
	}
	info, statErr := opened.Stat()
	closeErr := opened.Close()
	if statErr != nil {
		return "", statErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %s is not a regular file", ErrRepositoryEntryUnsupported, repositoryPath.String())
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return "", err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return "", err
	}
	defer done()
	return filepath.Join(root.Name(), local), nil
}

func (r *RepositoryFS) InspectMedia(ctx context.Context, repositoryPath layout.Path, mode HashMode) (FileObservation, error) {
	if err := ctx.Err(); err != nil {
		return FileObservation{}, err
	}
	if !repositoryPath.IsMedia() {
		return FileObservation{}, layout.ErrPathNamespace
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return FileObservation{}, err
	}
	root, done, err := r.withRoot()
	if err != nil {
		return FileObservation{}, err
	}
	defer done()
	lstat, err := root.Lstat(local)
	if err != nil {
		return FileObservation{}, classifyRepositoryEntryError(repositoryPath.String(), err)
	}
	kind := EntryKindRegular
	if lstat.Mode()&os.ModeSymlink != 0 {
		kind = EntryKindSymlink
	} else if !lstat.Mode().IsRegular() {
		return FileObservation{}, fmt.Errorf("%w: %s", ErrRepositoryEntryUnsupported, repositoryPath.String())
	}
	opened, err := root.Open(local)
	if err != nil {
		return FileObservation{}, classifyRepositoryEntryError(repositoryPath.String(), err)
	}
	defer opened.Close()
	before, err := opened.Stat()
	if err != nil {
		return FileObservation{}, err
	}
	if !before.Mode().IsRegular() {
		return FileObservation{}, fmt.Errorf("%w: %s target is not regular", ErrRepositoryEntryUnsupported, repositoryPath.String())
	}
	identityKind, identity, changeTime := r.identities().FileIdentity(opened, before)
	observation := newFileObservation(r.repositoryID, repositoryPath, kind, before, identityKind, identity, changeTime)
	if mode == HashQuick || mode == HashQuickAndFull {
		quick, hashErr := hashutil.CalculateQuickHash(opened, before.Size(), hashutil.AlgorithmBLAKE3)
		if hashErr != nil {
			return FileObservation{}, hashErr
		}
		observation.QuickFingerprint = &quick
		version := hashutil.QuickFingerprintVersion
		observation.QuickFingerprintVer = &version
	}
	if mode == HashFull || mode == HashQuickAndFull {
		full, hashErr := hashutil.CalculateReaderHash(io.NewSectionReader(opened, 0, before.Size()), hashutil.AlgorithmBLAKE3)
		if hashErr != nil {
			return FileObservation{}, hashErr
		}
		observation.ContentHash = &full
	}
	if err := ctx.Err(); err != nil {
		return FileObservation{}, err
	}
	after, err := opened.Stat()
	if err != nil {
		return FileObservation{}, err
	}
	afterKind, afterIdentity, afterChange := r.identities().FileIdentity(opened, after)
	afterObservation := newFileObservation(r.repositoryID, repositoryPath, kind, after, afterKind, afterIdentity, afterChange)
	if observation.ObservationToken != afterObservation.ObservationToken {
		return FileObservation{}, fmt.Errorf("%w: %s", ErrRepositoryFileUnstable, repositoryPath.String())
	}
	return observation, nil
}

func (r *RepositoryFS) Revalidate(ctx context.Context, expected FileObservation) error {
	if expected.RepositoryID != r.RepositoryID() {
		return fmt.Errorf("%w: observation belongs to %s", ErrRepositoryIDMismatch, expected.RepositoryID)
	}
	current, err := r.InspectMedia(ctx, expected.Path, HashNone)
	if err != nil {
		return err
	}
	if current.ObservationToken != expected.ObservationToken {
		return fmt.Errorf("%w: %s", ErrRepositoryFileUnstable, expected.Path.String())
	}
	return nil
}

func (r *RepositoryFS) observeNodeWithHeldRoot(
	ctx context.Context,
	root *os.Root,
	repositoryPath layout.Path,
	directory bool,
) (FileObservation, error) {
	if !directory {
		return r.observeMediaWithHeldRoot(ctx, root, repositoryPath)
	}
	local, err := repositoryPath.Local()
	if err != nil {
		return FileObservation{}, err
	}
	opened, err := root.Open(local)
	if err != nil {
		return FileObservation{}, err
	}
	defer opened.Close()
	info, err := opened.Stat()
	if err != nil || !info.IsDir() {
		return FileObservation{}, ErrRepositoryEntryUnsupported
	}
	identityKind, identity, changeTime := r.identities().FileIdentity(opened, info)
	return newFileObservation(r.repositoryID, repositoryPath, EntryKindDirectory, info, identityKind, identity, changeTime), nil
}

// observeMediaWithHeldRoot avoids reacquiring the RepositoryFS mutex while a
// walk already holds it. The walk performs no content read between metadata
// snapshots, so one opened-handle snapshot is sufficient; content consumers
// compare the observation token again before committing their work.
func (r *RepositoryFS) observeMediaWithHeldRoot(ctx context.Context, root *os.Root, repositoryPath layout.Path) (FileObservation, error) {
	local, err := repositoryPath.Local()
	if err != nil {
		return FileObservation{}, err
	}
	if err := ctx.Err(); err != nil {
		return FileObservation{}, err
	}
	lstat, err := root.Lstat(local)
	if err != nil {
		return FileObservation{}, err
	}
	kind := EntryKindRegular
	if lstat.Mode()&os.ModeSymlink != 0 {
		kind = EntryKindSymlink
	} else if !lstat.Mode().IsRegular() {
		return FileObservation{}, ErrRepositoryEntryUnsupported
	}
	opened, err := root.Open(local)
	if err != nil {
		return FileObservation{}, err
	}
	defer opened.Close()
	before, err := opened.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return FileObservation{}, ErrRepositoryEntryUnsupported
	}
	identityKind, identity, changeTime := r.identities().FileIdentity(opened, before)
	return newFileObservation(r.repositoryID, repositoryPath, kind, before, identityKind, identity, changeTime), nil
}

func newFileObservation(repositoryID uuid.UUID, repositoryPath layout.Path, kind EntryKind, info fs.FileInfo, identityKind, identity *string, changeTime *int64) FileObservation {
	observation := FileObservation{
		RepositoryID:     repositoryID,
		Path:             repositoryPath,
		EntryKind:        kind,
		Size:             info.Size(),
		ModTimeNS:        info.ModTime().UTC().UnixNano(),
		ChangeTimeNS:     changeTime,
		FileIdentityKind: identityKind,
		FileIdentity:     identity,
	}
	observation.ObservationToken = observationToken(observation)
	return observation
}

func observationToken(observation FileObservation) string {
	parts := []string{
		observation.RepositoryID.String(), observation.Path.String(), string(observation.EntryKind),
		strconv.FormatInt(observation.Size, 10), strconv.FormatInt(observation.ModTimeNS, 10),
	}
	if observation.ChangeTimeNS != nil {
		parts = append(parts, strconv.FormatInt(*observation.ChangeTimeNS, 10))
	}
	if observation.FileIdentityKind != nil {
		parts = append(parts, *observation.FileIdentityKind)
	}
	if observation.FileIdentity != nil {
		parts = append(parts, *observation.FileIdentity)
	}
	digest := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return fmt.Sprintf("obs-v1:%x", digest[:])
}
