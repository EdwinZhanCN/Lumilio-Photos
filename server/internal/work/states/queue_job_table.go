// Code generated from migration/design/machines/queue-job.md; do not edit by hand. The machine file is the design: a change
// to a cell is an amendment, then this file is written again.

package states

import "lumilio.dev/server/internal/kernel/table"

// JobState is a state of queue-job; its text is the row label of the machine file.
type JobState string

// JobEvent is an event of queue-job; its text is the column of the machine file.
type JobEvent string

const (
	JobNone      JobState = "(none)"
	JobAvailable JobState = "available"
	JobScheduled JobState = "scheduled"
	JobRunning   JobState = "running"
	JobRetryable JobState = "retryable"
	JobCompleted JobState = "completed"
	JobDiscarded JobState = "discarded"
	JobCancelled JobState = "cancelled"
	JobPending   JobState = "pending"
)

const (
	JobE1DeriveInsert          JobEvent = "E1 derive_insert"
	JobE3WorkOk                JobEvent = "E3 work_ok"
	JobE4WorkErrorAttemptsLeft JobEvent = "E4 work_error_attempts_left"
	JobE5WorkErrorLastAttempt  JobEvent = "E5 work_error_last_attempt"
	JobE6Snooze                JobEvent = "E6 snooze"
	JobE7Cancel                JobEvent = "E7 cancel"
	JobE2Fetch                 JobEvent = "E2 fetch"
	JobE8Timeout               JobEvent = "E8 timeout"
	JobE9StartupRequeue        JobEvent = "E9 startup_requeue"
	JobE10QueueDbReplaced      JobEvent = "E10 queue_db_replaced"
	JobE11StuckRescue          JobEvent = "E11 stuck_rescue"
	JobE12StaleDelivery        JobEvent = "E12 stale_delivery"
)

var allJobStates = []JobState{JobNone, JobAvailable, JobScheduled, JobRunning, JobRetryable, JobCompleted, JobDiscarded, JobCancelled, JobPending}

var allJobEvents = []JobEvent{JobE1DeriveInsert, JobE3WorkOk, JobE4WorkErrorAttemptsLeft, JobE5WorkErrorLastAttempt, JobE6Snooze, JobE7Cancel, JobE2Fetch, JobE8Timeout, JobE9StartupRequeue, JobE10QueueDbReplaced, JobE11StuckRescue, JobE12StaleDelivery}

// JobTable is the machine file migration/design/machines/queue-job.md.
var JobTable = table.New("queue-job", allJobStates, allJobEvents,
	table.Go(JobNone, JobE1DeriveInsert, JobAvailable),
	table.Refuse[JobState, JobEvent](JobNone, JobE3WorkOk, "no job"),
	table.Refuse[JobState, JobEvent](JobNone, JobE4WorkErrorAttemptsLeft, "no job"),
	table.Refuse[JobState, JobEvent](JobNone, JobE5WorkErrorLastAttempt, "no job"),
	table.Refuse[JobState, JobEvent](JobNone, JobE6Snooze, "no job"),
	table.Refuse[JobState, JobEvent](JobNone, JobE7Cancel, "no job"),
	table.Refuse[JobState, JobEvent](JobNone, JobE2Fetch, "no job"),
	table.Refuse[JobState, JobEvent](JobNone, JobE8Timeout, "no job"),
	table.Go(JobNone, JobE9StartupRequeue, JobNone),
	table.Go(JobNone, JobE10QueueDbReplaced, JobNone),
	table.Refuse[JobState, JobEvent](JobNone, JobE11StuckRescue, "retired"),
	table.Refuse[JobState, JobEvent](JobNone, JobE12StaleDelivery, "no job"),
	table.Refuse[JobState, JobEvent](JobAvailable, JobE1DeriveInsert, "unique duplicate: skipped, `UniqueSkippedAsDuplicate`"),
	table.Refuse[JobState, JobEvent](JobAvailable, JobE3WorkOk, "not running"),
	table.Refuse[JobState, JobEvent](JobAvailable, JobE4WorkErrorAttemptsLeft, "not running"),
	table.Refuse[JobState, JobEvent](JobAvailable, JobE5WorkErrorLastAttempt, "not running"),
	table.Refuse[JobState, JobEvent](JobAvailable, JobE6Snooze, "not running"),
	table.Go(JobAvailable, JobE7Cancel, JobCancelled),
	table.Go(JobAvailable, JobE2Fetch, JobRunning).OrRefuse("not yet due"),
	table.Refuse[JobState, JobEvent](JobAvailable, JobE8Timeout, "not running"),
	table.Go(JobAvailable, JobE9StartupRequeue, JobNone),
	table.Go(JobAvailable, JobE10QueueDbReplaced, JobNone),
	table.Refuse[JobState, JobEvent](JobAvailable, JobE11StuckRescue, "retired"),
	table.Refuse[JobState, JobEvent](JobAvailable, JobE12StaleDelivery, "not running"),
	table.Refuse[JobState, JobEvent](JobScheduled, JobE1DeriveInsert, "unique duplicate"),
	table.Refuse[JobState, JobEvent](JobScheduled, JobE3WorkOk, "not running"),
	table.Refuse[JobState, JobEvent](JobScheduled, JobE4WorkErrorAttemptsLeft, "not running"),
	table.Refuse[JobState, JobEvent](JobScheduled, JobE5WorkErrorLastAttempt, "not running"),
	table.Refuse[JobState, JobEvent](JobScheduled, JobE6Snooze, "not running"),
	table.Go(JobScheduled, JobE7Cancel, JobCancelled),
	table.Go(JobScheduled, JobE2Fetch, JobRunning).OrRefuse("not yet due"),
	table.Refuse[JobState, JobEvent](JobScheduled, JobE8Timeout, "not running"),
	table.Go(JobScheduled, JobE9StartupRequeue, JobNone),
	table.Go(JobScheduled, JobE10QueueDbReplaced, JobNone),
	table.Refuse[JobState, JobEvent](JobScheduled, JobE11StuckRescue, "retired"),
	table.Refuse[JobState, JobEvent](JobScheduled, JobE12StaleDelivery, "not running"),
	table.Refuse[JobState, JobEvent](JobRunning, JobE1DeriveInsert, "unique duplicate: only a pass after the job finishes delivers again"),
	table.Go(JobRunning, JobE3WorkOk, JobCompleted),
	table.Go(JobRunning, JobE4WorkErrorAttemptsLeft, JobRetryable, JobAvailable),
	table.Go(JobRunning, JobE5WorkErrorLastAttempt, JobDiscarded),
	table.Go(JobRunning, JobE6Snooze, JobAvailable, JobScheduled),
	table.Go(JobRunning, JobE7Cancel, JobCancelled),
	table.Refuse[JobState, JobEvent](JobRunning, JobE2Fetch, "already running"),
	table.Go(JobRunning, JobE8Timeout, JobAvailable, JobRetryable, JobDiscarded),
	table.Go(JobRunning, JobE9StartupRequeue, JobNone),
	table.Go(JobRunning, JobE10QueueDbReplaced, JobNone),
	table.Refuse[JobState, JobEvent](JobRunning, JobE11StuckRescue, "retired"),
	table.Go(JobRunning, JobE12StaleDelivery, JobCompleted),
	table.Refuse[JobState, JobEvent](JobRetryable, JobE1DeriveInsert, "unique duplicate"),
	table.Refuse[JobState, JobEvent](JobRetryable, JobE3WorkOk, "not running"),
	table.Refuse[JobState, JobEvent](JobRetryable, JobE4WorkErrorAttemptsLeft, "not running"),
	table.Refuse[JobState, JobEvent](JobRetryable, JobE5WorkErrorLastAttempt, "not running"),
	table.Refuse[JobState, JobEvent](JobRetryable, JobE6Snooze, "not running"),
	table.Go(JobRetryable, JobE7Cancel, JobCancelled),
	table.Go(JobRetryable, JobE2Fetch, JobRunning).OrRefuse("not yet due"),
	table.Refuse[JobState, JobEvent](JobRetryable, JobE8Timeout, "not running"),
	table.Go(JobRetryable, JobE9StartupRequeue, JobNone),
	table.Go(JobRetryable, JobE10QueueDbReplaced, JobNone),
	table.Refuse[JobState, JobEvent](JobRetryable, JobE11StuckRescue, "retired"),
	table.Refuse[JobState, JobEvent](JobRetryable, JobE12StaleDelivery, "not running"),
	table.Go(JobCompleted, JobE1DeriveInsert, JobAvailable).OrRefuse("finished since the pass's mark"),
	table.Refuse[JobState, JobEvent](JobCompleted, JobE3WorkOk, "terminal"),
	table.Refuse[JobState, JobEvent](JobCompleted, JobE4WorkErrorAttemptsLeft, "terminal"),
	table.Refuse[JobState, JobEvent](JobCompleted, JobE5WorkErrorLastAttempt, "terminal"),
	table.Refuse[JobState, JobEvent](JobCompleted, JobE6Snooze, "terminal"),
	table.Refuse[JobState, JobEvent](JobCompleted, JobE7Cancel, "terminal"),
	table.Refuse[JobState, JobEvent](JobCompleted, JobE2Fetch, "terminal"),
	table.Refuse[JobState, JobEvent](JobCompleted, JobE8Timeout, "terminal"),
	table.Go(JobCompleted, JobE9StartupRequeue, JobNone),
	table.Go(JobCompleted, JobE10QueueDbReplaced, JobNone),
	table.Refuse[JobState, JobEvent](JobCompleted, JobE11StuckRescue, "retired"),
	table.Refuse[JobState, JobEvent](JobCompleted, JobE12StaleDelivery, "terminal"),
	table.Go(JobDiscarded, JobE1DeriveInsert, JobAvailable).OrRefuse("finished since the pass's mark"),
	table.Refuse[JobState, JobEvent](JobDiscarded, JobE3WorkOk, "terminal"),
	table.Refuse[JobState, JobEvent](JobDiscarded, JobE4WorkErrorAttemptsLeft, "terminal"),
	table.Refuse[JobState, JobEvent](JobDiscarded, JobE5WorkErrorLastAttempt, "terminal"),
	table.Refuse[JobState, JobEvent](JobDiscarded, JobE6Snooze, "terminal"),
	table.Refuse[JobState, JobEvent](JobDiscarded, JobE7Cancel, "terminal"),
	table.Refuse[JobState, JobEvent](JobDiscarded, JobE2Fetch, "terminal"),
	table.Refuse[JobState, JobEvent](JobDiscarded, JobE8Timeout, "terminal"),
	table.Go(JobDiscarded, JobE9StartupRequeue, JobNone),
	table.Go(JobDiscarded, JobE10QueueDbReplaced, JobNone),
	table.Refuse[JobState, JobEvent](JobDiscarded, JobE11StuckRescue, "retired"),
	table.Refuse[JobState, JobEvent](JobDiscarded, JobE12StaleDelivery, "terminal"),
	table.Go(JobCancelled, JobE1DeriveInsert, JobAvailable).OrRefuse("finished since the pass's mark"),
	table.Refuse[JobState, JobEvent](JobCancelled, JobE3WorkOk, "terminal"),
	table.Refuse[JobState, JobEvent](JobCancelled, JobE4WorkErrorAttemptsLeft, "terminal"),
	table.Refuse[JobState, JobEvent](JobCancelled, JobE5WorkErrorLastAttempt, "terminal"),
	table.Refuse[JobState, JobEvent](JobCancelled, JobE6Snooze, "terminal"),
	table.Refuse[JobState, JobEvent](JobCancelled, JobE7Cancel, "terminal"),
	table.Refuse[JobState, JobEvent](JobCancelled, JobE2Fetch, "terminal"),
	table.Refuse[JobState, JobEvent](JobCancelled, JobE8Timeout, "terminal"),
	table.Go(JobCancelled, JobE9StartupRequeue, JobNone),
	table.Go(JobCancelled, JobE10QueueDbReplaced, JobNone),
	table.Refuse[JobState, JobEvent](JobCancelled, JobE11StuckRescue, "retired"),
	table.Refuse[JobState, JobEvent](JobCancelled, JobE12StaleDelivery, "terminal"),
	table.Refuse[JobState, JobEvent](JobPending, JobE1DeriveInsert, "unique duplicate"),
	table.Refuse[JobState, JobEvent](JobPending, JobE3WorkOk, "not running"),
	table.Refuse[JobState, JobEvent](JobPending, JobE4WorkErrorAttemptsLeft, "not running"),
	table.Refuse[JobState, JobEvent](JobPending, JobE5WorkErrorLastAttempt, "not running"),
	table.Refuse[JobState, JobEvent](JobPending, JobE6Snooze, "not running"),
	table.Go(JobPending, JobE7Cancel, JobPending),
	table.Go(JobPending, JobE2Fetch, JobPending),
	table.Go(JobPending, JobE8Timeout, JobPending),
	table.Go(JobPending, JobE9StartupRequeue, JobNone),
	table.Go(JobPending, JobE10QueueDbReplaced, JobNone),
	table.Refuse[JobState, JobEvent](JobPending, JobE11StuckRescue, "retired"),
	table.Go(JobPending, JobE12StaleDelivery, JobPending),
)
