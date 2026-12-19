package catalog_test

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// blocker is a submission that holds the writer inside its body until the
// test opens release. Its waits are on clocks nobody advances.
type blocker struct {
	started, release *wait.Gate
	clk, bodyClk     *clock.Fake // the caller's deadline clock; the body's waits, which no test advances
	g                *run.Group
	err              error
	done             *wait.Gate
}

// holdWriter starts a submission on the foreground lane and returns once its
// body is running, so everything submitted next is queued behind it.
func holdWriter(t *testing.T, e *env) *blocker {
	t.Helper()
	b := &blocker{started: wait.NewGate(), release: wait.NewGate(), clk: clock.NewFake(epoch), bodyClk: clock.NewFake(epoch), g: newGroup(e.clk), done: wait.NewGate()}
	b.g.Go("blocker", func(wait.Deadline) {
		_, b.err = catalog.Transact(e.cat.Writer, wait.WriteBackground.Start(b.clk), func(tx db.Tx) (struct{}, error) {
			b.started.Open()
			return struct{}{}, b.release.Wait(wait.Shutdown.Start(b.bodyClk))
		})
		b.done.Open()
	})
	if err := b.started.Wait(wait.Shutdown.Start(b.bodyClk)); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *blocker) finish(t *testing.T) {
	t.Helper()
	b.release.Open()
	if err := b.done.Wait(wait.Shutdown.Start(b.clk)); err != nil {
		t.Fatal(err)
	}
	if b.err != nil {
		t.Fatalf("the held submission: %v", b.err)
	}
}

// queued is a submission waiting behind a held writer, with a clock of its
// own so that the test knows when it is queued (its timer is armed) and can
// end its deadline alone.
type queued struct {
	clk  *clock.Fake
	done *wait.Gate
	err  error
	ran  bool
}

func queue(t *testing.T, e *env, g *run.Group, w *catalog.Writer, order *[]string, name string) *queued {
	t.Helper()
	q := &queued{clk: clock.NewFake(epoch), done: wait.NewGate()}
	g.Go("queued-"+name, func(wait.Deadline) {
		_, q.err = catalog.Transact(w, wait.WriteForeground.Start(q.clk), func(tx db.Tx) (struct{}, error) {
			q.ran = true
			if order != nil {
				*order = append(*order, name)
			}
			return struct{}{}, nil
		})
		q.done.Open()
	})
	q.clk.BlockUntil(1)
	return q
}

func (q *queued) wait(t *testing.T, e *env) {
	t.Helper()
	if err := q.done.Wait(wait.Shutdown.Start(q.clk)); err != nil {
		t.Fatal(err)
	}
}

// A queued submission whose deadline passes is withdrawn and never runs.
func TestQueuedSubmissionIsWithdrawnAtItsDeadline(t *testing.T) {
	e := newEnv(t)
	hold := holdWriter(t, e)
	q := queue(t, e, hold.g, e.cat.Writer, nil, "late")
	q.clk.Advance(wait.WriteForeground.Start(q.clk).At().Sub(q.clk.Now()))
	q.wait(t, e)
	if !errors.Is(q.err, wait.ErrTimeout) {
		t.Fatalf("withdrawn submission answered %v", q.err)
	}
	hold.finish(t)
	if q.ran {
		t.Fatal("a withdrawn submission ran")
	}
	// The next submission is not affected.
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('ok')"); err != nil {
		t.Fatal(err)
	}
}

// Once it has started a submission runs to the end, whatever its deadline,
// and the caller gets its result.
func TestStartedSubmissionRunsToTheEndPastItsDeadline(t *testing.T) {
	e := newEnv(t)
	hold := holdWriter(t, e)
	// The held body's caller has a deadline of its own clock: end it.
	hold.clk.BlockUntil(1) // its caller is waiting for the answer
	hold.clk.Advance(wait.WriteBackground.Start(hold.clk).At().Sub(hold.clk.Now()))
	hold.finish(t) // the body was released, committed, and the caller still got nil
}

func TestLanesServeForegroundFirstAndOneBackgroundAfterEight(t *testing.T) {
	e := newEnv(t)
	hold := holdWriter(t, e) // served as the first foreground submission: the run is 1
	var order []string
	var qs []*queued
	for i := 1; i <= 9; i++ {
		qs = append(qs, queue(t, e, hold.g, e.cat.Writer, &order, "f"+strconv.Itoa(i)))
	}
	qs = append(qs, queue(t, e, hold.g, e.cat.Writer.Background(), &order, "b"))
	hold.finish(t)
	for _, q := range qs {
		q.wait(t, e)
		if q.err != nil {
			t.Fatal(q.err)
		}
	}
	got := strings.Join(order, " ")
	want := "f1 f2 f3 f4 f5 f6 f7 b f8 f9"
	if got != want {
		t.Fatalf("order %q, want %q", got, want)
	}
}

func TestCloseAnswersQueuedSubmissionsStoppedAndRefusesNewOnes(t *testing.T) {
	e := newEnv(t)
	hold := holdWriter(t, e)
	q := queue(t, e, hold.g, e.cat.Writer, nil, "queued")
	closed := wait.NewGate()
	closeClk := clock.NewFake(epoch)
	var closeErr error
	hold.g.Go("close", func(wait.Deadline) {
		closeErr = e.cat.Close(wait.Shutdown.Start(closeClk))
		closed.Open()
	})
	// Close is joining the writer's group (its timer is armed): the writer is
	// stopping, and the running submission has not finished.
	closeClk.BlockUntil(1)
	if _, err := catalog.Transact(e.cat.Writer, e.wdl(), func(tx db.Tx) (int, error) { return 1, nil }); !errors.Is(err, catalog.ErrStopped) {
		t.Fatalf("submission while stopping: %v", err)
	}
	hold.finish(t) // the running one is finished, not cut
	q.wait(t, e)
	if !errors.Is(q.err, catalog.ErrStopped) || q.ran {
		t.Fatalf("queued submission: err %v, ran %v", q.err, q.ran)
	}
	if err := closed.Wait(wait.Shutdown.Start(closeClk)); err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}
	if _, err := catalog.Transact(e.cat.Writer, e.wdl(), func(tx db.Tx) (int, error) { return 1, nil }); !errors.Is(err, catalog.ErrStopped) {
		t.Fatalf("submission after Close: %v", err)
	}
	if _, err := catalog.View(e.cat.Reader, e.rdl(), func(q db.Query) (int, error) { return 1, nil }); !errors.Is(err, catalog.ErrStopped) {
		t.Fatalf("view after Close: %v", err)
	}
	if err := e.cat.Close(e.wdl()); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	e.cat = nil
}

// A Close whose join does not complete says so and names the writer, and the
// caller then holds nothing it could release (8.3).
func TestCloseNamesTheWriterWhenTheJoinDoesNotComplete(t *testing.T) {
	e := newEnv(t)
	hold := holdWriter(t, e)
	err := e.cat.Close(pastDeadline())
	if err == nil || !strings.Contains(err.Error(), "catalog-writer") {
		t.Fatalf("Close = %v, want an error naming catalog-writer", err)
	}
	if !strings.Contains(err.Error(), "still running: catalog-writer") {
		t.Fatalf("Close = %v, want the running goroutine named", err)
	}
	hold.release.Open()
	_ = hold.done.Wait(wait.Shutdown.Start(hold.clk))
	e.cat = nil
}

// A started submission whose caller's deadline has passed, when the group is
// stopped, still gets the answer of its own transaction and never a wait
// error: there is no third case beside its result and its withdrawal (6.1).
func TestStartedSubmissionAnswersItsCallerAfterTheGroupIsStopped(t *testing.T) {
	e := newEnv(t)
	hold := holdWriter(t, e)
	hold.clk.BlockUntil(1) // its caller is waiting for the answer
	hold.clk.Advance(wait.WriteBackground.Start(hold.clk).At().Sub(hold.clk.Now()))
	// The caller's deadline has passed and it has not been withdrawn: it
	// waits for the answer. Stop the group under it.
	if err := e.cat.Close(pastDeadline()); err == nil {
		t.Fatal("Close joined a writer that is held")
	}
	hold.release.Open()
	if err := hold.done.Wait(wait.Shutdown.Start(hold.clk)); err != nil {
		t.Fatal(err)
	}
	if hold.err != nil {
		t.Fatalf("the started submission's caller got %v, not the answer of its transaction", hold.err)
	}
	e.cat = nil
}

// The WAL stays bounded under a run of commits and is empty after Close
// (amendment 417).
func TestWALIsBoundedAndEmptyAfterClose(t *testing.T) {
	e := newEnv(t)
	payload := make([]byte, 64<<10)
	var peak int64
	for i := 0; i < 300; i++ {
		if err := e.exec("INSERT INTO catalog_probe (v, payload) VALUES (?, ?)", "row"+strconv.Itoa(i), payload); err != nil {
			t.Fatal(err)
		}
		if st, err := os.Stat(e.path + "-wal"); err == nil && st.Size() > peak {
			peak = st.Size()
		}
	}
	// 300 commits of 64 KiB are ~19 MiB; 1000 pages of 4 KiB are the threshold.
	if peak == 0 || peak > 8<<20 {
		t.Fatalf("WAL peaked at %d bytes", peak)
	}
	e.close()
	if st, err := os.Stat(e.path + "-wal"); err == nil && st.Size() != 0 {
		t.Fatalf("WAL is %d bytes after Close", st.Size())
	}
}
