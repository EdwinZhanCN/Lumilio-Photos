package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// ErrScope refuses a call whose scope names no user: every row of this store
// has an owner, and the owner column is bound from the scope, never from an
// integer of the caller's own (INV-07).
var ErrScope = errors.New("agent: this statement is made in the scope of one user")

func userOf(sc owner.Scope) (owner.UserID, error) {
	u, ok := sc.User()
	if !ok {
		return 0, ErrScope
	}
	return u, nil
}

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("agent store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

// Thread is a row of agent_threads.
type Thread struct {
	User          owner.UserID
	ID            string
	CheckpointKey string
	Mode          agent.ModeState
	Context       json.RawMessage
	Mentions      json.RawMessage
	PolicyVersion int64
	Status        agent.ThreadState
	// ActiveRun is the run the thread names, the zero id when none.
	ActiveRun id.ID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Threads is the only Go writer of agent_threads.
type Threads struct{}

func threadOf(user owner.UserID, r getThreadRow) (Thread, error) {
	t := Thread{User: user, ID: r.ThreadID, CheckpointKey: r.CheckpointKey, PolicyVersion: r.PolicyVersion,
		Context: json.RawMessage(r.ContextBindings), Mentions: json.RawMessage(r.MentionBindings),
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time}
	var err error
	if t.Mode, err = agent.ParseMode(r.Mode); err != nil {
		return Thread{}, err
	}
	if t.Status, err = agent.ThreadOf(r.Status, r.ActiveRunID != nil); err != nil {
		return Thread{}, err
	}
	if r.ActiveRunID != nil {
		if t.ActiveRun, err = parseID(*r.ActiveRunID); err != nil {
			return Thread{}, err
		}
	}
	return t, nil
}

// loadThread reads a thread of the user. found is false for a thread id that
// names no row of theirs, the (none) row of agent-thread-status and
// agent-thread-mode, whose Thread has Status ThreadNone and Mode ModeNone.
func loadThread(q db.Query, user owner.UserID, thread string) (Thread, bool, error) {
	r, err := getThread(q, getThreadParams{UserID: int64(user), ThreadID: thread})
	if noRows(err) {
		return Thread{User: user, ID: thread, Status: agent.ThreadNone, Mode: agent.ModeNone}, false, nil
	}
	if err != nil {
		return Thread{}, false, err
	}
	t, err := threadOf(user, r)
	return t, err == nil, err
}

// existingThread is loadThread where a missing thread is agent.ErrNotFound.
func existingThread(q db.Query, user owner.UserID, thread string) (Thread, error) {
	t, found, err := loadThread(q, user, thread)
	if err != nil {
		return Thread{}, err
	}
	if !found {
		return Thread{}, agent.ErrNotFound
	}
	return t, nil
}

// Get is the old GetAgentThread: the thread of the scope's user, or
// agent.ErrNotFound for a thread that is not theirs.
func (Threads) Get(sc owner.Scope, thread string) db.Read[Thread] {
	return func(q db.Query) (Thread, error) {
		user, err := userOf(sc)
		if err != nil {
			return Thread{}, err
		}
		return existingThread(q, user, thread)
	}
}

// normalizeBinding is the old normalizeThreadBinding: an absent or `null`
// binding is the empty array.
func normalizeBinding(b json.RawMessage) json.RawMessage {
	t := bytes.TrimSpace(b)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return json.RawMessage("[]")
	}
	return b
}

// Ensure is the old UpsertAgentThread behind POST /agent/chat (events U
// ensure-thread of agent-thread-status; N, S, M and I of agent-thread-mode). A
// thread with no row is inserted active with no run and the requested mode,
// both stepped from (none) (amendment 515); an existing one has its mode and
// bindings rewritten while no run is bound, its status untouched. A thread with
// a run bound is agent.ErrThreadBusy and nothing is written; a mode outside the
// set is agent.ErrInvalid, decided first.
func (Threads) Ensure(sc owner.Scope, thread, mode string, context, mentions json.RawMessage) db.Write[Thread] {
	return func(tx db.Tx) (Thread, error) {
		user, err := userOf(sc)
		if err != nil {
			return Thread{}, err
		}
		cur, found, err := loadThread(tx, user, thread)
		if err != nil {
			return Thread{}, err
		}
		_, want, err := agent.DecideEnsureThread(cur.Status, cur.Mode, mode)
		if err != nil {
			return Thread{}, err
		}
		now := db.TimeOf(tx.Now())
		ctxJSON, mentionsJSON := db.JSON(normalizeBinding(context)), db.JSON(normalizeBinding(mentions))
		key := agent.CheckpointKey(int64(user), thread)
		if !found {
			if err := createThread(tx, createThreadParams{UserID: int64(user), ThreadID: thread, CheckpointKey: key,
				Mode: string(want), ContextBindings: ctxJSON, MentionBindings: mentionsJSON,
				PolicyVersion: int64(agent.PolicyVersion), CreatedAt: now}); err != nil {
				return Thread{}, fmt.Errorf("ensure agent thread: %w", err)
			}
		} else if err := rewriteThread(tx, rewriteThreadParams{UserID: int64(user), ThreadID: thread, Mode: string(want),
			ContextBindings: ctxJSON, MentionBindings: mentionsJSON, PolicyVersion: int64(agent.PolicyVersion),
			CheckpointKey: key, UpdatedAt: now}); err != nil {
			return Thread{}, fmt.Errorf("ensure agent thread: %w", err)
		}
		return existingThread(tx, user, thread)
	}
}
