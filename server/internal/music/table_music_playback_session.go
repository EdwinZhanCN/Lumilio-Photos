package music

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine music-playback-session (DESIGN 5.3): the cells of
// migration/design/machines/music-playback-session.md, checked cell by cell by tabletest.Conform.

// SessionState is a state of music-playback-session; its text is the row label of the machine file.
type SessionState string

// SessionEvent is an event of music-playback-session; its text is the column of the machine file.
type SessionEvent string

// States of music-playback-session.
const (
	SessionNone    SessionState = "(none)"
	SessionActive  SessionState = "active"
	SessionLapsed  SessionState = "lapsed"
	SessionExpired SessionState = "expired"
	SessionDeleted SessionState = "deleted"
)

// Events of music-playback-session.
const (
	SessionOnListEntries   SessionEvent = "ListEntries"
	SessionOnExpireRequest SessionEvent = "ExpireRequest"
	SessionOnTTLElapses    SessionEvent = "TTLElapses"
	SessionOnCreateAnother SessionEvent = "CreateAnother"
	SessionOnServerRestart SessionEvent = "ServerRestart"
	SessionOnOwnerRemoved  SessionEvent = "OwnerRemoved"
)

var sessionTableStates = []SessionState{SessionNone, SessionActive, SessionLapsed, SessionExpired, SessionDeleted}
var sessionTableEvents = []SessionEvent{SessionOnListEntries, SessionOnExpireRequest, SessionOnTTLElapses, SessionOnCreateAnother, SessionOnServerRestart, SessionOnOwnerRemoved}

// SessionTable is migration/design/machines/music-playback-session.md.
var SessionTable = table.New("music-playback-session", sessionTableStates, sessionTableEvents,
	// (none): no session of the owner has the id (amendment 537)
	table.Refuse[SessionState, SessionEvent](SessionNone, SessionOnListEntries, "ErrNotFound -> 404: no session of the owner has the id"),
	table.Refuse[SessionState, SessionEvent](SessionNone, SessionOnExpireRequest, "ErrNotFound -> 404"),
	table.Go(SessionNone, SessionOnTTLElapses, SessionNone),
	table.Go(SessionNone, SessionOnCreateAnother, SessionActive),
	table.Go(SessionNone, SessionOnServerRestart, SessionNone),
	table.Go(SessionNone, SessionOnOwnerRemoved, SessionNone),
	// active
	table.Go(SessionActive, SessionOnListEntries, SessionActive),
	table.Go(SessionActive, SessionOnExpireRequest, SessionExpired),
	table.Go(SessionActive, SessionOnTTLElapses, SessionLapsed),
	table.Go(SessionActive, SessionOnCreateAnother, SessionActive),
	table.Go(SessionActive, SessionOnServerRestart, SessionActive),
	table.Delete[SessionState, SessionEvent](SessionActive, SessionOnOwnerRemoved),
	// lapsed
	table.Refuse[SessionState, SessionEvent](SessionLapsed, SessionOnListEntries, "ErrPlaybackExpired"),
	table.Go(SessionLapsed, SessionOnExpireRequest, SessionExpired),
	table.Go(SessionLapsed, SessionOnTTLElapses, SessionLapsed),
	table.Go(SessionLapsed, SessionOnCreateAnother, SessionLapsed),
	table.Go(SessionLapsed, SessionOnServerRestart, SessionLapsed),
	table.Delete[SessionState, SessionEvent](SessionLapsed, SessionOnOwnerRemoved),
	// expired
	table.Refuse[SessionState, SessionEvent](SessionExpired, SessionOnListEntries, "ErrPlaybackExpired"),
	table.Go(SessionExpired, SessionOnExpireRequest, SessionExpired),
	table.Go(SessionExpired, SessionOnTTLElapses, SessionExpired),
	table.Go(SessionExpired, SessionOnCreateAnother, SessionExpired),
	table.Go(SessionExpired, SessionOnServerRestart, SessionExpired),
	table.Delete[SessionState, SessionEvent](SessionExpired, SessionOnOwnerRemoved),
	// deleted
	table.Refuse[SessionState, SessionEvent](SessionDeleted, SessionOnListEntries, "ErrPlaybackExpired"),
	table.Go(SessionDeleted, SessionOnExpireRequest, SessionExpired),
	table.Go(SessionDeleted, SessionOnTTLElapses, SessionDeleted),
	table.Go(SessionDeleted, SessionOnCreateAnother, SessionDeleted),
	table.Go(SessionDeleted, SessionOnServerRestart, SessionDeleted),
	table.Delete[SessionState, SessionEvent](SessionDeleted, SessionOnOwnerRemoved),
)
