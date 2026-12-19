package store

import (
	"encoding/json"
	"fmt"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Refs is the only Go writer of agent_refs: the durable half of a thread's refs
// (machine agent-ref). The hot copies, the budgets and the idle expiry are
// agent-svc's, in memory; a row is what survives them. A release or a delete of
// a thread's refs is a step of Runs.Finish.
type Refs struct{}

func refOf(user owner.UserID, thread string, refID string, seq int64, plan db.JSON, ids db.IDs, summary string,
	truncated int64, created, accessed db.Time) (agent.Ref, error) {
	ref := agent.Ref{ID: refID, Sequence: seq, Summary: summary, UserID: int64(user), ThreadID: thread,
		AssetIDs: []id.ID(ids), Truncated: truncated != 0, CreatedAt: created.Time, LastAccess: accessed.Time}
	if err := json.Unmarshal(plan, &ref.Plan); err != nil {
		return agent.Ref{}, fmt.Errorf("agent store: ref plan: %w", err)
	}
	return ref, nil
}

// visibleRef reads a ref by the old predicate of GetAgentRef (unexpired at now,
// or the thread is active or awaiting confirmation; agent.RefVisible).
func visibleRef(q db.Query, user owner.UserID, thread, ref string, now time.Time) (agent.Ref, error) {
	r, err := getRef(q, getRefParams{UserID: int64(user), ThreadID: thread, RefID: ref, Now: db.TimeOf(now)})
	if noRows(err) {
		return agent.Ref{}, agent.ErrNotFound
	}
	if err != nil {
		return agent.Ref{}, err
	}
	return refOf(user, thread, r.RefID, r.Sequence, r.Plan, r.AssetIDs, r.Summary, r.Truncated, r.CreatedAt, r.LastAccessedAt)
}

// Get is the old GetAgentRef (events G get): the visible ref of one of the
// scope's threads, agent.ErrNotFound for a missing, expired or foreign one, which
// all answer alike (INV-4).
func (Refs) Get(sc owner.Scope, thread, ref string, now time.Time) db.Read[agent.Ref] {
	return func(q db.Query) (agent.Ref, error) {
		user, err := userOf(sc)
		if err != nil {
			return agent.Ref{}, err
		}
		return visibleRef(q, user, thread, ref, now)
	}
}

// List is the old ListAgentRefs (event L): the thread's visible refs in creation
// order. Every row is checked on every read, so an expired ref is not listed
// (questions.md E19, amendment 518).
func (Refs) List(sc owner.Scope, thread string, now time.Time) db.Read[[]agent.Ref] {
	return func(q db.Query) ([]agent.Ref, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		rows, err := listRefs(q, listRefsParams{UserID: int64(user), ThreadID: thread, Now: db.TimeOf(now)})
		if err != nil {
			return nil, err
		}
		out := make([]agent.Ref, 0, len(rows))
		for _, r := range rows {
			ref, err := refOf(user, thread, r.RefID, r.Sequence, r.Plan, r.AssetIDs, r.Summary, r.Truncated, r.CreatedAt, r.LastAccessedAt)
			if err != nil {
				return nil, err
			}
			out = append(out, ref)
		}
		return out, nil
	}
}

// Created is a ref Create made and the handles it trimmed off the thread.
type Created struct {
	Ref     agent.Ref
	Trimmed []string
}

// Create is event C create with P purge-expired before it and T trim after it:
// the members are authorized as a whole (a member that is not the owner's
// active Asset is agent.ErrUnauthorized), the plan envelope is normalized, the
// thread's expired rows are deleted (P, questions.md E20, amendment 518), and
// the ref takes its sequence: floor + 1 when floor > 0 (the thread's counter,
// seeded, which agent-svc's ops.RefCounters gave), else one more than the
// largest sequence of the rows left (an unseeded counter's lazy reload;
// DESIGN 6.4, amendments 518, 553). It is written with an expiry of RefTTL;
// when its id names a row (a seeded sequence and the same hint) the write is
// the old upsert, which keeps that row's created_at and sequence. The thread
// is then trimmed to MaxRefsPerThread rows, least recently used first. hint
// only colours the handle. Created.Ref is the ref as this create made it.
func (Refs) Create(sc owner.Scope, thread string, floor int64, plan agent.Plan, hint, summary string, ids []id.ID, truncated bool) db.Write[Created] {
	return func(tx db.Tx) (Created, error) {
		user, err := userOf(sc)
		if err != nil {
			return Created{}, err
		}
		if err := agent.CheckSnapshot(ids); err != nil {
			return Created{}, err
		}
		th, err := existingThread(tx, user, thread)
		if err != nil {
			return Created{}, err
		}
		members, err := authorized(tx, user, ids)
		if err != nil {
			return Created{}, err
		}
		normal, err := plan.Normalize(int64(user))
		if err != nil {
			return Created{}, err
		}
		planJSON, err := json.Marshal(normal)
		if err != nil {
			return Created{}, err
		}
		now := tx.Now()
		if err := purgeExpired(tx, user, th, now); err != nil {
			return Created{}, err
		}
		seq := floor + 1
		if floor <= 0 {
			next, err := nextRefSequence(tx, nextRefSequenceParams{UserID: int64(user), ThreadID: thread})
			if err != nil {
				return Created{}, err
			}
			seq = next.NextSequence
		}
		refID := agent.RefID(seq, hint)
		from := agent.RefAbsent
		switch old, err := refExpiry(tx, refExpiryParams{UserID: int64(user), ThreadID: thread, RefID: refID}); {
		case noRows(err):
		case err != nil:
			return Created{}, err
		default:
			from = agent.RefOf(true, old.ExpiresAt.Time, now, th.Status, false)
		}
		to, err := agent.DecideRefCreate(from)
		if err != nil {
			return Created{}, err
		}
		if to != agent.RefHot {
			return Created{}, fmt.Errorf("%w: create left %v", agent.ErrTarget, to)
		}
		ref := agent.Ref{ID: refID, UserID: int64(user), ThreadID: thread, Plan: normal,
			AssetIDs: append([]id.ID(nil), members...), Truncated: truncated, CreatedAt: db.TimeOf(now).Time,
			LastAccess: db.TimeOf(now).Time, Summary: summary, Sequence: seq}
		if err := insertRef(tx, insertRefParams{UserID: int64(user), ThreadID: thread, RefID: ref.ID, Sequence: seq,
			Plan: db.JSON(planJSON), AssetIDs: db.IDs(members), Summary: summary, Truncated: boolInt(truncated),
			CreatedAt: db.TimeOf(now), ExpiresAt: db.TimeOf(agent.RefExpiry(now))}); err != nil {
			return Created{}, fmt.Errorf("create agent ref: %w", err)
		}
		past, err := refsPastCap(tx, refsPastCapParams{UserID: int64(user), ThreadID: thread, Keep: int64(agent.MaxRefsPerThread)})
		if err != nil {
			return Created{}, err
		}
		var trimmed []string
		for _, r := range past {
			to, err := agent.DecideRefTrim(agent.RefOf(true, r.ExpiresAt.Time, now, th.Status, false))
			if err != nil {
				return Created{}, err
			}
			if to != agent.RefAbsent {
				return Created{}, fmt.Errorf("%w: trim left %v", agent.ErrTarget, to)
			}
			if err := deleteRef(tx, deleteRefParams{UserID: int64(user), ThreadID: thread, RefID: r.RefID}); err != nil {
				return Created{}, fmt.Errorf("trim agent refs: %w", err)
			}
			trimmed = append(trimmed, r.RefID)
		}
		return Created{Ref: ref, Trimmed: trimmed}, nil
	}
}

// purgeExpired is event P purge-expired of every row of the thread: a row that
// is invisible at now (agent.RefOf: expires_at <= now and the thread neither
// active nor awaiting confirmation) is deleted, a visible one is left
// (questions.md E20, amendment 518).
func purgeExpired(tx db.Tx, user owner.UserID, th Thread, now time.Time) error {
	rows, err := threadRefExpiries(tx, threadRefExpiriesParams{UserID: int64(user), ThreadID: th.ID})
	if err != nil {
		return err
	}
	for _, r := range rows {
		to, err := agent.DecideRefPurge(agent.RefOf(true, r.ExpiresAt.Time, now, th.Status, false))
		if err != nil {
			return err
		}
		if to != agent.RefAbsent {
			continue
		}
		if err := deleteRef(tx, deleteRefParams{UserID: int64(user), ThreadID: th.ID, RefID: r.RefID}); err != nil {
			return fmt.Errorf("purge expired agent refs: %w", err)
		}
	}
	return nil
}

// Sweep is event S sweep (the janitor's DeleteExpiredAgentRefs): the refs that
// expired at now, of threads that are neither active nor awaiting confirmation.
// It reads every user's rows and so takes the system scope.
func (Refs) Sweep(sc owner.Scope, now time.Time) db.Write[int64] {
	return func(tx db.Tx) (int64, error) {
		if !sc.IsSystem() {
			return 0, ErrScope
		}
		n, err := sweepRefs(tx, sweepRefsParams{ExpiresAt: db.TimeOf(now)})
		if err != nil {
			return 0, fmt.Errorf("sweep agent refs: %w", err)
		}
		return n, nil
	}
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
