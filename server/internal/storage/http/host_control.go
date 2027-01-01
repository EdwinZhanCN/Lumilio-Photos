package http

import (
	"errors"
	"fmt"
	nethttp "net/http"
	"path/filepath"
	"strconv"
	"time"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
)

// HostControl is what the host interface asks of the native tasks; the
// production value is *ops.Hosts.
type HostControl interface {
	AwaitChange(dl wait.Deadline, seen uint64) (uint64, error)
	Waiting(dl wait.Deadline) ([]ops.WaitingTask, error)
	Execute(dl wait.Deadline, in ops.ExecuteInput) (storage.HostAction, error)
	Cancel(dl wait.Deadline, actionID string, by storage.HostCaller) (storage.HostAction, error)
}

var _ HostControl = (*ops.Hosts)(nil)

// hostTask is a task as the host sees it: what to ask the person at this
// computer, and the nonce that executes it.
type hostTask struct {
	ID        string    `json:"id"`
	RequestID string    `json:"request_id"`
	Nonce     string    `json:"nonce"`
	Kind      string    `json:"kind"`
	Actor     string    `json:"actor"`
	Name      string    `json:"name"`
	Target    string    `json:"target"`
	ExpiresAt time.Time `json:"expires_at"`
}

type hostTasks struct {
	Version uint64     `json:"version"`
	Tasks   []hostTask `json:"tasks"`
}

type hostExecute struct {
	Nonce string `json:"nonce"`
	Path  string `json:"path"`
}

type hostOutcome struct {
	Status string `json:"status"`
}

// HostRoutes are the native tasks on the host interface: the only place the
// picked folder's path and a task's nonce cross HTTP.
//
//	GET  /storage/tasks?after=N          the tasks that wait for a folder, oldest first
//	POST /storage/tasks/{id}/execute     runs a task on the folder picked for it
//	POST /storage/tasks/{id}/cancel      nobody picks a folder for it
//
// The list answers at once unless `after` is the version it was last read at;
// then it waits for a change, or answers the same list after wait.HostPoll, or
// 204 when the server stops.
func HostRoutes(ctl HostControl) []httpapi.HostRoute {
	return []httpapi.HostRoute{
		{Method: nethttp.MethodGet, Path: "/storage/tasks", Waits: true, Handle: func(c *httpapi.Call) (any, error) { return hostList(ctl, c) }},
		{Method: nethttp.MethodPost, Path: "/storage/tasks/{id}/execute", Handle: func(c *httpapi.Call) (any, error) { return hostRun(ctl, c) }},
		{Method: nethttp.MethodPost, Path: "/storage/tasks/{id}/cancel", Handle: func(c *httpapi.Call) (any, error) { return hostCancel(ctl, c) }},
	}
}

func hostList(ctl HostControl, c *httpapi.Call) (any, error) {
	var after uint64
	if raw := c.R.URL.Query().Get("after"); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return nil, httpapi.BadRequest(fmt.Errorf("after: %w", err))
		}
		after = n
	}
	version, err := ctl.AwaitChange(c.Deadline(wait.HostPoll), after)
	if errors.Is(err, wait.ErrCancelled) {
		return nil, nil // the server stops, or the host has gone
	}
	if err != nil {
		return nil, err
	}
	waiting, err := ctl.Waiting(c.Deadline(wait.ReadSnapshot))
	if err != nil {
		return nil, err
	}
	out := hostTasks{Version: version, Tasks: make([]hostTask, 0, len(waiting))}
	for _, t := range waiting {
		out.Tasks = append(out.Tasks, hostTask{
			ID: t.Action.ActionID, RequestID: t.Action.RequestID, Nonce: t.Action.Nonce, Kind: string(t.Action.Kind),
			Actor: t.Names.Actor, Name: t.Action.Summary.Name, Target: t.Names.Target, ExpiresAt: t.Action.ExpiresAt,
		})
	}
	return out, nil
}

// hostRun answers how the task stands after the run: a run that failed or
// stopped at a review is an outcome, which the administrator who asked reads
// from the task.
func hostRun(ctl HostControl, c *httpapi.Call) (any, error) {
	aid, err := parseID(c.R.PathValue("id"))
	if err != nil {
		return nil, err
	}
	var in hostExecute
	if err := httpapi.DecodeHost(c, &in); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(in.Path) {
		return nil, httpapi.BadRequest(errors.New("path must be absolute"))
	}
	a, err := ctl.Execute(c.Deadline(wait.Lease), ops.ExecuteInput{ActionID: aid.String(), Nonce: in.Nonce, SelectedPath: in.Path})
	if err != nil && a.ActionID == "" {
		return nil, hostRefusal(err)
	}
	return hostOutcome{Status: a.State.Status()}, nil
}

func hostCancel(ctl HostControl, c *httpapi.Call) (any, error) {
	aid, err := parseID(c.R.PathValue("id"))
	if err != nil {
		return nil, err
	}
	a, err := ctl.Cancel(c.Deadline(wait.Lease), aid.String(), storage.DesktopCaller())
	if err != nil {
		return nil, hostRefusal(err)
	}
	return hostOutcome{Status: a.State.Status()}, nil
}

func hostRefusal(err error) error {
	var review *storage.RiskConfirmationError
	switch {
	case errors.As(err, &review): // stopped at a review, which the administrator answers
		return problem.Refuse(problem.AboutConflict, err)
	case errors.Is(err, storage.ErrHostActionNotFound):
		return problem.Refuse(problem.AboutNotFound, err)
	case errors.Is(err, storage.ErrHostActionNonceInvalid):
		return problem.Refuse(problem.AboutForbidden, err)
	case errors.Is(err, storage.ErrHostActionNotPending):
		return problem.Refuse(problem.AboutConflict, err)
	case errors.Is(err, storage.ErrHostActionInvalid):
		return httpapi.BadRequest(err)
	}
	return err
}
