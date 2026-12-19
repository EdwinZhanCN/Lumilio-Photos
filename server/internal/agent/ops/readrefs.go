package ops

import (
	"fmt"

	"lumilio.dev/server/internal/agent"
	agentcompose "lumilio.dev/server/internal/agent/compose"
	agentstore "lumilio.dev/server/internal/agent/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// refRead is one of the three reads that raise a thread's counter (DESIGN
// 6.4 "Agent ref counters", the read bracket, amendment 559): a get of one
// ref by id (the HTTP hydration, a tool's or an effect tool's read), a pin
// create from a ref (pin), or the chat's ledger list (ledger). getRef,
// pinRef and ledgerRef make them.
// Each judges visibility at the instant the bracket takes once its BeginRead
// answered, after any wait, as the old Get and List read their clock once
// they held the scope's mutex (legacy: ref/store.go:164-168, :226-235).
type refRead struct {
	thread string
	ref    string
	pin    *agentstore.NewPin
	ledger bool
}

// getRef is the get of ref of thread.
func getRef(thread, ref string) refRead { return refRead{thread: thread, ref: ref} }

// pinRef is the pin create of n from its ref; the bracket sets n.Now.
func pinRef(n agentstore.NewPin) refRead { return refRead{thread: n.Thread, pin: &n} }

// ledgerRef is the chat's ledger list of thread.
func ledgerRef(thread string) refRead { return refRead{thread: thread, ledger: true} }

// readOut is what a bracketed read answered: Got for a get, Pin for a pin
// create, Ledger for the ledger list.
type readOut struct {
	Got    agentcompose.RefRead
	Pin    agentcompose.PinMade
	Ledger []agent.Ref
}

// refReader runs the three reads on what they read: a snapshot of the
// caller's reader for a get and the ledger, the foreground writer for a pin
// create. The bracket takes it as numbered takes its writer, so a test
// opens the read's window (DESIGN 6.4 "The test of the invariant").
type refReader interface {
	get(dl wait.Deadline, r db.Read[agentcompose.RefRead]) (agentcompose.RefRead, error)
	list(dl wait.Deadline, r db.Read[[]agent.Ref]) ([]agent.Ref, error)
	pin(dl wait.Deadline, w db.Write[agentcompose.PinMade]) (agentcompose.PinMade, error)
}

// catalogReads is the service's refReader: r is the request's reader for the
// HTTP hydration and the generation's for a tool's read and the ledger.
type catalogReads struct {
	s *Service
	r *catalog.Reader
}

func (c catalogReads) get(dl wait.Deadline, r db.Read[agentcompose.RefRead]) (agentcompose.RefRead, error) {
	return view(c.r, dl, r)
}

func (c catalogReads) list(dl wait.Deadline, r db.Read[[]agent.Ref]) ([]agent.Ref, error) {
	return view(c.r, dl, r)
}

func (c catalogReads) pin(dl wait.Deadline, w db.Write[agentcompose.PinMade]) (agentcompose.PinMade, error) {
	return foreground(c.s, dl, w)
}

// readRefs is the read bracket (DESIGN 6.4 "Agent ref counters", amendment
// 559): the one function that names agentcompose.RefOf,
// agentcompose.PinFromRef, the ledger's agentstore.Refs.List and the
// counters' BeginRead and EndRead. It begins the read with BeginRead; while
// a seeded reservation of the thread is in flight it waits on seededEnded,
// within ReadSnapshot of dl, and steps again. Then it runs the read on on
// and ends it with exactly one EndRead, whatever the read answered: the
// answered ref's sequence, the largest the ledger read before any
// membership filter, or 0 for a read that refused, failed or read none. A
// wait that ends first runs no read and ends nothing, and answers the
// wait's error, which each caller answers as its read's failure. So no
// read's window overlaps a seeded create's, as the old mutex held from the
// row read through the raise kept (legacy: ref/store.go:164-165, :199-219,
// :226-235, :296-314). It is never called with a reservation of the caller
// in flight, so a read never waits on its own create.
func readRefs(c *RefCounters, clk clock.Clock, on refReader, dl wait.Deadline, user owner.UserID, rd refRead) (readOut, error) {
	sc := owner.Of(user)
	ended := c.seededEnded.Waiter()
	bound := dl.Within(wait.ReadSnapshot)
	for !c.BeginRead(user, rd.thread, clk.Now()) {
		// TODO(port): the old Get waited on the scope's mutex with no bound
		// (ref/store.go:164); here a read of a thread whose seeded creates
		// keep overlapping for the whole ReadSnapshot fails as its read
		// would (amendment 559).
		if err := ended.Wait(bound); err != nil {
			return readOut{}, fmt.Errorf("agent: read of thread %q waited on its seeded creates: %w", rd.thread, err)
		}
	}
	// The instant the read judges visibility at: after the wait, so a ref
	// that expired while the read waited is not answered.
	now := clk.Now()
	var (
		out readOut
		err error
		seq int64
	)
	switch {
	case rd.pin != nil:
		n := *rd.pin
		n.Now = now
		out.Pin, err = on.pin(dl, agentcompose.PinFromRef(sc, n))
		if err == nil {
			seq = out.Pin.Seq
		}
	case rd.ledger:
		out.Ledger, err = on.list(dl, agentstore.Refs{}.List(sc, rd.thread, now))
		if err == nil {
			seq = largestSeq(out.Ledger)
		}
	default:
		out.Got, err = on.get(dl, agentcompose.RefOf(sc, rd.thread, rd.ref, now))
		if err == nil && out.Got.Authorized {
			seq = out.Got.Ref.Sequence
		}
	}
	c.EndRead(user, rd.thread, seq, clk.Now())
	return out, err
}
