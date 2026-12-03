package agent

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"server/internal/agent/core"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/catalog/catalogtx"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
	"github.com/danielgtaylor/huma/v2"
)

// heartbeatInterval is how often an idle run stream sends a heartbeat.
const heartbeatInterval = 30 * time.Second

// sender writes the agent's server-sent events: nothing once the client
// has gone, "{}" for nil data, and the marshal-failure error event for data
// that is not JSON.
type sender struct {
	r    *http.Request
	send func(event string, value any) bool
}

func (s sender) event(name string, data any) {
	if s.r.Context().Err() != nil {
		return
	}
	body := json.RawMessage("{}")
	if data != nil {
		encoded, err := json.Marshal(data)
		if err != nil {
			s.send("error", json.RawMessage(`{"error":"failed to marshal data"}`))
			return
		}
		body = encoded
	}
	s.send(name, body)
}

// runStream is the event stream of an accepted run: session_info, the
// running run_status, and the run's events. A writer that cannot flush
// cancels the run before the 500; nginx is told not to buffer the stream.
func runStream(service core.AgentService, userID int32, run *core.AgentRun, sessionInfo any, sideChannel chan *core.SideChannelEvent) *huma.StreamResponse {
	return httpx.EventStreamOptions{
		Header: http.Header{"X-Accel-Buffering": {"no"}},
		Unsupported: func(r *http.Request) {
			cleanup, cancel := catalogtx.CleanupContext(r.Context())
			_, _ = service.CancelRun(cleanup, userID, run.ThreadID, run.RunID)
			cancel()
		},
	}.Stream(func(r *http.Request, send func(string, any) bool) {
		s := sender{r: r, send: send}
		s.event("session_info", sessionInfo)
		s.event("run_status", map[string]any{"run_id": run.RunID.String(), "status": "running"})
		streamAgentEvents(r, s, service, run, sideChannel, userID)
	})
}

// streamAgentEvents relays a run's agent and side-channel events until the
// run ends or the client goes away, with a heartbeat while it is idle. A
// client that goes away cancels the run; the run is finished either way.
func streamAgentEvents(r *http.Request, s sender, service core.AgentService, run *core.AgentRun, sideChannel chan *core.SideChannelEvent, userID int32) {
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

	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	awaitingConfirmation := false
	finish := func(status string) string {
		// The run finishes even after the client went away.
		cleanup, cancel := catalogtx.CleanupContext(r.Context())
		defer cancel()
		resolved, err := service.FinishRun(cleanup, userID, run.ThreadID, run.RunID, status)
		if err != nil || resolved == "" {
			return status
		}
		return resolved
	}
	runStatus := func(status string) {
		s.event("run_status", map[string]any{"run_id": run.RunID.String(), "status": status})
	}

	for {
		select {
		case <-r.Context().Done():
			cleanup, cancel := catalogtx.CleanupContext(r.Context())
			_, _ = service.CancelRun(cleanup, userID, run.ThreadID, run.RunID)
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
			s.event("heartbeat", map[string]any{"timestamp": time.Now().Unix()})

		case sideEvent, ok := <-sideChannel:
			if !ok {
				sideChannel = nil
				continue
			}
			s.event("side_event", sideEvent)

		case res, channelOpen := <-eventChan:
			if !channelOpen || !res.ok {
				// Main iterator completed. Before exiting, drain any
				// remaining events from sideChannel.
				if sideChannel != nil {
					draining := true
					for draining {
						select {
						case sideEvent, ok := <-sideChannel:
							if ok {
								s.event("side_event", sideEvent)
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
				runStatus(finish(status))
				s.event("done", nil)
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
					runStatus(finish("cancelled"))
					s.event("done", nil)
					return
				}
				log.Printf("[AgentHandler] Error event: %v", event.Err)
				runStatus(finish("failed"))
				sendStreamError(s)
				return
			}
			if event.Action != nil && event.Action.Interrupted != nil {
				awaitingConfirmation = true
			}

			if event.Output != nil && event.Output.MessageOutput != nil && event.Output.MessageOutput.IsStreaming {
				streamOutput(s, event)
			} else if eventData := formatAgentEvent(event); len(eventData) > 0 {
				s.event("message", eventData)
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

// sendStreamError sends the retryable agent/operation-failed reference the
// Web localizes.
func sendStreamError(s sender) {
	s.event("error", problem.NewReference(problem.AgentFailed, true))
}

// formatAgentEvent formats an AgentEvent for JSON serialization. Only
// assistant messages are user-facing output, and reasoning content never is.
func formatAgentEvent(event *adk.AgentEvent) map[string]any {
	result := make(map[string]any)
	result["agent_name"] = event.AgentName
	if len(event.RunPath) > 0 {
		result["run_path"] = event.RunPath
	}

	if event.Output != nil && event.Output.MessageOutput != nil {
		message := event.Output.MessageOutput.Message
		// Guardrail: Only process messages with the 'assistant' role as user-facing output.
		// Messages with a 'tool' role are internal results for the LLM and should not be displayed.
		if message != nil && message.Role == "assistant" {
			if message.Content != "" {
				result["output"] = message.Content
			} else if text, ok := textParts(message.AssistantGenMultiContent); ok {
				result["output"] = text
			}
		}
	}

	if event.Action != nil {
		result["action"] = event.Action
	}
	return result
}

// streamOutput relays a streaming message, one message event per chunk.
func streamOutput(s sender, event *adk.AgentEvent) {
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
				sendStreamError(s)
			}
			return
		}
		if msg == nil {
			continue
		}

		outputText := msg.Content
		if outputText == "" {
			outputText, _ = textParts(msg.AssistantGenMultiContent)
		}
		if outputText != "" {
			eventData := map[string]any{"agent_name": event.AgentName, "output": outputText}
			if len(event.RunPath) > 0 {
				eventData["run_path"] = event.RunPath
			}
			s.event("message", eventData)
		}
	}
}

// textParts joins the text parts of a multimodal message, and reports
// whether it has any.
func textParts(parts []schema.MessageOutputPart) (string, bool) {
	var text []string
	for _, part := range parts {
		if part.Type == "text" {
			text = append(text, part.Text)
		}
	}
	return strings.Join(text, ""), len(text) > 0
}
