package trash

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine trash-record-on-disk (DESIGN 5.3): the cells of
// migration/design/machines/trash-record-on-disk.md, checked cell by cell by tabletest.Conform.
//
// It is the trash record on disk; repofs.Trash moves the files, the table is declared here (DESIGN 5.3).

// RecordState is a state of trash-record-on-disk; its text is the row label of the machine file.
type RecordState string

// RecordEvent is an event of trash-record-on-disk; its text is the column of the machine file.
type RecordEvent string

// States of trash-record-on-disk.
const (
	RecordAbsent  RecordState = "absent"
	RecordStaged  RecordState = "staged"
	RecordLinked  RecordState = "linked"
	RecordInTrash RecordState = "in_trash"
	RecordEmptied RecordState = "emptied"
)

// Events of trash-record-on-disk.
const (
	RecordOnF1Stage              RecordEvent = "F1 stage"
	RecordOnF2Link               RecordEvent = "F2 link"
	RecordOnF3UnlinkSource       RecordEvent = "F3 unlink_source"
	RecordOnF4StageFailedCleanup RecordEvent = "F4 stage_failed_cleanup"
	RecordOnF5aRollbackOk        RecordEvent = "F5a rollback_ok"
	RecordOnF5bRollbackBlocked   RecordEvent = "F5b rollback_blocked"
	RecordOnF6RestoreLink        RecordEvent = "F6 restore_link"
	RecordOnF7RestoreUnlink      RecordEvent = "F7 restore_unlink"
	RecordOnF8RemoveRecord       RecordEvent = "F8 remove_record"
	RecordOnF9UnlinkTrashed      RecordEvent = "F9 unlink_trashed"
	RecordOnF10RecoverMove       RecordEvent = "F10 recover_move"
	RecordOnF11RecoverDedupe     RecordEvent = "F11 recover_dedupe"
	RecordOnF12RebuildScan       RecordEvent = "F12 rebuild_scan"
	RecordOnF13ExternalChange    RecordEvent = "F13 external_change"
	RecordOnF14CrashOrRestart    RecordEvent = "F14 crash_or_restart"
)

var recordStates = []RecordState{RecordAbsent, RecordStaged, RecordLinked, RecordInTrash, RecordEmptied}
var recordEvents = []RecordEvent{RecordOnF1Stage, RecordOnF2Link, RecordOnF3UnlinkSource, RecordOnF4StageFailedCleanup, RecordOnF5aRollbackOk, RecordOnF5bRollbackBlocked, RecordOnF6RestoreLink, RecordOnF7RestoreUnlink, RecordOnF8RemoveRecord, RecordOnF9UnlinkTrashed, RecordOnF10RecoverMove, RecordOnF11RecoverDedupe, RecordOnF12RebuildScan, RecordOnF13ExternalChange, RecordOnF14CrashOrRestart}

// RecordTable is migration/design/machines/trash-record-on-disk.md.
var RecordTable = table.New("trash-record-on-disk", recordStates, recordEvents,
	// absent
	table.Go(RecordAbsent, RecordOnF1Stage, RecordStaged),
	table.Refuse[RecordState, RecordEvent](RecordAbsent, RecordOnF2Link, "destination directory missing: link and rename fail"),
	table.Refuse[RecordState, RecordEvent](RecordAbsent, RecordOnF3UnlinkSource, "no second name to unlink"),
	table.Go(RecordAbsent, RecordOnF4StageFailedCleanup, RecordAbsent),
	table.Go(RecordAbsent, RecordOnF5aRollbackOk, RecordAbsent),
	table.Refuse[RecordState, RecordEvent](RecordAbsent, RecordOnF5bRollbackBlocked, "not in trash"),
	table.Refuse[RecordState, RecordEvent](RecordAbsent, RecordOnF6RestoreLink, "trash file missing: ReasonTrashFileMissing"),
	table.Refuse[RecordState, RecordEvent](RecordAbsent, RecordOnF7RestoreUnlink, "no trash name"),
	// staged
	table.Go(RecordStaged, RecordOnF1Stage, RecordStaged),
	table.Go(RecordStaged, RecordOnF2Link, RecordLinked),
	table.Refuse[RecordState, RecordEvent](RecordStaged, RecordOnF3UnlinkSource, "not linked"),
	table.Go(RecordStaged, RecordOnF4StageFailedCleanup, RecordAbsent, RecordStaged),
	table.Go(RecordStaged, RecordOnF5aRollbackOk, RecordStaged),
	table.Refuse[RecordState, RecordEvent](RecordStaged, RecordOnF5bRollbackBlocked, "no file in trash"),
	table.Refuse[RecordState, RecordEvent](RecordStaged, RecordOnF6RestoreLink, "trash file missing"),
	table.Refuse[RecordState, RecordEvent](RecordStaged, RecordOnF7RestoreUnlink, "no trash name"),
	// linked
	table.Refuse[RecordState, RecordEvent](RecordLinked, RecordOnF1Stage, "a trash_id is minted once"),
	table.Refuse[RecordState, RecordEvent](RecordLinked, RecordOnF2Link, "destination exists: ErrRepositoryDestinationExists"),
	table.Go(RecordLinked, RecordOnF3UnlinkSource, RecordInTrash),
	table.Go(RecordLinked, RecordOnF4StageFailedCleanup, RecordAbsent, RecordLinked),
	table.Refuse[RecordState, RecordEvent](RecordLinked, RecordOnF5aRollbackOk, "not-applicable"),
	table.Refuse[RecordState, RecordEvent](RecordLinked, RecordOnF5bRollbackBlocked, "not-applicable"),
	table.Refuse[RecordState, RecordEvent](RecordLinked, RecordOnF6RestoreLink, "not-applicable"),
	table.Go(RecordLinked, RecordOnF7RestoreUnlink, RecordEmptied).OrRefuse("not a restore move"),
	// in_trash
	table.Refuse[RecordState, RecordEvent](RecordInTrash, RecordOnF1Stage, "a trash_id is minted once"),
	table.Refuse[RecordState, RecordEvent](RecordInTrash, RecordOnF2Link, "destination exists"),
	table.Refuse[RecordState, RecordEvent](RecordInTrash, RecordOnF3UnlinkSource, "no second name"),
	table.Refuse[RecordState, RecordEvent](RecordInTrash, RecordOnF4StageFailedCleanup, "the cleanup runs only for a move that failed"),
	table.Go(RecordInTrash, RecordOnF5aRollbackOk, RecordAbsent, RecordStaged, RecordInTrash),
	table.Go(RecordInTrash, RecordOnF5bRollbackBlocked, RecordInTrash),
	table.Go(RecordInTrash, RecordOnF6RestoreLink, RecordLinked),
	table.Refuse[RecordState, RecordEvent](RecordInTrash, RecordOnF7RestoreUnlink, "link first"),
	// emptied
	table.Refuse[RecordState, RecordEvent](RecordEmptied, RecordOnF1Stage, "a trash_id is minted once"),
	table.Go(RecordEmptied, RecordOnF2Link, RecordLinked).OrRefuse("no file"),
	table.Refuse[RecordState, RecordEvent](RecordEmptied, RecordOnF3UnlinkSource, "no file"),
	table.Refuse[RecordState, RecordEvent](RecordEmptied, RecordOnF4StageFailedCleanup, "no failed move"),
	table.Go(RecordEmptied, RecordOnF5aRollbackOk, RecordEmptied),
	table.Refuse[RecordState, RecordEvent](RecordEmptied, RecordOnF5bRollbackBlocked, "not in trash"),
	table.Refuse[RecordState, RecordEvent](RecordEmptied, RecordOnF6RestoreLink, "trash file missing"),
	table.Refuse[RecordState, RecordEvent](RecordEmptied, RecordOnF7RestoreUnlink, "no trash name"),
	// absent
	table.Go(RecordAbsent, RecordOnF8RemoveRecord, RecordAbsent),
	table.Go(RecordAbsent, RecordOnF9UnlinkTrashed, RecordAbsent),
	table.Go(RecordAbsent, RecordOnF10RecoverMove, RecordAbsent),
	table.Refuse[RecordState, RecordEvent](RecordAbsent, RecordOnF11RecoverDedupe, "destination missing"),
	table.Go(RecordAbsent, RecordOnF12RebuildScan, RecordAbsent),
	table.Recompute(RecordAbsent, RecordOnF13ExternalChange),
	table.Go(RecordAbsent, RecordOnF14CrashOrRestart, RecordAbsent),
	// staged
	table.Go(RecordStaged, RecordOnF8RemoveRecord, RecordAbsent, RecordStaged),
	table.Go(RecordStaged, RecordOnF9UnlinkTrashed, RecordAbsent, RecordStaged),
	table.Go(RecordStaged, RecordOnF10RecoverMove, RecordAbsent, RecordStaged),
	table.Refuse[RecordState, RecordEvent](RecordStaged, RecordOnF11RecoverDedupe, "no destination"),
	table.Go(RecordStaged, RecordOnF12RebuildScan, RecordStaged),
	table.Recompute(RecordStaged, RecordOnF13ExternalChange),
	table.Go(RecordStaged, RecordOnF14CrashOrRestart, RecordStaged),
	// linked
	table.Refuse[RecordState, RecordEvent](RecordLinked, RecordOnF8RemoveRecord, "callers invoke it only when the trash path holds no file"),
	table.Go(RecordLinked, RecordOnF9UnlinkTrashed, RecordAbsent, RecordEmptied, RecordLinked),
	table.Go(RecordLinked, RecordOnF10RecoverMove, RecordInTrash, RecordAbsent, RecordEmptied),
	table.Go(RecordLinked, RecordOnF11RecoverDedupe, RecordInTrash, RecordEmptied),
	table.Go(RecordLinked, RecordOnF12RebuildScan, RecordLinked),
	table.Recompute(RecordLinked, RecordOnF13ExternalChange),
	table.Go(RecordLinked, RecordOnF14CrashOrRestart, RecordLinked),
	// in_trash
	table.Refuse[RecordState, RecordEvent](RecordInTrash, RecordOnF8RemoveRecord, "callers invoke it only when the trash path holds no file; a non-emp..."),
	table.Go(RecordInTrash, RecordOnF9UnlinkTrashed, RecordAbsent, RecordEmptied, RecordInTrash),
	table.Go(RecordInTrash, RecordOnF10RecoverMove, RecordInTrash),
	table.Refuse[RecordState, RecordEvent](RecordInTrash, RecordOnF11RecoverDedupe, "not under both names"),
	table.Go(RecordInTrash, RecordOnF12RebuildScan, RecordInTrash),
	table.Recompute(RecordInTrash, RecordOnF13ExternalChange),
	table.Go(RecordInTrash, RecordOnF14CrashOrRestart, RecordInTrash),
	// emptied
	table.Go(RecordEmptied, RecordOnF8RemoveRecord, RecordAbsent, RecordEmptied),
	table.Go(RecordEmptied, RecordOnF9UnlinkTrashed, RecordAbsent, RecordEmptied),
	table.Go(RecordEmptied, RecordOnF10RecoverMove, RecordAbsent, RecordEmptied),
	table.Refuse[RecordState, RecordEvent](RecordEmptied, RecordOnF11RecoverDedupe, "no destination"),
	table.Go(RecordEmptied, RecordOnF12RebuildScan, RecordEmptied),
	table.Recompute(RecordEmptied, RecordOnF13ExternalChange),
	table.Go(RecordEmptied, RecordOnF14CrashOrRestart, RecordEmptied),
)
