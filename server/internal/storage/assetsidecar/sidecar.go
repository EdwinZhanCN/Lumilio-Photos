package assetsidecar

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"

	"server/internal/storage"
	"server/internal/storage/layout"
)

// Skip is why the writer left an entry's sidecar alone. The zero Skip means
// the write or removal was applied. A skip is not an error: the facts stay
// in the catalog, and the caller records the reason per entry.
type Skip string

const (
	// SkipNameTooLong: a name in the entry's sidecar path is longer than
	// layout.MaxNameBytes, so the sidecar cannot exist on every supported
	// volume. It changes only when the entry's path does.
	SkipNameTooLong Skip = "sidecar_name_too_long"
	// SkipPathObstructed: something other than a sidecar file holds the
	// sidecar path or one of its parent directories. The writer tries again
	// on the Asset's next change and never removes what is there.
	SkipPathObstructed Skip = "sidecar_path_obstructed"
)

// sidecarFilePerm is the mode of a sidecar file; its directories take the
// user class's mode from layout.
const sidecarFilePerm fs.FileMode = 0o644

// Write publishes record as the sidecar of entry, replacing any earlier one
// atomically.
func Write(files *storage.RepositoryFS, entry layout.Path, record Record) (Skip, error) {
	data, err := record.Marshal()
	if err != nil {
		return "", err
	}
	sidecar, skip, err := sidecarOf(entry)
	if skip != "" || err != nil {
		return skip, err
	}
	switch held, err := inspect(files, sidecar); {
	case err != nil:
		return "", err
	case held == obstructed:
		return SkipPathObstructed, nil
	}
	parent, err := sidecar.Dir()
	if err != nil {
		return "", err
	}
	if err := files.MkdirAllPrivate(parent, layout.PolicyOf(layout.User).Perm); err != nil {
		return obstructedSince(files, sidecar, err)
	}
	if _, err := files.WritePrivateFileAtomic(sidecar, bytes.NewReader(data), sidecarFilePerm); err != nil {
		return obstructedSince(files, sidecar, err)
	}
	return "", nil
}

// Delete removes the sidecar of entry, then the directories under
// user/assets/ that it leaves empty. An entry without a sidecar is already
// done.
func Delete(files *storage.RepositoryFS, entry layout.Path) (Skip, error) {
	sidecar, skip, err := sidecarOf(entry)
	if skip != "" || err != nil {
		return skip, err
	}
	switch held, err := inspect(files, sidecar); {
	case err != nil:
		return "", err
	case held == absent:
		return "", nil
	case held == obstructed:
		return SkipPathObstructed, nil
	}
	if err := files.RemovePrivate(sidecar); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	for dir, err := sidecar.Dir(); err == nil && dir != layout.AssetSidecarDir(); dir, err = dir.Dir() {
		if info, err := files.Lstat(dir); err != nil || !info.IsDir() || files.RemovePrivate(dir) != nil {
			break
		}
	}
	return "", nil
}

// Read returns the sidecar of entry when it was written for content:
// [ErrNoSidecar] when the entry has none, [ErrContentMismatch] when it was
// written for other bytes, and an [ErrFormat] error when this build cannot
// read it.
func Read(files *storage.RepositoryFS, entry layout.Path, content Content) (Record, error) {
	sidecar, skip, err := sidecarOf(entry)
	if err != nil {
		return Record{}, err
	}
	if skip != "" {
		return Record{}, fmt.Errorf("%w: %s", ErrNoSidecar, skip)
	}
	switch held, err := inspect(files, sidecar); {
	case err != nil:
		return Record{}, err
	case held != present:
		return Record{}, fmt.Errorf("%w for %s", ErrNoSidecar, entry)
	}
	data, err := files.ReadPrivateFile(sidecar)
	if errors.Is(err, fs.ErrNotExist) {
		return Record{}, fmt.Errorf("%w for %s", ErrNoSidecar, entry)
	}
	if err != nil {
		return Record{}, err
	}
	record, err := Parse(data)
	if err != nil {
		return Record{}, fmt.Errorf("%s: %w", sidecar, err)
	}
	if record.Content != content {
		return Record{}, fmt.Errorf("%w: %s", ErrContentMismatch, sidecar)
	}
	return record, nil
}

// sidecarOf is the sidecar path of entry, or the skip that says it has none.
func sidecarOf(entry layout.Path) (layout.Path, Skip, error) {
	sidecar, err := layout.AssetSidecar(entry)
	if errors.Is(err, layout.ErrAssetSidecarUnrepresentable) {
		return layout.Path{}, SkipNameTooLong, nil
	}
	return sidecar, "", err
}

// holder is what holds a sidecar path.
type holder int

const (
	absent holder = iota
	present
	obstructed
)

// inspect reports what holds the sidecar path. It looks at each name from
// the top of user/assets/ down and stops at the first one that is missing,
// so it never looks through a file: a parent that is not a directory, or a
// sidecar path that is not a regular file, is obstructed.
func inspect(files *storage.RepositoryFS, sidecar layout.Path) (holder, error) {
	var chain []layout.Path
	for p := sidecar; p != layout.AssetSidecarDir(); {
		chain = append(chain, p)
		parent, err := p.Dir()
		if err != nil {
			return absent, err
		}
		p = parent
	}
	for index := len(chain) - 1; index >= 0; index-- {
		info, err := files.Lstat(chain[index])
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return absent, nil
		case err != nil:
			return absent, err
		case index == 0 && info.Mode().IsRegular():
			return present, nil
		case index == 0 || !info.IsDir():
			return obstructed, nil
		}
	}
	return absent, nil
}

// obstructedSince turns a write that failed because something took the
// path after inspect into the typed skip; any other failure is returned.
func obstructedSince(files *storage.RepositoryFS, sidecar layout.Path, cause error) (Skip, error) {
	if held, err := inspect(files, sidecar); err == nil && held == obstructed {
		return SkipPathObstructed, nil
	}
	return "", cause
}
