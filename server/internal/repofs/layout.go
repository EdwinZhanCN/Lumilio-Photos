package repofs

import (
	"io/fs"
	"path"
	"strings"
)

// CacheDirTag is the exact content of `cache/CACHEDIR.TAG` (4.2).
const CacheDirTag = "Signature: 8a477f597d28d172789f06886806bc55\n" +
	"# This directory holds Lumilio derivatives (thumbnails, transcodes,\n" +
	"# waveforms, face crops). Lumilio rebuilds them; it is safe to delete\n" +
	"# and to exclude from backups.\n"

// Policy is the row of 4.1 for one class.
type Policy struct {
	Class      Class
	AtInit     bool
	Perm       fs.FileMode
	Disposable bool
	Backup     string
}

var policies = []Policy{
	{ClassUser, true, 0o755, false, "include"},
	{ClassTrash, true, 0o755, false, "include"},
	{ClassCache, true, 0o755, true, "exclude"},
	{ClassWork, true, 0o700, false, "exclude"},
	{ClassQuarantine, false, 0o700, false, "include"},
	{ClassLogs, true, 0o755, true, "optional"},
}

// Policies is the class table of 4.1.
func Policies() []Policy { return append([]Policy(nil), policies...) }

func policyOf(c Class) Policy {
	for _, p := range policies {
		if p.Class == c {
			return p
		}
	}
	return Policy{Class: ClassUnknown}
}

// PolicyOf is the row of a class; an unknown class is preserved and never cleaned.
func PolicyOf(c Class) Policy { return policyOf(c) }

// InitEntry is one thing `Init` makes (4.2).
type InitEntry struct {
	Path    string // root-relative, slash form
	Perm    fs.FileMode
	Dir     bool
	Content string
}

// InitEntries is the idempotent list of 4.2, in creation order.
func InitEntries() []InitEntry {
	e := []InitEntry{{Path: Inbox, Perm: 0o755, Dir: true}, {Path: PrivateRoot, Perm: 0o755, Dir: true}}
	for _, p := range policies {
		if p.AtInit {
			e = append(e, InitEntry{Path: path.Join(PrivateRoot, string(p.Class)), Perm: p.Perm, Dir: true})
		}
	}
	for _, d := range []string{studioDir, assetSidecarDir, trashFilesDir, trashInfoDir, artifactsDir, uploadsDir, tempDir} {
		class, _, _ := strings.Cut(d, "/")
		e = append(e, InitEntry{Path: path.Join(PrivateRoot, d), Perm: policyOf(Class(class)).Perm, Dir: true})
	}
	return append(e,
		InitEntry{Path: path.Join(PrivateRoot, cacheDirTag), Perm: 0o644, Content: CacheDirTag},
		InitEntry{Path: path.Join(PrivateRoot, string(ClassLogs), "operations.log"), Perm: 0o644},
		InitEntry{Path: path.Join(PrivateRoot, string(ClassLogs), "error.log"), Perm: 0o644},
	)
}

// TreeReport is what `Validate` found (4.2).
type TreeReport struct {
	Missing      []string
	WrongKind    []string
	Inaccessible []string
	Unknown      []string
}

// Repairable: nothing is the wrong kind or unreadable.
func (r TreeReport) Repairable() bool { return len(r.WrongKind) == 0 && len(r.Inaccessible) == 0 }
