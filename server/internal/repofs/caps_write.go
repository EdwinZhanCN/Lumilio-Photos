package repofs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/native/hostfs"
)

func checkAdmission(a proof.Admission, repo Repo) error {
	if !a.Valid() {
		return fmt.Errorf("%w: zero admission", ErrWrongRepository)
	}
	if !a.Covers(repo.ID) {
		return ErrWrongRepository
	}
	return nil
}

// UploadFS stages uploads and creates originals. Every method but the two
// removals, RemoveStaged and RemoveSession, takes the Repository's admission
// (INV-11; amendment 470: removing staging needs no admission, only the fence
// and the handle) and, where it writes bytes, the bytes
// themselves, never a reader (amendment 252). It cannot overwrite or remove an
// original.
type UploadFS struct{ c *core }

const (
	stagedPerm  fs.FileMode = 0o600
	privateDir  fs.FileMode = 0o700
	publicDir   fs.FileMode = 0o755
	publicFile  fs.FileMode = 0o644
	privateFile fs.FileMode = 0o600
)

// ErrStagedQuarantined: the staged path is under `quarantine/uploads`; it is
// kept for a decision and never written, appended to or committed (legacy
// errStagingQuarantined).
var ErrStagedQuarantined = errors.New("repofs: staged file is quarantined")

// stagedName is the local name of a staged file in `work/uploads/<session>`. A
// path of `quarantine/uploads` parses as a staged path but is refused with
// ErrStagedQuarantined.
func (u UploadFS) stagedName(p Path) (string, error) {
	staged, err := ParseStaged(p.String())
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(staged.String(), path.Join(PrivateRoot, uploadsDir)+"/") {
		return "", fmt.Errorf("%w: %s", ErrStagedQuarantined, p)
	}
	return p.Local()
}

// Stage creates a staged file exclusively at 0600 below a 0700 session
// directory and writes data (5). A file already there is ErrDestinationExists.
func (u UploadFS) Stage(repo Repo, adm proof.Admission, p Path, data []byte) error {
	if err := checkAdmission(adm, repo); err != nil {
		return err
	}
	return u.c.run(repo, func(t *tree) error {
		name, err := u.stagedName(p)
		if err != nil {
			return err
		}
		if err := t.mkdirs(path.Dir(name), privateDir); err != nil {
			return err
		}
		err = t.createExclusive(name, data, stagedPerm)
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%w: %s", ErrDestinationExists, p)
		}
		return err
	})
}

// StageChunk writes chunk-<index> of a session. A chunk of an index whose
// receive the caller has claimed is opened truncating at 0600 (amendment 116,
// upload-chunk); otherwise it is created exclusively.
func (u UploadFS) StageChunk(repo Repo, adm proof.Admission, session id.ID, index int, data []byte, claimed bool) error {
	p, err := UploadChunkPath(session, index)
	if err != nil {
		return err
	}
	if !claimed {
		return u.Stage(repo, adm, p, data)
	}
	if err := checkAdmission(adm, repo); err != nil {
		return err
	}
	return u.c.run(repo, func(t *tree) error {
		name, err := p.Local()
		if err != nil {
			return err
		}
		if err := t.mkdirs(path.Dir(name), privateDir); err != nil {
			return err
		}
		f, err := t.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, stagedPerm)
		if err != nil {
			return err
		}
		if _, err := f.Write(data); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return err
		}
		return f.Close()
	})
}

// Append adds one segment to a staged file; only the append is a fenced call,
// the segment was read from its source before (amendment 252).
func (u UploadFS) Append(repo Repo, adm proof.Admission, p Path, data []byte) error {
	if err := checkAdmission(adm, repo); err != nil {
		return err
	}
	return u.c.run(repo, func(t *tree) error {
		name, err := u.stagedName(p)
		if err != nil {
			return err
		}
		f, err := t.root.OpenFile(name, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		if _, err := f.Write(data); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return err
		}
		return f.Close()
	})
}

// WriteManifest writes `session.json` atomically at 0600 below a 0700 directory.
func (u UploadFS) WriteManifest(repo Repo, adm proof.Admission, session id.ID, m UploadManifest) error {
	if err := checkAdmission(adm, repo); err != nil {
		return err
	}
	data, err := m.Marshal()
	if err != nil {
		return err
	}
	p, err := UploadManifestPath(session)
	if err != nil {
		return err
	}
	return u.c.run(repo, func(t *tree) error {
		name, _ := p.Local()
		if err := t.mkdirs(path.Dir(name), privateDir); err != nil {
			return err
		}
		return t.atomicWrite(name, data, privateFile, u.c.env.ids())
	})
}

// RemoveStaged removes one staged file and its session directory once empty (6).
func (u UploadFS) RemoveStaged(repo Repo, p Path) error {
	return u.c.run(repo, func(t *tree) error {
		name, err := u.stagedName(p)
		if errors.Is(err, ErrStagedQuarantined) {
			return nil // kept for a decision; nothing is touched
		}
		if err != nil {
			return err
		}
		if err := t.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		_ = t.root.Remove(path.Dir(name)) // only if empty
		return nil
	})
}

// RemoveSession removes an upload session directory (a successful commit, or
// the cleaner for a session past its age).
func (u UploadFS) RemoveSession(repo Repo, session id.ID) error {
	p, err := UploadSessionPath(session)
	if err != nil {
		return err
	}
	return u.c.run(repo, func(t *tree) error {
		name, _ := p.Local()
		err := t.root.RemoveAll(name)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

// Quarantine moves the files of an upload session to `quarantine/uploads/<session>`
// one by one, each without replacing, then removes the session directory
// (legacy QuarantineSession; amendment 058 forbids a check-then-rename of the
// directory). A session that is missing or empty is a no-op. `quarantine/` is
// created lazily at 0700 and never cleaned (6).
func (u UploadFS) Quarantine(repo Repo, adm proof.Admission, session id.ID) error {
	if err := checkAdmission(adm, repo); err != nil {
		return err
	}
	from, err := UploadSessionPath(session)
	if err != nil {
		return err
	}
	to, err := QuarantineUploadPath(session)
	if err != nil {
		return err
	}
	return u.c.run(repo, func(t *tree) error {
		src, _ := from.Local()
		dst, _ := to.Local()
		for _, d := range []string{src, dst} {
			if err := t.requireRealDirs(d); err != nil {
				return err
			}
		}
		des, err := t.readDir(src)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && len(des) == 0) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("inspect upload session: %w", err)
		}
		if err := t.mkdirs(dst, privateDir); err != nil {
			return err
		}
		for _, de := range des {
			if _, err := t.moveNoReplace(path.Join(src, de.Name()), path.Join(dst, de.Name()), moveOpts{copyFallback: true}); err != nil {
				return fmt.Errorf("quarantine upload session: %w", err)
			}
		}
		err = t.root.RemoveAll(src)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

// Commit moves a staged file to its media path by hard link then remove, or by
// an exclusive copy when the link fails for a reason other than "exists" (5);
// parents are created 0755; an existing file is never replaced
// (ErrDestinationExists: the caller compares bytes, 3.3).
func (u UploadFS) Commit(repo Repo, adm proof.Admission, staged, target Path) (FileIdentity, error) {
	if err := checkAdmission(adm, repo); err != nil {
		return FileIdentity{}, err
	}
	if !target.IsMedia() {
		return FileIdentity{}, ErrPathNamespace
	}
	var out FileIdentity
	err := u.c.run(repo, func(t *tree) error {
		from, err := u.stagedName(staged)
		if err != nil {
			return err
		}
		to, _ := target.Local()
		out, err = t.moveNoReplace(from, to, moveOpts{parents: publicDir, copyFallback: true})
		if err == nil {
			t.share(to, publicFile) // on Windows an original takes its folder's access
			t.removeEmptyUpTo(path.Dir(from), path.Join(PrivateRoot, uploadsDir))
		}
		return err
	})
	return out, err
}

// CreateNew creates an original exclusively at 0600, never over an existing
// file (ErrDestinationExists), parents 0755.
func (u UploadFS) CreateNew(repo Repo, adm proof.Admission, target Path, data []byte) error {
	if err := checkAdmission(adm, repo); err != nil {
		return err
	}
	if !target.IsMedia() {
		return ErrPathNamespace
	}
	return u.c.run(repo, func(t *tree) error {
		name, _ := target.Local()
		if err := t.mkdirs(path.Dir(name), publicDir); err != nil {
			return err
		}
		err := t.createExclusive(name, data, stagedPerm)
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%w: %s", ErrDestinationExists, target)
		}
		return err
	})
}

// TrashFS moves originals into and out of `.lumilio/trash` and keeps the trash
// records. It can touch no media path but through those two moves.
type TrashFS struct{ c *core }

func trashSide(p Path) bool {
	return p.IsPrivate() && strings.HasPrefix(p.String(), path.Join(PrivateRoot, trashFilesDir)+"/")
}

func (tr TrashFS) checkMove(from, to Path) error {
	if (from.IsMedia() && trashSide(to)) || (trashSide(from) && to.IsMedia()) {
		return nil
	}
	return fmt.Errorf("%w: TrashFS moves between a media path and trash/files only", ErrPathNamespace)
}

// MakeTrashDir creates `trash/files/<id>` (0700) and `trash/info` (0700 when missing).
func (tr TrashFS) MakeTrashDir(repo Repo, trash id.ID) error {
	dir, err := TrashDirPath(trash)
	if err != nil {
		return err
	}
	return tr.c.run(repo, func(t *tree) error {
		if err := t.mkdirs(path.Join(PrivateRoot, trashInfoDir), privateDir); err != nil {
			return err
		}
		name, _ := dir.Local()
		return t.mkdirs(name, privateDir)
	})
}

// WriteInfo writes the info record atomically at 0600.
func (tr TrashFS) WriteInfo(repo Repo, rec TrashRecord) error {
	data, err := rec.Marshal()
	if err != nil {
		return err
	}
	p, err := TrashInfoPath(rec.TrashID)
	if err != nil {
		return err
	}
	return tr.c.run(repo, func(t *tree) error {
		name, _ := p.Local()
		if err := t.mkdirs(path.Dir(name), privateDir); err != nil {
			return err
		}
		return t.atomicWrite(name, data, privateFile, tr.c.env.ids())
	})
}

// moveOptsTo: a move to a media path creates its parents 0755 (F6); a move into
// the trash creates nothing, so a missing trash directory is a refusal (F2
// `absent`). The trash moves never copy: a volume without hard links moves
// by the no-replace rename, or is refused before any file moves (amendment 428).
func moveOptsTo(to Path) moveOpts {
	if to.IsMedia() {
		return moveOpts{parents: publicDir}
	}
	return moveOpts{}
}

// MoveNoReplace is a hard link then an unlink of the source (11). It returns
// the identity of the moved file, which an Undo hands to MoveBack. A
// destination that is already the same file is ErrDestinationExists.
func (tr TrashFS) MoveNoReplace(repo Repo, from, to Path) (FileIdentity, error) {
	if err := tr.checkMove(from, to); err != nil {
		return FileIdentity{}, err
	}
	var out FileIdentity
	err := tr.c.run(repo, func(t *tree) error {
		a, err := from.Local()
		if err != nil {
			return err
		}
		b, err := to.Local()
		if err != nil {
			return err
		}
		out, err = t.moveNoReplace(a, b, moveOptsTo(to))
		return err
	})
	return out, err
}

// MoveBack is the Undo of a MoveNoReplace: it moves the file at `from` to `to`
// only when it is the file the move took (device and inode), otherwise it
// leaves it where it is and answers ErrIdentityChanged (amendment 052).
func (tr TrashFS) MoveBack(repo Repo, from, to Path, moved FileIdentity) error {
	if err := tr.checkMove(from, to); err != nil {
		return err
	}
	return tr.c.run(repo, func(t *tree) error {
		a, err := from.Local()
		if err != nil {
			return err
		}
		b, err := to.Local()
		if err != nil {
			return err
		}
		info, err := t.root.Lstat(a)
		if err != nil {
			return err
		}
		if !t.identityOf(a, info).Same(moved) {
			return ErrIdentityChanged
		}
		_, err = t.moveNoReplace(a, b, moveOptsTo(to))
		return err
	})
}

// DropDuplicateLink removes drop only when it names the same file as keep (F11):
// a move interrupted between its link and its unlink leaves the file under both
// names; recovery keeps one and never removes a different file.
func (tr TrashFS) DropDuplicateLink(repo Repo, keep, drop Path) error {
	if err := tr.checkMove(keep, drop); err != nil {
		return err
	}
	return tr.c.run(repo, func(t *tree) error {
		k, err := keep.Local()
		if err != nil {
			return err
		}
		d, err := drop.Local()
		if err != nil {
			return err
		}
		return t.dropDuplicate(k, d)
	})
}

// RemoveInfo removes `trash/info/<id>.json`; already gone is not an error.
func (tr TrashFS) RemoveInfo(repo Repo, trash id.ID) error {
	p, err := TrashInfoPath(trash)
	if err != nil {
		return err
	}
	return tr.c.run(repo, func(t *tree) error {
		name, _ := p.Local()
		if err := t.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
}

// removeIfPresent is a plain Remove that accepts "already gone".
func (t *tree) removeIfPresent(name string) error {
	if err := t.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Unlink is the permanent removal of a trashed file (F9; INV-29, called only by
// Purge): the file `trash/files/<id>/<name>`, then its directory, then the info
// record, each a plain Remove that accepts "already gone". The first other
// error stops it and the record stays for the next purge.
func (tr TrashFS) Unlink(repo Repo, trash id.ID, name string) error {
	file, err := TrashFilePath(trash, name)
	if err != nil {
		return err
	}
	dir, err := TrashDirPath(trash)
	if err != nil {
		return err
	}
	info, err := TrashInfoPath(trash)
	if err != nil {
		return err
	}
	return tr.c.run(repo, func(t *tree) error {
		for _, p := range []Path{file, dir, info} {
			n, _ := p.Local()
			if err := t.removeIfPresent(n); err != nil {
				return err
			}
		}
		return nil
	})
}

// RemoveRecord removes a trash record whose file is out of the trash (F8): the
// info record, then the directory, non-recursive, so a directory that still
// holds a file stays and the call fails. Already gone is not an error.
func (tr TrashFS) RemoveRecord(repo Repo, trash id.ID) error {
	dir, err := TrashDirPath(trash)
	if err != nil {
		return err
	}
	info, err := TrashInfoPath(trash)
	if err != nil {
		return err
	}
	return tr.c.run(repo, func(t *tree) error {
		for _, p := range []Path{info, dir} {
			n, _ := p.Local()
			if err := t.removeIfPresent(n); err != nil {
				return err
			}
		}
		return nil
	})
}

// TrashedInfo is what a trash scan found.
type TrashedInfo struct {
	Record TrashRecord
	Name   string
}

// ListInfo reads `trash/info/*.json`: the records, and the names of those that
// are unreadable or of another format, which are left alone (7.5).
func (tr TrashFS) ListInfo(repo Repo) (records []TrashedInfo, unreadable []string, err error) {
	err = tr.c.run(repo, func(t *tree) error {
		dir := path.Join(PrivateRoot, trashInfoDir)
		if err := t.requireRealDirs(dir); err != nil {
			return err
		}
		des, err := t.readDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, de := range des {
			if de.IsDir() || !strings.HasSuffix(de.Name(), ".json") {
				continue
			}
			data, err := t.readAllBounded(path.Join(dir, de.Name()), 1<<20)
			if err != nil {
				unreadable = append(unreadable, de.Name())
				continue
			}
			rec, err := ParseTrashRecord(data)
			if err != nil {
				unreadable = append(unreadable, de.Name())
				continue
			}
			records = append(records, TrashedInfo{Record: rec, Name: de.Name()})
		}
		return nil
	})
	return
}

// StatTrashed observes `trash/files/<id>/<name>`.
func (tr TrashFS) StatTrashed(repo Repo, trash id.ID, name string) (Entry, error) {
	p, err := TrashFilePath(trash, name)
	if err != nil {
		return Entry{}, err
	}
	var e Entry
	err = tr.c.run(repo, func(t *tree) error {
		n, _ := p.Local()
		info, err := t.root.Lstat(n)
		if err != nil {
			return err
		}
		e = entryOf(name, info)
		e.Identity = t.identityOf(n, info)
		return nil
	})
	return e, err
}

// ArtifactFS publishes and removes derivatives. It touches no media path.
type ArtifactFS struct{ c *core }

// Publish writes an artifact at its identity: the first complete file wins and
// a retry adopts it, whatever its bytes; nothing is ever replaced (4.4).
// A free name is (false, nil); a regular file of one byte or more already there
// is (true, nil); any other entry is ErrImmutableConflict (adopted false); a
// failed Stat is its error (DESIGN 11, A1-A5).
func (a ArtifactFS) Publish(repo Repo, art ArtifactID, data []byte) (adopted bool, err error) {
	return a.publish(repo, art, func(*tree) source { return byteSource(data) })
}

// PublishFile publishes the scratch file src at art (amendment 462): src is
// opened read only and must be a regular file (ErrEntryUnsupported); a name
// already taken answers as Publish does (DESIGN 11, A1-A5),
// whatever its bytes. The whole copy is disk work
// inside the one fenced call.
func (a ArtifactFS) PublishFile(repo Repo, art ArtifactID, src hostfs.File) (adopted bool, err error) {
	name := src.Path()
	return a.publish(repo, art, func(*tree) source {
		return source{open: func() (io.ReadCloser, error) {
			f, err := os.Open(name)
			if err != nil {
				return nil, err
			}
			info, err := f.Stat()
			if err == nil && !info.Mode().IsRegular() {
				err = fmt.Errorf("%w: %s is not a regular file", ErrEntryUnsupported, name)
			}
			if err != nil {
				_ = f.Close()
				return nil, err
			}
			return f, nil
		}}
	})
}

// PublishCopy publishes the media file src of the same Repository at art, the
// same way. src is opened through the tree's root, read only; a non-regular
// file is ErrEntryUnsupported, and a length other than size, before or after
// the copy, is ErrSourceChanged with nothing published and no temp left, even
// over a taken name (A1); a taken name otherwise answers as Publish does.
func (a ArtifactFS) PublishCopy(repo Repo, art ArtifactID, src Path, size int64) (adopted bool, err error) {
	return a.publishCopy(repo, art, src, size, nil)
}

// publishCopy is PublishCopy with a test seam: opened, when not nil, runs once
// the source is open and its length has been checked, before the copy.
func (a ArtifactFS) publishCopy(repo Repo, art ArtifactID, src Path, size int64, opened func()) (adopted bool, err error) {
	if !src.IsMedia() {
		return false, ErrPathNamespace
	}
	local, err := src.Local()
	if err != nil {
		return false, err
	}
	return a.publish(repo, art, func(t *tree) source {
		return source{
			open: func() (io.ReadCloser, error) {
				f, err := t.root.Open(local)
				if err != nil {
					return nil, err
				}
				info, err := f.Stat()
				switch {
				case err != nil:
				case !info.Mode().IsRegular():
					err = fmt.Errorf("%w: %s is not a regular file", ErrEntryUnsupported, local)
				case info.Size() != size:
					err = ErrSourceChanged
				}
				if err != nil {
					_ = f.Close()
					return nil, err
				}
				if opened != nil {
					opened()
				}
				return f, nil
			},
			after: func(rc io.ReadCloser, n int64) error {
				f, ok := rc.(*os.File)
				if !ok {
					return ErrSourceChanged
				}
				info, err := f.Stat()
				if err != nil {
					return err
				}
				if n != size || info.Size() != size {
					return ErrSourceChanged
				}
				return nil
			},
		}
	})
}

// publish is the fenced immutable publish of one source, answered by the table
// A1-A5 of DESIGN 11: adopted is true exactly when the call answers (true, nil).
func (a ArtifactFS) publish(repo Repo, art ArtifactID, mk func(t *tree) source) (adopted bool, err error) {
	p, err := ArtifactPath(art)
	if err != nil {
		return false, err
	}
	err = a.c.run(repo, func(t *tree) error {
		name, _ := p.Local()
		created, err := t.publishStream(name, mk(t), publicFile, a.c.env.ids(), adoptArtifact)
		adopted = err == nil && !created
		return err
	})
	return adopted, err
}

// Remove removes one artifact (the cleaner); already gone is not an error.
// Empty parent directories up to `cache/artifacts` go too.
func (a ArtifactFS) Remove(repo Repo, art ArtifactID) error {
	p, err := ArtifactPath(art)
	if err != nil {
		return err
	}
	return a.c.run(repo, func(t *tree) error {
		name, _ := p.Local()
		if err := t.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		t.removeEmptyUpTo(path.Dir(name), path.Join(PrivateRoot, artifactsDir))
		return nil
	})
}

// ArtifactEntry is one artifact file found by List.
type ArtifactEntry struct {
	ID      ArtifactID
	Size    int64
	MtimeNs int64
}

// List walks `cache/artifacts` (the cleaner's inventory).
func (a ArtifactFS) List(repo Repo) ([]ArtifactEntry, error) {
	var out []ArtifactEntry
	err := a.c.run(repo, func(t *tree) error {
		root := path.Join(PrivateRoot, artifactsDir)
		if err := t.requireRealDirs(root); err != nil {
			return err
		}
		return fs.WalkDir(t.root.FS(), root, func(name string, de fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if de.IsDir() {
				return nil
			}
			parts := strings.Split(strings.TrimPrefix(name, root+"/"), "/")
			if len(parts) != 4 {
				return nil
			}
			info, err := de.Info()
			if err != nil || !info.Mode().IsRegular() {
				return nil //nolint:nilerr // an entry removed under the walk is not an artifact
			}
			out = append(out, ArtifactEntry{ID: ArtifactID{parts[0], parts[1], parts[2], parts[3]}, Size: info.Size(), MtimeNs: info.ModTime().UnixNano()})
			return nil
		})
	})
	return out, err
}

// SidecarSkip is why a sidecar write or removal was skipped (8.1).
type SidecarSkip string

// The two skips; nothing is truncated, removed or renamed for them.
const (
	SkipNameTooLong    SidecarSkip = "sidecar_name_too_long"
	SkipPathObstructed SidecarSkip = "sidecar_path_obstructed"
)

// SidecarFS writes portable sidecars and Studio records. It touches no media
// path and neither removes nor renames a Studio record.
type SidecarFS struct{ c *core }

type holder int

const (
	holderAbsent holder = iota
	holderPresent
	holderObstructed
)

// inspectSidecar walks `user/assets/...` down to the sidecar: a directory in
// the way of a file, or a file in the way of a directory, obstructs.
func (t *tree) inspectSidecar(name string) (holder, error) {
	base := path.Join(PrivateRoot, assetSidecarDir)
	rest := strings.TrimPrefix(name, base+"/")
	parts := strings.Split(rest, "/")
	cur := base
	for i, part := range parts {
		cur = path.Join(cur, part)
		info, err := t.root.Lstat(cur)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return holderAbsent, nil
		case err != nil:
			return holderAbsent, err
		case i == len(parts)-1 && info.Mode().IsRegular():
			return holderPresent, nil
		case i == len(parts)-1 || !info.IsDir():
			return holderObstructed, nil
		}
	}
	return holderAbsent, nil
}

func sidecarOf(entry Path) (Path, SidecarSkip, error) {
	p, err := AssetSidecarPath(entry)
	if errors.Is(err, ErrSidecarUnrepresentable) {
		return Path{}, SkipNameTooLong, nil
	}
	return p, "", err
}

// WriteSidecar writes the portable sidecar of an entry atomically (0644, parents 0755).
func (s SidecarFS) WriteSidecar(repo Repo, entry Path, rec SidecarRecord) (SidecarSkip, error) {
	data, err := rec.Marshal()
	if err != nil {
		return "", err
	}
	sc, skip, err := sidecarOf(entry)
	if skip != "" || err != nil {
		return skip, err
	}
	err = s.c.run(repo, func(t *tree) error {
		name, _ := sc.Local()
		h, err := t.inspectSidecar(name)
		if err != nil {
			return err
		}
		if h == holderObstructed {
			skip = SkipPathObstructed
			return nil
		}
		// A write that fails because something took the path after the
		// inspection is the skip; any other failure is returned (legacy obstructedSince).
		obstructedSince := func(cause error) error {
			if h, ierr := t.inspectSidecar(name); ierr == nil && h == holderObstructed {
				skip = SkipPathObstructed
				return nil
			}
			return cause
		}
		if err := t.mkdirs(path.Dir(name), publicDir); err != nil {
			return obstructedSince(err)
		}
		if err := t.atomicWrite(name, data, publicFile, s.c.env.ids()); err != nil {
			return obstructedSince(err)
		}
		return nil
	})
	return skip, err
}

// DeleteSidecar removes the sidecar of an entry and the now-empty parents up to `user/assets`.
func (s SidecarFS) DeleteSidecar(repo Repo, entry Path) (SidecarSkip, error) {
	sc, skip, err := sidecarOf(entry)
	if skip != "" || err != nil {
		return skip, err
	}
	err = s.c.run(repo, func(t *tree) error {
		name, _ := sc.Local()
		h, err := t.inspectSidecar(name)
		if err != nil {
			return err
		}
		switch h {
		case holderAbsent:
			return nil
		case holderObstructed:
			skip = SkipPathObstructed
			return nil
		case holderPresent:
		}
		if err := t.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		t.removeEmptyUpTo(path.Dir(name), path.Join(PrivateRoot, assetSidecarDir))
		return nil
	})
	return skip, err
}

// ErrNoSidecar: the entry has no sidecar; ErrContentMismatch: it was written for other content.
var (
	ErrNoSidecar       = errors.New("repofs: no asset sidecar")
	ErrContentMismatch = errors.New("repofs: asset sidecar was written for other content")
)

// ReadSidecar reads the sidecar of an entry and applies it only when its
// content identity matches (8.1).
func (s SidecarFS) ReadSidecar(repo Repo, entry Path, content SidecarContent) (SidecarRecord, error) {
	sc, skip, err := sidecarOf(entry)
	if err != nil {
		return SidecarRecord{}, err
	}
	if skip != "" {
		return SidecarRecord{}, fmt.Errorf("%w: %s", ErrNoSidecar, skip)
	}
	var rec SidecarRecord
	err = s.c.run(repo, func(t *tree) error {
		name, _ := sc.Local()
		h, err := t.inspectSidecar(name)
		if err != nil {
			return err
		}
		if h != holderPresent {
			return fmt.Errorf("%w for %s", ErrNoSidecar, entry)
		}
		data, err := t.readAllBounded(name, 1<<20)
		if err != nil {
			return err
		}
		rec, err = ParseSidecar(data)
		if err != nil {
			return fmt.Errorf("%s: %w", sc, err)
		}
		if rec.SidecarContent != content {
			return fmt.Errorf("%w: %s", ErrContentMismatch, sc)
		}
		return nil
	})
	return rec, err
}

// WriteStudio writes `user/studio/<asset>.lumilio-sidecar` atomically (0644,
// parent 0755). The bytes are the API's: they are not re-encoded here.
func (s SidecarFS) WriteStudio(repo Repo, asset id.ID, data []byte) error {
	p, err := StudioPath(asset)
	if err != nil {
		return err
	}
	return s.c.run(repo, func(t *tree) error {
		name, _ := p.Local()
		if err := t.mkdirs(path.Dir(name), publicDir); err != nil {
			return err
		}
		return t.atomicWrite(name, data, publicFile, s.c.env.ids())
	})
}

// ReadStudio reads a Studio record; a missing one is fs.ErrNotExist.
func (s SidecarFS) ReadStudio(repo Repo, asset id.ID) ([]byte, error) {
	p, err := StudioPath(asset)
	if err != nil {
		return nil, err
	}
	var data []byte
	err = s.c.run(repo, func(t *tree) error {
		name, _ := p.Local()
		data, err = t.readAllBounded(name, 8<<20)
		return err
	})
	return data, err
}
