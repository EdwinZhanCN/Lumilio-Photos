package store

import (
	"fmt"
	"strings"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
)

// Checkpoints is the only Go writer of agent_checkpoints: the serialized state
// of an interrupted run, under its thread's checkpoint key (machine
// agent-checkpoint). The finish transaction deletes a thread's checkpoint
// itself (Runs.Finish, D or X); this type is the agent library's store, which
// reads and saves (R, I) and never deletes.
type Checkpoints struct{}

// ownKey is the check that a key is one of the scope's own: the key is
// "u:<user>:t:<thread>" (agent.CheckpointKey), so another user's key is not
// found, the same answer as a key that has no row.
func ownKey(sc owner.Scope, key string) error {
	user, err := userOf(sc)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(key, fmt.Sprintf("u:%d:t:", int64(user))) {
		return agent.ErrNotFound
	}
	return nil
}

// Get is the old GetCheckpoint: the blob under key, and whether there is one.
func (Checkpoints) Get(sc owner.Scope, key string) db.Read[[]byte] {
	return func(q db.Query) ([]byte, error) {
		if err := ownKey(sc, key); err != nil {
			return nil, err
		}
		r, err := getCheckpoint(q, getCheckpointParams{ID: key})
		if noRows(err) {
			return nil, agent.ErrNotFound
		}
		return r.Data, err
	}
}

// Put is event I interrupt-save: whether the key has a checkpoint is read and
// stepped (agent.DecideCheckpointSave), and the blob is written under key,
// replacing any. A checkpoint goes only in the finish transaction
// (agent-checkpoint D and X, Runs.Finish).
func (Checkpoints) Put(sc owner.Scope, key string, data []byte) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if err := ownKey(sc, key); err != nil {
			return struct{}{}, err
		}
		cur, err := checkpointExists(tx, checkpointExistsParams{ID: key})
		if err != nil {
			return struct{}{}, err
		}
		to, err := agent.DecideCheckpointSave(cur.Present)
		if err != nil {
			return struct{}{}, err
		}
		if to != agent.CheckpointPresent {
			return struct{}{}, fmt.Errorf("%w: I interrupt-save left %v", agent.ErrTarget, to)
		}
		if err := putCheckpoint(tx, putCheckpointParams{ID: key, Data: data, UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
			return struct{}{}, fmt.Errorf("save agent checkpoint: %w", err)
		}
		return struct{}{}, nil
	}
}
