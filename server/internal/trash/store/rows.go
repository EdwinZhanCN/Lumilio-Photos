package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/trash"
)

var (
	// ErrNotFound is a journal row that does not exist.
	ErrNotFound = errors.New("trash store: not found")
	// ErrScope is a call whose scope sees nothing: the invalid scope.
	ErrScope = errors.New("trash store: the scope sees no row")
)

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

func micros(t time.Time) db.Time { return db.TimeOf(t) }

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("trash store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

type scanner interface{ Scan(dest ...any) error }

// idOf is a nullable identifier column that the statement keeps non-null (a
// NULL is reported as a bad identifier, as a Scan into a string reported it).
func idOf(s *string) (id.ID, error) {
	if s == nil {
		return id.ID{}, errors.New("trash store: bad identifier NULL")
	}
	return parseID(*s)
}

// idsFrom is the identifiers of a generated listing of one identifier column,
// in its order (nil for none, as idsOf); err is the listing's own.
func idsFrom[R any](rows []R, err error, col func(R) *string) ([]id.ID, error) {
	if err != nil {
		return nil, err
	}
	var out []id.ID
	for _, r := range rows {
		v, err := idOf(col(r))
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// idText is an identifier as the text a nullable identifier column holds.
func idText(i id.ID) *string {
	s := i.String()
	return &s
}

// visible is the owner predicate of a scope over assets.owner_id: user is the
// one user an Of scope names and 0 for Everyone and System, which see every
// row (the SQL reads `(?n = 0 OR assets.owner_id = ?n)`); the invalid scope is
// ErrScope.
func visible(scope owner.Scope) (int64, error) {
	if !scope.Valid() {
		return 0, ErrScope
	}
	if u, ok := scope.User(); ok {
		return int64(u), nil
	}
	return 0, nil
}

// operationOf is a journal row as SelectOperation (and the other reads of
// trash_operations, whose rows are the same columns) returns it.
func operationOf(row selectOperationRow) trash.OperationRow {
	r := trash.OperationRow{
		OperationID: row.OperationID, RequestID: row.RequestID, Kind: row.Kind, PayloadHash: row.PayloadHash,
		Payload: []byte(row.Payload), Actor: row.Actor, ActorUserID: row.ActorUserID, TargetID: row.TargetID,
		Phase: row.Phase, Status: row.Status, Result: []byte(row.Result),
		CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
	}
	if row.Error != nil {
		r.Error = *row.Error
	}
	if row.CompletedAt.Valid {
		r.CompletedAt = row.CompletedAt.Time
	}
	// A CHECK of the table keeps every stored pair one of a machine's states;
	// reading the state here would be a second source of truth, so a row that
	// is in none is reported when its state is asked.
	return r
}

// auditInput is the audit row of a lifecycle action of an actor.
func auditInput(actor string, a Actor, action, targetType, target, confirmation string, details map[string]any) storage.AuditInput {
	return storage.AuditInput{
		Actor: actor, ActorUserID: a.UserID, RequestID: a.RequestID, Action: action, TargetType: targetType, TargetID: target,
		ConfirmationType: confirmation, Result: storage.AuditResultSucceeded, Details: details,
	}
}

// assetState is the entry state a column holds; a CHECK of the table keeps it
// one of the stored ones.
func assetState(s string) asset.EntryState { return asset.EntryState(s) }
