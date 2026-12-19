package upload

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine upload-chunk (DESIGN 5.3): the cells of
// migration/design/machines/upload-chunk.md, checked cell by cell by tabletest.Conform.
// Generated from the machine file once; the file is the authority.
//
// It is the memory of one chunk index of a session; its cell is ops.Sessions (DESIGN 5.4, 6.4).

// ChunkState is a state of upload-chunk; its text is the row label of the machine file.
type ChunkState string

// ChunkEvent is an event of upload-chunk; its text is the column of the machine file.
type ChunkEvent string

// States of upload-chunk.
const (
	ChunkAbsent             ChunkState = "absent"
	ChunkStagedRecorded     ChunkState = "staged-recorded"
	ChunkRegisteredForMerge ChunkState = "registered-for-merge"
	ChunkMerged             ChunkState = "merged"
	ChunkRemoved            ChunkState = "removed"
)

// Events of upload-chunk.
const (
	ChunkOnReceive          ChunkEvent = "receive"
	ChunkOnReceiveDuplicate ChunkEvent = "receive-duplicate"
	ChunkOnRegister         ChunkEvent = "register"
	ChunkOnMerge            ChunkEvent = "merge"
	ChunkOnMergeOkCleanup   ChunkEvent = "merge-ok-cleanup"
	ChunkOnMergeFailed      ChunkEvent = "merge-failed"
	ChunkOnMergeBusy        ChunkEvent = "merge-busy"
	ChunkOnSessionExpiry    ChunkEvent = "session-expiry"
	ChunkOnCrashRestart     ChunkEvent = "crash-restart"
)

var chunkStates = []ChunkState{ChunkAbsent, ChunkStagedRecorded, ChunkRegisteredForMerge, ChunkMerged, ChunkRemoved}
var chunkEvents = []ChunkEvent{ChunkOnReceive, ChunkOnReceiveDuplicate, ChunkOnRegister, ChunkOnMerge, ChunkOnMergeOkCleanup, ChunkOnMergeFailed, ChunkOnMergeBusy, ChunkOnSessionExpiry, ChunkOnCrashRestart}

// ChunkTable is migration/design/machines/upload-chunk.md.
var ChunkTable = table.New("upload-chunk", chunkStates, chunkEvents,
	// absent
	table.Go(ChunkAbsent, ChunkOnReceive, ChunkStagedRecorded).OrRefuse("staging failed"),
	table.Refuse[ChunkState, ChunkEvent](ChunkAbsent, ChunkOnReceiveDuplicate, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkAbsent, ChunkOnRegister, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkAbsent, ChunkOnMerge, "incomplete chunk sequence"),
	table.Refuse[ChunkState, ChunkEvent](ChunkAbsent, ChunkOnMergeOkCleanup, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkAbsent, ChunkOnMergeFailed, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkAbsent, ChunkOnMergeBusy, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkAbsent, ChunkOnSessionExpiry, "not-applicable"),
	table.Go(ChunkAbsent, ChunkOnCrashRestart, ChunkAbsent),
	// staged-recorded
	table.Go(ChunkStagedRecorded, ChunkOnReceive, ChunkStagedRecorded),
	table.Go(ChunkStagedRecorded, ChunkOnReceiveDuplicate, ChunkStagedRecorded),
	table.Go(ChunkStagedRecorded, ChunkOnRegister, ChunkRegisteredForMerge),
	table.Refuse[ChunkState, ChunkEvent](ChunkStagedRecorded, ChunkOnMerge, "incomplete chunk sequence until registered"),
	table.Refuse[ChunkState, ChunkEvent](ChunkStagedRecorded, ChunkOnMergeOkCleanup, "not-applicable"),
	table.Go(ChunkStagedRecorded, ChunkOnMergeFailed, ChunkRemoved),
	table.Go(ChunkStagedRecorded, ChunkOnMergeBusy, ChunkStagedRecorded),
	table.Go(ChunkStagedRecorded, ChunkOnSessionExpiry, ChunkRemoved),
	table.Go(ChunkStagedRecorded, ChunkOnCrashRestart, ChunkStagedRecorded, ChunkAbsent),
	// registered-for-merge
	table.Refuse[ChunkState, ChunkEvent](ChunkRegisteredForMerge, ChunkOnReceive, "not-applicable"),
	table.Go(ChunkRegisteredForMerge, ChunkOnReceiveDuplicate, ChunkRegisteredForMerge),
	table.Go(ChunkRegisteredForMerge, ChunkOnRegister, ChunkRegisteredForMerge),
	table.Go(ChunkRegisteredForMerge, ChunkOnMerge, ChunkMerged),
	table.Go(ChunkRegisteredForMerge, ChunkOnMergeOkCleanup, ChunkRemoved),
	table.Go(ChunkRegisteredForMerge, ChunkOnMergeFailed, ChunkRemoved),
	table.Go(ChunkRegisteredForMerge, ChunkOnMergeBusy, ChunkRegisteredForMerge),
	table.Go(ChunkRegisteredForMerge, ChunkOnSessionExpiry, ChunkRemoved),
	table.Go(ChunkRegisteredForMerge, ChunkOnCrashRestart, ChunkStagedRecorded, ChunkAbsent),
	// merged
	table.Refuse[ChunkState, ChunkEvent](ChunkMerged, ChunkOnReceive, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkMerged, ChunkOnReceiveDuplicate, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkMerged, ChunkOnRegister, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkMerged, ChunkOnMerge, "not-applicable"),
	table.Go(ChunkMerged, ChunkOnMergeOkCleanup, ChunkRemoved),
	table.Go(ChunkMerged, ChunkOnMergeFailed, ChunkRemoved),
	table.Go(ChunkMerged, ChunkOnMergeBusy, ChunkRegisteredForMerge),
	table.Go(ChunkMerged, ChunkOnSessionExpiry, ChunkRemoved),
	table.Go(ChunkMerged, ChunkOnCrashRestart, ChunkStagedRecorded, ChunkAbsent),
	// removed
	table.Refuse[ChunkState, ChunkEvent](ChunkRemoved, ChunkOnReceive, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkRemoved, ChunkOnReceiveDuplicate, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkRemoved, ChunkOnRegister, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkRemoved, ChunkOnMerge, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkRemoved, ChunkOnMergeOkCleanup, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkRemoved, ChunkOnMergeFailed, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkRemoved, ChunkOnMergeBusy, "not-applicable"),
	table.Refuse[ChunkState, ChunkEvent](ChunkRemoved, ChunkOnSessionExpiry, "not-applicable"),
	table.Go(ChunkRemoved, ChunkOnCrashRestart, ChunkRemoved),
)
