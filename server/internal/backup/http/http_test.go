package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/backup/ops"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

const snapshot = "20260711T020000.000000Z-library.sqlite3"

var (
	epoch = time.Date(2026, 7, 11, 2, 0, 0, 0, time.UTC)
	opID  = id.Nth(7).String()
)

// fakeOps scripts what the unit answers and records what a route asked.
type fakeOps struct {
	err       error
	entries   []ops.Entry
	path      string
	op        backup.Operation
	restartFn func()

	calls []string
	names []string
}

func (f *fakeOps) call(c string) { f.calls = append(f.calls, c) }

func (f *fakeOps) List() ([]ops.Entry, error)  { f.call("list"); return f.entries, f.err }
func (f *fakeOps) Trigger(wait.Deadline) error { f.call("trigger"); return f.err }
func (f *fakeOps) ResolvePath(name string) (string, error) {
	f.call("resolve")
	f.names = append(f.names, name)
	return f.path, f.err
}

func (f *fakeOps) Delete(name string) error {
	f.call("delete")
	f.names = append(f.names, name)
	return f.err
}

func (f *fakeOps) Restore(_ wait.Deadline, name string) (backup.Operation, error) {
	f.call("restore")
	f.names = append(f.names, name)
	return f.op, f.err
}

func (f *fakeOps) Restart(op string) error {
	f.call("restart:" + op)
	if f.restartFn != nil {
		f.restartFn()
	}
	return nil
}

func (f *fakeOps) Latest() (backup.Operation, error) { f.call("latest"); return f.op, f.err }
func (f *fakeOps) Operation(op string) (backup.Operation, error) {
	f.call("operation:" + op)
	return f.op, f.err
}

// writes are the calls a GET must not make.
var writes = []string{"trigger", "delete", "restore"}

func newHandler(t *testing.T, o *fakeOps) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: owner.UserID(1), Admin: true}, "alice": {User: owner.UserID(2)}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, o, slog.New(slog.DiscardHandler)) }},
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
		Clock: clock.NewFake(epoch), IDs: &id.Sequence{}, Reader: &catalog.Reader{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func do(h nethttp.Handler, method, path, as string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

const base = "/api/v1/settings"

// The seven operations in the old registration order (legacy:
// api/system/backup.go:38-210).
var operations = []string{
	"GET " + base + "/backups",
	"POST " + base + "/backups",
	"GET " + base + "/backups/{name}/download",
	"DELETE " + base + "/backups/{name}",
	"POST " + base + "/backups/{name}/restore",
	"GET " + base + "/backup-restores/latest",
	"GET " + base + "/backup-restores/{id}",
}

func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeOps{}, nil) })
}

func TestRegistersTheSevenOperationsInTheOldOrder(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fakeOps{}, nil)
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	if got := api.Operations(); !slices.Equal(got, operations) {
		t.Errorf("operations = %v, want %v", got, operations)
	}
}

// The four GETs are Read and the three others Write (DESIGN 9.3).
func TestTheGETsAreReadAndTheOthersWrite(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fakeOps{}, nil)
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	n := 0
	for path, item := range api.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			nethttp.MethodGet: item.Get, nethttp.MethodHead: item.Head, nethttp.MethodPost: item.Post, nethttp.MethodPut: item.Put,
			nethttp.MethodPatch: item.Patch, nethttp.MethodDelete: item.Delete, nethttp.MethodOptions: item.Options, nethttp.MethodTrace: item.Trace,
		} {
			if op == nil {
				continue
			}
			n++
			want := httpapi.Write
			if method == nethttp.MethodGet {
				want = httpapi.Read
			}
			if got := registeredAccess(t, op); got != want {
				t.Errorf("%s %s has access %v, want %v", method, path, got, want)
			}
		}
	}
	if n != len(operations) {
		t.Errorf("%d operations", n)
	}
}

func registeredAccess(t *testing.T, op *huma.Operation) httpapi.Access {
	t.Helper()
	for _, v := range op.Metadata {
		rv := reflect.ValueOf(v)
		if rv.Kind() != reflect.Pointer || rv.Elem().Kind() != reflect.Struct {
			continue
		}
		if f := rv.Elem().FieldByName("access"); f.IsValid() && f.Type() == reflect.TypeFor[httpapi.Access]() {
			return httpapi.Access(f.Uint())
		}
	}
	t.Fatalf("%s %s: no binding with an access in its metadata", op.Method, op.Path)
	return 0
}

// Every operation, called once by the administrator, reaches its own call
// and, for a GET, none of the writes; a non-administrator reaches none.
func TestEveryOperationReachesItsCall(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, snapshot)
	if err := os.WriteFile(file, []byte("snapshot"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, path string
		status       int
		want         []string
	}{
		{"GET", base + "/backups", 200, []string{"list"}},
		{"POST", base + "/backups", 202, []string{"trigger"}},
		{"GET", base + "/backups/" + snapshot + "/download", 200, []string{"resolve"}},
		{"DELETE", base + "/backups/" + snapshot, 200, []string{"delete"}},
		{"POST", base + "/backups/" + snapshot + "/restore", 202, []string{"restore", "restart:" + opID}},
		{"GET", base + "/backup-restores/latest", 200, []string{"latest"}},
		{"GET", base + "/backup-restores/" + opID, 200, []string{"operation:" + opID}},
	} {
		o := &fakeOps{path: file, op: backup.Operation{ID: opID, BackupName: snapshot, Status: backup.OperationRestartRequested,
			RequestedAt: epoch, UpdatedAt: epoch}}
		h := newHandler(t, o)
		if rec := do(h, c.method, c.path, "alice"); rec.Code != nethttp.StatusForbidden || len(o.calls) != 0 {
			t.Errorf("%s %s as a user: %d, calls %v", c.method, c.path, rec.Code, o.calls)
		}
		rec := do(h, c.method, c.path, "admin")
		if rec.Code != c.status || !slices.Equal(o.calls, c.want) {
			t.Errorf("%s %s: %d %s, calls %v", c.method, c.path, rec.Code, rec.Body, o.calls)
		}
		if c.method == nethttp.MethodGet {
			for _, w := range writes {
				if slices.Contains(o.calls, w) {
					t.Errorf("%s %s made the write %s", c.method, c.path, w)
				}
			}
		}
		if strings.Contains(c.path, "{") || (strings.Contains(c.path, snapshot) && !slices.Equal(o.names, []string{snapshot})) {
			t.Errorf("%s %s: names %v", c.method, c.path, o.names)
		}
	}
}

// The status of each refusal (legacy: api/system/backup.go:94-218).
func TestRefusalStatuses(t *testing.T) {
	notFound := fmt.Errorf("x: %w", ops.ErrNoOperation)
	for _, c := range []struct {
		method, path string
		err          error
		status       int
	}{
		{"GET", base + "/backups", errors.New("io"), 500},
		{"POST", base + "/backups", errors.New("io"), 500},
		{"GET", base + "/backups/x/download", backup.ErrInvalidName, 400},
		{"GET", base + "/backups/x/download", errors.New("any resolve error"), 400},
		{"DELETE", base + "/backups/x", backup.ErrInvalidName, 400},
		{"DELETE", base + "/backups/x", errors.New("io"), 500},
		{"DELETE", base + "/backups/x", fmt.Errorf("x: %w", ops.ErrNoBackup), 404},
		{"POST", base + "/backups/x/restore", fmt.Errorf("x: %w", ops.ErrNoBackup), 404},
		{"GET", base + "/backup-restores/not-a-uuid", fmt.Errorf("x: %w", ops.ErrInvalidOperationID), 404},
		{"POST", base + "/backups/x/restore", backup.ErrInvalidName, 400},
		{"POST", base + "/backups/x/restore", fmt.Errorf("busy: %w", backup.ErrRestoreInProgress), 409},
		{"POST", base + "/backups/x/restore", errors.New("stage"), 500},
		{"GET", base + "/backup-restores/latest", notFound, 404},
		{"GET", base + "/backup-restores/latest", errors.New("decode"), 500},
		{"GET", base + "/backup-restores/" + opID, notFound, 404},
		{"GET", base + "/backup-restores/" + opID, errors.New("decode"), 500},
	} {
		o := &fakeOps{err: c.err}
		rec := do(newHandler(t, o), c.method, c.path, "admin")
		if rec.Code != c.status {
			t.Errorf("%s %s (%v): %d %s", c.method, c.path, c.err, rec.Code, rec.Body)
		}
		if slices.ContainsFunc(o.calls, func(s string) bool { return strings.HasPrefix(s, "restart") }) {
			t.Errorf("%s %s: a refused restore asked a restart", c.method, c.path)
		}
	}
}

// An empty directory lists as an empty array, not null.
func TestEmptyListIsAnArray(t *testing.T) {
	rec := do(newHandler(t, &fakeOps{}), "GET", base+"/backups", "admin")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"backups":[]`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// The restore's answer is written before the restart is asked, so the client
// always learns the operation it polls.
func TestRestoreAnswersBeforeTheRestart(t *testing.T) {
	o := &fakeOps{op: backup.Operation{ID: opID, BackupName: snapshot, Status: backup.OperationRestartRequested,
		RequestedAt: epoch, UpdatedAt: epoch}}
	h := newHandler(t, o)
	rec := httptest.NewRecorder()
	written := -1
	o.restartFn = func() { written = rec.Body.Len() }
	r := httptest.NewRequest(nethttp.MethodPost, base+"/backups/"+snapshot+"/restore", nil)
	r.Header.Set("Authorization", "Bearer admin")
	h.ServeHTTP(rec, r)
	if rec.Code != 202 || written <= 0 || written != rec.Body.Len() {
		t.Fatalf("%d, %d of %d bytes before the restart", rec.Code, written, rec.Body.Len())
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["id"] != opID || got["status"] != "restart_requested" || got["problem"] != nil {
		t.Errorf("body %v", got)
	}
}

// A failed or rolled-back operation names backup/restore-failed with a
// stable instance; the others name no problem.
func TestOperationProblem(t *testing.T) {
	row, _ := problem.Lookup(problem.BackupRestoreFailed)
	done := epoch.Add(time.Minute)
	for _, st := range []backup.OperationState{backup.OperationStaged, backup.OperationRestartRequested, backup.OperationInstalling,
		backup.OperationVerifying, backup.OperationCompleted, backup.OperationRollingBack, backup.OperationRolledBack, backup.OperationFailed} {
		d := operationDTO(backup.Operation{ID: opID, BackupName: snapshot, Status: st, RestorePoint: "rp", RequestedAt: epoch,
			UpdatedAt: done, CompletedAt: &done})
		named := st == backup.OperationFailed || st == backup.OperationRolledBack
		if (d.Problem != nil) != named {
			t.Errorf("%s: problem %+v", st, d.Problem)
			continue
		}
		if named && (d.Problem.Type != row.Type || d.Problem.Instance != problem.StableInstance(problem.BackupRestoreFailed, opID) || d.Problem.Retryable) {
			t.Errorf("%s: problem %+v", st, d.Problem)
		}
		if d.Status != string(st) || d.RestorePoint != "rp" || d.CompletedAt == nil || d.ID != opID {
			t.Errorf("%s: %+v", st, d)
		}
	}
}

func TestDownloadNamesTheAttachment(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, snapshot)
	if err := os.WriteFile(file, []byte("snapshot-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := do(newHandler(t, &fakeOps{path: file}), "GET", base+"/backups/"+snapshot+"/download", "admin")
	if rec.Code != 200 || rec.Body.String() != "snapshot-bytes" ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="`+snapshot+`"` {
		t.Errorf("%d %q %q", rec.Code, rec.Body, rec.Header().Get("Content-Disposition"))
	}
}

func TestAttachmentDisposition(t *testing.T) {
	for in, want := range map[string]string{
		"a.sqlite3":   `attachment; filename="a.sqlite3"`,
		`a"b\c`:       `attachment; filename="a\"b\\c"`,
		"é.sqlite3":   `attachment; filename*=UTF-8''%C3%A9.sqlite3`,
		"a b.sqlite3": `attachment; filename="a b.sqlite3"`,
	} {
		if got := attachmentDisposition(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
