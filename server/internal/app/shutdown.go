package app

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/work/states"
)

// ErrOwnershipRetained ends the process: a quiesce, a join or the catalog's
// Close did not complete, so the generation released nothing and the process
// exit drops its lock files and the catalog's lock (DESIGN 8.3, legacy:
// server/app/app.go:192-216, errSQLiteOwnershipRetained).
var ErrOwnershipRetained = errors.New("app: the generation could not be quiesced or joined; ownership is retained until the process exits")

// shutdown is DESIGN 8.3. It returns nil only when the generation ended
// completely: the catalog is closed and every claim released. An error that
// wraps ErrOwnershipRetained means none of that happened and Run must neither
// apply a restore nor start another generation.
func (g *Gen) shutdown() error {
	g.ready.Store(false)
	// Event streams end when shutdown begins, not when their clients leave.
	g.stopStream()
	if g.Catalog == nil {
		// Nothing was started: the generation ends owned -> closed (E9).
		g.queueStep(states.GenE9Shutdown)
		return nil
	}
	if g.transport != nil {
		draining := wait.Shutdown.Start(g.Clock)
		if g.frontStop != nil {
			g.frontStop.Cancel()
		}
		if err := g.transport.Shutdown(draining); err != nil {
			g.Log.Warn("HTTP transport did not drain within the shutdown budget", "err", err)
		}
		if g.frontStop != nil {
			for _, f := range g.fronts {
				if err := f.ended.Wait(draining); err != nil {
					g.Log.Warn("a front did not end within the shutdown budget", "front", f.name, "err", err)
				}
			}
		}
	}

	// The commands the fence cannot cover, then the fence, all bounded by one
	// deadline of the budget Quiesce.
	// A failed start may have made no coordinator or fence yet: only what
	// exists is stopped (DESIGN 8.2).
	var q access.Quiesced
	var cmds []namedStop
	if g.Coordinator != nil {
		cmds = append(cmds, namedStop{"repository-lifecycle", func(dl wait.Deadline) error {
			var err error
			q, err = g.Coordinator.Quiesce(dl)
			return err
		}})
	}
	cmds = append(cmds, g.quiescers...)
	dl := wait.Quiesce.Start(g.Clock)
	if pending := g.rounds(dl, cmds); len(pending) != 0 {
		return g.retained("quiesce", pending)
	}
	if g.Fence != nil {
		if pending := g.rounds(dl, []namedStop{{"repofs-fence", g.Fence.Close}}); len(pending) != 0 {
			return g.retained("fence", pending)
		}
	}

	// The deriver, the dispatcher and the loops stop; stores outside the
	// catalog close; the group joins. queue-database E9 comes first: a
	// generation that started dispatch drains, one that did not is closed
	// (amendment 489).
	g.queueStep(states.GenE9Shutdown)
	g.Group.Stop()
	for _, c := range g.closers {
		if err := c.fn(wait.Cleanup.Start(g.Clock)); err != nil {
			g.Log.Warn("closing a store failed", "store", c.name, "err", err)
		}
	}
	j, err := g.Group.Wait(wait.Shutdown.Start(g.Clock))
	if err := g.Group.Errors(); err != nil {
		g.Log.Error("a goroutine of the generation panicked", "err", err)
	}
	if err != nil {
		// The join ran out: E10, the conservative column, whatever is still
		// running; the names are logged by retained (amendment 489).
		running := g.Group.Running()
		if g.queue.dispatching() {
			g.queueStep(states.GenE10DrainFailed)
		}
		return g.retained("join", running)
	}
	// Every goroutine returned: the drain is done (E14).
	if g.queue.dispatching() {
		g.queueStep(states.GenE14DrainDone)
	}

	// Release runtime ownership: it needs both proofs.
	if g.Coordinator != nil {
		released, err := g.Coordinator.ReleaseAll(q, j)
		if err != nil {
			return fmt.Errorf("%w: release ownership: %w", ErrOwnershipRetained, err)
		}
		g.Log.Info("runtime ownership released", "keys", len(released))
	}

	if err := g.Catalog.Close(wait.Shutdown.Start(g.Clock)); err != nil {
		return fmt.Errorf("%w: close the catalog: %w", ErrOwnershipRetained, err)
	}
	return nil
}

// rounds calls every command until each returned nil, logging the names of
// those still in flight after every round, until dl ends. It returns the names
// still pending. A command's own failure other than its wait running out is
// final: calling it again would only repeat it.
func (g *Gen) rounds(dl wait.Deadline, cmds []namedStop) []string {
	done := make([]bool, len(cmds))
	for {
		var pending []string
		final := false
		for i, c := range cmds {
			if done[i] {
				continue
			}
			err := c.fn(dl.Within(wait.Shutdown))
			if err == nil {
				done[i] = true
				continue
			}
			pending = append(pending, c.name)
			if !errors.Is(err, wait.ErrTimeout) && !errors.Is(err, wait.ErrCancelled) {
				g.Log.Error("shutdown command failed", "command", c.name, "err", err)
				final = true
			}
		}
		if len(pending) == 0 {
			return nil
		}
		g.Log.Warn("commands still in flight at shutdown", "commands", joinNames(pending))
		if final || dl.Err() != nil {
			return pending
		}
	}
}

// queueStep takes a step of queue-database during shutdown. A refusal is a
// fault of this package's order, not of the generation: it is logged and the
// shutdown goes on, so ownership is still released or retained as 8.3 says.
func (g *Gen) queueStep(ev states.GenEvent) {
	if err := g.queue.step(ev); err != nil {
		g.Log.Error("queue-database refused a shutdown step", "err", err)
	}
}

func (g *Gen) retained(what string, names []string) error {
	g.Log.Error("generation did not end: releasing nothing; the process must exit",
		"stage", what, "running", joinNames(names))
	return fmt.Errorf("%w: %s did not complete (%s)", ErrOwnershipRetained, what, joinNames(names))
}
