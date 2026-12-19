package http

import (
	"encoding/json"
	"errors"
	"fmt"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/scan/ops"
)

// fake is both values of the operations; what it answers is set by a test.
type fake struct {
	scan   scan.Scan
	scans  []scan.Scan
	queued ops.Queued
	err    error

	calls  []string
	reader *catalog.Reader
	// writeRead is the ReadScope of the Call a write operation was handed.
	writeRead     *httpapi.ReadScope
	gotRepository string
	gotOperation  string
	gotUser       owner.UserID
	gotLimit      int64
	gotOffset     int64
}

func (f *fake) took(rq ops.Request) {
	if c, ok := rq.(*httpapi.Call); ok {
		read := c.Read
		f.writeRead = &read
	}
}

func (f *fake) Get(r *catalog.Reader, _ wait.Deadline, repository, operation string) (scan.Scan, error) {
	f.calls, f.reader, f.gotRepository, f.gotOperation = append(f.calls, "get"), r, repository, operation
	return f.scan, f.err
}

func (f *fake) Latest(r *catalog.Reader, _ wait.Deadline, repository string) (scan.Scan, error) {
	f.calls, f.reader, f.gotRepository = append(f.calls, "latest"), r, repository
	return f.scan, f.err
}

func (f *fake) List(r *catalog.Reader, _ wait.Deadline, repository string, limit, offset int64) ([]scan.Scan, error) {
	f.calls, f.reader, f.gotRepository, f.gotLimit, f.gotOffset = append(f.calls, "list"), r, repository, limit, offset
	return f.scans, f.err
}

func (f *fake) Queue(rq ops.Request, repository string, user owner.UserID) (ops.Queued, error) {
	f.took(rq)
	f.calls, f.gotRepository, f.gotUser = append(f.calls, "queue"), repository, user
	return f.queued, f.err
}

func (f *fake) Cancel(rq ops.Request, repository, operation string) (scan.Scan, error) {
	f.took(rq)
	f.calls, f.gotRepository, f.gotOperation = append(f.calls, "cancel"), repository, operation
	return f.scan, f.err
}

const admin, bob = owner.UserID(1), owner.UserID(2)

// requestReader stands for the reader a Read operation's scope carries.
var requestReader = &catalog.Reader{}

func newHandler(t *testing.T, f *fake) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "bob": {User: bob}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, f, f) }},
		Deps: httpapi.GateDeps{
			Ready: func(wait.Deadline) (bool, error) { return true, nil },
			Authenticate: func(_ wait.Deadline, token string) (httpapi.Principal, error) {
				p, ok := tokens[token]
				if !ok {
					return httpapi.Principal{}, errors.New("bad token")
				}
				return p, nil
			},
			AgentEnabled: func(wait.Deadline) (bool, error) { return false, nil },
		},
		Origin: httpapi.OriginPolicy{
			Resolve: func(f httpapi.Facts) (httpapi.Origin, error) {
				return httpapi.Origin{TargetOrigin: "http://" + f.Host, BrowserOrigin: "http://" + f.Host}, nil
			},
			Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return nil },
			Normalize:   func(s string) (string, error) { return s, nil },
			CORSAllowed: func(string) bool { return false },
		},
		Reader: requestReader, Clock: clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func do(h nethttp.Handler, method, path, as string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(""))
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func problemOf(t *testing.T, rec *httptest.ResponseRecorder) (status int, typ string) {
	t.Helper()
	var p struct {
		Status int    `json:"status"`
		Type   string `json:"type"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return p.Status, p.Type
}

var (
	repoID = id.Nth(7)
	scanID = id.Nth(8)
	base   = "/api/v1/storage/repositories/" + repoID.String() + "/verifications"
)

// What is registered documents itself as the contract does.
func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fake{}, &fake{}) })
}

func TestRegistersTheFiveOperationsInTheOldOrder(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fake{}, &fake{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	const p = "/api/v1/storage/repositories/{id}/verifications"
	want := []string{"POST " + p, "GET " + p + "/latest", "GET " + p + "/{operation_id}", "POST " + p + "/{operation_id}/cancel", "GET " + p}
	if got := api.Operations(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// Every operation is sent: each GET reads on the request's reader, and each
// write is handed a Call whose ReadScope is zero (DESIGN 9.3).
func TestEveryGetReadsOnTheRequestsReaderAndEveryWriteHasNone(t *testing.T) {
	routes := []struct{ method, path, call string }{
		{"POST", base, "queue"}, {"GET", base + "/latest", "latest"}, {"GET", base + "/" + scanID.String(), "get"},
		{"POST", base + "/" + scanID.String() + "/cancel", "cancel"}, {"GET", base, "list"},
	}
	for _, r := range routes {
		f := &fake{}
		rec := do(newHandler(t, f), r.method, r.path, "admin")
		if rec.Code != 200 || len(f.calls) != 1 || f.calls[0] != r.call {
			t.Errorf("%s %s: %d %v %s", r.method, r.path, rec.Code, f.calls, rec.Body)
			continue
		}
		if f.gotRepository != repoID.String() {
			t.Errorf("%s %s: repository %q", r.method, r.path, f.gotRepository)
		}
		if r.method == nethttp.MethodGet {
			if f.reader != requestReader || f.writeRead != nil {
				t.Errorf("%s %s read on %p, want the request's reader", r.method, r.path, f.reader)
			}
		} else if f.writeRead == nil || *f.writeRead != (httpapi.ReadScope{}) || f.reader != nil {
			t.Errorf("%s %s: write operation handed %+v", r.method, r.path, f.writeRead)
		}
	}
}

// The gates (sweep-repositories-roles, scan-run-api-refusals): an anonymous
// caller is 401 and a user who is not an administrator 403, before any
// operation runs.
func TestGates(t *testing.T) {
	for _, r := range []struct{ method, path string }{
		{"POST", base}, {"GET", base + "/latest"}, {"GET", base + "/" + scanID.String()},
		{"POST", base + "/" + scanID.String() + "/cancel"}, {"GET", base},
	} {
		for as, want := range map[string]int{"": 401, "bob": 403} {
			f := &fake{}
			rec := do(newHandler(t, f), r.method, r.path, as)
			if status, _ := problemOf(t, rec); rec.Code != want || status != want || len(f.calls) != 0 {
				t.Errorf("%s %s as %q: %d %v", r.method, r.path, as, rec.Code, f.calls)
			}
		}
	}
}

// The old answers of a failure (legacy: verifications.go; problems.go:191-196):
// the request and the list answer 400 for any error; a read of one scan, the
// latest and the cancel answer 404 for a scan that is not there and 400 for any
// other error, an id that is not a UUID among them.
func TestRefusals(t *testing.T) {
	notFound := scan.ErrNotFound
	invalid := fmt.Errorf("%w: bad", ops.ErrInvalidID)
	for _, c := range []struct {
		method, path string
		err          error
		status       int
	}{
		{"POST", base, invalid, 400},
		{"POST", base, ops.ErrRepositoryNotFound, 400},
		{"GET", base, invalid, 400},
		{"GET", base + "/latest", notFound, 404},
		{"GET", base + "/latest", invalid, 400},
		{"GET", base + "/" + scanID.String(), notFound, 404},
		{"GET", base + "/" + scanID.String(), invalid, 400},
		{"POST", base + "/" + scanID.String() + "/cancel", notFound, 404},
		{"POST", base + "/" + scanID.String() + "/cancel", invalid, 400},
	} {
		f := &fake{err: c.err}
		rec := do(newHandler(t, f), c.method, c.path, "admin")
		if status, typ := problemOf(t, rec); rec.Code != c.status || status != c.status || typ != "about:blank" {
			t.Errorf("%s %s (%v): %d %s", c.method, c.path, c.err, rec.Code, typ)
		}
	}
}

// The list passes the page as asked, 20 and 0 when not given (the old
// defaults), and the clamp is the operations' (legacy: listScansInput); an
// empty page is an empty list, never null (INV-73).
func TestListPassesThePageAndAnswersAnEmptyList(t *testing.T) {
	for _, c := range []struct {
		query         string
		limit, offset int64
	}{{"", 20, 0}, {"?limit=500&offset=-3", 500, -3}, {"?limit=5&offset=10", 5, 10}} {
		f := &fake{}
		rec := do(newHandler(t, f), "GET", base+c.query, "admin")
		if rec.Code != 200 || f.gotLimit != c.limit || f.gotOffset != c.offset {
			t.Errorf("%q: %d limit %d offset %d", c.query, rec.Code, f.gotLimit, f.gotOffset)
		}
		if body := strings.TrimSpace(rec.Body.String()); body != `{"scans":[]}` {
			t.Errorf("%q: body %s", c.query, body)
		}
	}
}

// The request answers the queued scan: inserted unless it joined one.
func TestQueueAnswersTheQueuedScanAndPassesTheCaller(t *testing.T) {
	f := &fake{queued: ops.Queued{Scan: scan.Scan{ID: scanID, Repository: repoID, Trigger: scan.TriggerManual, State: scan.ScanQueued}, Coalesced: true}}
	rec := do(newHandler(t, f), "POST", base, "admin")
	var got RepositoryScanQueuedDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, err)
	}
	want := RepositoryScanQueuedDTO{OperationID: scanID.String(), RepositoryID: repoID.String(), Mode: "manual", Status: "queued", Inserted: false, Coalesced: true}
	if got != want || f.gotUser != admin {
		t.Errorf("queued = %+v, user %d", got, f.gotUser)
	}
}

func TestRunDTOCarriesTheProblemOfAScanThatDidNotComplete(t *testing.T) {
	sid, rid := id.Nth(1), id.Nth(2)
	started := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	base := scan.Scan{ID: sid, Repository: rid, Trigger: scan.TriggerManual, CreatedAt: started, StartedAt: &started, RequestedBy: "edwin"}
	for _, c := range []struct {
		state   scan.ScanState
		problem string
	}{
		{scan.ScanCompleted, ""},
		{scan.ScanCancelled, ""},
		{scan.ScanQueued, ""},
		{scan.ScanFailed, "https://lumilio.org/problems/repository/scan-failed"},
		{scan.ScanOffline, "https://lumilio.org/problems/repository/scan-incomplete"},
	} {
		s := base
		s.State = c.state
		dto := runDTO(s)
		if c.problem == "" && dto.Problem != nil {
			t.Errorf("%s has a problem: %+v", c.state, dto.Problem)
		}
		if c.problem != "" {
			if dto.Problem == nil || dto.Problem.Type != c.problem || !dto.Problem.Retryable || !strings.HasPrefix(dto.Problem.Instance, "urn:lumilio:problem:") {
				t.Errorf("%s problem = %+v", c.state, dto.Problem)
			}
			// The instance is derived from the operation, so a re-read keeps it.
			if again := runDTO(s); again.Problem.Instance != dto.Problem.Instance {
				t.Errorf("the instance changes between reads")
			}
		}
	}
}

func TestRunDTOOmitsWhatTheScanDoesNotHave(t *testing.T) {
	dto := runDTO(scan.Scan{ID: id.Nth(1), Repository: id.Nth(2), Trigger: scan.TriggerPeriodic, State: scan.ScanQueued, CreatedAt: time.Unix(1, 0).UTC()})
	b, err := json.Marshal(dto)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"requested_by", "started_at", "finished_at", "problem"} {
		if _, ok := m[k]; ok {
			t.Errorf("%s is present on a queued scan with none: %s", k, b)
		}
	}
	for _, k := range []string{"operation_id", "repository_id", "mode", "scope_path", "status", "created_at", "seen", "errors", "cancellation_requested"} {
		if _, ok := m[k]; !ok {
			t.Errorf("%s is missing: %s", k, b)
		}
	}
}
