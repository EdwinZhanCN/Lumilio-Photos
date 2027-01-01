package storage

import (
	"encoding/json"
	"strings"
)

// OperationRow is a journal row of a storage command as the store reads it.
type OperationRow struct {
	OperationID    string
	RequestID      string
	Kind           string
	PayloadHash    string
	Payload        json.RawMessage
	Actor          string
	ActorUserID    *int64
	HostInstanceID string
	TargetType     string
	TargetID       string
	Phase          string
	Status         string
	Result         json.RawMessage
	State          json.RawMessage
	UndoStep       string
	Error          string
}

// JournalAudit is the audit event the settling of a journal row writes: the
// operation's kind is the action, its payload's paths the old and new path,
// and the confirmation is read from the kind and payload as the old
// recordJournalAudit did. A recovered row's source is `recovery`.
func JournalAudit(op OperationRow, result, failureStage string, outcome any) AuditInput {
	var payload map[string]any
	_ = json.Unmarshal(op.Payload, &payload)
	details := map[string]any{"journal_phase": auditPhase(op)}
	if outcome != nil {
		details["outcome"] = outcome
	}
	name, _ := payload["name"].(string)
	path, _ := payload["path"].(string)
	oldPath, _ := payload["old_path"].(string)
	newPath, _ := payload["new_path"].(string)
	if newPath == "" {
		newPath = path
	}
	confirmation := "none"
	switch op.Kind {
	case KindRegisterRepositoryCopy:
		confirmation = "independent_identity"
	case KindSwitchDefaultStorage, KindReconnectRepository:
		if v, _ := payload["confirmation_type"].(string); strings.TrimSpace(v) != "" {
			confirmation = v
		}
	default:
		if confirmed, _ := payload["risk_confirmation"].(bool); confirmed {
			confirmation = "storage_risk"
		} else if acked, _ := payload["acknowledged_risks"].([]any); len(acked) > 0 {
			confirmation = "storage_risk"
		}
	}
	source := auditSourceForActor(op.Actor)
	if result == AuditResultRecovered {
		source = "recovery"
	}
	return AuditInput{
		Actor: op.Actor, ActorUserID: op.ActorUserID, HostInstanceID: op.HostInstanceID, RequestID: op.RequestID,
		OperationID: op.OperationID, Action: op.Kind, TargetType: op.TargetType, TargetID: op.TargetID, TargetName: name,
		Source: source, ConfirmationType: confirmation, OldPath: oldPath, NewPath: newPath,
		Result: result, FailureStage: failureStage, Details: details,
	}
}

// auditPhase is the phase an audit event names. The old detach, reconnect and
// Location reconnect (amendment 479)
// never wrote their journal phase after the begin (the reconnect only when a
// volume rekey followed, which this server does not run), so the audit of a
// settled one says `prepared`; the phases of this server's journal are the
// names of the steps it resumes from, which the old audit did not show
// (legacy: lifecycle_operation.go recordJournalAudit reads the row as the
// command left it; repo_reconnect.go:407 is the one write).
func auditPhase(op OperationRow) string {
	switch op.Kind {
	case KindDetachRepository, KindReconnectRepository, KindReconnectStorage:
		return PhasePrepared
	}
	return op.Phase
}
