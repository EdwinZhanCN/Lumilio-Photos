package event

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine event-rebuild-pause (DESIGN 5.3): the cells of
// migration/design/machines/event-rebuild-pause.md, checked cell by cell by tabletest.Conform.

// PauseState is a state of event-rebuild-pause; its text is the row label of the machine file.
type PauseState string

// PauseEvent is an event of event-rebuild-pause; its text is the column of the machine file.
type PauseEvent string

// States of event-rebuild-pause.
const (
	PauseUninitialized PauseState = "Uninitialized"
	PauseEnabled       PauseState = "Enabled"
	PausePaused        PauseState = "Paused"
)

// Events of event-rebuild-pause.
const (
	PauseOnPause          PauseEvent = "pause"
	PauseOnUnpause        PauseEvent = "unpause"
	PauseOnInitByRequest  PauseEvent = "init-by-request"
	PauseOnInitByPublish  PauseEvent = "init-by-publish"
	PauseOnPublishAttempt PauseEvent = "publish-attempt"
	PauseOnRestart        PauseEvent = "restart"
	PauseOnFactChanged    PauseEvent = "fact-changed"
)

var pauseTableStates = []PauseState{PauseUninitialized, PauseEnabled, PausePaused}
var pauseTableEvents = []PauseEvent{PauseOnPause, PauseOnUnpause, PauseOnInitByRequest, PauseOnInitByPublish, PauseOnPublishAttempt, PauseOnRestart, PauseOnFactChanged}

// PauseTable is migration/design/machines/event-rebuild-pause.md.
var PauseTable = table.New("event-rebuild-pause", pauseTableStates, pauseTableEvents,
	// Uninitialized
	table.Go(PauseUninitialized, PauseOnPause, PausePaused),
	table.Go(PauseUninitialized, PauseOnUnpause, PauseEnabled),
	table.Go(PauseUninitialized, PauseOnInitByRequest, PauseEnabled),
	table.Go(PauseUninitialized, PauseOnInitByPublish, PauseEnabled),
	table.Go(PauseUninitialized, PauseOnPublishAttempt, PauseEnabled),
	table.Go(PauseUninitialized, PauseOnRestart, PauseEnabled),
	// Enabled
	table.Go(PauseEnabled, PauseOnPause, PausePaused),
	table.Go(PauseEnabled, PauseOnUnpause, PauseEnabled),
	table.Go(PauseEnabled, PauseOnInitByRequest, PauseEnabled),
	table.Go(PauseEnabled, PauseOnInitByPublish, PauseEnabled),
	table.Go(PauseEnabled, PauseOnPublishAttempt, PauseEnabled),
	table.Go(PauseEnabled, PauseOnRestart, PauseEnabled),
	// Paused
	table.Go(PausePaused, PauseOnPause, PausePaused),
	table.Go(PausePaused, PauseOnUnpause, PauseEnabled),
	table.Go(PausePaused, PauseOnInitByRequest, PausePaused),
	table.Go(PausePaused, PauseOnInitByPublish, PausePaused),
	table.Refuse[PauseState, PauseEvent](PausePaused, PauseOnPublishAttempt, "ErrPaused"),
	table.Go(PausePaused, PauseOnRestart, PausePaused),
	// Uninitialized
	table.Go(PauseUninitialized, PauseOnFactChanged, PauseEnabled),
	// Enabled
	table.Go(PauseEnabled, PauseOnFactChanged, PauseEnabled),
	// Paused
	table.Go(PausePaused, PauseOnFactChanged, PausePaused),
)
