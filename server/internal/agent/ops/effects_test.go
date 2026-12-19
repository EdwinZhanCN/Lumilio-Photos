package ops

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

// testDeps is a run's dependencies with no catalog: every ref is
// RefNotFound, so an argument check that passes ends at the ref.
func testDeps(t *testing.T) *runDeps {
	t.Helper()
	s, _ := newTestSession(t)
	return &runDeps{s: s, user: 1, thread: "t1", run: id.Nth(9), queue: wait.NewQueue[Item](queueCapacity), dl: dl(s), gate: openActivation()}
}

// TestTagAssetsArguments: the mode and the tag names are checked as the old
// tool checked them, before the ref (legacy: tag_assets.go:96-117, :146-161).
func TestTagAssetsArguments(t *testing.T) {
	many := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("t%d", i)
		}
		return out
	}
	for name, tc := range map[string]struct {
		in      TagAssetsInput
		code    agent.Code
		message string
	}{
		"bad mode":        {TagAssetsInput{RefID: "r", Mode: "replace", Tags: []string{"a"}}, agent.CodeInvalidArgument, `mode "replace" must be add or remove`},
		"mode is trimmed": {TagAssetsInput{RefID: "r", Mode: "  REMOVE ", Tags: []string{"a"}}, agent.CodeRefNotFound, `ref "r" not found`},
		"no names":        {TagAssetsInput{RefID: "r", Tags: []string{" ", ""}}, agent.CodeInvalidArgument, "tags must contain at least one non-empty name"},
		"empty list":      {TagAssetsInput{RefID: "r"}, agent.CodeInvalidArgument, "tags must contain at least one non-empty name"},
		"too many":        {TagAssetsInput{RefID: "r", Tags: many(agent.MaxTagsPerEffect + 1)}, agent.CodeLimitExceeded, "operation targets 33 assets, maximum is 32"},
		"counted after normalization": {TagAssetsInput{RefID: "r", Tags: append(many(agent.MaxTagsPerEffect), " t0 ", "t1", "")},
			agent.CodeRefNotFound, `ref "r" not found`},
	} {
		t.Run(name, func(t *testing.T) {
			d := testDeps(t)
			ctx, cancel := d.dl.Context()
			defer cancel()
			out, err := tagAssets(d, ctx, &tc.in)
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if out.Error == nil || out.Error.Code != tc.code {
				t.Fatalf("answer: %+v", out)
			}
			if tc.code != agent.CodeRefNotFound && out.Error.Message != tc.message {
				t.Fatalf("message %q want %q", out.Error.Message, tc.message)
			}
		})
	}
}

func TestNormalizeTagNames(t *testing.T) {
	got := normalizeTagNames([]string{" sea ", "", "trip", "sea", "  ", "trip "})
	if !reflect.DeepEqual(got, []string{"sea", "trip"}) {
		t.Fatalf("names: %q", got)
	}
}

// TestConfirmationInfo: the confirmations bulk_like_assets and tag_assets
// send carry the old fields under the old names (legacy: bulk_like.go:32-38,
// tag_assets.go:34-41).
func TestConfirmationInfo(t *testing.T) {
	r := agent.Ref{ID: "ref-1", AssetIDs: []id.ID{id.Nth(1), id.Nth(2)}}
	fields := func(v any) map[string]any {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	like := fields(bulkLikeInfo(false)("e1", r))
	want := map[string]any{"effect_id": "e1", "action": agent.ToolBulkLike, "ref_id": "ref-1", "count": float64(2), "liked": false}
	if !reflect.DeepEqual(like, want) {
		t.Fatalf("bulk like: %v", like)
	}
	tag := fields(tagInfo("remove", []string{"sea", "trip"})("e2", r))
	want = map[string]any{"effect_id": "e2", "action": agent.ToolTagAssets, "ref_id": "ref-1", "count": float64(2),
		"mode": "remove", "tags": []any{"sea", "trip"}}
	if !reflect.DeepEqual(tag, want) {
		t.Fatalf("tag: %v", tag)
	}
}

// TestTagOutput: tag_assets answers the model the old TagAssetsOutput: the
// message as summary, a commit's ref and count, a rejection's summary alone.
func TestTagOutput(t *testing.T) {
	fields := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	committed := tagOutput(&EffectOutput{Message: "m", Count: 2, AlreadyCommitted: true, committed: true}, "ref-1")
	if got := fields(committed); got != `{"ref_id":"ref-1","count":2,"summary":"m","already_committed":true}` {
		t.Fatalf("commit: %s", got)
	}
	declined := tagOutput(&EffectOutput{Message: "Tag change was not applied: the user declined."}, "ref-1")
	if got := fields(declined); got != `{"summary":"Tag change was not applied: the user declined."}` {
		t.Fatalf("rejection: %s", got)
	}
	failed := tagOutput(&EffectOutput{Error: agent.InternalError("tag change")}, "ref-1")
	if failed.Error == nil || failed.RefID != "" || failed.Summary != "" {
		t.Fatalf("failure: %+v", failed)
	}
}
