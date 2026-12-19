// Package problem is the closed registry of refusals and their Problem types
// (DESIGN 9.4, amendment 401).
//
// A model returns Refusal values; nothing below the http role knows a status
// code. Each Code names one registry row. A row is typed (one of the 43
// Problem types of the contract: type URI, status, the extension members its
// subtype declares, a recovery entry) or untyped (an answer the old server
// gave with problem.About(status, cause): about:blank, a recorded status, no
// member, no recovery entry, never found by type URI). Retry-After is a
// property of the row. Encoding is httpapi.WriteProblem's job, from the row
// and from nothing else.
package problem

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
)

const (
	// MediaType is the content type of an error body.
	MediaType = "application/problem+json"
	// Namespace is the prefix of every typed row's type URI.
	Namespace = "https://lumilio.org/problems/"
	// AboutBlank is the type of an untyped row.
	AboutBlank = "about:blank"

	instancePrefix = "urn:lumilio:problem:"
)

// Code names one registry row. A typed row's code is its type URI without
// the namespace; an untyped row's code is internal and never on the wire.
type Code string

// RecoveryActor is who can act on a Problem.
type RecoveryActor string

// RecoveryPhase is when the entry is available.
type RecoveryPhase string

// RecoveryKind is the shape of the entry.
type RecoveryKind string

const (
	ActorUser        RecoveryActor = "user"
	ActorAdmin       RecoveryActor = "admin"
	ActorOperator    RecoveryActor = "operator"
	ActorDesktopHost RecoveryActor = "desktop_host"

	PhaseAny     RecoveryPhase = "any"
	PhaseSetup   RecoveryPhase = "setup"
	PhaseRunning RecoveryPhase = "running"

	// RecoveryRetry: the same request may be repeated, possibly after
	// Retry-After or a fresh review.
	RecoveryRetry RecoveryKind = "retry"
	// RecoverySignIn: a session is needed; the entry is the sign-in route.
	RecoverySignIn RecoveryKind = "sign_in"
	// RecoveryRoute: the entry is a Web route the actor follows.
	RecoveryRoute RecoveryKind = "route"
	// RecoveryHostAction: a Desktop host action started from the Storage page.
	RecoveryHostAction RecoveryKind = "host_action"
	// RecoveryOperator: only the operator of the installation can act.
	RecoveryOperator RecoveryKind = "operator"
	// RecoveryNone: there is nothing to follow; the facts are the answer.
	RecoveryNone RecoveryKind = "none"
)

// Web routes and host action kinds an entry may name (the old registry's).
const (
	RouteLogin           = "/login"
	RouteBootstrap       = "/bootstrap"
	RouteStorage         = "/storage"
	RouteRepositoryTrash = "/storage/:repositoryId/trash"
	RouteMissingFiles    = "/storage/:repositoryId/missing"
	RouteSettings        = "/settings"

	HostActionLocateRepository      = "locate_repository"
	HostActionLocateStorageLocation = "locate_storage_location"
)

// RecoveryEntry is the executable recovery of one typed row: who acts, in
// which phase, and through which entry.
type RecoveryEntry struct {
	Actor RecoveryActor
	Phase RecoveryPhase
	Kind  RecoveryKind
	// Route is the Web route pattern for RecoveryRoute and RecoverySignIn.
	Route string
	// HostAction is the Desktop host action kind for RecoveryHostAction.
	HostAction string
}

// Validate reports an incomplete or self-contradicting entry.
func (e RecoveryEntry) Validate() error {
	switch e.Actor {
	case ActorUser, ActorAdmin, ActorOperator, ActorDesktopHost:
	default:
		return fmt.Errorf("unknown recovery actor %q", e.Actor)
	}
	switch e.Phase {
	case PhaseAny, PhaseSetup, PhaseRunning:
	default:
		return fmt.Errorf("unknown recovery phase %q", e.Phase)
	}
	switch e.Kind {
	case RecoveryRoute, RecoverySignIn:
		if e.Route == "" {
			return fmt.Errorf("%s entry needs a route", e.Kind)
		}
		if e.HostAction != "" {
			return fmt.Errorf("%s entry names no host action", e.Kind)
		}
	case RecoveryHostAction:
		if e.HostAction == "" || e.Route == "" {
			return fmt.Errorf("host_action entry needs a host action kind and the route it starts from")
		}
	case RecoveryRetry, RecoveryOperator, RecoveryNone:
		if e.Route != "" || e.HostAction != "" {
			return fmt.Errorf("%s entry names no route or host action", e.Kind)
		}
	default:
		return fmt.Errorf("unknown recovery kind %q", e.Kind)
	}
	return nil
}

// Member documents one extension member a typed row declares.
type Member struct {
	Name        string
	Schema      string
	Description string
	// Required: the contract requires the member in the body.
	Required bool
}

// RetryKind says where a row's Retry-After comes from.
type RetryKind uint8

const (
	// RetryNone: the row sets no Retry-After.
	RetryNone RetryKind = iota
	// RetryFixed: a fixed number of seconds.
	RetryFixed
	// RetryMember: the seconds are the row's member RetryAfter.Member.
	RetryMember
)

// RetryAfter is the Retry-After property of a row.
type RetryAfter struct {
	Kind    RetryKind
	Seconds int    // RetryFixed
	Member  string // RetryMember
}

// Row is one row of the registry.
type Row struct {
	Code       Code
	Typed      bool
	Type       string // the type URI of a typed row; AboutBlank of an untyped one
	Status     int
	Title      string
	Definition string
	Recovery   string // the human sentence of the catalog page; typed rows only
	Entry      RecoveryEntry
	Members    []Member
	RetryAfter RetryAfter
}

// Registry is a set of rows, validated by Register.
type Registry struct {
	rows   []Row
	byCode map[Code]int
	byType map[string]int
}

// Register builds a registry. It panics on a typed row without a valid
// recovery entry (so the server does not start, INV-78), and on anything
// else that makes a row ambiguous: a duplicate code or type URI, a typed row
// whose type is not Namespace plus its code, a status outside 400 to 599, a
// typed row without a title, definition or recovery sentence, an untyped row
// with a type other than about:blank, with a member, a recovery entry or a
// Retry-After taken from a member, or a Retry-After that is not well formed.
func Register(rows ...Row) *Registry {
	r := &Registry{byCode: map[Code]int{}, byType: map[string]int{}}
	for _, row := range rows {
		bad := func(format string, a ...any) {
			panic(fmt.Sprintf("problem: row %q: %s", row.Code, fmt.Sprintf(format, a...)))
		}
		if row.Code == "" {
			bad("no code")
		}
		if _, dup := r.byCode[row.Code]; dup {
			bad("duplicate code")
		}
		if row.Status < 400 || row.Status > 599 {
			bad("status %d is outside 400 to 599", row.Status)
		}
		if row.Typed {
			if row.Type != Namespace+string(row.Code) {
				bad("type %q is not the namespace plus the code", row.Type)
			}
			if _, dup := r.byType[row.Type]; dup {
				bad("duplicate type")
			}
			if row.Title == "" || row.Definition == "" || row.Recovery == "" {
				bad("a typed row has a title, a definition and a recovery sentence")
			}
			if err := row.Entry.Validate(); err != nil {
				bad("recovery entry: %v", err)
			}
		} else {
			if row.Type != AboutBlank {
				bad("an untyped row has type %q", AboutBlank)
			}
			if len(row.Members) > 0 || row.Entry != (RecoveryEntry{}) || row.Recovery != "" {
				bad("an untyped row has no member and no recovery entry")
			}
			if row.RetryAfter.Kind == RetryMember {
				bad("an untyped row has no member to take Retry-After from")
			}
		}
		seen := map[string]bool{}
		for _, m := range row.Members {
			if m.Name == "" || seen[m.Name] {
				bad("member %q is empty or declared twice", m.Name)
			}
			seen[m.Name] = true
		}
		switch ra := row.RetryAfter; ra.Kind {
		case RetryNone:
			if ra.Seconds != 0 || ra.Member != "" {
				bad("Retry-After none carries a value")
			}
		case RetryFixed:
			if ra.Seconds < 1 || ra.Member != "" {
				bad("Retry-After fixed needs seconds of at least 1")
			}
		case RetryMember:
			if !seen[ra.Member] || ra.Seconds != 0 {
				bad("Retry-After member %q is not a member of the row", ra.Member)
			}
		default:
			bad("unknown Retry-After kind %d", ra.Kind)
		}
		row.Members = append([]Member(nil), row.Members...)
		r.byCode[row.Code] = len(r.rows)
		if row.Typed {
			r.byType[row.Type] = len(r.rows)
		}
		r.rows = append(r.rows, row)
	}
	return r
}

// Lookup finds the row of a code.
func (r *Registry) Lookup(c Code) (Row, bool) {
	i, ok := r.byCode[c]
	if !ok {
		return Row{}, false
	}
	return r.rows[i], true
}

// LookupType finds a typed row by its type URI. An untyped row is never found.
func (r *Registry) LookupType(uri string) (Row, bool) {
	i, ok := r.byType[uri]
	if !ok {
		return Row{}, false
	}
	return r.rows[i], true
}

// Rows are all rows in code order.
func (r *Registry) Rows() []Row {
	out := append([]Row(nil), r.rows...)
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// TypedRows are the typed rows in type-URI order.
func (r *Registry) TypedRows() []Row {
	var out []Row
	for _, row := range r.Rows() {
		if row.Typed {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

// The registry of the server.
var registry = Register(allRows()...)

// Lookup finds the row of a code in the server's registry.
func Lookup(c Code) (Row, bool) { return registry.Lookup(c) }

// LookupType finds a typed row of the server's registry by type URI.
func LookupType(uri string) (Row, bool) { return registry.LookupType(uri) }

// Rows are all rows of the server's registry in code order.
func Rows() []Row { return registry.Rows() }

// TypedRows are the typed rows of the server's registry in type-URI order.
func TypedRows() []Row { return registry.TypedRows() }

// NamePair is one pair of repository-relative paths a destination volume
// reads as one name (storage/name-collision).
type NamePair struct {
	First  string
	Second string
}

// Refusal is what a model returns. Code names the row; Cause is private and
// goes to the request log, never to the wire; the other fields are the
// extension members of the subtypes that declare them, and are set only for
// the code that declares them (Check).
type Refusal struct {
	Code  Code
	Cause error

	RetryAfterSeconds int64      // auth/rate-limited: retry_after_seconds
	ConflictType      *string    // repository/conflict: conflict_type
	RepositoryID      string     // repository/conflict: repository_id
	Actions           []string   // repository/conflict: actions
	Risks             []string   // storage/confirmation-required: risks
	AssessmentToken   *string    // storage/confirmation-required: assessment_token
	Action            *string    // storage/action-unavailable: action
	Blockers          []string   // storage/action-unavailable: blockers
	Alternatives      []string   // storage/action-unavailable: alternatives
	CollisionCount    int        // storage/name-collision: collision_count
	Collisions        []NamePair // storage/name-collision: collisions
}

// Str is a present string member, empty or not.
func Str(s string) *string { return &s }

// Refuse is a Refusal of code with a private cause.
func Refuse(code Code, cause error) Refusal { return Refusal{Code: code, Cause: cause} }

// RateLimited is the rate-limit refusal; seconds below 1 become 1.
func RateLimited(cause error, seconds int64) Refusal {
	if seconds < 1 {
		seconds = 1
	}
	return Refusal{Code: AuthRateLimited, Cause: cause, RetryAfterSeconds: seconds}
}

// Error is the code and the cause, for logs; it is never a response body.
func (r Refusal) Error() string {
	if r.Cause != nil {
		return "refused " + string(r.Code) + ": " + r.Cause.Error()
	}
	return "refused " + string(r.Code)
}

// Unwrap is the private cause.
func (r Refusal) Unwrap() error { return r.Cause }

// present lists the members that are set, by contract name. A slice or string
// pointer is set when non-nil, even if empty.
func (r Refusal) present() map[string]bool {
	m := map[string]bool{}
	set := func(name string, ok bool) {
		if ok {
			m[name] = true
		}
	}
	set("retry_after_seconds", r.RetryAfterSeconds != 0)
	set("conflict_type", r.ConflictType != nil)
	set("repository_id", r.RepositoryID != "")
	set("actions", r.Actions != nil)
	set("risks", r.Risks != nil)
	set("assessment_token", r.AssessmentToken != nil)
	set("action", r.Action != nil)
	set("blockers", r.Blockers != nil)
	set("alternatives", r.Alternatives != nil)
	set("collision_count", r.CollisionCount != 0)
	set("collisions", r.Collisions != nil)
	return m
}

// Check reports a refusal the registry cannot answer exactly: an unknown
// code, a member its row does not declare, a required member that is missing,
// or a retry_after_seconds below 1.
func (r Refusal) Check() error {
	row, ok := Lookup(r.Code)
	if !ok {
		return fmt.Errorf("problem: refusal of unregistered code %q", r.Code)
	}
	declared := map[string]Member{}
	for _, m := range row.Members {
		declared[m.Name] = m
	}
	have := r.present()
	var problems []string
	for name := range have {
		if _, ok := declared[name]; !ok {
			problems = append(problems, fmt.Sprintf("member %q is not declared by %s", name, r.Code))
		}
	}
	for name, m := range declared {
		if m.Required && !have[name] {
			problems = append(problems, fmt.Sprintf("member %q of %s is required", name, r.Code))
		}
	}
	if r.RetryAfterSeconds < 0 {
		problems = append(problems, "retry_after_seconds is below 1")
	}
	if r.CollisionCount < 0 {
		problems = append(problems, "collision_count is below 1")
	}
	if len(problems) == 0 {
		return nil
	}
	sort.Strings(problems)
	return fmt.Errorf("problem: %s", strings.Join(problems, "; "))
}

// RetryAfter is the Retry-After header value in seconds of the refusal, from
// its row: the fixed seconds, or the member that carries it. ok is false when
// the row sets none or the member is not set.
func (r Refusal) RetryAfter() (seconds int64, ok bool) {
	row, found := Lookup(r.Code)
	if !found {
		return 0, false
	}
	switch row.RetryAfter.Kind {
	case RetryFixed:
		return int64(row.RetryAfter.Seconds), true
	case RetryMember:
		if r.RetryAfterSeconds >= 1 {
			return r.RetryAfterSeconds, true
		}
	case RetryNone:
	}
	return 0, false
}

// Instance is the opaque occurrence URI of one failure, made from a fresh
// identifier ("urn:lumilio:problem:" and 32 lower-case hex digits). It
// contains no caller or domain identifier.
func Instance(from id.ID) string { return instancePrefix + from.Hex() }

// StableInstance derives the occurrence URI of a persisted operation from its
// identity, so the same operation keeps its support reference across
// restarts. The identity is not embedded in the URI. An untyped code is
// hashed under its own code.
func StableInstance(code Code, operationIdentity string) string {
	subject := string(code)
	if row, ok := Lookup(code); ok && row.Typed {
		subject = row.Type
	}
	digest := sha256.Sum256([]byte("lumilio.problem.instance.v1\x00" + subject + "\x00" + operationIdentity))
	return instancePrefix + hex.EncodeToString(digest[:16])
}
