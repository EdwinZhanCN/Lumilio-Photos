package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/storage"
)

// Audit is the only writer of lifecycle_audit_events: machine
// lifecycle-audit-event. The table is append only; no function updates or
// deletes a row, and a deleted user nulls `actor_user_id` by its reference.
type Audit struct{}

// RecordAudit inserts one audit row inside the caller's transaction, for
// lifecycle work owned by another unit (the trash commits, the recovery
// receipts). A value outside the closed sets is refused with ErrAuditInvalid
// and writes nothing (U5).
func RecordAudit(tx db.Tx, in storage.AuditInput) (storage.AuditRecord, error) {
	in, ev, err := storage.NormalizeAudit(in)
	if err != nil {
		return storage.AuditRecord{}, err
	}
	if err := storage.Take(storage.AuditTable, storage.AuditNone, ev, mustAuditState(in.Result)); err != nil {
		return storage.AuditRecord{}, err
	}
	details, err := json.Marshal(in.Details)
	if err != nil {
		return storage.AuditRecord{}, fmt.Errorf("encode lifecycle audit details: %w", err)
	}
	if in.TargetName, err = targetName(tx, in); err != nil {
		return storage.AuditRecord{}, err
	}
	eid := tx.NewID()
	at := now(tx)
	err = insertAuditEvent(tx, insertAuditEventParams{
		EventID: eid.String(), OccurredAt: at, Actor: in.Actor, ActorUserID: in.ActorUserID, HostInstanceID: in.HostInstanceID,
		RequestID: in.RequestID, OperationID: optional(in.OperationID), Action: in.Action, TargetType: in.TargetType,
		TargetID: optional(in.TargetID), TargetName: in.TargetName, Source: in.Source, ConfirmationType: in.ConfirmationType, OldPath: optional(in.OldPath),
		NewPath: optional(in.NewPath), Result: in.Result, FailureStage: optional(in.FailureStage), Details: string(details),
	})
	if err != nil {
		return storage.AuditRecord{}, fmt.Errorf("persist lifecycle audit event: %w", err)
	}
	return storage.AuditRecord{EventID: eid.String(), OccurredAt: at.Time, AuditInput: in, DetailsJSON: details}, nil
}

// targetName is the name of the event's target: its row's, or the caller's
// when the row is gone or the target has no name of its own.
func targetName(tx db.Tx, in storage.AuditInput) (string, error) {
	var name string
	var err error
	switch in.TargetType {
	case "repository":
		var r auditRepositoryNameRow
		r, err = auditRepositoryName(tx, auditRepositoryNameParams{RepoID: in.TargetID})
		name = r.Name
	case "storage_location":
		var r auditLocationNameRow
		r, err = auditLocationName(tx, auditLocationNameParams{StorageLocationID: in.TargetID})
		name = r.Name
	default:
		return in.TargetName, nil
	}
	if errors.Is(err, db.ErrNoRows) {
		return in.TargetName, nil
	}
	if err != nil {
		return "", fmt.Errorf("name the lifecycle audit target: %w", err)
	}
	return name, nil
}

func mustAuditState(result string) storage.AuditState {
	s, _ := storage.AuditStateOf(result)
	return s
}

func optional(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// Record inserts one audit row.
func (Audit) Record(in storage.AuditInput) db.Write[storage.AuditRecord] {
	return func(tx db.Tx) (storage.AuditRecord, error) { return RecordAudit(tx, in) }
}

// Filter selects audit rows.
type Filter struct {
	TargetType string
	TargetID   string
	Limit      int64
	Offset     int64
}

// ErrFilter is a target type without its id or the reverse.
var ErrFilter = errors.New("target_type and target_id must be provided together")

// List reads audit rows newest first, a page of at most 200 (100 when unset).
func (Audit) List(f Filter) db.Read[[]storage.AuditRecord] {
	return func(q db.Query) ([]storage.AuditRecord, error) {
		limit := f.Limit
		if limit <= 0 || limit > 200 {
			limit = 100
		}
		offset := max(f.Offset, 0)
		var rows []auditPageRow
		tt, tid := strings.TrimSpace(f.TargetType), strings.TrimSpace(f.TargetID)
		switch {
		case tt != "" || tid != "":
			if tt == "" || tid == "" {
				return nil, ErrFilter
			}
			of, err := auditOfTarget(q, auditOfTargetParams{TargetType: tt, TargetID: &tid, Limit: limit, Offset: offset})
			if err != nil {
				return nil, err
			}
			for _, r := range of {
				rows = append(rows, auditPageRow(r))
			}
		default:
			var err error
			if rows, err = auditPage(q, auditPageParams{Limit: limit, Offset: offset}); err != nil {
				return nil, err
			}
		}
		var out []storage.AuditRecord
		for _, row := range rows {
			r := storage.AuditRecord{EventID: row.EventID, OccurredAt: row.OccurredAt.Time, DetailsJSON: json.RawMessage(row.Details)}
			r.Actor, r.ActorUserID, r.HostInstanceID, r.RequestID, r.Action = row.Actor, row.ActorUserID, row.HostInstanceID, row.RequestID, row.Action
			r.ActorName, r.TargetName = row.ActorName, row.TargetName
			r.TargetType, r.Source, r.ConfirmationType, r.Result = row.TargetType, row.Source, row.ConfirmationType, row.Result
			r.OperationID, r.TargetID, r.OldPath, r.NewPath, r.FailureStage = deref(row.OperationID), deref(row.TargetID), deref(row.OldPath), deref(row.NewPath), deref(row.FailureStage)
			out = append(out, r)
		}
		return out, nil
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
