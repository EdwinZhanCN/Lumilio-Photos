package cloud

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine cloud-sync-cursor (DESIGN 5.3): the cells of migration/design/machines/cloud-sync-cursor.md,
// checked cell by cell by tabletest.Conform.

// CursorState is a state of cloud-sync-cursor; its text is the row label of the machine file.
type CursorState string

// CursorEvent is an event of cloud-sync-cursor; its text is the column of the machine file.
type CursorEvent string

// States of cloud-sync-cursor.
const (
	CursorAbsent CursorState = "Absent"
	CursorSaved  CursorState = "Saved"
)

// Events of cloud-sync-cursor.
const (
	CursorOnSavePage         CursorEvent = "save-page"
	CursorOnBindReset        CursorEvent = "bind-reset"
	CursorOnRepositoryDelete CursorEvent = "repository-delete"
	CursorOnImportStart      CursorEvent = "import-start"
	CursorOnRestart          CursorEvent = "restart"
	CursorOnCredentialRemove CursorEvent = "credential-remove"
	CursorOnTimeout          CursorEvent = "timeout"
)

var cursorTableStates = []CursorState{CursorAbsent, CursorSaved}
var cursorTableEvents = []CursorEvent{CursorOnSavePage, CursorOnBindReset, CursorOnRepositoryDelete, CursorOnImportStart, CursorOnRestart, CursorOnCredentialRemove, CursorOnTimeout}

// CursorTable is migration/design/machines/cloud-sync-cursor.md.
var CursorTable = table.New("cloud-sync-cursor", cursorTableStates, cursorTableEvents,
	// Absent
	table.Go(CursorAbsent, CursorOnSavePage, CursorSaved),
	table.Go(CursorAbsent, CursorOnBindReset, CursorAbsent).OrRefuse("import running"),
	table.Go(CursorAbsent, CursorOnRepositoryDelete, CursorAbsent),
	table.Go(CursorAbsent, CursorOnImportStart, CursorAbsent),
	table.Go(CursorAbsent, CursorOnRestart, CursorAbsent),
	// Saved
	table.Go(CursorSaved, CursorOnSavePage, CursorSaved),
	table.Go(CursorSaved, CursorOnBindReset, CursorAbsent).OrRefuse("import running"),
	table.Go(CursorSaved, CursorOnRepositoryDelete, CursorAbsent),
	table.Go(CursorSaved, CursorOnImportStart, CursorSaved),
	table.Go(CursorSaved, CursorOnRestart, CursorSaved),
	// Absent
	table.Go(CursorAbsent, CursorOnCredentialRemove, CursorAbsent),
	table.Go(CursorAbsent, CursorOnTimeout, CursorAbsent),
	// Saved
	table.Go(CursorSaved, CursorOnCredentialRemove, CursorSaved),
	table.Go(CursorSaved, CursorOnTimeout, CursorSaved),
)
