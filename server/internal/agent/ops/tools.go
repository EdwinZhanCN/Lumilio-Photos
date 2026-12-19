package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// ToolInfo is a tool as GET /agent/tools lists it.
type ToolInfo struct {
	Name string
	Desc string
}

// toolDef is one tool: the description the list shows, and its constructor
// over a run's dependencies. The model sees the description the constructor
// gives, which for the music tools is not the listed one (legacy: tools/music.go).
type toolDef struct {
	name  string
	desc  string
	build func(d *runDeps, name, desc string) (tool.BaseTool, error)
}

// infer is a tool whose schema is inferred from its input type.
func infer[I, O any](f func(d *runDeps, ctx context.Context, in *I) (*O, error)) func(*runDeps, string, string) (tool.BaseTool, error) {
	return func(d *runDeps, name, desc string) (tool.BaseTool, error) {
		return utils.InferTool(name, desc, func(ctx context.Context, in *I) (*O, error) { return f(d, ctx, in) })
	}
}

// inferAs is infer with the description the model sees fixed.
func inferAs[I, O any](desc string, f func(d *runDeps, ctx context.Context, in *I) (*O, error)) func(*runDeps, string, string) (tool.BaseTool, error) {
	return func(d *runDeps, name, _ string) (tool.BaseTool, error) {
		return utils.InferTool(name, desc, func(ctx context.Context, in *I) (*O, error) { return f(d, ctx, in) })
	}
}

// toolDefs are the twenty-five tools in name order, the order the model
// receives them in (legacy: core/tool_registry.go).
func toolDefs() []toolDef {
	defs := []toolDef{
		{agent.ToolAddToAlbum, "Add every asset in a ref to an owned album. The user must confirm before commit; sets larger than 5000 are rejected.", infer(addToAlbum)},
		{agent.ToolBulkLike, "Like or unlike every asset in a ref. The user must confirm before commit; sets larger than 1000 are rejected.", infer(bulkLike)},
		{"combine", "Combine two or more refs with set algebra: union (either), intersect (both), diff (in the first but none of the others). Returns a new ref; the first ref's order is preserved.", infer(combine)},
		{agent.ToolCreateAlbum, "Create an album from a ref. The user must confirm before commit; sets larger than 5000 are rejected.", infer(createAlbum)},
		{"dedupe", "Collapse near-duplicate and burst photos in a ref (perceptual-hash similarity), keeping keep_per_cluster representatives per cluster (default 1) while preserving order. Run it after rank so the kept frame(s) are the best of each burst (typical curate chain: filter → rank → dedupe → top). Returns a new ref.", infer(dedupe)},
		{"describe", "Summarize a ref: count, date range, time histogram, type distribution, top places, top people, cameras, focal lengths, lenses, liked/rating stats, and (when assets are scored) the aesthetic-quality distribution as percentiles. Use this to verify a set matches the user's intent before showing or mutating it.", infer(describe)},
		{"filter_assets", "Find media items by metadata conditions (date range, type, filename, composition, stack membership/kinds, rating, liked, place, camera, lens, album, tags) and optionally min_quality_percentile (keep scores at/above that percentile of the matched set; unscored dropped). Each logical media item (e.g. a JPEG+RAW pair) counts once. Returns a ref: a handle for the matching set. Pass the ref to other tools (combine, describe, show, bulk_like_assets, tag_assets, create_album) to work with the set.", infer(filterAssets)},
		{"inspect", "Return per-asset camera EXIF facets (camera, lens, focal length, aperture, shutter, ISO, dimensions) for refs with at most 3 assets. Use describe for aggregate views of larger sets.", infer(inspect)},
		{"lookup_albums", "Resolve an album title to album ids for filter_assets(album_id) or add_to_album. Returns up to 20 albums with their photo counts.", infer(lookupAlbums)},
		{"lookup_events", "Resolve owner-scoped Events by title or recency. Returns stable Event IDs for filter_assets(event_id).", infer(lookupEvents)},
		{"lookup_music_playlists", "Find up to 20 owned music playlists by title for append; do not guess playlist identifiers.", inferAs("Find music playlist targets.", lookupMusicPlaylists)},
		{"lookup_people", "Resolve a person name to person ids for search_people. Returns up to 20 named people with their photo counts. An empty query lists the most photographed people.", infer(lookupPeople)},
		{"peek", "Look at the first few assets of a ref (one line each: date, filename, type, rating, place, people). Budgeted at 10 rows — use describe for aggregate views of large sets.", infer(peek)},
		{"rank", "Reorder a ref by time (capture date), quality (aesthetic score from SigLIP MLP head, falling back to rating/liked/resolution for unscored assets) or relevance (restore search ranking; only valid for search-produced refs). Returns a new ref. Quality scores run 1-10 but cluster in the 5-7 range (median ~5.5-6); 7+ is already a good photo and 8+ is extremely rare — treat 5/10 as average, not a failing grade.", infer(rank)},
		{"read_ocr", "Read stored OCR Text Recognition content for refs with at most 2 assets. Use search_text or another producer to narrow the ref first. Returns sanitized text in provider order; it does not run OCR or expose confidence, geometry, model IDs, or asset IDs.", infer(readOCR)},
		{"sample", "Pick n members of a ref: random, or spread_over_time for an even chronological spread (good for 'a look across the year'). Returns the new ref plus a time distribution of the drawn assets so you can see whether the sample is chronologically representative.", infer(sample)},
		{agent.ToolSaveMusic, "Create or append a music playlist from the exact ordered ref. Requires user confirmation; maximum 100 tracks. Never claim saved before committed receipt.", infer(saveMusicPlaylist)},
		{"search_music", "Search local music metadata, returning an ordered ref of up to 100 tracks. No audio mood inference. Use ref_id to refine an attached selection, then show_music for audition.", inferAs("Search local music metadata and produce an ordered selection ref.", searchMusic)},
		{"search_people", "Find photos containing specific people. Use lookup_people first to resolve names to person ids. Multiple ids mean 'any of these people'; intersect two refs via combine for 'both people'.", infer(searchPeople)},
		{"search_semantic", "Find all photos semantically matching a text description. Returns a ref holding the complete relevant set (relevance-cutoff filtered), ordered by relevance — use rank/top to trim. strictness defaults to normal; only set strict when a receipt reported the snapshot cap was hit or the user explicitly demands the most exhaustive matching.", infer(searchSemantic)},
		{"search_text", "Find all photos containing specific text (signs, menus, documents, screenshots) via OCR full-text search. Text matching defines membership, so the ref is the complete matching set, ordered by relevance. Use read_ocr on a narrowed ref to read the stored OCR Text Recognition output.", infer(searchText)},
		{"show", "Display the assets in a ref to the user as a widget. Use this tool rather than describing or listing photos in text. The widget param is only the initial view (the user can switch it on the board), chosen by intent: \"number_card\" for a pure count or statistic, \"cover_card\" for browsing a collection by its cover photo, \"spark_card\" for a time distribution, \"mosaic_card\" for a visual thumbnail collage. When in doubt, omit it for a cover card.", infer(show)},
		{"show_music", "Display an ordered music ref as an auditionable card. Does not start playback.", inferAs("Display a music selection for explicit user audition.", showMusic)},
		{agent.ToolTagAssets, "Add or remove tags on every asset in a ref. The user must confirm before commit; sets larger than 1000 are rejected.", infer(tagAssets)},
		{"top", "Keep the first n members of a ref, in its current order. Typically used after rank.", infer(top)},
	}
	return defs
}

// visible is the tools of a mode: all of them for free, an empty or an unknown
// mode (legacy: GetToolsByMode).
func visible(mode string) []toolDef {
	defs := toolDefs()
	m, err := agent.ParseMode(mode)
	if err != nil || m == agent.ModeFree {
		return defs
	}
	names := agent.ModeToolNames(m)
	out := make([]toolDef, 0, len(names))
	for _, d := range defs {
		if slices.Contains(names, d.name) {
			out = append(out, d)
		}
	}
	return out
}

// Tools is the tool list of a mode (GET /agent/tools).
func (s *Service) Tools(mode string) []ToolInfo {
	defs := visible(mode)
	out := make([]ToolInfo, 0, len(defs))
	for _, d := range defs {
		out = append(out, ToolInfo{Name: d.name, Desc: d.desc})
	}
	return out
}

// runDeps is what one run's tools reach: the user, the thread and the run,
// the stream's queue for their side events, the run's deadline, and the gate a
// resumed effect waits behind (amendment 056).
type runDeps struct {
	s      *Service
	user   owner.UserID
	thread string
	run    id.ID
	queue  *wait.Queue[Item]
	dl     wait.Deadline
	gate   *activation
}

func (d *runDeps) scope() owner.Scope { return owner.Of(d.user) }

// readFailed logs the cause of a read a tool answers as its own error: the
// model sees only the tool error, as the old tools answered (DESIGN 6.3).
func (d *runDeps) readFailed(tool string, err error) {
	d.s.cfg.Log.Warn("agent tool read failed", "tool", tool, "run", d.run.String(), "error", err)
}

// refused logs a tool's refusal at debug level: the model reads it in the
// tool's answer.
func (d *runDeps) refused(tool string, err error) {
	d.s.cfg.Log.Debug("agent tool refused", "tool", tool, "run", d.run.String(), "error", err)
}

// send puts a side event on the stream's queue; a gone stream drops it
// (DESIGN 9.5: the side event's deadline is the run's).
func (d *runDeps) send(ev SideEvent) {
	if err := d.queue.Put(d.dl.Within(wait.SideEvent), Item{Kind: ItemSide, Event: "side_event", Data: ev}); err != nil {
		d.s.cfg.Log.Debug("agent side event dropped", "thread", d.thread, "type", ev.Type, "error", err)
	}
}

// read reads in one snapshot under the run's deadline.
func read[T any](d *runDeps, r db.Read[T]) (T, error) {
	return catalog.View(d.s.cfg.Reader, d.dl.Within(wait.ReadSnapshot), r)
}

// write writes on the request lane under the run's deadline.
func write[T any](d *runDeps, w db.Write[T]) (T, error) { return foreground(d.s, d.dl, w) }

// resolve reads a visible ref of the thread whose members are all the user's
// active Assets; any failure is RefNotFound (INV-4; agent-ref M, the old
// Get's membership check, ref/store.go:174-178, :210-214), a read whose wait
// on the thread's seeded creates ran out included. The read runs inside the
// read bracket on the generation's reader, and a ref that answers raises the
// thread's counter there (agent-ref G, amendments 553, 559).
func (d *runDeps) resolve(refID string) (agent.Ref, *agent.ToolError) {
	out, err := readRefs(d.s.counters, d.s.cfg.Clock, catalogReads{d.s, d.s.cfg.Reader}, d.dl, d.user, getRef(d.thread, refID))
	if err != nil || !out.Got.Authorized {
		return agent.Ref{}, agent.RefNotFound(refID)
	}
	return out.Got.Ref, nil
}

// createRef stores a new ref of the thread inside the numbering bracket: one
// number reserved on the thread's counter, settled at the ref's sequence when
// the create commits, released when it does not (DESIGN 6.4 "Agent ref
// counters", amendments 553, 555, 557).
func (d *runDeps) createRef(plan agent.Plan, hint, summary string, ids []id.ID, truncated bool) (agent.Ref, *agent.ToolError) {
	out, err := numbered(d.s.counters, d.s.cfg.Clock, lane{d.s, d.dl}, d.user, toolRef(d.thread, plan, hint, summary, ids, truncated))
	if err != nil {
		if errors.Is(err, agent.ErrCardinality) {
			return agent.Ref{}, agent.ResourceExhausted(fmt.Sprintf("a ref holds at most %d assets", agent.MaxSnapshotSize))
		}
		return agent.Ref{}, agent.InternalError("ref persistence")
	}
	return out.Created.Ref, nil
}

// typed is the old ref.TypedPayload: a plan payload of a value of maps,
// strings, numbers and the tools' inputs, which always marshals (the old one
// panicked otherwise).
func typed(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// RefToolOutput is what a ref-producing tool answers the model.
type RefToolOutput struct {
	Receipt *agent.ToolReceipt `json:"receipt,omitempty"`
	Error   *agent.ToolError   `json:"error,omitempty"`
}

func receiptOutput(r agent.Ref, summary string) *RefToolOutput {
	return &RefToolOutput{Receipt: &agent.ToolReceipt{RefID: r.ID, Count: r.Count(), Summary: summary}}
}

// activation is the gate a resumed run's effect tools wait behind: it opens
// once the resume transaction consumed the awaiting run, with whether it did
// (amendments 056, 142). A fresh run's gate is open and consumed.
type activation struct {
	gate     *wait.Gate
	consumed bool
}

func openActivation() *activation {
	a := &activation{gate: wait.NewGate(), consumed: true}
	a.gate.Open()
	return a
}

func (a *activation) open(consumed bool) {
	a.consumed = consumed
	a.gate.Open()
}

// await waits for the gate and says whether the effect may be decided.
func (a *activation) await(dl wait.Deadline) bool {
	if err := a.gate.Wait(dl); err != nil {
		return false
	}
	return a.consumed
}

// approved says whether the resume data of this tool is an explicit
// {"approved": true}; anything else is a rejection (legacy: bulk_like.go:124-130).
func approved(ctx context.Context) bool {
	if _, has, data := compose.GetResumeContext[map[string]any](ctx); has {
		ok, _ := data["approved"].(bool)
		return ok
	}
	return false
}
