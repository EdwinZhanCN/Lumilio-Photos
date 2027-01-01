package repofs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/native/hostfs"
)

// LifecycleFS makes and repairs `.lumilio/`, writes the markers, keeps the
// recovery area and re-associates Studio records. It contains no function that
// touches a media file.
type LifecycleFS struct{ c *core }

// Init is the idempotent init of 4.2: each directory is created and chmod'd to
// its class mode every time it runs; the files are created exclusively and
// never truncated. On Windows a Repository has the access of the folder it is
// in throughout: a list of its own on `work/` would go with every file made
// there to where it is published, and name an account that another computer the
// disk is moved to does not know.
func (l LifecycleFS) Init(dir string) error {
	return l.c.fenced(func() error { return initTree(dir) })
}

func initTree(dir string) error {
	root, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return fmt.Errorf("invalid repository path: %w", err)
	}
	for _, e := range InitEntries() {
		target := filepath.Join(root, filepath.FromSlash(e.Path))
		if e.Dir {
			if err := os.MkdirAll(target, e.Perm); err != nil {
				return fmt.Errorf("create %s: %w", e.Path, err)
			}
			if err := os.Chmod(target, e.Perm); err != nil {
				return fmt.Errorf("set permissions of %s: %w", e.Path, err)
			}
			continue
		}
		f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, e.Perm)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("create %s: %w", e.Path, err)
		}
		_, werr := f.WriteString(e.Content)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return fmt.Errorf("write %s: %w", e.Path, werr)
		}
	}
	return nil
}

// Validate lists what is missing, of the wrong kind, unreadable or unknown (4.2).
func (l LifecycleFS) Validate(dir string) (TreeReport, error) {
	var rep TreeReport
	err := l.c.fenced(func() error {
		var err error
		rep, err = validateTree(dir)
		return err
	})
	return rep, err
}

func validateTree(dir string) (TreeReport, error) {
	var rep TreeReport
	root, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return rep, err
	}
	if info, err := os.Stat(root); err != nil {
		return rep, fmt.Errorf("repository root: %w", err)
	} else if !info.IsDir() {
		return rep, fmt.Errorf("repository root %s is not a directory", root)
	}
	for _, e := range InitEntries() {
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(e.Path)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			rep.Missing = append(rep.Missing, e.Path)
		case err != nil:
			rep.Inaccessible = append(rep.Inaccessible, e.Path)
		case e.Dir != info.IsDir() || (!e.Dir && !info.Mode().IsRegular()):
			rep.WrongKind = append(rep.WrongKind, e.Path)
		}
	}
	if des, err := os.ReadDir(filepath.Join(root, PrivateRoot)); err == nil {
		for _, de := range des {
			if policyOf(Class(de.Name())).Class == ClassUnknown {
				rep.Unknown = append(rep.Unknown, path.Join(PrivateRoot, de.Name()))
			}
		}
		sort.Strings(rep.Unknown)
	}
	return rep, nil
}

// ReadRepoMarker reads `.lumiliorepo` under dir.
func (l LifecycleFS) ReadRepoMarker(dir string) RepoReading {
	data, err := os.ReadFile(filepath.Join(dir, RepoMarkerName))
	if err != nil {
		return RepoReading{State: readErrState(err), Err: err}
	}
	return DecodeRepoMarker(data)
}

// ReadRootMarker reads `.lumilioroot` under dir.
func (l LifecycleFS) ReadRootMarker(dir string) RootReading {
	data, err := os.ReadFile(filepath.Join(dir, RootMarkerName))
	if err != nil {
		return RootReading{State: readErrState(err), Err: err}
	}
	return DecodeRootMarker(data)
}

// WriteRootMarker writes `.lumilioroot` once, when none exists (section 1); an
// existing one, whatever it holds, is never rewritten.
func (l LifecycleFS) WriteRootMarker(dir string, m RootMarker) error {
	data, err := m.Encode()
	if err != nil {
		return err
	}
	return l.c.fenced(func() error {
		f, err := os.OpenFile(filepath.Join(dir, RootMarkerName), os.O_WRONLY|os.O_CREATE|os.O_EXCL, publicFile)
		if err != nil {
			return err
		}
		_, werr := f.Write(data)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		return werr
	})
}

// RemoveRootMarker removes the marker of a Storage Location whose creation failed
// before it was registered.
func (l LifecycleFS) RemoveRootMarker(dir string) error {
	return l.c.fenced(func() error {
		err := os.Remove(filepath.Join(dir, RootMarkerName))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

// WriteRepoMarkerGuarded is the atomic marker rewrite of 2.4. It rewrites a
// marker only while the live one is valid and still names expected; a corrupt,
// newer or replaced marker is never replaced (INV-50). expected zero means the
// marker must be positively absent. Only a valid RepoMarker can be passed.
func (l LifecycleFS) WriteRepoMarkerGuarded(dir string, m RepoMarker, expected id.ID) error {
	data, err := m.Encode()
	if err != nil {
		return err
	}
	guard := func(current []byte) error {
		if expected.IsZero() {
			if current != nil {
				return fmt.Errorf("%w: a marker exists", ErrMarkerIdentity)
			}
			return nil
		}
		if current == nil {
			return fmt.Errorf("%w: the marker is gone", ErrMarkerIdentity)
		}
		rd := DecodeRepoMarker(current)
		if rd.State != MarkerValid {
			return fmt.Errorf("%w: the live marker is %s", ErrMarkerIdentity, rd.State)
		}
		if rd.Marker.ID() != expected {
			return fmt.Errorf("%w: the live marker names %s", ErrMarkerIdentity, rd.Marker.ID())
		}
		return nil
	}
	return l.c.fenced(func() error {
		marker := filepath.Join(dir, RepoMarkerName)
		read := func() ([]byte, error) {
			info, err := os.Lstat(marker)
			if errors.Is(err, fs.ErrNotExist) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, ErrMarkerIdentity
			}
			return os.ReadFile(marker)
		}
		old, err := read()
		if err != nil {
			return err
		}
		if err := guard(old); err != nil {
			return err
		}
		tmp, err := os.CreateTemp(dir, TempPrefix+"marker-*")
		if err != nil {
			return err
		}
		defer func() { _ = os.Remove(tmp.Name()) }()
		closed := false
		defer func() {
			if !closed {
				_ = tmp.Close()
			}
		}()
		if err := tmp.Chmod(publicFile); err != nil {
			return err
		}
		if _, err := tmp.Write(data); err != nil {
			return err
		}
		if err := tmp.Sync(); err != nil {
			return err
		}
		err = tmp.Close()
		closed = true
		if err != nil {
			return err
		}
		cur, err := read()
		if err != nil {
			return err
		}
		if err := guard(cur); err != nil {
			return err
		}
		if !bytes.Equal(old, cur) {
			return ErrMarkerIdentity
		}
		if err := os.Rename(tmp.Name(), marker); err != nil {
			return err
		}
		// The rename happened; a directory that cannot be opened or synced is
		// reported (2.4 step 6, legacy marker/atomic.go:122-125).
		d, err := os.Open(dir)
		if err != nil {
			return err
		}
		return errors.Join(hostfs.SyncDirectory(d), d.Close())
	})
}

// ProbeVolume measures the case and normalization rules of a volume at dir (11).
func (l LifecycleFS) ProbeVolume(dir string) (VolumeRules, error) {
	var out VolumeRules
	err := l.c.fenced(func() error {
		sensitive, err := probeDistinct(dir, "-a", strings.ToUpper)
		if err != nil {
			return err
		}
		keepsForm, err := probeDistinct(dir, "-e\u0301", func(s string) string { return norm.NFC.String(s) })
		if err != nil {
			return err
		}
		out = VolumeRules{Case: CaseInsensitive, Norm: NormNFC}
		if sensitive {
			out.Case = CaseSensitive
		}
		if keepsForm {
			out.Norm = NormNone
		}
		return nil
	})
	return out, err
}

// ErrUnqualified: the volume's name rules could not be measured.
var ErrUnqualified = errors.New("repofs: volume name rules could not be qualified")

// ErrMixed: the Repository root and `.lumilio/` follow different rules.
var ErrMixed = fmt.Errorf("%w: directories of the tree follow different rules", ErrUnqualified)

// QualifyVolume probes each directory and requires them to agree (11: root and
// `.lumilio` must agree, else the tree is rejected as mixed).
func (l LifecycleFS) QualifyVolume(dirs ...string) (VolumeRules, error) {
	if len(dirs) == 0 {
		return VolumeRules{}, fmt.Errorf("%w: no directory to probe", ErrUnqualified)
	}
	var agreed VolumeRules
	for i, d := range dirs {
		m, err := l.ProbeVolume(d)
		if err != nil {
			return VolumeRules{}, err
		}
		if i == 0 {
			agreed = m
		} else if !m.Equal(agreed) {
			return VolumeRules{}, fmt.Errorf("%w: %s follows %s while %s follows %s", ErrMixed, dirs[0], agreed, d, m)
		}
	}
	return agreed, nil
}

func probeDistinct(dir, suffix string, alternate func(string) string) (bool, error) {
	f, err := os.CreateTemp(dir, TempPrefix+"volume-probe-*"+suffix)
	if err != nil {
		return false, fmt.Errorf("%w: create probe in %s: %w", ErrUnqualified, dir, err)
	}
	name := f.Name()
	defer func() { _ = os.Remove(name) }()
	if err := f.Close(); err != nil {
		return false, fmt.Errorf("%w: close probe %s: %w", ErrUnqualified, name, err)
	}
	created, err := os.Lstat(name)
	if err != nil {
		return false, fmt.Errorf("%w: stat probe %s: %w", ErrUnqualified, name, err)
	}
	other := filepath.Join(filepath.Dir(name), alternate(filepath.Base(name)))
	if other == name {
		return false, fmt.Errorf("%w: probe name %s has no alternate spelling", ErrUnqualified, name)
	}
	found, err := os.Lstat(other)
	switch {
	case err == nil && os.SameFile(created, found):
		return false, nil
	case err == nil:
		return false, fmt.Errorf("%w: %s exists beside the probe %s", ErrUnqualified, other, name)
	case errors.Is(err, fs.ErrNotExist):
		return true, nil
	}
	return false, fmt.Errorf("%w: stat %s: %w", ErrUnqualified, other, err)
}

// PrepareTarget makes the target of a new Repository: absent (created 0755,
// its parent must exist) or an empty directory; a write probe is created in it
// and removed (1). created reports that this call made the directory. A probe
// that cannot be created, closed or removed leaves nothing behind: the probe
// is removed and, when this call made it, so is the directory (legacy
// prepareRepositoryInitializationTarget).
func (l LifecycleFS) PrepareTarget(dir string) (created bool, err error) {
	err = l.c.fenced(func() error {
		info, serr := os.Stat(dir)
		switch {
		case errors.Is(serr, fs.ErrNotExist):
			if err := os.Mkdir(dir, publicDir); err != nil {
				return err
			}
			created = true
		case serr != nil:
			return serr
		case !info.IsDir():
			return fmt.Errorf("%w: %s is not a directory", ErrPathInvalid, dir)
		default:
			des, err := os.ReadDir(dir)
			if err != nil {
				return err
			}
			if len(des) > 0 {
				return fmt.Errorf("%w: %s", ErrNotEmpty, dir)
			}
		}
		fail := func(err error, probe string) error {
			if probe != "" {
				err = errors.Join(err, os.Remove(probe))
			}
			if created {
				err = errors.Join(err, os.Remove(dir))
			}
			return err
		}
		f, err := os.CreateTemp(dir, TempPrefix+"write-probe-*")
		if err != nil {
			return fail(err, "")
		}
		name := f.Name()
		if err := f.Close(); err != nil {
			return fail(fmt.Errorf("close probe %s: %w", name, err), name)
		}
		if err := os.Remove(name); err != nil {
			return fail(fmt.Errorf("remove probe %s: %w", name, err), "")
		}
		return nil
	})
	return created, err
}

// UndoCreate rolls back a failed create of a Repository at dir after
// PrepareTarget: a directory this server made is removed whole; one that was
// there before keeps itself and its `.lumiliorepo.lock`, and loses
// `.lumiliorepo`, `.lumilio` and `inbox` (2.7, legacy
// cleanupRepositoryInitializationTarget).
func (l LifecycleFS) UndoCreate(dir string, created bool) error {
	return l.c.fenced(func() error {
		if created {
			return os.RemoveAll(dir)
		}
		var errs []error
		for _, name := range []string{RepoMarkerName, PrivateRoot, Inbox} {
			target := filepath.Join(dir, name)
			if err := os.RemoveAll(target); err != nil {
				errs = append(errs, fmt.Errorf("remove %s: %w", target, err))
			}
		}
		return errors.Join(errs...)
	})
}

// RemoveEmptyInbox removes dir/inbox only while it is an empty directory (the
// undo of an `inbox/` an adoption's layout repair created; amendment 455,
// legacy: server/internal/storage/setup_primary.go:474-481). Absent, or not a
// directory (a symlink included): nil, left as it is. A directory that has an
// entry: nil, left. Any other failure is "remove repaired inbox: %w".
func (l LifecycleFS) RemoveEmptyInbox(dir string) error {
	return l.c.fenced(func() error {
		target := filepath.Join(dir, Inbox)
		info, err := os.Lstat(target)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("remove repaired inbox: %w", err)
		}
		if !info.IsDir() {
			return nil
		}
		err = os.Remove(target)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if entries, rerr := os.ReadDir(target); rerr == nil && len(entries) > 0 {
			return nil
		}
		return fmt.Errorf("remove repaired inbox: %w", err)
	})
}

// ProveUnavailable is the one proof that a Repository is unavailable, the
// classification of the old server (`classifyOriginal`, INV-46). A proof is
// given when the directory is positively gone (a Stat that answers "does not
// exist"), when the marker is absent and the directory is there, when the
// marker is corrupt or of a newer version, or when it is valid and names
// another Repository. A readable valid marker naming this Repository is
// ErrAvailable. A marker read that is denied or fails otherwise, and a Stat
// that fails for any reason but "does not exist", prove nothing: the
// Repository is there or cannot be told, and no reconnect follows from it.
func (l LifecycleFS) ProveUnavailable(repo Repo) (proof.Unavailable, error) {
	var out proof.Unavailable
	err := l.c.fenced(func() error {
		prove := func() error {
			out = proof.MintUnavailable(repo.ID)
			return nil
		}
		switch rd := l.ReadRepoMarker(repo.Dir); rd.State {
		case MarkerValid:
			if rd.Marker.ID() == repo.ID {
				return ErrAvailable
			}
			return prove() // another Repository is at the path
		case MarkerCorrupt, MarkerUnsupportedVersion:
			return prove() // preserved and never repaired; not this Repository
		case MarkerAbsent:
			// The directory decides whether the tree is gone or only unmarked.
			_, err := os.Stat(repo.Dir)
			switch {
			case err == nil, errors.Is(err, fs.ErrNotExist):
				return prove()
			}
			return fmt.Errorf("%w: %w", ErrAvailable, err)
		case MarkerPermissionDenied, MarkerUnknown:
			return fmt.Errorf("%w: marker read: %w", ErrAvailable, rd.Err)
		}
		return ErrAvailable
	})
	return out, err
}

// ErrAvailable: the Repository is there; no proof of unavailability exists.
var ErrAvailable = errors.New("repofs: repository is available")
