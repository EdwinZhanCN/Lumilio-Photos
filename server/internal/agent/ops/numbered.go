package ops

import (
	"lumilio.dev/server/internal/agent"
	agentcompose "lumilio.dev/server/internal/agent/compose"
	agentstore "lumilio.dev/server/internal/agent/store"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// refWrite is one of the two writes that number refs (DESIGN 6.4 "Agent ref
// counters", amendment 557): a producer tool's or a transformer's one ref
// (one), or the chat's transaction (chat), whose Floor only numbered fills.
// Exactly one of the two is set; toolRef and chatRefs make them.
type refWrite struct {
	thread string
	one    *oneRef
	chat   *agentcompose.ChatWrite
}

// oneRef is a tool's or a transformer's new ref.
type oneRef struct {
	plan          agent.Plan
	hint, summary string
	ids           []id.ID
	truncated     bool
}

// toolRef is the write of a tool's or a transformer's one ref of thread.
func toolRef(thread string, plan agent.Plan, hint, summary string, ids []id.ID, truncated bool) refWrite {
	return refWrite{thread: thread, one: &oneRef{plan: plan, hint: hint, summary: summary, ids: ids, truncated: truncated}}
}

// chatRefs is the chat's write; its Floor is ignored, as numbered sets it.
func chatRefs(in agentcompose.ChatWrite) refWrite {
	return refWrite{thread: in.Thread, chat: &in}
}

// size is how many numbers the write reserves: one for a tool's ref, one per
// NewRef for the chat (none for a chat with none).
func (w refWrite) size() int {
	if w.chat != nil {
		return len(w.chat.Refs)
	}
	return 1
}

// numberedOut is what a numbered write answered: Created for a tool's,
// Begun for the chat's.
type numberedOut struct {
	Created agentstore.Created
	Begun   agentcompose.Begun
}

// refWriter runs the two writes that number refs on their writer: the
// request lane of the tools and of the chat, as before (lane).
type refWriter interface {
	create(w db.Write[agentstore.Created]) (agentstore.Created, error)
	chat(w db.Write[agentcompose.Begun]) (agentcompose.Begun, error)
}

// lane is the service's request writer under the caller's deadline: a run's
// for a tool, the request's for the chat.
type lane struct {
	s  *Service
	dl wait.Deadline
}

func (l lane) create(w db.Write[agentstore.Created]) (agentstore.Created, error) {
	return foreground(l.s, l.dl, w)
}

func (l lane) chat(w db.Write[agentcompose.Begun]) (agentcompose.Begun, error) {
	return foreground(l.s, l.dl, w)
}

// largestSeq is the largest sequence of refs, 0 for none (a refused pin
// mention's zero entry has 0).
func largestSeq(refs []agent.Ref) int64 {
	var largest int64
	for _, r := range refs {
		largest = max(largest, r.Sequence)
	}
	return largest
}

// numbered is the numbering bracket (DESIGN 6.4 "Agent ref counters", the
// numbering invariant, amendment 557): the one function that names
// Refs.Create, agentcompose.Chat and the counters' Reserve, Settle and
// Release. It reserves w's n numbers on the thread's counter, builds the
// write with the reservation's floor, runs it on on, and ends the
// reservation with exactly one Settle (the write committed and created a
// ref, at the largest sequence it created) or Release (it failed, was
// refused, or created none), whatever the write answered; when that left
// no seeded reservation of the thread in flight, it notifies seededEnded,
// on which readRefs waits (amendment 559). A chat with no
// NewRef reserves nothing and writes floor 0: it creates no ref. Within one
// counter epoch no two committed creates then take one sequence, whatever
// runs beside the write, as the old mutex held from the reload through
// counter++ and the upsert kept (legacy: ref/store.go:104-136,
// inject/inject.go:161, :277).
func numbered(c *RefCounters, clk clock.Clock, on refWriter, user owner.UserID, w refWrite) (numberedOut, error) {
	sc := owner.Of(user)
	n := w.size()
	if n == 0 {
		in := *w.chat
		in.Floor = 0
		begun, err := on.chat(agentcompose.Chat(sc, in))
		return numberedOut{Begun: begun}, err
	}
	floor := c.Reserve(user, w.thread, n, clk.Now())
	var (
		out     numberedOut
		err     error
		largest int64
	)
	if w.chat != nil {
		in := *w.chat
		in.Floor = floor
		out.Begun, err = on.chat(agentcompose.Chat(sc, in))
		largest = largestSeq(out.Begun.Refs)
	} else {
		r := w.one
		out.Created, err = on.create(agentstore.Refs{}.Create(sc, w.thread, floor, r.plan, r.hint, r.summary, r.ids, r.truncated))
		largest = out.Created.Ref.Sequence
	}
	var seededEnded bool
	if err != nil || largest <= 0 {
		seededEnded = c.Release(user, w.thread, floor, n)
	} else {
		seededEnded = c.Settle(user, w.thread, floor, n, largest, clk.Now())
	}
	if seededEnded {
		// Outside the cell step: the reads waiting in readRefs step again
		// (amendment 559).
		c.seededEnded.Notify()
	}
	return out, err
}
