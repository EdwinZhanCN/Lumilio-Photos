package ops_test

import (
	"errors"
	"fmt"
	"testing"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/ops"
)

// The cells of trash-claim a Claims decides, checked against the table of the
// machine (K1 and K2 in each state).
func TestClaimCellsAgreeWithTheTable(t *testing.T) {
	c := ops.NewClaims()
	if err := trash.Take(trash.ClaimTable, trash.ClaimFree, trash.ClaimOnK1Claim, trash.ClaimHeld); err != nil {
		t.Fatal(err)
	}
	release, err := c.Claim("entry:1")
	if err != nil {
		t.Fatalf("free x claim: %v", err)
	}
	if !c.Holds("entry:1") {
		t.Fatal("held after a claim (K3)")
	}
	// held x K1 is refused, wrapping ErrRepositoryBusy, and takes nothing of the set.
	if !trash.Refused(trashRefusal(trash.ClaimHeld, trash.ClaimOnK1Claim)) {
		t.Fatal("the table refuses held x K1")
	}
	if _, err := c.Claim("entry:2", "entry:1"); !errors.Is(err, storage.ErrRepositoryBusy) || !trash.Refused(err) {
		t.Fatalf("held x claim is the table's refusal, busy: %v", err)
	}
	if c.Holds("entry:2") {
		t.Fatal("a refused claim took a key of its set")
	}
	// K2: held -> free; a second release is a no-op (free x K2).
	release()
	release()
	if c.Holds("entry:1") {
		t.Fatal("held after release")
	}
	if _, err := c.Claim("entry:1"); err != nil {
		t.Fatalf("free again: %v", err)
	}
}

func trashRefusal(s trash.ClaimState, e trash.ClaimEvent) error {
	return trash.Take(trash.ClaimTable, s, e, trash.ClaimHeld)
}

func TestAClaimTakesKeysRepeatedInOneCallOnce(t *testing.T) {
	c := ops.NewClaims()
	release, err := c.Claim("a", "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	release()
	if c.Holds("a") || c.Holds("b") {
		t.Fatal("the release frees every key the call took")
	}
}

// INV-32: a claim cannot wait. Whatever the sequence of claims and releases, a
// key is held by at most one call, and a call is refused at once or takes its
// whole set.
// lcg is a small deterministic generator: the test names no clock and no
// library source.
type lcg struct{ state uint64 }

func (g *lcg) Intn(n int) int {
	g.state = g.state*6364136223846793005 + 1442695040888963407
	return int((g.state >> 33) % uint64(n))
}

func TestClaimsNeverShareAKeyAndNeverTakeHalf(t *testing.T) {
	rng := &lcg{state: 7}
	for round := 0; round < 200; round++ {
		c := ops.NewClaims()
		type live struct {
			keys    []string
			release func()
		}
		var calls []live
		held := map[string]int{}
		for step := 0; step < 40; step++ {
			if len(calls) > 0 && rng.Intn(3) == 0 {
				i := rng.Intn(len(calls))
				calls[i].release()
				for _, k := range calls[i].keys {
					held[k]--
				}
				calls = append(calls[:i], calls[i+1:]...)
				continue
			}
			var keys []string
			for n := rng.Intn(3) + 1; n > 0; n-- {
				keys = append(keys, fmt.Sprintf("k%d", rng.Intn(6)))
			}
			free := true
			for _, k := range keys {
				if held[k] > 0 {
					free = false
				}
			}
			release, err := c.Claim(keys...)
			if free != (err == nil) {
				t.Fatalf("round %d: keys %v free=%v err=%v", round, keys, free, err)
			}
			if err != nil {
				for _, k := range keys {
					if c.Holds(k) != (held[k] > 0) {
						t.Fatalf("round %d: a refused claim changed %s", round, k)
					}
				}
				continue
			}
			seen := map[string]bool{}
			var uniq []string
			for _, k := range keys {
				if !seen[k] {
					seen[k] = true
					uniq = append(uniq, k)
					held[k]++
				}
			}
			calls = append(calls, live{uniq, release})
		}
	}
}

// DESIGN 8.3: Quiesce refuses every later action and waits until none runs.
func TestQuiesceRefusesLaterActionsAndWaitsForRunningOnes(t *testing.T) {
	clk := clock.NewFake(epoch)
	c := ops.NewClaims()
	leave, err := c.Enter()
	if err != nil {
		t.Fatal(err)
	}
	// An action still runs: a Quiesce with no time to wait gives up, and has
	// already refused every later action.
	if err := c.Quiesce(wait.TryOnly.Start(clk)); !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("Quiesce with an action running: %v", err)
	}
	if !c.Stopped() {
		t.Fatal("a Quiesce that gave up still stops the claims")
	}
	if _, err := c.Enter(); !errors.Is(err, ops.ErrStopped) || !errors.Is(err, storage.ErrRepositoryBusy) {
		t.Fatalf("Enter after Quiesce: %v", err)
	}
	leave()
	leave() // idempotent
	if c.Running() != 0 {
		t.Fatal("running after the action returned")
	}
	if err := c.Quiesce(wait.Quiesce.Start(clk)); err != nil {
		t.Fatalf("Quiesce with none running: %v", err)
	}
	if err := c.Quiesce(wait.Quiesce.Start(clk)); err != nil {
		t.Fatalf("a second Quiesce: %v", err)
	}
}
