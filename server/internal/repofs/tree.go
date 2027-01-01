package repofs

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/native/hostfs"
)

// tree is one opened Repository root. Every name is confined by os.Root, so an
// entry cannot escape (11).
type tree struct {
	root *os.Root
	dir  string
	link func(root *os.Root, from, to string) error // Env.Link; nil: os.Root.Link
	// rename is Env.RenameNoReplace; nil: hostfs.RenameNoReplace.
	rename func(fromDir *os.File, fromName string, toDir *os.File, toName string) error
	// syncDirectory is Env.SyncDirectory; nil: hostfs.SyncDirectory.
	syncDirectory func(*os.File) error
}

func openTree(dir string, env Env) (*tree, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, unreachable(dir, err)
	}
	return &tree{root: r, dir: dir, link: env.Link, rename: env.RenameNoReplace, syncDirectory: env.SyncDirectory}, nil
}

// unreachable classifies a failed open of the root or read of its marker as the
// old classifyStorageLocationError did: permission keeps its os error; every
// other cause is offline, formatted with %v so it never matches fs.ErrNotExist
// (amendment 472; legacy: storage/repository_fs.go:187-196).
func unreachable(name string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("repofs: %s: %w", name, err)
	}
	return fmt.Errorf("%w: %s: %v", ErrOffline, name, err) //nolint:errorlint // the cause is %v on purpose: an unreachable root never matches fs.ErrNotExist (amendment 472)
}

// verifyMarker is the old OpenContext's marker read and VerifyMarker: a missing
// marker is offline, an invalid one or another id is a marker identity error.
func (t *tree) verifyMarker(repo id.ID) error {
	data, err := t.root.ReadFile(RepoMarkerName)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s is missing", ErrOffline, RepoMarkerName)
	}
	if err != nil {
		return unreachable(t.abs(RepoMarkerName), err)
	}
	r := DecodeRepoMarker(data)
	if r.State != MarkerValid {
		return fmt.Errorf("%w: marker is %s", ErrMarkerIdentity, r.State)
	}
	if r.Marker.ID() != repo {
		return fmt.Errorf("%w: marker names %s", ErrMarkerIdentity, r.Marker.ID())
	}
	return nil
}

func (t *tree) close() { _ = t.root.Close() }

func (t *tree) abs(name string) string { return filepath.Join(t.dir, filepath.FromSlash(name)) }

// FileIdentity is what a move saw: the device and inode of the file, with its
// size and mtime. An Undo compares it before it acts (DESIGN 6.8, amendment 052).
type FileIdentity struct {
	Dev, Ino uint64
	Size     int64
	MtimeNs  int64
}

// identityOf is the identity of the file at name, whose FileInfo is info.
func (t *tree) identityOf(name string, info fs.FileInfo) FileIdentity {
	dev, ino := t.devIno(name, info)
	return FileIdentity{Dev: dev, Ino: ino, Size: info.Size(), MtimeNs: info.ModTime().UnixNano()}
}

// Same reports the same file: device, inode (not zero), size and mtime, all
// equal (DESIGN 6.8, amendment 428). The inode alone is not enough: a file removed and created again
// often gets the same inode back (amendment 052).
func (a FileIdentity) Same(b FileIdentity) bool {
	return a.Dev == b.Dev && a.Ino == b.Ino && a.Ino != 0 && a.Size == b.Size && a.MtimeNs == b.MtimeNs
}

// syncDir fsyncs the directory name and returns what failed. A caller whose
// legacy counterpart ignores the error discards it.
func (t *tree) syncDir(name string) error {
	d, err := t.root.Open(name)
	if err != nil {
		return err
	}
	return errors.Join(t.syncOpened(d), d.Close())
}

func (t *tree) syncOpened(d *os.File) error {
	if t.syncDirectory != nil {
		return t.syncDirectory(d)
	}
	return hostfs.SyncDirectory(d)
}

func (t *tree) syncFile(name string) error {
	f, err := t.root.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// mkdirs creates a directory and its parents with perm minus the umask.
func (t *tree) mkdirs(name string, perm fs.FileMode) error {
	if name == "." || name == "" {
		return nil
	}
	return t.root.MkdirAll(name, perm)
}

// createExclusive creates name O_EXCL at perm, writes data, fsyncs and closes.
func (t *tree) createExclusive(name string, data []byte, perm fs.FileMode) error {
	f, err := t.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = t.root.Remove(name)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = t.root.Remove(name)
		return err
	}
	return f.Close()
}

// writeTemp writes data to a fresh `work/tmp/<uuid>` and returns its name.
func (t *tree) writeTemp(data []byte, perm fs.FileMode, ids id.Source) (string, error) {
	return t.writeTempFrom(byteSource(data), perm, ids)
}

// source is what an immutable publish copies: it can be opened again, for the
// copy and then for the comparison with a file that already holds the name.
// after, when not nil, judges the source once it has been copied (n bytes read
// from rc, the file open for the copy).
type source struct {
	open  func() (io.ReadCloser, error)
	after func(rc io.ReadCloser, n int64) error
}

func byteSource(data []byte) source {
	return source{open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }}
}

// writeTempFrom streams src into a fresh `work/tmp/<uuid>` (created exclusively,
// fsynced) and returns its name; nothing is left behind on an error.
func (t *tree) writeTempFrom(src source, perm fs.FileMode, ids id.Source) (string, error) {
	dir := path.Join(PrivateRoot, tempDir)
	if err := t.mkdirs(dir, 0o700); err != nil {
		return "", err
	}
	in, err := src.open()
	if err != nil {
		return "", err
	}
	defer func() { _ = in.Close() }()
	name := path.Join(dir, ids.New().String())
	f, err := t.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, in)
	if err == nil && src.after != nil {
		err = src.after(in, n)
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		_ = f.Close()
		_ = t.root.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = t.root.Remove(name)
		return "", err
	}
	return name, nil
}

// atomicWrite is the general atomic private write (4.3): temp under work/tmp,
// fsync, rename over the name, directory fsync.
func (t *tree) atomicWrite(name string, data []byte, perm fs.FileMode, ids id.Source) error {
	tmp, err := t.writeTemp(data, perm, ids)
	if err != nil {
		return err
	}
	if err := t.root.Rename(tmp, name); err != nil {
		_ = t.root.Remove(tmp)
		return err
	}
	t.share(name, perm)
	return t.syncDir(path.Dir(name))
}

// share gives a file made at perm under `work/`, and now at name, the access of
// its new directory, unless perm is private. Where that fails it stays as
// closed as `work/` is, which is no reason to undo a write that is done.
func (t *tree) share(name string, perm fs.FileMode) {
	if perm&0o077 != 0 {
		_ = hostfs.InheritAccess(t.abs(name))
	}
}

// publishImmutable writes data at name and never replaces: a file already
// there with the same bytes is accepted, with other bytes it is
// ErrImmutableConflict (adopted false). The bytes go through a unique temp and
// a hard link; when the link fails for a reason other than "exists" (a volume
// without links) and the name is free, the fsynced temp takes it by rename
// after an Lstat, as the old server did (contract 4.4, legacy
// repository_fs.go:492-506).
func (t *tree) publishImmutable(name string, data []byte, perm fs.FileMode, ids id.Source) (created bool, err error) {
	return t.publishStream(name, byteSource(data), perm, ids, func(t *tree, name string) error { return t.sameBytes(name, byteSource(data)) })
}

// publishStream is publishImmutable over a source that is copied, never held
// whole in memory (amendment 462). taken answers a name that is already taken
// (nil adopts it); the caller owns that rule (amendment 463).
func (t *tree) publishStream(name string, data source, perm fs.FileMode, ids id.Source, taken func(t *tree, name string) error) (created bool, err error) {
	tmp, err := t.writeTempFrom(data, perm, ids)
	if err != nil {
		return false, err
	}
	defer func() { _ = t.root.Remove(tmp) }()
	if err := t.mkdirs(path.Dir(name), 0o755); err != nil {
		return false, err
	}
	lerr := t.linkOnce(tmp, name)
	switch {
	case lerr == nil:
		t.share(name, perm)
		// As the old write: fsync after the link, remove the temp, fsync again.
		if err := t.syncDir(path.Dir(name)); err != nil {
			return true, err
		}
		if err := t.root.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return true, err
		}
	case errors.Is(lerr, fs.ErrExist):
		return false, taken(t, name)
	default:
		_, serr := t.root.Lstat(name)
		switch {
		case errors.Is(serr, fs.ErrNotExist):
			if err := t.root.Rename(tmp, name); err != nil {
				return false, fmt.Errorf("publish immutable file by rename: %w (link: %w)", err, lerr)
			}
			t.share(name, perm)
		case serr != nil:
			return false, serr
		default:
			return false, taken(t, name)
		}
	}
	if err := t.syncDir(path.Dir(name)); err != nil {
		return true, err
	}
	return true, nil
}

// sameBytes answers a name that is taken: identical bytes are adopted (nil),
// other bytes are ErrImmutableConflict. Both are read streaming.
func (t *tree) sameBytes(name string, data source) error {
	existing, err := t.root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = existing.Close() }()
	in, err := data.open()
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	a, b := make([]byte, 32<<10), make([]byte, 32<<10)
	for {
		na, ea := io.ReadFull(existing, a)
		nb, eb := io.ReadFull(in, b)
		if ea != nil && !errors.Is(ea, io.EOF) && !errors.Is(ea, io.ErrUnexpectedEOF) {
			return ea
		}
		if eb != nil && !errors.Is(eb, io.EOF) && !errors.Is(eb, io.ErrUnexpectedEOF) {
			return eb
		}
		if na != nb || !bytes.Equal(a[:na], b[:nb]) {
			return ErrImmutableConflict
		}
		if ea != nil || eb != nil { // both short, equal lengths: the end
			return nil
		}
	}
}

// adoptArtifact answers a taken artifact name (DESIGN 11, A3-A5): a regular
// file of at least one byte is adopted whatever its bytes, a symlink being
// followed inside the tree; any other entry is ErrImmutableConflict and a
// failed Stat is its error.
func adoptArtifact(t *tree, name string) error {
	info, err := t.root.Stat(name)
	if err != nil {
		return err
	}
	if info.Mode().IsRegular() && info.Size() > 0 {
		return nil
	}
	return fmt.Errorf("%w: artifact name holds no artifact: %s", ErrImmutableConflict, name)
}

func (t *tree) linkOnce(from, to string) error {
	if t.link != nil {
		return t.link(t.root, from, to)
	}
	return t.root.Link(from, to)
}

// moveOpts says how a move treats what its callers know: the parents of the
// destination and the volume without hard links.
type moveOpts struct {
	// parents, when not zero, creates the destination's parent directories with
	// that mode. A move toward the trash passes zero: a missing trash directory
	// is a refusal (trash-record-on-disk F2 `absent`; contract 7.1 dir 0700).
	parents fs.FileMode
	// copyFallback copies with O_EXCL, fsyncs and removes the source when the
	// link fails for a reason other than "exists" (contract 5, 11). Without it
	// the move falls back to the no-replace rename (amendment 428).
	copyFallback bool
}

// moveNoReplace is a hard link then an unlink of the source (with
// moveOpts.copyFallback, an exclusive copy then an unlink). It never replaces.
// On Windows it is one no-replace rename where the volume has it: there a
// program that has the file open can refuse the unlink of both names, and the
// file would be left at the two.
// A destination that is already the source's own file is a taken destination:
// an interrupted move is finished only by the recovery of a receipt (9.2).
func (t *tree) moveNoReplace(from, to string, o moveOpts) (FileIdentity, error) {
	src, err := t.root.Lstat(from)
	if err != nil {
		return FileIdentity{}, err
	}
	if !src.Mode().IsRegular() {
		return FileIdentity{}, fmt.Errorf("%w: %s is not a regular file", ErrEntryUnsupported, from)
	}
	if _, derr := t.root.Lstat(to); derr == nil {
		return FileIdentity{}, fmt.Errorf("%w: %s", ErrDestinationExists, to)
	} else if !errors.Is(derr, fs.ErrNotExist) {
		return FileIdentity{}, derr
	}
	if o.parents != 0 {
		if err := t.mkdirs(path.Dir(to), o.parents); err != nil {
			return FileIdentity{}, err
		}
	}
	if renameFirst && t.link == nil && t.rename == nil {
		if o.copyFallback { // the server wrote it: durable before the name is
			if err := t.syncFile(from); err != nil {
				return FileIdentity{}, err
			}
		}
		id, err := t.renameNoReplace(from, to, nil)
		if !errors.Is(err, errors.ErrUnsupported) {
			return id, err
		}
	}
	switch lerr := t.linkOnce(from, to); {
	case lerr == nil:
		if err := t.syncFile(to); err != nil {
			_ = t.root.Remove(to)
			return FileIdentity{}, err
		}
	case errors.Is(lerr, fs.ErrExist):
		return FileIdentity{}, fmt.Errorf("%w: %s", ErrDestinationExists, to)
	case o.copyFallback:
		if err := t.copyExclusive(from, to, src.Mode().Perm()); err != nil {
			return FileIdentity{}, err
		}
	default:
		// No copy fallback (the TrashFS moves) and the link failed for a reason
		// other than "exists": one no-replace rename between the parent
		// directories, both opened through the root (amendment 428).
		return t.renameNoReplace(from, to, lerr)
	}
	if err := t.root.Remove(from); err != nil {
		// The source is still in place: take the second name back (F4).
		_ = t.root.Remove(to)
		return FileIdentity{}, err
	}
	// The destination's directory, then the source's, both attempted (legacy
	// repository_trash_fs.go:91-94; DESIGN 11: nil means both are durable).
	if err := errors.Join(t.syncDir(path.Dir(to)), t.syncDir(path.Dir(from))); err != nil {
		return FileIdentity{}, err
	}
	dst, err := t.root.Lstat(to)
	if err != nil {
		return FileIdentity{}, err
	}
	return t.identityOf(to, dst), nil
}

// renameNoReplace is the move of a volume that refuses hard links (lerr is its
// refusal), and of Windows: one no-replace rename (renameat2 RENAME_NOREPLACE and its kin), never a check
// then a rename. A taken destination is ErrDestinationExists; a filesystem
// that cannot refuse to replace is ErrEntryUnsupported, and nothing has moved.
func (t *tree) renameNoReplace(from, to string, lerr error) (FileIdentity, error) {
	fromDir, err := t.root.Open(path.Dir(from))
	if err != nil {
		return FileIdentity{}, err
	}
	defer func() { _ = fromDir.Close() }()
	toDir, err := t.root.Open(path.Dir(to))
	if err != nil {
		return FileIdentity{}, err
	}
	defer func() { _ = toDir.Close() }()
	rename := t.rename
	if rename == nil {
		rename = hostfs.RenameNoReplace
	}
	switch rerr := rename(fromDir, path.Base(from), toDir, path.Base(to)); {
	case rerr == nil:
	case errors.Is(rerr, fs.ErrExist):
		return FileIdentity{}, fmt.Errorf("%w: %s", ErrDestinationExists, to)
	case errors.Is(rerr, errors.ErrUnsupported):
		return FileIdentity{}, fmt.Errorf("%w: the volume has no no-replace rename: %w", ErrEntryUnsupported, rerr)
	default:
		return FileIdentity{}, errors.Join(fmt.Errorf("move %s by no-replace rename: %w", from, rerr), lerr)
	}
	if err := errors.Join(t.syncOpened(toDir), t.syncOpened(fromDir)); err != nil {
		return FileIdentity{}, err
	}
	dst, err := t.root.Lstat(to)
	if err != nil {
		return FileIdentity{}, err
	}
	return t.identityOf(to, dst), nil
}

// copyExclusive copies from to a new file `to` (O_EXCL), fsyncs it and its
// directory. A file it did not create is never removed.
func (t *tree) copyExclusive(from, to string, perm fs.FileMode) error {
	in, err := t.root.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := t.root.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w: %s", ErrDestinationExists, to)
	}
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = t.root.Remove(to)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = t.root.Remove(to)
		return err
	}
	if err := out.Close(); err != nil {
		_ = t.root.Remove(to)
		return err
	}
	if err := t.syncDir(path.Dir(to)); err != nil {
		_ = t.root.Remove(to)
		return err
	}
	return nil
}

// dropDuplicate removes drop only when it names the same file as keep (F11).
func (t *tree) dropDuplicate(keep, drop string) error {
	k, err := t.root.Lstat(keep)
	if err != nil {
		return err
	}
	d, err := t.root.Lstat(drop)
	if err != nil {
		return err
	}
	if !os.SameFile(k, d) {
		return fmt.Errorf("%w: %s and %s are different files", ErrDestinationExists, keep, drop)
	}
	if err := t.root.Remove(drop); err != nil {
		return err
	}
	return t.syncDir(path.Dir(drop))
}

// requireRealDirs Lstats `.lumilio` and every directory from it down to name
// (a private path) and refuses with ErrEntryUnsupported when one exists and is
// not a real directory: os.Root would follow an in-tree symlink (11, amendment
// 431). An absent directory is not refused; the caller's own answer stands.
func (t *tree) requireRealDirs(name string) error {
	cur := ""
	for _, part := range strings.Split(name, "/") {
		cur = path.Join(cur, part)
		info, err := t.root.Lstat(cur)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case !info.IsDir():
			return fmt.Errorf("%w: %s is not a directory", ErrEntryUnsupported, cur)
		}
	}
	return nil
}

// removeEmptyUpTo removes empty directories from name up to, not including, stop.
func (t *tree) removeEmptyUpTo(name, stop string) {
	for name != stop && name != "." && name != "" && strings.HasPrefix(name, stop+"/") {
		if err := t.root.Remove(name); err != nil {
			return
		}
		name = path.Dir(name)
	}
}

func (t *tree) readDir(name string) ([]fs.DirEntry, error) {
	d, err := t.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	return d.ReadDir(-1)
}

func (t *tree) exists(name string) (bool, error) {
	_, err := t.root.Lstat(name)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	}
	return false, err
}

// readAllBounded reads a regular file up to max bytes (limit <= 0: no bound).
func (t *tree) readAllBounded(name string, limit int64) ([]byte, error) {
	f, err := t.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var r io.Reader = f
	if limit > 0 {
		r = io.LimitReader(f, limit+1)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if limit > 0 && int64(len(b)) > limit {
		return nil, fmt.Errorf("repofs: %s is larger than %d bytes", name, limit)
	}
	return b, nil
}
