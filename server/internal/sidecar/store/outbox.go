package store

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/sidecar"
)

// Outbox is the only Go writer of asset_sidecar_outbox: machine
// asset-sidecar-outbox. An Asset is queued by the followers of this schema
// (E1, E2: the change of a fact, the change of an entry); the functions here
// are the drain's acknowledgement (E3) and deferral (E4) and a scan's
// restore (E6) and requeue (E7). E8 is the cascade of an Asset's purge.
type Outbox struct{}

// loadOutbox reads the row and the facts its state is derived from.
func loadOutbox(q db.Query, asset id.ID, now time.Time) (sidecar.OutboxFacts, error) {
	f := sidecar.OutboxFacts{Now: now}
	r, err := outboxRow(q, outboxRowParams{AssetID: asset.String()})
	if noRows(err) {
		return f, nil
	}
	if err != nil {
		return f, fmt.Errorf("read sidecar outbox of %s: %w", asset, err)
	}
	row := &sidecar.OutboxRow{Asset: asset, Revision: r.Revision, Applied: r.AppliedRevision, UpdatedAt: instant(r.UpdatedAt), RetryAfter: instant(r.RetryAfter)}
	if r.RestoredRevision != nil {
		row.Restored = *r.RestoredRevision
	}
	f.Row = row
	e, err := outboxEntries(q, outboxEntriesParams{AssetID: asset.String()})
	if err != nil {
		return f, fmt.Errorf("read the entries of %s: %w", asset, err)
	}
	f.NoEntries, f.StaleActive, f.StaleInactive = e.NoEntries != 0, e.StaleActive != 0, e.StaleInactive != 0
	f.EntriesActive, f.EntriesInactive = e.EntriesActive != 0, e.EntriesInactive != 0
	return f, nil
}

// Row reads an Asset's outbox row, nil for an Asset never queued.
func (Outbox) Row(asset id.ID) db.Read[*sidecar.OutboxRow] {
	return func(q db.Query) (*sidecar.OutboxRow, error) {
		f, err := loadOutbox(q, asset, time.Time{})
		return f.Row, err
	}
}

// State is the state of an Asset's row at an instant.
func (Outbox) State(asset id.ID, now time.Time) db.Read[sidecar.OutboxState] {
	return func(q db.Query) (sidecar.OutboxState, error) {
		f, err := loadOutbox(q, asset, now)
		return sidecar.OutboxOf(f), err
	}
}

// Due is one queued Asset the drain can publish now, with its facts read by the
// statement that read the revision, so they are never older than the revision
// the drain acknowledges.
type Due struct {
	Asset     id.ID
	Revision  int64
	UpdatedAt time.Time
	Facts     sidecar.Facts
}

// DuePage is a page of due Assets, in id order.
type DuePage struct {
	Assets []Due
	More   bool
}

// Due lists up to limit Assets the drain publishes at now (legacy:
// ListDueAssetSidecarFacts): applied < revision, past any retry, and an entry in
// an active Repository that is not up to date, or no present or missing file
// entry at all. An Asset whose entries all wait in Repositories that are not
// active is not listed.
func (Outbox) Due(now time.Time, limit int) db.Read[DuePage] {
	return func(q db.Query) (DuePage, error) {
		var page DuePage
		if limit <= 0 {
			return page, nil
		}
		rows, err := dueOutbox(q, dueOutboxParams{Now: micros(now), Limit: int64(limit) + 1})
		if err != nil {
			return DuePage{}, fmt.Errorf("read due sidecar assets: %w", err)
		}
		for _, r := range rows {
			a, err := parseID(r.AssetID)
			if err != nil {
				return DuePage{}, err
			}
			d := Due{Asset: a, Revision: r.Revision, UpdatedAt: instant(r.UpdatedAt)}
			if r.Rating != nil {
				v := int(*r.Rating)
				d.Facts.Rating = &v
			}
			d.Facts.Liked = r.Liked != 0
			d.Facts.Tags = append([]string(nil), r.Tags...)
			page.Assets = append(page.Assets, d)
		}
		if len(page.Assets) > limit {
			page.Assets, page.More = page.Assets[:limit], true
		}
		return page, nil
	}
}

// Ack is event E3 (legacy: AcknowledgeAssetSidecarOutbox): the row's revision
// is published once it is the batch's and every present or missing entry holds
// it at its current path. It reports whether the row changed; a row the table
// refuses (never queued, published, waiting), a newer revision written while
// the drain ran, or an entry the drain could not reach, change nothing.
func (Outbox) Ack(tx db.Tx, asset id.ID, revision int64) (bool, error) {
	f, err := loadOutbox(tx, asset, tx.Now())
	if err != nil {
		return false, err
	}
	from := sidecar.OutboxOf(f)
	ok := f.Row != nil && f.Row.Revision == revision && f.Row.Applied < f.Row.Revision && !f.StaleActive && !f.StaleInactive
	to, err := sidecar.DecideAck(from, ok)
	if err != nil {
		if sidecar.Refused(err) {
			return false, nil
		}
		return false, err
	}
	if to != sidecar.OutboxPublished {
		return false, nil
	}
	return changed("acknowledge sidecar outbox")(ackOutbox(tx, ackOutboxParams{AssetID: asset.String(), Revision: revision}))
}

// Defer is event E4 (legacy: DeferAssetSidecarOutbox): the Asset's Repository was
// busy or failed, so the row waits until retryAfter, whether it was due,
// deferred or waiting (there is no reachability guard). A change written since
// the drain read the Asset is not deferred. It reports whether the row changed.
func (Outbox) Defer(tx db.Tx, asset id.ID, revision int64, retryAfter time.Time) (bool, error) {
	f, err := loadOutbox(tx, asset, tx.Now())
	if err != nil {
		return false, err
	}
	matches := f.Row != nil && f.Row.Revision == revision && f.Row.Applied < f.Row.Revision
	to, err := sidecar.DecideDefer(sidecar.OutboxOf(f), matches)
	if err != nil {
		if sidecar.Refused(err) {
			return false, nil
		}
		return false, err
	}
	if to != sidecar.OutboxDeferred {
		return false, nil
	}
	return changed("defer sidecar outbox")(deferOutbox(tx, deferOutboxParams{AssetID: asset.String(), Revision: revision, RetryAfter: micros(retryAfter)}))
}

// Gate is what a scan needs, inside the transaction that binds an entry to an
// Asset, to decide whether the entry's sidecar may restore the Asset's facts
// (legacy: GetAssetSidecarRestoreGate).
type Gate struct {
	// Found is false for an Asset that does not exist.
	Found bool
	// HasFacts: the catalog holds a rating, a liked flag or a user tag.
	HasFacts bool
	// Queued: the Asset has an outbox row; Revision, UpdatedAt and Restored are
	// its revision, the time its facts last changed and the revision a restore
	// left (0 for none).
	Queued    bool
	Revision  int64
	UpdatedAt time.Time
	Restored  int64
}

// RestoreGate reads the Asset's gate.
func (Outbox) RestoreGate(asset id.ID) db.Read[Gate] {
	return func(q db.Query) (Gate, error) {
		r, err := restoreGate(q, restoreGateParams{AssetID: asset.String()})
		if noRows(err) {
			return Gate{}, nil
		}
		if err != nil {
			return Gate{}, fmt.Errorf("read sidecar restore gate of %s: %w", asset, err)
		}
		g := Gate{Found: true, HasFacts: r.HasFacts != 0}
		if r.Revision != nil {
			g.Queued, g.Revision, g.UpdatedAt = true, *r.Revision, instant(r.UpdatedAt)
		}
		if r.RestoredRevision != nil {
			g.Restored = *r.RestoredRevision
		}
		return g, nil
	}
}

// MarkRestored is event E6 (legacy: MarkAssetSidecarRestored): it ends a restore.
// The facts update queued the Asset with updated_at = now, so the restored
// sidecar's time is carried in and the drain rewrites the same bytes, and the
// revision the restore left is recorded. A row that is published (the facts did
// not change) is re-queued, its revision moved on (an accepted open item,
// QUESTIONS E46), and derived again: due, or waiting when every present or
// missing file entry of the Asset sits in a Repository that is not active
// (amendment 493). It reports whether the row changed.
func (Outbox) MarkRestored(tx db.Tx, asset id.ID, updatedAt time.Time) (bool, error) {
	f, err := loadOutbox(tx, asset, tx.Now())
	if err != nil {
		return false, err
	}
	from := sidecar.OutboxOf(f)
	if _, err := sidecar.DecideRestored(f); err != nil {
		return false, err
	}
	if f.Row == nil {
		return false, nil
	}
	if from == sidecar.OutboxPublished {
		return changed("mark sidecar restored")(requeueRestored(tx, requeueRestoredParams{AssetID: asset.String(), UpdatedAt: micros(updatedAt)}))
	}
	return changed("mark sidecar restored")(markRestored(tx, markRestoredParams{AssetID: asset.String(), UpdatedAt: micros(updatedAt)}))
}

// Requeue is event E7 (legacy: RequeueAssetSidecar): the catalog's facts win
// over an entry's sidecar, so the next drain overwrites that sidecar. The facts
// did not change, so updated_at stays, and a restore's mark follows the
// revision. The row is derived again after the bump: due, or waiting when
// every entry behind the new revision sits in a Repository that is not active
// (amendment 442). It reports whether a row was queued; an Asset never queued
// has none to bump.
func (Outbox) Requeue(tx db.Tx, asset id.ID) (bool, error) {
	f, err := loadOutbox(tx, asset, tx.Now())
	if err != nil {
		return false, err
	}
	if _, err := sidecar.DecideRequeue(f); err != nil {
		if sidecar.Refused(err) {
			return false, nil
		}
		return false, err
	}
	return changed("requeue sidecar")(requeue(tx, requeueParams{AssetID: asset.String()}))
}
