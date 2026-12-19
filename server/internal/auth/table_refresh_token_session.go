package auth

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine refresh-token-session (DESIGN 5.3): the cells of
// migration/design/machines/refresh-token-session.md, checked cell by cell by tabletest.Conform.

// TokState is a state of refresh-token-session; its text is the row label of the machine file.
type TokState string

// TokEvent is an event of refresh-token-session; its text is the column of the machine file.
type TokEvent string

// States of refresh-token-session.
const (
	TokNone    TokState = "(none)"
	TokActive  TokState = "active"
	TokExpired TokState = "expired"
	TokRevoked TokState = "revoked"
)

// Events of refresh-token-session.
const (
	TokRefresh              TokEvent = "Refresh"
	TokLogout               TokEvent = "Logout"
	TokRevokeAllForUser     TokEvent = "RevokeAllForUser"
	TokReplacedByNewSession TokEvent = "ReplacedByNewSession"
	TokUserDisabled         TokEvent = "UserDisabled"
	TokTTLElapses           TokEvent = "TTLElapses"
	TokServerRestart        TokEvent = "ServerRestart"
	TokIssue                TokEvent = "Issue"
)

var tokStates = []TokState{TokNone, TokActive, TokExpired, TokRevoked}
var tokEvents = []TokEvent{TokRefresh, TokLogout, TokRevokeAllForUser, TokReplacedByNewSession, TokUserDisabled, TokTTLElapses, TokServerRestart, TokIssue}

// TokTable is migration/design/machines/refresh-token-session.md.
var TokTable = table.New("refresh-token-session", tokStates, tokEvents,
	// (none)
	table.Refuse[TokState, TokEvent](TokNone, TokRefresh, "ErrTokenNotFound: no row has the token"),
	table.Refuse[TokState, TokEvent](TokNone, TokLogout, "ErrTokenNotFound: no row has the token; ignored"),
	table.Go(TokNone, TokRevokeAllForUser, TokNone),
	table.Refuse[TokState, TokEvent](TokNone, TokReplacedByNewSession, "ErrTokenNotFound: the previous cookie names no row; ignored"),
	table.Go(TokNone, TokUserDisabled, TokNone),
	table.Go(TokNone, TokTTLElapses, TokNone),
	table.Go(TokNone, TokServerRestart, TokNone),
	table.Go(TokNone, TokIssue, TokActive),
	// active
	table.Go(TokActive, TokRefresh, TokRevoked),
	table.Go(TokActive, TokLogout, TokRevoked),
	table.Go(TokActive, TokRevokeAllForUser, TokRevoked),
	table.Go(TokActive, TokReplacedByNewSession, TokRevoked),
	table.Go(TokActive, TokUserDisabled, TokActive),
	table.Go(TokActive, TokTTLElapses, TokExpired),
	table.Go(TokActive, TokServerRestart, TokActive),
	table.Go(TokActive, TokIssue, TokActive),
	// expired
	table.Go(TokExpired, TokRefresh, TokRevoked),
	table.Go(TokExpired, TokLogout, TokRevoked),
	table.Go(TokExpired, TokRevokeAllForUser, TokRevoked),
	table.Go(TokExpired, TokReplacedByNewSession, TokRevoked),
	table.Go(TokExpired, TokUserDisabled, TokExpired),
	table.Go(TokExpired, TokTTLElapses, TokExpired),
	table.Go(TokExpired, TokServerRestart, TokExpired),
	table.Go(TokExpired, TokIssue, TokExpired),
	// revoked
	table.Go(TokRevoked, TokRefresh, TokRevoked),
	table.Go(TokRevoked, TokLogout, TokRevoked),
	table.Go(TokRevoked, TokRevokeAllForUser, TokRevoked),
	table.Refuse[TokState, TokEvent](TokRevoked, TokReplacedByNewSession, "ErrTokenNotFound ignored"),
	table.Go(TokRevoked, TokUserDisabled, TokRevoked),
	table.Go(TokRevoked, TokTTLElapses, TokRevoked),
	table.Go(TokRevoked, TokServerRestart, TokRevoked),
	table.Go(TokRevoked, TokIssue, TokRevoked),
)
