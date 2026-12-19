package storage

import "fmt"

// The columns of repositories.activity and repositories.pause_reason that the
// composite states of repository-activity stand for.
const (
	ActivityColumnIdle       = "idle"
	ActivityColumnScanning   = "scanning"
	ActivityColumnImporting  = "importing"
	ActivityColumnProcessing = "processing"
	ActivityColumnPaused     = "paused"

	PauseNone        = ""
	PauseLowSpace    = "low_space"
	PauseMaintenance = "maintenance"
	PauseManual      = "manual"
)

// ActivityOf is the state of the two columns. An unknown pause reason under
// `paused` reads as manual, the way the old admission read it.
func ActivityOf(activity, pauseReason string) (ActivityState, error) {
	switch activity {
	case ActivityColumnIdle:
		return ActivityIdle, nil
	case ActivityColumnScanning:
		return ActivityScanning, nil
	case ActivityColumnImporting:
		return ActivityImporting, nil
	case ActivityColumnProcessing:
		return ActivityProcessing, nil
	case ActivityColumnPaused:
		switch pauseReason {
		case PauseLowSpace:
			return ActivityPausedLowSpace, nil
		case PauseMaintenance:
			return ActivityPausedMaintenance, nil
		default:
			return ActivityPausedManual, nil
		}
	}
	return "", fmt.Errorf("storage: unknown activity %q", activity)
}

// Columns are the two column values a state is written as.
func (s ActivityState) Columns() (activity, pauseReason string) {
	switch s {
	case ActivityIdle:
		return ActivityColumnIdle, PauseNone
	case ActivityScanning:
		return ActivityColumnScanning, PauseNone
	case ActivityImporting:
		return ActivityColumnImporting, PauseNone
	case ActivityProcessing:
		return ActivityColumnProcessing, PauseNone
	case ActivityPausedLowSpace:
		return ActivityColumnPaused, PauseLowSpace
	case ActivityPausedMaintenance:
		return ActivityColumnPaused, PauseMaintenance
	case ActivityPausedManual:
		return ActivityColumnPaused, PauseManual
	}
	return ActivityColumnIdle, PauseNone
}

// Held reports an activity a holder owns (a lease that its holder releases).
func (s ActivityState) Held() bool {
	return s == ActivityScanning || s == ActivityImporting || s == ActivityProcessing
}

// Paused reports any of the three pauses.
func (s ActivityState) Paused() bool {
	return s == ActivityPausedLowSpace || s == ActivityPausedMaintenance || s == ActivityPausedManual
}
