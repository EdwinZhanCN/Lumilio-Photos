package repofs

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

// PortableBase is `path.Base` of the client's file name after TrimSpace and
// `\` to `/`, validated as a portable media path under `inbox/` (3.2).
func PortableBase(filename string) (string, error) {
	base := path.Base(strings.ReplaceAll(strings.TrimSpace(filename), "\\", "/"))
	if base == "" || base == "." || base == "/" {
		return "", ErrPathInvalid
	}
	if _, err := ParseMedia(path.Join(Inbox, base)); err != nil {
		return "", err
	}
	return base, nil
}

// Placement is what the placement of a committed original needs.
type Placement struct {
	Strategy         Strategy
	Duplicate        DuplicateMode
	CommitTime       time.Time // the template uses it in UTC
	OriginalFilename string
	ContentHash      string // lower-case hex of the full BLAKE3 hash
}

// PlacementIDs is the source of the random suffix of a renamed file.
type PlacementIDs = id.Source

// ResolveTarget gives the media path a staged file is committed to (3.2, 3.3).
// exists reports whether a media path is taken. An existing original is never
// chosen: the result is a free name, the content-addressed name (cas has no
// rename), or, under mode `uuid`, a suffixed name that is not checked.
func ResolveTarget(in Placement, exists func(Path) (bool, error), ids PlacementIDs) (Path, error) {
	name, err := PortableBase(in.OriginalFilename)
	if err != nil {
		return Path{}, err
	}
	switch in.Strategy {
	case StrategyDate, StrategyCAS, StrategyFlat:
	default:
		return Path{}, fmt.Errorf("repofs: storage strategy %q", in.Strategy)
	}
	if in.Strategy == StrategyCAS && len(in.ContentHash) >= 6 {
		h := in.ContentHash
		return ParseMedia(path.Join(Inbox, h[0:2], h[2:4], h[4:6], h+path.Ext(name)))
	}
	dir := Inbox
	if in.Strategy != StrategyFlat {
		t := in.CommitTime.UTC()
		dir = path.Join(Inbox, fmt.Sprintf("%d", t.Year()), fmt.Sprintf("%02d", int(t.Month())))
	}
	return uniqueName(dir, name, in.Duplicate, exists, ids)
}

func uniqueName(dir, name string, mode DuplicateMode, exists func(Path) (bool, error), ids id.Source) (Path, error) {
	free := func(candidate string) (Path, bool, error) {
		p, err := ParseMedia(path.Join(dir, candidate))
		if err != nil {
			return Path{}, false, err
		}
		taken, err := exists(p)
		return p, !taken, err
	}
	p, ok, err := free(name)
	if ok || err != nil {
		return p, err
	}
	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)
	short := func() string { return ids.New().String()[:8] }
	if mode == DuplicateUUID {
		return ParseMedia(path.Join(dir, fmt.Sprintf("%s_%s%s", base, short(), ext)))
	}
	for i := 1; i <= 999; i++ {
		p, ok, err := free(fmt.Sprintf("%s (%d)%s", base, i, ext))
		if ok || err != nil {
			return p, err
		}
	}
	return ParseMedia(path.Join(dir, fmt.Sprintf("%s_%s%s", base, short(), ext)))
}

// MaxRestoreAttempts bounds RestoreCandidate (7.4).
const MaxRestoreAttempts = 1000

// RestoreCandidate is the attempt-th target of a restore: the original path,
// then `<stem> (restored)<ext>`, then `<stem> (restored N)<ext>` with N the
// attempt number from 2 (7.4).
func RestoreCandidate(original Path, attempt int) (Path, error) {
	if !original.IsMedia() {
		return Path{}, fmt.Errorf("%w: restore names a media path", ErrPathNamespace)
	}
	if attempt < 0 || attempt >= MaxRestoreAttempts {
		return Path{}, errors.New("repofs: restore attempts exhausted")
	}
	if attempt == 0 {
		return original, nil
	}
	dir, name := path.Split(original.value)
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if attempt == 1 {
		return ParseMedia(dir + stem + " (restored)" + ext)
	}
	return ParseMedia(fmt.Sprintf("%s%s (restored %d)%s", dir, stem, attempt, ext))
}
