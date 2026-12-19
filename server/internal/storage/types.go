package storage

import (
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Repository is one registered Repository as the catalog records it: its
// identity and root, the marker config cached from disk, its state, and the
// name rules of the volume its entries are keyed under (VolumeRules).
//
// Reachability, Activity and Role are the three machines that own the row's
// columns (repository-reachability, repository-activity, repository-role).
type Repository struct {
	ID           id.ID
	Name         string
	Path         string
	Config       db.JSON
	Reachability ReachState
	Activity     ActivityState
	Role         RoleState
	// DefaultOwner is the Host Owner the Repository's ownerless data belongs
	// to; nil until a user exists (the follower of amendment 425 sets it).
	DefaultOwner *owner.UserID
	Location     id.ID
	Rules        VolumeRules
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Location is one registered Storage Location as the catalog records it.
type Location struct {
	ID               id.ID
	Name             string
	Path             string
	Kind             LocationKind
	Status           LocationStatus
	MountFingerprint string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// MarkerState is how a marker read ended; its values are repofs.ReadState's
// (this package is pure, so the edge converts).
type MarkerState string

// The six states of a marker read.
const (
	MarkerValid              MarkerState = "valid"
	MarkerAbsent             MarkerState = "absent"
	MarkerPermissionDenied   MarkerState = "permission_denied"
	MarkerUnknown            MarkerState = "unknown"
	MarkerCorrupt            MarkerState = "corrupt"
	MarkerUnsupportedVersion MarkerState = "unsupported_version"
)

// VolumeRules are the measured name rules of a Repository's volume, as the
// catalog records them (`path_case`, `path_normalization`). Its text is
// repofs.VolumeRules'; a row that carries no rule is refused when written.
type VolumeRules struct {
	Case string // "sensitive" or "insensitive"
	Norm string // "none", "nfc" or "nfd"
}

// Qualified reports rules a Repository may be registered under: both measured.
func (v VolumeRules) Qualified() bool {
	return (v.Case == "sensitive" || v.Case == "insensitive") &&
		(v.Norm == "none" || v.Norm == "nfc" || v.Norm == "nfd")
}
