package trash

import (
	"errors"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
)

// EntryFacts is a file entry of a selected Asset as a Delete or a Restore
// reads it.
type EntryFacts struct {
	Entry      id.ID
	Repository id.ID
	Asset      id.ID
	Content    id.ID
	TrashID    id.ID
	Path       string
	Size       int64
	MtimeNS    int64
	State      asset.EntryState
	// Stat is the tuple the entry recorded, the one the disk is compared with.
	Stat asset.Stat
}

// AssetFacts is a selected Asset and its file entries, in the order the store
// reads them (by repository, then path).
type AssetFacts struct {
	Asset   id.ID
	Entries []EntryFacts
}

// DeleteFacts is everything DecideDelete reads: the selection in the order of
// UniqueIDs, each Asset with its entries, the time of the request and the
// source of the trash ids the moves get.
type DeleteFacts struct {
	Assets    []AssetFacts
	DeletedAt time.Time
	NewID     func() id.ID
}

// DeletePlan is a whole Delete decided: the moves it makes, the Assets they
// belong to, the Repositories they touch and the keys the request must claim.
// An empty plan is a request that changes nothing (every Asset is already in
// the trash).
type DeletePlan struct {
	AssetIDs     []id.ID
	Moves        []TrashMove
	Repositories []id.ID
	DeletedAt    time.Time
	// Keys are the entry and trash-record keys of the moves, claimed before
	// the first sidecar is written.
	Keys []string
}

// Empty reports a plan with nothing to move.
func (p DeletePlan) Empty() bool { return len(p.Moves) == 0 }

// Payload is the journal payload of the plan; the moves carry their content
// identity once the request has read it.
func (p DeletePlan) Payload() TrashPayload {
	return TrashPayload{AssetIDs: p.AssetIDs, DeletedAt: p.DeletedAt, Moves: p.Moves}
}

// DecideDelete decides a Delete as a whole or refuses it with one Rejection
// (INV-26: all or nothing). Every present file of every selected Asset is a
// move with a new trash id; a file whose hash is not yet bound is a changed
// file; an Asset with no present file and no trashed one has nothing to move;
// an Asset that is trashed already changes nothing (legacy:
// Service.Delete before the journal).
func DecideDelete(f DeleteFacts) (DeletePlan, error) {
	plan := DeletePlan{DeletedAt: f.DeletedAt}
	if f.NewID == nil {
		return DeletePlan{}, errors.New("trash: DecideDelete needs a source of trash ids")
	}
	var repositories []id.ID
	for _, a := range f.Assets {
		present, trashed := 0, 0
		for _, e := range a.Entries {
			switch e.State {
			case asset.EntryPendingHash:
				return DeletePlan{}, &Rejection{Reason: ReasonFileChanged, Asset: a.Asset, Repository: e.Repository, Path: e.Path,
					Cause: errors.New("the file changed since the last scan")}
			case asset.EntryPresent:
				present++
				m := TrashMove{
					EntryID: e.Entry, RepositoryID: e.Repository, AssetID: a.Asset, ContentID: e.Content,
					Path: e.Path, Size: e.Size, MtimeNS: e.MtimeNS, TrashID: f.NewID(),
				}
				plan.Moves = append(plan.Moves, m)
				repositories = append(repositories, e.Repository)
				plan.Keys = append(plan.Keys, EntryKey(m.EntryID), TrashKey(m.TrashID))
			case asset.EntryTrashed:
				trashed++
			case asset.EntryNone, asset.EntryMissing, asset.EntryUnsupported, asset.EntryGone:
			}
		}
		switch {
		case present > 0:
			plan.AssetIDs = append(plan.AssetIDs, a.Asset)
		case trashed == 0:
			return DeletePlan{}, &Rejection{Reason: ReasonAssetMissing, Asset: a.Asset,
				Cause: errors.New("the Asset has no file to move into the trash")}
		}
	}
	plan.Repositories = UniqueIDs(repositories)
	return plan, nil
}

// Observed is a file the disk was asked about: whether it is a regular file
// and the tuple it has.
type Observed struct {
	Regular bool
	Stat    asset.Stat
}

// SameTuple reports whether a file still has the tuple its entry recorded,
// under the rule the walk uses to skip unchanged files: size and mtime, and
// ctime and file id when the entry recorded them (legacy: scan.SameTuple).
func SameTuple(recorded, observed asset.Stat) bool {
	return recorded.Size == observed.Size && recorded.MtimeNS == observed.MtimeNS &&
		(recorded.CtimeNS == nil || (observed.CtimeNS != nil && *recorded.CtimeNS == *observed.CtimeNS)) &&
		(recorded.FileID == nil || (observed.FileID != nil && *recorded.FileID == *observed.FileID))
}

// DecideStat is the preflight of one move: the file must be a regular file
// with the tuple its entry recorded, or the whole request is a changed file.
func DecideStat(m TrashMove, recorded asset.Stat, o Observed, err error) error {
	if err == nil && (!o.Regular || !SameTuple(recorded, o.Stat)) {
		err = errors.New("the file's size or modification time differs from the last scan")
	}
	if err != nil {
		return &Rejection{Reason: ReasonFileChanged, Asset: m.AssetID, Repository: m.RepositoryID, Path: m.Path, Cause: err}
	}
	return nil
}
