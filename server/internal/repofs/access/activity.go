package access

import (
	"errors"

	"lumilio.dev/server/internal/kernel/cell"
)

// ErrHolder is a WithActivity refused before its function ran: the holder is
// empty or already registered.
var ErrHolder = errors.New("access: the activity holder is empty or already registered")

// WithActivity registers holder, runs fn, and unregisters holder when fn
// returns, by error or by panic. An empty holder or one already registered is
// refused (ErrHolder) before fn runs. fn takes the repository activity with
// holder as its token and releases it by that token before it returns, so the
// token is live for as long as a row can carry it (DESIGN 6.6, amendment 445).
func (c *Coordinator) WithActivity(holder string, fn func() error) error {
	registered := cell.Do(c.st, func(s *state) bool {
		if holder == "" {
			return false
		}
		if _, dup := s.holders[holder]; dup {
			return false
		}
		s.holders[holder] = struct{}{}
		return true
	})
	if !registered {
		return ErrHolder
	}
	defer cell.Do(c.st, func(s *state) struct{} {
		delete(s.holders, holder)
		return struct{}{}
	})
	return fn()
}

// ActivityLive reports whether holder is registered now: the stale-clear's
// test of a held repository activity.
func (c *Coordinator) ActivityLive(holder string) bool {
	return cell.Do(c.st, func(s *state) bool {
		_, ok := s.holders[holder]
		return ok
	})
}

// ActivityRunning is whether any activity is registered now.
func (c *Coordinator) ActivityRunning() bool {
	return cell.Do(c.st, func(s *state) bool { return len(s.holders) > 0 })
}
