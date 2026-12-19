// Package compose is the upload service unit's transactions and reads over
// the stores of several units: the known-content bind with the copy of user
// facts and the sidecar restore (DESIGN 6.3, amendments 449, 450), and the
// precheck of client fingerprints against the catalog's contents.
package compose

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	albumstore "lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/sidecar"
	sidecarstore "lumilio.dev/server/internal/sidecar/store"
	uploadstore "lumilio.dev/server/internal/upload/store"
	"lumilio.dev/server/internal/work/states"
)

// Bound is what BindKnown did: the bind, and the outcome of the sidecar restore
// that followed the copy (sidecar.RestoreNone, the zero value, when facts was nil).
type Bound struct {
	scanstore.KnownBound
	Restore sidecar.Restore
}

// BindKnown is the known-content bind, in one transaction and in this order:
// scanstore.BindKnownContent; then, when CopyFrom is set, the copy of user
// metadata, of album memberships and of user tags from CopyFrom to the Asset;
// then, when facts is not nil, the sidecar facts restore, last. facts is the
// sidecar of the path proven for this content, read by the caller before the
// transaction (legacy: storage/scan/known.go:68, readSidecarAt); nil when there
// is none. An error of any step fails the transaction. Its two callers are the
// materialize of an upload and of a cloud import (DESIGN 6.3).
func BindKnown(scope owner.Scope, k scanstore.KnownContent, facts *sidecar.Record) db.Write[Bound] {
	return func(tx db.Tx) (Bound, error) {
		known, err := scanstore.BindKnownContent(tx, scope, k)
		if err != nil {
			return Bound{}, err
		}
		out := Bound{KnownBound: known}
		if !known.CopyFrom.IsZero() {
			if err := (assetstore.Assets{}).CopyUserMetadata(tx, known.CopyFrom, known.Asset); err != nil {
				return Bound{}, fmt.Errorf("copy user metadata: %w", err)
			}
			if err := albumstore.CopyMemberships(tx, known.CopyFrom, known.Asset); err != nil {
				return Bound{}, fmt.Errorf("copy album memberships: %w", err)
			}
			if err := (assetstore.Tags{}).CopyUser(tx, known.CopyFrom, known.Asset); err != nil {
				return Bound{}, fmt.Errorf("copy user tags: %w", err)
			}
		}
		if facts != nil {
			restore, err := sidecarstore.RestoreFacts(tx, known.Asset, *facts)
			if err != nil {
				return Bound{}, fmt.Errorf("restore sidecar facts: %w", err)
			}
			out.Restore = restore
		}
		return out, nil
	}
}

// QuickFingerprintVersion is the one version of the quick fingerprint a
// precheck matches (legacy: media/hash QuickFingerprintVersion).
const QuickFingerprintVersion = "blake3-size-first-last-1m-v1"

// File is a client-computed fingerprint of one candidate file: the full BLAKE3
// hash, or for a large file the quick fingerprint of the version named.
type File struct {
	Hash               string
	Size               int64
	IsQuick            bool
	FingerprintVersion *string
}

// Match is an existing Asset whose content may match a candidate.
type Match struct {
	AssetID  string
	Filename string
}

type fingerprint struct {
	hash string
	size int64
}

func (f File) currentQuick() bool {
	return f.FingerprintVersion != nil && *f.FingerprintVersion == QuickFingerprintVersion
}

// Precheck reports, for each candidate file in order, an existing Asset of the
// Repository, in the scope sc, whose content may match it, or nil. A match is
// only a hint: the server verifies the full file after transport. A quick
// fingerprint of an unknown version never matches (legacy: Service.Precheck).
// The old query read every owner's Assets; this one reads only those of sc
// (DESIGN 6.3, INV-07, amendment 571, B-571a): the user of an owner.Of scope,
// every owner for owner.Everyone() and owner.System(), and for the invalid
// scope no statement runs and no file matches.
func Precheck(sc owner.Scope, repository id.ID, files []File) db.Read[[]*Match] {
	return func(q db.Query) ([]*Match, error) {
		param, valid := ownerParam(sc)
		if !valid {
			return make([]*Match, len(files)), nil
		}
		var full, quick []string
		for _, f := range files {
			if f.IsQuick {
				if f.currentQuick() {
					quick = append(quick, f.Hash)
				}
				continue
			}
			full = append(full, f.Hash)
		}
		// sqlc:unsupported json_each the hash list is a json_each table, whose parameter sqlc v1.30.0 drops
		existing, err := matches(q, `SELECT DISTINCT asset.asset_id, asset.original_filename, content.full_hash, content.file_size
			FROM assets asset
			JOIN content_objects content ON content.content_id = asset.content_id
			JOIN active_asset_occurrences occurrence ON occurrence.asset_id = asset.asset_id
			WHERE occurrence.repository_id = ?1
			  AND content.full_hash IN (SELECT value FROM json_each(?2))
			  AND (?3 IS NULL OR asset.owner_id = ?3)
			ORDER BY asset.asset_id`, repository, full, param, false)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each the hash list is a json_each table, whose parameter sqlc v1.30.0 drops
		candidates, err := matches(q, `SELECT DISTINCT asset.asset_id, asset.original_filename, occurrence.quick_fingerprint, occurrence.file_size
			FROM assets asset
			JOIN active_asset_occurrences occurrence ON occurrence.asset_id = asset.asset_id
			WHERE occurrence.repository_id = ?1
			  AND occurrence.quick_fingerprint IN (SELECT value FROM json_each(?2))
			  AND (?3 IS NULL OR asset.owner_id = ?3)
			ORDER BY asset.asset_id`, repository, quick, param, true)
		if err != nil {
			return nil, err
		}
		out := make([]*Match, len(files))
		for i, f := range files {
			key := fingerprint{hash: f.Hash, size: f.Size}
			var (
				m  Match
				ok bool
			)
			switch {
			case f.IsQuick && !f.currentQuick():
				continue
			case f.IsQuick:
				m, ok = candidates[key]
			default:
				m, ok = existing[key]
			}
			if ok {
				out[i] = &m
			}
		}
		return out, nil
	}
}

// ownerParam is the owner predicate's parameter of a scope, bound as
// browse/store binds it: the user of an owner.Of scope, nil (every owner) for
// owner.Everyone() and owner.System(); valid is false for the invalid scope,
// which reads nothing.
func ownerParam(sc owner.Scope) (param *int64, valid bool) {
	if u, one := sc.User(); one {
		v := int64(u)
		return &v, true
	}
	if sc.IsEveryone() || sc.IsSystem() {
		return nil, true
	}
	return nil, false
}

// matches runs one precheck statement, its owner predicate bound to ownerID; the
// first row of a fingerprint wins among the exact matches (legacy: `if _, seen
// := existing[key]; seen`), the last among the quick ones (legacy: the quick
// map was overwritten).
func matches(q db.Query, sql string, repository id.ID, hashes []string, ownerID *int64, lastWins bool) (map[fingerprint]Match, error) {
	out := map[fingerprint]Match{}
	if len(hashes) == 0 {
		return out, nil
	}
	encoded, err := json.Marshal(hashes)
	if err != nil {
		return nil, err
	}
	rows := q.Rows(sql, repository.String(), string(encoded), ownerID)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			asset, name string
			hash        *string
			size        int64
		)
		if err := rows.Scan(&asset, &name, &hash, &size); err != nil {
			return nil, err
		}
		if hash == nil {
			continue
		}
		key := fingerprint{hash: strings.ToLower(*hash), size: size}
		if _, seen := out[key]; seen && !lastWins {
			continue
		}
		out[key] = Match{AssetID: asset, Filename: name}
	}
	return out, rows.Err()
}

// RecordedEntry is an entry of the Repository that records a content hash.
type RecordedEntry struct {
	Entry, Asset id.ID
}

// Recorded is the one View before every quarantine verdict but unsupported_media
// (amendment 101): an entry recorded in the Repository for the content hash,
// present or trashed, at any path, means the commit's bytes were imported. nil
// when there is none. A present entry is preferred.
func Recorded(repository id.ID, fullHash string) db.Read[*RecordedEntry] {
	return func(q db.Query) (*RecordedEntry, error) {
		row, err := recorded(q, recordedParams{RepositoryID: repository.String(), FullHash: strings.ToLower(fullHash)})
		if errors.Is(err, db.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		out := &RecordedEntry{}
		if out.Entry, err = id.Parse(row.EntryID); err != nil {
			return nil, err
		}
		if out.Asset, err = id.Parse(row.AssetID); err != nil {
			return nil, err
		}
		return out, nil
	}
}

// KindIngest is the delivery kind of an accepted upload (DESIGN 7.2).
const KindIngest = "ingest_asset"

// IngestKey is the arguments of an ingest delivery: the receipt that fences it
// and the staging commit it materializes (legacy: jobs.IngestAssetArgs).
func IngestKey(receipt, commit id.ID) string { return receipt.String() + "/" + commit.String() }

// PendingIngest is the deriver's read: one delivery for each of the first limit
// pending ingest receipts, oldest first, at the interactive class (legacy:
// ingest/queue/scheduler.go derive). A restart writes no receipt: the pending
// ones are derived again (operation-receipt E16).
func PendingIngest(limit int64) db.Read[states.Plan] {
	return func(q db.Query) (states.Plan, error) {
		pending, err := receiptstore.PendingIngest(q, limit)
		if err != nil {
			return states.Plan{}, err
		}
		var plan states.Plan
		for _, r := range pending {
			rid, rerr := id.Parse(r.ID)
			cid, cerr := id.Parse(r.Subject)
			if rerr != nil || cerr != nil {
				continue // a row that names no commit has nothing to materialize
			}
			plan.Due = append(plan.Due, states.Insert{Kind: KindIngest, Key: IngestKey(rid, cid), Priority: states.Interactive})
		}
		return plan, nil
	}
}

// PendingPaths are the staging paths of a Repository's commits that still need
// their file: the files the staging sweep keeps (upload/store.PendingStagingPaths).
func PendingPaths(repository id.ID) db.Read[[]string] {
	return func(q db.Query) ([]string, error) { return uploadstore.PendingStagingPaths(q, repository) }
}
