package ops

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"lumilio.dev/server/internal/asset"
	assetcompose "lumilio.dev/server/internal/asset/compose"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/trash"
)

// ReadCatalog is what the read operations ask of the catalog: each method takes
// the request's reader first and runs on a snapshot of it. A test gives the
// operations a fake.
type ReadCatalog interface {
	OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error)
	Active(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (assetcompose.Active, error)
	DeleteFacts(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, assets []id.ID) ([]trash.AssetFacts, error)
	Repositories(r *catalog.Reader, dl wait.Deadline) ([]storagestore.Repo, error)
	Held(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) ([]id.ID, error)
}

// NewReadCatalog is the ReadCatalog over the request's reader (DESIGN 9.3): it
// holds nothing, and each method reads on the reader it is given.
func NewReadCatalog() ReadCatalog { return liveReads{} }

type liveReads struct{}

func (liveReads) live(r *catalog.Reader) (liveCatalog, error) {
	if r == nil {
		return liveCatalog{}, errors.New("trash: request read without a reader")
	}
	return liveCatalog{reader: r}, nil
}

func (l liveReads) OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error) {
	c, err := l.live(r)
	if err != nil {
		return 0, err
	}
	return c.OwnerOf(r, dl, aid, anyState)
}

func (l liveReads) Active(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (assetcompose.Active, error) {
	c, err := l.live(r)
	if err != nil {
		return assetcompose.Active{}, err
	}
	return c.Active(r, dl, sc, aid)
}

func (l liveReads) DeleteFacts(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, assets []id.ID) ([]trash.AssetFacts, error) {
	c, err := l.live(r)
	if err != nil {
		return nil, err
	}
	return c.DeleteFacts(r, dl, sc, assets)
}

func (l liveReads) Repositories(r *catalog.Reader, dl wait.Deadline) ([]storagestore.Repo, error) {
	c, err := l.live(r)
	if err != nil {
		return nil, err
	}
	return c.Repositories(r, dl)
}

func (l liveReads) Held(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) ([]id.ID, error) {
	c, err := l.live(r)
	if err != nil {
		return nil, err
	}
	return c.Held(r, dl, sc, repository)
}

// ReadsConfig is what NewReads needs: the read seam.
type ReadsConfig struct {
	Catalog ReadCatalog
	// RetentionDays is how long an unheld trashed file is kept.
	RetentionDays int
}

// Reads is the unit's read operations; it holds no writer (DESIGN 9.3).
type Reads struct{ cfg ReadsConfig }

// NewReads returns the read operations.
func NewReads(cfg ReadsConfig) *Reads { return &Reads{cfg: cfg} }

// RetentionDays is how long an unheld trashed file is kept before it is
// deleted permanently.
func (r *Reads) RetentionDays() int { return r.cfg.RetentionDays }

// RepositoryRef names a Repository.
type RepositoryRef struct {
	ID   id.ID
	Name string
}

// Impact is what deleting a selection of Assets would move into the Repository
// trash: the present files, their bytes and the Repositories they are in, in the
// order first seen over the Assets by id (legacy: assets.DeleteImpact).
type Impact struct {
	Assets        int
	Files         int
	Bytes         int64
	Repositories  []RepositoryRef
	RetentionDays int
}

// Authorize is authorizeSelection on the request's reader, for the Read routes.
func (r *Reads) Authorize(rd *catalog.Reader, dl wait.Deadline, who trash.Caller, ids []id.ID) (Selected, error) {
	return authorizeSelection(r.cfg.Catalog, rd, dl, who, ids)
}

// Impact answers POST /api/v1/assets/delete-impact, a Write operation that
// changes nothing (a non-GET route is no Read route): the whole selection is
// authorized first, each Asset once, then read from the catalog alone, on the
// generation's reader.
func (s *Service) Impact(dl wait.Deadline, who trash.Caller, ids []id.ID) (Impact, error) {
	rd := s.cfg.Reader
	sel, err := authorizeSelection(s.cfg.Catalog, rd, dl, who, ids)
	if err != nil {
		return Impact{}, err
	}
	out := Impact{Assets: len(sel.IDs), Repositories: []RepositoryRef{}, RetentionDays: s.cfg.RetentionDays}
	byAsset := map[id.ID]trash.AssetFacts{}
	for _, g := range sel.groups() {
		got, err := s.cfg.Catalog.DeleteFacts(rd, dl, g.scope, g.ids)
		if err != nil {
			return Impact{}, fmt.Errorf("list entries of the selection: %w", err)
		}
		for _, f := range got {
			byAsset[f.Asset] = f
		}
	}
	rows, err := s.cfg.Catalog.Repositories(rd, dl)
	if err != nil {
		return Impact{}, err
	}
	names := map[id.ID]string{}
	for _, row := range rows {
		names[row.ID] = row.Name
	}
	// The old read listed the entries by asset_id, repository_id and path
	// (legacy: repository_scan_index.sql:392-397, ListRepositoryEntriesForAssets;
	// assets/availability.go:72-99), so the Repositories are in the order first
	// seen over the Assets by id, not in the order of the request.
	order := slices.Clone(sel.IDs)
	slices.SortFunc(order, func(a, b id.ID) int { return strings.Compare(a.String(), b.String()) })
	seen := map[id.ID]bool{}
	for _, a := range order {
		for _, e := range byAsset[a].Entries {
			if e.State != asset.EntryPresent {
				continue
			}
			out.Files++
			out.Bytes += e.Size
			if seen[e.Repository] {
				continue
			}
			name, ok := names[e.Repository]
			if !ok {
				return Impact{}, fmt.Errorf("read repository %s: %w", e.Repository, storage.ErrRepositoryNotFound)
			}
			out.Repositories = append(out.Repositories, RepositoryRef{ID: e.Repository, Name: name})
			seen[e.Repository] = true
		}
	}
	return out, nil
}

// Availability is whether an Asset's original can be opened now. It is read from
// the catalog alone; the Asset's metadata stays readable whatever it is.
type Availability string

// The answers of Availability.
const (
	// Available: a copy is present in a reachable Repository.
	Available Availability = ""
	// Offline: every Repository holding a copy is unreachable.
	Offline Availability = "offline"
	// Trashed: every copy is in its Repository's trash.
	Trashed Availability = "trashed"
	// Missing: a copy went missing from its Repository.
	Missing Availability = "missing"
)

// Availability answers GET /api/v1/assets/{id}/availability over every copy the
// catalog knows: offline only when all its Repositories are (legacy:
// assets.Availability, readableAsset).
func (r *Reads) Availability(rd *catalog.Reader, dl wait.Deadline, who trash.Caller, aid id.ID) (Availability, error) {
	sel, err := authorizeSelection(r.cfg.Catalog, rd, dl, who, []id.ID{aid})
	if err != nil {
		return Available, err
	}
	sc := sel.scopes[aid]
	_, activeErr := r.cfg.Catalog.Active(rd, dl, sc, aid)
	if activeErr != nil && !errors.Is(activeErr, assetcompose.ErrNoAsset) {
		return Available, activeErr
	}
	facts, err := r.cfg.Catalog.DeleteFacts(rd, dl, sc, []id.ID{aid})
	if err != nil {
		return Available, fmt.Errorf("list entries of asset %s: %w", aid, err)
	}
	rows, err := r.cfg.Catalog.Repositories(rd, dl)
	if err != nil {
		return Available, err
	}
	reach := map[id.ID]storage.ReachState{}
	for _, row := range rows {
		reach[row.ID] = row.Reachability
	}
	var entries []trash.EntryFacts
	for _, f := range facts {
		entries = append(entries, f.Entries...)
	}
	allOffline := len(entries) > 0
	for _, e := range entries {
		state, ok := reach[e.Repository]
		if !ok {
			return Available, fmt.Errorf("read repository %s: %w", e.Repository, storage.ErrRepositoryNotFound)
		}
		if state == storage.ReachActive {
			allOffline = false
		}
	}
	// An Asset that is not active is trashed or missing by what its entries are
	// (asset.Assess, the one rule that sets the column).
	var states []asset.EntryState
	for _, e := range entries {
		states = append(states, e.State)
	}
	lifecycle := asset.LifecycleActive
	if errors.Is(activeErr, assetcompose.ErrNoAsset) {
		lifecycle, _ = asset.Assess(states)
	}
	switch {
	case allOffline:
		return Offline, nil
	case lifecycle == asset.LifecycleTrashed:
		return Trashed, nil
	case lifecycle == asset.LifecycleMissing:
		return Missing, nil
	}
	return Available, nil
}

// Held answers GET /api/v1/assets/trash-holds: the Assets with at least one held
// trashed file, in one Repository (the zero id for all) and in the scope the
// edge chose for the caller (legacy: HeldTrashAssetIDs).
func (r *Reads) Held(rd *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) ([]id.ID, error) {
	got, err := r.cfg.Catalog.Held(rd, dl, sc, repository)
	if err != nil {
		return nil, fmt.Errorf("list held trashed Assets: %w", err)
	}
	return got, nil
}
