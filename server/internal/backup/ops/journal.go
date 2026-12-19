package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/backup/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/statefs"
)

// The files of a restore beside the catalog (legacy: restore.go:66-68,
// restore_operation.go:56-58, :753-759). Restorer.Apply is given the
// catalog's path only, so the marker and the record live beside it, as the
// old server's did.
const (
	markerSuffix   = ".pending-restore.json"
	recordSuffix   = ".restore-operation.json"
	stagedSuffix   = ".restore-staged"
	previousSuffix = ".restore-previous"
	failedSuffix   = ".failed-restore"
)

// The stable failure codes and messages the marker records (legacy:
// restore.go:436-447); the record never carries them (amendment 137, U11).
const (
	codeRuntimeFailed    = "restore_runtime_failed"
	messageRuntimeFailed = "The restored database did not pass runtime verification. The previous database was restored."
)

// Metadata is what a snapshot's manifest says of the server that wrote it
// (legacy: backup.SnapshotMetadata; its JSON keys are the field names).
type Metadata struct {
	AppVersion          string
	ConfigSchemaVersion int
}

// Compatibility is what a snapshot must agree with to be restored here
// (legacy: backup.Compatibility). The catalog schema check is catalog.Inspect's
// own (user_version 1), so only the library and the configuration schema are
// kept.
type Compatibility struct {
	LibraryID           string
	ConfigSchemaVersion int
}

// marker is the pending-restore journal (legacy: PendingRestore). State is the
// restore-journal state.
type marker struct {
	State          string        `json:"state"`
	OperationID    string        `json:"operation_id,omitempty"`
	BackupName     string        `json:"backup_name,omitempty"`
	FailureCode    string        `json:"failure_code,omitempty"`
	FailureMessage string        `json:"failure_message,omitempty"`
	ActivePath     string        `json:"active_path"`
	SnapshotPath   string        `json:"snapshot_path"`
	StagedPath     string        `json:"staged_path"`
	PreviousPath   string        `json:"previous_path"`
	FailedPath     string        `json:"failed_path"`
	RestorePoint   string        `json:"restore_point,omitempty"`
	StagedAt       time.Time     `json:"staged_at"`
	Metadata       Metadata      `json:"metadata"`
	Compatibility  Compatibility `json:"compatibility"`
}

// record is the restore operation record (legacy: RestoreOperation's JSON).
type record struct {
	ID           string     `json:"id"`
	BackupName   string     `json:"backup_name"`
	Status       string     `json:"status"`
	RestorePoint string     `json:"restore_point,omitempty"`
	RequestedAt  time.Time  `json:"requested_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	CompletedAt  *time.Time `json:"completed_at,omitempty"`
}

func recordOf(o backup.Operation) record {
	return record{ID: o.ID, BackupName: o.BackupName, Status: string(o.Status), RestorePoint: o.RestorePoint,
		RequestedAt: o.RequestedAt, UpdatedAt: o.UpdatedAt, CompletedAt: o.CompletedAt}
}

func (r record) operation() (backup.Operation, error) {
	s, err := backup.OperationOf(r.Status)
	if err != nil {
		return backup.Operation{}, err
	}
	return backup.Operation{ID: r.ID, BackupName: r.BackupName, Status: s, RestorePoint: r.RestorePoint,
		RequestedAt: r.RequestedAt, UpdatedAt: r.UpdatedAt, CompletedAt: r.CompletedAt}, nil
}

// Journal is the only writer of restore-journal and restore-operation: the
// marker and the record beside one catalog file. A Journal is used by one
// goroutine at a time: the Restore command under the fence of Service, or the
// restore side of app.Run between generations (DESIGN 6.1, 8.1).
type Journal struct {
	active string
	clk    clock.Clock
	log    *slog.Logger
}

// NewJournal is the journal of the catalog at databasePath.
func NewJournal(databasePath string, clk clock.Clock, log *slog.Logger) (*Journal, error) {
	abs, err := filepath.Abs(databasePath)
	if err != nil {
		return nil, fmt.Errorf("resolve active SQLite path: %w", err)
	}
	if log == nil {
		log = slog.Default()
	}
	return &Journal{active: filepath.Clean(abs), clk: clk, log: log}, nil
}

func (j *Journal) markerPath() string { return j.active + markerSuffix }
func (j *Journal) recordPath() string { return j.active + recordSuffix }
func (j *Journal) now() time.Time     { return j.clk.Now().UTC() }

// ---- files ----

func exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("inspect restore artifact %s: %w", path, err)
}

// copyExclusive copies a snapshot to a new file (legacy: restore.go:836-861).
func copyExclusive(from, to string) error {
	if err := statefs.CopyNew(from, to); err != nil {
		return fmt.Errorf("stage restore file: %w", err)
	}
	return nil
}

type layout struct{ active, staged, previous, failed bool }

func (j *Journal) layoutOf(m marker) (layout, error) {
	var l layout
	var err error
	for _, p := range []struct {
		path string
		into *bool
	}{{m.ActivePath, &l.active}, {m.StagedPath, &l.staged}, {m.PreviousPath, &l.previous}, {m.FailedPath, &l.failed}} {
		if *p.into, err = exists(p.path); err != nil {
			return layout{}, err
		}
	}
	return l, nil
}

// ---- catalog files ----

// identity checks a catalog file no generation has open, through
// catalog.Inspect (legacy: requireCatalogIdentity, restore.go:682-699).
func identity(dl wait.Deadline, path, library string) error {
	_, got, err := catalog.Inspect(dl, path, store.Library())
	if err != nil {
		return err
	}
	if library != "" && got != library {
		return fmt.Errorf("catalog library identity %q does not match %q", got, library)
	}
	return nil
}

// manifestOf describes a standalone copy at tmp (legacy: backup.go:149-170);
// statefs.WritePair adds the format, the time and the checksum.
func manifestOf(dl wait.Deadline, tmp string, meta Metadata) (statefs.Manifest, error) {
	info, library, err := catalog.Inspect(dl, tmp, store.Library())
	if err != nil {
		return statefs.Manifest{}, fmt.Errorf("validate SQLite snapshot: %w", err)
	}
	return statefs.Manifest{
		AppVersion: meta.AppVersion, ConfigSchemaVersion: meta.ConfigSchemaVersion,
		SchemaVersion: int64(info.SchemaVersion), SQLiteVersion: info.SQLiteVersion,
		DatabaseSize: info.SizeBytes, QuickCheck: "ok", LibraryID: library,
	}, nil
}

// manifestPath is the manifest beside a snapshot path.
func manifestPath(snapshotPath string) string {
	return filepath.Join(filepath.Dir(snapshotPath), statefs.ManifestName(filepath.Base(snapshotPath)))
}

// ValidateSnapshot checks a snapshot and its manifest before it is staged or
// installed (legacy: backup.go:323-388).
func ValidateSnapshot(dl wait.Deadline, snapshotPath string, compat Compatibility) (statefs.Manifest, error) {
	m, err := statefs.ReadManifest(manifestPath(snapshotPath))
	if err != nil {
		return statefs.Manifest{}, err
	}
	if m.FormatVersion != statefs.ManifestFormatVersion {
		if m.FormatVersion > statefs.ManifestFormatVersion {
			return statefs.Manifest{}, fmt.Errorf("snapshot manifest format %d is newer than this build supports (%d): it was written by a newer Lumilio Photos", m.FormatVersion, statefs.ManifestFormatVersion)
		}
		return statefs.Manifest{}, fmt.Errorf("snapshot manifest format %d is unsupported", m.FormatVersion)
	}
	st, err := os.Stat(snapshotPath)
	if err != nil {
		return statefs.Manifest{}, fmt.Errorf("stat SQLite snapshot: %w", err)
	}
	if st.Size() != m.DatabaseSize {
		return statefs.Manifest{}, fmt.Errorf("SQLite snapshot size = %d, manifest = %d", st.Size(), m.DatabaseSize)
	}
	sum, err := statefs.FileSHA256(snapshotPath)
	if err != nil {
		return statefs.Manifest{}, err
	}
	if sum != m.SHA256 {
		return statefs.Manifest{}, errors.New("SQLite snapshot checksum mismatch")
	}
	info, library, err := catalog.Inspect(dl, snapshotPath, store.Library())
	if err != nil {
		return statefs.Manifest{}, fmt.Errorf("inspect SQLite snapshot: %w", err)
	}
	// This server has no River and no vec1 (U6): its own snapshots name
	// neither, and one that does is not this server's (A4).
	if library != m.LibraryID || int64(info.SchemaVersion) != m.SchemaVersion || m.RiverMigration != 0 ||
		m.Vec1Version != "" || info.SizeBytes != m.DatabaseSize {
		return statefs.Manifest{}, errors.New("SQLite snapshot does not match its manifest")
	}
	if compat.LibraryID != "" && library != compat.LibraryID {
		return statefs.Manifest{}, fmt.Errorf("snapshot belongs to library %s, active library is %s", library, compat.LibraryID)
	}
	if compat.ConfigSchemaVersion != 0 && m.ConfigSchemaVersion > compat.ConfigSchemaVersion {
		return statefs.Manifest{}, fmt.Errorf("snapshot config schema %d is newer than runtime schema %d", m.ConfigSchemaVersion, compat.ConfigSchemaVersion)
	}
	return m, nil
}

// ---- the marker ----

func (j *Journal) readMarker() (marker, backup.JournalState, error) {
	data, err := os.ReadFile(j.markerPath())
	if errors.Is(err, os.ErrNotExist) {
		return marker{}, backup.JournalNone, nil
	}
	if err != nil {
		return marker{}, backup.JournalNone, err
	}
	var m marker
	if err := json.Unmarshal(data, &m); err != nil {
		return marker{}, backup.JournalNone, fmt.Errorf("decode pending restore marker: %w", err)
	}
	st, err := backup.JournalOf(true, m.State)
	if err != nil {
		return marker{}, backup.JournalNone, err
	}
	// legacy: normalizeRestorePaths, restore.go:761-771
	if m.StagedPath == "" {
		m.StagedPath = m.ActivePath + stagedSuffix
	}
	if m.PreviousPath == "" {
		m.PreviousPath = m.ActivePath + previousSuffix
	}
	if m.FailedPath == "" {
		m.FailedPath = m.ActivePath + failedSuffix
	}
	return m, st, nil
}

// writeMarker writes the marker in place; exclusive refuses an existing one
// (legacy: writePendingRestore, restore.go:785-825).
func (j *Journal) writeMarker(m marker, exclusive bool) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("encode pending restore marker: %w", err)
	}
	data = append(data, '\n')
	if exclusive {
		found, err := exists(j.markerPath())
		if err != nil {
			return err
		}
		if found {
			return backup.ErrRestoreInProgress
		}
	}
	if err := statefs.WriteFileAtomic(j.markerPath(), data); err != nil {
		return fmt.Errorf("write pending restore marker: %w", err)
	}
	return nil
}

// removeMarker removes the marker and syncs its directory.
func (j *Journal) removeMarker() error {
	if err := statefs.RemoveIfPresent(j.markerPath()); err != nil {
		return fmt.Errorf("remove pending restore marker: %w", err)
	}
	return statefs.SyncDir(filepath.Dir(j.active))
}

// ---- the record ----

// readRecord reads the latest record; found is false when there is none
// (legacy: ReadLatestRestoreOperation, restore_operation.go:71-91).
func (j *Journal) readRecord() (record, bool, error) {
	data, err := os.ReadFile(j.recordPath())
	if errors.Is(err, os.ErrNotExist) {
		return record{}, false, nil
	}
	if err != nil {
		return record{}, false, err
	}
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		return record{}, false, fmt.Errorf("decode restore operation: %w", err)
	}
	if r.ID == "" {
		return record{}, false, errors.New("restore operation is missing its identity")
	}
	return r, true, nil
}

// operationOf is the record of operation op: (none) when the latest record
// is absent or of another operation (legacy: ReadRestoreOperation's
// os.ErrNotExist, restore_operation.go:93-105).
func (j *Journal) operationOf(op string) (backup.Operation, error) {
	r, found, err := j.readRecord()
	if err != nil {
		return backup.Operation{}, err
	}
	if !found || op == "" || r.ID != op {
		return backup.Operation{Status: backup.OperationNone}, nil
	}
	return r.operation()
}

func (j *Journal) writeRecord(o backup.Operation) error {
	data, err := json.MarshalIndent(recordOf(o), "", "  ")
	if err != nil {
		return fmt.Errorf("encode restore operation: %w", err)
	}
	data = append(data, '\n')
	if err := statefs.WriteFileAtomic(j.recordPath(), data); err != nil {
		return fmt.Errorf("write restore operation: %w", err)
	}
	return nil
}

// operate is event ev of the record of operation op, which writes status
// want when its cell says so: the one write path of restore-operation
// (legacy: updateRestoreOperation and FailRestoreOperationIfCurrent). made is
// the record a write makes when op has none (the marker's, RO:162-167); with
// no made, an empty op or no record is the (none) row's `-> (none)`, which
// writes nothing (RO:159-161, :222-225). restorePoint is the restore point
// the written record names.
func (j *Journal) operate(op string, ev backup.OperationEvent, want backup.OperationState, made *backup.Operation, restorePoint func(backup.Operation) string) (backup.Operation, error) {
	o, err := j.operationOf(op)
	if err != nil {
		return backup.Operation{}, err
	}
	if op == "" || (o.Status == backup.OperationNone && made == nil) {
		want = backup.OperationNone
	}
	to, write, err := backup.DecideOperation(o.Status, ev, want)
	if err != nil {
		return backup.Operation{}, err
	}
	if !write {
		return o, nil
	}
	if o.Status == backup.OperationNone {
		o = *made
	}
	o = o.At(to, j.now(), restorePoint(o))
	return o, j.writeRecord(o)
}

// operateMarker is operate for the marker's operation: the record is made
// from the marker when the operation has none (amendment 538), and it names
// the marker's restore point (legacy: restore_operation.go:158-188).
func (j *Journal) operateMarker(m marker, ev backup.OperationEvent, want backup.OperationState) (backup.Operation, error) {
	rp := ""
	if m.RestorePoint != "" {
		rp = filepath.Base(m.RestorePoint)
	}
	made := backup.Operation{ID: m.OperationID, BackupName: m.BackupName, RequestedAt: m.StagedAt}
	return j.operate(m.OperationID, ev, want, &made, func(backup.Operation) string { return rp })
}

// bestEffort logs a record write the old server did not wait for.
func (j *Journal) bestEffort(m marker, ev backup.OperationEvent, want backup.OperationState) {
	if _, err := j.operateMarker(m, ev, want); err != nil {
		j.log.Warn("restore: update operation", "operation", m.OperationID, "status", string(want), "err", err)
	}
}

// ---- the Restore command ----

// Stage validates a snapshot and writes the record then the marker (E1 of
// both tables; legacy: StageRestoreTracked, restore.go:93-158). op is the new
// operation's id.
func (j *Journal) Stage(dl wait.Deadline, snapshotPath, backupName, op string, meta Metadata, compat Compatibility) (backup.Operation, error) {
	abs, err := filepath.Abs(snapshotPath)
	if err != nil {
		return backup.Operation{}, fmt.Errorf("resolve SQLite snapshot path: %w", err)
	}
	snapshotPath = filepath.Clean(abs)
	if _, err := ValidateSnapshot(dl, snapshotPath, compat); err != nil {
		return backup.Operation{}, fmt.Errorf("reject restore snapshot: %w", err)
	}
	found, err := exists(j.markerPath())
	if err != nil {
		return backup.Operation{}, fmt.Errorf("inspect pending restore marker: %w", err)
	}
	from := backup.JournalNone
	if found {
		_, st, err := j.readMarker()
		if err != nil {
			// The old check was the marker's existence alone (RS:115-117).
			return backup.Operation{}, fmt.Errorf("%w: %w", backup.ErrRestoreInProgress, err)
		}
		from = st
	}
	to, err := backup.DecideStage(from)
	if err != nil {
		return backup.Operation{}, err
	}
	for _, artifact := range []string{j.active + stagedSuffix, j.active + previousSuffix, j.active + failedSuffix} {
		found, err := exists(artifact)
		if err != nil {
			return backup.Operation{}, err
		}
		if found {
			return backup.Operation{}, fmt.Errorf("restore artifact already exists: %s", artifact)
		}
	}

	latest := backup.OperationNone
	if r, found, err := j.readRecord(); err != nil {
		// TODO(port): the old stage never read the record it replaced
		// (RS:128-131); an unreadable one is replaced as no record.
		j.log.Warn("restore: the latest restore operation is unreadable and is replaced", "err", err)
	} else if found {
		if latest, err = backup.OperationOf(r.Status); err != nil {
			j.log.Warn("restore: the latest restore operation is unreadable and is replaced", "err", err)
			latest = backup.OperationNone
		}
	}
	status, err := backup.DecideCreate(latest)
	if err != nil {
		return backup.Operation{}, err
	}
	now := j.now()
	o := backup.Operation{ID: op, BackupName: filepath.Base(strings.TrimSpace(backupName)), Status: status,
		RequestedAt: now, UpdatedAt: now}
	if err := j.writeRecord(o); err != nil {
		return backup.Operation{}, err
	}
	m := marker{
		State: string(to), OperationID: op, BackupName: o.BackupName, ActivePath: j.active,
		SnapshotPath: snapshotPath, StagedPath: j.active + stagedSuffix, PreviousPath: j.active + previousSuffix,
		FailedPath: j.active + failedSuffix, StagedAt: now, Metadata: meta, Compatibility: compat,
	}
	if err := j.writeMarker(m, true); err != nil {
		// E1's failure write, stepped from the record just written
		// (restore_stage_failed, RS:145-152; amendment 538).
		_, ferr := j.operateMarker(m, backup.OperationOnE1Stage, backup.OperationFailed)
		return backup.Operation{}, errors.Join(err, ferr)
	}
	return o, nil
}

// Accept is E2: the record of the staged operation says restart_requested
// (legacy: MarkPendingRestoreRestartRequested, restore_operation.go:192-205).
// No marker is the cell's refusal.
func (j *Journal) Accept() (backup.Operation, error) {
	m, st, err := j.readMarker()
	if err != nil {
		return backup.Operation{}, err
	}
	if st == backup.JournalNone {
		return backup.Operation{}, fmt.Errorf("read pending restore marker: %w: %w", os.ErrNotExist,
			backup.RefuseOperation(backup.OperationNone, backup.OperationOnE2Accept))
	}
	return j.operateMarker(m, backup.OperationOnE2Accept, backup.OperationRestartRequested)
}

// Cancel removes a staged marker before any catalog file was touched; the
// record takes ev (E3 acceptance_failed, or E4 restart_rejected when the
// restart hook is missing) (legacy: CancelStagedRestore,
// restore_operation.go:254-274).
func (j *Journal) Cancel(ev backup.OperationEvent) error {
	m, st, err := j.readMarker()
	if err != nil {
		return err
	}
	if err := backup.Take(backup.JournalTable, st, backup.JournalOnE5CancelStaged, backup.JournalNone); err != nil {
		return fmt.Errorf("cannot cancel pending restore in state %q: %w", st, err)
	}
	var errs []error
	if _, err := j.operateMarker(m, ev, backup.OperationFailed); err != nil {
		errs = append(errs, err)
	}
	if err := statefs.RemoveIfPresent(j.markerPath()); err != nil {
		errs = append(errs, fmt.Errorf("remove cancelled restore marker: %w", err))
	}
	if err := statefs.SyncDir(filepath.Dir(j.active)); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// ValidatePending refuses a restart for an operation that is not the staged
// one (legacy: ValidatePendingRestoreOperation, restore_operation.go:207-217).
func (j *Journal) ValidatePending(op string) error {
	m, st, err := j.readMarker()
	if err != nil {
		return err
	}
	if st == backup.JournalNone {
		return fmt.Errorf("read pending restore marker: %w", os.ErrNotExist)
	}
	if m.OperationID == "" || m.OperationID != strings.TrimSpace(op) {
		return errors.New("restore operation no longer matches the staged restore")
	}
	return nil
}

// FailIfCurrent is E4 for operation op: the record is failed only while it is
// that operation's; no record of op writes nothing (legacy:
// FailRestoreOperationIfCurrent, restore_operation.go:221-238).
func (j *Journal) FailIfCurrent(op string) error {
	_, err := j.operate(strings.TrimSpace(op), backup.OperationOnE4RestartRejected, backup.OperationFailed, nil,
		func(o backup.Operation) string { return o.RestorePoint })
	return err
}

// ---- the file journal (DESIGN 6.8, amendment 538) ----

// fileStep is one step of the catalog restore's file journal. On is the
// restore-journal event its marker write steps.
type fileStep struct {
	On backup.JournalEvent
	// To is the marker state written when the step is done; JournalNone
	// removes the marker.
	To backup.JournalState
	// Plan is nil, or fills a marker field (the restore point); the marker is
	// written, its state unchanged, before Do.
	Plan func(j *Journal, dl wait.Deadline, m *marker) error
	// Do is idempotent: an effect the layout shows done is not done again
	// (E6). nil is a step with no file effect.
	Do func(j *Journal, dl wait.Deadline, m *marker) error
}

// The three lists: restore-journal E2 (to verified), E3 (to (none)) and E4
// (to (none)).
var (
	applySteps = []fileStep{
		{On: backup.JournalOnE2StartupApply, To: backup.JournalPreviousPreserved, Plan: (*Journal).planRestorePoint, Do: (*Journal).preservePrevious},
		{On: backup.JournalOnE2StartupApply, To: backup.JournalActiveInstalled, Do: (*Journal).activateStaged},
		{On: backup.JournalOnE2StartupApply, To: backup.JournalVerified, Do: (*Journal).verifyInstalled},
	}
	completeSteps = []fileStep{
		{On: backup.JournalOnE3HealthOk, To: backup.JournalCompleted},
		{On: backup.JournalOnE3HealthOk, To: backup.JournalNone, Do: (*Journal).cleanUpCompleted},
	}
	rollbackSteps = []fileStep{
		{On: backup.JournalOnE4HealthFailed, To: backup.JournalRollbackStarted, Do: (*Journal).noteFailure},
		{On: backup.JournalOnE4HealthFailed, To: backup.JournalFailedPreserved, Do: (*Journal).preserveFailed},
		{On: backup.JournalOnE4HealthFailed, To: backup.JournalPreviousRestored, Do: (*Journal).restorePrevious},
		{On: backup.JournalOnE4HealthFailed, To: backup.JournalNone, Do: (*Journal).cleanUpRolledBack},
	}
)

// lists are the step lists run reads; tests give copies (an I/O error is a
// copy of a list with one Do that fails).
type lists struct{ apply, complete, rollback []fileStep }

func fileLists() lists { return lists{applySteps, completeSteps, rollbackSteps} }

// resume is the recovery decision table: the list ev runs from the marker in
// state st over layout l, and the index of its first step not done, or the
// cell's refusal. A layout no row names is an error (restore-journal E7). The
// rows are the restore-journal cells of E2, E3 and E4 with E6's "the layout
// decides" (legacy: restore.go:205-300, :396-399, :513-614).
func resume(ev backup.JournalEvent, st backup.JournalState, l layout) ([]fileStep, int, error) {
	return fileLists().resume(ev, st, l)
}

func (ls lists) resume(ev backup.JournalEvent, st backup.JournalState, l layout) ([]fileStep, int, error) {
	steps, i, err := ls.pick(ev, st, l)
	if err != nil {
		return nil, 0, err
	}
	return steps, i, nil
}

func (ls lists) pick(ev backup.JournalEvent, st backup.JournalState, l layout) ([]fileStep, int, error) {
	if st == backup.JournalNone {
		// no marker: nothing to apply, complete or roll back
		return nil, 0, backup.Take(backup.JournalTable, st, ev, backup.JournalNone)
	}
	switch ev {
	case backup.JournalOnE2StartupApply:
		switch {
		case backup.Rollback(st):
			if err := backup.Take(backup.JournalTable, st, ev, backup.JournalNone); err != nil {
				return nil, 0, err
			}
			i, err := rollbackIndex(st, l)
			return ls.rollback, i, err
		case st == backup.JournalCompleted:
			return ls.complete, 1, backup.Take(backup.JournalTable, st, ev, backup.JournalNone)
		case st == backup.JournalVerified:
			return ls.apply, len(ls.apply), backup.Take(backup.JournalTable, st, ev, backup.JournalVerified)
		}
		i, err := applyIndex(st, l)
		return ls.apply, i, err
	case backup.JournalOnE3HealthOk:
		switch st {
		case backup.JournalVerified:
			return ls.complete, 0, nil
		case backup.JournalCompleted:
			return ls.complete, 1, nil
		case backup.JournalNone, backup.JournalStaged, backup.JournalPreviousPreserved, backup.JournalActiveInstalled,
			backup.JournalRollbackStarted, backup.JournalFailedPreserved, backup.JournalPreviousRestored:
		}
		err := backup.Take(backup.JournalTable, st, ev, backup.JournalCompleted)
		return nil, 0, fmt.Errorf("cannot complete pending restore in state %q: %w", st, err)
	case backup.JournalOnE4HealthFailed:
		if backup.Applied(st) {
			return ls.rollback, 0, nil
		}
		if !backup.Rollback(st) {
			err := backup.Take(backup.JournalTable, st, ev, backup.JournalRollbackStarted)
			return nil, 0, fmt.Errorf("cannot roll back pending restore in state %q: %w", st, err)
		}
		i, err := rollbackIndex(st, l)
		return ls.rollback, i, err
	case backup.JournalOnE1Stage, backup.JournalOnE5CancelStaged, backup.JournalOnE6Crash,
		backup.JournalOnE7ApplyError, backup.JournalOnE8SecondRestoreRequest:
	}
	return nil, 0, fmt.Errorf("%w: no step list runs %v", backup.ErrTarget, ev)
}

// applyIndex is the first step of applySteps not done for a marker in st
// (staged, previous_preserved or active_installed) over l (legacy:
// restore.go:220-347).
func applyIndex(st backup.JournalState, l layout) (int, error) {
	switch st {
	case backup.JournalStaged:
		switch {
		case l.previous && !l.active && l.staged, l.previous && l.active && !l.staged:
			// the previous catalog was moved aside before the crash
			return 1, nil
		case l.previous:
			return 0, fmt.Errorf("ambiguous staged restore layout: active=%t staged=%t previous=%t", l.active, l.staged, l.previous)
		case !l.active:
			return 0, errors.New("staged restore has no active or retained previous catalog")
		}
		return 0, nil
	case backup.JournalPreviousPreserved:
		if l.previous && l.active != l.staged {
			return 1, nil
		}
		return 0, fmt.Errorf("invalid previous_preserved restore layout: active=%t staged=%t previous=%t", l.active, l.staged, l.previous)
	case backup.JournalActiveInstalled:
		if l.active && l.previous && !l.staged {
			return 2, nil
		}
		return 0, fmt.Errorf("invalid active_installed restore layout: active=%t staged=%t previous=%t", l.active, l.staged, l.previous)
	case backup.JournalNone, backup.JournalVerified, backup.JournalCompleted, backup.JournalRollbackStarted,
		backup.JournalFailedPreserved, backup.JournalPreviousRestored:
	}
	return 0, fmt.Errorf("unknown pending restore state %q", st)
}

// rollbackIndex is the first step of rollbackSteps not done for a marker in
// a rollback state over l (legacy: restore.go:520-612).
func rollbackIndex(st backup.JournalState, l layout) (int, error) {
	switch st {
	case backup.JournalRollbackStarted:
		if l.previous && l.active != l.failed {
			return 1, nil
		}
		return 0, fmt.Errorf("invalid rollback_started layout: active=%t previous=%t failed=%t", l.active, l.previous, l.failed)
	case backup.JournalFailedPreserved:
		if l.failed && l.active != l.previous {
			return 2, nil
		}
		return 0, fmt.Errorf("invalid failed_preserved layout: active=%t previous=%t failed=%t", l.active, l.previous, l.failed)
	case backup.JournalPreviousRestored:
		return 3, nil
	case backup.JournalNone, backup.JournalStaged, backup.JournalPreviousPreserved, backup.JournalActiveInstalled,
		backup.JournalVerified, backup.JournalCompleted:
	}
	return 0, fmt.Errorf("unknown pending restore state %q", st)
}

// begin reads the marker, chooses the list and its start, and makes the
// record writes of a start: E5 when an E2 starts, E8 when an E4 starts
// (legacy: restore.go:183-203, :503-512). steps is nil when there is nothing
// to run.
func (j *Journal) begin(ev backup.JournalEvent, ls lists) (marker, backup.JournalState, []fileStep, int, error) {
	m, st, err := j.readMarker()
	if err != nil || st == backup.JournalNone {
		if err == nil {
			_, _, err = ls.resume(ev, st, layout{})
		}
		return m, st, nil, 0, err
	}
	if ev == backup.JournalOnE2StartupApply {
		if m.ActivePath != j.active {
			return m, st, nil, 0, fmt.Errorf("pending restore active path %q does not match %q", m.ActivePath, j.active)
		}
		j.bestEffort(m, backup.OperationOnE5StartupApply, backup.StatusOf(st))
	}
	l, err := j.layoutOf(m)
	if err != nil {
		return m, st, nil, 0, err
	}
	steps, i, err := ls.resume(ev, st, l)
	if err != nil {
		return m, st, nil, 0, err
	}
	if ev == backup.JournalOnE4HealthFailed {
		j.bestEffort(m, backup.OperationOnE8HealthFailed, backup.OperationRollingBack)
	}
	return m, st, steps, i, nil
}

// plan is a step's Plan and the marker written with its state unchanged.
func (j *Journal) plan(dl wait.Deadline, m *marker, s fileStep) error {
	if s.Plan == nil {
		return nil
	}
	if err := s.Plan(j, dl, m); err != nil {
		return err
	}
	return j.writeMarker(*m, false)
}

// do is a step's Do.
func (j *Journal) do(dl wait.Deadline, m *marker, s fileStep) error {
	if s.Do == nil {
		return nil
	}
	return s.Do(j, dl, m)
}

// reach writes the step's state, stepped by its event: the marker in To, or
// removed for JournalNone.
func (j *Journal) reach(m *marker, st *backup.JournalState, s fileStep) error {
	if err := backup.Take(backup.JournalTable, *st, s.On, s.To); err != nil {
		return err
	}
	if s.To == backup.JournalNone {
		if err := j.removeMarker(); err != nil {
			return err
		}
	} else {
		m.State = string(s.To)
		if err := j.writeMarker(*m, false); err != nil {
			return err
		}
	}
	*st = s.To
	return nil
}

// run is the only code that writes or removes the marker after E1: it reads
// the marker, calls resume, and runs each step from the index. A failure
// stops: nothing is undone and nothing more is written. It answers the state
// the marker was left in.
func (j *Journal) run(dl wait.Deadline, ev backup.JournalEvent) (backup.JournalState, error) {
	return j.runLists(dl, ev, fileLists())
}

func (j *Journal) runLists(dl wait.Deadline, ev backup.JournalEvent, ls lists) (backup.JournalState, error) {
	m, st, steps, i, err := j.begin(ev, ls)
	if err != nil {
		return st, err
	}
	for _, s := range steps[i:] {
		if err := dl.Err(); err != nil {
			return st, err
		}
		if err := j.plan(dl, &m, s); err != nil {
			return st, err
		}
		if err := j.do(dl, &m, s); err != nil {
			return st, err
		}
		if err := j.reach(&m, &st, s); err != nil {
			return st, err
		}
	}
	return st, nil
}

// ---- the steps ----

// planRestorePoint folds the drained active catalog, revalidates the
// snapshot, checks the active catalog, and makes the restore point once
// (legacy: restore.go:220-254, :657-680). The fold comes first: a generation
// that ended uncleanly left its committed transactions in the -wal only
// (DESIGN 6.1, 6.8; amendment 539).
func (j *Journal) planRestorePoint(dl wait.Deadline, m *marker) error {
	if err := catalog.Fold(dl, m.ActivePath); err != nil {
		return fmt.Errorf("fold drained active SQLite catalog: %w", err)
	}
	if _, err := ValidateSnapshot(dl, m.SnapshotPath, m.Compatibility); err != nil {
		return fmt.Errorf("revalidate staged restore snapshot: %w", err)
	}
	if err := identity(dl, m.ActivePath, m.Compatibility.LibraryID); err != nil {
		return fmt.Errorf("inspect drained active SQLite catalog: %w", err)
	}
	if m.RestorePoint != "" {
		return nil
	}
	rp, err := j.restorePoint(dl, *m)
	if err != nil {
		return err
	}
	m.RestorePoint = rp
	return nil
}

// restorePoint snapshots the drained active catalog into the snapshot's
// directory (legacy: createRestorePoint, restore.go:657-680; DESIGN 6.1).
func (j *Journal) restorePoint(dl wait.Deadline, m marker) (string, error) {
	pair, err := statefs.WritePair(j.clk, filepath.Dir(m.SnapshotPath), statefs.RestorePointPrefix,
		func(tmp string) (statefs.Manifest, error) {
			if err := catalog.SnapshotFile(dl, m.ActivePath, tmp); err != nil {
				return statefs.Manifest{}, err
			}
			return manifestOf(dl, tmp, m.Metadata)
		})
	if err != nil {
		return "", fmt.Errorf("create pre-restore snapshot: %w", err)
	}
	return pair.Path, nil
}

// preservePrevious makes the staged copy and moves the active catalog aside,
// folded immediately before the rename (legacy: restore.go:255-299; amendment
// 539: SnapshotFile's read-only connection may leave an empty -wal or a -shm).
func (j *Journal) preservePrevious(dl wait.Deadline, m *marker) error {
	l, err := j.layoutOf(*m)
	if err != nil {
		return err
	}
	if l.previous && !l.active && l.staged {
		return nil
	}
	library := m.Compatibility.LibraryID
	if l.staged {
		if err := identity(dl, m.StagedPath, library); err != nil {
			// A crash inside the copy leaves a partial file: the snapshot and
			// the active catalog still stand, so only the copy is made again
			// (RS:255-271, restore-journal staged x E6).
			if rerr := statefs.RemoveIfPresent(m.StagedPath); rerr != nil {
				return errors.Join(fmt.Errorf("validate staged active SQLite catalog: %w", err),
					fmt.Errorf("remove incomplete staged catalog: %w", rerr))
			}
			if err := statefs.SyncDir(filepath.Dir(m.ActivePath)); err != nil {
				return err
			}
			l.staged = false
		}
	}
	if !l.staged {
		if err := copyExclusive(m.SnapshotPath, m.StagedPath); err != nil {
			return err
		}
		if err := statefs.SyncDir(filepath.Dir(m.ActivePath)); err != nil {
			return err
		}
	}
	if err := identity(dl, m.StagedPath, library); err != nil {
		return fmt.Errorf("validate staged active SQLite catalog: %w", err)
	}
	if err := catalog.Fold(dl, m.ActivePath); err != nil {
		return fmt.Errorf("fold active SQLite catalog before preserving it: %w", err)
	}
	if err := statefs.Rename(m.ActivePath, m.PreviousPath); err != nil {
		return fmt.Errorf("preserve previous SQLite catalog: %w", err)
	}
	return nil
}

// activateStaged renames the staged copy to the active path (legacy:
// restore.go:306-336).
func (j *Journal) activateStaged(_ wait.Deadline, m *marker) error {
	l, err := j.layoutOf(*m)
	if err != nil {
		return err
	}
	switch {
	case l.active && l.previous && !l.staged:
		return nil
	case !l.active && l.previous && l.staged:
		if err := statefs.Rename(m.StagedPath, m.ActivePath); err != nil {
			return fmt.Errorf("activate restored SQLite catalog: %w", err)
		}
		return nil
	}
	return fmt.Errorf("invalid previous_preserved restore layout: active=%t staged=%t previous=%t", l.active, l.staged, l.previous)
}

// verifyInstalled checks the installed catalog; the record says verifying
// (E6, best effort; legacy: restore.go:337-363).
func (j *Journal) verifyInstalled(dl wait.Deadline, m *marker) error {
	l, err := j.layoutOf(*m)
	if err != nil {
		return err
	}
	if !l.active || !l.previous || l.staged {
		return fmt.Errorf("invalid active_installed restore layout: active=%t staged=%t previous=%t", l.active, l.staged, l.previous)
	}
	if err := identity(dl, m.ActivePath, m.Compatibility.LibraryID); err != nil {
		return fmt.Errorf("verify installed SQLite catalog: %w", err)
	}
	j.bestEffort(*m, backup.OperationOnE6Installed, backup.OperationVerifying)
	j.log.Info("restore: activated; previous catalog retained until health verification", "snapshot", filepath.Base(m.SnapshotPath))
	return nil
}

// cleanUpCompleted records the completion (E7) and removes the previous and
// staged catalogs (legacy: restore.go:405-430).
func (j *Journal) cleanUpCompleted(_ wait.Deadline, m *marker) error {
	if _, err := j.operateMarker(*m, backup.OperationOnE7HealthOk, backup.OperationCompleted); err != nil {
		return fmt.Errorf("record completed restore operation: %w", err)
	}
	if err := statefs.RemoveIfPresent(m.PreviousPath); err != nil {
		return fmt.Errorf("remove previous SQLite catalog: %w", err)
	}
	if err := statefs.RemoveIfPresent(m.StagedPath); err != nil {
		return fmt.Errorf("remove staged SQLite catalog: %w", err)
	}
	return statefs.SyncDir(filepath.Dir(j.active))
}

// noteFailure is the cause the marker records, written with rollback_started
// (legacy: restore.go:486-502).
func (j *Journal) noteFailure(_ wait.Deadline, m *marker) error {
	m.FailureCode, m.FailureMessage = codeRuntimeFailed, messageRuntimeFailed
	return nil
}

// preserveFailed moves the restored catalog aside, folded before the rename so
// the kept copy holds the failed generation's commits (legacy:
// restore.go:520-550; amendment 539).
func (j *Journal) preserveFailed(dl wait.Deadline, m *marker) error {
	l, err := j.layoutOf(*m)
	if err != nil {
		return err
	}
	switch {
	case !l.active && l.previous && l.failed:
		return nil
	case l.active && l.previous && !l.failed:
		if err := catalog.Fold(dl, m.ActivePath); err != nil {
			return fmt.Errorf("fold failed restored SQLite catalog before preserving it: %w", err)
		}
		if err := statefs.Rename(m.ActivePath, m.FailedPath); err != nil {
			return fmt.Errorf("preserve failed restored SQLite catalog: %w", err)
		}
		return nil
	}
	return fmt.Errorf("invalid rollback_started layout: active=%t previous=%t failed=%t", l.active, l.previous, l.failed)
}

// restorePrevious puts the previous catalog back (legacy: restore.go:551-578).
func (j *Journal) restorePrevious(_ wait.Deadline, m *marker) error {
	l, err := j.layoutOf(*m)
	if err != nil {
		return err
	}
	switch {
	case l.active && !l.previous && l.failed:
		return nil
	case !l.active && l.previous && l.failed:
		if err := statefs.Rename(m.PreviousPath, m.ActivePath); err != nil {
			return fmt.Errorf("roll back previous SQLite catalog: %w", err)
		}
		return nil
	}
	return fmt.Errorf("invalid failed_preserved layout: active=%t previous=%t failed=%t", l.active, l.previous, l.failed)
}

// cleanUpRolledBack checks the restored previous catalog, records the
// rollback (E9) and removes the failed copy (legacy: restore.go:579-612).
func (j *Journal) cleanUpRolledBack(dl wait.Deadline, m *marker) error {
	if err := identity(dl, m.ActivePath, m.Compatibility.LibraryID); err != nil {
		return fmt.Errorf("verify rolled-back SQLite catalog: %w", err)
	}
	if _, err := j.operateMarker(*m, backup.OperationOnE9RollbackDone, backup.OperationRolledBack); err != nil {
		return fmt.Errorf("record rolled-back restore operation: %w", err)
	}
	if err := statefs.RemoveIfPresent(m.FailedPath); err != nil {
		return fmt.Errorf("remove failed restored SQLite catalog: %w", err)
	}
	if err := statefs.SyncDir(filepath.Dir(j.active)); err != nil {
		return err
	}
	j.log.Info("restore: rolled back to the previous SQLite catalog", "restore_point", m.RestorePoint)
	return nil
}

// ---- between generations ----

// Apply is E13 then E2: a record that is not terminal while no marker exists
// is settled failed, then a pending restore is run as far as it goes. applied
// says the restored catalog is active and waits for its health (legacy:
// applyPendingRestore, restore.go:164-375).
func (j *Journal) Apply(dl wait.Deadline) (bool, error) {
	_, st, err := j.readMarker()
	if err != nil {
		return false, err
	}
	if st == backup.JournalNone {
		if err := backup.Take(backup.JournalTable, st, backup.JournalOnE2StartupApply, backup.JournalNone); err != nil {
			return false, err
		}
		j.settleOrphan()
		return false, nil
	}
	end, err := j.run(dl, backup.JournalOnE2StartupApply)
	if err != nil {
		return false, errors.Join(err, backup.Take(backup.JournalTable, end, backup.JournalOnE7ApplyError, end))
	}
	return end == backup.JournalVerified, nil
}

// settleOrphan is E13 (amendments 027, 137), best effort (amendment 538): an
// unreadable record, a status no state names, a refusal or a failed write is
// logged and the apply goes on; the old server had no E13 and started.
func (j *Journal) settleOrphan() {
	r, found, err := j.readRecord()
	if err != nil {
		j.log.Warn("restore: the latest restore operation is unreadable; not settled", "err", err)
		return
	}
	if !found {
		return
	}
	o, err := r.operation()
	if err != nil {
		j.log.Warn("restore: the latest restore operation has an unknown status; not settled", "operation", r.ID, "err", err)
		return
	}
	to, write, err := backup.DecideOrphan(o.Status)
	if err != nil {
		j.log.Warn("restore: the orphan restore operation is not settled", "operation", o.ID, "err", err)
		return
	}
	if !write {
		return
	}
	if err := j.writeRecord(o.At(to, j.now(), o.RestorePoint)); err != nil {
		j.log.Warn("restore: could not settle the orphan restore operation", "operation", o.ID, "err", err)
	}
}

// Complete is E3 once the restored catalog serves and is healthy (legacy:
// completePendingRestore, restore.go:394-431). library is the identity the
// running generation read from it. No marker is nothing to complete.
func (j *Journal) Complete(dl wait.Deadline, library string) error {
	m, st, err := j.readMarker()
	if err != nil {
		return err
	}
	if st == backup.JournalVerified {
		if want := m.Compatibility.LibraryID; want != "" && library != want {
			return fmt.Errorf("verify restored SQLite catalog before completion: catalog library identity %q does not match %q", library, want)
		}
	}
	_, err = j.run(dl, backup.JournalOnE3HealthOk)
	return err
}

// Rollback is E4: the previous catalog is put back after a failed applied
// restore (legacy: rollbackPendingRestoreWithCause, restore.go:470-616). No
// marker is nothing to roll back.
func (j *Journal) Rollback(dl wait.Deadline) error {
	_, err := j.run(dl, backup.JournalOnE4HealthFailed)
	return err
}

// Failed is E10 (install_error) or E11 (rollback_error): the record of the
// kept marker's operation is failed (legacy: FailPendingRestoreOperation,
// restore_operation.go:240-252; amendment 537). No marker writes nothing.
func (j *Journal) Failed(ev backup.OperationEvent) error {
	m, st, err := j.readMarker()
	if err != nil {
		return err
	}
	if st == backup.JournalNone {
		_, _, err := backup.DecideOperation(backup.OperationNone, ev, backup.OperationNone)
		return err
	}
	_, err = j.operateMarker(m, ev, backup.OperationFailed)
	return err
}

// Latest is the latest record; ErrNoOperation when there is none.
func (j *Journal) Latest() (backup.Operation, error) {
	r, found, err := j.readRecord()
	if err != nil {
		return backup.Operation{}, err
	}
	if !found {
		return backup.Operation{}, ErrNoOperation
	}
	return r.operation()
}
