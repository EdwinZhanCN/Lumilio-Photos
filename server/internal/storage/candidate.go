package storage

// MarkerStat is how the `.lumiliorepo` of a candidate directory answered.
type MarkerStat uint8

// The answers.
const (
	MarkerStatError   MarkerStat = iota // a stat error that is not "absent"
	MarkerStatAbsent                    // no marker
	MarkerStatPresent                   // a marker file
)

// CandidateFacts are what one direct child of the default Storage Location
// looks like. A path that cannot be canonicalised or is not a direct child is
// `Unavailable` and no other fact is read.
type CandidateFacts struct {
	Unavailable bool
	// RegisteredAtPath: a registered Repository's path is this directory.
	RegisteredAtPath bool
	Marker           MarkerStat
	// MarkerValid: the marker loaded and validated (read only when present).
	MarkerValid bool
	// IDRegistered: the marker's id names a registered Repository (at a
	// different path, since RegisteredAtPath was checked first).
	IDRegistered bool
	// ReadErr: the directory cannot be listed (read only when unmarked).
	ReadErr  bool
	Empty    bool
	Writable bool
	// MountPoint is a Linux mount point; CreatableOnLinux is true elsewhere.
	MountPoint bool
	Linux      bool
}

// Candidate is the classification and what it offers.
type Candidate struct {
	Class     CandidateClass
	CanOpen   bool
	CanCreate bool
}

// ClassifyCandidate is the machine repository-candidate-class, a pure
// function of its facts. The registration is checked before the marker, the
// marker before the directory's contents.
func ClassifyCandidate(f CandidateFacts) Candidate {
	switch {
	case f.Unavailable:
		return Candidate{Class: CandidateUnavailable}
	case f.RegisteredAtPath:
		return Candidate{Class: CandidateRegisteredRepository}
	}
	switch f.Marker {
	case MarkerStatPresent:
		switch {
		case !f.MarkerValid:
			return Candidate{Class: CandidateMarkerInvalid}
		case f.IDRegistered:
			return Candidate{Class: CandidateIdentityError}
		}
		return Candidate{Class: CandidateExistingRepository, CanOpen: true}
	case MarkerStatError:
		return Candidate{Class: CandidateUnavailable}
	case MarkerStatAbsent:
	}
	if f.ReadErr {
		return Candidate{Class: CandidateUnavailable}
	}
	if f.Empty && f.Writable {
		return Candidate{Class: CandidateEmptyWritable, CanCreate: !f.Linux || f.MountPoint}
	}
	return Candidate{Class: CandidateNonemptyUnmarked}
}
