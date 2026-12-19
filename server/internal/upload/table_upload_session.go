package upload

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine upload-session (DESIGN 5.3): the cells of
// migration/design/machines/upload-session.md, checked cell by cell by tabletest.Conform.
// Generated from the machine file once; the file is the authority.
//
// It is the memory of one upload session; its cell is ops.Sessions (DESIGN 5.4, 6.4).

// SessionState is a state of upload-session; its text is the row label of the machine file.
type SessionState string

// SessionEvent is an event of upload-session; its text is the column of the machine file.
type SessionEvent string

// States of upload-session.
const (
	SessionNone      SessionState = "(no session)"
	SessionPending   SessionState = "pending"
	SessionUploading SessionState = "uploading"
	SessionMerging   SessionState = "merging"
	SessionEnded     SessionState = "(ended)"
)

// Events of upload-session.
const (
	SessionOnCreateOrResume    SessionEvent = "create-or-resume"
	SessionOnImplicitCreate    SessionEvent = "implicit-create"
	SessionOnChunkStaged       SessionEvent = "chunk-staged"
	SessionOnAllChunksMerge    SessionEvent = "all-chunks-merge"
	SessionOnMergeOk           SessionEvent = "merge-ok"
	SessionOnMergeBusy         SessionEvent = "merge-busy"
	SessionOnMergeFailed       SessionEvent = "merge-failed"
	SessionOnSingleComplete    SessionEvent = "single-complete"
	SessionOnExpire            SessionEvent = "expire"
	SessionOnCrashRestart      SessionEvent = "crash-restart"
	SessionOnStagingSweep      SessionEvent = "staging-sweep"
	SessionOnRepositoryOffline SessionEvent = "repository-offline"
	SessionOnMetadataMismatch  SessionEvent = "metadata-mismatch"
)

var sessionStates = []SessionState{SessionNone, SessionPending, SessionUploading, SessionMerging, SessionEnded}
var sessionEvents = []SessionEvent{SessionOnCreateOrResume, SessionOnImplicitCreate, SessionOnChunkStaged, SessionOnAllChunksMerge, SessionOnMergeOk, SessionOnMergeBusy, SessionOnMergeFailed, SessionOnSingleComplete, SessionOnExpire, SessionOnCrashRestart, SessionOnStagingSweep, SessionOnRepositoryOffline, SessionOnMetadataMismatch}

// metadataMismatchReason is the refusal of the batch metadata guard on a live
// session (amendment 521): the old error text, answered 400 for the whole request.
const metadataMismatchReason = "ErrInvalidUpload: \"upload session metadata mismatch\""

// SessionTable is migration/design/machines/upload-session.md.
var SessionTable = table.New("upload-session", sessionStates, sessionEvents,
	// (no session)
	table.Go(SessionNone, SessionOnCreateOrResume, SessionPending, SessionUploading).OrRefuse("repository/busy"),
	table.Go(SessionNone, SessionOnImplicitCreate, SessionPending, SessionUploading).OrRefuse("repository/busy"),
	table.Refuse[SessionState, SessionEvent](SessionNone, SessionOnChunkStaged, "chunk type: \"upload session must be created first\""),
	table.Refuse[SessionState, SessionEvent](SessionNone, SessionOnAllChunksMerge, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionNone, SessionOnMergeOk, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionNone, SessionOnMergeBusy, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionNone, SessionOnMergeFailed, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionNone, SessionOnSingleComplete, "not-applicable"),
	table.Go(SessionNone, SessionOnExpire, SessionNone),
	table.Go(SessionNone, SessionOnCrashRestart, SessionNone),
	table.Go(SessionNone, SessionOnStagingSweep, SessionNone, SessionEnded),
	table.Go(SessionNone, SessionOnRepositoryOffline, SessionNone),
	table.Refuse[SessionState, SessionEvent](SessionNone, SessionOnMetadataMismatch, "not-applicable"),
	// pending
	table.Go(SessionPending, SessionOnCreateOrResume, SessionPending),
	table.Refuse[SessionState, SessionEvent](SessionPending, SessionOnImplicitCreate, "not-applicable"),
	table.Go(SessionPending, SessionOnChunkStaged, SessionUploading),
	table.Go(SessionPending, SessionOnAllChunksMerge, SessionMerging),
	table.Refuse[SessionState, SessionEvent](SessionPending, SessionOnMergeOk, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionPending, SessionOnMergeBusy, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionPending, SessionOnMergeFailed, "not-applicable"),
	table.Go(SessionPending, SessionOnSingleComplete, SessionEnded),
	table.Go(SessionPending, SessionOnExpire, SessionEnded),
	table.Go(SessionPending, SessionOnCrashRestart, SessionNone),
	table.Go(SessionPending, SessionOnStagingSweep, SessionPending),
	table.Go(SessionPending, SessionOnRepositoryOffline, SessionPending),
	table.Refuse[SessionState, SessionEvent](SessionPending, SessionOnMetadataMismatch, metadataMismatchReason),
	// uploading
	table.Go(SessionUploading, SessionOnCreateOrResume, SessionUploading),
	table.Refuse[SessionState, SessionEvent](SessionUploading, SessionOnImplicitCreate, "not-applicable"),
	table.Go(SessionUploading, SessionOnChunkStaged, SessionUploading),
	table.Go(SessionUploading, SessionOnAllChunksMerge, SessionMerging),
	table.Refuse[SessionState, SessionEvent](SessionUploading, SessionOnMergeOk, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionUploading, SessionOnMergeBusy, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionUploading, SessionOnMergeFailed, "not-applicable"),
	table.Go(SessionUploading, SessionOnSingleComplete, SessionEnded),
	table.Go(SessionUploading, SessionOnExpire, SessionEnded),
	table.Go(SessionUploading, SessionOnCrashRestart, SessionNone),
	table.Go(SessionUploading, SessionOnStagingSweep, SessionUploading),
	table.Go(SessionUploading, SessionOnRepositoryOffline, SessionUploading),
	table.Refuse[SessionState, SessionEvent](SessionUploading, SessionOnMetadataMismatch, metadataMismatchReason),
	// merging
	table.Go(SessionMerging, SessionOnCreateOrResume, SessionMerging),
	table.Refuse[SessionState, SessionEvent](SessionMerging, SessionOnImplicitCreate, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionMerging, SessionOnChunkStaged, "UNKNOWN: a chunk for a merging session is staged then recorded; no status guard in the chunk path"),
	table.Refuse[SessionState, SessionEvent](SessionMerging, SessionOnAllChunksMerge, "not-applicable"),
	table.Go(SessionMerging, SessionOnMergeOk, SessionEnded),
	table.Go(SessionMerging, SessionOnMergeBusy, SessionUploading),
	table.Go(SessionMerging, SessionOnMergeFailed, SessionEnded),
	table.Refuse[SessionState, SessionEvent](SessionMerging, SessionOnSingleComplete, "not-applicable"),
	table.Go(SessionMerging, SessionOnExpire, SessionMerging),
	table.Go(SessionMerging, SessionOnCrashRestart, SessionNone),
	table.Go(SessionMerging, SessionOnStagingSweep, SessionMerging),
	table.Go(SessionMerging, SessionOnRepositoryOffline, SessionMerging),
	table.Refuse[SessionState, SessionEvent](SessionMerging, SessionOnMetadataMismatch, metadataMismatchReason),
	// (ended)
	table.Go(SessionEnded, SessionOnCreateOrResume, SessionPending).OrRefuse("repository/busy"),
	table.Go(SessionEnded, SessionOnImplicitCreate, SessionPending).OrRefuse("repository/busy"),
	table.Refuse[SessionState, SessionEvent](SessionEnded, SessionOnChunkStaged, "chunk type: must be created first"),
	table.Refuse[SessionState, SessionEvent](SessionEnded, SessionOnAllChunksMerge, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionEnded, SessionOnMergeOk, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionEnded, SessionOnMergeBusy, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionEnded, SessionOnMergeFailed, "not-applicable"),
	table.Refuse[SessionState, SessionEvent](SessionEnded, SessionOnSingleComplete, "not-applicable"),
	table.Go(SessionEnded, SessionOnExpire, SessionEnded),
	table.Go(SessionEnded, SessionOnCrashRestart, SessionEnded, SessionNone),
	table.Go(SessionEnded, SessionOnStagingSweep, SessionEnded),
	table.Go(SessionEnded, SessionOnRepositoryOffline, SessionEnded),
	table.Refuse[SessionState, SessionEvent](SessionEnded, SessionOnMetadataMismatch, "not-applicable"),
)
