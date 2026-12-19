package agent

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine agent-chat-stream (DESIGN 5.3): the cells of
// migration/design/machines/agent-chat-stream.md, checked cell by cell by tabletest.Conform.

// StreamState is a state of agent-chat-stream; its text is the row label of the machine file.
type StreamState string

// StreamEvent is an event of agent-chat-stream; its text is the column of the machine file.
type StreamEvent string

// States of agent-chat-stream.
const (
	StreamNotStarted              StreamState = "not_started"
	StreamStreaming               StreamState = "streaming"
	StreamStreamingInterrupted    StreamState = "streaming_interrupted"
	StreamDrainingAfterDisconnect StreamState = "draining_after_disconnect"
	StreamClosed                  StreamState = "closed"
)

// Events of agent-chat-stream.
const (
	StreamOnSStart        StreamEvent = "S start"
	StreamOnMMessage      StreamEvent = "M message"
	StreamOnNInterrupt    StreamEvent = "N interrupt"
	StreamOnKIterClose    StreamEvent = "K iter-close"
	StreamOnCECancelError StreamEvent = "CE cancel-error"
	StreamOnEEError       StreamEvent = "EE error"
	StreamOnSRRecvError   StreamEvent = "SR recv-error"
	StreamOnDCDisconnect  StreamEvent = "DC disconnect"
	StreamOnHBHeartbeat   StreamEvent = "HB heartbeat"
	StreamOnSESideEvent   StreamEvent = "SE side-event"
	StreamOnUFNoFlush     StreamEvent = "UF no-flush"
	StreamOnSDShutdown    StreamEvent = "SD shutdown"
)

var streamTableStates = []StreamState{StreamNotStarted, StreamStreaming, StreamStreamingInterrupted, StreamDrainingAfterDisconnect, StreamClosed}
var streamTableEvents = []StreamEvent{StreamOnSStart, StreamOnMMessage, StreamOnNInterrupt, StreamOnKIterClose, StreamOnCECancelError, StreamOnEEError, StreamOnSRRecvError, StreamOnDCDisconnect, StreamOnHBHeartbeat, StreamOnSESideEvent, StreamOnUFNoFlush, StreamOnSDShutdown}

// StreamTable is migration/design/machines/agent-chat-stream.md.
var StreamTable = table.New("agent-chat-stream", streamTableStates, streamTableEvents,
	// not_started
	table.Go(StreamNotStarted, StreamOnSStart, StreamStreaming),
	table.Refuse[StreamState, StreamEvent](StreamNotStarted, StreamOnMMessage, "loop not entered"),
	table.Refuse[StreamState, StreamEvent](StreamNotStarted, StreamOnNInterrupt, "loop not entered"),
	table.Refuse[StreamState, StreamEvent](StreamNotStarted, StreamOnKIterClose, "loop not entered"),
	table.Refuse[StreamState, StreamEvent](StreamNotStarted, StreamOnCECancelError, "loop not entered"),
	table.Refuse[StreamState, StreamEvent](StreamNotStarted, StreamOnEEError, "loop not entered"),
	table.Refuse[StreamState, StreamEvent](StreamNotStarted, StreamOnSRRecvError, "refused"),
	table.Go(StreamNotStarted, StreamOnDCDisconnect, StreamDrainingAfterDisconnect),
	table.Refuse[StreamState, StreamEvent](StreamNotStarted, StreamOnHBHeartbeat, "refused"),
	table.Refuse[StreamState, StreamEvent](StreamNotStarted, StreamOnSESideEvent, "refused"),
	table.Go(StreamNotStarted, StreamOnUFNoFlush, StreamClosed),
	table.Go(StreamNotStarted, StreamOnSDShutdown, StreamDrainingAfterDisconnect),
	// streaming
	table.Refuse[StreamState, StreamEvent](StreamStreaming, StreamOnSStart, "already started"),
	table.Go(StreamStreaming, StreamOnMMessage, StreamStreaming),
	table.Go(StreamStreaming, StreamOnNInterrupt, StreamStreamingInterrupted),
	table.Go(StreamStreaming, StreamOnKIterClose, StreamClosed),
	table.Go(StreamStreaming, StreamOnCECancelError, StreamClosed),
	table.Go(StreamStreaming, StreamOnEEError, StreamClosed),
	table.Go(StreamStreaming, StreamOnSRRecvError, StreamStreaming),
	table.Go(StreamStreaming, StreamOnDCDisconnect, StreamDrainingAfterDisconnect),
	table.Go(StreamStreaming, StreamOnHBHeartbeat, StreamStreaming),
	table.Go(StreamStreaming, StreamOnSESideEvent, StreamStreaming),
	table.Refuse[StreamState, StreamEvent](StreamStreaming, StreamOnUFNoFlush, "already writing"),
	table.Go(StreamStreaming, StreamOnSDShutdown, StreamDrainingAfterDisconnect),
	// streaming_interrupted
	table.Refuse[StreamState, StreamEvent](StreamStreamingInterrupted, StreamOnSStart, "refused"),
	table.Go(StreamStreamingInterrupted, StreamOnMMessage, StreamStreamingInterrupted),
	table.Go(StreamStreamingInterrupted, StreamOnNInterrupt, StreamStreamingInterrupted),
	table.Go(StreamStreamingInterrupted, StreamOnKIterClose, StreamClosed),
	table.Go(StreamStreamingInterrupted, StreamOnCECancelError, StreamClosed),
	table.Go(StreamStreamingInterrupted, StreamOnEEError, StreamClosed),
	table.Go(StreamStreamingInterrupted, StreamOnSRRecvError, StreamStreamingInterrupted),
	table.Go(StreamStreamingInterrupted, StreamOnDCDisconnect, StreamDrainingAfterDisconnect),
	table.Go(StreamStreamingInterrupted, StreamOnHBHeartbeat, StreamStreamingInterrupted),
	table.Go(StreamStreamingInterrupted, StreamOnSESideEvent, StreamStreamingInterrupted),
	table.Refuse[StreamState, StreamEvent](StreamStreamingInterrupted, StreamOnUFNoFlush, "refused"),
	table.Go(StreamStreamingInterrupted, StreamOnSDShutdown, StreamDrainingAfterDisconnect),
	// draining_after_disconnect
	table.Refuse[StreamState, StreamEvent](StreamDrainingAfterDisconnect, StreamOnSStart, "refused"),
	table.Go(StreamDrainingAfterDisconnect, StreamOnMMessage, StreamDrainingAfterDisconnect),
	table.Go(StreamDrainingAfterDisconnect, StreamOnNInterrupt, StreamDrainingAfterDisconnect),
	table.Go(StreamDrainingAfterDisconnect, StreamOnKIterClose, StreamClosed),
	table.Go(StreamDrainingAfterDisconnect, StreamOnCECancelError, StreamDrainingAfterDisconnect),
	table.Go(StreamDrainingAfterDisconnect, StreamOnEEError, StreamDrainingAfterDisconnect),
	table.Go(StreamDrainingAfterDisconnect, StreamOnSRRecvError, StreamDrainingAfterDisconnect),
	table.Refuse[StreamState, StreamEvent](StreamDrainingAfterDisconnect, StreamOnDCDisconnect, "already handled; handler returned"),
	table.Refuse[StreamState, StreamEvent](StreamDrainingAfterDisconnect, StreamOnHBHeartbeat, "ticker stopped on return, `defer ticker.Stop()`"),
	table.Go(StreamDrainingAfterDisconnect, StreamOnSESideEvent, StreamDrainingAfterDisconnect),
	table.Refuse[StreamState, StreamEvent](StreamDrainingAfterDisconnect, StreamOnUFNoFlush, "refused"),
	table.Go(StreamDrainingAfterDisconnect, StreamOnSDShutdown, StreamDrainingAfterDisconnect),
	// closed
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnSStart, "handler returned"),
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnMMessage, "refused"),
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnNInterrupt, "refused"),
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnKIterClose, "refused"),
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnCECancelError, "refused"),
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnEEError, "refused"),
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnSRRecvError, "refused"),
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnDCDisconnect, "request context cancellation after return has no observer"),
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnHBHeartbeat, "refused"),
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnSESideEvent, "refused"),
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnUFNoFlush, "refused"),
	table.Refuse[StreamState, StreamEvent](StreamClosed, StreamOnSDShutdown, "refused"),
)
