package ops

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/upload"
)

// opKind is what a manifest operation does to `work/uploads/<session>`.
type opKind uint8

const (
	opWrite          opKind = iota + 1 // write session.json
	opRemoveManifest                   // remove session.json and the directory once empty
	opRemoveDir                        // remove the whole directory
	opBarrier                          // nothing: answers once every earlier operation is settled
)

// ManifestOp is one order of a session step to the manifest writer (amendment
// 111): the operation of a revision of one session id.
type ManifestOp struct {
	ID         string
	Repository string
	Revision   uint64
	Kind       opKind
	Manifest   repofs.UploadManifest
	Answer     *Answer
}

// Answer is what a request that must know whether its write landed waits for.
type Answer struct {
	gate *wait.Gate
	err  error // written before the gate opens
}

func newAnswer() *Answer { return &Answer{gate: wait.NewGate()} }

func (a *Answer) settle(err error) {
	a.err = err
	a.gate.Open()
}

// Wait is the writer's answer, or the end of dl: a wait that ends first is
// upload.ErrBusy and leaves the operation queued, where its revision still
// orders it (TODO(port), U13).
func (a *Answer) Wait(dl wait.Deadline) error {
	if a == nil {
		return nil
	}
	if err := a.gate.Wait(dl); err != nil {
		return fmt.Errorf("%w: the manifest write did not answer: %w", upload.ErrBusy, err)
	}
	return a.err
}

// ErrManifest is a manifest operation that failed for a reason other than a busy
// Repository: the old message, "failed to persist upload session".
var ErrManifest = errors.New("failed to persist upload session")

// Enqueue puts the operation on the writer's queue after the cell step that
// made it. A full queue is busy; a nil operation is nothing.
func (s *Service) Enqueue(rq Request, op *ManifestOp) error {
	if op == nil {
		return nil
	}
	if err := s.manifests.Put(rq.Deadline(wait.WriteForeground), op); err != nil {
		op.Answer.settle(fmt.Errorf("%w: %w", upload.ErrBusy, err))
		return fmt.Errorf("%w: %w", upload.ErrBusy, err)
	}
	return nil
}

// enqueueLogged puts op on the writer's queue and goes on whatever becomes of
// it: the write of a session's creation is the writer's, not the request's
// (legacy: session_manager.go:145). A full queue is logged, as Expire does.
func (s *Service) enqueueLogged(rq Request, op *ManifestOp, what string) {
	if err := s.Enqueue(rq, op); err != nil {
		s.log.Warn("upload: manifest of a session", "step", what, "session", op.ID, "error", err)
	}
}

// Persist enqueues op and waits for its answer within dl (the chunk path's
// "failed to persist upload session").
func (s *Service) Persist(rq Request, op *ManifestOp) error {
	if op == nil {
		return nil
	}
	if err := s.Enqueue(rq, op); err != nil {
		return err
	}
	return op.Answer.Wait(rq.Deadline(wait.WriteForeground))
}

// Flush answers once every manifest operation queued before it is settled: the
// writer is one goroutine over a FIFO queue. A test and the shutdown wait on it.
func (s *Service) Flush(rq Request) error {
	return s.Persist(rq, &ManifestOp{Kind: opBarrier, Answer: newAnswer()})
}

// RunManifestWriter is the loop `upload-manifest-writer` (DESIGN 6.4, 8.2): the
// one goroutine that writes and removes manifests. It applies an operation only
// when its revision is greater than the last it settled for the id; an
// operation the Repository refused busy, or that failed, settles its revision
// too, so nothing older lands after it.
func (s *Service) RunManifestWriter(stop wait.Deadline) {
	written := map[string]uint64{}
	for {
		op, err := s.manifests.Take(stop)
		if err != nil {
			return
		}
		if op.Kind == opBarrier {
			op.Answer.settle(nil)
			continue
		}
		if op.Revision <= written[op.ID] {
			op.Answer.settle(nil)
			continue
		}
		err = s.applyManifest(op)
		written[op.ID] = op.Revision
		if err != nil {
			s.log.Warn("upload manifest", "session", op.ID, "error", err)
		}
		op.Answer.settle(err)
	}
}

// applyManifest runs one operation against the Repository's tree.
func (s *Service) applyManifest(op *ManifestOp) error {
	session, err := id.Parse(op.ID)
	if err != nil {
		return err
	}
	rid, err := id.Parse(op.Repository)
	if err != nil {
		return err
	}
	dl := wait.ReadSnapshot.Start(s.cfg.Clock)
	switch op.Kind {
	case opWrite:
		var target Target
		if target, err = s.targetOf(dl, rid, 0); err == nil {
			err = s.cfg.Upload.WriteManifest(target.Handle, target.Admission, session, op.Manifest)
		}
	case opRemoveManifest, opRemoveDir:
		// A removal needs no admission (amendment 470): a paused or low-space
		// Repository is cleaned up.
		var repo repofs.Repo
		if repo, err = s.reachable(dl, rid); err == nil {
			if op.Kind == opRemoveDir {
				err = s.cfg.Upload.RemoveSession(repo, session)
				break
			}
			var p repofs.Path
			if p, err = repofs.UploadManifestPath(session); err == nil {
				err = s.cfg.Upload.RemoveStaged(repo, p)
			}
		}
	case opBarrier:
		// settled by the loop; nothing to apply
	default:
		err = fmt.Errorf("manifest operation %d", op.Kind)
	}
	return busyOr(err)
}

// busyOr is the answer of a file step: a Repository under a barrier or one that
// refuses writes is busy (INV-52, INV-13); anything else is the old failure.
func busyOr(err error) error {
	switch {
	case err == nil:
		return nil
	case isBusy(err):
		return fmt.Errorf("%w: %w", upload.ErrBusy, err)
	}
	return fmt.Errorf("%w: %w", ErrManifest, err)
}

// isBusy says whether err is a Repository that cannot be opened for a write now.
func isBusy(err error) bool {
	return errors.Is(err, repofs.ErrBusy) || errors.Is(err, storage.ErrRepositoryBusy) || errors.Is(err, upload.ErrBusy)
}
