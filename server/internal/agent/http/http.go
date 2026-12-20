// Package http is the HTTP edge of the agent service: the seventeen
// operations of the signed-in user's assistant (runs, refs, effects, pins),
// registered through huma as the old server registered them (DESIGN 9.1;
// legacy: server/internal/api/agent), and the chat stream loop, the only
// writer of agent-chat-stream (DESIGN 9.5).
package http

import (
	"errors"
	nethttp "net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/agent/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

var tags = []string{"agent"}

var (
	invalid      = httpapi.Problem{Status: nethttp.StatusBadRequest, Description: "Invalid request"}
	unauthorized = httpapi.Problem{Status: nethttp.StatusUnauthorized, Description: "Unauthorized"}
	internal     = httpapi.Problem{Status: nethttp.StatusInternalServerError, Description: "Internal server error"}
	pinNotFound  = httpapi.Problem{Status: nethttp.StatusNotFound, Description: "Pin not found"}
	refNotFound  = httpapi.Problem{Status: nethttp.StatusNotFound, Description: "Ref not found"}
)

func documented(status int) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: nethttp.StatusText(status)}
}

var errNoPrincipal = errors.New("authentication required")

func userOf(c *httpapi.Call) (owner.UserID, error) {
	if c.Principal == nil {
		return 0, problem.Refuse(problem.AboutUnauthorized, errNoPrincipal)
	}
	return c.Principal.User, nil
}

// refusal maps the service's refusals to the old about:blank answers
// (legacy: agent.go:316-322); any other error is a 500.
func refusal(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ops.ErrBadRequest):
		return problem.Refuse(problem.AboutBadRequest, err)
	case errors.Is(err, ops.ErrNotFound):
		return problem.Refuse(problem.AboutNotFound, err)
	}
	return err
}

func notFound(err error) error { return problem.Refuse(problem.AboutNotFound, err) }

// Register adds the seventeen operations to api, in the old order: runs,
// refs, pins (legacy: agent.go:70-74).
func Register(api *httpapi.API, svc *ops.Service, clk clock.Clock) {
	h := handlers{svc: svc, clock: clk}
	h.registerRuns(api)
	h.registerRefs(api)
	h.registerPins(api)
}

type handlers struct {
	svc   *ops.Service
	clock clock.Clock
}

// ---- runs ----

type chatInput struct{ Body AgentChatRequest }
type resumeInput struct{ Body AgentResumeRequest }
type cancelInput struct{ Body AgentCancelRequest }
type cancelOutput struct{ Body AgentCancelResponse }
type effectInput struct {
	ID       string `path:"id" doc:"Effect ID"`
	ThreadID string `query:"thread_id" required:"true" doc:"Thread that owns the effect"`
}
type effectOutput struct{ Body AgentEffectStatusResponse }
type toolsInput struct {
	Mode string `query:"mode" doc:"Quick-action mode: review, organize, analyze, or curate; an empty or unknown mode returns the full toolset"`
}
type toolsOutput struct {
	Body httpapi.List[ToolInfoResponse]
}

func (h handlers) registerRuns(api *httpapi.API) {
	httpapi.Register[chatInput, huma.StreamResponse](api, httpapi.Operation{
		Method: nethttp.MethodPost, Path: "/api/v1/agent/chat", Summary: "Chat with Agent",
		Description: "Send a query to agent and receive streaming responses via SSE. Manages conversation threads.",
		Tags:        tags, Access: httpapi.Write, Success: "SSE stream", Stream: []string{"text/event-stream"},
		Problems: []httpapi.Problem{invalid, unauthorized,
			{Status: nethttp.StatusNotFound, Description: "An attached Asset is not the caller's"}, internal},
	}, h.chat)
	httpapi.Register[resumeInput, huma.StreamResponse](api, httpapi.Operation{
		Method: nethttp.MethodPost, Path: "/api/v1/agent/chat/resume", Summary: "Resume Agent Chat",
		Description: "Resume a conversation from an interrupt point (e.g., user confirmation for a tool call)",
		Tags:        tags, Access: httpapi.Write, Success: "SSE stream", Stream: []string{"text/event-stream"},
		Problems: []httpapi.Problem{invalid, unauthorized, {Status: nethttp.StatusNotFound, Description: "Missing or stale confirmation"}, internal},
	}, h.resume)
	httpapi.Register[cancelInput, cancelOutput](api, httpapi.Operation{
		Method: nethttp.MethodPost, Path: "/api/v1/agent/chat/cancel", Summary: "Cancel Agent Chat",
		Description: "Terminate exactly one run of the signed-in user. Missing, stale, and cross-user runs are all not found.",
		Tags:        tags, Access: httpapi.Write,
		Problems: []httpapi.Problem{documented(nethttp.StatusBadRequest), documented(nethttp.StatusUnauthorized), documented(nethttp.StatusNotFound)},
	}, h.cancel)
	httpapi.Register[effectInput, effectOutput](api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/agent/effects/{id}", Summary: "Get Agent Effect Status",
		Description: "Reconcile one confirmation-gated mutation after a stream failure. Missing, expired, and cross-scope effects are all not found.",
		Tags:        tags, Access: httpapi.Read,
		Problems: []httpapi.Problem{documented(nethttp.StatusBadRequest), documented(nethttp.StatusUnauthorized), documented(nethttp.StatusNotFound)},
	}, h.effect)
	httpapi.Register[toolsInput, toolsOutput](api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/agent/tools", Summary: "Get Available Tools",
		Description: "Get the agent tools visible in the given quick-action mode. An empty or unknown mode returns the full toolset.",
		Tags:        tags, Access: httpapi.Read,
	}, h.tools)
}

func (h handlers) chat(c *httpapi.Call, in *chatInput) (*huma.StreamResponse, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	b := in.Body
	req := ops.ChatRequest{Thread: b.ThreadID, Mode: b.Mode, Query: b.Query}
	for _, it := range b.Context {
		req.Context = append(req.Context, ops.ContextItem(it))
	}
	for _, m := range b.Mentions {
		req.Mentions = append(req.Mentions, ops.MentionItem(m))
	}
	ss, err := h.svc.Chat(c.Deadline(wait.WriteForeground), user, req)
	if err != nil {
		return nil, refusal(err)
	}
	return h.stream(ss), nil
}

func (h handlers) resume(c *httpapi.Call, in *resumeInput) (*huma.StreamResponse, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	ss, err := h.svc.Resume(c.Deadline(wait.WriteForeground), user, in.Body.ThreadID, in.Body.Targets)
	if err != nil {
		return nil, refusal(err)
	}
	return h.stream(ss), nil
}

func (h handlers) cancel(c *httpapi.Call, in *cancelInput) (*cancelOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	ans, err := h.svc.Cancel(c.Deadline(wait.WriteForeground), user, in.Body.ThreadID, in.Body.RunID)
	if err != nil {
		return nil, notFound(err)
	}
	return &cancelOutput{Body: AgentCancelResponse{ThreadID: in.Body.ThreadID, RunID: in.Body.RunID, Status: ans.Status}}, nil
}

func (h handlers) effect(c *httpapi.Call, in *effectInput) (*effectOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	thread := strings.TrimSpace(in.ThreadID)
	if thread == "" {
		return nil, problem.Refuse(problem.AboutBadRequest, errors.New("thread_id is required"))
	}
	eid, err := id.Parse(in.ID)
	if err != nil {
		return nil, notFound(err)
	}
	st, err := ops.Effect(c.Read.Reader, c.Deadline(wait.ReadSnapshot), user, thread, eid.String())
	if err != nil {
		return nil, notFound(err)
	}
	out := AgentEffectStatusResponse{EffectID: eid.String(), Status: st.Status}
	if st.Receipt.Message != "" || st.Receipt.Status == "rejected" || st.Status == "committed" {
		out.Receipt = receiptDTO(st.Receipt)
	}
	return &effectOutput{Body: out}, nil
}

func (h handlers) tools(_ *httpapi.Call, in *toolsInput) (*toolsOutput, error) {
	infos := h.svc.Tools(in.Mode)
	out := make(httpapi.List[ToolInfoResponse], 0, len(infos))
	for _, t := range infos {
		out = append(out, ToolInfoResponse{Name: t.Name, Desc: t.Desc})
	}
	return &toolsOutput{Body: out}, nil
}

// ---- refs ----

type refInput struct {
	ID       string `path:"id" doc:"Ref ID"`
	ThreadID string `query:"thread_id" doc:"Thread (conversation) the ref belongs to"`
}
type refOutput struct{ Body AgentRefDTO }

// Page is one hydration page request (legacy: refs.go:36-40).
type Page struct {
	Limit  int `query:"limit" default:"50" doc:"Page size (default 50, max 200)"`
	Offset int `query:"offset" default:"0" doc:"Page offset (default 0)"`
}
type refAssetsInput struct {
	ID       string `path:"id" doc:"Ref ID"`
	ThreadID string `query:"thread_id" doc:"Thread (conversation) the ref belongs to"`
	Page
}
type assetsPageOutput struct{ Body AgentRefAssetsDTO }
type refMusicInput struct {
	ID       string `path:"id" doc:"Ref ID"`
	ThreadID string `query:"thread_id" doc:"Thread ID"`
}
type musicOutput struct{ Body AgentMusicRefDTO }

func (h handlers) registerRefs(api *httpapi.API) {
	httpapi.Register[refInput, refOutput](api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/agent/refs/{id}", Summary: "Get Agent Ref Metadata",
		Description: "Get metadata and facet summary for an agent ref. Refs are scoped to the requesting user and thread.",
		Tags:        tags, Access: httpapi.Read, Problems: []httpapi.Problem{unauthorized, refNotFound},
	}, h.ref)
	httpapi.Register[refAssetsInput, assetsPageOutput](api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/agent/refs/{id}/assets", Summary: "Get Agent Ref Assets",
		Description: "Get a page of assets for an agent ref, in snapshot order.",
		Tags:        tags, Access: httpapi.Read, Problems: []httpapi.Problem{unauthorized, refNotFound},
	}, h.refAssets)
	httpapi.Register[refMusicInput, musicOutput](api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/agent/refs/{id}/music", Summary: "Hydrate music selection",
		Tags: tags, Access: httpapi.Read, Problems: []httpapi.Problem{documented(nethttp.StatusNotFound)},
	}, h.refMusic)
}

func (h handlers) ref(c *httpapi.Call, in *refInput) (*refOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	dl := c.Deadline(wait.ReadSnapshot)
	r, err := h.svc.Ref(c.Read.Reader, dl, user, in.ThreadID, in.ID)
	if err != nil {
		return nil, notFound(err)
	}
	f, err := ops.RefFacets(c.Read.Reader, dl, user, r.AssetIDs)
	if err != nil {
		return nil, refusal(err)
	}
	return &refOutput{Body: AgentRefDTO{RefID: r.ID, Count: r.Count(), Truncated: r.Truncated, Op: r.Plan.Op,
		CreatedAt: r.CreatedAt, Facets: facetsDTO(f)}}, nil
}

func (h handlers) refAssets(c *httpapi.Call, in *refAssetsInput) (*assetsPageOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	dl := c.Deadline(wait.ReadSnapshot)
	r, err := h.svc.Ref(c.Read.Reader, dl, user, in.ThreadID, in.ID)
	if err != nil {
		return nil, notFound(err)
	}
	p, err := ops.SnapshotPage(c.Read.Reader, dl, user, r.AssetIDs, in.Limit, in.Offset)
	if err != nil {
		return nil, notFound(err)
	}
	return &assetsPageOutput{Body: pageDTO(p)}, nil
}

func (h handlers) refMusic(c *httpapi.Call, in *refMusicInput) (*musicOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	dl := c.Deadline(wait.ReadSnapshot)
	r, err := h.svc.Ref(c.Read.Reader, dl, user, in.ThreadID, in.ID)
	if err != nil {
		return nil, notFound(err)
	}
	rows, err := ops.RefMusic(c.Read.Reader, dl, user, r.AssetIDs)
	if err != nil {
		return nil, notFound(err)
	}
	tracks := make(httpapi.List[dto.MusicTrackDTO], 0, len(rows))
	for _, t := range rows {
		tracks = append(tracks, trackDTO(t, user))
	}
	return &musicOutput{Body: AgentMusicRefDTO{Tracks: tracks, Total: r.Count(), Truncated: r.Truncated}}, nil
}

// ---- pins ----

type createPinInput struct{ Body CreateAgentPinRequest }
type pinOutput struct{ Body AgentPinDTO }
type pinsOutput struct{ Body httpapi.List[AgentPinDTO] }
type pinInput struct {
	ID string `path:"id" doc:"Pin ID"`
}
type pinAssetsInput struct {
	ID string `path:"id" doc:"Pin ID"`
	Page
}
type pinQueryInput struct {
	ID   string `path:"id" doc:"Pin ID"`
	Body dto.AssetQueryRequestDTO
}
type pinQueryOutput struct{ Body dto.QueryAssetsResponseDTO }
type pinSearchInput struct {
	ID   string `path:"id" doc:"Pin ID"`
	Body dto.SearchAssetsRequestDTO
}
type pinSearchOutput struct{ Body dto.SearchAssetsResponseDTO }
type layoutInput struct{ Body UpdateAgentPinLayoutRequest }
type updatePinInput struct {
	ID   string `path:"id" doc:"Pin ID"`
	Body UpdateAgentPinRequest
}
type successOutput struct{ Body dto.SuccessResponse }

func (h handlers) registerPins(api *httpapi.API) {
	get, post, patch := nethttp.MethodGet, nethttp.MethodPost, nethttp.MethodPatch
	httpapi.Register[createPinInput, pinOutput](api, httpapi.Operation{
		Method: post, Path: "/api/v1/agent/pins", Summary: "Pin an Agent Ref",
		Description: "Copy a session ref into a durable board widget. Live mode replays the producing plan on hydration when replayable; otherwise the pin freezes the snapshot.",
		Tags:        tags, Access: httpapi.Write, Problems: []httpapi.Problem{invalid, unauthorized, refNotFound},
	}, h.createPin)
	httpapi.Register[struct{}, pinsOutput](api, httpapi.Operation{
		Method: get, Path: "/api/v1/agent/pins", Summary: "List Agent Pins",
		Description: "List all pinned widgets for the current user, in creation order.",
		Tags:        tags, Access: httpapi.Read, Problems: []httpapi.Problem{unauthorized},
	}, h.listPins)
	httpapi.Register[layoutInput, successOutput](api, httpapi.Operation{
		Method: patch, Path: "/api/v1/agent/pins/layout", Summary: "Update Agent Pin Layout",
		Description: "Persist the board grid placement for one or more pins. An entry whose pin_id is not a UUID is skipped.",
		Tags:        tags, Access: httpapi.Write, Problems: []httpapi.Problem{invalid, unauthorized},
	}, h.layout)
	httpapi.Register[pinInput, pinOutput](api, httpapi.Operation{
		Method: get, Path: "/api/v1/agent/pins/{id}", Summary: "Get Agent Pin Metadata",
		Description: "Get metadata and facet summary for a pinned widget. Frozen pins serve the stored snapshot; live pins replay their plan before facets are computed.",
		Tags:        tags, Access: httpapi.Write, Problems: []httpapi.Problem{unauthorized, pinNotFound},
	}, h.getPin)
	httpapi.Register[pinAssetsInput, assetsPageOutput](api, httpapi.Operation{
		Method: get, Path: "/api/v1/agent/pins/{id}/assets", Summary: "Get Agent Pin Assets",
		Description: "Get a page of assets for a pinned widget. Frozen pins serve the stored snapshot; live pins replay their plan.",
		Tags:        tags, Access: httpapi.Write, Problems: []httpapi.Problem{unauthorized, pinNotFound},
	}, h.pinAssets)
	httpapi.Register[pinQueryInput, pinQueryOutput](api, httpapi.Operation{
		Method: post, Path: "/api/v1/agent/pins/{id}/assets/list", Summary: "Query Agent Pin Assets",
		Description: "Query a pinned widget with the same list/filter/sort semantics as the assets gallery. Snapshot-order hydration remains available through GET /agent/pins/{id}/assets. A limit outside 1–100 is 20 and a negative offset 0.",
		Tags:        tags, Access: httpapi.Write, Success: "Pin assets queried successfully",
		Problems: []httpapi.Problem{{Status: nethttp.StatusBadRequest, Description: "Invalid request parameters"}, unauthorized, pinNotFound,
			{Status: nethttp.StatusServiceUnavailable, Description: "Image Semantic Analysis unavailable"}, internal},
	}, h.queryPin)
	httpapi.Register[pinSearchInput, pinSearchOutput](api, httpapi.Operation{
		Method: post, Path: "/api/v1/agent/pins/{id}/assets/search", Summary: "Search Agent Pin Assets",
		Description: "Search a pinned widget with optional top results enhancement and filename fallback, constrained to the pin's asset set. A limit outside 1–100 is 20 and a negative offset 0.",
		Tags:        tags, Access: httpapi.Write, Success: "Pin assets searched successfully",
		Problems: []httpapi.Problem{{Status: nethttp.StatusBadRequest, Description: "Invalid request parameters"}, unauthorized, pinNotFound, internal},
	}, h.searchPin)
	httpapi.Register[updatePinInput, successOutput](api, httpapi.Operation{
		Method: patch, Path: "/api/v1/agent/pins/{id}", Summary: "Update Agent Pin",
		Description: "Patch one pinned widget. Send title to rename it, widget to switch which view it renders through; both are optional.",
		Tags:        tags, Access: httpapi.Write, Problems: []httpapi.Problem{invalid, unauthorized, pinNotFound},
	}, h.patchPin)
	httpapi.Register[pinInput, successOutput](api, httpapi.Operation{
		Method: nethttp.MethodDelete, Path: "/api/v1/agent/pins/{id}", Summary: "Delete Agent Pin",
		Description: "Remove a pinned widget from the board.",
		Tags:        tags, Access: httpapi.Write, Problems: []httpapi.Problem{unauthorized, pinNotFound},
	}, h.deletePin)
}

func (h handlers) createPin(c *httpapi.Call, in *createPinInput) (*pinOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	b := in.Body
	n := ops.NewPin{Thread: b.ThreadID, Ref: b.RefID, Title: b.Title, Widget: b.Widget, Mode: b.Mode}
	if b.Layout != nil {
		n.Layout = &agent.Layout{X: b.Layout.X, Y: b.Layout.Y, W: b.Layout.W, H: b.Layout.H}
	}
	pin, err := h.svc.CreatePin(c.Deadline(wait.WriteForeground), user, n)
	if err != nil {
		return nil, refusal(err)
	}
	return &pinOutput{Body: pinDTO(pin)}, nil
}

func (h handlers) listPins(c *httpapi.Call, _ *struct{}) (*pinsOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	rows, err := ops.Pins(c.Read.Reader, c.Deadline(wait.ReadSnapshot), user)
	if err != nil {
		return nil, err
	}
	out := make(httpapi.List[AgentPinDTO], 0, len(rows))
	for _, p := range rows {
		out = append(out, pinDTO(p))
	}
	return &pinsOutput{Body: out}, nil
}

func (h handlers) layout(c *httpapi.Call, in *layoutInput) (*successOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	items := make([]ops.LayoutItem, 0, len(in.Body.Layouts))
	for _, it := range in.Body.Layouts {
		items = append(items, ops.LayoutItem{Pin: it.PinID, Layout: agent.Layout{X: it.X, Y: it.Y, W: it.W, H: it.H}})
	}
	if err := h.svc.UpdateLayouts(c.Deadline(wait.WriteForeground), user, items); err != nil {
		return nil, err
	}
	return &successOutput{Body: dto.SuccessResponse{Message: "Pin layout updated"}}, nil
}

// getPin is GET /agent/pins/{id}: a Write route (read-writes.tsv), since a
// live replay that answered writes its instant on the pin (amendment 551).
func (h handlers) getPin(c *httpapi.Call, in *pinInput) (*pinOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	dl := c.Deadline(wait.SearchRequest)
	hy, err := h.svc.Pin(dl, user, in.ID)
	if err != nil {
		return nil, notFound(err)
	}
	f, err := ops.RefFacets(h.svc.Reader(), dl, user, hy.IDs)
	if err != nil {
		return nil, refusal(err)
	}
	out := pinDTO(hy.Pin)
	out.Count = len(hy.IDs)
	out.Facets = facetsDTO(f)
	out.HydrationSource, out.FallbackReason = hy.Source, hy.Fallback
	out.LastSuccessfulRefreshAt = nil
	if !hy.LastRefresh.IsZero() {
		t := hy.LastRefresh.UTC()
		out.LastSuccessfulRefreshAt = &t
	}
	return &pinOutput{Body: out}, nil
}

// pinAssets is GET /agent/pins/{id}/assets, a Write route as getPin.
func (h handlers) pinAssets(c *httpapi.Call, in *pinAssetsInput) (*assetsPageOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	dl := c.Deadline(wait.SearchRequest)
	hy, err := h.svc.Pin(dl, user, in.ID)
	if err != nil {
		return nil, notFound(err)
	}
	p, err := ops.SnapshotPage(h.svc.Reader(), dl, user, hy.IDs, in.Limit, in.Offset)
	if err != nil {
		return nil, notFound(err)
	}
	return &assetsPageOutput{Body: pageDTO(p)}, nil
}

func (h handlers) patchPin(c *httpapi.Call, in *updatePinInput) (*successOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	if err := h.svc.PatchPin(c.Deadline(wait.WriteForeground), user, in.ID, in.Body.Title, in.Body.Widget); err != nil {
		return nil, refusal(err)
	}
	return &successOutput{Body: dto.SuccessResponse{Message: "Pin updated"}}, nil
}

func (h handlers) deletePin(c *httpapi.Call, in *pinInput) (*successOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	if err := h.svc.DeletePin(c.Deadline(wait.WriteForeground), user, in.ID); err != nil {
		return nil, refusal(err)
	}
	return &successOutput{Body: dto.SuccessResponse{Message: "Pin deleted"}}, nil
}
