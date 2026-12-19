// Package proof holds the proof values that must precede a destructive
// catalog change (DESIGN 11, amendments 174 and 255).
//
// The types live in this pure package, with unexported fields, so a store, a
// model and repofs can all name them. Each is made only by its Mint function,
// and rule proof-mint lets one package call each: MintAbsence and
// MintUnavailable internal/repofs, MintAdmission internal/storage. A composite
// literal outside this package is refused by the same rule; a zero value can
// still be declared, so a consumer calls Valid first and refuses a zero proof
// before any statement. A proof names its subject, and a consumer compares
// the subject with the row it changes and refuses another.
package proof

import (
	"strings"

	"lumilio.dev/server/internal/kernel/id"
)

// Absence says no entry of a kind was observed at a path of a Repository
// (amendment 449): a directory's absence covers every path below it.
type Absence struct {
	repo id.ID
	path string
	dir  bool
	ok   bool
}

// MintAbsence makes the proof that no entry of the given kind (dir: a
// directory; else a file) is at path in repo. A zero repo or an empty path is
// a caller bug and panics: a Mint always makes a valid proof.
func MintAbsence(repo id.ID, path string, dir bool) Absence {
	if repo.IsZero() || path == "" {
		panic("proof: MintAbsence needs a repository and a path")
	}
	return Absence{repo: repo, path: path, dir: dir, ok: true}
}

// Dir reports that the absent entry was a directory.
func (a Absence) Dir() bool { return a.dir }

// Valid reports a proof made by MintAbsence.
func (a Absence) Valid() bool { return a.ok }

// Repository is the Repository the observation was made in.
func (a Absence) Repository() id.ID { return a.repo }

// Path is the repository path the absence was observed at.
func (a Absence) Path() string { return a.path }

// Covers reports whether the proof is valid and is about exactly this entry
// (same Repository, path and kind) or, when it is a directory's, any entry of
// that Repository below its path.
func (a Absence) Covers(repo id.ID, path string, dir bool) bool {
	if !a.ok || a.repo != repo {
		return false
	}
	if a.path == path && a.dir == dir {
		return true
	}
	return a.dir && strings.HasPrefix(path, a.path+"/")
}

// Unavailable says a Repository was observed unavailable.
type Unavailable struct {
	repo id.ID
	ok   bool
}

// MintUnavailable makes the proof that repo is unavailable. A zero repo panics.
func MintUnavailable(repo id.ID) Unavailable {
	if repo.IsZero() {
		panic("proof: MintUnavailable needs a repository")
	}
	return Unavailable{repo: repo, ok: true}
}

// Valid reports a proof made by MintUnavailable.
func (u Unavailable) Valid() bool { return u.ok }

// Repository is the Repository that was unavailable.
func (u Unavailable) Repository() id.ID { return u.repo }

// Covers reports whether the proof is valid and is about this Repository.
func (u Unavailable) Covers(repo id.ID) bool { return u.ok && u.repo == repo }

// Admission says a Repository admitted a file-changing call in one generation.
type Admission struct {
	repo       id.ID
	generation uint64
	ok         bool
}

// MintAdmission makes the admission of repo in generation. A zero repo panics.
func MintAdmission(repo id.ID, generation uint64) Admission {
	if repo.IsZero() {
		panic("proof: MintAdmission needs a repository")
	}
	return Admission{repo: repo, generation: generation, ok: true}
}

// Valid reports a proof made by MintAdmission.
func (a Admission) Valid() bool { return a.ok }

// Repository is the Repository the admission names.
func (a Admission) Repository() id.ID { return a.repo }

// Generation is the admission's generation.
func (a Admission) Generation() uint64 { return a.generation }

// Covers reports whether the proof is valid and names this Repository.
func (a Admission) Covers(repo id.ID) bool { return a.ok && a.repo == repo }
