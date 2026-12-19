package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
)

// problemBody is the wire form of a Problem: type, status and instance, then
// the members of its row in the old registry's order. A member is written
// when the refusal sets it (a slice that is optional on the wire is left out
// when empty, as the old omitempty).
type problemBody struct {
	Type              string              `json:"type"`
	Status            int                 `json:"status"`
	Instance          string              `json:"instance"`
	RetryAfterSeconds *int64              `json:"retry_after_seconds,omitempty"`
	ConflictType      *string             `json:"conflict_type,omitempty"`
	RepositoryID      string              `json:"repository_id,omitempty"`
	Actions           []string            `json:"actions,omitempty"`
	Risks             *[]string           `json:"risks,omitempty"`
	AssessmentToken   *string             `json:"assessment_token,omitempty"`
	Action            *string             `json:"action,omitempty"`
	Blockers          *[]string           `json:"blockers,omitempty"`
	Alternatives      []string            `json:"alternatives,omitempty"`
	CollisionCount    *int                `json:"collision_count,omitempty"`
	Collisions        *[]collisionPairOut `json:"collisions,omitempty"`
}

type collisionPairOut struct {
	First  string `json:"first"`
	Second string `json:"second"`
}

func bodyOf(row problem.Row, ref problem.Refusal, instance string) problemBody {
	b := problemBody{Type: row.Type, Status: row.Status, Instance: instance}
	if !row.Typed {
		return b // about:blank carries no member
	}
	if ref.RetryAfterSeconds != 0 {
		b.RetryAfterSeconds = &ref.RetryAfterSeconds
	}
	b.ConflictType = ref.ConflictType
	b.RepositoryID = ref.RepositoryID
	b.Actions = ref.Actions
	if ref.Risks != nil {
		v := append([]string{}, ref.Risks...)
		b.Risks = &v
	}
	b.AssessmentToken = ref.AssessmentToken
	b.Action = ref.Action
	if ref.Blockers != nil {
		v := append([]string{}, ref.Blockers...)
		b.Blockers = &v
	}
	b.Alternatives = ref.Alternatives
	if ref.CollisionCount != 0 {
		b.CollisionCount = &ref.CollisionCount
	}
	if ref.Collisions != nil {
		v := make([]collisionPairOut, 0, len(ref.Collisions))
		for _, p := range ref.Collisions {
			v = append(v, collisionPairOut{First: p.First, Second: p.Second})
		}
		b.Collisions = &v
	}
	return b
}

// WriteProblem answers a request with a refusal: application/problem+json
// with type, status, instance and the members of its row, and Retry-After
// from the row and from nothing else. The cause goes to the request log, never
// to the wire. It and Error are the only encoders of an error body (DESIGN
// 9.4).
//
// A refusal the registry cannot answer exactly (an unknown code, an
// undeclared or missing member) is answered as about/internal-server-error
// with the inconsistency as the cause.
func WriteProblem(w http.ResponseWriter, r *http.Request, ref problem.Refusal) {
	p := prepare(stateOf(r.Context()), ref)
	h := w.Header()
	if secs, ok := p.ref.RetryAfter(); ok {
		h.Set("Retry-After", strconv.FormatInt(secs, 10))
	}
	h.Set("Content-Type", problem.MediaType)
	w.WriteHeader(p.row.Status)
	_, _ = w.Write(p.body)
}

// prepared is a refusal ready for the wire: its row, the refusal as
// answered, the instance minted for it and the encoded body. Preparing it
// records it for the request log.
type prepared struct {
	row      problem.Row
	ref      problem.Refusal
	instance string
	body     []byte
}

func prepare(st *reqState, ref problem.Refusal) prepared {
	if err := ref.Check(); err != nil {
		ref = problem.Refuse(problem.AboutInternalServerError, errors.Join(err, ref.Cause))
	}
	row, ok := problem.Lookup(ref.Code)
	if !ok { // Check has found it; kept so the encoder never indexes a missing row
		row, _ = problem.Lookup(problem.AboutInternalServerError)
		ref = problem.Refuse(problem.AboutInternalServerError, ref.Cause)
	}
	ids := id.Random()
	if st != nil && st.ids != nil {
		ids = st.ids
	}
	instance := problem.Instance(ids.New())
	body, err := json.Marshal(bodyOf(row, ref, instance))
	if err != nil {
		row, _ = problem.Lookup(problem.AboutInternalServerError)
		ref = problem.Refuse(problem.AboutInternalServerError, err)
		body, _ = json.Marshal(bodyOf(row, ref, instance))
	}
	if st != nil {
		st.problem = &problemRecord{code: row.Code, typ: row.Type, instance: instance, cause: ref.Cause}
	}
	return prepared{row: row, ref: ref, instance: instance, body: body}
}

// BadRequest is the refusal of a request that fails decoding or validation
// (body, path, query or header): about/bad-request, the old 422 included.
func BadRequest(cause error) error { return problem.Refuse(problem.AboutBadRequest, cause) }
