package ops

import (
	"strconv"

	"lumilio.dev/server/internal/agent"
)

// The side events of a run: tool progress, a widget to show, token usage and
// an effect's receipt (legacy: core/tool_registry.go SideChannelEvent).
const (
	eventToolExecution = "tool_execution"
	eventWidgetShow    = "widget_show"
	eventTokenUsage    = "token_usage"
	eventEffectReceipt = "effect_receipt"
)

const (
	statusRunning = "running"
	statusSuccess = "success"
	statusError   = "error"
)

// SideEvent is one side event as the stream sends it.
type SideEvent struct {
	Type      string               `json:"type"`
	Timestamp int64                `json:"timestamp"`
	Tool      ToolIdentity         `json:"tool"`
	Execution ExecutionInfo        `json:"execution"`
	Data      *DataPayload         `json:"data,omitempty"`
	Usage     *TokenUsage          `json:"usage,omitempty"`
	Receipt   *agent.EffectReceipt `json:"receipt,omitempty"`
}

// ToolIdentity names the tool call an event is about.
type ToolIdentity struct {
	Name        string `json:"name"`
	ExecutionID string `json:"executionId"`
}

// ExecutionInfo is a tool call's progress.
type ExecutionInfo struct {
	Status     string     `json:"status"`
	Message    string     `json:"message,omitempty"`
	Error      *ErrorInfo `json:"error,omitempty"`
	Parameters any        `json:"parameters,omitempty"`
	Duration   int64      `json:"duration,omitempty"`
}

// ErrorInfo is a tool error as the user sees it.
type ErrorInfo struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

// DataPayload is a ref handle and its rendering hints.
type DataPayload struct {
	RefID  string         `json:"refId"`
	Count  int            `json:"count"`
	Widget string         `json:"widget,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

// TokenUsage is the token accounting of a run's last model answer.
type TokenUsage struct {
	PromptTokens     int `json:"promptTokens"`
	CompletionTokens int `json:"completionTokens"`
	TotalTokens      int `json:"totalTokens"`
}

// execution is one tool call's identity and start, for its side events.
type execution struct {
	d     *runDeps
	tool  string
	id    string
	start int64 // unix nanoseconds
}

// begin starts the side events of one tool call; its execution id is the
// start instant in nanoseconds, as the old one was (common.go:33-35).
func (d *runDeps) begin(tool string) execution {
	now := d.s.cfg.Clock.Now().UnixNano()
	return execution{d: d, tool: tool, id: strconv.FormatInt(now, 10), start: now}
}

func (e execution) event(typ string, info ExecutionInfo) SideEvent {
	return SideEvent{Type: typ, Timestamp: e.d.s.cfg.Clock.Now().UnixMilli(),
		Tool: ToolIdentity{Name: e.tool, ExecutionID: e.id}, Execution: info}
}

func (e execution) elapsed() int64 { return (e.d.s.cfg.Clock.Now().UnixNano() - e.start) / 1e6 }

func (e execution) running(message string, params any) {
	e.d.send(e.event(eventToolExecution, ExecutionInfo{Status: statusRunning, Message: message, Parameters: params}))
}

func (e execution) success(message string, data *DataPayload) {
	ev := e.event(eventToolExecution, ExecutionInfo{Status: statusSuccess, Message: message, Duration: e.elapsed()})
	ev.Data = data
	e.d.send(ev)
}

func (e execution) fail(te *agent.ToolError) {
	e.d.send(e.event(eventToolExecution, ExecutionInfo{Status: statusError, Message: te.Message, Duration: e.elapsed(),
		Error: &ErrorInfo{Code: string(te.Code), Message: te.Message, Hint: te.Hint}}))
}

func (e execution) receipt(r agent.EffectReceipt) {
	ev := e.event(eventEffectReceipt, ExecutionInfo{Status: statusSuccess, Message: r.Message})
	ev.Receipt = &r
	e.d.send(ev)
}

func (e execution) widget(message string, data *DataPayload) {
	ev := e.event(eventWidgetShow, ExecutionInfo{Status: statusSuccess, Message: message, Duration: e.elapsed()})
	ev.Data = data
	e.d.send(ev)
}
