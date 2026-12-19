package auth

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine login-challenge (DESIGN 5.3): the cells of
// migration/design/machines/login-challenge.md, checked cell by cell by tabletest.Conform.

// ChalState is a state of login-challenge; its text is the row label of the machine file.
type ChalState string

// ChalEvent is an event of login-challenge; its text is the column of the machine file.
type ChalEvent string

// States of login-challenge.
const (
	ChalAnonymous             ChalState = "anonymous"
	ChalMfaPending            ChalState = "mfa_pending"
	ChalPasswordChangePending ChalState = "password_change_pending"
	ChalSessionIssued         ChalState = "session_issued"
)

// Events of login-challenge.
const (
	ChalPasswordOkPlain          ChalEvent = "PasswordOkPlain"
	ChalPasswordOkMFA            ChalEvent = "PasswordOkMFA"
	ChalPasswordOkChangeRequired ChalEvent = "PasswordOkChangeRequired"
	ChalPasswordBad              ChalEvent = "PasswordBad"
	ChalMFAVerifyOk              ChalEvent = "MFAVerifyOk"
	ChalMFAVerifyBad             ChalEvent = "MFAVerifyBad"
	ChalChallengeExpires         ChalEvent = "ChallengeExpires"
	ChalPasswordChangeOk         ChalEvent = "PasswordChangeOk"
	ChalPasswordChangeBad        ChalEvent = "PasswordChangeBad"
	ChalSecurityMutation         ChalEvent = "SecurityMutation"
	ChalServerRestart            ChalEvent = "ServerRestart"
)

var chalStates = []ChalState{ChalAnonymous, ChalMfaPending, ChalPasswordChangePending, ChalSessionIssued}
var chalEvents = []ChalEvent{ChalPasswordOkPlain, ChalPasswordOkMFA, ChalPasswordOkChangeRequired, ChalPasswordBad, ChalMFAVerifyOk, ChalMFAVerifyBad, ChalChallengeExpires, ChalPasswordChangeOk, ChalPasswordChangeBad, ChalSecurityMutation, ChalServerRestart}

// ChalTable is migration/design/machines/login-challenge.md.
var ChalTable = table.New("login-challenge", chalStates, chalEvents,
	// anonymous
	table.Go(ChalAnonymous, ChalPasswordOkPlain, ChalSessionIssued),
	table.Go(ChalAnonymous, ChalPasswordOkMFA, ChalMfaPending),
	table.Go(ChalAnonymous, ChalPasswordOkChangeRequired, ChalPasswordChangePending),
	table.Refuse[ChalState, ChalEvent](ChalAnonymous, ChalPasswordBad, "ErrUserNotFound/ErrInvalidPassword -> auth/invalid-credentia"),
	table.Refuse[ChalState, ChalEvent](ChalAnonymous, ChalMFAVerifyOk, "no token to present: ErrInvalidMFAToken"),
	table.Refuse[ChalState, ChalEvent](ChalAnonymous, ChalMFAVerifyBad, "ErrInvalidMFAToken"),
	table.Go(ChalAnonymous, ChalChallengeExpires, ChalAnonymous).OrRefuse("nothing to expire"),
	table.Refuse[ChalState, ChalEvent](ChalAnonymous, ChalPasswordChangeOk, "ErrInvalidPasswordChangeToken"),
	table.Refuse[ChalState, ChalEvent](ChalAnonymous, ChalPasswordChangeBad, "ErrInvalidPasswordChangeToken -> 401"),
	table.Go(ChalAnonymous, ChalSecurityMutation, ChalAnonymous),
	table.Go(ChalAnonymous, ChalServerRestart, ChalAnonymous),
	// mfa_pending
	table.Go(ChalMfaPending, ChalPasswordOkPlain, ChalSessionIssued),
	table.Go(ChalMfaPending, ChalPasswordOkMFA, ChalMfaPending),
	table.Go(ChalMfaPending, ChalPasswordOkChangeRequired, ChalPasswordChangePending),
	table.Refuse[ChalState, ChalEvent](ChalMfaPending, ChalPasswordBad, "service.go:259-271"),
	table.Go(ChalMfaPending, ChalMFAVerifyOk, ChalSessionIssued).OrRefuse("challenge already used ; auth/rate-limited"),
	table.Go(ChalMfaPending, ChalMFAVerifyBad, ChalMfaPending),
	table.Go(ChalMfaPending, ChalChallengeExpires, ChalAnonymous),
	table.Refuse[ChalState, ChalEvent](ChalMfaPending, ChalPasswordChangeOk, "wrong token purpose"),
	table.Refuse[ChalState, ChalEvent](ChalMfaPending, ChalPasswordChangeBad, "password_change.go:64"),
	table.Go(ChalMfaPending, ChalSecurityMutation, ChalAnonymous),
	table.Go(ChalMfaPending, ChalServerRestart, ChalMfaPending),
	// password_change_pending
	table.Go(ChalPasswordChangePending, ChalPasswordOkPlain, ChalSessionIssued),
	table.Go(ChalPasswordChangePending, ChalPasswordOkMFA, ChalMfaPending),
	table.Go(ChalPasswordChangePending, ChalPasswordOkChangeRequired, ChalPasswordChangePending),
	table.Refuse[ChalState, ChalEvent](ChalPasswordChangePending, ChalPasswordBad, "service.go:259-271"),
	table.Refuse[ChalState, ChalEvent](ChalPasswordChangePending, ChalMFAVerifyOk, "no mfa token held"),
	table.Refuse[ChalState, ChalEvent](ChalPasswordChangePending, ChalMFAVerifyBad, "ErrInvalidMFAToken"),
	table.Go(ChalPasswordChangePending, ChalChallengeExpires, ChalAnonymous),
	table.Go(ChalPasswordChangePending, ChalPasswordChangeOk, ChalSessionIssued),
	table.Go(ChalPasswordChangePending, ChalPasswordChangeBad, ChalPasswordChangePending),
	table.Go(ChalPasswordChangePending, ChalSecurityMutation, ChalAnonymous),
	table.Go(ChalPasswordChangePending, ChalServerRestart, ChalPasswordChangePending),
	// session_issued
	table.Go(ChalSessionIssued, ChalPasswordOkPlain, ChalSessionIssued),
	table.Go(ChalSessionIssued, ChalPasswordOkMFA, ChalMfaPending),
	table.Go(ChalSessionIssued, ChalPasswordOkChangeRequired, ChalPasswordChangePending),
	table.Refuse[ChalState, ChalEvent](ChalSessionIssued, ChalPasswordBad, "service.go:259-271"),
	table.Refuse[ChalState, ChalEvent](ChalSessionIssued, ChalMFAVerifyOk, "challenge already used"),
	table.Refuse[ChalState, ChalEvent](ChalSessionIssued, ChalMFAVerifyBad, "mfa.go:527-572"),
	table.Go(ChalSessionIssued, ChalChallengeExpires, ChalSessionIssued),
	table.Refuse[ChalState, ChalEvent](ChalSessionIssued, ChalPasswordChangeOk, "single use: after success password_change_required = false a"),
	table.Refuse[ChalState, ChalEvent](ChalSessionIssued, ChalPasswordChangeBad, "same"),
	table.Go(ChalSessionIssued, ChalSecurityMutation, ChalSessionIssued),
	table.Go(ChalSessionIssued, ChalServerRestart, ChalSessionIssued),
)
