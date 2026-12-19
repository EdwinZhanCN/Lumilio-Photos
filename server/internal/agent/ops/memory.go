package ops

import (
	"fmt"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

// step takes the one outcome of a memory machine's cell: these machines have
// no guard with two outcomes, so a cell is a state or a refusal.
func step[S, E comparable](t *table.Table[S, E], from S, ev E) (S, error) {
	outcomes, refusal := t.Step(from, ev)
	if refusal != nil {
		return from, refusal
	}
	if len(outcomes) != 1 {
		return from, fmt.Errorf("%s: %v x %v has %d outcomes", t.Name(), from, ev, len(outcomes))
	}
	return outcomes[0].State, nil
}

// ConversationTTL is how long a thread's model history is kept after its last
// access, the old DefaultConversationTTL (DESIGN 6.4 "Agent conversations",
// amendment 551; legacy: core/conversation.go:35-37). A lifetime of memory,
// not a wait: the caller passes the clock's instant into each cell step.
const ConversationTTL = 2 * time.Hour

type threadKey struct {
	user   owner.UserID
	thread string
}

type conversation struct {
	state      agent.ConversationState
	messages   []*schema.Message
	lastAccess time.Time
}

// conversationBook is the value of the conversations' cell. Its methods are
// the cell's steps; each reads no clock.
type conversationBook map[threadKey]*conversation

// Conversations is the model history of each thread, in memory, in one cell
// (agent-conversation, DESIGN 6.4; legacy: core/conversation.go).
type Conversations struct {
	book *cell.Cell[conversationBook]
}

// NewConversations makes an empty store.
func NewConversations() *Conversations {
	return &Conversations{book: cell.New(conversationBook{})}
}

// elapse is event T on an entry past its lifetime at now.
func (b conversationBook) elapse(conv *conversation, now time.Time) {
	if conv.state == agent.ConversationPresent && now.Sub(conv.lastAccess) > ConversationTTL {
		if to, err := step(agent.ConversationTable, conv.state, agent.ConversationOnTTtlElapse); err == nil {
			conv.state = to
		}
	}
}

// messages is event M at now.
func (b conversationBook) messages(k threadKey, now time.Time) []*schema.Message {
	conv := b[k]
	from := agent.ConversationAbsent
	if conv != nil {
		b.elapse(conv, now)
		from = conv.state
	}
	to, err := step(agent.ConversationTable, from, agent.ConversationOnMMessagesRead)
	if err != nil || to == agent.ConversationAbsent {
		delete(b, k)
		return nil
	}
	conv.state, conv.lastAccess = to, now
	return sanitizeForReplay(conv.messages)
}

// replace is event R at now.
func (b conversationBook) replace(k threadKey, messages []*schema.Message, now time.Time) {
	from := agent.ConversationAbsent
	if conv := b[k]; conv != nil {
		from = conv.state
	}
	to, err := step(agent.ConversationTable, from, agent.ConversationOnRReplace)
	if err != nil {
		return
	}
	kept := make([]*schema.Message, 0, len(messages))
	for _, m := range messages {
		if m == nil || m.Role == schema.System {
			continue
		}
		kept = append(kept, m)
	}
	b[k] = &conversation{state: to, messages: kept, lastAccess: now}
}

// sweep is event S on every entry at now: an entry past its lifetime is first
// T, then S deletes it; one within it stays. It answers how many it deleted.
func (b conversationBook) sweep(now time.Time) int {
	n := 0
	for k, conv := range b {
		b.elapse(conv, now)
		to, err := step(agent.ConversationTable, conv.state, agent.ConversationOnSSweep)
		if err != nil {
			continue
		}
		if to == agent.ConversationAbsent {
			delete(b, k)
			n++
			continue
		}
		conv.state = to
	}
	return n
}

// Messages is event M: the history safe to send again, nil when there is
// none; an entry past its lifetime at now is first T, then deleted by M.
func (c *Conversations) Messages(user owner.UserID, thread string, now time.Time) []*schema.Message {
	k := threadKey{user, thread}
	return cell.Do(c.book, func(b *conversationBook) []*schema.Message { return b.messages(k, now) })
}

// Replace is event R: the history becomes the run's end state, without its
// system messages.
func (c *Conversations) Replace(user owner.UserID, thread string, messages []*schema.Message, now time.Time) {
	k := threadKey{user, thread}
	cell.Do(c.book, func(b *conversationBook) struct{} {
		b.replace(k, messages, now)
		return struct{}{}
	})
}

// Sweep is event S, the conversations' step of agent-janitor (DESIGN 6.4,
// 8.2 step 8): the entries past their lifetime at now are deleted.
func (c *Conversations) Sweep(now time.Time) int {
	return cell.Do(c.book, func(b *conversationBook) int { return b.sweep(now) })
}

// sanitizeForReplay drops a tail of tool calls whose results never came
// (legacy: conversation.go:123-170).
func sanitizeForReplay(messages []*schema.Message) []*schema.Message {
	end := len(messages)
	for end > 0 {
		last := messages[end-1]
		switch {
		case last.Role == schema.Assistant && len(last.ToolCalls) > 0 && !toolCallsResolved(messages, end-1):
			end--
		case last.Role == schema.Tool && !hasMatchingToolCall(messages[:end-1], last):
			end--
		default:
			return append([]*schema.Message(nil), messages[:end]...)
		}
	}
	return nil
}

func toolCallsResolved(messages []*schema.Message, idx int) bool {
	pending := make(map[string]struct{}, len(messages[idx].ToolCalls))
	for _, call := range messages[idx].ToolCalls {
		pending[call.ID] = struct{}{}
	}
	for _, m := range messages[idx+1:] {
		if m.Role == schema.Tool {
			delete(pending, m.ToolCallID)
		}
	}
	return len(pending) == 0
}

func hasMatchingToolCall(messages []*schema.Message, toolMsg *schema.Message) bool {
	for _, m := range messages {
		if m.Role != schema.Assistant {
			continue
		}
		for _, call := range m.ToolCalls {
			if call.ID == toolMsg.ToolCallID {
				return true
			}
		}
	}
	return false
}

type runKey struct {
	user   owner.UserID
	thread string
	run    id.ID
}

type registryEntry struct {
	state  agent.RegistryState
	cancel adk.AgentCancelFunc
}

// registryBook is the value of the registry's cell; its methods are the
// cell's steps.
type registryBook map[runKey]*registryEntry

func (b registryBook) stateOf(k runKey) agent.RegistryState {
	if e := b[k]; e != nil {
		return e.state
	}
	return agent.RegistryAbsent
}

func (b registryBook) register(k runKey, cancel adk.AgentCancelFunc) {
	if to, err := step(agent.RegistryTable, b.stateOf(k), agent.RegistryOnGRegister); err == nil {
		b[k] = &registryEntry{state: to, cancel: cancel}
	}
}

func (b registryBook) requestCancel(k runKey) (adk.AgentCancelFunc, bool) {
	to, err := step(agent.RegistryTable, b.stateOf(k), agent.RegistryOnQRequestCancel)
	if err != nil {
		return nil, false
	}
	e := b[k]
	e.state = to
	return e.cancel, true
}

func (b registryBook) pollCancelled(k runKey) bool {
	to, err := step(agent.RegistryTable, b.stateOf(k), agent.RegistryOnPPollCancelled)
	return err == nil && to == agent.RegistryCancelFlagged
}

func (b registryBook) remove(k runKey) {
	if to, err := step(agent.RegistryTable, b.stateOf(k), agent.RegistryOnDDelete); err == nil && to == agent.RegistryAbsent {
		delete(b, k)
	}
}

// cancelHandle is what a request-cancel step answers.
type cancelHandle struct {
	cancel adk.AgentCancelFunc
	ok     bool
}

// Registry is the cancel handle of each live run of this process, in one cell
// (agent-run-registry; legacy: core/run_registry.go).
type Registry struct {
	book *cell.Cell[registryBook]
}

// NewRegistry makes an empty registry.
func NewRegistry() *Registry { return &Registry{book: cell.New(registryBook{})} }

// Register is event G.
func (r *Registry) Register(user owner.UserID, thread string, run id.ID, cancel adk.AgentCancelFunc) {
	k := runKey{user, thread, run}
	cell.Do(r.book, func(b *registryBook) struct{} {
		b.register(k, cancel)
		return struct{}{}
	})
}

// RequestCancel is event Q: the run's cancel handle, flagged, or false when
// this process holds none (the absent cell's refusal).
func (r *Registry) RequestCancel(user owner.UserID, thread string, run id.ID) (adk.AgentCancelFunc, bool) {
	k := runKey{user, thread, run}
	h := cell.Do(r.book, func(b *registryBook) cancelHandle {
		c, ok := b.requestCancel(k)
		return cancelHandle{cancel: c, ok: ok}
	})
	return h.cancel, h.ok
}

// CancelRequested is event P.
func (r *Registry) CancelRequested(user owner.UserID, thread string, run id.ID) bool {
	k := runKey{user, thread, run}
	return cell.Do(r.book, func(b *registryBook) bool { return b.pollCancelled(k) })
}

// Live says whether this process still holds the run (a read; no event).
func (r *Registry) Live(user owner.UserID, thread string, run id.ID) bool {
	k := runKey{user, thread, run}
	return cell.Do(r.book, func(b *registryBook) bool { return b.stateOf(k) != agent.RegistryAbsent })
}

// Delete is event D.
func (r *Registry) Delete(user owner.UserID, thread string, run id.ID) {
	k := runKey{user, thread, run}
	cell.Do(r.book, func(b *registryBook) struct{} {
		b.remove(k)
		return struct{}{}
	})
}
