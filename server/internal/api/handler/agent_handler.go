package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"server/internal/agent/core"
	"server/internal/agent/inject"
	"server/internal/agent/pins"
	"server/internal/agent/ref"
	"server/internal/api"
	"server/internal/api/dto"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/catalog/catalogtx"

	"github.com/cloudwego/eino/adk"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	refAssetsDefaultLimit = 50
	refAssetsMaxLimit     = 200
)

// AgentHandler handles agent-related HTTP requests
type AgentHandler struct {
	agentService core.AgentService
	refStore     ref.Store
	libraries    *core.AuthorizedLibraryFactory
	pins         *pins.Service
	assetService assets.Service
}

// NewAgentHandler creates a new agent handler
func NewAgentHandler(agentService core.AgentService, refStore ref.Store, libraries *core.AuthorizedLibraryFactory, pinService *pins.Service, assetService assets.Service) *AgentHandler {
	return &AgentHandler{
		agentService: agentService,
		refStore:     refStore,
		libraries:    libraries,
		pins:         pinService,
		assetService: assetService,
	}
}

// AgentChatRequest represents request body for agent chat
type AgentChatRequest struct {
	ThreadID string               `json:"thread_id,omitempty"`
	Query    string               `json:"query" binding:"required"`
	Mode     string               `json:"mode" binding:"required,oneof=free review organize analyze curate" enums:"free,review,organize,analyze,curate" enum:"free,review,organize,analyze,curate"`
	Context  []inject.ContextItem `json:"context,omitempty"`
	Mentions []inject.MentionItem `json:"mentions,omitempty"`
}

type AgentCancelRequest struct {
	ThreadID string `json:"thread_id" binding:"required"`
	RunID    string `json:"run_id" binding:"required,uuid"`
}

type AgentCancelResponse struct {
	ThreadID string `json:"thread_id"`
	RunID    string `json:"run_id"`
	Status   string `json:"status" enums:"cancel_requested,cancelled,completed,failed" enum:"cancel_requested,cancelled,completed,failed"`
}

// AgentEffectStatusResponse lets the UI reconcile a confirmation after an SSE
// disconnect. A terminal receipt remains queryable for a bounded retention
// window and is scoped to the authenticated user and exact thread.
type AgentEffectStatusResponse struct {
	EffectID string              `json:"effect_id"`
	Status   string              `json:"status" enums:"pending,committed,rejected,cancelled,failed" enum:"pending,committed,rejected,cancelled,failed"`
	Receipt  *core.EffectReceipt `json:"receipt,omitempty"`
}

// AgentResumeRequest represents request body for resuming agent chat
type AgentResumeRequest struct {
	ThreadID string         `json:"thread_id" binding:"required"`
	Targets  map[string]any `json:"targets" binding:"required"`
}

// Chat handles agent chat requests with SSE streaming
// @Summary Chat with Agent
// @Description Send a query to agent and receive streaming responses via SSE. Manages conversation threads.
// @Tags agent
// @Accept json
// @Produce text/event-stream
// @Param request body AgentChatRequest true "Chat request"
// @Success 200 {string} string "SSE stream"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/agent/chat [post]
func (h *AgentHandler) Chat(c *gin.Context) {
	var req AgentChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}

	// 管理会话 ID
	threadID := req.ThreadID
	if threadID == "" {
		threadID = uuid.NewString()
	}

	// 创建工具侧信道
	sideChannel := make(chan *core.SideChannelEvent, 100)
	contextJSON, err := json.Marshal(req.Context)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	mentionsJSON, err := json.Marshal(req.Mentions)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	if _, err := h.agentService.EnsureThread(c.Request.Context(), int32(user.UserID), threadID, req.Mode, core.ThreadBindings{
		Context: contextJSON, Mentions: mentionsJSON,
	}); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	prepared, err := inject.Prepare(c.Request.Context(), inject.Dependencies{
		Library:  h.libraries.ForUser(int32(user.UserID)),
		RefStore: h.refStore,
		Pins:     h.pins,
		UserID:   int32(user.UserID),
		ThreadID: threadID,
	}, req.Context, req.Mentions)
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}

	run, err := h.agentService.AskAgent(c.Request.Context(), int32(user.UserID), threadID, req.Query, prepared.SyntheticData, sideChannel)
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	flusher, err := h.prepareSSE(c)
	if err != nil {
		cleanup, cancel := catalogtx.CleanupContext(c.Request.Context())
		_, _ = h.agentService.CancelRun(cleanup, int32(user.UserID), threadID, run.RunID)
		cancel()
		api.WriteProblem(c, api.Internal(err))
		return
	}

	// 发送会话信息事件
	sessionInfo := map[string]any{"thread_id": threadID, "run_id": run.RunID.String()}
	if len(prepared.DroppedMentions) > 0 {
		sessionInfo["dropped_mentions"] = prepared.DroppedMentions
	}
	h.sendSSE(c, flusher, "session_info", sessionInfo)

	// 开始流式传输事件
	h.sendSSE(c, flusher, "run_status", map[string]any{"run_id": run.RunID.String(), "status": "running"})
	h.streamAgentEvents(c, flusher, run, sideChannel, int32(user.UserID))
}

// ResumeChat handles resuming an interrupted agent execution
// @Summary Resume Agent Chat
// @Description Resume a conversation from an interrupt point (e.g., user confirmation for a tool call)
// @Tags agent
// @Accept json
// @Produce text/event-stream
// @Param request body AgentResumeRequest true "Resume request"
// @Success 200 {string} string "SSE stream"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 404 {object} api.ProblemResponse "Missing or stale confirmation"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/agent/chat/resume [post]
func (h *AgentHandler) ResumeChat(c *gin.Context) {
	var req AgentResumeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}

	sideChannel := make(chan *core.SideChannelEvent, 100)

	// 构建 Resume 参数
	params := &adk.ResumeParams{
		Targets: req.Targets,
	}

	run, err := h.agentService.ResumeAgent(c.Request.Context(), int32(user.UserID), req.ThreadID, params, sideChannel)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			api.WriteProblem(c, api.NotFound(err))
		} else {
			api.WriteProblem(c, api.Internal(err))
		}
		return
	}
	flusher, err := h.prepareSSE(c)
	if err != nil {
		cleanup, cancel := catalogtx.CleanupContext(c.Request.Context())
		_, _ = h.agentService.CancelRun(cleanup, int32(user.UserID), req.ThreadID, run.RunID)
		cancel()
		api.WriteProblem(c, api.Internal(err))
		return
	}

	h.sendSSE(c, flusher, "session_info", map[string]string{"thread_id": req.ThreadID, "run_id": run.RunID.String()})
	h.sendSSE(c, flusher, "run_status", map[string]any{"run_id": run.RunID.String(), "status": "running"})
	h.streamAgentEvents(c, flusher, run, sideChannel, int32(user.UserID))
}

// CancelChat terminates exactly one authenticated run. Missing, stale, and
// cross-user identities are all reported as 404.
// @Summary Cancel Agent Chat
// @Tags agent
// @Accept json
// @Produce json
// @Param request body AgentCancelRequest true "Cancel request"
// @Success 200 {object} AgentCancelResponse
// @Failure 400 {object} api.ProblemResponse
// @Failure 401 {object} api.ProblemResponse
// @Failure 404 {object} api.ProblemResponse
// @Router /api/v1/agent/chat/cancel [post]
func (h *AgentHandler) CancelChat(c *gin.Context) {
	var req AgentCancelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}
	runID, err := uuid.Parse(req.RunID)
	if err != nil {
		api.WriteProblem(c, api.NotFound(err))
		return
	}
	status, err := h.agentService.CancelRun(c.Request.Context(), int32(user.UserID), req.ThreadID, runID)
	if err != nil {
		api.WriteProblem(c, api.NotFound(err))
		return
	}
	api.JSONOK(c, AgentCancelResponse{ThreadID: req.ThreadID, RunID: req.RunID, Status: status})
}

// GetEffectStatus reconciles one confirmation-gated mutation after a stream
// failure. Missing, expired and cross-scope effects are all reported as 404.
// @Summary Get Agent Effect Status
// @Tags agent
// @Produce json
// @Param id path string true "Effect ID"
// @Param thread_id query string true "Thread that owns the effect"
// @Success 200 {object} AgentEffectStatusResponse
// @Failure 400 {object} api.ProblemResponse
// @Failure 401 {object} api.ProblemResponse
// @Failure 404 {object} api.ProblemResponse
// @Router /api/v1/agent/effects/{id} [get]
func (h *AgentHandler) GetEffectStatus(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}
	threadID := strings.TrimSpace(c.Query("thread_id"))
	if threadID == "" {
		api.WriteProblem(c, api.BadRequest(errors.New("thread_id is required")))
		return
	}
	effectID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		api.WriteProblem(c, api.NotFound(err))
		return
	}
	receipt, status, err := h.agentService.GetEffectReceipt(c.Request.Context(), int32(user.UserID), threadID, effectID)
	if err != nil {
		api.WriteProblem(c, api.NotFound(err))
		return
	}
	response := AgentEffectStatusResponse{EffectID: effectID.String(), Status: status}
	if receipt.Message != "" || receipt.Status == "rejected" || status == "committed" {
		response.Receipt = &receipt
	}
	api.JSONOK(c, response)
}

// GetRef returns ref metadata with facets (hydration: control plane handle →
// data plane summary). Cross-scope, missing and expired refs are all 404 —
// existence never leaks (INV-4).
// @Summary Get Agent Ref Metadata
// @Description Get metadata and facet summary for an agent ref. Refs are scoped to the requesting user and thread.
// @Tags agent
// @Produce json
// @Param id path string true "Ref ID"
// @Param thread_id query string true "Thread (conversation) the ref belongs to"
// @Success 200 {object} dto.AgentRefDTO
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 404 {object} api.ProblemResponse "Ref not found"
// @Router /api/v1/agent/refs/{id} [get]
func (h *AgentHandler) GetRef(c *gin.Context) {
	r, ok := h.resolveRef(c)
	if !ok {
		return
	}

	facetSummary, err := h.libraries.ForUser(r.Scope.UserID).BuildFacets(c.Request.Context(), r)
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}

	api.JSONOK(c, dto.AgentRefDTO{
		RefID:     r.ID,
		Count:     r.Count(),
		Truncated: r.Truncated,
		Op:        r.Plan.Op,
		CreatedAt: r.CreatedAt,
		Facets:    dto.ToAgentRefFacetsDTO(facetSummary),
	})
}

// GetRefAssets returns one hydration page of a ref in snapshot order. This
// is the data plane: asset data flows here, never through the LLM (INV-1).
// @Summary Get Agent Ref Assets
// @Description Get a page of assets for an agent ref, in snapshot order.
// @Tags agent
// @Produce json
// @Param id path string true "Ref ID"
// @Param thread_id query string true "Thread (conversation) the ref belongs to"
// @Param limit query int false "Page size (default 50, max 200)"
// @Param offset query int false "Page offset (default 0)"
// @Success 200 {object} dto.AgentRefAssetsDTO
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 404 {object} api.ProblemResponse "Ref not found"
// @Router /api/v1/agent/refs/{id}/assets [get]
func (h *AgentHandler) GetRefAssets(c *gin.Context) {
	r, ok := h.resolveRef(c)
	if !ok {
		return
	}

	limit, offset := refAssetsDefaultLimit, 0
	if v, err := strconv.Atoi(c.DefaultQuery("limit", "")); err == nil && v > 0 {
		limit = min(v, refAssetsMaxLimit)
	}
	if v, err := strconv.Atoi(c.DefaultQuery("offset", "")); err == nil && v >= 0 {
		offset = v
	}

	page := r.Slice(offset, limit)
	assets := make([]dto.AssetDTO, 0, len(page))
	if len(page) > 0 {
		rows, err := h.libraries.ForUser(r.Scope.UserID).Assets(c.Request.Context(), page)
		if err != nil {
			api.WriteProblem(c, api.NotFound(errors.New("ref not found")))
			return
		}
		// GetAssetsByIDs has no order guarantee; restore snapshot order.
		byID := make(map[uuid.UUID]dto.AssetDTO, len(rows))
		for _, row := range rows {
			byID[row.AssetID] = dto.ToAssetDTO(row)
		}
		for _, id := range page {
			if row, found := byID[id]; found {
				assets = append(assets, row)
			}
		}
	}

	api.JSONOK(c, dto.AgentRefAssetsDTO{
		Assets:     assets,
		Total:      r.Count(),
		Pagination: dto.PaginationDTO{Limit: limit, Offset: offset},
	})
}

// resolveRef authenticates the caller and dereferences the ref within their
// (user, thread) scope, answering 404 for every failure mode.
func (h *AgentHandler) resolveRef(c *gin.Context) (*ref.Ref, bool) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return nil, false
	}

	threadID := c.Query("thread_id")
	refID := c.Param("id")
	if threadID == "" || refID == "" {
		api.WriteProblem(c, api.NotFound(errors.New("ref not found")))
		return nil, false
	}

	scope := ref.Scope{UserID: int32(user.UserID), ThreadID: threadID}
	r, refErr := h.refStore.Get(c.Request.Context(), scope, refID)
	if refErr != nil {
		api.WriteProblem(c, api.NotFound(errors.New("ref not found")))
		return nil, false
	}
	return r, true
}

// prepareSSE sets the necessary headers for Server-Sent Events.
func (h *AgentHandler) prepareSSE(c *gin.Context) (http.Flusher, error) {
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no") // Disable Nginx buffering

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return nil, fmt.Errorf("streaming not supported")
	}
	return flusher, nil
}

// streamAgentEvents handles the main loop for streaming agent and side-channel events via SSE.
func (h *AgentHandler) streamAgentEvents(c *gin.Context, flusher http.Flusher, run *core.AgentRun, sideChannel chan *core.SideChannelEvent, userID int32) {
	// Channel to receive agent events from the iterator in a non-blocking manner.
	type iterResult struct {
		event *adk.AgentEvent
		ok    bool
	}
	eventChan := make(chan iterResult, 1)

	// Run iterator in a separate goroutine to avoid blocking on iter.Next(). A
	// one-item buffer lets the producer publish terminal state even while the
	// handler is flushing a side-channel event; closing makes every consumer
	// path finite.
	go func() {
		defer close(eventChan)
		for {
			event, ok := run.Iterator.Next()
			eventChan <- iterResult{event, ok}
			if !ok {
				return
			}
		}
	}()

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	awaitingConfirmation := false
	finish := func(status string) string {
		// The run finishes even after the client went away.
		cleanup, cancel := catalogtx.CleanupContext(c.Request.Context())
		defer cancel()
		resolved, err := h.agentService.FinishRun(
			cleanup,
			userID,
			run.ThreadID,
			run.RunID,
			status,
		)
		if err != nil || resolved == "" {
			return status
		}
		return resolved
	}

	for {
		select {
		case <-c.Request.Context().Done():
			cleanup, cancel := catalogtx.CleanupContext(c.Request.Context())
			_, _ = h.agentService.CancelRun(cleanup, userID, run.ThreadID, run.RunID)
			cancel()
			go func() {
				for res := range eventChan {
					if !res.ok {
						break
					}
					drainAgentEvent(res.event)
				}
				finish("cancelled")
			}()
			return

		case <-ticker.C:
			h.sendSSE(c, flusher, "heartbeat", map[string]interface{}{"timestamp": time.Now().Unix()})

		case sideEvent, ok := <-sideChannel:
			if !ok {
				sideChannel = nil
				continue
			}
			h.sendSSE(c, flusher, "side_event", sideEvent)

		case res, channelOpen := <-eventChan:
			if !channelOpen || !res.ok {
				// Main iterator completed.
				// Before exiting, we must drain any remaining events from sideChannel.
				if sideChannel != nil {
					draining := true
					for draining {
						select {
						case sideEvent, ok := <-sideChannel:
							if ok {
								h.sendSSE(c, flusher, "side_event", sideEvent)
							} else {
								draining = false
							}
						default:
							draining = false
						}
					}
				}
				status := "completed"
				if awaitingConfirmation {
					status = "awaiting_confirmation"
				}
				status = finish(status)
				h.sendSSE(c, flusher, "run_status", map[string]any{"run_id": run.RunID.String(), "status": status})
				h.sendSSE(c, flusher, "done", nil)
				return
			}

			event := res.event
			// Guardrail: Skip internal-only events that are not meant for the user.
			// An event with only `CustomizedOutput` is a raw tool result intended for the next LLM reasoning step.
			if event.Output != nil && event.Output.MessageOutput == nil && event.Output.CustomizedOutput != nil {
				continue
			}

			if event.Err != nil {
				var cancelErr *adk.CancelError
				if errors.As(event.Err, &cancelErr) {
					status := finish("cancelled")
					h.sendSSE(c, flusher, "run_status", map[string]any{"run_id": run.RunID.String(), "status": status})
					h.sendSSE(c, flusher, "done", nil)
					return
				}
				log.Printf("[AgentHandler] Error event: %v", event.Err)
				status := finish("failed")
				h.sendSSE(c, flusher, "run_status", map[string]any{"run_id": run.RunID.String(), "status": status})
				h.sendAgentStreamError(c, flusher, true)
				return
			}
			if event.Action != nil && event.Action.Interrupted != nil {
				awaitingConfirmation = true
			}

			if event.Output != nil && event.Output.MessageOutput != nil && event.Output.MessageOutput.IsStreaming {
				h.handleStreamingOutput(c, flusher, event)
			} else {
				eventData := h.formatAgentEvent(event)
				if len(eventData) > 0 {
					h.sendSSE(c, flusher, "message", eventData)
				}
			}
		}
	}
}

func drainAgentEvent(event *adk.AgentEvent) {
	if event == nil || event.Output == nil || event.Output.MessageOutput == nil {
		return
	}
	stream := event.Output.MessageOutput.MessageStream
	if stream == nil {
		return
	}
	for {
		if _, err := stream.Recv(); err != nil {
			return
		}
	}
}

func (h *AgentHandler) sendAgentStreamError(c *gin.Context, flusher http.Flusher, retryable bool) {
	h.sendSSE(c, flusher, "error", problem.NewReference(problem.AgentFailed, retryable))
}

// sendSSE sends a Server-Sent Event
func (h *AgentHandler) sendSSE(c *gin.Context, flusher http.Flusher, eventType string, data interface{}) {
	if c.Request.Context().Err() != nil {
		return // 客户端已断开，不发送
	}
	var jsonData []byte
	var err error

	if data == nil {
		jsonData = []byte("{}")
	} else {
		jsonData, err = json.Marshal(data)
		if err != nil {
			fmt.Fprintf(c.Writer, "event: error\ndata: {\"error\":\"failed to marshal data\"}\n\n")
			flusher.Flush()
			return
		}
	}

	fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", eventType, jsonData)
	flusher.Flush()
}

// formatAgentEvent formats an AgentEvent for JSON serialization
func (h *AgentHandler) formatAgentEvent(event *adk.AgentEvent) map[string]interface{} {
	result := make(map[string]interface{})
	result["agent_name"] = event.AgentName
	if len(event.RunPath) > 0 {
		result["run_path"] = event.RunPath
	}

	if event.Output != nil {
		if event.Output.MessageOutput != nil {
			message := event.Output.MessageOutput.Message
			// Guardrail: Only process messages with the 'assistant' role as user-facing output.
			// Messages with a 'tool' role are internal results for the LLM and should not be displayed.
			if message != nil && message.Role == "assistant" {
				if message.Content != "" {
					result["output"] = message.Content
				} else if len(message.AssistantGenMultiContent) > 0 {
					var textParts []string
					for _, part := range message.AssistantGenMultiContent {
						if part.Type == "text" {
							textParts = append(textParts, part.Text)
						}
					}
					if len(textParts) > 0 {
						result["output"] = strings.Join(textParts, "")
					}
				}
			}
		}
	}

	if event.Action != nil {
		result["action"] = event.Action
	}
	return result
}

// handleStreamingOutput processes streaming messages from MessageStream
func (h *AgentHandler) handleStreamingOutput(c *gin.Context, flusher http.Flusher, event *adk.AgentEvent) {
	if event.Output == nil || event.Output.MessageOutput == nil || !event.Output.MessageOutput.IsStreaming {
		return
	}
	messageVariant := event.Output.MessageOutput
	if messageVariant.MessageStream == nil {
		return
	}

	for {
		msg, err := messageVariant.MessageStream.Recv()
		if err != nil {
			if err != io.EOF {
				log.Printf("[AgentHandler] stream receive error: %v", err)
				h.sendAgentStreamError(c, flusher, true)
			}
			return
		}
		if msg == nil {
			continue
		}

		var outputText string
		if msg.Content != "" {
			outputText = msg.Content
		} else if len(msg.AssistantGenMultiContent) > 0 {
			var textParts []string
			for _, part := range msg.AssistantGenMultiContent {
				if part.Type == "text" {
					textParts = append(textParts, part.Text)
				}
			}
			if len(textParts) > 0 {
				outputText = strings.Join(textParts, "")
			}
		}

		if outputText != "" {
			eventData := map[string]interface{}{"agent_name": event.AgentName}
			if outputText != "" {
				eventData["output"] = outputText
			}
			if len(event.RunPath) > 0 {
				eventData["run_path"] = event.RunPath
			}
			h.sendSSE(c, flusher, "message", eventData)
		}
	}
}

// ToolInfoResponse represents tool information response
type ToolInfoResponse struct {
	Name  string                 `json:"name"`
	Desc  string                 `json:"desc"`
	Extra map[string]interface{} `json:"extra,omitempty"`
}

// GetTools returns list of available tools
// @Summary Get Available Tools
// @Description Get the agent tools visible in the given quick-action mode. An empty or unknown mode returns the full toolset.
// @Tags agent
// @Produce json
// @Param mode query string false "Quick-action mode" Enums(review, organize, analyze, curate)
// @Success 200 {array} ToolInfoResponse
// @Router /api/v1/agent/tools [get]
func (h *AgentHandler) GetTools(c *gin.Context) {
	tools := h.agentService.GetToolsByMode(c.Query("mode"))

	result := make([]ToolInfoResponse, 0, len(tools))
	for _, tool := range tools {
		toolData := ToolInfoResponse{
			Name: tool.Name,
			Desc: tool.Desc,
		}
		if len(tool.Extra) > 0 {
			toolData.Extra = tool.Extra
		}
		result = append(result, toolData)
	}
	api.JSONOK(c, result)
}

// GetRefMusic hydrates an owned music ref in exact selection order.
// @Summary Hydrate music selection
// @Tags agent
// @Produce json
// @Param id path string true "Ref ID"
// @Param thread_id query string true "Thread ID"
// @Success 200 {object} dto.AgentMusicRefDTO
// @Failure 404 {object} api.ProblemResponse
// @Router /api/v1/agent/refs/{id}/music [get]
func (h *AgentHandler) GetRefMusic(c *gin.Context) {
	r, ok := h.resolveRef(c)
	if !ok {
		return
	}
	rows, err := h.libraries.ForUser(r.Scope.UserID).MusicTracks(c.Request.Context(), r.AssetIDs)
	if err != nil {
		api.WriteProblem(c, api.NotFound(errors.New("ref not found")))
		return
	}
	tracks := make([]dto.MusicTrackDTO, 0, len(rows))
	for _, row := range rows {
		tracks = append(tracks, dto.MusicTrackDTO{TrackID: row.TrackID.String(), OwnerID: r.Scope.UserID, Title: row.Title, ArtistName: row.ArtistName, AlbumTitle: row.AlbumTitle, Genre: row.Genre, Duration: row.Duration, Rating: row.Rating, Liked: row.Liked, OriginalFilename: row.OriginalFilename, MimeType: row.MimeType})
	}
	api.JSONOK(c, dto.AgentMusicRefDTO{Tracks: tracks, Total: r.Count(), Truncated: r.Truncated})
}
