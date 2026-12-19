package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/problem"
)

var instanceRe = regexp.MustCompile(`^urn:lumilio:problem:[0-9a-f]{32}$`)

func write(t *testing.T, ref problem.Refusal) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	WriteProblem(rec, httptest.NewRequest(http.MethodGet, "/x", nil), ref)
	return rec
}

// Every untyped row encodes as about:blank with its status and nothing else.
func TestUntypedRowsEncodeAboutBlank(t *testing.T) {
	n := 0
	for _, row := range problem.Rows() {
		if row.Typed {
			continue
		}
		n++
		rec := write(t, problem.Refuse(row.Code, errors.New("private")))
		p := problemOf(t, rec)
		if rec.Code != row.Status || p["type"] != "about:blank" || p["status"] != float64(row.Status) || len(p) != 3 {
			t.Errorf("%s: %d %v", row.Code, rec.Code, p)
		}
		if !instanceRe.MatchString(p["instance"].(string)) {
			t.Errorf("%s: instance %v", row.Code, p["instance"])
		}
		if strings.Contains(rec.Body.String(), "private") {
			t.Errorf("%s: the cause reached the wire", row.Code)
		}
		secs, has := row.RetryAfter, rec.Header().Get("Retry-After")
		if (secs.Kind == problem.RetryFixed) != (has != "") {
			t.Errorf("%s: Retry-After %q for row %+v", row.Code, has, secs)
		}
	}
	if n < 16 {
		t.Fatalf("only %d untyped rows", n)
	}
}

// refusalFor builds a refusal of a typed row with every member the row declares.
func refusalFor(row problem.Row) problem.Refusal {
	r := problem.Refusal{Code: row.Code}
	for _, m := range row.Members {
		switch m.Name {
		case "retry_after_seconds":
			r.RetryAfterSeconds = 30
		case "conflict_type":
			r.ConflictType = problem.Str("repository_identity")
		case "repository_id":
			r.RepositoryID = "r1"
		case "actions":
			r.Actions = []string{"relocate"}
		case "risks":
			r.Risks = []string{"removable_storage"}
		case "assessment_token":
			r.AssessmentToken = problem.Str("v1.abc")
		case "action":
			r.Action = problem.Str("rename")
		case "blockers":
			r.Blockers = []string{"primary_protected"}
		case "alternatives":
			r.Alternatives = []string{"copy"}
		case "collision_count":
			r.CollisionCount = 2
		case "collisions":
			r.Collisions = []problem.NamePair{{First: "a", Second: "A"}}
		}
	}
	return r
}

// The typed rows' bodies are exactly the contract's Problem schemas: type
// const, status const, the declared members, the required ones present
// (DESIGN 9.4, amendment 401).
func TestTypedBodiesMatchTheContractSchemas(t *testing.T) {
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Const any `json:"const"`
				} `json:"properties"`
				Required             []string `json:"required"`
				AdditionalProperties *bool    `json:"additionalProperties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(contractJSON, &doc); err != nil {
		t.Fatal(err)
	}
	byType := map[string]string{}
	for name, s := range doc.Components.Schemas {
		if typ, ok := s.Properties["type"]; ok && strings.HasSuffix(name, "Problem") {
			if c, ok := typ.Const.(string); ok && c != "about:blank" {
				byType[c] = name
			}
		}
	}
	typed := 0
	for _, row := range problem.TypedRows() {
		typed++
		schemaName, ok := byType[row.Type]
		if !ok {
			t.Errorf("%s: no schema in the contract", row.Type)
			continue
		}
		sch := doc.Components.Schemas[schemaName]
		rec := write(t, refusalFor(row))
		p := problemOf(t, rec)
		if rec.Code != row.Status || sch.Properties["status"].Const != float64(row.Status) {
			t.Errorf("%s: status %d, schema %v", row.Code, rec.Code, sch.Properties["status"].Const)
		}
		for k := range p {
			if _, declared := sch.Properties[k]; !declared {
				t.Errorf("%s: member %q is not in the schema", row.Code, k)
			}
		}
		for _, k := range sch.Required {
			if _, present := p[k]; !present {
				t.Errorf("%s: required member %q is missing from %v", row.Code, k, p)
			}
		}
	}
	if typed != 43 {
		t.Fatalf("%d typed rows", typed)
	}
}

func TestRetryAfterComesFromTheRow(t *testing.T) {
	cases := []struct {
		ref  problem.Refusal
		want string
	}{
		{problem.Refuse(problem.RepositoryBusy, nil), "5"},
		{problem.Refuse(problem.CatalogBusy, nil), "5"},
		{problem.RateLimited(nil, 42), "42"},
		{problem.RateLimited(nil, 0), "1"},
		{problem.Refuse(problem.AboutConflict, nil), ""},
		{problem.Refuse(problem.BootstrapAppNotInitialized, nil), ""},
	}
	for _, c := range cases {
		rec := write(t, c.ref)
		if got := rec.Header().Get("Retry-After"); got != c.want {
			t.Errorf("%s: Retry-After %q, want %q", c.ref.Code, got, c.want)
		}
	}
	p := problemOf(t, write(t, problem.RateLimited(nil, 42)))
	if p["retry_after_seconds"] != float64(42) {
		t.Fatalf("%v", p)
	}
}

func TestOptionalMembersAndEmptyLists(t *testing.T) {
	p := problemOf(t, write(t, problem.Refusal{Code: problem.RepositoryConflict, ConflictType: problem.Str("x"), Actions: []string{}}))
	if _, has := p["actions"]; has {
		t.Fatalf("an empty optional list is left out: %v", p)
	}
	p = problemOf(t, write(t, problem.Refusal{Code: problem.StorageConfirmationRequired, Risks: []string{}, AssessmentToken: problem.Str("t")}))
	if v, has := p["risks"]; !has || len(v.([]any)) != 0 {
		t.Fatalf("a required empty list is []: %v", p)
	}
	p = problemOf(t, write(t, problem.Refusal{Code: problem.StorageNameCollision, CollisionCount: 1, Collisions: []problem.NamePair{}}))
	if v, has := p["collisions"]; !has || len(v.([]any)) != 0 {
		t.Fatalf("%v", p)
	}
}

// A refusal the registry cannot answer exactly is the 500 row, with the
// inconsistency in the log and not on the wire.
func TestInconsistentRefusalIsInternalError(t *testing.T) {
	for _, ref := range []problem.Refusal{
		{Code: "no/such"},
		{Code: problem.AboutNotFound, RepositoryID: "x"},
		{Code: problem.StorageNameCollision},
	} {
		rec := write(t, ref)
		p := problemOf(t, rec)
		if rec.Code != 500 || p["type"] != "about:blank" || len(p) != 3 {
			t.Errorf("%v: %d %v", ref.Code, rec.Code, p)
		}
	}
}

func TestInstancesAreFreshAndFromTheSource(t *testing.T) {
	a := problemOf(t, write(t, problem.Refuse(problem.AboutNotFound, nil)))["instance"]
	b := problemOf(t, write(t, problem.Refuse(problem.AboutNotFound, nil)))["instance"]
	if a == b {
		t.Fatalf("two answers share an instance %v", a)
	}
	cfg := baseConfig(newWorld())
	h := mustBind(t, cfg)
	p1 := problemOf(t, do(h, "GET", "/api/nowhere", nil, ""))
	p2 := problemOf(t, do(h, "GET", "/api/nowhere", nil, ""))
	if p1["instance"] != "urn:lumilio:problem:00000000000040008000000000000001" || p2["instance"] != "urn:lumilio:problem:00000000000040008000000000000002" {
		t.Fatalf("%v %v", p1["instance"], p2["instance"])
	}
}

func TestMembersAreInTheOldOrder(t *testing.T) {
	rec := write(t, problem.Refusal{Code: problem.StorageActionUnavailable, Action: problem.Str("rename"), Blockers: []string{"b"}, Alternatives: []string{"a"}})
	body := rec.Body.String()
	keys := []string{`"type"`, `"status"`, `"instance"`, `"action"`, `"blockers"`, `"alternatives"`}
	idx := make([]int, len(keys))
	for i, k := range keys {
		idx[i] = strings.Index(body, k)
	}
	if !sort.IntsAreSorted(idx) || idx[0] < 0 {
		t.Fatalf("%s", body)
	}
}
