package event

// DecideCommitRejected is event commit-rejected: the publish inside a commit
// was refused (paused, or prepared at an older revision) and the job's
// transaction writes nothing. The row stays as it is (catalog_handlers.go:
// 604-610); an Absent row refuses.
func DecideCommitRejected(prev *Pipeline) (PipelineState, error) {
	from := PipelineOf(prev)
	to, _, err := take(PipelineTable, from, PipeOnCommitRejected, from)
	return to, err
}

// DecideSchedulerPass is event scheduler-pass on one row: only a pending row
// is derived into a delivery (it writes nothing; scheduler.go:306-326); every
// other state refuses.
func DecideSchedulerPass(prev *Pipeline) (bool, error) {
	from := PipelineOf(prev)
	if _, _, err := take(PipelineTable, from, PipeOnSchedulerPass, from); err != nil {
		if Refused(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
