package pins

import (
	"encoding/json"
	"testing"
	"time"

	"server/internal/agent/ref"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
)

func TestLiveReplayRequiresExactVersionAndAuthorizationScope(t *testing.T) {
	plan, err := (ref.Plan{
		Op:      "search_text",
		Payload: ref.TypedPayload(map[string]any{"query": "receipt"}),
	}).Normalize(7)
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if !isReplayable(plan, 7) {
		t.Fatal("current owner-scoped producer plan should replay")
	}

	cases := map[string]ref.Plan{
		"legacy schema": func() ref.Plan {
			copy := plan
			copy.SchemaVersion = 0
			return copy
		}(),
		"old tool": func() ref.Plan {
			copy := plan
			copy.ToolVersion = "agent-tools/v0"
			return copy
		}(),
		"old policy": func() ref.Plan {
			copy := plan
			copy.CreationPolicyVersion = 0
			return copy
		}(),
		"parent ref": func() ref.Plan {
			copy := plan
			copy.Parents = []string{"r1"}
			return copy
		}(),
	}
	for name, candidate := range cases {
		if isReplayable(candidate, 7) {
			t.Errorf("%s unexpectedly replayable", name)
		}
	}
	if isReplayable(plan, 8) {
		t.Fatal("cross-user plan unexpectedly replayable")
	}
}

// The filter replay payload carries the media-item vocabulary. There is no
// migration for pins written before this change: an old payload simply decodes
// without the new fields, so its composition/stack filters do not apply.
func TestFilterReplayPayloadCarriesCompositionAndStackFilters(t *testing.T) {
	var payload filterReplayPayload
	raw := []byte(`{
		"composition": "jpeg_raw",
		"stack_membership": "stacked",
		"stack_kinds": ["burst", "manual"]
	}`)
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode filter replay payload: %v", err)
	}

	if payload.Composition != "jpeg_raw" {
		t.Fatalf("composition = %q, want jpeg_raw", payload.Composition)
	}
	if payload.StackMembership != "stacked" {
		t.Fatalf("stack_membership = %q, want stacked", payload.StackMembership)
	}
	if len(payload.StackKinds) != 2 {
		t.Fatalf("stack_kinds = %v, want two kinds", payload.StackKinds)
	}
}

func TestFilterReplayPayloadIgnoresRetiredRawKey(t *testing.T) {
	var payload filterReplayPayload
	if err := json.Unmarshal([]byte(`{"raw": true, "type": "PHOTO"}`), &payload); err != nil {
		t.Fatalf("decode legacy filter replay payload: %v", err)
	}

	if payload.Type != "PHOTO" {
		t.Fatalf("type = %q, want PHOTO", payload.Type)
	}
	if payload.Composition != "" || payload.StackMembership != "" || len(payload.StackKinds) != 0 {
		t.Fatalf("legacy payload produced browse filters: %+v", payload)
	}
}

func TestToPinMapsLayoutAndNullableRefresh(t *testing.T) {
	created := time.Date(2024, 5, 1, 9, 30, 0, 0, time.UTC)
	refreshed := created.Add(time.Hour)
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	row := repo.AgentPin{
		PinID: uuid.New(), Title: "Beach", Widget: "cover", Mode: ModeLive, Summary: "2 assets",
		AssetIds: dbtypes.UUIDs(ids), Truncated: true,
		LayoutX: 1, LayoutY: 2, LayoutW: 3, LayoutH: 4,
		CreatedAt: dbtypes.NewTimestamp(created),
	}

	pin := toPin(row)
	if pin.PinID != row.PinID || pin.Title != "Beach" || pin.Widget != "cover" || pin.Mode != ModeLive ||
		pin.Summary != "2 assets" || !pin.Truncated {
		t.Fatalf("toPin = %+v, want the row's scalar columns", pin)
	}
	if len(pin.AssetIDs) != 2 || pin.AssetIDs[0] != ids[0] || pin.AssetIDs[1] != ids[1] {
		t.Fatalf("AssetIDs = %v, want %v in snapshot order", pin.AssetIDs, ids)
	}
	if pin.Layout != (Layout{X: 1, Y: 2, W: 3, H: 4}) {
		t.Fatalf("Layout = %+v", pin.Layout)
	}
	if !pin.CreatedAt.Equal(created) || pin.LastSuccessfulRefreshAt != nil {
		t.Fatalf("times = %v, %v; want %v and nil before any refresh", pin.CreatedAt, pin.LastSuccessfulRefreshAt, created)
	}

	row.LastSuccessfulRefreshAt = dbtypes.NewTimestamp(refreshed)
	if got := toPin(row).LastSuccessfulRefreshAt; got == nil || !got.Equal(refreshed) {
		t.Fatalf("LastSuccessfulRefreshAt = %v, want %v", got, refreshed)
	}
}
