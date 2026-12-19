package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
)

// Bound is what a bind did: the bind of the Asset store and the stages the
// activation requested for it.
type Bound struct {
	assetstore.Bound
	// Requested is the stages activation made pending, none when the entry is
	// not present or every stage was there for this content.
	Requested []pipeline.Stage
}

// Bind binds an entry to its content and its Asset and activates the Asset:
// asset/store.Bind, which makes the media item, and the stage requests of the
// activation (legacy: assets/activation.go, ApplyAssetActivationTx). It is the
// one caller of asset/store.Bind, so no bind skips activation (followers.tsv,
// amendment 233): an upload, a scan, a cloud import through its staging
// commit, a trash commit's fallback row, a trash adoption and the scan's
// re-hash of an Asset are each a Bind. A trash restore is not: C2 keeps the
// row's Asset and content, so it calls Activate itself (DESIGN 6.3).
//
// An entry that is not present (a trashed insert) activates nothing. An Asset
// whose stages all exist for this content and version requests nothing; one
// with a stage of other content or another version requests all of them again;
// otherwise the missing stages are requested, at the background class.
func Bind(tx db.Tx, b assetstore.Binding) (Bound, error) {
	bound, err := assetstore.Bind(tx, b)
	if err != nil {
		return Bound{}, err
	}
	requested, err := Activate(tx, bound.Entry)
	if err != nil {
		return Bound{}, err
	}
	return Bound{Bound: bound, Requested: requested}, nil
}

// Activate is the stage half of the legacy ApplyAssetActivationTx, with its
// guard (assets/activation.go:27-47): it requests nothing unless the entry
// exists, is present and bound, and its Asset exists and still has the entry's
// content. Otherwise the stages the Asset lacks are requested at the background
// class, or all of them when one is of other content or another version, and
// returned. A row C2 left pending_hash is not present, so it requests nothing;
// the bind of its hash pass activates it.
func Activate(tx db.Tx, entry id.ID) ([]pipeline.Stage, error) {
	e, err := (assetstore.Entries{}).Get(tx, entry)
	if errors.Is(err, assetstore.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load entry: %w", err)
	}
	if e.State != asset.EntryPresent || e.AssetID.IsZero() || e.ContentID.IsZero() {
		return nil, nil
	}
	a, err := (assetstore.Assets{}).ByID(tx, e.AssetID)
	if errors.Is(err, assetstore.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load asset: %w", err)
	}
	if a.ContentID != e.ContentID {
		return nil, nil
	}
	all, err := loadAll(tx, a.ID, tx.Now())
	if err != nil {
		return nil, err
	}
	existing := make(map[pipeline.Stage]pipeline.Existing, len(all))
	for _, f := range all {
		existing[f.Row.Stage] = pipeline.Existing{Fence: f.Row.Fence, Version: f.Row.Version}
	}
	plan := pipeline.PlanActivation(a.Type, a.ContentID, existing)
	if len(plan) == 0 {
		return nil, nil
	}
	if err := RequestStages(tx, Request{Asset: a.ID, Content: a.ContentID, Stages: plan, Version: pipeline.Version, Class: pipeline.Background}); err != nil {
		return nil, err
	}
	return plan, nil
}
