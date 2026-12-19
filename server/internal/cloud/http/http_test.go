package http

import (
	"encoding/json"
	"errors"
	"fmt"
	nethttp "net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/cloud/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
)

// fake is both values of the routes; what it answers is set by a test.
type fake struct {
	creds     []cloud.Credential
	out       ops.AuthOut
	run       cloud.ImportRun
	status    ops.Status
	err       error
	providers []ops.Descriptor

	gotCreate ops.CreateIn
	gotInputs map[string]string
	gotAccess ops.Access
	gotID     id.ID
	gotStart  ops.StartIn
	gotBind   ops.BindIn
	gotScope  owner.Scope
	gotRepo   id.ID
	calls     []string
	reader    *catalog.Reader
	// writeRead is the ReadScope of the Call a write operation was handed.
	writeRead *httpapi.ReadScope
}

// took records the Call a write operation is handed as its Request.
func (f *fake) took(rq ops.Request) {
	if c, ok := rq.(*httpapi.Call); ok {
		read := c.Read
		f.writeRead = &read
	}
}

func (f *fake) Providers() []ops.Descriptor { return f.providers }
func (f *fake) ProviderTitle(p string) string {
	if p == "icloud" {
		return "cloudProvider.icloud.title"
	}
	return p
}

func (f *fake) Credentials(rd *catalog.Reader, _ wait.Deadline, scope owner.Scope) ([]cloud.Credential, error) {
	f.gotScope, f.reader = scope, rd
	return f.creds, f.err
}

func (f *fake) Run(rd *catalog.Reader, _ wait.Deadline, scope owner.Scope, run id.ID) (cloud.ImportRun, error) {
	f.gotScope, f.gotID, f.reader = scope, run, rd
	return f.run, f.err
}

func (f *fake) RepositoryStatus(rd *catalog.Reader, _ wait.Deadline, scope owner.Scope, repo id.ID) (ops.Status, error) {
	f.gotScope, f.gotRepo, f.reader = scope, repo, rd
	return f.status, f.err
}

func (f *fake) CreateCredential(rq ops.Request, in ops.CreateIn) (ops.AuthOut, error) {
	f.took(rq)
	f.gotCreate = in
	return f.out, f.err
}

func (f *fake) VerifyChallenge(rq ops.Request, c id.ID, inputs map[string]string, a ops.Access) (ops.AuthOut, error) {
	f.took(rq)
	f.calls, f.gotID, f.gotInputs, f.gotAccess = append(f.calls, "verify"), c, inputs, a
	return f.out, f.err
}

func (f *fake) Disconnect(rq ops.Request, c id.ID, a ops.Access) error {
	f.took(rq)
	f.calls, f.gotID, f.gotAccess = append(f.calls, "disconnect"), c, a
	return f.err
}

func (f *fake) Reconnect(rq ops.Request, c id.ID, inputs map[string]string, a ops.Access) (ops.AuthOut, error) {
	f.took(rq)
	f.calls, f.gotID, f.gotInputs, f.gotAccess = append(f.calls, "reconnect"), c, inputs, a
	return f.out, f.err
}

func (f *fake) RemoveCredential(rq ops.Request, c id.ID, a ops.Access) error {
	f.took(rq)
	f.calls, f.gotID, f.gotAccess = append(f.calls, "remove"), c, a
	return f.err
}

func (f *fake) CancelRun(rq ops.Request, r id.ID, a ops.Access) (cloud.ImportRun, error) {
	f.took(rq)
	f.calls, f.gotID, f.gotAccess = append(f.calls, "cancel"), r, a
	return f.run, f.err
}

func (f *fake) ResumeRun(rq ops.Request, r id.ID, a ops.Access) (cloud.ImportRun, error) {
	f.took(rq)
	f.calls, f.gotID, f.gotAccess = append(f.calls, "resume"), r, a
	return f.run, f.err
}

func (f *fake) StartImport(rq ops.Request, in ops.StartIn) (cloud.ImportRun, error) {
	f.took(rq)
	f.calls, f.gotStart = append(f.calls, "start"), in
	return f.run, f.err
}

func (f *fake) BindAndStart(rq ops.Request, in ops.BindIn) (cloud.ImportRun, error) {
	f.took(rq)
	f.calls, f.gotBind = append(f.calls, "bind"), in
	return f.run, f.err
}

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// requestReader stands for the reader a Read operation's scope carries.
var requestReader = &catalog.Reader{}

const admin, alice = owner.UserID(1), owner.UserID(2)

func newHandler(t *testing.T, f *fake) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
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
			Resolve: func(fa httpapi.Facts) (httpapi.Origin, error) {
				return httpapi.Origin{TargetOrigin: "http://" + fa.Host, BrowserOrigin: "http://" + fa.Host}, nil
			},
			Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return nil },
			Normalize:   func(s string) (string, error) { return s, nil },
			CORSAllowed: func(string) bool { return false },
		},
		Reader: requestReader, Clock: clock.NewFake(epoch), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func do(h nethttp.Handler, method, path, as, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func problemOf(t *testing.T, rec *httptest.ResponseRecorder) (int, string) {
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

func jsonOf(t *testing.T, rec *httptest.ResponseRecorder) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return v
}

var (
	credID = id.Nth(21)
	repoID = id.Nth(22)
	runID  = id.Nth(23)
)

func aCredential() cloud.Credential {
	return cloud.Credential{ID: credID, Provider: "icloud", DisplayName: "Mine", MaskedIdentity: "u***r@example.com", Status: cloud.CredConnected,
		Owner: alice, PublicConfig: map[string]string{"domain": "com"}, CreatedAt: epoch, UpdatedAt: epoch.Add(time.Hour), Secret: []byte("secret"), IdentityHash: "hash"}
}

const credJSON = `{"id":"` + "00000000-0000-0000-0000-000000000015" + `","owner_id":2,"provider":"icloud","provider_title":"cloudProvider.icloud.title","display_name":"Mine","masked_identity":"u***r@example.com","status":"connected","public_config":{"domain":"com"},"created_at":"2026-03-04T05:06:07Z","updated_at":"2026-03-04T06:06:07Z"}`

// What Register documents is the contract's fragment of the fourteen
// operations, byte for byte.
func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fake{}, &fake{}) })
}

// The fourteen operations are registered, every GET a Read operation and every
// other one a Write operation: a Read operation's service is handed the
// request's reader, a Write operation's Call carries no ReadScope.
func TestOperationsSplitByAccess(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fake{}, &fake{})
	if err := api.Err(); err != nil {
		t.Fatal(err) // also a GET registered as Write (httpapi.Register refuses it)
	}
	if got := api.Operations(); len(got) != 14 {
		t.Fatalf("%d operations: %v", len(got), got)
	}
	repo, cred, run := repoID.String(), credID.String(), runID.String()
	routes := []struct{ method, path, body string }{
		{"GET", "/api/v1/cloud/providers", ""}, {"GET", "/api/v1/cloud/credentials", ""},
		{"POST", "/api/v1/cloud/credentials", `{"provider":"icloud","inputs":{}}`},
		{"POST", "/api/v1/cloud/credentials/" + cred + "/auth-challenge", `{"inputs":{"code":"1"}}`},
		{"POST", "/api/v1/cloud/credentials/" + cred + "/disconnect", ""},
		{"POST", "/api/v1/cloud/credentials/" + cred + "/reconnect", `{"inputs":{}}`},
		{"DELETE", "/api/v1/cloud/credentials/" + cred, ""}, {"POST", "/api/v1/cloud/sync", ""},
		{"GET", "/api/v1/cloud/import-runs/" + run, ""}, {"POST", "/api/v1/cloud/import-runs/" + run + "/cancel", ""},
		{"POST", "/api/v1/cloud/import-runs/" + run + "/resume", ""}, {"GET", "/api/v1/repositories/" + repo + "/cloud", ""},
		{"POST", "/api/v1/repositories/" + repo + "/cloud/sources", `{"credential_id":"` + cred + `"}`},
		{"POST", "/api/v1/repositories/" + repo + "/cloud/import", ""},
	}
	if len(routes) != 14 {
		t.Fatalf("%d routes checked", len(routes))
	}
	for _, r := range routes {
		f := &fake{creds: []cloud.Credential{}}
		rec := do(newHandler(t, f), r.method, r.path, "admin", r.body)
		switch {
		// The providers read takes no reader and the deprecated sync hands
		// nothing on, so neither shows its Call: the providers' GET is held
		// Read by httpapi.Register above; sync is only seen to be reached.
		case strings.HasSuffix(r.path, "/providers"), strings.HasSuffix(r.path, "/sync"):
			if rec.Code == 401 || rec.Code == 403 {
				t.Errorf("%s %s: %d", r.method, r.path, rec.Code)
			}
		case r.method == nethttp.MethodGet:
			if f.reader != requestReader || f.writeRead != nil {
				t.Errorf("%s %s read on %p, want the request's reader", r.method, r.path, f.reader)
			}
		default:
			if f.writeRead == nil || *f.writeRead != (httpapi.ReadScope{}) || f.reader != nil {
				t.Errorf("%s %s: write operation handed %+v (%d %s)", r.method, r.path, f.writeRead, rec.Code, rec.Body)
			}
		}
	}
}

// An anonymous caller is refused every route, and a user the Repository ones
// (sweep-cloud-roles); the handlers are not reached.
func TestGates(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	repo, cred, run := repoID.String(), credID.String(), runID.String()
	routes := []struct{ method, path, body string }{
		{"GET", "/api/v1/cloud/credentials", ""}, {"POST", "/api/v1/cloud/credentials", `{"provider":"icloud","inputs":{}}`},
		{"DELETE", "/api/v1/cloud/credentials/" + cred, ""}, {"POST", "/api/v1/cloud/credentials/" + cred + "/disconnect", ""},
		{"GET", "/api/v1/cloud/providers", ""}, {"POST", "/api/v1/cloud/sync", ""},
		{"GET", "/api/v1/cloud/import-runs/" + run, ""}, {"POST", "/api/v1/cloud/import-runs/" + run + "/cancel", ""},
		{"GET", "/api/v1/repositories/" + repo + "/cloud", ""}, {"POST", "/api/v1/repositories/" + repo + "/cloud/import", ""},
		{"POST", "/api/v1/repositories/" + repo + "/cloud/sources", `{"credential_id":"` + cred + `"}`},
	}
	for _, r := range routes {
		if rec := do(h, r.method, r.path, "", r.body); rec.Code != 401 {
			t.Errorf("anonymous %s %s: %d", r.method, r.path, rec.Code)
		}
		if strings.Contains(r.path, "/repositories/") {
			if rec := do(h, r.method, r.path, "alice", r.body); rec.Code != 403 {
				t.Errorf("user %s %s: %d", r.method, r.path, rec.Code)
			}
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("handlers ran: %v", f.calls)
	}
}

// The providers are the descriptors as the old server served them (recording
// cloud-credentials-refusals, step "providers"); an anonymous caller has none.
func TestProviders(t *testing.T) {
	f := &fake{providers: []ops.Descriptor{ops.ICloud{}.Descriptor()}}
	rec := do(newHandler(t, f), "GET", "/api/v1/cloud/providers", "alice", "")
	want := `{"providers":[{"challenge_fields":[{"autocomplete":"one-time-code","label":"cloudProvider.icloud.challenge.field.code","name":"code","placeholder":"123456","required":true,"type":"text"}],"description":"cloudProvider.icloud.description","form_fields":[{"autocomplete":"username","label":"cloudProvider.icloud.field.username","name":"username","placeholder":"you@icloud.com","required":true,"type":"email"},{"autocomplete":"current-password","label":"cloudProvider.icloud.field.password","name":"password","required":true,"type":"password"},{"label":"cloudProvider.icloud.field.domain","name":"domain","options":[{"label":"cloudProvider.icloud.option.domain.com","value":"com"},{"label":"cloudProvider.icloud.option.domain.cn","value":"cn"}],"required":true,"type":"select"}],"id":"icloud","security_note":"cloudProvider.icloud.securityNote","status":"enabled","title":"cloudProvider.icloud.title"}]}`
	var w any
	_ = json.Unmarshal([]byte(want), &w)
	if rec.Code != 200 || !reflect.DeepEqual(jsonOf(t, rec), w) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// The list is [] when empty, the caller's scope is the read scope's, and no
// secret or identity hash leaves the server.
func TestListCredentials(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	rec := do(h, "GET", "/api/v1/cloud/credentials", "alice", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"credentials":[]}` {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if u, one := f.gotScope.User(); !one || u != alice {
		t.Errorf("scope = %v", f.gotScope)
	}
	f.creds = []cloud.Credential{aCredential()}
	rec = do(h, "GET", "/api/v1/cloud/credentials", "admin", "")
	if !f.gotScope.IsEveryone() {
		t.Errorf("admin scope = %v", f.gotScope)
	}
	got := rec.Body.String()
	if rec.Code != 200 || strings.Contains(got, "secret") || strings.Contains(got, "hash") || strings.Contains(got, "artifact") {
		t.Fatalf("%d %s", rec.Code, got)
	}
	var w, g any
	_ = json.Unmarshal([]byte(`{"credentials":[`+strings.ReplaceAll(credJSON, "00000000-0000-0000-0000-000000000015", credID.String())+`]}`), &w)
	g = jsonOf(t, rec)
	if !reflect.DeepEqual(g, w) {
		t.Errorf("got %s", got)
	}
}

func TestCreateCredential(t *testing.T) {
	f := &fake{out: ops.AuthOut{Credential: aCredential(), AuthStatus: "challenge_required",
		Challenge: &ops.Challenge{Type: "verification_code", Title: "t", Description: "d", Params: map[string]string{"phone": "+1"}, Fields: []ops.Field{{Name: "code", Label: "l", Type: "text", Required: true}}}}}
	h := newHandler(t, f)
	rec := do(h, "POST", "/api/v1/cloud/credentials", "alice", `{"provider":"icloud","display_name":"Mine","inputs":{"username":"u","password":"p"}}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	in := f.gotCreate
	if in.Provider != "icloud" || in.DisplayName != "Mine" || in.Inputs["password"] != "p" || in.Access != (ops.Access{User: alice}) {
		t.Errorf("in = %+v", in)
	}
	var body struct {
		Credential map[string]any `json:"credential"`
		AuthStatus string         `json:"auth_status"`
		Challenge  struct {
			Type   string           `json:"type"`
			Params map[string]any   `json:"params"`
			Fields []map[string]any `json:"fields"`
		} `json:"challenge"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.AuthStatus != "challenge_required" || body.Challenge.Type != "verification_code" || body.Challenge.Params["phone"] != "+1" ||
		len(body.Challenge.Fields) != 1 || body.Credential["provider_title"] != "cloudProvider.icloud.title" {
		t.Errorf("body = %s", rec.Body)
	}
	// The router refuses what the contract refuses, before the handler.
	for _, b := range []string{`{}`, `{"provider":"icloud"}`, `{"inputs":{}}`, `{"provider":"","inputs":{}}`} {
		if rec := do(h, "POST", "/api/v1/cloud/credentials", "alice", b); rec.Code != 400 {
			t.Errorf("body %s: %d", b, rec.Code)
		}
	}
	// What the operation refuses with an ordinary error is the old 500.
	f.err = errors.New("unsupported cloud provider: zzz")
	rec = do(h, "POST", "/api/v1/cloud/credentials", "alice", `{"provider":"zzz","inputs":{}}`)
	if status, typ := problemOf(t, rec); status != 500 || typ != "about:blank" {
		t.Errorf("%d %s", status, rec.Body)
	}
}

// The credential operations parse the id before anything else (a 400), then map
// the operation's refusals: another user's credential is 403, an unknown one the
// recorded 500.
func TestCredentialOperations(t *testing.T) {
	f := &fake{out: ops.AuthOut{Credential: aCredential(), AuthStatus: "connected"}}
	h := newHandler(t, f)
	base := "/api/v1/cloud/credentials/"
	for _, c := range []struct{ method, suffix, body string }{
		{"POST", "/auth-challenge", `{"inputs":{"code":"1"}}`}, {"POST", "/disconnect", ""}, {"POST", "/reconnect", `{"inputs":{}}`}, {"DELETE", "", ""},
	} {
		if rec := do(h, c.method, base+"zzz"+c.suffix, "alice", c.body); rec.Code != 400 {
			t.Errorf("%s %s not a uuid: %d", c.method, c.suffix, rec.Code)
		}
		f.err = nil
		rec := do(h, c.method, base+credID.String()+c.suffix, "alice", c.body)
		if rec.Code != 200 || f.gotID != credID || f.gotAccess != (ops.Access{User: alice}) {
			t.Errorf("%s %s: %d %s (id %v access %+v)", c.method, c.suffix, rec.Code, rec.Body, f.gotID, f.gotAccess)
		}
		f.err = decided(cloud.DecideDisconnect(cloud.CredConnected, false))
		if rec := do(h, c.method, base+credID.String()+c.suffix, "alice", c.body); rec.Code != 403 {
			t.Errorf("%s %s denied: %d", c.method, c.suffix, rec.Code)
		}
		f.err = decided(cloud.DecideVerify(cloud.CredConnected, true, false, false, ""))
		rec = do(h, c.method, base+credID.String()+c.suffix, "alice", c.body)
		if status, typ := problemOf(t, rec); status != 500 || typ != "about:blank" {
			t.Errorf("%s %s no pending challenge: %d %s", c.method, c.suffix, status, rec.Body)
		}
		f.err = fmt.Errorf("credential not found: %w", cloud.ErrNotFound)
		rec = do(h, c.method, base+credID.String()+c.suffix, "alice", c.body)
		if status, typ := problemOf(t, rec); status != 500 || typ != "about:blank" {
			t.Errorf("%s %s unknown: %d %s", c.method, c.suffix, status, rec.Body)
		}
	}
	f.err = nil
	rec := do(h, "POST", base+credID.String()+"/disconnect", "alice", "")
	if strings.TrimSpace(rec.Body.String()) != `{"message":"credential disconnected"}` {
		t.Errorf("disconnect: %s", rec.Body)
	}
	rec = do(h, "DELETE", base+credID.String(), "alice", "")
	if strings.TrimSpace(rec.Body.String()) != `{"message":"credential removed"}` {
		t.Errorf("remove: %s", rec.Body)
	}
	// A reconnect carries no body that the contract allows to be missing.
	if rec := do(h, "POST", base+credID.String()+"/reconnect", "alice", ""); rec.Code != 400 {
		t.Errorf("reconnect without a body: %d", rec.Code)
	}
}

func TestDeprecatedSyncAlwaysRefuses(t *testing.T) {
	h := newHandler(t, &fake{})
	for _, as := range []string{"alice", "admin"} {
		for _, body := range []string{"", `{"repository_id":"` + repoID.String() + `"}`} {
			rec := do(h, "POST", "/api/v1/cloud/sync", as, body)
			if status, typ := problemOf(t, rec); rec.Code != 400 || status != 400 || typ != "about:blank" {
				t.Errorf("%s %q: %d %s", as, body, rec.Code, rec.Body)
			}
		}
	}
}

func aRun(status cloud.ImportRunState) cloud.ImportRun {
	return cloud.ImportRun{ID: runID, Repository: repoID, Credential: credID, Owner: alice, Provider: "icloud", Status: status,
		TotalSeen: 5, DownloadedCount: 4, ImportedCount: 3, SkippedCount: 2, FailedCount: 1, CreatedAt: epoch, UpdatedAt: epoch}
}

// A failed or interrupted run carries the reference to cloud/import-failed,
// stable for the run; times that are not set are left out.
func TestRunDTO(t *testing.T) {
	f := &fake{run: aRun(cloud.RunRunning)}
	h := newHandler(t, f)
	rec := do(h, "GET", "/api/v1/cloud/import-runs/"+runID.String(), "alice", "")
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	if rec.Code != 200 || m["status"] != "running" || m["total_seen"] != float64(5) || m["problem"] != nil || m["started_at"] != nil || m["finished_at"] != nil || m["repository_id"] != repoID.String() {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if u, one := f.gotScope.User(); !one || u != alice || f.gotID != runID {
		t.Errorf("scope %v id %v", f.gotScope, f.gotID)
	}
	var refs []string
	for _, s := range []cloud.ImportRunState{cloud.RunFailed, cloud.RunInterrupted} {
		f.run = aRun(s)
		f.run.StartedAt, f.run.FinishedAt = epoch, epoch.Add(time.Minute)
		rec = do(h, "GET", "/api/v1/cloud/import-runs/"+runID.String(), "alice", "")
		var m struct {
			Problem    ProblemReferenceDTO `json:"problem"`
			StartedAt  string              `json:"started_at"`
			FinishedAt string              `json:"finished_at"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		if m.Problem.Type != "https://lumilio.org/problems/cloud/import-failed" || !m.Problem.Retryable || !strings.HasPrefix(m.Problem.Instance, "urn:lumilio:problem:") ||
			m.StartedAt == "" || m.FinishedAt == "" {
			t.Errorf("%s: %s", s, rec.Body)
		}
		refs = append(refs, m.Problem.Instance)
	}
	if refs[0] != refs[1] {
		t.Errorf("the instance of a run's problem changes with its state: %v", refs)
	}
	if rec := do(h, "GET", "/api/v1/cloud/import-runs/zzz", "alice", ""); rec.Code != 400 {
		t.Errorf("not a uuid: %d", rec.Code)
	}
}

func TestCancelAndResume(t *testing.T) {
	f := &fake{run: aRun(cloud.RunCancelled)}
	h := newHandler(t, f)
	rec := do(h, "POST", "/api/v1/cloud/import-runs/"+runID.String()+"/cancel", "alice", "")
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	if rec.Code != 200 || m["status"] != "cancelled" || m["run"] != nil {
		t.Errorf("cancel: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, "POST", "/api/v1/cloud/import-runs/"+runID.String()+"/resume", "alice", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	if rec.Code != 200 || m["run"] == nil {
		t.Errorf("resume: %d %s", rec.Code, rec.Body)
	}
	// E77: the cells' not-cancellable and not-resumable refusals are 409; the
	// owner refusal, first in both columns, is 403 (amendment 526).
	_, _, notCancellable := cloud.DecideBeginCancel(cloud.RunCompleted, true)
	_, _, foreignCancel := cloud.DecideBeginCancel(cloud.RunRunning, false)
	for _, c := range []struct {
		suffix string
		err    error
		status int
	}{
		{"/cancel", notCancellable, 409},
		{"/resume", cloud.DecideResume(cloud.RunRunning, true), 409},
		{"/cancel", foreignCancel, 403},
		{"/resume", cloud.DecideResume(cloud.RunFailed, false), 403},
		{"/resume", fmt.Errorf("previous cloud import is still draining: %w", errors.New("wait: cancelled")), 500},
	} {
		if c.err == nil {
			t.Fatalf("%s: the decision refused nothing", c.suffix)
		}
		f.err = c.err
		if rec := do(h, "POST", "/api/v1/cloud/import-runs/"+runID.String()+c.suffix, "alice", ""); rec.Code != c.status {
			t.Errorf("%s %v: %d", c.suffix, c.err, rec.Code)
		}
	}
}

// A Repository with no source answers an empty status; with one, the source is
// listed and its facts repeated at the top level, as the old single binding.
func TestRepositoryStatus(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	rec := do(h, "GET", "/api/v1/repositories/"+repoID.String()+"/cloud", "admin", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"sources":[],"enabled":false}` || !f.gotScope.IsEveryone() || f.gotRepo != repoID {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	run := aRun(cloud.RunCompleted)
	f.status = ops.Status{Sources: []ops.Source{{
		Binding:    cloud.Binding{Repository: repoID, Credential: credID, Owner: alice, Provider: "icloud", RemoteScope: map[string]string{"album": "Holiday"}, Enabled: true, LastRun: runID},
		Credential: aCredential(), LatestRun: &run,
	}}}
	rec = do(h, "GET", "/api/v1/repositories/"+repoID.String()+"/cloud", "admin", "")
	var m struct {
		Sources []struct {
			Provider      string            `json:"provider"`
			RemoteScope   map[string]string `json:"remote_scope"`
			LastImportRun string            `json:"last_import_run_id"`
			LatestRun     map[string]any    `json:"latest_run"`
			Credential    map[string]any    `json:"credential"`
		} `json:"sources"`
		Provider      string         `json:"provider"`
		OwnerID       int            `json:"owner_id"`
		Enabled       bool           `json:"enabled"`
		Credential    map[string]any `json:"credential"`
		LatestRun     map[string]any `json:"latest_run"`
		LastImportRun string         `json:"last_import_run_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	if len(m.Sources) != 1 || m.Sources[0].RemoteScope["album"] != "Holiday" || m.Sources[0].LastImportRun != runID.String() || m.Sources[0].LatestRun["status"] != "completed" ||
		m.Provider != "icloud" || m.OwnerID != int(alice) || !m.Enabled || m.Credential["id"] != credID.String() || m.LatestRun["id"] != runID.String() || m.LastImportRun != runID.String() {
		t.Errorf("status = %s", rec.Body)
	}
	// An unscoped binding answers "remote_scope": null, present and not absent
	// (legacy: RepositoryCloudSourceDTO has no omitempty on it).
	f.status = ops.Status{Sources: []ops.Source{{
		Binding:    cloud.Binding{Repository: repoID, Credential: credID, Owner: alice, Provider: "icloud", Enabled: true},
		Credential: aCredential(),
	}}}
	rec = do(h, "GET", "/api/v1/repositories/"+repoID.String()+"/cloud", "admin", "")
	var raw struct {
		Sources []map[string]json.RawMessage `json:"sources"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	if scope, present := raw.Sources[0]["remote_scope"]; !present || string(scope) != "null" {
		t.Errorf("remote_scope = %q (present %v) in %s", scope, present, rec.Body)
	}
	if rec := do(h, "GET", "/api/v1/repositories/zzz/cloud", "admin", ""); rec.Code != 400 {
		t.Errorf("not a uuid: %d", rec.Code)
	}
}

// An import takes an optional credential; a Repository that cannot take it is
// 409, a busy one repository/busy, an ordinary failure the old 500.
func TestStartImport(t *testing.T) {
	f := &fake{run: aRun(cloud.RunQueued)}
	h := newHandler(t, f)
	path := "/api/v1/repositories/" + repoID.String() + "/cloud/import"
	for _, body := range []string{"", `{}`, `{"credential_id":""}`} {
		rec := do(h, "POST", path, "admin", body)
		if rec.Code != 200 || f.gotStart.Repository != repoID || !f.gotStart.Credential.IsZero() || f.gotStart.Access != (ops.Access{User: admin, Admin: true}) {
			t.Errorf("body %q: %d %s %+v", body, rec.Code, rec.Body, f.gotStart)
		}
	}
	rec := do(h, "POST", path, "admin", `{"credential_id":"`+credID.String()+`"}`)
	var m struct {
		Run map[string]any `json:"run"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	if rec.Code != 200 || f.gotStart.Credential != credID || m.Run["status"] != "queued" {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", path, "admin", `{"credential_id":"zzz"}`); rec.Code != 400 {
		t.Errorf("credential not a uuid: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/repositories/zzz/cloud/import", "admin", ""); rec.Code != 400 {
		t.Errorf("repository not a uuid: %d", rec.Code)
	}
	for _, c := range []struct {
		err    error
		status int
		typ    string
	}{
		{storage.ErrRepositoryOffline, 409, "about:blank"},
		{fmt.Errorf("repository is unavailable or busy: %w", storage.ErrRepositoryBusy), 0, "https://lumilio.org/problems/repository/busy"},
		{storage.ErrRepositoryUploadLowSpace, 409, "about:blank"},
		{decided(cloud.DecideStart(cloud.StartFacts{})), 500, "about:blank"},
		{decided(cloud.DecideStart(startFacts(cloud.CredConnected, cloud.RunRunning))), 500, "about:blank"},
		{decided(cloud.DecideStart(startFacts(cloud.CredDisabled, ""))), 500, "about:blank"},
	} {
		f.err = c.err
		rec := do(h, "POST", path, "admin", "")
		status, typ := problemOf(t, rec)
		if typ != c.typ || (c.status != 0 && rec.Code != c.status) || status != rec.Code {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body)
		}
	}
}

// decided is the refusal a decision answered, for a test that hands the edge
// the error the operations return.
func decided[S any](_ S, err error) error { return err }

// startFacts are the facts of a start through an enabled binding the caller
// sees, with the credential and the Repository's active run given.
func startFacts(cred cloud.CredentialState, active cloud.ImportRunState) cloud.StartFacts {
	return cloud.StartFacts{BindingFound: true, BindingEnabled: true, Seen: true, Credential: cred, Active: active}
}

func TestBindSource(t *testing.T) {
	f := &fake{run: aRun(cloud.RunQueued)}
	h := newHandler(t, f)
	path := "/api/v1/repositories/" + repoID.String() + "/cloud/sources"
	rec := do(h, "POST", path, "admin", `{"credential_id":"`+credID.String()+`","remote_scope":{"album":"Holiday"}}`)
	if rec.Code != 200 || f.gotBind.Repository != repoID || f.gotBind.Credential != credID || f.gotBind.RemoteScope["album"] != "Holiday" || !f.gotBind.Access.Admin {
		t.Errorf("%d %s %+v", rec.Code, rec.Body, f.gotBind)
	}
	for _, b := range []string{``, `{}`, `{"credential_id":"zzz","remote_scope":{}}`, `{"credential_id":""}`} {
		if rec := do(h, "POST", path, "admin", b); rec.Code != 400 {
			t.Errorf("body %q: %d", b, rec.Code)
		}
	}
	f.err = cloud.ErrNotFound
	if rec := do(h, "POST", path, "admin", `{"credential_id":"`+credID.String()+`","remote_scope":{}}`); rec.Code != 500 {
		t.Errorf("unknown credential: %d", rec.Code)
	}
}
