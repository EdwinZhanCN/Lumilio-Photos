package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/album"
	albumstore "lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	musicstore "lumilio.dev/server/internal/music/store"
)

// Effect is a row of agent_pending_effects.
type Effect struct {
	ID            id.ID
	User          owner.UserID
	Thread        string
	InitiatingRun id.ID
	ExecutingRun  id.ID // zero until a commit binds it
	Tool          string
	Class         string
	PolicyVersion int64
	Membership    []id.ID
	Payload       json.RawMessage
	Target        json.RawMessage
	Key           string
	Status        agent.EffectState
	Receipt       json.RawMessage // nil until written
	CreatedAt     time.Time
	CommittedAt   time.Time
	UpdatedAt     time.Time
}

// Effects is the only Go writer of agent_pending_effects, and the one place a
// confirmed effect changes the tables of asset-core, album and music-core
// (followers.tsv: the commit of an effect is a composition of agent-core, which
// is built after the three).
type Effects struct{}

func effectOf(user owner.UserID, thread string, r getEffectRow) (Effect, error) {
	e := Effect{User: user, Thread: thread, Tool: r.ToolName, Class: r.EffectClass, PolicyVersion: r.PolicyVersion,
		Membership: []id.ID(r.MembershipSnapshot), Payload: json.RawMessage(r.Payload), Target: json.RawMessage(r.Target),
		Key: r.IdempotencyKey, Receipt: json.RawMessage(r.Receipt),
		CreatedAt: r.CreatedAt.Time, CommittedAt: r.CommittedAt.Time, UpdatedAt: r.UpdatedAt.Time}
	var err error
	if e.ID, err = parseID(r.EffectID); err != nil {
		return Effect{}, err
	}
	if e.InitiatingRun, err = parseID(r.InitiatingRunID); err != nil {
		return Effect{}, err
	}
	if r.ExecutingRunID != nil {
		if e.ExecutingRun, err = parseID(*r.ExecutingRunID); err != nil {
			return Effect{}, err
		}
	}
	if e.Status, err = agent.EffectOf(r.Status); err != nil {
		return Effect{}, err
	}
	return e, nil
}

// loadEffect reads an effect of the user's thread. An effect id that names no
// row of theirs is the (none) row of agent-pending-effect: the Effect has
// Status EffectNone.
func loadEffect(q db.Query, user owner.UserID, thread string, effect id.ID) (Effect, error) {
	r, err := getEffect(q, getEffectParams{EffectID: effect.String(), UserID: int64(user), ThreadID: thread})
	if noRows(err) {
		return Effect{ID: effect, User: user, Thread: thread, Status: agent.EffectNone}, nil
	}
	if err != nil {
		return Effect{}, err
	}
	return effectOf(user, thread, r)
}

// existingEffect is loadEffect where a missing effect is agent.ErrNotFound.
func existingEffect(q db.Query, user owner.UserID, thread string, effect id.ID) (Effect, error) {
	e, err := loadEffect(q, user, thread, effect)
	if err != nil {
		return Effect{}, err
	}
	if e.Status == agent.EffectNone {
		return Effect{}, agent.ErrNotFound
	}
	return e, nil
}

// Get is the old GetPendingAgentEffectForUpdate behind GET /agent/effects/{id}:
// the effect of one of the scope's threads, agent.ErrNotFound otherwise.
func (Effects) Get(sc owner.Scope, thread string, effect id.ID) db.Read[Effect] {
	return func(q db.Query) (Effect, error) {
		user, err := userOf(sc)
		if err != nil {
			return Effect{}, err
		}
		return existingEffect(q, user, thread, effect)
	}
}

// Receipt is the receipt the effects route answers with and the status of the
// row (agent_service.go GetEffectReceipt).
func (Effects) Receipt(sc owner.Scope, thread string, effect id.ID) db.Read[agent.EffectReceipt] {
	return func(q db.Query) (agent.EffectReceipt, error) {
		user, err := userOf(sc)
		if err != nil {
			return agent.EffectReceipt{}, err
		}
		e, err := existingEffect(q, user, thread, effect)
		if err != nil {
			return agent.EffectReceipt{}, err
		}
		return agent.ReceiptOf(e.ID, e.Tool, string(e.Status), e.Receipt)
	}
}

// Prepare is the old EffectRuntime.Prepare: the tool's policy bounds
// the membership (INV-63), every member must be one of the user's active Assets,
// and the effect is written pending under its idempotency key, stepped from
// (none) (C prepare, amendment 515). The same arguments again are the same row
// (event P prepare-dup: only updated_at moves). Event R retention deletes
// nothing (amendment 464).
// TODO(port): the old intent (receipts bounded to 30 days) is not implemented
// because the old server never achieved it.
// It returns the effect's id.
func (Effects) Prepare(sc owner.Scope, thread string, run id.ID, tool string, membership []id.ID, payload, target json.RawMessage) db.Write[id.ID] {
	return func(tx db.Tx) (id.ID, error) {
		user, err := userOf(sc)
		if err != nil {
			return id.ID{}, err
		}
		now := db.TimeOf(tx.Now())
		policy, err := agent.DecidePrepare(tool, len(membership))
		if err != nil {
			return id.ID{}, err
		}
		if _, err := authorized(tx, user, membership); err != nil {
			return id.ID{}, err
		}
		if !json.Valid(payload) || !json.Valid(target) {
			return id.ID{}, fmt.Errorf("%w: effect payload and target are JSON", agent.ErrInvalid)
		}
		key := agent.IdempotencyKey(int64(user), thread, run, tool, payload, target, membership)
		from, eid := agent.EffectNone, ""
		existing, err := effectByKey(tx, effectByKeyParams{IdempotencyKey: key, UserID: int64(user)})
		switch {
		case noRows(err):
		case err != nil:
			return id.ID{}, err
		default:
			if from, err = agent.EffectOf(existing.Status); err != nil {
				return id.ID{}, err
			}
			eid = existing.EffectID
		}
		to, err := agent.DecidePrepareEffect(from)
		if err != nil {
			return id.ID{}, err
		}
		if from != agent.EffectNone {
			if err := touchEffect(tx, touchEffectParams{EffectID: eid, UpdatedAt: now}); err != nil {
				return id.ID{}, fmt.Errorf("prepare agent effect: %w", err)
			}
			return parseID(eid)
		}
		fresh := tx.NewID()
		if err := insertEffect(tx, insertEffectParams{EffectID: fresh.String(), UserID: int64(user), ThreadID: thread,
			InitiatingRunID: run.String(), ToolName: tool, EffectClass: policy.Class, PolicyVersion: int64(policy.PolicyVersion),
			MembershipSnapshot: db.IDs(membership), Payload: db.JSON(payload), Target: db.JSON(target), IdempotencyKey: key,
			Status: string(to), CreatedAt: now}); err != nil {
			return id.ID{}, fmt.Errorf("prepare agent effect: %w", err)
		}
		return fresh, nil
	}
}

// Reject is the old EffectRuntime.Reject, guarded as the design says (accepted
// open item, questions.md E): only a pending effect becomes rejected, with the
// rejected receipt. Any other state is a refusal of the cell.
func (Effects) Reject(sc owner.Scope, thread string, effect id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(sc)
		if err != nil {
			return struct{}{}, err
		}
		e, err := loadEffect(tx, user, thread, effect)
		if err != nil {
			return struct{}{}, err
		}
		to, err := agent.DecideReject(e.Status)
		if err != nil {
			return struct{}{}, err
		}
		receipt, err := json.Marshal(agent.RejectedReceipt(effect))
		if err != nil {
			return struct{}{}, err
		}
		if to != agent.EffectRejected {
			return struct{}{}, fmt.Errorf("%w: reject left %v", agent.ErrTarget, to)
		}
		if err := rejectEffect(tx, rejectEffectParams{EffectID: effect.String(), UserID: int64(user), ThreadID: thread,
			Receipt: db.JSON(receipt), UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
			return struct{}{}, fmt.Errorf("reject agent effect: %w", err)
		}
		return struct{}{}, nil
	}
}

// Commit is the old EffectRuntime.Commit, in one transaction: the effect is
// read, a committed one answers its stored receipt flagged AlreadyCommitted, a
// pending one is bound to the executing run, its membership is re-checked
// against the owner (the snapshot may no longer be wholly theirs), the change
// is made in the tables of the tool, and the receipt is written with the
// status (event K commit; a failure of any step rolls the whole back, event E).
func (Effects) Commit(sc owner.Scope, thread string, run, effect id.ID) db.Write[agent.EffectReceipt] {
	return func(tx db.Tx) (agent.EffectReceipt, error) {
		user, err := userOf(sc)
		if err != nil {
			return agent.EffectReceipt{}, err
		}
		e, err := loadEffect(tx, user, thread, effect)
		if err != nil {
			return agent.EffectReceipt{}, err
		}
		step, err := agent.DecideCommit(e.Status, len(e.Receipt) > 0, e.Tool, e.PolicyVersion)
		if err != nil {
			return agent.EffectReceipt{}, err
		}
		if step == agent.CommitReplay {
			var r agent.EffectReceipt
			if err := json.Unmarshal(e.Receipt, &r); err != nil {
				return agent.EffectReceipt{}, err
			}
			r.AlreadyCommitted = true
			return r, nil
		}
		now := db.TimeOf(tx.Now())
		rid := run.String()
		n, err := bindExecutingRun(tx, bindExecutingRunParams{RunID: &rid, UpdatedAt: now, EffectID: effect.String(),
			UserID: int64(user), ThreadID: thread})
		if err != nil {
			return agent.EffectReceipt{}, fmt.Errorf("bind executing run: %w", err)
		}
		if n != 1 {
			return agent.EffectReceipt{}, agent.ErrNotFound
		}
		if _, err := authorized(tx, user, e.Membership); err != nil {
			return agent.EffectReceipt{}, agent.ErrNotFound
		}
		act, err := agent.DecodeAction(e.Tool, e.Payload, e.Target)
		if err != nil {
			return agent.EffectReceipt{}, err
		}
		receipt := agent.CommittedReceipt(effect, act, len(e.Membership))
		if err := apply(tx, sc, effect, e.Membership, act, &receipt); err != nil {
			return agent.EffectReceipt{}, err
		}
		raw, err := json.Marshal(receipt)
		if err != nil {
			return agent.EffectReceipt{}, err
		}
		if err := commitEffect(tx, commitEffectParams{EffectID: effect.String(), UserID: int64(user), ThreadID: thread,
			Receipt: db.JSON(raw), UpdatedAt: now}); err != nil {
			return agent.EffectReceipt{}, fmt.Errorf("commit agent effect: %w", err)
		}
		return receipt, nil
	}
}

// apply makes the change of a confirmed effect and fills in what it made.
func apply(tx db.Tx, sc owner.Scope, effect id.ID, members []id.ID, a agent.Action, r *agent.EffectReceipt) error {
	switch a.Tool {
	case agent.ToolBulkLike:
		_, err := (assetstore.Assets{}).BulkSetLiked(tx, members, a.Liked)
		return err
	case agent.ToolTagAssets:
		return applyTags(tx, members, a.Remove, a.Tags)
	case agent.ToolSaveMusic:
		out, err := (musicstore.Playlists{}).ApplyAgent(sc, musicstore.AgentPlaylist{
			Effect: effect, Tracks: members, Title: a.Title, Target: a.Target, Revision: a.Revision, SkipExisting: a.SkipExisting,
		})(tx)
		if err != nil {
			return err
		}
		r.PlaylistID, r.Count = out.Playlist.String(), out.Added
		r.Message = fmt.Sprintf("Saved %d tracks to playlist", out.Added)
		return nil
	case agent.ToolCreateAlbum:
		// TODO(port): the old CreateAlbum of the effect passed no cover and no
		// description, as here; whether it chose a default cover later is not
		// read (album/store shows the first member as the display cover).
		created, err := (albumstore.Albums{}).Create(sc, album.NewAlbum{Name: a.Title})(tx)
		if err != nil {
			return err
		}
		r.AlbumID = int(created.ID)
		return addToAlbum(tx, sc, created.ID, members)
	case agent.ToolAddToAlbum:
		if _, err := (albumstore.Albums{}).Get(sc, album.ID(a.AlbumID))(tx); err != nil {
			if errors.Is(err, album.ErrNotFound) {
				return agent.ErrNotFound
			}
			return err
		}
		return addToAlbum(tx, sc, album.ID(a.AlbumID), members)
	}
	return fmt.Errorf("%w: unsupported effect tool %q", agent.ErrEffectPolicy, a.Tool)
}

// addToAlbum is the old addAssetsToAlbumTx: the members join in their order,
// the positions being their indexes; a member already there stays where it was.
func addToAlbum(tx db.Tx, sc owner.Scope, aid album.ID, members []id.ID) error {
	for i, m := range members {
		if _, err := (albumstore.Albums{}).Add(sc, aid, m, int64(i))(tx); err != nil {
			return err
		}
	}
	return nil
}

// applyTags is the old applyTagsTx (the tool trims and de-duplicates the names
// before it prepares the effect, so resolving a tag by its trimmed name is the
// old statement's exact match): `remove` takes the named tags off every
// member (a tag that does not exist is no tag to remove), anything else makes
// the tags that are missing and puts each on every member as the user's, with
// full confidence.
func applyTags(tx db.Tx, members []id.ID, remove bool, names []string) error {
	tags := assetstore.Tags{}
	for _, name := range names {
		t, found, err := tags.ByName(tx, name)
		if err != nil {
			return err
		}
		if remove && !found {
			continue
		}
		if !remove && !found {
			if name == "" {
				continue
			}
			if t, err = tags.GetOrCreate(tx, name, "", false); err != nil {
				return err
			}
		}
		for _, m := range members {
			if remove {
				err = tags.Remove(tx, m, t.ID)
			} else {
				err = tags.Add(tx, m, t.ID, 1, assetstore.SourceUser)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}
