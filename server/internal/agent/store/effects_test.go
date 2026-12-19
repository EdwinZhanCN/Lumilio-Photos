package store_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

func likePayload(liked bool) json.RawMessage { return raw(map[string]any{"liked": liked}) }

func TestPrepareBoundsAndAuthorizesTheMembership(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	mine := w.photos(w.alice, 2)
	theirs := w.photos(w.bob, 1)
	if _, err := do(w, effects.Prepare(sc, "t1", run.ID, "delete_everything", mine, likePayload(true), raw(map[string]any{}))); !errors.Is(err, agent.ErrEffectPolicy) {
		t.Fatalf("unknown tool: %v", err)
	}
	if _, err := do(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, nil, likePayload(true), raw(map[string]any{}))); !errors.Is(err, agent.ErrCardinality) {
		t.Fatalf("empty: %v", err)
	}
	if _, err := do(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, append(mine, theirs...), likePayload(true), raw(map[string]any{}))); !errors.Is(err, agent.ErrUnauthorized) {
		t.Fatalf("a foreign member: %v", err)
	}
	if n := w.count(`SELECT COUNT(*) FROM agent_pending_effects`); n != 0 {
		t.Fatalf("refusals wrote %d effects", n)
	}
	a := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, mine, likePayload(true), raw(map[string]any{})))
	w.tick(time.Second)
	b := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, mine, likePayload(true), raw(map[string]any{})))
	if a != b || w.count(`SELECT COUNT(*) FROM agent_pending_effects`) != 1 {
		t.Fatalf("the same effect twice is two rows: %v %v", a, b)
	}
	e := view(w, effects.Get(sc, "t1", a))
	if e.Status != agent.EffectPending || e.Class != "asset_metadata" || e.PolicyVersion != agent.PolicyVersion || len(e.Membership) != 2 {
		t.Fatalf("effect: %+v", e)
	}
	if !e.UpdatedAt.After(e.CreatedAt) {
		t.Fatal("a repeated prepare did not refresh updated_at")
	}
	c := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, mine, likePayload(false), raw(map[string]any{})))
	if c == a {
		t.Fatal("another payload is another effect")
	}
	if _, err := look(w, effects.Get(owner.Of(w.bob), "t1", a)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("bob read alice's effect: %v", err)
	}
}

func TestPrepareKeepsOldFinalEffects(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 1)
	old := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, ps, likePayload(true), raw(map[string]any{})))
	must(w, effects.Reject(sc, "t1", old))
	pending := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, ps, likePayload(false), raw(map[string]any{})))
	w.tick(31 * 24 * time.Hour)
	fresh := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolTagAssets, ps, raw(map[string]any{"mode": "add", "tags": []string{"x"}}), raw(map[string]any{})))
	for _, e := range []id.ID{old, pending, fresh} {
		if _, err := look(w, effects.Get(sc, "t1", e)); err != nil {
			t.Fatalf("effect %v: %v", e, err)
		}
	}
}

func TestCommitLikesAndReplaysItsReceipt(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 3)
	eff := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, ps, likePayload(true), raw(map[string]any{})))
	r := must(w, effects.Commit(sc, "t1", run.ID, eff))
	if r.Status != "committed" || r.Count != 3 || r.Message != "Liked 3 assets" || r.AlreadyCommitted {
		t.Fatalf("receipt: %+v", r)
	}
	if n := w.count(`SELECT COUNT(*) FROM assets WHERE liked = 1`); n != 3 {
		t.Fatalf("liked %d", n)
	}
	e := view(w, effects.Get(sc, "t1", eff))
	if e.Status != agent.EffectCommitted || e.ExecutingRun != run.ID || e.CommittedAt.IsZero() {
		t.Fatalf("effect: %+v", e)
	}
	again := must(w, effects.Commit(sc, "t1", run.ID, eff))
	if !again.AlreadyCommitted || again.Message != r.Message {
		t.Fatalf("replay: %+v", again)
	}
	// A reject of a committed effect is refused and changes nothing.
	if _, err := do(w, effects.Reject(sc, "t1", eff)); err == nil {
		t.Fatal("a committed effect was rejected")
	}
	if view(w, effects.Get(sc, "t1", eff)).Status != agent.EffectCommitted {
		t.Fatal("the refusal changed the effect")
	}
	got := view(w, effects.Receipt(sc, "t1", eff))
	if got.EffectID != eff.String() || got.ToolName != agent.ToolBulkLike {
		t.Fatalf("route receipt: %+v", got)
	}
}

func TestCommitIsAllOrNothing(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	in := w.ins(w.alice, "a.jpg", asset.Photo)
	other := w.ins(w.alice, "b.jpg", asset.Photo)
	eff := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, []id.ID{in.Asset, other.Asset}, likePayload(true), raw(map[string]any{})))
	// One member is purged between the prepare and the confirmation: the whole
	// commit refuses, the effect stays pending and no member is liked.
	w.purge(other)
	if _, err := do(w, effects.Commit(sc, "t1", run.ID, eff)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("commit: %v", err)
	}
	e := view(w, effects.Get(sc, "t1", eff))
	if e.Status != agent.EffectPending || !e.ExecutingRun.IsZero() {
		t.Fatalf("the failed commit left %+v", e)
	}
	if n := w.count(`SELECT COUNT(*) FROM assets WHERE liked = 1`); n != 0 {
		t.Fatalf("liked %d", n)
	}
}

func TestCommitTagsAddsAndRemoves(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 2)
	add := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolTagAssets, ps, raw(map[string]any{"mode": "add", "tags": []string{"trip", "sea"}}), raw(map[string]any{})))
	must(w, effects.Commit(sc, "t1", run.ID, add))
	if n := w.count(`SELECT COUNT(*) FROM asset_tags WHERE source = 'user' AND confidence = 1`); n != 4 {
		t.Fatalf("tag links %d", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM tags`); n != 2 {
		t.Fatalf("tags %d", n)
	}
	rem := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolTagAssets, ps, raw(map[string]any{"mode": "remove", "tags": []string{"sea", "ghost"}}), raw(map[string]any{})))
	must(w, effects.Commit(sc, "t1", run.ID, rem))
	if n := w.count(`SELECT COUNT(*) FROM asset_tags`); n != 2 {
		t.Fatalf("tag links after remove %d", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM tags`); n != 2 {
		t.Fatalf("a remove touched the tag definitions: %d", n)
	}
	tooMany := make([]string, agent.MaxTagsPerEffect+1)
	for i := range tooMany {
		tooMany[i] = "t" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	big := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolTagAssets, ps, raw(map[string]any{"mode": "add", "tags": tooMany}), raw(map[string]any{})))
	if _, err := do(w, effects.Commit(sc, "t1", run.ID, big)); !errors.Is(err, agent.ErrCardinality) {
		t.Fatalf("too many tags: %v", err)
	}
}

func TestCommitAlbumsCreateAndAdd(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 3)
	create := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolCreateAlbum, ps[:2], raw(map[string]any{"title": "Trip"}), raw(map[string]any{})))
	r := must(w, effects.Commit(sc, "t1", run.ID, create))
	if r.AlbumID == 0 || r.Count != 2 || r.Message != `Created album "Trip" with 2 photos` {
		t.Fatalf("receipt: %+v", r)
	}
	if n := w.count(`SELECT COUNT(*) FROM album_assets WHERE album_id = ?1 AND position IN (0, 1)`, int64(r.AlbumID)); n != 2 {
		t.Fatalf("members %d", n)
	}
	add := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolAddToAlbum, ps, raw(map[string]any{}), raw(map[string]any{"album_id": r.AlbumID})))
	r2 := must(w, effects.Commit(sc, "t1", run.ID, add))
	if r2.AlbumID != r.AlbumID || r2.Message != "Added 3 photos to album" {
		t.Fatalf("receipt: %+v", r2)
	}
	// The two that were there stay where they were; the third joins at its index.
	if n := w.count(`SELECT COUNT(*) FROM album_assets WHERE album_id = ?1`, int64(r.AlbumID)); n != 3 {
		t.Fatalf("members after add %d", n)
	}
	// An album that is not the user's refuses and leaves the effect pending.
	bobAlbum := must(w, effects.Prepare(owner.Of(w.bob), "b1", w.chat(w.bob, "b1").ID, agent.ToolCreateAlbum, w.photos(w.bob, 1), raw(map[string]any{"title": "Bob"}), raw(map[string]any{})))
	rb := must(w, effects.Commit(owner.Of(w.bob), "b1", w.thread(w.bob, "b1").ActiveRun, bobAlbum))
	steal := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolAddToAlbum, ps[:1], raw(map[string]any{}), raw(map[string]any{"album_id": rb.AlbumID})))
	if _, err := do(w, effects.Commit(sc, "t1", run.ID, steal)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("add to another user's album: %v", err)
	}
	if view(w, effects.Get(sc, "t1", steal)).Status != agent.EffectPending {
		t.Fatal("the refused commit changed the effect")
	}
}

func TestCommitSavesAMusicPlaylist(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	tracks := []id.ID{w.ins(w.alice, "a.mp3", asset.Audio).Asset, w.ins(w.alice, "b.mp3", asset.Audio).Asset}
	eff := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolSaveMusic, tracks, raw(map[string]any{"title": "Road"}), raw(map[string]any{})))
	r := must(w, effects.Commit(sc, "t1", run.ID, eff))
	if r.PlaylistID == "" || r.Count != 2 || r.Message != "Saved 2 tracks to playlist" {
		t.Fatalf("receipt: %+v", r)
	}
	if n := w.count(`SELECT COUNT(*) FROM music_playlist_entries WHERE playlist_id = ?1`, r.PlaylistID); n != 2 {
		t.Fatalf("entries %d", n)
	}
	// Append to it at its revision, skipping what is there.
	app := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolSaveMusic, tracks, raw(map[string]any{"title": "Road", "skip_existing": true}),
		raw(map[string]any{"playlist_id": r.PlaylistID, "revision": 2})))
	r2 := must(w, effects.Commit(sc, "t1", run.ID, app))
	if r2.Count != 0 || r2.PlaylistID != r.PlaylistID {
		t.Fatalf("append: %+v", r2)
	}
}

func TestRejectIsGuardedToPending(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 1)
	eff := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, ps, likePayload(true), raw(map[string]any{})))
	must(w, effects.Reject(sc, "t1", eff))
	e := view(w, effects.Get(sc, "t1", eff))
	if e.Status != agent.EffectRejected || string(e.Receipt) == "" {
		t.Fatalf("effect: %+v", e)
	}
	if _, err := do(w, effects.Reject(sc, "t1", eff)); err == nil {
		t.Fatal("a rejected effect was rejected again")
	}
	if _, err := do(w, effects.Commit(sc, "t1", run.ID, eff)); err == nil {
		t.Fatal("a rejected effect was committed")
	}
	if n := w.count(`SELECT COUNT(*) FROM assets WHERE liked = 1`); n != 0 {
		t.Fatalf("liked %d", n)
	}
}
