package store_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/owner"
)

// Property (the invariants of NormalizePresentationStack, INV-22): whatever
// mix of manual creates, removals, detections and purges ran, no stack has
// fewer than two members, positions are distinct, and every member shares the
// stack's owner and Repository. While no purge has run, positions are also
// 0..n-1 without gaps and every cover is a member: a purge deletes members by
// cascade and, as the old purge, only dissolves a degenerate stack; the next
// normalization of the stack repairs positions and cover.
func TestNoDegenerateStackEverRemains(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 5))
	for round := range 8 {
		w := newWorld(t)
		var live []assetstoretest.Inserted
		for i := range 12 {
			in := w.photo(fmt.Sprintf("IMG_%04d.jpg", 100+i), w.at(float64(i)*0.5+float64(round)))
			if i%4 != 3 {
				w.camera(in.Asset, "Cam X")
			}
			live = append(live, in)
		}
		sc := owner.Of(w.alice)
		purged := false
		for step := range 25 {
			switch op := r.IntN(4); {
			case op == 0 && len(live) >= 2:
				a, b := live[r.IntN(len(live))], live[r.IntN(len(live))]
				_, _ = do(w, stacks.CreateManual(sc, ids(a, b)))
			case op == 1 && len(live) > 0:
				must(w, stacks.RemoveMember(sc, live[r.IntN(len(live))].Asset))
			case op == 2:
				must(w, stacks.Detect(sys, w.r1))
			case op == 3 && len(live) > 4:
				i := r.IntN(len(live))
				w.purge(live[i])
				purged = true
				live = append(live[:i], live[i+1:]...)
			}
			if bad := w.count(`SELECT count(*) FROM asset_stacks stack
				WHERE (SELECT count(*) FROM asset_stack_members WHERE stack_id = stack.stack_id) < 2`); bad != 0 {
				t.Fatalf("round %d step %d: %d stacks of fewer than two members", round, step, bad)
			}
			if bad := w.count(`SELECT count(*) FROM (SELECT stack_id FROM asset_stack_members GROUP BY stack_id
				HAVING count(DISTINCT position) <> count(*))`); bad != 0 {
				t.Fatalf("round %d step %d: %d stacks with a repeated position", round, step, bad)
			}
			if bad := w.count(`SELECT count(*) FROM asset_stack_members member
				JOIN asset_stacks stack ON stack.stack_id = member.stack_id
				JOIN media_items item ON item.media_item_id = member.media_item_id
				WHERE item.owner_id IS NOT stack.owner_id OR item.repository_id IS NOT stack.repository_id`); bad != 0 {
				t.Fatalf("round %d step %d: %d members out of their stack's scope", round, step, bad)
			}
			if purged {
				continue
			}
			if bad := w.count(`SELECT count(*) FROM (SELECT stack_id FROM asset_stack_members GROUP BY stack_id
				HAVING min(position) <> 0 OR max(position) <> count(*) - 1)`); bad != 0 {
				t.Fatalf("round %d step %d: %d stacks with gaps in their positions", round, step, bad)
			}
			if bad := w.count(`SELECT count(*) FROM asset_stacks stack WHERE cover_media_item_id IS NULL OR NOT EXISTS (
				SELECT 1 FROM asset_stack_members WHERE stack_id = stack.stack_id AND media_item_id = stack.cover_media_item_id)`); bad != 0 {
				t.Fatalf("round %d step %d: %d stacks whose cover is not a member", round, step, bad)
			}
		}
	}
}
