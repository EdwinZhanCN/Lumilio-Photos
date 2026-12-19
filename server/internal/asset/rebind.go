package asset

// Rebind is what the hash commit does with the Asset of a hashed entry
// (INV-38, INV-39; legacy: storage/scan/hash.go commitHashTx, amendment 019).
type Rebind int

const (
	// KeepAsset: the entry was already bound to an Asset of this content.
	KeepAsset Rebind = iota + 1
	// UseExisting: the owner already has an Asset for the new content; the
	// entry binds to it. A bound entry that was that Asset's only present
	// file leaves a missing entry behind, so the old Asset keeps its metadata.
	UseExisting
	// Repoint: no other Asset has the content and the entry's Asset has no
	// other entry in any state but missing: the Asset takes the new content.
	Repoint
	// NewAsset: a new Asset for the content. When the entry was bound, the
	// new Asset inherits the old one's user metadata, tags and albums.
	NewAsset
)

func (r Rebind) String() string {
	switch r {
	case KeepAsset:
		return "keep"
	case UseExisting:
		return "use-existing"
	case Repoint:
		return "repoint"
	case NewAsset:
		return "new"
	}
	return "rebind(?)"
}

// RebindFacts are what the decision reads.
type RebindFacts struct {
	// Bound: the entry has an Asset.
	Bound bool
	// SameContent: the entry's Asset already has the hashed content.
	SameContent bool
	// ExistingForContent: the owner has an Asset for the hashed content.
	ExistingForContent bool
	// OtherEntries: the entry's Asset has another entry in a state other
	// than missing (amendment 019: the old guard looked at present only).
	OtherEntries bool
}

// DecideRebind is the three cases of INV-39 and the cases around them.
func DecideRebind(f RebindFacts) Rebind {
	switch {
	case f.Bound && f.SameContent:
		return KeepAsset
	case f.ExistingForContent:
		return UseExisting
	case f.Bound && !f.OtherEntries:
		return Repoint
	}
	return NewAsset
}
