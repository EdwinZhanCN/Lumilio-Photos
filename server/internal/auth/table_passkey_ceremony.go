package auth

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine passkey-ceremony (DESIGN 5.3): the cells of
// migration/design/machines/passkey-ceremony.md, checked cell by cell by tabletest.Conform.

// PkState is a state of passkey-ceremony; its text is the row label of the machine file.
type PkState string

// PkEvent is an event of passkey-ceremony; its text is the column of the machine file.
type PkEvent string

// States of passkey-ceremony.
const (
	PkIdle            PkState = "idle"
	PkLoginChallenge  PkState = "login_challenge"
	PkEnrollChallenge PkState = "enroll_challenge"
	PkCompleted       PkState = "completed"
)

// Events of passkey-ceremony.
const (
	PkBeginLogin       PkEvent = "BeginLogin"
	PkVerifyLoginOk    PkEvent = "VerifyLoginOk"
	PkVerifyLoginBad   PkEvent = "VerifyLoginBad"
	PkBeginEnroll      PkEvent = "BeginEnroll"
	PkVerifyEnrollOk   PkEvent = "VerifyEnrollOk"
	PkVerifyEnrollBad  PkEvent = "VerifyEnrollBad"
	PkChallengeExpires PkEvent = "ChallengeExpires"
	PkAuthVersionBump  PkEvent = "AuthVersionBump"
	PkServerRestart    PkEvent = "ServerRestart"
)

var pkStates = []PkState{PkIdle, PkLoginChallenge, PkEnrollChallenge, PkCompleted}
var pkEvents = []PkEvent{PkBeginLogin, PkVerifyLoginOk, PkVerifyLoginBad, PkBeginEnroll, PkVerifyEnrollOk, PkVerifyEnrollBad, PkChallengeExpires, PkAuthVersionBump, PkServerRestart}

// PkTable is migration/design/machines/passkey-ceremony.md.
var PkTable = table.New("passkey-ceremony", pkStates, pkEvents,
	// idle
	table.Go(PkIdle, PkBeginLogin, PkLoginChallenge).OrRefuse("ErrPasskeyNotConfigured"),
	table.Refuse[PkState, PkEvent](PkIdle, PkVerifyLoginOk, "ErrInvalidPasskeyChallenge: no token"),
	table.Refuse[PkState, PkEvent](PkIdle, PkVerifyLoginBad, "ErrInvalidPasskeyChallenge"),
	table.Go(PkIdle, PkBeginEnroll, PkEnrollChallenge).OrRefuse("ErrUserNotFound ; ErrTOTPRequiredForPasskey ; ErrPasskeyNotConfigured"),
	table.Refuse[PkState, PkEvent](PkIdle, PkVerifyEnrollOk, "ErrInvalidPasskeyChallenge"),
	table.Refuse[PkState, PkEvent](PkIdle, PkVerifyEnrollBad, "ErrInvalidPasskeyChallenge"),
	table.Go(PkIdle, PkChallengeExpires, PkIdle),
	table.Go(PkIdle, PkAuthVersionBump, PkIdle),
	table.Go(PkIdle, PkServerRestart, PkIdle),
	// login_challenge
	table.Go(PkLoginChallenge, PkBeginLogin, PkLoginChallenge).OrRefuse("ErrPasskeyNotConfigured"),
	table.Go(PkLoginChallenge, PkVerifyLoginOk, PkCompleted).OrRefuse("challenge already used ; auth/rate-limited"),
	table.Go(PkLoginChallenge, PkVerifyLoginBad, PkLoginChallenge),
	table.Go(PkLoginChallenge, PkBeginEnroll, PkEnrollChallenge).OrRefuse("ErrUserNotFound ; ErrTOTPRequiredForPasskey ; ErrPasskeyNotConfigured"),
	table.Refuse[PkState, PkEvent](PkLoginChallenge, PkVerifyEnrollOk, "ErrInvalidPasskeyChallenge: claims.Purpose != expectedPurpos"),
	table.Refuse[PkState, PkEvent](PkLoginChallenge, PkVerifyEnrollBad, "purpose mismatch"),
	table.Go(PkLoginChallenge, PkChallengeExpires, PkIdle),
	table.Go(PkLoginChallenge, PkAuthVersionBump, PkIdle),
	table.Go(PkLoginChallenge, PkServerRestart, PkLoginChallenge),
	// enroll_challenge
	table.Go(PkEnrollChallenge, PkBeginLogin, PkLoginChallenge).OrRefuse("ErrPasskeyNotConfigured"),
	table.Refuse[PkState, PkEvent](PkEnrollChallenge, PkVerifyLoginOk, "ErrInvalidPasskeyChallenge: purpose mismatch"),
	table.Refuse[PkState, PkEvent](PkEnrollChallenge, PkVerifyLoginBad, "purpose mismatch"),
	table.Go(PkEnrollChallenge, PkBeginEnroll, PkEnrollChallenge).OrRefuse("ErrUserNotFound ; ErrTOTPRequiredForPasskey ; ErrPasskeyNotConfigured"),
	table.Go(PkEnrollChallenge, PkVerifyEnrollOk, PkCompleted),
	table.Go(PkEnrollChallenge, PkVerifyEnrollBad, PkEnrollChallenge),
	table.Go(PkEnrollChallenge, PkChallengeExpires, PkIdle),
	table.Go(PkEnrollChallenge, PkAuthVersionBump, PkIdle),
	table.Go(PkEnrollChallenge, PkServerRestart, PkEnrollChallenge),
	// completed
	table.Go(PkCompleted, PkBeginLogin, PkLoginChallenge).OrRefuse("ErrPasskeyNotConfigured"),
	table.Refuse[PkState, PkEvent](PkCompleted, PkVerifyLoginOk, "challenge already used"),
	table.Go(PkCompleted, PkVerifyLoginBad, PkCompleted),
	table.Go(PkCompleted, PkBeginEnroll, PkEnrollChallenge).OrRefuse("ErrUserNotFound ; ErrTOTPRequiredForPasskey ; ErrPasskeyNotConfigured"),
	table.Refuse[PkState, PkEvent](PkCompleted, PkVerifyEnrollOk, "ErrInvalidPasskeyChallenge: AuthVersion moved by the first e"),
	table.Go(PkCompleted, PkVerifyEnrollBad, PkCompleted),
	table.Go(PkCompleted, PkChallengeExpires, PkCompleted),
	table.Go(PkCompleted, PkAuthVersionBump, PkCompleted),
	table.Go(PkCompleted, PkServerRestart, PkCompleted),
)
