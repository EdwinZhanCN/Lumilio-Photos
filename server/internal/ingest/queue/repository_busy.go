package queue

import (
	"errors"
	"time"

	"github.com/riverqueue/river"

	"server/internal/storage"
)

// RepositoryBusySnooze is how long a job waits before it runs again after a
// Repository refused it as busy. A Repository is busy while a reconnect,
// register-copy, or removal holds its maintenance barrier, which ends within
// that operation's own deadline.
const RepositoryBusySnooze = 5 * time.Second

// SnoozeWhenRepositoryBusy turns a busy refusal into a River snooze, which
// neither fails the job nor spends one of its attempts: opening a Repository
// handle never waits, so a job retries the open later instead. Any other
// error is returned unchanged.
func SnoozeWhenRepositoryBusy(err error) error {
	if err != nil && errors.Is(err, storage.ErrRepositoryBusy) {
		return river.JobSnooze(RepositoryBusySnooze)
	}
	return err
}
