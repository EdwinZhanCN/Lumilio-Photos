package access

import (
	"errors"
	"fmt"
	"path/filepath"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/native/hostfs"
)

// Kind is what a claimed path is.
type Kind string

const (
	KindRepository      Kind = "repository"
	KindStorageLocation Kind = "storage_location"
)

func (k Kind) lockName() string {
	if k == KindStorageLocation {
		return ".lumilioroot.lock"
	}
	return ".lumiliorepo.lock"
}

func claimKey(k Kind, path string) string { return string(k) + ":" + path }

// StartOwnership is event acquire-all: ownership turns on with no claim. It is
// refused while on (states.ErrOwnershipActive). The boot's claims follow, one
// ClaimBoot each (DESIGN 8.2 step 2).
func (c *Coordinator) StartOwnership() error {
	return cell.Do(c.st, func(s *state) error { return s.own.AcquireAll() })
}

// Claimed is what one claim did, for the undo of a failed operation.
type Claimed struct {
	key  string
	took bool
}

// Took reports that the claim made a new key held (unclaimed to held). A no-op
// claim, or a re-key of a moved tree, did not.
func (c Claimed) Took() bool { return c.took }

// ClaimBoot claims a path before any lease can be taken (startup step 2). A
// contended path answers ErrContended; the caller writes the Repository
// `offline` and goes on.
func (c *Coordinator) ClaimBoot(kind Kind, path string) (Claimed, error) {
	return c.claim(kind, path)
}

// Claim claims a path under the live lifecycle lease of what it names
// (amendment 126). It is one try on the OS lock and never waits (amendment 159).
func (c *Coordinator) Claim(l *Lease, kind Kind, path string) (Claimed, error) {
	if !l.Live() {
		return Claimed{}, ErrNoLease
	}
	return c.claim(kind, path)
}

type heldLock struct {
	key  string
	lock *hostfs.Lock
}

func (c *Coordinator) claim(kind Kind, path string) (Claimed, error) {
	key := claimKey(kind, path)
	type snap struct {
		noop   bool
		others []heldLock
	}
	prefix := string(kind) + ":"
	sn := cell.Do(c.st, func(s *state) snap {
		if s.claimIsNoop(key) {
			return snap{noop: true}
		}
		return snap{others: s.locksOfKind(prefix)}
	})
	if sn.noop {
		return Claimed{key: key}, nil
	}
	lockPath := filepath.Join(path, kind.lockName())
	// The lock file may be the one this process holds, carried along by a move
	// of its tree: advisory locks are per open file, so the held claim follows.
	for _, o := range sn.others {
		if !o.lock.SameFile(lockPath) {
			continue
		}
		if cell.Do(c.st, func(s *state) bool { return s.followLock(o.key, key, o.lock) }) {
			return Claimed{key: key}, nil
		}
	}
	lock, err := hostfs.TryLock(lockPath, true, c.clock.Now())
	if err != nil {
		if errors.Is(err, hostfs.ErrLockHeld) {
			return Claimed{}, fmt.Errorf("%w: %s", ErrContended, path)
		}
		return Claimed{}, fmt.Errorf("claim runtime %s ownership for %s: %w", kind, path, err)
	}
	if !cell.Do(c.st, func(s *state) bool { return s.holdLock(key, lock) }) {
		lock.Release()
		return Claimed{key: key}, nil
	}
	return Claimed{key: key, took: true}, nil
}

// Release is event detach: the claim of a path is given back, under the
// detach's live lease (amendment 126). It reports whether one was held.
func (c *Coordinator) Release(l *Lease, kind Kind, path string) (bool, error) {
	if !l.Live() {
		return false, ErrNoLease
	}
	return c.drop(claimKey(kind, path)), nil
}

// Undo is event undo-release: a failed operation gives back the claim it took,
// under the same lease (amendment 127). A claim that was a no-op stays held.
func (c *Coordinator) Undo(l *Lease, cl Claimed) error {
	if !l.Live() {
		return ErrNoLease
	}
	if cl.took {
		c.drop(cl.key)
	}
	return nil
}

func (c *Coordinator) drop(key string) bool {
	lock := cell.Do(c.st, func(s *state) *hostfs.Lock { return s.dropLock(key) })
	lock.Release()
	return lock != nil
}

// Held is the number of claims held.
func (c *Coordinator) Held() int { return cell.Do(c.st, func(s *state) int { return s.heldKeys() }) }

// Owns reports a claim held by this process.
func (c *Coordinator) Owns(kind Kind, path string) bool {
	key := claimKey(kind, path)
	return cell.Do(c.st, func(s *state) bool { return s.ownedKey(key) })
}

// ReleaseAll is event release-all: every lock file the generation holds is
// closed, in reverse key order, and ownership is off. It takes both proofs: a
// Quiesced of this coordinator (no lease is held or can be taken) and a
// non-zero run.Joined (every goroutine of the generation returned). It is
// never refused otherwise, and a second call releases nothing.
func (c *Coordinator) ReleaseAll(q Quiesced, j run.Joined) ([]string, error) {
	if q.c != c || j.IsZero() {
		return nil, ErrNotQuiesced
	}
	type rel struct {
		keys  []string
		locks []*hostfs.Lock
	}
	r := cell.Do(c.st, func(s *state) rel {
		keys, locks := s.releaseEverything()
		return rel{keys, locks}
	})
	for _, l := range r.locks {
		l.Release()
	}
	return r.keys, nil
}

// Probe is what a path's lock file says now, without taking the lock.
type Probe struct {
	// Ours: this process holds the claim.
	Ours bool
	// Other is the recorded holder when the OS lock is held and the claim is
	// not ours; the zero value means nobody holds it.
	Other hostfs.LockInfo
}

// Probe reads the ownership facts of a path for admission and reachability.
// TODO(port): the design names "the repofs/access probe" without its shape;
// this is the minimum, ours or the recorded foreign holder.
func (c *Coordinator) Probe(kind Kind, path string) (Probe, error) {
	if c.Owns(kind, path) {
		return Probe{Ours: true}, nil
	}
	info, err := hostfs.InspectLock(filepath.Join(path, kind.lockName()))
	if err != nil {
		return Probe{}, err
	}
	return Probe{Other: info}, nil
}
