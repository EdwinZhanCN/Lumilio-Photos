// Package store is the SQL of the processing monitor: the facts it reads from
// the tables of the units built before it (asset stages, receipts, scans,
// events, places, text search), the item lists of each stage, and the one
// write, the whole-stage retry, composed from the stores that own the rows it
// re-requests (DESIGN 3.2, 6.3; legacy: server/internal/work/processing). The
// unit owns no table, so it has no schema.
package store

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/processing"
)

// Monitor holds the reads and the write of the unit.
type Monitor struct{}

func timePtr(t db.Time) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// byAssetStage maps a catalog stage name to its card.
func byAssetStage() map[string]processing.StageID {
	out := map[string]processing.StageID{}
	for _, spec := range processing.Stages {
		if spec.AssetStage != "" {
			out[string(spec.AssetStage)] = spec.ID
		}
	}
	return out
}

// Facts reads every count of the stage cards and the overview in one
// snapshot. The done counts are not read: they are recomputed at most once a
// minute (processing.DoneRefreshInterval) by Done, and the caller sets them.
func (Monitor) Facts(now time.Time) db.Read[processing.Facts] {
	return func(q db.Query) (processing.Facts, error) {
		f := processing.Facts{Now: now.UTC(), Stages: make(map[processing.StageID]processing.StageFacts, len(processing.Stages))}
		stages := byAssetStage()

		counts, err := assetStageCounts(q, assetStageCountsParams{Now: db.TimeOf(now)})
		if err != nil {
			return f, fmt.Errorf("read asset stage counts: %w", err)
		}
		for _, r := range counts {
			if id, ok := stages[r.Stage]; ok {
				f.Stages[id] = processing.StageFacts{Pending: r.Pending, Failed: r.Failed, Retrying: r.Retrying, Oldest: timePtr(r.Oldest)}
			}
		}

		sources, err := assetStageSources(q)
		if err != nil {
			return f, fmt.Errorf("read asset stage sources: %w", err)
		}
		for _, r := range sources {
			id, ok := stages[r.Stage]
			if !ok {
				continue
			}
			c := f.Stages[id]
			if c.Sources == nil {
				c.Sources = map[string]int64{}
			}
			c.Sources[r.Kind] = r.Assets
			f.Stages[id] = c
		}

		for _, s := range singles(q, now) {
			c, err := s.read()
			if err != nil {
				return f, fmt.Errorf("read %s counts: %w", s.id, err)
			}
			f.Stages[s.id] = c
		}

		m, err := mediaOverview(q)
		if err != nil {
			return f, fmt.Errorf("read media overview: %w", err)
		}
		f.Media = processing.MediaFacts{Total: m.Total, InProgress: m.InProgress, Failed: m.Failed}
		return f, nil
	}
}

// AwaitingNode is how many Assets have nothing left to do but an enrichment
// that waits for a Lumi node: one person's, or everyone's for the zero user.
func (Monitor) AwaitingNode(hold pipeline.Hold, user owner.UserID) db.Read[int64] {
	return func(q db.Query) (int64, error) {
		r, err := awaitingNode(q, awaitingNodeParams{HoldPhotos: hold.Photos, HoldVideos: hold.Videos, OwnerID: int64(user)})
		if err != nil {
			return 0, fmt.Errorf("read the assets that wait for a node: %w", err)
		}
		return r.Total, nil
	}
}

// single is the count read of a stage that keeps one table of its own:
// pending, failed and when the oldest pending row last moved.
type single struct {
	id   processing.StageID
	read func() (processing.StageFacts, error)
}

// counted is the facts of one count row of a single stage.
func counted(pending, failed int64, oldest db.Time) processing.StageFacts {
	return processing.StageFacts{Pending: pending, Failed: failed, Oldest: timePtr(oldest)}
}

// singles are the count reads of the stages with a table of their own, in the
// order the old reader ran them. A failed import counts only inside
// processing.ImportFailureWindow before now.
func singles(q db.Query, now time.Time) []single {
	return []single{
		{processing.StageImport, func() (processing.StageFacts, error) {
			r, err := importCounts(q, importCountsParams{Cutoff: db.TimeOf(now.Add(-processing.ImportFailureWindow))})
			return counted(r.Pending, r.Failed, r.Oldest), err
		}},
		{processing.StageScan, func() (processing.StageFacts, error) {
			r, err := scanCounts(q)
			return counted(r.Pending, r.Failed, r.Oldest), err
		}},
		{processing.StageEvents, func() (processing.StageFacts, error) {
			r, err := eventCounts(q)
			return counted(r.Pending, r.Failed, r.Oldest), err
		}},
		{processing.StagePlaces, func() (processing.StageFacts, error) {
			r, err := placeCounts(q)
			return counted(r.Pending, r.Failed, r.Oldest), err
		}},
		{processing.StageTextSearch, func() (processing.StageFacts, error) {
			r, err := textSearchCounts(q)
			return counted(r.Pending, r.Failed, r.Oldest), err
		}},
		{processing.StageBackup, func() (processing.StageFacts, error) {
			r, err := backupCounts(q)
			return counted(r.Pending, r.Failed, r.Oldest), err
		}},
	}
}

// Of counts one owner's Assets that are in progress and that failed, and
// nothing of anyone else's. Total is not read.
func (Monitor) Of(user owner.UserID) db.Read[processing.MediaFacts] {
	return func(q db.Query) (processing.MediaFacts, error) {
		r, err := ownerOverview(q, ownerOverviewParams{OwnerID: int64(user)})
		if err != nil {
			return processing.MediaFacts{}, fmt.Errorf("read an owner's media overview: %w", err)
		}
		return processing.MediaFacts{InProgress: r.InProgress, Failed: r.Failed}, nil
	}
}

// Done counts, for each per-file stage, the rows applied at their desired
// generation (legacy: summary.go doneCounts). It needs a full pass over the
// pipeline table, so the caller reads it at most once a minute.
func (Monitor) Done() db.Read[map[pipeline.Stage]int64] {
	return func(q db.Query) (map[pipeline.Stage]int64, error) {
		rows, err := doneCounts(q)
		if err != nil {
			return nil, fmt.Errorf("read asset stage done counts: %w", err)
		}
		done := make(map[pipeline.Stage]int64, len(rows))
		for _, r := range rows {
			done[pipeline.Stage(r.Stage)] = r.Done
		}
		return done, nil
	}
}
