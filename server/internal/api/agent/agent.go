package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"server/internal/agent/core"
	"server/internal/agent/inject"
	"server/internal/agent/pins"
	"server/internal/agent/ref"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"

	"github.com/cloudwego/eino/adk"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Deps are what the Agent operations call. They are used only when a
// request arrives, so the spec export registers with a zero Deps.
type Deps struct {
	Agent core.AgentService
	// Refs dereferences a session ref within its (user, thread) scope.
	Refs      ref.Store
	Libraries *core.AuthorizedLibraryFactory
	Pins      *pins.Service
	// Assets queries and searches inside a pin; without it those two
	// operations are a 500.
	Assets assets.Service
}

// guards are the guards of the agent group, in order.
var guards = []httpx.Guard{httpx.Initialized, httpx.Auth}

// runtimeGuards add the Agent provider gate for the operations that run
// the Agent.
var runtimeGuards = []httpx.Guard{httpx.Initialized, httpx.Auth, httpx.AgentAvailable}

var (
	invalid      = httpx.Problem{Status: http.StatusBadRequest, Description: "Invalid request"}
	unauthorized = httpx.Problem{Status: http.StatusUnauthorized, Description: "Unauthorized"}
	internal     = httpx.Problem{Status: http.StatusInternalServerError, Description: "Internal server error"}
)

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

type toolsOutput struct{ Body []ToolInfoResponse }

// Register adds the Agent operations to api: the run stream and its
// commands, the tool list, session refs, and the pins.
func Register(api huma.API, deps Deps) {
	registerRuns(api, deps)
	registerRefs(api, deps)
	registerPins(api, deps)
}

func registerRuns(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/agent/chat",
		Summary:     "Chat with Agent",
		Description: "Send a query to agent and receive streaming responses via SSE. Manages conversation threads.",
		Tags:        []string{"agent"},
		Guards:      runtimeGuards,
		Success:     "SSE stream",
		Stream:      []string{"text/event-stream"},
		Problems:    []httpx.Problem{invalid, unauthorized, internal},
	}, func(ctx context.Context, input *chatInput) (*huma.StreamResponse, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		userID := int32(user.UserID)
		request := input.Body
		threadID := request.ThreadID
		if threadID == "" {
			threadID = uuid.NewString()
		}

		sideChannel := make(chan *core.SideChannelEvent, 100)
		contextJSON, err := json.Marshal(request.Context)
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		mentionsJSON, err := json.Marshal(request.Mentions)
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		if _, err := deps.Agent.EnsureThread(ctx, userID, threadID, request.Mode, core.ThreadBindings{
			Context: contextJSON, Mentions: mentionsJSON,
		}); err != nil {
			return nil, badRequest(ctx, err)
		}

		prepared, err := inject.Prepare(ctx, inject.Dependencies{
			Library:  deps.Libraries.ForUser(userID),
			RefStore: deps.Refs,
			Pins:     deps.Pins,
			UserID:   userID,
			ThreadID: threadID,
		}, request.Context, request.Mentions)
		if err != nil {
			return nil, err
		}

		run, err := deps.Agent.AskAgent(ctx, userID, threadID, request.Query, prepared.SyntheticData, sideChannel)
		if err != nil {
			return nil, err
		}
		info := map[string]any{"thread_id": threadID, "run_id": run.RunID.String()}
		if len(prepared.DroppedMentions) > 0 {
			info["dropped_mentions"] = prepared.DroppedMentions
		}
		return runStream(deps.Agent, userID, run, info, sideChannel), nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/agent/chat/resume",
		Summary:     "Resume Agent Chat",
		Description: "Resume a conversation from an interrupt point (e.g., user confirmation for a tool call)",
		Tags:        []string{"agent"},
		Guards:      runtimeGuards,
		Success:     "SSE stream",
		Stream:      []string{"text/event-stream"},
		Problems: []httpx.Problem{
			invalid, unauthorized,
			{Status: http.StatusNotFound, Description: "Missing or stale confirmation"},
			internal,
		},
	}, func(ctx context.Context, input *resumeInput) (*huma.StreamResponse, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		userID := int32(user.UserID)
		request := input.Body
		sideChannel := make(chan *core.SideChannelEvent, 100)
		run, err := deps.Agent.ResumeAgent(ctx, userID, request.ThreadID, &adk.ResumeParams{Targets: request.Targets}, sideChannel)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		if err != nil {
			return nil, err
		}
		info := map[string]string{"thread_id": request.ThreadID, "run_id": run.RunID.String()}
		return runStream(deps.Agent, userID, run, info, sideChannel), nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/agent/chat/cancel",
		Summary:     "Cancel Agent Chat",
		Description: "Terminate exactly one run of the signed-in user. Missing, stale, and cross-user runs are all not found.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest), documented(http.StatusUnauthorized), documented(http.StatusNotFound),
		},
	}, func(ctx context.Context, input *cancelInput) (*cancelOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		request := input.Body
		runID, err := uuid.Parse(request.RunID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		status, err := deps.Agent.CancelRun(ctx, int32(user.UserID), request.ThreadID, runID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		return &cancelOutput{Body: AgentCancelResponse{ThreadID: request.ThreadID, RunID: request.RunID, Status: status}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/agent/effects/{id}",
		Summary:     "Get Agent Effect Status",
		Description: "Reconcile one confirmation-gated mutation after a stream failure. Missing, expired, and cross-scope effects are all not found.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest), documented(http.StatusUnauthorized), documented(http.StatusNotFound),
		},
	}, func(ctx context.Context, input *effectInput) (*effectOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		threadID := strings.TrimSpace(input.ThreadID)
		if threadID == "" {
			return nil, badRequest(ctx, errors.New("thread_id is required"))
		}
		effectID, err := uuid.Parse(input.ID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		receipt, status, err := deps.Agent.GetEffectReceipt(ctx, int32(user.UserID), threadID, effectID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		response := AgentEffectStatusResponse{EffectID: effectID.String(), Status: status}
		if receipt.Message != "" || receipt.Status == "rejected" || status == "committed" {
			response.Receipt = &receipt
		}
		return &effectOutput{Body: response}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/agent/tools",
		Summary:     "Get Available Tools",
		Description: "Get the agent tools visible in the given quick-action mode. An empty or unknown mode returns the full toolset.",
		Tags:        []string{"agent"},
		Guards:      guards,
	}, func(ctx context.Context, input *toolsInput) (*toolsOutput, error) {
		tools := deps.Agent.GetToolsByMode(input.Mode)
		result := make([]ToolInfoResponse, 0, len(tools))
		for _, tool := range tools {
			info := ToolInfoResponse{Name: tool.Name, Desc: tool.Desc}
			if len(tool.Extra) > 0 {
				info.Extra = tool.Extra
			}
			result = append(result, info)
		}
		return &toolsOutput{Body: result}, nil
	})
}

// documented is a Problem described by its status text.
func documented(status int) httpx.Problem {
	return httpx.Problem{Status: status, Description: http.StatusText(status)}
}

func badRequest(ctx context.Context, err error) error {
	return httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
}

func notFound(ctx context.Context, err error) error {
	return httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
}
