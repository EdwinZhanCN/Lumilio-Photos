package storage

// Access is how the configured path answered a stat.
type Access uint8

// The answers.
const (
	AccessDenied  Access = iota // denied, or any other error: unavailable
	AccessPresent               // a directory is there
	AccessAbsent                // positively absent
)

// DefaultFacts are the facts of one snapshot AssessDefaultLocation decides
// from: the registration, the configured path and what is on disk there.
type DefaultFacts struct {
	Registered     bool
	RegisteredPath string
	// RegisteredID is the Location id the root marker must carry.
	RegisteredID string
	// PathErr is set when the configured path cannot be canonicalised.
	PathErr bool
	// ConfiguredPath is the canonical configured path; unset with PathErr.
	ConfiguredPath string
	Access         Access
	// RootMarker is the reading of `.lumilioroot` at the path and RootID its id.
	RootMarker MarkerState
	RootID     string
	// RepoMarker is the reading of `.lumiliorepo` at the same path.
	RepoMarker MarkerState
}

// AssessDefaultLocation is the machine default-storage-state, a pure function
// of its facts: what the configured Default Storage Location looks like to
// this catalog right now. Nothing is written.
func AssessDefaultLocation(f DefaultFacts) DefaultStorageState {
	if f.PathErr {
		return DefaultStorageUnavailable
	}
	switch f.Access {
	case AccessAbsent:
		if f.Registered {
			return DefaultStorageOffline
		}
		return DefaultStorageUnregistered
	case AccessPresent:
	case AccessDenied:
		return DefaultStorageUnavailable
	}
	if f.Registered && f.RegisteredPath != f.ConfiguredPath {
		return DefaultStoragePathChanged
	}
	switch f.RootMarker {
	case MarkerValid:
		switch {
		case f.RepoMarker == MarkerValid:
			return DefaultStorageRepositoryMarker
		case f.Registered && f.RootID != f.RegisteredID:
			return DefaultStorageIdentityMismatch
		case f.Registered:
			return DefaultStorageReady
		}
		return DefaultStorageUnregistered
	case MarkerAbsent:
		switch {
		case f.RepoMarker == MarkerValid:
			return DefaultStorageRepositoryMarker
		case f.Registered:
			return DefaultStorageMarkerMissing
		}
		return DefaultStorageUnregistered
	case MarkerCorrupt:
		return DefaultStorageMarkerInvalid
	case MarkerUnsupportedVersion:
		return DefaultStorageMarkerUnsupported
	case MarkerPermissionDenied, MarkerUnknown:
	}
	return DefaultStorageUnavailable
}

// Usable reports whether the Primary Repository target below the Location can
// be reviewed at all.
func (s DefaultStorageState) Usable() bool { return s == DefaultStorageReady }
