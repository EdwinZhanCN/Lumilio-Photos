package cloud

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine cloud-credential (DESIGN 5.3): the cells of migration/design/machines/cloud-credential.md,
// checked cell by cell by tabletest.Conform.

// CredentialState is a state of cloud-credential; its text is the row label of the machine file.
type CredentialState string

// CredentialEvent is an event of cloud-credential; its text is the column of the machine file.
type CredentialEvent string

// States of cloud-credential.
const (
	CredAbsent           CredentialState = "Absent"
	CredConnected        CredentialState = "connected"
	CredPendingChallenge CredentialState = "pending_challenge"
	CredDisabled         CredentialState = "disabled"
	CredError            CredentialState = "error"
	CredRemoved          CredentialState = "removed"
)

// Events of cloud-credential.
const (
	CredOnCreate              CredentialEvent = "create"
	CredOnVerifyOk            CredentialEvent = "verify-ok"
	CredOnVerifyFail          CredentialEvent = "verify-fail"
	CredOnDisconnect          CredentialEvent = "disconnect"
	CredOnRemove              CredentialEvent = "remove"
	CredOnReconnectNoPassword CredentialEvent = "reconnect-no-password"
	CredOnReconnectPassword   CredentialEvent = "reconnect-password"
	CredOnImportForceauthFail CredentialEvent = "import-forceauth-fail"
	CredOnRestart             CredentialEvent = "restart"
	CredOnTimeout             CredentialEvent = "timeout"
)

var credentialTableStates = []CredentialState{CredAbsent, CredConnected, CredPendingChallenge, CredDisabled, CredError, CredRemoved}
var credentialTableEvents = []CredentialEvent{CredOnCreate, CredOnVerifyOk, CredOnVerifyFail, CredOnDisconnect, CredOnRemove, CredOnReconnectNoPassword, CredOnReconnectPassword, CredOnImportForceauthFail, CredOnRestart, CredOnTimeout}

// credOwnerRefusal is the first outcome of every existing row's create,
// verify, disconnect, remove and reconnect: the caller is refused after the
// read and before every other check (sync_service.go:263-270, 977-983,
// 1009-1025; api/cloud/cloud.go:531-535; amendment 525).
const credOwnerRefusal = "ErrCredentialAccessDenied -> 403: the caller is not an administrator and the row belongs to another user"

// CredentialTable is migration/design/machines/cloud-credential.md.
var CredentialTable = table.New("cloud-credential", credentialTableStates, credentialTableEvents,
	// Absent
	table.Go(CredAbsent, CredOnCreate, CredConnected, CredPendingChallenge),
	table.Refuse[CredentialState, CredentialEvent](CredAbsent, CredOnVerifyOk, "sql.ErrNoRows from getAuthorizedCredential -> HTTP 500, sync_service.go:310-313, 1009-1013"),
	table.Refuse[CredentialState, CredentialEvent](CredAbsent, CredOnVerifyFail, "same"),
	table.Refuse[CredentialState, CredentialEvent](CredAbsent, CredOnDisconnect, "sql.ErrNoRows -> 500, sync_service.go:351-353"),
	table.Refuse[CredentialState, CredentialEvent](CredAbsent, CredOnRemove, "credential not found: ... wrapped error -> 500, sync_service.go:443-446"),
	// connected
	table.Go(CredConnected, CredOnCreate, CredConnected, CredPendingChallenge).OrRefuse(credOwnerRefusal),
	table.Recompute[CredentialState, CredentialEvent](CredConnected, CredOnVerifyOk).OrRefuse(credOwnerRefusal+" ; no pending authentication challenge"),
	table.Go(CredConnected, CredOnVerifyFail, CredError).OrRefuse(credOwnerRefusal),
	table.Go(CredConnected, CredOnDisconnect, CredDisabled).OrRefuse(credOwnerRefusal),
	table.Go(CredConnected, CredOnRemove, CredRemoved).OrRefuse(credOwnerRefusal),
	// pending_challenge
	table.Go(CredPendingChallenge, CredOnCreate, CredConnected, CredPendingChallenge).OrRefuse(credOwnerRefusal),
	table.Go(CredPendingChallenge, CredOnVerifyOk, CredConnected).OrRefuse(credOwnerRefusal+" ; (status from authResult, sync_service.go:325-344) if pendingAuth entry present; after restart refused(no pe..."),
	table.Go(CredPendingChallenge, CredOnVerifyFail, CredError).OrRefuse(credOwnerRefusal),
	table.Go(CredPendingChallenge, CredOnDisconnect, CredDisabled).OrRefuse(credOwnerRefusal),
	table.Go(CredPendingChallenge, CredOnRemove, CredRemoved).OrRefuse(credOwnerRefusal),
	// disabled
	table.Go(CredDisabled, CredOnCreate, CredConnected, CredPendingChallenge).OrRefuse(credOwnerRefusal),
	table.Refuse[CredentialState, CredentialEvent](CredDisabled, CredOnVerifyOk, credOwnerRefusal+" ; no pending entry unless one exists"),
	table.Go(CredDisabled, CredOnVerifyFail, CredError).OrRefuse(credOwnerRefusal),
	table.Go(CredDisabled, CredOnDisconnect, CredDisabled).OrRefuse(credOwnerRefusal),
	table.Go(CredDisabled, CredOnRemove, CredRemoved).OrRefuse(credOwnerRefusal),
	// error
	table.Go(CredError, CredOnCreate, CredConnected, CredPendingChallenge).OrRefuse(credOwnerRefusal),
	table.Recompute[CredentialState, CredentialEvent](CredError, CredOnVerifyOk).OrRefuse(credOwnerRefusal+" ; no pending authentication challenge"),
	table.Go(CredError, CredOnVerifyFail, CredError).OrRefuse(credOwnerRefusal),
	table.Go(CredError, CredOnDisconnect, CredDisabled).OrRefuse(credOwnerRefusal),
	table.Go(CredError, CredOnRemove, CredRemoved).OrRefuse(credOwnerRefusal),
	// removed
	table.Go(CredRemoved, CredOnCreate, CredConnected, CredPendingChallenge).OrRefuse(credOwnerRefusal),
	table.Refuse[CredentialState, CredentialEvent](CredRemoved, CredOnVerifyOk, credOwnerRefusal+" ; no pending entry"),
	table.Go(CredRemoved, CredOnVerifyFail, CredRemoved).OrRefuse(credOwnerRefusal),
	table.Refuse[CredentialState, CredentialEvent](CredRemoved, CredOnDisconnect, credOwnerRefusal+" ; removed"),
	table.Go(CredRemoved, CredOnRemove, CredRemoved).OrRefuse(credOwnerRefusal),
	// Absent
	table.Refuse[CredentialState, CredentialEvent](CredAbsent, CredOnReconnectNoPassword, "500 credential not found, sync_service.go:366-368"),
	table.Refuse[CredentialState, CredentialEvent](CredAbsent, CredOnReconnectPassword, "same"),
	table.Refuse[CredentialState, CredentialEvent](CredAbsent, CredOnImportForceauthFail, "no row; UPDATE matches none"),
	table.Go(CredAbsent, CredOnRestart, CredAbsent),
	// connected
	table.Go(CredConnected, CredOnReconnectNoPassword, CredConnected).OrRefuse(credOwnerRefusal),
	table.Go(CredConnected, CredOnReconnectPassword, CredConnected, CredPendingChallenge).OrRefuse(credOwnerRefusal),
	table.Go(CredConnected, CredOnImportForceauthFail, CredError),
	table.Go(CredConnected, CredOnRestart, CredConnected),
	// pending_challenge
	table.Go(CredPendingChallenge, CredOnReconnectNoPassword, CredConnected, CredPendingChallenge).OrRefuse(credOwnerRefusal),
	table.Go(CredPendingChallenge, CredOnReconnectPassword, CredConnected, CredPendingChallenge).OrRefuse(credOwnerRefusal),
	table.Go(CredPendingChallenge, CredOnImportForceauthFail, CredError),
	table.Go(CredPendingChallenge, CredOnRestart, CredPendingChallenge),
	// disabled
	table.Go(CredDisabled, CredOnReconnectNoPassword, CredConnected, CredDisabled).OrRefuse(credOwnerRefusal),
	table.Go(CredDisabled, CredOnReconnectPassword, CredConnected, CredPendingChallenge).OrRefuse(credOwnerRefusal),
	table.Go(CredDisabled, CredOnImportForceauthFail, CredDisabled),
	table.Go(CredDisabled, CredOnRestart, CredDisabled),
	// error
	table.Go(CredError, CredOnReconnectNoPassword, CredConnected, CredError).OrRefuse(credOwnerRefusal),
	table.Go(CredError, CredOnReconnectPassword, CredConnected, CredPendingChallenge).OrRefuse(credOwnerRefusal),
	table.Go(CredError, CredOnImportForceauthFail, CredError),
	table.Go(CredError, CredOnRestart, CredError),
	// removed
	table.Refuse[CredentialState, CredentialEvent](CredRemoved, CredOnReconnectNoPassword, credOwnerRefusal+" ; removed"),
	table.Refuse[CredentialState, CredentialEvent](CredRemoved, CredOnReconnectPassword, credOwnerRefusal+" ; removed"),
	table.Go(CredRemoved, CredOnImportForceauthFail, CredRemoved),
	table.Go(CredRemoved, CredOnRestart, CredRemoved),
	// Absent
	table.Go(CredAbsent, CredOnTimeout, CredAbsent),
	// connected
	table.Go(CredConnected, CredOnTimeout, CredConnected),
	// pending_challenge
	table.Go(CredPendingChallenge, CredOnTimeout, CredPendingChallenge),
	// disabled
	table.Go(CredDisabled, CredOnTimeout, CredDisabled),
	// error
	table.Go(CredError, CredOnTimeout, CredError),
	// removed
	table.Go(CredRemoved, CredOnTimeout, CredRemoved),
)
