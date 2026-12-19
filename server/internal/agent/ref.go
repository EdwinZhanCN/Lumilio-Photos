package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"lumilio.dev/server/internal/kernel/id"
)

// Refs: immutable ordered snapshots of Asset ids the agent holds by handle
// (legacy: server/internal/agent/ref). A ref belongs to one (user, thread)
// scope and is never visible across users or threads (INV-4).

// maxHintLen bounds the mnemonic suffix of a ref id.
const maxHintLen = 12

// Plan is the versioned expression envelope that produced a ref. A producer
// plan may be replayed only by a handler for the exact schema and tool version;
// a transformed plan is lineage only (it depends on parent refs).
type Plan struct {
	SchemaVersion         int             `json:"schema_version"`
	ToolVersion           string          `json:"tool_version"`
	Op                    string          `json:"op"`
	Payload               json.RawMessage `json:"payload,omitempty"`
	EmbeddingIndexVersion string          `json:"embedding_index_version,omitempty"`
	AuthorizationScope    PlanAuthScope   `json:"authorization_scope"`
	CreationPolicyVersion int             `json:"creation_policy_version"`
	Parents               []string        `json:"parents,omitempty"`
}

// PlanAuthScope is the owner a plan was made for.
type PlanAuthScope struct {
	UserID int64 `json:"user_id"`
}

// Versions of the plan envelope (ref/ref.go:75-79).
const (
	PlanSchemaVersion = 1
	PlanToolVersion   = "agent-tools/v1"
)

// Normalize fills the envelope of a plan that has none (schema version 0) and
// refuses one of another version, owner or policy (ref.Plan.Normalize).
func (p Plan) Normalize(user int64) (Plan, error) {
	if p.SchemaVersion == 0 {
		if len(p.Payload) == 0 {
			p.Payload = json.RawMessage("{}")
		}
		p.SchemaVersion = PlanSchemaVersion
		p.ToolVersion = PlanToolVersion
		p.AuthorizationScope = PlanAuthScope{UserID: user}
		p.CreationPolicyVersion = PolicyVersion
	}
	if p.SchemaVersion != PlanSchemaVersion || p.ToolVersion != PlanToolVersion ||
		p.AuthorizationScope.UserID != user || p.CreationPolicyVersion != PolicyVersion {
		return Plan{}, fmt.Errorf("%w: unsupported or unauthorized plan envelope", ErrInvalid)
	}
	return p, nil
}

// Ref is an ordered snapshot of Asset ids (INV-5). The order is semantic:
// producers write relevance or recency order, transformers rewrite it.
type Ref struct {
	ID         string
	UserID     int64
	ThreadID   string
	Plan       Plan
	AssetIDs   []id.ID
	Truncated  bool
	CreatedAt  time.Time
	LastAccess time.Time
	// Summary is the receipt one-liner; it feeds the ref ledger injected into
	// the agent instruction each turn.
	Summary string
	// Sequence is the per-thread creation order the id carries.
	Sequence int64
}

// Count is the number of Assets in the snapshot.
func (r *Ref) Count() int { return len(r.AssetIDs) }

// Slice is the page [offset, offset+limit) of the snapshot in order; an
// out-of-range page is empty.
func (r *Ref) Slice(offset, limit int) []id.ID {
	if offset < 0 || limit <= 0 || offset >= len(r.AssetIDs) {
		return nil
	}
	end := min(offset+limit, len(r.AssetIDs))
	return r.AssetIDs[offset:end]
}

// RefID is the handle of the seq-th ref of a thread: `r<seq>` or
// `r<seq>_<hint>` with the hint reduced to a mnemonic. Uniqueness comes from the
// sequence alone.
func RefID(seq int64, hint string) string {
	hint = SanitizeHint(hint)
	if hint == "" {
		return fmt.Sprintf("r%d", seq)
	}
	return fmt.Sprintf("r%d_%s", seq, hint)
}

// SanitizeHint reduces a mnemonic to lowercase [a-z0-9_]: every other rune
// becomes a single underscore, none leads or trails, and at most maxHintLen
// runes are kept (ref.sanitizeHint).
func SanitizeHint(hint string) string {
	hint = strings.TrimSpace(strings.ToLower(hint))
	var b strings.Builder
	lastUnderscore := true
	for _, r := range hint {
		if b.Len() >= maxHintLen {
			break
		}
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastUnderscore = false
		default:
			if !lastUnderscore {
				b.WriteRune('_')
				lastUnderscore = true
			}
		}
	}
	return strings.Trim(b.String(), "_")
}

// Budgets for user-content text surfaced to the model (ref/sanitize.go).
const (
	MaxFacetValueLen = 40
	MaxPeekFieldLen  = 80
)

// SanitizeUserText is the one exit of text that comes from user content (OCR,
// place labels, names, filenames) before the model sees it (INV-7): control and
// zero-width runes go, whitespace collapses to one space and none leads or
// trails, and a text longer than maxLen runes (when maxLen > 0) is cut and
// ends with an ellipsis.
func SanitizeUserText(s string, maxLen int) string {
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !lastSpace {
				b.WriteRune(' ')
				lastSpace = true
			}
			continue
		}
		if unicode.IsControl(r) || isZeroWidth(r) {
			continue
		}
		b.WriteRune(r)
		lastSpace = false
	}
	out := strings.TrimRight(b.String(), " ")
	if maxLen > 0 {
		if runes := []rune(out); len(runes) > maxLen {
			out = string(runes[:maxLen]) + "…"
		}
	}
	return out
}

func isZeroWidth(r rune) bool {
	switch r {
	case '\u200b', '\u200c', '\u200d', '\u2060', '\ufeff':
		return true
	}
	return false
}

// Code is a recoverable tool error code (INV-6): a tool embeds an *Error in its
// output so the model reads the code and follows the hint, and never returns it
// as a Go error to the agent loop.
type Code string

// The codes of the old server.
const (
	CodeRefNotFound        Code = "RefNotFound"
	CodeEmptySet           Code = "EmptySet"
	CodeLimitExceeded      Code = "LimitExceeded"
	CodeInvalidArgument    Code = "InvalidArgument"
	CodeFeatureUnavailable Code = "FeatureUnavailable"
	CodeResourceExhausted  Code = "resource_exhausted"
	CodeInternal           Code = "Internal"
	CodeEventRefTooLarge   Code = "event_ref_too_large"
)

// ToolError is the typed, agent-readable error envelope: Message says what
// happened, Hint how to recover.
type ToolError struct {
	Code    Code   `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

func (e *ToolError) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Message) }

// RefNotFound is the answer for a missing, expired and cross-scope ref alike, so
// existence does not leak across scopes (INV-4).
func RefNotFound(ref string) *ToolError {
	return &ToolError{Code: CodeRefNotFound, Message: fmt.Sprintf("ref %q does not exist or has expired", ref),
		Hint: "re-run the query that produced this result to get a fresh ref"}
}

// EmptySet flags an operation that received a ref with no members.
func EmptySet(ref string) *ToolError {
	return &ToolError{Code: CodeEmptySet, Message: fmt.Sprintf("ref %q is an empty set", ref),
		Hint: "broaden the filter or try a different search dimension"}
}

// LimitExceeded flags a mutation whose target set is larger than allowed.
func LimitExceeded(count, limit int) *ToolError {
	return &ToolError{Code: CodeLimitExceeded, Message: fmt.Sprintf("operation targets %d assets, maximum is %d", count, limit),
		Hint: "narrow the set first, e.g. with a stricter filter or top/sample"}
}

// InvalidArgument flags an out-of-range or unsupported parameter value.
func InvalidArgument(message string) *ToolError {
	return &ToolError{Code: CodeInvalidArgument, Message: message}
}

// FeatureUnavailable flags a capability that is not configured or is offline.
func FeatureUnavailable(message string) *ToolError {
	return &ToolError{Code: CodeFeatureUnavailable, Message: message,
		Hint: "this capability is currently unavailable; try a different approach"}
}

// ResourceExhausted flags a budget the agent cannot spend more of.
func ResourceExhausted(message string) *ToolError {
	return &ToolError{Code: CodeResourceExhausted, Message: message,
		Hint: "finish or clear another Agent conversation, then retry"}
}

// InternalError wraps an unexpected backend failure so the agent loop keeps
// running (INV-6); the underlying error is not exposed.
func InternalError(operation string) *ToolError {
	return &ToolError{Code: CodeInternal, Message: fmt.Sprintf("%s failed unexpectedly", operation),
		Hint: "retry once; if it fails again, tell the user and continue without it"}
}

// ToolReceipt is the only shape a ref-producing tool may return to the model
// (INV-1, INV-3): the handle, the cardinality and a one-line summary.
type ToolReceipt struct {
	RefID   string `json:"ref_id"`
	Count   int    `json:"count"`
	Summary string `json:"summary"`
}

// RefVisible is the predicate of GetAgentRef and ListAgentRefs: a ref is
// visible while it has not expired, and for as long as its thread is `active`
// or `awaiting_confirmation` whatever its expiry says (agent.sql:132-141).
func RefVisible(expires, now time.Time, thread ThreadState) bool {
	return expires.After(now) || thread == ThreadActiveIdle || thread == ThreadActiveRunning || thread == ThreadAwaitingConfirmation
}

// RefOf is the state of a stored ref at now for the machine agent-ref: expired
// when it is invisible, hot or cold by whether the process still holds it.
// A ref that is no row is absent.
func RefOf(found bool, expires, now time.Time, thread ThreadState, hot bool) RefState {
	switch {
	case !found:
		return RefAbsent
	case !RefVisible(expires, now, thread):
		return RefExpired
	case hot:
		return RefHot
	}
	return RefCold
}

// DecideRefRead is the event G get: an absent or expired ref is not found.
func DecideRefRead(from RefState) (RefState, error) {
	to, err := take(RefTable, from, RefOnGGet, RefHot)
	if err != nil {
		return from, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return to, nil
}

// DecideRefCreate is the event C create of the row the new ref's id names:
// absent when no row has it (a new row), else that row, which a seeded
// sequence with the same hint names (the upsert, amendment 553). The hot copy
// is agent-svc's.
func DecideRefCreate(from RefState) (RefState, error) {
	return take(RefTable, from, RefOnCCreate, RefHot)
}

// DecideRefPurge is the event P purge-expired for one row of the thread, in the
// transaction of a create before its sequence is read (questions.md E20;
// amendment 518): an expired row is deleted, a visible one is left.
func DecideRefPurge(from RefState) (RefState, error) {
	return take(RefTable, from, RefOnPPurgeExpired, RefAbsent)
}

// DecideRefTrim is the event T trim for one row past the thread's cap: the row
// is deleted.
func DecideRefTrim(from RefState) (RefState, error) {
	return take(RefTable, from, RefOnTTrim, RefAbsent)
}

// DecideRefRelease is the event R release for one row of a thread whose run
// finished completed or failed: the row is kept, visible again for RefTTL
// (hot or cold as it was, an expired one cold).
func DecideRefRelease(from RefState) (RefState, error) {
	return take(RefTable, from, RefOnRRelease, RefCold)
}

// DecideRefDeleteScope is the event D delete-scope for one row of a thread
// whose run finished cancelled: the row is deleted.
func DecideRefDeleteScope(from RefState) (RefState, error) {
	return take(RefTable, from, RefOnDDeleteScope, RefAbsent)
}

// RefExpiry is the instant a released or created ref expires.
func RefExpiry(now time.Time) time.Time { return now.Add(RefTTL) }
