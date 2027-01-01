package repofs

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"syscall"

	"github.com/zeebo/blake3"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/proof"
)

// Reads opens an original or an artifact for reading. It contains no change
// (INV-17) and no Stat or Hash: probing is a loop's work, so it is ScanFS's.
type Reads struct{ c *core }

// ReadAll reads a file of the Repository, at most max bytes (limit <= 0: no bound).
func (r Reads) ReadAll(repo Repo, p Path, limit int64) ([]byte, error) {
	var out []byte
	err := r.c.run(repo, func(t *tree) error {
		name, err := p.Local()
		if err != nil {
			return err
		}
		out, err = t.readAllBounded(name, limit)
		return err
	})
	return out, err
}

// WithStream opens a file for reading and holds the handle (admitted once)
// while fn copies it, as an HTTP body. fn gets a reader, the size and the
// mtime; it must not acquire a resource or transact (rule no-wait-holding-handle).
// It is WithHandle with a single Stream (amendment 528).
func (r Reads) WithStream(repo Repo, p Path, fn func(f io.ReadSeeker, size, mtimeNs int64) error) error {
	return r.WithHandle(repo, func(h Handle) error { return h.Stream(p, fn) })
}

// WithHandle admits one handle on repo through core.run (the fence when there
// is one, the admission, the row's reachability, the root's open and the
// marker's read) and runs fn with it. The handle is released when fn returns.
// Every file fn opens through h is under this one admission, so a barrier
// entered while fn runs waits for it (BarrierDrain) and refuses none of its
// opens. fn must not acquire a resource or transact (rule
// no-wait-holding-handle; DESIGN 11, amendment 528).
func (r Reads) WithHandle(repo Repo, fn func(h Handle) error) error {
	return r.c.run(repo, func(t *tree) error {
		live := cell.New(true)
		// The liveness ends when fn returns, before core.run closes the tree.
		defer cell.Do(live, func(b *bool) struct{} { *b = false; return struct{}{} })
		return fn(Handle{t: t, live: live})
	})
}

// Handle is one admitted handle's read view of a Repository. It is valid only
// while the WithHandle literal that received it runs. Afterwards, and for the
// zero Handle, every method answers ErrStopped and opens nothing.
type Handle struct {
	t    *tree
	live *cell.Cell[bool]
}

// Stream opens p under the handle and runs fn on it, as WithStream does: a file
// that is not regular is ErrEntryUnsupported, and fn gets the reader, the size
// and the mtime of the open descriptor's Stat. The file is closed when fn
// returns; the handle is not.
func (h Handle) Stream(p Path, fn func(f io.ReadSeeker, size, mtimeNs int64) error) error {
	if h.live == nil || h.t == nil || !cell.Do(h.live, func(b *bool) bool { return *b }) {
		return ErrStopped
	}
	name, err := p.Local()
	if err != nil {
		return err
	}
	f, err := h.t.root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s is not a regular file", ErrEntryUnsupported, p)
	}
	return fn(f, info.Size(), info.ModTime().UnixNano())
}

// WithPinned holds the handle while a subprocess reads the file at abs. fn
// must call only what the rule lists (proc.Run bounded by its delivery's deadline).
func (r Reads) WithPinned(repo Repo, p Path, fn func(abs string) error) error {
	return r.c.run(repo, func(t *tree) error {
		name, err := p.Local()
		if err != nil {
			return err
		}
		info, err := t.root.Lstat(name)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: %s is not a regular file", ErrEntryUnsupported, p)
		}
		return fn(t.abs(name))
	})
}

// EntryKind is what an Lstat saw.
type EntryKind uint8

// The kinds a scan distinguishes (3.5).
const (
	KindFile EntryKind = iota + 1
	KindDir
	KindSymlink
	KindOther
)

// Entry is one observed directory entry. CtimeNs and FileID (amendment 471)
// are the change time and the "<dev>:<ino>" identity of the same FileInfo as
// Size and MtimeNs; nil where the platform has neither (not linux or darwin).
// Identity stays the trash's Same; only a stat of one path fills it, since a
// listing would have to open every file for it on Windows.
type Entry struct {
	Name     string
	Kind     EntryKind
	Size     int64
	MtimeNs  int64
	CtimeNs  *int64
	FileID   *string
	Mode     fs.FileMode
	Identity FileIdentity
}

func entryOf(name string, info fs.FileInfo) Entry {
	k := KindOther
	switch m := info.Mode(); {
	case m.IsRegular():
		k = KindFile
	case m.IsDir():
		k = KindDir
	case m&fs.ModeSymlink != 0:
		k = KindSymlink
	}
	ctime, fileID := recorded(info)
	return Entry{Name: name, Kind: k, Size: info.Size(), MtimeNs: info.ModTime().UnixNano(), CtimeNs: ctime, FileID: fileID, Mode: info.Mode()}
}

// ScanFS reads for the scan: Lstat, read a directory, hash, ProveAbsent. It
// can create, move and remove nothing (INV-37).
type ScanFS struct{ c *core }

// Lstat observes one path (media or private) without following a symlink.
func (s ScanFS) Lstat(repo Repo, p Path) (Entry, error) {
	var e Entry
	err := s.c.run(repo, func(t *tree) error {
		name, err := p.Local()
		if err != nil {
			return err
		}
		info, err := t.root.Lstat(name)
		if err != nil {
			return err
		}
		e = entryOf(p.Base(), info)
		e.Identity = t.identityOf(name, info)
		return nil
	})
	return e, err
}

// ReadDir lists a directory: dir is a Path, or the zero Path for the Repository root.
func (s ScanFS) ReadDir(repo Repo, dir Path) ([]Entry, error) {
	var out []Entry
	err := s.c.run(repo, func(t *tree) error {
		name := "."
		if !dir.IsZero() {
			var err error
			if name, err = dir.Local(); err != nil {
				return err
			}
		}
		des, err := t.readDir(name)
		if err != nil {
			return err
		}
		for _, de := range des {
			info, err := de.Info()
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					continue // removed between the listing and the stat
				}
				return err
			}
			out = append(out, entryOf(de.Name(), info))
		}
		return nil
	})
	return out, err
}

// QuickFingerprintVersion names the quick fingerprint's recipe (amendment 469).
const QuickFingerprintVersion = "blake3-size-first-last-1m-v1"

// QuickThreshold is the size above which an ingest records the quick
// fingerprint (legacy QuickHashThreshold, amendment 469).
const QuickThreshold int64 = 100 << 20

const quickWindow = 1 << 20

// HashResult is a content hash with the observation it was made under.
// Quick (amendment 469) is set for every regular file: the lower-case hex
// BLAKE3-256 of Size as 8 bytes little-endian, the first min(Size, 1 MiB)
// bytes and, when Size > 1 MiB, the bytes [max(Size-1 MiB, 1 MiB), Size).
// CtimeNs and FileID (amendment 471) are those of Entry, from the Stat of the
// open descriptor that gives Size and MtimeNs.
type HashResult struct {
	Algorithm string
	Hash      string // lower-case hex of the full BLAKE3 hash
	Size      int64
	MtimeNs   int64
	CtimeNs   *int64
	FileID    *string
	Quick     string
}

// Ingested is the quick-fingerprint pair an ingest records: (Quick, version)
// when Size > QuickThreshold, else ("", "").
func (h HashResult) Ingested() (quick, version string) {
	if h.Size > QuickThreshold {
		return h.Quick, QuickFingerprintVersion
	}
	return "", ""
}

// quickOf computes the quick fingerprint of f, size bytes long, with ReadAt.
func quickOf(f io.ReaderAt, size int64) (string, error) {
	d := blake3.New()
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], uint64(size))
	_, _ = d.Write(n[:])
	if _, err := io.Copy(d, io.NewSectionReader(f, 0, min(size, quickWindow))); err != nil {
		return "", err
	}
	if size > quickWindow {
		start := max(size-quickWindow, quickWindow)
		if _, err := io.Copy(d, io.NewSectionReader(f, start, size-start)); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(d.Sum(nil)), nil
}

// Hash hashes a regular file (blake3-v1).
func (s ScanFS) Hash(repo Repo, p Path) (HashResult, error) {
	var h HashResult
	err := s.c.run(repo, func(t *tree) error {
		name, err := p.Local()
		if err != nil {
			return err
		}
		f, err := t.root.Open(name)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: %s is not a regular file", ErrEntryUnsupported, p)
		}
		d := blake3.New()
		if _, err := io.Copy(d, f); err != nil {
			return err
		}
		quick, err := quickOf(f, info.Size())
		if err != nil {
			return err
		}
		ctime, fileID := recorded(info)
		h = HashResult{Algorithm: HashAlgorithm, Hash: hex.EncodeToString(d.Sum(nil)), Size: info.Size(), MtimeNs: info.ModTime().UnixNano(), CtimeNs: ctime, FileID: fileID, Quick: quick}
		return nil
	})
	return h, err
}

// ErrNotAbsent: the entry is there (or its absence could not be established).
var ErrNotAbsent = errors.New("repofs: entry is not absent")

// ProveAbsent returns the one proof that the catalog row's entry is gone
// (DESIGN 11, amendment 449). kind is the row's kind, KindFile or KindDir; any
// other is ErrEntryUnsupported. Each proper ancestor of p is Lstat-ed,
// outermost first: ENOENT or ENOTDIR, or a non-directory (a symlink included),
// proves absence. Then p: ENOENT or ENOTDIR proves absence, and so does an
// entry of the other kind (KindDir: anything but a directory; KindFile: a
// directory). An entry of the row's kind is the bare ErrNotAbsent; any other
// Lstat error is ErrNotAbsent wrapping it. Last the marker is read: unreadable,
// not valid or naming another Repository is ErrMarkerIdentity, never a proof.
func (s ScanFS) ProveAbsent(repo Repo, p Path, kind EntryKind) (proof.Absence, error) {
	var out proof.Absence
	if kind != KindFile && kind != KindDir {
		return out, fmt.Errorf("%w: absence of kind %d at %s", ErrEntryUnsupported, kind, p)
	}
	err := s.c.run(repo, func(t *tree) error {
		if _, err := p.Local(); err != nil {
			return err
		}
		parts := strings.Split(p.String(), "/")
		absent := false
		for i := 1; i < len(parts) && !absent; i++ {
			name, err := Path{value: strings.Join(parts[:i], "/"), space: p.space}.Local()
			if err != nil {
				return err
			}
			info, lerr := t.root.Lstat(name)
			switch {
			case lerr == nil:
				absent = !info.IsDir()
			case errors.Is(lerr, fs.ErrNotExist), errors.Is(lerr, syscall.ENOTDIR):
				absent = true
			default:
				return fmt.Errorf("%w: %w", ErrNotAbsent, lerr)
			}
		}
		if !absent {
			name, err := p.Local()
			if err != nil {
				return err
			}
			info, lerr := t.root.Lstat(name)
			switch {
			case lerr == nil:
				if (kind == KindDir) == info.IsDir() {
					return ErrNotAbsent
				}
			case errors.Is(lerr, fs.ErrNotExist), errors.Is(lerr, syscall.ENOTDIR):
			default:
				return fmt.Errorf("%w: %w", ErrNotAbsent, lerr)
			}
		}
		data, rerr := t.root.ReadFile(RepoMarkerName)
		if rerr != nil {
			return fmt.Errorf("%w: marker unreadable: %w", ErrMarkerIdentity, rerr)
		}
		rd := DecodeRepoMarker(data)
		if rd.State != MarkerValid || rd.Marker.ID() != repo.ID {
			return fmt.Errorf("%w: marker is %s", ErrMarkerIdentity, rd.State)
		}
		out = proof.MintAbsence(repo.ID, p.String(), kind == KindDir)
		return nil
	})
	return out, err
}
