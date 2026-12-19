package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
)

// The confirmed effects of the agent (INV-63: confirmed, versioned,
// idempotent, bounded) and the decisions of agent-pending-effect.

// Tool names of the five confirmation-gated tools.
const (
	ToolBulkLike    = "bulk_like_assets"
	ToolTagAssets   = "tag_assets"
	ToolSaveMusic   = "save_music_playlist"
	ToolCreateAlbum = "create_album"
	ToolAddToAlbum  = "add_to_album"
	TagModeRemove   = "remove"
)

// EffectPolicy is what a confirmation-gated tool declares (core/tool_registry.go
// EffectPolicy): a class, its bound and the version of this contract.
type EffectPolicy struct {
	Class          string `json:"class"`
	Reversible     bool   `json:"reversible"`
	Confirmation   bool   `json:"confirmation"`
	MaxCardinality int    `json:"max_cardinality"`
	Idempotency    string `json:"idempotency"`
	Authorization  string `json:"authorization"`
	PolicyVersion  int    `json:"policy_version"`
}

// PolicyOf is the effect policy of a tool, or false when the tool has none
// (tools/bulk_like.go:56, add_to_album.go:57, tag_assets.go:59,
// create_album.go:61, music.go:106).
func PolicyOf(tool string) (EffectPolicy, bool) {
	p := EffectPolicy{Reversible: true, Confirmation: true, Idempotency: "effect_id", Authorization: "owner_snapshot_recheck", PolicyVersion: PolicyVersion}
	switch tool {
	case ToolBulkLike:
		p.Class, p.MaxCardinality = "asset_metadata", MaxBulkMutation
	case ToolTagAssets:
		p.Class, p.MaxCardinality = "asset_tags", MaxBulkMutation
	case ToolSaveMusic:
		p.Class, p.MaxCardinality = "music_playlist_save", MaxMusicSelection
	case ToolCreateAlbum:
		p.Class, p.MaxCardinality = "album_create", MaxAlbumAssets
	case ToolAddToAlbum:
		p.Class, p.MaxCardinality = "album_membership", MaxAlbumAssets
		p.Authorization = "owner_snapshot_and_target_recheck"
	default:
		return EffectPolicy{}, false
	}
	return p, true
}

// DecidePrepare is the bound of Prepare (effect_runtime.go:71-77): the tool has
// a confirmed policy, and the membership is not empty and not larger than the
// policy allows.
func DecidePrepare(tool string, members int) (EffectPolicy, error) {
	p, ok := PolicyOf(tool)
	if !ok || !p.Confirmation {
		return EffectPolicy{}, fmt.Errorf("%w: tool %s has no confirmed effect policy", ErrEffectPolicy, tool)
	}
	if members == 0 || members > p.MaxCardinality {
		return EffectPolicy{}, fmt.Errorf("%w: %d", ErrCardinality, members)
	}
	return p, nil
}

// IdempotencyKey is the key of an effect (effect_runtime.go:96-107): the
// SHA-256, in hex, of the owner, thread, run, tool, payload, target and
// membership in order. The same Prepare twice is one row.
func IdempotencyKey(user int64, thread string, run id.ID, tool string, payload, target []byte, membership []id.ID) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%d:%s:%s:%s:", user, thread, run, tool)
	_, _ = h.Write(payload)
	_, _ = h.Write(target)
	for _, m := range membership {
		raw, _ := hex.DecodeString(m.Hex())
		_, _ = h.Write(raw)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// EffectOf is the state of a pending effect's status column.
func EffectOf(status string) (EffectState, error) {
	switch s := EffectState(status); s {
	case EffectPending, EffectCommitted, EffectRejected, EffectCancelled, EffectFailed:
		return s, nil
	case EffectNone:
		// The row that does not exist: never a stored status.
	}
	return "", fmt.Errorf("%w: effect status %q", ErrInvalid, status)
}

// Final reports whether an effect state is one that is finished
// (`committed`, `rejected`, `cancelled`, `failed`).
func (s EffectState) Final() bool {
	return s == EffectCommitted || s == EffectRejected || s == EffectCancelled || s == EffectFailed
}

// EffectReceipt is what an effect answers to the user and the model
// (effect_runtime.go:36-45).
type EffectReceipt struct {
	EffectID         string `json:"effect_id"`
	ToolName         string `json:"tool_name"`
	Status           string `json:"status"`
	Count            int    `json:"count"`
	PlaylistID       string `json:"playlist_id,omitempty"`
	AlbumID          int    `json:"album_id,omitempty"`
	Message          string `json:"message"`
	AlreadyCommitted bool   `json:"already_committed,omitempty"`
}

// CommitStep is what Commit does with an effect it has read.
type CommitStep uint8

const (
	// CommitApply is the first commit of a pending effect.
	CommitApply CommitStep = iota + 1
	// CommitReplay is a commit of an effect that is already committed: the
	// stored receipt is the answer, flagged AlreadyCommitted, and nothing is
	// written (effect_runtime.go:158-165).
	CommitReplay
)

// DecidePrepareEffect is the write of Prepare (effect_runtime.go:106-124): an
// idempotency key that names no row (EffectNone) is C prepare, the insert of a
// pending effect stepped from `(none)` (amendment 515); a key that names a row
// is P prepare-dup, which leaves its state and moves only updated_at. The
// policy, cardinality, authorization and JSON checks are decided before it
// (DecidePrepare).
func DecidePrepareEffect(from EffectState) (EffectState, error) {
	if from == EffectNone {
		return take(EffectTable, from, EffectOnCPrepare, EffectPending)
	}
	return take(EffectTable, from, EffectOnPPrepareDup, from)
}

// DecideCommit is the event K commit. An effect id that names no row
// (EffectNone) is the (none) cell's refusal wrapped in ErrNotFound
// (effect_runtime.go:149-155). A committed effect with a receipt replays it; a
// pending effect whose policy version is still executable is applied; any
// other state refuses ("effect is rejected").
func DecideCommit(from EffectState, hasReceipt bool, tool string, policyVersion int64) (CommitStep, error) {
	if from == EffectCommitted && hasReceipt {
		if _, err := take(EffectTable, from, EffectOnKCommit, EffectCommitted); err != nil {
			return 0, err
		}
		return CommitReplay, nil
	}
	if _, err := take(EffectTable, from, EffectOnKCommit, EffectCommitted); err != nil {
		if from == EffectNone {
			return 0, fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return 0, err
	}
	if from != EffectPending {
		// TODO(port): a committed effect with no receipt; no writer leaves
		// one (the commit writes both in one statement), and the old code
		// fell through to the status check (effect_runtime.go:158-168).
		return 0, fmt.Errorf("%w: effect is %s", ErrInvalid, from)
	}
	p, ok := PolicyOf(tool)
	if !ok || int64(p.PolicyVersion) != policyVersion {
		return 0, fmt.Errorf("%w: effect policy version is no longer executable", ErrEffectPolicy)
	}
	return CommitApply, nil
}

// DecideReject is the event J reject, guarded: only a pending effect is
// rejected (accepted open item, questions.md E). An effect id that names no row
// is the (none) cell's refusal wrapped in ErrNotFound.
func DecideReject(from EffectState) (EffectState, error) {
	to, err := take(EffectTable, from, EffectOnJReject, EffectRejected)
	if err != nil && from == EffectNone {
		return from, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return to, err
}

// DecideCancelEffects is the event L cancel-run for one effect: a pending one
// becomes cancelled, and every other state refuses (`AND status = 'pending'`,
// agent.sql:257). The finish transaction steps each of the thread's effects
// and writes only a row that took the event.
func DecideCancelEffects(from EffectState) (EffectState, error) {
	return take(EffectTable, from, EffectOnLCancelRun, EffectCancelled)
}

// Action is the change a committed effect applies, decoded from its payload and
// target by DecodeAction. Exactly the field of the effect's tool is set.
type Action struct {
	Tool string
	// Like: bulk_like_assets.
	Liked bool
	// Tags: tag_assets; Remove says mode "remove" (anything else adds).
	Tags   []string
	Remove bool
	// Playlist: save_music_playlist; Target is the zero id for a new playlist.
	Title        string
	SkipExisting bool
	Target       id.ID
	Revision     int64
	// Album: add_to_album names the album; create_album uses Title.
	AlbumID int64
}

// DecodeAction reads the payload and target of an effect of tool
// (effect_runtime.go:186-300): a payload that does not decode, a tag set that is
// empty or larger than MaxTagsPerEffect, and an album target that is not an
// integer are errors, and the tool of no policy is ErrEffectPolicy.
func DecodeAction(tool string, payload, target []byte) (Action, error) {
	a := Action{Tool: tool}
	switch tool {
	case ToolBulkLike:
		var p struct {
			Liked bool `json:"liked"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return a, err
		}
		a.Liked = p.Liked
	case ToolTagAssets:
		var p struct {
			Mode string   `json:"mode"`
			Tags []string `json:"tags"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return a, err
		}
		if len(p.Tags) == 0 || len(p.Tags) > MaxTagsPerEffect {
			return a, fmt.Errorf("%w: tag effect contains %d tags; limit is %d", ErrCardinality, len(p.Tags), MaxTagsPerEffect)
		}
		a.Tags, a.Remove = p.Tags, p.Mode == TagModeRemove
	case ToolSaveMusic:
		var p struct {
			Title        string `json:"title"`
			SkipExisting bool   `json:"skip_existing"`
		}
		var t struct {
			PlaylistID string `json:"playlist_id"`
			Revision   int64  `json:"revision"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return a, err
		}
		if err := json.Unmarshal(target, &t); err != nil {
			return a, err
		}
		if t.PlaylistID != "" {
			pid, err := id.Parse(t.PlaylistID)
			if err != nil {
				return a, fmt.Errorf("%w: playlist id", ErrInvalid)
			}
			a.Target = pid
		}
		a.Title, a.SkipExisting, a.Revision = p.Title, p.SkipExisting, t.Revision
	case ToolCreateAlbum:
		var p struct {
			Title string `json:"title"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return a, err
		}
		a.Title = p.Title
	case ToolAddToAlbum:
		var t struct {
			AlbumID int64 `json:"album_id"`
		}
		if err := json.Unmarshal(target, &t); err != nil {
			return a, err
		}
		a.AlbumID = t.AlbumID
	default:
		return a, fmt.Errorf("%w: unsupported effect tool %q", ErrEffectPolicy, tool)
	}
	return a, nil
}

// CommittedReceipt is the receipt of a first commit before the action has
// filled in what it made: the count of the membership, the status, and the
// message the old text gives for each tool.
func CommittedReceipt(effect id.ID, a Action, count int) EffectReceipt {
	r := EffectReceipt{EffectID: effect.String(), ToolName: a.Tool, Status: "committed", Count: count}
	switch a.Tool {
	case ToolBulkLike:
		verb := "Liked"
		if !a.Liked {
			verb = "Unliked"
		}
		r.Message = fmt.Sprintf("%s %d assets", verb, count)
	case ToolTagAssets:
		r.Message = fmt.Sprintf("Applied tag change to %d assets", count)
	case ToolCreateAlbum:
		r.Message = fmt.Sprintf("Created album %q with %d photos", a.Title, count)
	case ToolAddToAlbum:
		r.AlbumID = int(a.AlbumID)
		r.Message = fmt.Sprintf("Added %d photos to album", count)
	case ToolSaveMusic:
		r.Message = fmt.Sprintf("Saved %d tracks to playlist", count)
	}
	return r
}

// RejectedReceipt is the receipt stored by a reject (effect_runtime.go:131).
func RejectedReceipt(effect id.ID) EffectReceipt {
	return EffectReceipt{EffectID: effect.String(), Status: "rejected"}
}

// ReceiptOf reads the receipt of an effect row for the effects route: the
// stored one, or a bare one with the status when none was written, with the
// effect id and tool filled in (agent_service.go:420-436).
func ReceiptOf(effect id.ID, tool, status string, stored []byte) (EffectReceipt, error) {
	if len(stored) == 0 {
		return EffectReceipt{EffectID: effect.String(), ToolName: tool, Status: status}, nil
	}
	var r EffectReceipt
	if err := json.Unmarshal(stored, &r); err != nil {
		return EffectReceipt{}, fmt.Errorf("decode effect receipt: %w", err)
	}
	if r.EffectID == "" {
		r.EffectID = effect.String()
	}
	if r.ToolName == "" {
		r.ToolName = tool
	}
	return r, nil
}

// MembershipText formats a membership as the JSON array the column holds.
func MembershipText(ids []id.ID) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, m := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Quote(m.String()))
	}
	b.WriteByte(']')
	return b.String()
}
