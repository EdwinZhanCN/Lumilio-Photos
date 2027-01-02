package duplicate

import (
	"encoding/json"
	"slices"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
)

// Policy says which metadata of the duplicates flows onto the keeper (legacy:
// MergeMetadataPolicy). The defaults are the Apple Photos ones: union albums
// and tags, take the highest rating, or the likes, and keep the keeper's
// description, taking a duplicate's only when it has none.
type Policy struct {
	Albums, Tags, Rating, Liked, Description bool
	// Faces re-parents the duplicates' faces; it applies to a group of method
	// exact only, which detection never makes (see Detect).
	Faces bool
}

// DefaultPolicy is the policy of a merge that names none.
func DefaultPolicy() Policy {
	return Policy{Albums: true, Tags: true, Rating: true, Liked: true, Description: true}
}

// OrDefault is the policy, or the default when every flag is off (legacy:
// MergeGroup: a policy that selects nothing is the default).
func (p Policy) OrDefault() Policy {
	if !p.Albums && !p.Tags && !p.Rating && !p.Liked && !p.Description && !p.Faces {
		return DefaultPolicy()
	}
	return p
}

// MergeRequest is what a caller asks of a merge.
type MergeRequest struct {
	Group  id.ID
	Keeper id.ID
	// Duplicates are the Assets to trash; none means every other member.
	Duplicates []id.ID
	Policy     Policy
}

// MergeFacts are the facts a merge's first read decides on, before the
// Delete (legacy: MergeGroup up to service.go:877).
type MergeFacts struct {
	// Visible is false for a group that does not exist or that the caller's
	// scope does not see: both are the row Absent (amendment 524).
	Visible bool
	Status  State
	Method  Method
	// Members are the group's Assets in their stored order (largest file
	// first).
	Members []Member
	// Trash is true when a Delete of the trash is registered.
	Trash bool
	// KeeperActive is true when the keeper is an active Asset the scope sees
	// (legacy: GetAssetByID, assets_00.sql:46-48).
	KeeperActive bool
}

// MergePlan is a merge the group admits: the Assets to move to the trash, in
// the order they were asked or stored, and the policy in force.
type MergePlan struct {
	Group      id.ID
	Keeper     id.ID
	Duplicates []id.ID
	// Trashed are the duplicates the Delete will move: those not in the trash
	// already.
	Trashed []id.ID
	Policy  Policy
	// Faces is true when the policy asks for the faces and the group's method
	// allows it.
	Faces bool
	// Members are the group's members as the first read saw them, for the
	// bytes the merge recovers.
	Members []Member
}

// RecoveredBytes is the size of the Assets the plan trashes.
func (p MergePlan) RecoveredBytes() int64 {
	size := make(map[id.ID]int64, len(p.Members))
	for _, m := range p.Members {
		size[m.Asset] = m.FileSize
	}
	var n int64
	for _, d := range p.Duplicates {
		n += size[d]
	}
	return n
}

// CheckRequest is the refusal made from the request alone, before the read: a
// request without a group or a keeper is ErrKeeperInvalid (service.go:802-804).
// It is no outcome of the table (amendment 509), so no cell is stepped.
func CheckRequest(req MergeRequest) error {
	if req.Group.IsZero() || req.Keeper.IsZero() {
		return ErrKeeperInvalid
	}
	return nil
}

// DecideMerge is the merge column up to the Delete, in the order of the old
// MergeGroup (service.go:801-877; amendment 524): the request alone, then the
// row (Absent, or resolved), then the refusals of pending x merge that come
// before the Delete: the keeper not a member, a named duplicate that is the
// keeper or not a member, no duplicate left, no Delete registered, the keeper
// not an active Asset. Every refusal after the request's is its cell's. The
// plan is what the Delete and the write take; the state changes only in the
// write (DecideMergeWrite).
func DecideMerge(f MergeFacts, req MergeRequest) (MergePlan, error) {
	if err := CheckRequest(req); err != nil {
		return MergePlan{}, err
	}
	switch {
	case !f.Visible:
		return MergePlan{}, refuse(Absent, EvMerge, reasonNotFound, ErrNotFound)
	case f.Status != Pending:
		return MergePlan{}, refuse(f.Status, EvMerge, reasonResolved, ErrAlreadyResolved)
	}
	member := make(map[id.ID]bool, len(f.Members))
	for _, m := range f.Members {
		member[m.Asset] = true
	}
	if !member[req.Keeper] {
		return MergePlan{}, refuse(Pending, EvMerge, reasonKeeperNotMember, ErrKeeperInvalid)
	}
	var dups []id.ID
	if len(req.Duplicates) == 0 {
		for _, m := range f.Members {
			if m.Asset != req.Keeper {
				dups = append(dups, m.Asset)
			}
		}
	} else {
		for _, d := range req.Duplicates {
			if d == req.Keeper || !member[d] {
				return MergePlan{}, refuse(Pending, EvMerge, reasonDuplicateNotMember, ErrKeeperInvalid)
			}
		}
		dups = slices.Clone(req.Duplicates)
	}
	if len(dups) == 0 {
		return MergePlan{}, refuse(Pending, EvMerge, reasonNoDuplicate, ErrKeeperInvalid)
	}
	if !f.Trash {
		return MergePlan{}, refuse(Pending, EvMerge, reasonNoTrash, ErrNoTrash)
	}
	if !f.KeeperActive {
		return MergePlan{}, refuse(Pending, EvMerge, reasonKeeperInactive, ErrKeeperInvalid)
	}
	var trashed []id.ID
	for _, m := range f.Members {
		if m.Lifecycle != asset.LifecycleTrashed && slices.Contains(dups, m.Asset) {
			trashed = append(trashed, m.Asset)
		}
	}
	policy := req.Policy.OrDefault()
	return MergePlan{
		Group: req.Group, Keeper: req.Keeper, Duplicates: dups, Trashed: trashed, Policy: policy,
		Faces:   policy.Faces && f.Method == MethodExact,
		Members: slices.Clone(f.Members),
	}, nil
}

// RefuseDelete is the refusal of pending x merge when the Delete refuses the
// duplicates (service.go:880-882): the Delete's own error, wrapped with the
// cell's refusal, so the trash's rejection is answered as the trash answers
// it. Nothing is trashed and nothing merged (INV-36). A nil error is no
// refusal.
func RefuseDelete(err error) error {
	if err == nil {
		return nil
	}
	return refuse(Pending, EvMerge, reasonDeleteRefused, err)
}

// WriteFacts are the facts the merge's write transaction decides on, after
// the Delete (questions.md E89).
type WriteFacts struct {
	// Visible is false for a group the transaction finds no row of, or none
	// the scope sees.
	Visible bool
	Status  State
	// KeeperActive is true when the keeper is still an active Asset the scope
	// sees; DuplicatesPresent when every duplicate still has a row the scope
	// sees, in any lifecycle state.
	KeeperActive      bool
	DuplicatesPresent bool
}

// DecideMergeWrite is the merge column in the write transaction, after the
// Delete: a group a detection replaced meanwhile is Absent's second refusal
// (409, E89), a group a concurrent merge or dismissal resolved its resolved
// refusal (409), a keeper or a duplicate that cannot be read the last refusal
// of pending x merge (500, E90); otherwise -> merged. The answer is the state
// to write.
func DecideMergeWrite(f WriteFacts) (State, error) {
	switch {
	case !f.Visible:
		return Absent, refuse(Absent, EvMerge, reasonReplaced, ErrAlreadyResolved)
	case f.Status != Pending:
		return f.Status, refuse(f.Status, EvMerge, reasonResolved, ErrAlreadyResolved)
	case !f.KeeperActive || !f.DuplicatesPresent:
		return Pending, refuse(Pending, EvMerge, reasonWriteFailed, ErrMergeFailed)
	}
	return take(Pending, EvMerge, Merged)
}

// Holder is the user facts of an Asset a merge reads: its rating (nil for
// none), its like and its description.
type Holder struct {
	Rating      *int64
	Liked       bool
	Description string
}

// Preferences are the merged values the policy gathers: nil is "leave it".
type Preferences struct {
	Rating      *int64
	Liked       *bool
	Description *string
}

// Gather is the old computeKeeperPreferences: the highest rating of the keeper
// and the duplicates, the like of any, and the first description of a duplicate
// unless the keeper has one; each only when its flag is on.
func Gather(keeper Holder, dups []Holder, p Policy) Preferences {
	var out Preferences
	if p.Rating && keeper.Rating != nil {
		v := *keeper.Rating
		out.Rating = &v
	}
	if p.Liked {
		v := keeper.Liked
		out.Liked = &v
	}
	for _, d := range dups {
		if p.Rating && d.Rating != nil && (out.Rating == nil || *d.Rating > *out.Rating) {
			v := *d.Rating
			out.Rating = &v
		}
		if p.Liked && d.Liked {
			t := true
			out.Liked = &t
		}
		if p.Description && out.Description == nil && d.Description != "" {
			v := d.Description
			out.Description = &v
		}
	}
	if out.Description != nil && keeper.Description != "" {
		out.Description = nil
	}
	return out
}

// Outcome is what applying Preferences to the keeper writes: a field is
// written only when its Set flag is true (legacy: ApplyMergedKeeperPreferences).
type Outcome struct {
	Rating    *int64
	RatingSet bool
	Liked     bool
	LikedSet  bool
	// Specific is the keeper's specific metadata with the description set.
	Specific    string
	SpecificSet bool
}

// Apply is the old ApplyMergedKeeperPreferences over the keeper's current
// facts: the rating is the higher of the two, the like the OR of the two, the
// description is set only when the keeper's is empty.
func (p Preferences) Apply(keeper Holder, specific string) Outcome {
	var o Outcome
	if p.Rating != nil && (keeper.Rating == nil || *p.Rating > *keeper.Rating) {
		v := *p.Rating
		o.Rating, o.RatingSet = &v, true
	}
	if p.Liked != nil && *p.Liked && !keeper.Liked {
		o.Liked, o.LikedSet = true, true
	}
	if p.Description != nil && !descriptionPresent(specific) {
		if doc, ok := withDescription(specific, *p.Description); ok {
			o.Specific, o.SpecificSet = doc, true
		}
	}
	return o
}

// descriptionPresent is the legacy gate COALESCE(specific_metadata->>'description',
// ”) <> ” (duplicates.sql:260): SQLite's ->> gives text for a string and a
// non-null value of any other kind (a number, a boolean, an array, an object)
// as a non-empty scalar, and NULL for a missing or null member. Only a missing,
// null or "" description, or a document that is not an object, is absent.
func descriptionPresent(specific string) bool {
	if specific == "" {
		return false
	}
	var flat map[string]any
	if json.Unmarshal([]byte(specific), &flat) != nil {
		return false
	}
	switch v := flat["description"].(type) {
	case nil:
		return false
	case string:
		return v != ""
	}
	return true
}

// DescriptionOf is the top-level "description" of a specific metadata
// document, "" for none, a document that is not an object or malformed JSON
// (legacy: descriptionFromMetadata).
func DescriptionOf(specific string) string {
	if specific == "" {
		return ""
	}
	var flat map[string]any
	if json.Unmarshal([]byte(specific), &flat) != nil {
		return ""
	}
	s, _ := flat["description"].(string)
	return s
}

// withDescription sets "description" in the document, making an object of an
// empty one (legacy: json_set(COALESCE(specific_metadata, '{}'), '$.description',
// ...)); ok is false for a document that is not an object.
func withDescription(specific, description string) (string, bool) {
	flat := map[string]json.RawMessage{}
	if specific != "" {
		if json.Unmarshal([]byte(specific), &flat) != nil || flat == nil {
			return "", false
		}
	}
	text, err := json.Marshal(description)
	if err != nil {
		return "", false
	}
	flat["description"] = text
	out, err := json.Marshal(flat)
	if err != nil {
		return "", false
	}
	return string(out), true
}
