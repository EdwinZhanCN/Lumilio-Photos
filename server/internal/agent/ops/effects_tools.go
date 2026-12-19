package ops

import (
	"context"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/compose"

	"lumilio.dev/server/internal/agent"
	agentcompose "lumilio.dev/server/internal/agent/compose"
	agentstore "lumilio.dev/server/internal/agent/store"
	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/kernel/id"
)

// effectState is what an effect tool's interrupt keeps in the checkpoint.
type effectState struct {
	EffectID string
	RefID    string
	AlbumID  int32
	Title    string
	Count    int
}

// AddToAlbumConfirmationInfo is the confirmation add_to_album asks for.
type AddToAlbumConfirmationInfo struct {
	EffectID string `json:"effect_id"`
	Action   string `json:"action"`
	AlbumID  int    `json:"album_id"`
	RefID    string `json:"ref_id"`
	Count    int    `json:"count"`
}

// AlbumConfirmationInfo is the confirmation create_album asks for.
type AlbumConfirmationInfo struct {
	EffectID string `json:"effect_id"`
	Action   string `json:"action"`
	Title    string `json:"title"`
	RefID    string `json:"ref_id"`
	Count    int    `json:"count"`
}

// BulkLikeConfirmationInfo is the confirmation bulk_like_assets asks for
// (legacy: tools/bulk_like.go:32-38).
type BulkLikeConfirmationInfo struct {
	EffectID string `json:"effect_id"`
	Action   string `json:"action"`
	RefID    string `json:"ref_id"`
	Count    int    `json:"count"`
	Liked    bool   `json:"liked"`
}

// TagConfirmationInfo is the confirmation tag_assets asks for (legacy:
// tools/tag_assets.go:34-41).
type TagConfirmationInfo struct {
	EffectID string   `json:"effect_id"`
	Action   string   `json:"action"`
	RefID    string   `json:"ref_id"`
	Count    int      `json:"count"`
	Mode     string   `json:"mode"`
	Tags     []string `json:"tags"`
}

// musicConfirmation is save_music_playlist's confirmation and interrupt state.
type musicConfirmation struct {
	EffectID     string `json:"effect_id"`
	Action       string `json:"action"`
	RefID        string `json:"ref_id"`
	Title        string `json:"title"`
	Count        int    `json:"count"`
	PlaylistID   string `json:"playlist_id,omitempty"`
	SkipExisting bool   `json:"skip_existing"`
}

func init() {
	gob.Register(&effectState{})
	gob.Register(&AddToAlbumConfirmationInfo{})
	gob.Register(&AlbumConfirmationInfo{})
	gob.Register(&BulkLikeConfirmationInfo{})
	gob.Register(&TagConfirmationInfo{})
	gob.Register(&musicConfirmation{})
	gob.Register(map[string]any{})
}

// EffectOutput is what an effect tool answers the model.
type EffectOutput struct {
	Message          string           `json:"message,omitempty"`
	AlbumID          int              `json:"album_id,omitempty"`
	Count            int              `json:"count,omitempty"`
	AlreadyCommitted bool             `json:"already_committed,omitempty"`
	Error            *agent.ToolError `json:"error,omitempty"`
	// committed is whether the answer is a commit's.
	committed bool
}

// TagAssetsOutput is what tag_assets answers the model (legacy:
// tools/tag_assets.go:26-32).
type TagAssetsOutput struct {
	RefID            string           `json:"ref_id,omitempty"`
	Count            int              `json:"count,omitempty"`
	Summary          string           `json:"summary,omitempty"`
	AlreadyCommitted bool             `json:"already_committed,omitempty"`
	Error            *agent.ToolError `json:"error,omitempty"`
}

// effectSpec is what differs between the confirmation-gated tools.
type effectSpec struct {
	tool     string
	declined func(s *effectState) string
	running  func(s *effectState) string
	failed   string // the operation an Internal error names
}

func receiptMessage(r agent.EffectReceipt) string {
	if r.AlreadyCommitted {
		return r.Message + " (already committed)"
	}
	return r.Message
}

// prepare is the first half of an effect tool: the ref's bound, the pending
// effect's row, and the interrupt that asks the user.
func (d *runDeps) prepare(ctx context.Context, x execution, spec effectSpec, refID string, payload, target any,
	info func(effect string, r agent.Ref) any, state func(effect string, r agent.Ref) *effectState) (*EffectOutput, error) {
	fail := func(te *agent.ToolError) (*EffectOutput, error) {
		x.fail(te)
		return &EffectOutput{Error: te}, nil
	}
	r, te := d.resolve(refID)
	if te != nil {
		return fail(te)
	}
	if _, err := agent.DecidePrepare(spec.tool, r.Count()); err != nil {
		if r.Count() == 0 {
			return fail(agent.EmptySet(r.ID))
		}
		policy, _ := agent.PolicyOf(spec.tool)
		return fail(agent.LimitExceeded(r.Count(), policy.MaxCardinality))
	}
	p, _ := json.Marshal(payload)
	t, _ := json.Marshal(target)
	effect, err := write(d, agentstore.Effects{}.Prepare(d.scope(), d.thread, d.run, spec.tool, r.AssetIDs, p, t))
	if err != nil {
		return fail(agent.InternalError("pending effect persistence"))
	}
	return nil, compose.StatefulInterrupt(ctx, info(effect.String(), r), state(effect.String(), r))
}

// decide is the second half: once the resume consumed the awaiting run, an
// explicit approval commits the effect and anything else rejects it.
func (d *runDeps) decide(ctx context.Context, x execution, spec effectSpec, s *effectState) *EffectOutput {
	effect, err := id.Parse(s.EffectID)
	if err != nil {
		return &EffectOutput{Error: agent.InternalError("effect identity")}
	}
	if !d.gate.await(d.dl) {
		// The resume lost the awaiting run: the effect is left as it is.
		te := agent.InternalError("effect activation")
		x.fail(te)
		return &EffectOutput{Error: te}
	}
	if !approved(ctx) {
		message := spec.declined(s)
		if _, err := write(d, agentstore.Effects{}.Reject(d.scope(), d.thread, effect)); err != nil {
			te := agent.InternalError(spec.failed + " rejection")
			x.fail(te)
			return &EffectOutput{Error: te}
		}
		x.receipt(agent.EffectReceipt{EffectID: s.EffectID, ToolName: spec.tool, Status: "rejected", Count: s.Count, Message: message})
		x.success(message, nil)
		return &EffectOutput{Message: message}
	}
	x.running(spec.running(s), nil)
	receipt, err := write(d, agentstore.Effects{}.Commit(d.scope(), d.thread, d.run, effect))
	if err != nil {
		te := agent.InternalError(spec.failed)
		x.fail(te)
		return &EffectOutput{Error: te}
	}
	message := receiptMessage(receipt)
	x.receipt(receipt)
	x.success(message, &DataPayload{RefID: s.RefID, Count: receipt.Count})
	return &EffectOutput{Message: message, AlbumID: receipt.AlbumID, Count: receipt.Count, AlreadyCommitted: receipt.AlreadyCommitted, committed: true}
}

func resumed(ctx context.Context) (*effectState, bool) {
	interrupted, has, s := compose.GetInterruptState[*effectState](ctx)
	return s, interrupted && has && s != nil
}

var addToAlbumSpec = effectSpec{
	tool:     agent.ToolAddToAlbum,
	declined: func(*effectState) string { return "Album update was not applied: the user declined." },
	running:  func(s *effectState) string { return fmt.Sprintf("Adding %d assets to album...", s.Count) },
	failed:   "adding assets to album",
}

func addToAlbum(d *runDeps, ctx context.Context, in *AddToAlbumInput) (*EffectOutput, error) {
	x := d.begin(agent.ToolAddToAlbum)
	if s, ok := resumed(ctx); ok {
		return d.decide(ctx, x, addToAlbumSpec, s), nil
	}
	if in.AlbumID <= 0 {
		te := agent.InvalidArgument("album_id must be positive")
		x.fail(te)
		return &EffectOutput{Error: te}, nil
	}
	if _, err := read(d, albumstore.Albums{}.Get(d.scope(), albumIDOf(in.AlbumID))); err != nil {
		d.refused("add_to_album", err)
		te := agent.InvalidArgument(fmt.Sprintf("album %d not found", in.AlbumID))
		x.fail(te)
		return &EffectOutput{Error: te}, nil
	}
	return d.prepare(ctx, x, addToAlbumSpec, in.RefID, map[string]any{}, map[string]any{"album_id": in.AlbumID},
		func(effect string, r agent.Ref) any {
			return &AddToAlbumConfirmationInfo{EffectID: effect, Action: agent.ToolAddToAlbum, AlbumID: in.AlbumID, RefID: r.ID, Count: r.Count()}
		},
		func(effect string, r agent.Ref) *effectState {
			return &effectState{EffectID: effect, RefID: r.ID, AlbumID: int32(in.AlbumID), Count: r.Count()}
		})
}

var createAlbumSpec = effectSpec{
	tool: agent.ToolCreateAlbum,
	declined: func(s *effectState) string {
		return fmt.Sprintf("Album %q was not created: the user declined.", s.Title)
	},
	running: func(s *effectState) string { return fmt.Sprintf("Creating album %q...", s.Title) },
	failed:  "album creation",
}

func createAlbum(d *runDeps, ctx context.Context, in *CreateAlbumInput) (*EffectOutput, error) {
	x := d.begin(agent.ToolCreateAlbum)
	if s, ok := resumed(ctx); ok {
		return d.decide(ctx, x, createAlbumSpec, s), nil
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		te := agent.InvalidArgument("title must not be empty")
		x.fail(te)
		return &EffectOutput{Error: te}, nil
	}
	return d.prepare(ctx, x, createAlbumSpec, in.RefID, map[string]any{"title": title}, map[string]any{},
		func(effect string, r agent.Ref) any {
			return &AlbumConfirmationInfo{EffectID: effect, Action: agent.ToolCreateAlbum, Title: title, RefID: r.ID, Count: r.Count()}
		},
		func(effect string, r agent.Ref) *effectState {
			return &effectState{EffectID: effect, RefID: r.ID, Title: title, Count: r.Count()}
		})
}

var bulkLikeSpec = effectSpec{
	tool:     agent.ToolBulkLike,
	declined: func(*effectState) string { return "Like change was not applied: the user declined." },
	running:  func(*effectState) string { return "Applying like change..." },
	failed:   "like change",
}

func bulkLike(d *runDeps, ctx context.Context, in *BulkLikeInput) (*EffectOutput, error) {
	x := d.begin(agent.ToolBulkLike)
	if s, ok := resumed(ctx); ok {
		return d.decide(ctx, x, bulkLikeSpec, s), nil
	}
	return d.prepare(ctx, x, bulkLikeSpec, in.RefID, map[string]any{"liked": in.Liked}, map[string]any{},
		bulkLikeInfo(in.Liked),
		func(effect string, r agent.Ref) *effectState {
			return &effectState{EffectID: effect, RefID: r.ID, Count: r.Count()}
		})
}

// bulkLikeInfo is bulk_like_assets' confirmation (legacy: bulk_like.go:116).
func bulkLikeInfo(liked bool) func(effect string, r agent.Ref) any {
	return func(effect string, r agent.Ref) any {
		return &BulkLikeConfirmationInfo{EffectID: effect, Action: agent.ToolBulkLike, RefID: r.ID, Count: r.Count(), Liked: liked}
	}
}

var tagAssetsSpec = effectSpec{
	tool:     agent.ToolTagAssets,
	declined: func(*effectState) string { return "Tag change was not applied: the user declined." },
	running:  func(*effectState) string { return "Applying tag change..." },
	failed:   "tag change",
}

// tagAssets checks its arguments as the old tool did, before the ref: the
// mode lower-cased and trimmed, add or remove; the tag names normalized, at
// least one and at most agent.MaxTagsPerEffect (legacy: tag_assets.go:96-117).
func tagAssets(d *runDeps, ctx context.Context, in *TagAssetsInput) (*TagAssetsOutput, error) {
	x := d.begin(agent.ToolTagAssets)
	if s, ok := resumed(ctx); ok {
		return tagOutput(d.decide(ctx, x, tagAssetsSpec, s), s.RefID), nil
	}
	fail := func(te *agent.ToolError) (*TagAssetsOutput, error) {
		x.fail(te)
		return &TagAssetsOutput{Error: te}, nil
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "add"
	}
	if mode != "add" && mode != "remove" {
		return fail(agent.InvalidArgument(fmt.Sprintf("mode %q must be add or remove", in.Mode)))
	}
	tags := normalizeTagNames(in.Tags)
	if len(tags) == 0 {
		return fail(agent.InvalidArgument("tags must contain at least one non-empty name"))
	}
	if len(tags) > agent.MaxTagsPerEffect {
		return fail(agent.LimitExceeded(len(tags), agent.MaxTagsPerEffect))
	}
	out, err := d.prepare(ctx, x, tagAssetsSpec, in.RefID, map[string]any{"mode": mode, "tags": tags}, map[string]any{},
		tagInfo(mode, tags),
		func(effect string, r agent.Ref) *effectState {
			return &effectState{EffectID: effect, RefID: r.ID, Count: r.Count()}
		})
	if out == nil {
		return nil, err
	}
	return tagOutput(out, ""), err
}

// tagInfo is tag_assets' confirmation (legacy: tag_assets.go:139).
func tagInfo(mode string, tags []string) func(effect string, r agent.Ref) any {
	return func(effect string, r agent.Ref) any {
		return &TagConfirmationInfo{EffectID: effect, Action: agent.ToolTagAssets, RefID: r.ID, Count: r.Count(), Mode: mode, Tags: tags}
	}
}

// tagOutput is an effect answer as the old tag tool wrote it: the message as
// its summary, and a commit's ref and count (legacy: tag_assets.go:72-94).
func tagOutput(o *EffectOutput, ref string) *TagAssetsOutput {
	out := &TagAssetsOutput{Summary: o.Message, Error: o.Error}
	if o.committed {
		out.RefID, out.Count, out.AlreadyCommitted = ref, o.Count, o.AlreadyCommitted
	}
	return out
}

// normalizeTagNames trims each name and drops the empty and repeated ones,
// keeping the first occurrence's order (legacy: tag_assets.go:146-161).
func normalizeTagNames(tags []string) []string {
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, value := range tags {
		name := strings.TrimSpace(value)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

// saveMusicPlaylist is the playlist effect: its answers are the receipt
// itself, and its refusals are tool errors (legacy: tools/music.go:104-178).
func saveMusicPlaylist(d *runDeps, ctx context.Context, in *SaveMusicPlaylistInput) (*agent.EffectReceipt, error) {
	x := d.begin(agent.ToolSaveMusic)
	if interrupted, has, s := compose.GetInterruptState[*musicConfirmation](ctx); interrupted && has && s != nil {
		effect, err := id.Parse(s.EffectID)
		if err != nil {
			return nil, err
		}
		if !d.gate.await(d.dl) {
			return nil, errors.New("effect activation lost")
		}
		if !approved(ctx) {
			if _, err := write(d, agentstore.Effects{}.Reject(d.scope(), d.thread, effect)); err != nil {
				return nil, err
			}
			r := agent.EffectReceipt{EffectID: s.EffectID, ToolName: agent.ToolSaveMusic, Status: "rejected", Count: s.Count, Message: "Playlist save declined"}
			x.receipt(r)
			return &r, nil
		}
		r, err := write(d, agentstore.Effects{}.Commit(d.scope(), d.thread, d.run, effect))
		if err != nil {
			return nil, err
		}
		x.receipt(r)
		return &r, nil
	}
	r, te := d.resolve(in.RefID)
	if te != nil {
		return nil, fmt.Errorf("%w", te)
	}
	if r.Count() == 0 {
		return nil, errors.New("empty music selection")
	}
	title := strings.TrimSpace(in.Title)
	var target id.ID
	revision := int64(0)
	if in.PlaylistID != "" {
		pid, err := id.Parse(in.PlaylistID)
		if err != nil {
			return nil, err
		}
		target = pid
	}
	// The selection's tracks and the target playlist in one snapshot (DESIGN
	// 6.3, SaveTarget); the old tool read them one after the other.
	st, err := read(d, agentcompose.SaveTarget(d.scope(), r.AssetIDs, target))
	if err != nil {
		return nil, err
	}
	if st.Playlist != nil {
		title, revision = st.Playlist.Title, st.Playlist.Revision
	} else if title == "" || len(title) > 300 {
		return nil, errors.New("playlist title must contain 1–300 bytes")
	}
	payload, _ := json.Marshal(map[string]any{"title": title, "skip_existing": in.SkipExisting})
	tgt, _ := json.Marshal(map[string]any{"playlist_id": target.String(), "revision": revision})
	effect, err := write(d, agentstore.Effects{}.Prepare(d.scope(), d.thread, d.run, agent.ToolSaveMusic, r.AssetIDs, payload, tgt))
	if err != nil {
		return nil, err
	}
	state := &musicConfirmation{EffectID: effect.String(), Action: agent.ToolSaveMusic, RefID: r.ID, Title: title,
		Count: r.Count(), PlaylistID: in.PlaylistID, SkipExisting: in.SkipExisting}
	return nil, compose.StatefulInterrupt(ctx, state, state)
}
