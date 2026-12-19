package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// recompute is the Go form of the three old triggers on repository_entries
// (asset_lifecycle_entry_insert, _update, _delete) and of the media-item half
// of asset_lifecycle_state_changed: after an entry write, in the same
// transaction, each Asset the write touched gets the lifecycle state its
// entries give it, and a media item whose component changed state re-picks
// its primary (DESIGN 4.2, 5.4). The pure decision is asset.Recompute, which
// asks the table of asset-lifecycle. It is called by every function of this
// package that writes an entry and by nothing else.
func recompute(tx db.Tx, assets ...id.ID) error {
	seen := map[string]bool{}
	for _, aid := range assets {
		if aid.IsZero() || seen[aid.String()] {
			continue
		}
		seen[aid.String()] = true
		current, err := assetLifecycle(tx, assetLifecycleParams{AssetID: aid.String()})
		if errors.Is(err, db.ErrNoRows) {
			continue // no Asset row: the trigger's UPDATE matched nothing (L1 to L4 on (none))
		}
		if err != nil {
			return fmt.Errorf("read lifecycle: %w", err)
		}
		states, err := entryStatesOf(tx, aid)
		if err != nil {
			return err
		}
		next, changed, err := asset.Recompute(asset.LifecycleState(current.LifecycleState), states)
		if err != nil {
			return err
		}
		if !changed {
			continue
		}
		if err := writeAssetLifecycle(tx, writeAssetLifecycleParams{AssetID: aid.String(), LifecycleState: string(next)}); err != nil {
			return fmt.Errorf("write lifecycle: %w", err)
		}
		if err := (MediaItems{}).repickAfterLifecycle(tx, aid); err != nil {
			return err
		}
	}
	return nil
}

func entryStatesOf(q db.Query, aid id.ID) ([]asset.EntryState, error) {
	a := aid.String()
	rows, err := assetEntryStates(q, assetEntryStatesParams{AssetID: &a})
	if err != nil {
		return nil, err
	}
	var out []asset.EntryState
	for _, r := range rows {
		out = append(out, asset.EntryState(r.State))
	}
	return out, nil
}
