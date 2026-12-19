package place

import (
	"fmt"
	"strconv"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// The delivery arguments of the two projections place owns (DESIGN 7.2: a
// delivery is a kind and unique arguments; the route of the group is
// (rebuild_projection_batch, GroupLocation) and (…, GroupResolution)). The
// old arguments were ProjectionKind, Scope, SourceRevision and
// ProjectionVersion (legacy: jobs/macro.go; scheduler.go:337-371).
const (
	// Kind is the delivery kind that carries every projection.
	Kind = "rebuild_projection_batch"
	// GroupLocation and GroupResolution are the groups place registers.
	GroupLocation   = "location"
	GroupResolution = "location_resolution"
	// DeriveBatch is how many deliveries one derive asks for (legacy: the
	// scheduler's batch size, app.go:820).
	DeriveBatch = 256
)

// LocationKey names one location delivery: the scope (a Repository and an
// owner) and the revisions it was derived at. For a location scope the
// source revision and the projection version are one number.
type LocationKey struct {
	Repository id.ID
	Owner      owner.UserID
	Source     int64
}

// String is the canonical arguments: "<repository>:<owner>:<source>".
func (k LocationKey) String() string {
	return k.Repository.String() + ":" + strconv.FormatInt(int64(k.Owner), 10) + ":" + strconv.FormatInt(k.Source, 10)
}

// ParseLocationKey reads the arguments of a location delivery; anything that
// is not a repository, a positive owner and a positive revision is ErrInvalid.
func ParseLocationKey(s string) (LocationKey, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return LocationKey{}, invalidf("location delivery scope %q", s)
	}
	repo, err := id.Parse(parts[0])
	if err != nil || repo.IsZero() {
		return LocationKey{}, invalidf("location delivery repository %q", parts[0])
	}
	user, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || user <= 0 {
		return LocationKey{}, invalidf("location delivery owner %q", parts[1])
	}
	source, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || source <= 0 {
		return LocationKey{}, invalidf("location delivery revision %q", parts[2])
	}
	return LocationKey{Repository: repo, Owner: owner.UserID(user), Source: source}, nil
}

// ResolutionKey names the one resolution delivery: the geocoding revision
// (the row's source revision) and the projection version.
type ResolutionKey struct {
	Source  int64
	Version uint64
}

// String is the canonical arguments: "all:<source>:<version>".
func (k ResolutionKey) String() string {
	return fmt.Sprintf("all:%d:%d", k.Source, k.Version)
}

// ParseResolutionKey reads the arguments of a resolution delivery.
func ParseResolutionKey(s string) (ResolutionKey, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 3 || parts[0] != "all" {
		return ResolutionKey{}, invalidf("location resolution delivery scope %q", s)
	}
	source, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || source <= 0 {
		return ResolutionKey{}, invalidf("location resolution revision %q", parts[1])
	}
	version, err := strconv.ParseUint(parts[2], 10, 64)
	if err != nil || version == 0 {
		return ResolutionKey{}, invalidf("location resolution version %q", parts[2])
	}
	return ResolutionKey{Source: source, Version: version}, nil
}
