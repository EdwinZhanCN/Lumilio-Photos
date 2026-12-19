package ops

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"

	"lumilio.dev/server/internal/agent"
	agentstore "lumilio.dev/server/internal/agent/store"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// ItemKind says which event of agent-chat-stream an Item raises.
type ItemKind uint8

// The kinds of a chat queue's items. ItemClose, ItemCancelled and ItemFailed
// end the stream; the item carries the status the pump will finish the run
// with, and the stream's End answers the status the finish resolved.
const (
	ItemSide      ItemKind = iota + 1 // SE side-event
	ItemMessage                       // M message
	ItemInterrupt                     // N interrupt (a message whose action interrupts)
	ItemRecvError                     // SR recv-error
	ItemClose                         // K iter-close
	ItemCancelled                     // CE cancel-error
	ItemFailed                        // EE error
)

// Item is one entry of a chat's queue: an SSE event and its data, or the end
// of the run (DESIGN 9.5, amendment 252).
type Item struct {
	Kind   ItemKind
	Event  string
	Data   any
	Status agent.RunState
}

// queueCapacity is the old side channel's 100 and the iterator's one
// (DESIGN 9.5; legacy: server/internal/api/agent/agent.go:102).
const queueCapacity = 101

// starter starts the run's iterator on the run's context.
type starter func(ctx context.Context, cancel adk.AgentRunOption) (*adk.AsyncIterator[*adk.AgentEvent], error)

// Session is an accepted run: its queue, which its stream alone takes, and
// the pump that fills it.
type Session struct {
	s      *Service
	user   owner.UserID
	thread string
	run    id.ID
	info   map[string]any
	queue  *wait.Queue[Item]
	deps   *runDeps

	handles *cell.Cell[runHandles]

	proceed *wait.Gate
	ok      atomic.Bool

	// The end handshake: the pump puts its terminal item and waits on ended;
	// the stream opens it on taking that item (took) or on leaving (Disconnect).
	// finished opens once the pump has finished the run with resolved.
	ended    *wait.Gate
	took     atomic.Bool
	finished *wait.Gate
	resolved agent.RunState
}

// runHandles are the run's in-memory cancels, set by the pump once it has
// started the run (DESIGN 6.4: a cell, rule waits).
type runHandles struct {
	runCancel func()
	adkCancel adk.AgentCancelFunc
}

func (h *runHandles) set(run func(), a adk.AgentCancelFunc) { h.runCancel, h.adkCancel = run, a }

func (h *runHandles) get() runHandles { return *h }

func (s *Service) newSession(user owner.UserID, thread string, run id.ID) *Session {
	return &Session{s: s, user: user, thread: thread, run: run, queue: wait.NewQueue[Item](queueCapacity),
		handles: cell.New(runHandles{}), proceed: wait.NewGate(), ended: wait.NewGate(), finished: wait.NewGate()}
}

// Info is the data of the session_info event.
func (ss *Session) Info() map[string]any { return ss.info }

// RunID is the run's id.
func (ss *Session) RunID() string { return ss.run.String() }

// Take is the stream's take from the chat's queue.
func (ss *Session) Take(dl wait.Deadline) (Item, error) { return ss.queue.Take(dl) }

// launch starts the pump, a goroutine of the generation's run.Group, which
// starts the run on a context of its stop within AgentRun (DESIGN 9.5) and
// waits for the caller's go-ahead before it reads the iterator.
func (ss *Session) launch(dl wait.Deadline, start starter) error {
	started := wait.NewGate()
	var startErr error
	ss.s.cfg.Group.Go("agent-run", func(stop wait.Deadline) {
		rdl, cancel := stop.Within(wait.AgentRun).WithCancel()
		ctx, cancelCtx := rdl.Context()
		defer cancelCtx()
		defer cancel()
		opt, adkCancel := adk.WithCancel()
		cell.Do(ss.handles, func(h *runHandles) struct{} {
			h.set(cancel, adkCancel)
			return struct{}{}
		})
		ss.deps.dl = rdl
		iter, err := start(ctx, opt)
		startErr = err
		started.Open()
		if err != nil {
			return
		}
		_ = ss.proceed.Wait(stop)
		if !ss.ok.Load() {
			drain(iter)
			return
		}
		ss.pump(stop, iter)
	})
	if err := started.Wait(dl); err != nil {
		ss.abort()
		return err
	}
	return startErr
}

// go lets the pump read the run; abort makes it discard the run instead.
func (ss *Session) proceedRun() {
	ss.ok.Store(true)
	ss.proceed.Open()
}

func (ss *Session) abort() {
	ss.cancelLocal()
	ss.proceed.Open()
}

// cancelLocal cancels the run in memory: the library's cancel and the run's
// context.
func (ss *Session) cancelLocal() {
	h := ss.currentHandles()
	adkCancel, runCancel := h.adkCancel, h.runCancel
	if adkCancel != nil {
		_, _ = adkCancel(adk.WithAgentCancelMode(adk.CancelImmediate), adk.WithRecursive())
	}
	if runCancel != nil {
		runCancel()
	}
}

// Disconnect is DC disconnect, SD shutdown and UF no-flush of
// agent-chat-stream: the run is cancelled in memory first, then the
// cancel_requested write on Cleanup, then the queue closes and the pump
// drains (DESIGN 9.5, amendments 252, 333).
func (ss *Session) Disconnect() { ss.disconnect(ss.s.requestCancel) }

// cancelRequest is the cancel_requested write of a run (Service.requestCancel).
type cancelRequest func(dl wait.Deadline, user owner.UserID, thread string, run id.ID, local bool) (string, error)

// disconnect is Disconnect with its cancel_requested write given: the
// in-memory cancel, then the write, then the queue's Close.
func (ss *Session) disconnect(request cancelRequest) {
	if cancel, ok := ss.s.runs.RequestCancel(ss.user, ss.thread, ss.run); ok && cancel != nil {
		_, _ = cancel(adk.WithAgentCancelMode(adk.CancelImmediate), adk.WithRecursive())
	}
	if runCancel := ss.currentHandles().runCancel; runCancel != nil {
		runCancel()
	}
	_, _ = request(wait.Cleanup.Start(ss.s.cfg.Clock), ss.user, ss.thread, ss.run, false)
	ss.queue.Close()
	ss.ended.Open()
}

// End is the stream's take of a terminal item (K, CE, EE): the pump finishes
// the run now, as the old loop finished it when it read the iterator's end,
// and End answers the status the finish resolved. A stream that leaves before
// it takes the item is a disconnect, and the pump finishes the run cancelled,
// as the old drain goroutine did (stream.go:113-126).
func (ss *Session) End(it Item) agent.RunState {
	ss.took.Store(true)
	ss.ended.Open()
	if err := ss.finished.Wait(wait.Cleanup.Start(ss.s.cfg.Clock)); err != nil {
		return it.Status
	}
	return ss.resolved
}

func (ss *Session) currentHandles() runHandles {
	return cell.Do(ss.handles, func(h *runHandles) runHandles { return h.get() })
}

// pump is the only reader of the iterator (DESIGN 9.5): it puts every result
// on the queue with its stop deadline and finishes the run at its end. Once a
// put fails (the stream closed the queue, or the generation stops) it
// discards the rest and finishes the run cancelled.
func (ss *Session) pump(stop wait.Deadline, iter *adk.AsyncIterator[*adk.AgentEvent]) {
	interrupted, draining := false, false
	put := func(it Item) {
		if draining {
			return
		}
		if err := ss.queue.Put(stop, it); err != nil {
			draining = true
		}
	}
	for {
		ev, ok := iter.Next()
		if !ok {
			break
		}
		if draining {
			drainEvent(ev)
			continue
		}
		// Raw tool results for the model's next step are not the user's
		// (stream.go:168-172).
		if ev.Output != nil && ev.Output.MessageOutput == nil && ev.Output.CustomizedOutput != nil {
			continue
		}
		if ev.Err != nil {
			var cancelErr *adk.CancelError
			if errors.As(ev.Err, &cancelErr) {
				ss.end(stop, Item{Kind: ItemCancelled, Status: agent.RunCancelled}, agent.FinishCancelAck, put, &draining)
			} else {
				ss.s.cfg.Log.Warn("agent run failed", "thread", ss.thread, "run", ss.run.String(), "error", ev.Err)
				ss.end(stop, Item{Kind: ItemFailed, Status: agent.RunFailed}, agent.FinishStream, put, &draining)
			}
			drain(iter)
			return
		}
		kind := ItemMessage
		if ev.Action != nil && ev.Action.Interrupted != nil {
			interrupted = true
			kind = ItemInterrupt
		}
		if out := ev.Output; out != nil && out.MessageOutput != nil && out.MessageOutput.IsStreaming {
			ss.streamOutput(ev, kind, put)
			continue
		}
		if data := formatAgentEvent(ev); len(data) > 0 {
			put(Item{Kind: kind, Event: "message", Data: data})
		}
	}
	if draining {
		ss.s.finish(stop, ss, agent.RunCancelled, agent.FinishCancelAck)
		return
	}
	status := agent.RunCompleted
	if interrupted {
		status = agent.RunAwaitingConfirmation
	}
	ss.end(stop, Item{Kind: ItemClose, Status: status}, agent.FinishStream, put, &draining)
}

// end puts a terminal item and finishes the run once the stream has taken it
// (with the item's status) or has left (cancelled, the drain's K): the old
// loop's finish ran when the handler read the end, and a disconnect before
// that read finished the run cancelled (stream.go:113-126, :138-183).
func (ss *Session) end(stop wait.Deadline, it Item, cause agent.FinishCause, put func(Item), draining *bool) {
	put(it)
	if !*draining && ss.ended.Wait(stop) == nil && ss.took.Load() {
		ss.resolved = ss.s.finish(stop, ss, it.Status, cause)
		ss.finished.Open()
		return
	}
	ss.resolved = ss.s.finish(stop, ss, agent.RunCancelled, agent.FinishCancelAck)
	ss.finished.Open()
}

// streamOutput relays a streamed message, one message per non-empty chunk,
// and an error item for a chunk that fails (stream.go:220-247).
func (ss *Session) streamOutput(ev *adk.AgentEvent, kind ItemKind, put func(Item)) {
	mv := ev.Output.MessageOutput
	if mv.MessageStream == nil {
		return
	}
	for {
		msg, err := mv.MessageStream.Recv()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				ss.s.cfg.Log.Warn("agent stream receive failed", "thread", ss.thread, "error", err)
				put(Item{Kind: ItemRecvError})
			}
			return
		}
		if msg == nil {
			continue
		}
		text := msg.Content
		if text == "" {
			text, _ = textParts(msg.AssistantGenMultiContent)
		}
		if text == "" {
			continue
		}
		data := map[string]any{"agent_name": ev.AgentName, "output": text}
		if len(ev.RunPath) > 0 {
			data["run_path"] = ev.RunPath
		}
		put(Item{Kind: kind, Event: "message", Data: data})
	}
}

// formatAgentEvent is the message of a whole event: only an assistant's text
// is output, never reasoning (stream.go:190-218).
func formatAgentEvent(ev *adk.AgentEvent) map[string]any {
	out := map[string]any{"agent_name": ev.AgentName}
	if len(ev.RunPath) > 0 {
		out["run_path"] = ev.RunPath
	}
	if ev.Output != nil && ev.Output.MessageOutput != nil {
		if msg := ev.Output.MessageOutput.Message; msg != nil && msg.Role == schema.Assistant {
			if msg.Content != "" {
				out["output"] = msg.Content
			} else if text, ok := textParts(msg.AssistantGenMultiContent); ok {
				out["output"] = text
			}
		}
	}
	if ev.Action != nil {
		out["action"] = ev.Action
	}
	return out
}

func textParts(parts []schema.MessageOutputPart) (string, bool) {
	var text []string
	for _, p := range parts {
		if p.Type == "text" {
			text = append(text, p.Text)
		}
	}
	return strings.Join(text, ""), len(text) > 0
}

func drain(iter *adk.AsyncIterator[*adk.AgentEvent]) {
	for {
		ev, ok := iter.Next()
		if !ok {
			return
		}
		drainEvent(ev)
	}
}

func drainEvent(ev *adk.AgentEvent) {
	if ev == nil || ev.Output == nil || ev.Output.MessageOutput == nil || ev.Output.MessageOutput.MessageStream == nil {
		return
	}
	for {
		if _, err := ev.Output.MessageOutput.MessageStream.Recv(); err != nil {
			return
		}
	}
}

// finish is the old FinishRun: the registry forgets the run, then the finish
// transaction (DESIGN 6.3) on the background writer within the pump's stop.
// It answers the status the finish resolved, or status when it failed.
func (s *Service) finish(dl wait.Deadline, ss *Session, status agent.RunState, cause agent.FinishCause) agent.RunState {
	s.runs.Delete(ss.user, ss.thread, ss.run)
	done, err := background(s, dl, agentstore.Runs{}.Finish(owner.Of(ss.user), ss.thread, ss.run, status, cause))
	if err == nil {
		s.finished(ss.user, ss.thread, done)
	}
	if err != nil || done.Status == "" {
		if err != nil {
			s.cfg.Log.Warn("agent run finish failed", "thread", ss.thread, "run", ss.run.String(), "error", err)
		}
		return status
	}
	return done.Status
}

// finished follows a committed finish: one answered cancelled forgets the
// thread's ref counter, bound or not, as the old DeleteScope on every
// cancelled finish (DESIGN 6.4 "Agent ref counters", amendment 553; legacy:
// agent_service.go:504-506, :531, ref/store.go:277-283).
func (s *Service) finished(user owner.UserID, thread string, done agentstore.Finished) {
	if done.Status == agent.RunCancelled {
		s.counters.Forget(user, thread)
	}
}

// CancelAnswer is POST /agent/chat/cancel's answer.
type CancelAnswer struct {
	Thread string
	Run    string
	Status string
}

// Cancel is POST /agent/chat/cancel (legacy: CancelRun): the row first, then
// the in-memory cancel when this process holds the run, else the finish at
// once. Missing, stale and other users' runs are all ErrNotFound.
func (s *Service) Cancel(dl wait.Deadline, user owner.UserID, thread, run string) (CancelAnswer, error) {
	rid, err := id.Parse(run)
	if err != nil {
		return CancelAnswer{}, notFound(err)
	}
	status, err := s.requestCancel(dl, user, thread, rid, true)
	if err != nil {
		return CancelAnswer{}, notFound(err)
	}
	return CancelAnswer{Thread: thread, Run: rid.String(), Status: status}, nil
}

// requestCancel writes the cancel request; local says whether this process's
// handle is still to be cancelled (the cancel route; a disconnect cancelled
// it first). A matched run with no handle is finished cancelled at once
// (agent-run E, FinishNoHandle).
func (s *Service) requestCancel(dl wait.Deadline, user owner.UserID, thread string, run id.ID, local bool) (string, error) {
	sc := owner.Of(user)
	req, err := foreground(s, dl, agentstore.Runs{}.RequestCancel(sc, thread, run))
	if err != nil {
		return "", err
	}
	if !req.Matched {
		return string(req.Status), nil
	}
	if local {
		if cancel, ok := s.runs.RequestCancel(user, thread, run); ok && cancel != nil {
			_, _ = cancel(adk.WithAgentCancelMode(adk.CancelImmediate), adk.WithRecursive())
			return string(agent.RunCancelRequested), nil
		}
	} else if s.runs.Live(user, thread, run) {
		return string(agent.RunCancelRequested), nil
	}
	s.runs.Delete(user, thread, run)
	done, err := foreground(s, wait.Cleanup.Start(s.cfg.Clock), agentstore.Runs{}.Finish(sc, thread, run, agent.RunCancelled, agent.FinishNoHandle))
	if err != nil {
		return "", err
	}
	s.finished(user, thread, done)
	return string(done.Status), nil
}

func (ss *Session) adkCancelFunc() adk.AgentCancelFunc { return ss.currentHandles().adkCancel }
