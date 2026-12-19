package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

// Run is a row of agent_runs.
type Run struct {
	ID              id.ID
	User            owner.UserID
	Thread          string
	Status          agent.RunState
	Activation      agent.ActivationState
	CancelRequested time.Time // zero when none
	StartedAt       time.Time
	FinishedAt      time.Time // zero while live
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Runs is the only Go writer of agent_runs, which is also the writer of the
// finish transaction's other rows (Finish).
type Runs struct{}

func runOf(user owner.UserID, thread string, r getRunRow) (Run, error) {
	run := Run{User: user, Thread: thread, CancelRequested: r.CancelRequestedAt.Time, StartedAt: r.StartedAt.Time,
		FinishedAt: r.FinishedAt.Time, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time}
	var err error
	if run.ID, err = parseID(r.RunID); err != nil {
		return Run{}, err
	}
	if run.Status, err = agent.RunOf(r.Status); err != nil {
		return Run{}, err
	}
	if run.Activation, err = agent.ActivationOf(r.ActivationState); err != nil {
		return Run{}, err
	}
	return run, nil
}

// loadRun reads a run of the user's thread. A run id that names no run of
// theirs is the (none) row of agent-run and agent-run-activation: found is
// false and the Run has Status RunNone and Activation ActivationNone.
func loadRun(q db.Query, user owner.UserID, thread string, run id.ID) (Run, bool, error) {
	r, err := getRun(q, getRunParams{RunID: run.String(), UserID: int64(user), ThreadID: thread})
	if noRows(err) {
		return Run{ID: run, User: user, Thread: thread, Status: agent.RunNone, Activation: agent.ActivationNone}, false, nil
	}
	if err != nil {
		return Run{}, false, err
	}
	out, err := runOf(user, thread, r)
	return out, err == nil, err
}

// existingRun is loadRun where a missing run is agent.ErrNotFound.
func existingRun(q db.Query, user owner.UserID, thread string, run id.ID) (Run, error) {
	r, found, err := loadRun(q, user, thread, run)
	if err != nil {
		return Run{}, err
	}
	if !found {
		return Run{}, agent.ErrNotFound
	}
	return r, nil
}

// Get is the old GetAgentRun: the run of one of the scope's threads.
func (Runs) Get(sc owner.Scope, thread string, run id.ID) db.Read[Run] {
	return func(q db.Query) (Run, error) {
		user, err := userOf(sc)
		if err != nil {
			return Run{}, err
		}
		return existingRun(q, user, thread, run)
	}
}

// insertRun makes a run row with the states agent.DecideCreateRun stepped from
// (none) (agent-run N or P, agent-run-activation create or create-prepared).
func insertRun(tx db.Tx, user owner.UserID, thread string, prepared bool) (id.ID, error) {
	live := false
	if !prepared {
		r, err := threadHasActiveRun(tx, threadHasActiveRunParams{UserID: int64(user), ThreadID: thread})
		if err != nil {
			return id.ID{}, err
		}
		live = r.Live
	}
	status, act, err := agent.DecideCreateRun(prepared, live)
	if err != nil {
		return id.ID{}, err
	}
	rid := tx.NewID()
	if err := createRun(tx, createRunParams{RunID: rid.String(), UserID: int64(user), ThreadID: thread,
		Status: string(status), ActivationState: string(act), StartedAt: db.TimeOf(tx.Now())}); err != nil {
		return id.ID{}, fmt.Errorf("create agent run: %w", err)
	}
	return rid, nil
}

// Begin is the old createRun behind AskAgent: the thread is read and its bind
// decided (event B bind-run of agent-thread-status), then a run row is made,
// stepped from (none) (agent-run N create), and bound to the thread, which
// becomes `active`. A thread that is not the scope's is agent.ErrNotFound; one
// that has a run is agent.ErrActiveRun and nothing is written.
func (Runs) Begin(sc owner.Scope, thread string) db.Write[Run] {
	return func(tx db.Tx) (Run, error) {
		user, err := userOf(sc)
		if err != nil {
			return Run{}, err
		}
		th, _, err := loadThread(tx, user, thread)
		if err != nil {
			return Run{}, err
		}
		if _, err := agent.DecideBindRun(th.Status); err != nil {
			return Run{}, err
		}
		rid, err := insertRun(tx, user, thread, false)
		if err != nil {
			return Run{}, err
		}
		bound := rid.String()
		if err := bindRun(tx, bindRunParams{UserID: int64(user), ThreadID: thread, ActiveRunID: &bound,
			UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
			return Run{}, fmt.Errorf("bind active agent run: %w", err)
		}
		return existingRun(tx, user, thread, rid)
	}
}

// Prepared is the thread and the run row a resume starts from.
type Prepared struct {
	Thread Thread
	Run    Run
}

// PrepareResume is the old createPreparedRunRecord behind ResumeAgent: the
// resume's opening read (agent.DecideResumable: the refusals of
// agent-thread-status R and agent-thread-mode R, amendment 517) and then a run
// row reserved outside the one-live-run index (agent-run P create-prepared).
// Nothing else changes until Activate. A refusal is agent.ErrNotFound.
func (Runs) PrepareResume(sc owner.Scope, thread string) db.Write[Prepared] {
	return func(tx db.Tx) (Prepared, error) {
		user, err := userOf(sc)
		if err != nil {
			return Prepared{}, err
		}
		th, _, err := loadThread(tx, user, thread)
		if err != nil {
			return Prepared{}, err
		}
		if _, err := agent.DecideResumable(th.Status, !th.ActiveRun.IsZero(), th.PolicyVersion, th.Mode); err != nil {
			return Prepared{}, err
		}
		rid, err := insertRun(tx, user, thread, true)
		if err != nil {
			return Prepared{}, err
		}
		run, err := existingRun(tx, user, thread, rid)
		return Prepared{Thread: th, Run: run}, err
	}
}

// Activate is the transaction of a resume once the checkpoint accepted it
// (agent-run G, agent-run-activation finish-terminal of the old run and
// activate of the new one, agent-thread-status R): the
// awaiting run is completed, the prepared run becomes active and the thread's
// run moves to it. A race that changed any of the three is agent.ErrNotFound or
// agent.ErrResumeLost and nothing is written, so the confirmation stays
// retryable.
func (Runs) Activate(sc owner.Scope, thread string, old, next id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(sc)
		if err != nil {
			return struct{}{}, err
		}
		th, err := existingThread(tx, user, thread)
		if err != nil {
			return struct{}{}, err
		}
		or, err := existingRun(tx, user, thread, old)
		if err != nil {
			return struct{}{}, err
		}
		nr, _, err := loadRun(tx, user, thread, next)
		if err != nil {
			return struct{}{}, err
		}
		plan, err := agent.DecideResume(agent.ResumeFacts{
			Old: or.Status, OldActivation: or.Activation, New: nr.Status, NewActivation: nr.Activation,
			Thread: th.Status, ThreadOnOld: th.ActiveRun == old,
		})
		if err != nil {
			return struct{}{}, err
		}
		now := db.TimeOf(tx.Now())
		if err := consumeAwaitingRun(tx, consumeAwaitingRunParams{Status: string(plan.Old), ActivationState: string(plan.OldActivation),
			UpdatedAt: now, RunID: old.String(), UserID: int64(user), ThreadID: thread}); err != nil {
			return struct{}{}, fmt.Errorf("finish awaiting agent run: %w", err)
		}
		if err := activatePreparedRun(tx, activatePreparedRunParams{RunID: next.String(), UserID: int64(user), ThreadID: thread,
			ActivationState: string(plan.NewActivation), UpdatedAt: now}); err != nil {
			return struct{}{}, fmt.Errorf("activate prepared agent run: %w", err)
		}
		nextID, oldID := next.String(), old.String()
		if err := swapThreadRun(tx, swapThreadRunParams{NextRunID: &nextID, UpdatedAt: now, UserID: int64(user),
			ThreadID: thread, OldRunID: &oldID}); err != nil {
			return struct{}{}, fmt.Errorf("transition active agent run: %w", err)
		}
		return struct{}{}, nil
	}
}

// CancelRequest is what RequestCancel did.
type CancelRequest struct {
	// Status is the run's status after the request (before it, for a run that
	// is already final, which the caller answers with).
	Status agent.RunState
	// Matched says the run was live, so the request was written. Whether a
	// handle exists, and so whether the caller finishes the run at once
	// (agent-run E, FinishNoHandle), is the registry's answer, asked after
	// this write (amendment 516).
	Matched bool
}

// RequestCancel is the old RequestAgentRunCancel (event D cancel-live), the write
// every cancel takes first: a running run becomes cancel_requested, every live
// run records the request time, an awaiting one keeping its status (amendment
// 516). A final run is answered with its stored status and nothing is written.
// A run that is not the scope's thread's is agent.ErrNotFound, the (none) cell.
func (Runs) RequestCancel(sc owner.Scope, thread string, run id.ID) db.Write[CancelRequest] {
	return func(tx db.Tx) (CancelRequest, error) {
		user, err := userOf(sc)
		if err != nil {
			return CancelRequest{}, err
		}
		cur, _, err := loadRun(tx, user, thread, run)
		if err != nil {
			return CancelRequest{}, err
		}
		to, err := agent.DecideRequestCancel(cur.Status)
		if err != nil {
			var refusal *table.Refusal
			if cur.Status.Terminal() && errors.As(err, &refusal) {
				// The cell of a final run: CancelRun answers its stored
				// status (agent_service.go:443-451).
				return CancelRequest{Status: cur.Status}, nil
			}
			return CancelRequest{}, err
		}
		if err := requestRunCancel(tx, requestRunCancelParams{RunID: run.String(), UserID: int64(user), ThreadID: thread,
			Status: string(to), UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
			return CancelRequest{}, fmt.Errorf("request agent run cancel: %w", err)
		}
		after, err := existingRun(tx, user, thread, run)
		if err != nil {
			return CancelRequest{}, err
		}
		return CancelRequest{Status: after.Status, Matched: true}, nil
	}
}

// Finished is what Finish decided and wrote.
type Finished struct {
	// Status is the run's status after the finish, or the one it had when the
	// finish was refused.
	Status agent.RunState
	// Settled says the finish was taken; false is a refusal (the run was final,
	// or awaiting and finished as anything but cancelled) that wrote nothing.
	Settled bool
	Plan    agent.FinishPlan
}

// Finish is the finish transaction of DESIGN 6.3: it reads whether the run
// committed an effect and whether the thread has a checkpoint (amendment 517),
// decides (agent.DecideFinish), writes the run and, only when the thread was
// bound to this run, the thread, its checkpoint, its pending effects and its
// refs (amendment 055). A finish of a run that cannot take the event is Settled
// false and writes nothing. A run that is not the scope's thread's is the
// (none) cell's refusal, agent.ErrNotFound.
func (Runs) Finish(sc owner.Scope, thread string, run id.ID, status agent.RunState, cause agent.FinishCause) db.Write[Finished] {
	return func(tx db.Tx) (Finished, error) {
		user, err := userOf(sc)
		if err != nil {
			return Finished{}, err
		}
		return finish(tx, user, thread, run, status, cause)
	}
}

func finish(tx db.Tx, user owner.UserID, thread string, run id.ID, status agent.RunState, cause agent.FinishCause) (Finished, error) {
	cur, _, err := loadRun(tx, user, thread, run)
	if err != nil {
		return Finished{}, err
	}
	th, _, err := loadThread(tx, user, thread)
	if err != nil {
		return Finished{}, err
	}
	rid := run.String()
	committed, err := runCommittedEffect(tx, runCommittedEffectParams{UserID: int64(user), ThreadID: thread, ExecutingRunID: &rid})
	if err != nil {
		return Finished{}, err
	}
	checkpoint, err := checkpointExists(tx, checkpointExistsParams{ID: agent.CheckpointKey(int64(user), thread)})
	if err != nil {
		return Finished{}, err
	}
	plan, err := agent.DecideFinish(agent.FinishFacts{
		Run: cur.Status, Activation: cur.Activation, Thread: th.Status, Bound: th.ActiveRun == run,
		Requested: status, Cause: cause, Committed: committed.Committed, HasCheckpoint: checkpoint.Present,
	})
	var refusal *table.Refusal
	if err != nil && !errors.Is(err, agent.ErrNotFound) && errors.As(err, &refusal) {
		return Finished{Status: cur.Status}, nil
	}
	if err != nil {
		return Finished{}, err
	}
	now := db.TimeOf(tx.Now())
	var finalAt db.Time
	if plan.Run.Terminal() {
		finalAt = now
	}
	if err := finishRun(tx, finishRunParams{Status: string(plan.Run), ActivationState: string(plan.Activation),
		FinishedAt: finalAt, UpdatedAt: now, RunID: rid, UserID: int64(user), ThreadID: thread}); err != nil {
		return Finished{}, fmt.Errorf("finish agent run: %w", err)
	}
	if !plan.ThreadChanged {
		return Finished{Status: plan.Run, Settled: true, Plan: plan}, nil
	}
	var bound *string
	if plan.Thread == agent.ThreadAwaitingConfirmation {
		bound = &rid
	}
	if err := finishThread(tx, finishThreadParams{Status: agent.ThreadStatus(plan.Thread), BoundRunID: bound,
		UpdatedAt: now, UserID: int64(user), ThreadID: thread, RunID: &rid}); err != nil {
		return Finished{}, fmt.Errorf("finish agent thread: %w", err)
	}
	if plan.DeleteCheckpoint {
		if err := deleteCheckpoint(tx, deleteCheckpointParams{ID: th.CheckpointKey}); err != nil {
			return Finished{}, fmt.Errorf("delete checkpoint: %w", err)
		}
	}
	if plan.CancelEffects {
		if err := cancelEffects(tx, user, thread, now); err != nil {
			return Finished{}, err
		}
	}
	if plan.ReleaseRefs || plan.DeleteRefs {
		if err := settleRefs(tx, user, th, plan.DeleteRefs, tx.Now()); err != nil {
			return Finished{}, err
		}
	}
	return Finished{Status: plan.Run, Settled: true, Plan: plan}, nil
}

// cancelEffects is event L cancel-run of every effect of the thread: each row
// is stepped (agent.DecideCancelEffects) and a pending one is written
// cancelled; any other is the cell's refusal (`AND status = 'pending'`,
// agent.sql:257) and is left as it is.
func cancelEffects(tx db.Tx, user owner.UserID, thread string, now db.Time) error {
	rows, err := threadEffectStatuses(tx, threadEffectStatusesParams{UserID: int64(user), ThreadID: thread})
	if err != nil {
		return err
	}
	for _, r := range rows {
		from, err := agent.EffectOf(r.Status)
		if err != nil {
			return err
		}
		to, err := agent.DecideCancelEffects(from)
		var refusal *table.Refusal
		if errors.As(err, &refusal) {
			continue
		}
		if err != nil {
			return err
		}
		if to != agent.EffectCancelled {
			return fmt.Errorf("%w: %v x L cancel-run left %v", agent.ErrTarget, from, to)
		}
		if err := setEffectStatus(tx, setEffectStatusParams{EffectID: r.EffectID, UserID: int64(user), ThreadID: thread,
			Status: string(to), UpdatedAt: now}); err != nil {
			return fmt.Errorf("cancel pending effects: %w", err)
		}
	}
	return nil
}

// settleRefs is event R release (a run finished completed or failed) or D
// delete-scope (finished cancelled) of every ref row of the thread: each row's
// state before the finish (agent.RefOf at now, with the thread as it was) is
// stepped, and the row is written as the step's target says: released for
// RefTTL from now, or deleted.
func settleRefs(tx db.Tx, user owner.UserID, th Thread, del bool, now time.Time) error {
	rows, err := threadRefExpiries(tx, threadRefExpiriesParams{UserID: int64(user), ThreadID: th.ID})
	if err != nil {
		return err
	}
	for _, r := range rows {
		from := agent.RefOf(true, r.ExpiresAt.Time, now, th.Status, false)
		if del {
			to, err := agent.DecideRefDeleteScope(from)
			if err != nil {
				return err
			}
			if to != agent.RefAbsent {
				return fmt.Errorf("%w: %v x D delete-scope left %v", agent.ErrTarget, from, to)
			}
			if err := deleteRef(tx, deleteRefParams{UserID: int64(user), ThreadID: th.ID, RefID: r.RefID}); err != nil {
				return fmt.Errorf("delete refs: %w", err)
			}
			continue
		}
		to, err := agent.DecideRefRelease(from)
		if err != nil {
			return err
		}
		if to != agent.RefHot && to != agent.RefCold {
			return fmt.Errorf("%w: %v x R release left %v", agent.ErrTarget, from, to)
		}
		if err := releaseRef(tx, releaseRefParams{UserID: int64(user), ThreadID: th.ID, RefID: r.RefID,
			LastAccessedAt: db.TimeOf(now), ExpiresAt: db.TimeOf(agent.RefExpiry(now))}); err != nil {
			return fmt.Errorf("release refs: %w", err)
		}
	}
	return nil
}

// Unsettled is a run a dead process left: `running` or `cancel_requested`,
// prepared resume runs included (8.2 step 6).
type Unsettled struct {
	User   owner.UserID
	Thread string
	Run    id.ID
	Status agent.RunState
}

// Left lists the runs startup recovery settles, in creation order. It reads
// every user's rows and so takes the system scope.
func (Runs) Left(sc owner.Scope) db.Read[[]Unsettled] {
	return func(q db.Query) ([]Unsettled, error) {
		if !sc.IsSystem() {
			return nil, ErrScope
		}
		rows, err := leftRuns(q)
		if err != nil {
			return nil, err
		}
		out := make([]Unsettled, 0, len(rows))
		for _, r := range rows {
			u := Unsettled{User: owner.UserID(r.UserID), Thread: r.ThreadID}
			if u.Run, err = parseID(r.RunID); err != nil {
				return nil, err
			}
			if u.Status, err = agent.RunOf(r.Status); err != nil {
				return nil, err
			}
			out = append(out, u)
		}
		return out, nil
	}
}

// Recover settles one run Left listed, as the finish transaction of startup
// recovery: a running run and a run with a recorded cancel are cancelled
// (completed when it committed an effect); the thread follows only when it is
// bound to the run (agent-run H, amendments 057, 552).
func (Runs) Recover(sc owner.Scope, u Unsettled) db.Write[Finished] {
	return func(tx db.Tx) (Finished, error) {
		if !sc.IsSystem() {
			return Finished{}, ErrScope
		}
		cur, err := existingRun(tx, u.User, u.Thread, u.Run)
		if err != nil {
			return Finished{}, err
		}
		want, ok := agent.RecoveryStatus(cur.Status)
		if !ok {
			return Finished{Status: cur.Status}, nil
		}
		return finish(tx, u.User, u.Thread, u.Run, want, agent.FinishRestart)
	}
}
