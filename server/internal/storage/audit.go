package storage

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Closed sets of the audit columns (the CHECK constraints of the table).
var (
	auditTargets = map[string]bool{"repository": true, "storage_location": true, "runtime_config": true, "asset": true}
	auditSources = map[string]bool{"web": true, "desktop_host": true, "server": true, "recovery": true, "test": true}
	auditResults = map[string]AuditEvent{
		"succeeded": AuditOnU1InsertSucceeded,
		"failed":    AuditOnU2InsertFailed,
		"rejected":  AuditOnU3InsertRejected,
		"recovered": AuditOnU4InsertRecovered,
	}
)

// Audit results.
const (
	AuditResultSucceeded = "succeeded"
	AuditResultFailed    = "failed"
	AuditResultRejected  = "rejected"
	AuditResultRecovered = "recovered"
)

// AuditInput is the complete decision context of one lifecycle outcome. Paths
// are kept in the local catalog; the support bundle redacts on export.
type AuditInput struct {
	Actor          string
	ActorUserID    *int64
	HostInstanceID string
	RequestID      string
	OperationID    string
	Action         string
	TargetType     string
	TargetID       string
	// TargetName is the target's name as the caller knows it. The store writes
	// the name of the target's row and this only when the row is gone (a
	// removal), so a caller sets it for a target it removes.
	TargetName       string
	Source           string
	ConfirmationType string
	OldPath          string
	NewPath          string
	Result           string
	FailureStage     string
	Details          map[string]any
}

// AuditRecord is one stored audit row.
type AuditRecord struct {
	EventID    string
	OccurredAt time.Time
	AuditInput
	// ActorName is the name of the signed-in actor as it is now; "" for the
	// server's own work and for a user who is gone.
	ActorName string
	// DetailsJSON is Details as stored.
	DetailsJSON json.RawMessage
}

// NormalizeAudit fills the defaults the old record applied (actor `server`,
// target `runtime_config`, source from the actor, confirmation `none`, result
// `succeeded`, details `{}`) and then decides the insert against the machine:
// the event it raises (U1 to U4) or ErrAuditInvalid for a value outside the
// closed sets (U5), in which case nothing is written.
func NormalizeAudit(in AuditInput) (AuditInput, AuditEvent, error) {
	in.Actor = strings.TrimSpace(in.Actor)
	if in.Actor == "" {
		in.Actor = "server"
	}
	in.Action = strings.TrimSpace(in.Action)
	in.TargetType = strings.TrimSpace(in.TargetType)
	if in.TargetType == "" {
		in.TargetType = "runtime_config"
	}
	in.Source = strings.TrimSpace(in.Source)
	if in.Source == "" {
		in.Source = auditSourceForActor(in.Actor)
	}
	in.ConfirmationType = strings.TrimSpace(in.ConfirmationType)
	if in.ConfirmationType == "" {
		in.ConfirmationType = "none"
	}
	in.Result = strings.TrimSpace(in.Result)
	if in.Result == "" {
		in.Result = AuditResultSucceeded
	}
	if in.Details == nil {
		in.Details = map[string]any{}
	}
	ev, resultOK := auditResults[in.Result]
	switch {
	case !resultOK:
		return in, AuditOnU5InsertInvalid, fmt.Errorf("%w: result %q", ErrAuditInvalid, in.Result)
	case !auditTargets[in.TargetType]:
		return in, AuditOnU5InsertInvalid, fmt.Errorf("%w: target type %q", ErrAuditInvalid, in.TargetType)
	case !auditSources[in.Source]:
		return in, AuditOnU5InsertInvalid, fmt.Errorf("%w: source %q", ErrAuditInvalid, in.Source)
	case len(in.Actor) > 200:
		return in, AuditOnU5InsertInvalid, fmt.Errorf("%w: actor is longer than 200 bytes", ErrAuditInvalid)
	case in.Action == "" || len(in.Action) > 100:
		return in, AuditOnU5InsertInvalid, fmt.Errorf("%w: action must be 1 to 100 bytes", ErrAuditInvalid)
	}
	return in, ev, nil
}

// AuditStateOf is the row state an insert event leads to.
func AuditStateOf(result string) (AuditState, bool) {
	ev, ok := auditResults[result]
	if !ok {
		return "", false
	}
	outs, _ := AuditTable.Step(AuditNone, ev)
	return outs[0].State, true
}

func auditSourceForActor(actor string) string {
	switch {
	case strings.HasPrefix(actor, "web:"):
		return "web"
	case strings.HasPrefix(actor, "desktop_host"):
		return "desktop_host"
	case strings.Contains(actor, "recovery"):
		return "recovery"
	case strings.HasPrefix(actor, "test"):
		return "test"
	}
	return "server"
}
