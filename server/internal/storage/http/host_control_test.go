package http

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	nethttp "net/http"
	"net/http/httptest"
	"path/filepath"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	"lumilio.dev/server/internal/storage/ops"
)

type fakeControl struct {
	seen     uint64
	waiting  []ops.WaitingTask
	executed ops.ExecuteInput
	cancel   string
	by       storage.HostCaller
	answer   storage.HostAction
	err      error
}

func (f *fakeControl) AwaitChange(_ wait.Deadline, seen uint64) (uint64, error) {
	f.seen = seen
	return 8, f.err
}
func (f *fakeControl) Waiting(wait.Deadline) ([]ops.WaitingTask, error) { return f.waiting, nil }
func (f *fakeControl) Execute(_ wait.Deadline, in ops.ExecuteInput) (storage.HostAction, error) {
	f.executed = in
	return f.answer, f.err
}
func (f *fakeControl) Cancel(_ wait.Deadline, aid string, by storage.HostCaller) (storage.HostAction, error) {
	f.cancel, f.by = aid, by
	return f.answer, f.err
}

func control(t *testing.T, ctl HostControl, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	token := strings.Repeat("t", 32)
	h, err := httpapi.Bind(httpapi.Config{
		Origin: httpapi.OriginPolicy{
			Resolve:     func(httpapi.Facts) (httpapi.Origin, error) { return httpapi.Origin{}, nil },
			Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return nil },
			Normalize:   func(s string) (string, error) { return s, nil },
			CORSAllowed: func(string) bool { return false },
		},
		Clock: clock.NewFake(now), IDs: &id.Sequence{},
		Host: httpapi.HostInterface{Token: token, Routes: HostRoutes(ctl)},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	r := httptest.NewRequest(method, "/internal/v1/storage/tasks"+path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:4000"
	r.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestHostControlListsWhatWaits(t *testing.T) {
	ctl := &fakeControl{waiting: []ops.WaitingTask{{Action: task(storage.HostActionPending), Names: compose.HostActionNames{Actor: "Ann", Target: "Archive"}}}}
	rec := control(t, ctl, nethttp.MethodGet, "?after=7", "")
	want := fmt.Sprintf(`{"version":8,"tasks":[{"id":%q,"request_id":"req-1","nonce":"secret-nonce","kind":"open_repository","actor":"Ann","name":"External","target":"Archive","expires_at":%q}]}`,
		taskID, now.Add(time.Hour).Format(time.RFC3339Nano))
	if rec.Code != 200 || rec.Body.String() != want || ctl.seen != 7 {
		t.Errorf("%d %s (after %d), want %s", rec.Code, rec.Body, ctl.seen, want)
	}
	if rec := control(t, &fakeControl{}, nethttp.MethodGet, "", ""); rec.Code != 200 || rec.Body.String() != `{"version":8,"tasks":[]}` {
		t.Errorf("nothing waits: %d %s", rec.Code, rec.Body)
	}
	if rec := control(t, &fakeControl{}, nethttp.MethodGet, "?after=x", ""); rec.Code != 400 {
		t.Errorf("a bad version: %d", rec.Code)
	}
	if rec := control(t, &fakeControl{err: wait.ErrCancelled}, nethttp.MethodGet, "", ""); rec.Code != 204 {
		t.Errorf("the generation stops: %d", rec.Code)
	}
}

func TestHostControlExecutes(t *testing.T) {
	folder, err := filepath.Abs("/photos")
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"nonce":"n","path":%q}`, folder)
	failed := task(storage.HostActionFailed)
	for name, c := range map[string]struct {
		path, body string
		answer     storage.HostAction
		err        error
		status     int
		want       string
	}{
		"done":               {"/" + taskID, body, task(storage.HostActionSucceeded), nil, 200, `{"status":"succeeded"}`},
		"failed":             {"/" + taskID, body, failed, errors.New("cause"), 200, `{"status":"failed"}`},
		"at a review":        {"/" + taskID, body, task(storage.HostActionNeedsDecisionRisk), errors.New("cause"), 200, `{"status":"needs_decision"}`},
		"no such task":       {"/" + taskID, body, storage.HostAction{}, storage.ErrHostActionNotFound, 404, ""},
		"another nonce":      {"/" + taskID, body, storage.HostAction{}, storage.ErrHostActionNonceInvalid, 403, ""},
		"stopped already":    {"/" + taskID, body, storage.HostAction{}, &storage.RiskConfirmationError{Risks: []string{"removable_storage"}}, 409, ""},
		"no longer waiting":  {"/" + taskID, body, storage.HostAction{}, storage.ErrHostActionNotPending, 409, ""},
		"a fault":            {"/" + taskID, body, storage.HostAction{}, errors.New("cause"), 500, ""},
		"a relative path":    {"/" + taskID, `{"nonce":"n","path":"photos"}`, storage.HostAction{}, nil, 400, ""},
		"no path":            {"/" + taskID, `{"nonce":"n"}`, storage.HostAction{}, nil, 400, ""},
		"an id that is none": {"/x", body, storage.HostAction{}, nil, 400, ""},
	} {
		ctl := &fakeControl{answer: c.answer, err: c.err}
		rec := control(t, ctl, nethttp.MethodPost, c.path+"/execute", c.body)
		if rec.Code != c.status || (c.want != "" && rec.Body.String() != c.want) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if c.status == 200 && (ctl.executed.ActionID != taskID || ctl.executed.Nonce != "n" || ctl.executed.SelectedPath != folder) {
			t.Errorf("%s: executed %+v", name, ctl.executed)
		}
		if c.status == 400 && ctl.executed.ActionID != "" {
			t.Errorf("%s reached the service", name)
		}
	}
}

func TestHostControlCancelsAsTheDesktop(t *testing.T) {
	ctl := &fakeControl{answer: task(storage.HostActionCancelled)}
	if rec := control(t, ctl, nethttp.MethodPost, "/"+taskID+"/cancel", ""); rec.Code != 200 || rec.Body.String() != `{"status":"cancelled"}` {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if ctl.cancel != taskID || !ctl.by.Desktop() {
		t.Errorf("cancelled %s by %+v", ctl.cancel, ctl.by)
	}
	if rec := control(t, &fakeControl{err: storage.ErrHostActionNotPending}, nethttp.MethodPost, "/"+taskID+"/cancel", ""); rec.Code != 409 {
		t.Errorf("no longer waiting: %d", rec.Code)
	}
}
