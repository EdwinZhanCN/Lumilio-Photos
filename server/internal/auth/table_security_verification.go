package auth

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine security-verification (DESIGN 5.3): the cells of
// migration/design/machines/security-verification.md, checked cell by cell by tabletest.Conform.

// SecState is a state of security-verification; its text is the row label of the machine file.
type SecState string

// SecEvent is an event of security-verification; its text is the column of the machine file.
type SecEvent string

// States of security-verification.
const (
	SecNone     SecState = "(none)"
	SecIssued   SecState = "issued"
	SecConsumed SecState = "consumed"
	SecExpired  SecState = "expired"
)

// Events of security-verification.
const (
	SecConsumeMatching     SecEvent = "ConsumeMatching"
	SecConsumeWrongPurpose SecEvent = "ConsumeWrongPurpose"
	SecTTLElapses          SecEvent = "TTLElapses"
	SecAuthVersionBump     SecEvent = "AuthVersionBump"
	SecReusePresented      SecEvent = "ReusePresented"
	SecServerRestart       SecEvent = "ServerRestart"
	SecIssue               SecEvent = "Issue"
)

var secStates = []SecState{SecNone, SecIssued, SecConsumed, SecExpired}
var secEvents = []SecEvent{SecConsumeMatching, SecConsumeWrongPurpose, SecTTLElapses, SecAuthVersionBump, SecReusePresented, SecServerRestart, SecIssue}

// SecTable is migration/design/machines/security-verification.md.
var SecTable = table.New("security-verification", secStates, secEvents,
	// (none)
	table.Refuse[SecState, SecEvent](SecNone, SecConsumeMatching, "ErrInvalidSecurityProof: no row has the token"),
	table.Refuse[SecState, SecEvent](SecNone, SecConsumeWrongPurpose, "ErrInvalidSecurityProof: no row has the token"),
	table.Go(SecNone, SecTTLElapses, SecNone),
	table.Go(SecNone, SecAuthVersionBump, SecNone),
	table.Refuse[SecState, SecEvent](SecNone, SecReusePresented, "ErrInvalidSecurityProof: no row has the token"),
	table.Go(SecNone, SecServerRestart, SecNone),
	table.Go(SecNone, SecIssue, SecIssued).OrRefuse("ErrUserNotFound ; ErrInvalidCurrentSecret ; ErrInvalidSecurityProof: purpose ; ErrInvalidSecurityProof: method"),
	// issued
	table.Go(SecIssued, SecConsumeMatching, SecConsumed),
	table.Refuse[SecState, SecEvent](SecIssued, SecConsumeWrongPurpose, "ErrInvalidSecurityProof 401: lookup has purpose = ?4"),
	table.Go(SecIssued, SecTTLElapses, SecExpired),
	table.Go(SecIssued, SecAuthVersionBump, SecExpired),
	table.Go(SecIssued, SecReusePresented, SecConsumed),
	table.Go(SecIssued, SecServerRestart, SecIssued),
	table.Go(SecIssued, SecIssue, SecIssued),
	// consumed
	table.Refuse[SecState, SecEvent](SecConsumed, SecConsumeMatching, "ErrInvalidSecurityProof: consumed_at IS NULL fails"),
	table.Refuse[SecState, SecEvent](SecConsumed, SecConsumeWrongPurpose, "ErrInvalidSecurityProof"),
	table.Go(SecConsumed, SecTTLElapses, SecConsumed),
	table.Go(SecConsumed, SecAuthVersionBump, SecConsumed),
	table.Refuse[SecState, SecEvent](SecConsumed, SecReusePresented, "ErrInvalidSecurityProof"),
	table.Go(SecConsumed, SecServerRestart, SecConsumed),
	table.Go(SecConsumed, SecIssue, SecConsumed),
	// expired
	table.Refuse[SecState, SecEvent](SecExpired, SecConsumeMatching, "ErrInvalidSecurityProof"),
	table.Refuse[SecState, SecEvent](SecExpired, SecConsumeWrongPurpose, "ErrInvalidSecurityProof"),
	table.Go(SecExpired, SecTTLElapses, SecExpired),
	table.Go(SecExpired, SecAuthVersionBump, SecExpired),
	table.Refuse[SecState, SecEvent](SecExpired, SecReusePresented, "ErrInvalidSecurityProof"),
	table.Go(SecExpired, SecServerRestart, SecExpired),
	table.Go(SecExpired, SecIssue, SecExpired),
)
