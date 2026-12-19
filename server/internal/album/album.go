// Package album is the model of the album unit: albums of one user, their
// members in order, and the decisions the old service and its routes made on
// the way (legacy: server/internal/assets/albums/albums.go,
// server/internal/api/assets/albums.go, assets.go). It holds no state machine:
// an album is a row with a name, a type and a cover, and the unit's rules are
// refusals and the plan of a PATCH.
//
// Every function is pure. The store loads the facts and applies the plan in one
// transaction; ops decides who may ask and which lane a request runs on; the
// routes map the refusals here to Problems (DESIGN 3.2).
package album

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// ID is albums.album_id: the old catalog's `INTEGER PRIMARY KEY`, served as an
// int32 by the contract. A real album's is positive.
type ID int64

// Type is albums.album_type.
type Type string

// The three types the column holds (its CHECK). The routes accept Default and
// Bio only (CheckType); Smart is a value of the schema no route sets.
const (
	Default Type = "default"
	Smart   Type = "smart"
	Bio     Type = "bio"
)

// Valid reports whether t is one the column's CHECK accepts.
func (t Type) Valid() bool { return t == Default || t == Smart || t == Bio }

// Album is one albums row.
type Album struct {
	ID    ID
	Owner owner.UserID
	Name  string
	// Description is nil for none (NULL).
	Description *string
	// Cover is the Asset the owner chose, zero for none.
	Cover     id.ID
	Type      Type
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Summary is an album with the count of its active Assets and the Asset its
// cover shows: the chosen cover when it is active, else the first member.
type Summary struct {
	Album
	AssetCount int64
	// DisplayCover is zero for none.
	DisplayCover id.ID
}

// Membership is an album an Asset belongs to, with the Asset's place in it.
type Membership struct {
	Album
	Position int64
	// AddedTime is the zero time when the row has none.
	AddedTime time.Time
}

// The refusals of the unit. A request that fails one of them is answered by the
// http package; nothing here knows a status code.
var (
	// ErrNotFound is an album that does not exist (the old sql.ErrNoRows of
	// GetAlbum).
	ErrNotFound = errors.New("album: not found")
	// ErrInvalid is a write the albums table refuses: a type outside its CHECK
	// (the empty type the routes let through) or a cover that names no Asset
	// (the foreign key). The old routes answered both with a plain 500 (B7,
	// scenario albums-validation-refusals).
	ErrInvalid = errors.New("album: the type or the cover is refused by the catalog")
	// ErrInvalidType is an album_type of a request other than none, "", default
	// or bio.
	ErrInvalidType = errors.New("album_type must be default or bio")
	// ErrInvalidCover is a cover_asset_id that is not a lowercase version 4 UUID.
	ErrInvalidCover = errors.New("cover_asset_id must be a UUID")
	// ErrInvalidRepository is a repository_id that is not a UUID.
	ErrInvalidRepository = errors.New("repository_id must be a UUID")
	// ErrNotBio refuses a BioCLIP rebuild of an album that is not a bio album.
	ErrNotBio = errors.New("album is not a bio album")
	// ErrBioCLIPUnavailable refuses a BioCLIP rebuild while BioCLIP is disabled
	// or no node offers it.
	ErrBioCLIPUnavailable = errors.New("bioclip is unavailable")
	// ErrCrossUser refuses an Asset of one user in the album of another to a
	// caller who is not an administrator.
	ErrCrossUser = errors.New("cross-user album access denied")
)

// CheckType is the old checkAlbumType: a request may name no type, an empty one,
// default, or bio. The empty type passes here and is refused by the catalog
// (ErrInvalid), as the old server did.
func CheckType(t *string) error {
	if t == nil {
		return nil
	}
	switch *t {
	case "", string(Default), string(Bio):
		return nil
	}
	return ErrInvalidType
}

// uuid4 is the form gin's uuid4 binding accepted for a cover Asset ID: a
// lowercase version 4 UUID (legacy: api/assets/albums.go:473).
var uuid4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// ParseCover is the old coverAsset: the Asset id of a cover, which must be a
// lowercase version 4 UUID.
func ParseCover(raw string) (id.ID, error) {
	if !uuid4.MatchString(raw) {
		return id.ID{}, ErrInvalidCover
	}
	v, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, ErrInvalidCover
	}
	return v, nil
}

// ParseRepository is the Repository an Asset list or a read is narrowed to
// (legacy: RepositoryScope.repository): blank is none, a value that is not a UUID
// is ErrInvalidRepository.
func ParseRepository(raw string) (id.ID, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return id.ID{}, nil
	}
	v, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, fmt.Errorf("%w: %w", ErrInvalidRepository, err)
	}
	return v, nil
}

// The page of a list: a limit below 1 is 20, one above 100 is 100, a negative
// offset is 0 (legacy: api/assets/albums.go:160-168, api/auth/users.go:148-159).
const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// ClampPage is the page a list answers for the limit and offset asked.
func ClampPage(limit, offset int64) (int64, int64) {
	if limit < 1 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// NewAlbum describes the album to create. A nil Type is the default type. The
// owner is the scope the store creates it in, never a field of the request.
type NewAlbum struct {
	Name        string
	Description *string
	Type        *string
	Cover       id.ID
}

// Row is the album a create writes (the instants are the transaction's).
type Row struct {
	Name        string
	Description *string
	Cover       id.ID
	Type        Type
}

// DecideCreate is the old CreateAlbum: the default type unless one is named,
// and the catalog's CHECK on the type (ErrInvalid).
func DecideCreate(n NewAlbum) (Row, error) {
	t := Default
	if n.Type != nil {
		t = Type(*n.Type)
	}
	if !t.Valid() {
		return Row{}, ErrInvalid
	}
	return Row{Name: n.Name, Description: n.Description, Cover: n.Cover, Type: t}, nil
}

// Changes are the fields an update sets; a nil (or zero) field keeps its value.
// There is no way to clear a description to NULL or a cover to none.
type Changes struct {
	Name        *string
	Description *string
	Type        *string
	Cover       id.ID
}

// Patch is the album an update leaves and what the type change asks of the
// predictions (DESIGN 6.3, amendment 459).
type Patch struct {
	Name        string
	Description *string
	Cover       id.ID
	Type        Type
	// Demoted is a change from bio to another type: the Assets of the album
	// that are in no other bio album lose their species predictions.
	Demoted bool
	// Promoted is a change to bio from another type: the album's photos
	// without predictions are queued for BioCLIP, when it is available.
	Promoted bool
}

// DecidePatch is the old UpdateAlbum. cur is the album as the command read it
// before its transaction: the type changes it compares are against that read,
// as the old service's. The new type must meet the catalog's CHECK.
func DecidePatch(cur Album, c Changes) (Patch, error) {
	p := Patch{Name: cur.Name, Description: cur.Description, Cover: cur.Cover, Type: cur.Type}
	if c.Name != nil {
		p.Name = *c.Name
	}
	if c.Description != nil {
		p.Description = c.Description
	}
	if c.Type != nil {
		p.Type = Type(*c.Type)
	}
	if !c.Cover.IsZero() {
		p.Cover = c.Cover
	}
	if !p.Type.Valid() {
		return Patch{}, ErrInvalid
	}
	p.Demoted = cur.Type == Bio && p.Type != Bio
	p.Promoted = cur.Type != Bio && p.Type == Bio
	return p, nil
}

// AddFacts are what the old sameOwner compared when an Asset joins an album.
type AddFacts struct {
	Admin      bool
	AssetOwner owner.UserID
	AlbumOwner owner.UserID
}

// DecideAdd is the old sameOwner: unless the caller is an administrator, an
// Asset of one user does not go into the album of another. (The caller of a
// non-administrator is the album's owner and the Asset's, so this refuses only
// what the two ownerAccess checks before it let through.)
func DecideAdd(f AddFacts) error {
	if f.AssetOwner == f.AlbumOwner || f.Admin {
		return nil
	}
	return ErrCrossUser
}

// DecideRebuild is the old RebuildBioClip's two refusals, in its order: the
// type of the album as the command read it, then whether BioCLIP can run.
func DecideRebuild(t Type, available bool) error {
	if t != Bio {
		return ErrNotBio
	}
	if !available {
		return ErrBioCLIPUnavailable
	}
	return nil
}

// EnrichOnAdd says whether an Asset that joined an album is queued for BioCLIP:
// only a photo joining a bio album, when BioCLIP is available (legacy:
// enqueueAddedAsset).
func EnrichOnAdd(t Type, photo, available bool) bool {
	return t == Bio && photo && available
}

// EnrichBatch is how many Assets one transaction of an enrichment request
// carries (legacy: work/pipeline enrichRequestBatchSize).
const EnrichBatch = 64

// Batches splits n requests into the sizes of the transactions that carry them.
func Batches(n int) []int {
	var out []int
	for n > 0 {
		k := min(n, EnrichBatch)
		out = append(out, k)
		n -= k
	}
	return out
}
