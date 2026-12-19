package setup

// PrimaryAccess is how the target answered a stat.
type PrimaryAccess uint8

// The answers; anything but present and absent makes the target unavailable.
const (
	AccessUnobservable PrimaryAccess = iota
	AccessPresent
	AccessAbsent
)

// MarkerReading is the reading of the Repository marker at the target.
type MarkerReading uint8

// The readings of `.lumiliorepo`.
const (
	MarkerUnknown MarkerReading = iota // permission denied, or no answer
	MarkerAbsent
	MarkerCorrupt
	MarkerUnsupported
	MarkerValid
)

// DirReading is the reading of one layout directory of an unregistered tree.
type DirReading uint8

// The readings: a directory that is neither present nor absent (a file where a
// directory belongs, an unreadable one) makes the target unavailable.
const (
	DirUnreadable DirReading = iota
	DirPresent
	DirAbsent
)

// PrimaryFacts are what one snapshot of the target shows, read by setup/ops:
// the shared assessment of the create target and, for a valid marker, the
// registration and the layout (legacy: setup_primary.go assessSetupPrimary
// Resolved). It is the whole input of AssessPrimary.
type PrimaryFacts struct {
	// Supported is the classification's verdict: supported, with no problem.
	Supported bool
	Access    PrimaryAccess
	Marker    MarkerReading
	// CanCreate is the classification's: supported, no marker, and the target
	// absent or an empty directory.
	CanCreate bool
	// Registered says the marker's identity is already a Repository of this
	// catalog. Read only for a valid marker.
	Registered bool
	// PrivateRoot and Inbox are the layout directories, read only for a valid,
	// unregistered marker.
	PrivateRoot, Inbox DirReading
}

// The directories whose absence an adoption repairs.
const (
	LayoutPrivateRoot = ".lumilio"
	LayoutInbox       = "inbox"
)

// AssessPrimary is the machine setup-primary-state, a pure function of its
// facts (legacy: setup_primary.go:131-201): in this order, the classification
// and the stat, the marker, the registration and the layout. missing lists the
// layout directories an adoption would add, in the old order (the private root,
// then the inbox); it is set only for adoptable and layout_repairable.
func AssessPrimary(f PrimaryFacts) (state PrimaryState, missing []string) {
	if !f.Supported {
		return PrimaryUnavailable, nil
	}
	if f.Access != AccessPresent && f.Access != AccessAbsent {
		return PrimaryUnavailable, nil
	}
	switch f.Marker {
	case MarkerAbsent:
		if f.CanCreate {
			return PrimaryCreatable, nil
		}
		return PrimaryNonemptyUnmarked, nil
	case MarkerCorrupt:
		return PrimaryMarkerInvalid, nil
	case MarkerUnsupported:
		return PrimaryMarkerUnsupported, nil
	case MarkerValid:
	case MarkerUnknown:
		return PrimaryUnavailable, nil
	}
	if f.Registered {
		return PrimaryRegistered, nil
	}
	for _, d := range []struct {
		name string
		r    DirReading
	}{{LayoutPrivateRoot, f.PrivateRoot}, {LayoutInbox, f.Inbox}} {
		switch d.r {
		case DirAbsent:
			missing = append(missing, d.name)
		case DirPresent:
		case DirUnreadable:
			return PrimaryUnavailable, nil
		}
	}
	if len(missing) > 0 {
		return PrimaryLayoutRepairable, missing
	}
	return PrimaryAdoptable, nil
}

// The legal actions of a setup review (legacy: SetupAction*).
const (
	ActionCreate         = "create"
	ActionAdopt          = "adopt"
	ActionFreshElsewhere = "fresh_elsewhere"
)

// Actions are the legal transitions of a state. FreshElsewhere is always
// legal before the Primary exists: the Default Storage Location moves through
// the manifest and the old tree is left untouched.
func Actions(s PrimaryState) []string {
	switch s {
	case PrimaryCreatable:
		return []string{ActionCreate, ActionFreshElsewhere}
	case PrimaryAdoptable, PrimaryLayoutRepairable:
		return []string{ActionAdopt, ActionFreshElsewhere}
	case PrimaryRegistered, PrimaryNonemptyUnmarked, PrimaryMarkerInvalid, PrimaryMarkerUnsupported, PrimaryUnavailable:
	}
	return []string{ActionFreshElsewhere}
}

// Adoptable reports whether the explicit adopt action is legal.
func Adoptable(s PrimaryState) bool {
	return s == PrimaryAdoptable || s == PrimaryLayoutRepairable
}
