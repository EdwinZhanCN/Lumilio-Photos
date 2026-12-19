package share

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine share-link (DESIGN 5.3): the cells of
// migration/design/machines/share-link.md, checked cell by cell by tabletest.Conform.

// State is a state of share-link; its text is the row label of the machine file.
type State string

// Event is an event of share-link; its text is the column of the machine file.
type Event string

// States of share-link. None is the instance before its insert, the source of
// Create only; Expired is derived (StateOf); deleted is the state of a token
// that resolves to no row.
const (
	None    State = "(none)"
	Active  State = "active"
	Expired State = "expired"
	Revoked State = "revoked"
	Deleted State = "deleted"
)

// Events of share-link.
const (
	OnPublicAccess   Event = "PublicAccess"
	OnRevoke         Event = "Revoke"
	OnExtend         Event = "Extend"
	OnUpdateSettings Event = "UpdateSettings"
	OnDelete         Event = "Delete"
	OnCreate         Event = "Create"
	OnTTLElapses     Event = "TTLElapses"
	OnServerRestart  Event = "ServerRestart"
	OnAssetPurged    Event = "AssetPurged"
	OnOwnerRemoved   Event = "OwnerRemoved"
)

var linkStates = []State{None, Active, Expired, Revoked, Deleted}
var linkEvents = []Event{OnPublicAccess, OnRevoke, OnExtend, OnUpdateSettings, OnDelete, OnCreate, OnTTLElapses, OnServerRestart, OnAssetPurged, OnOwnerRemoved}

// Table is migration/design/machines/share-link.md.
var Table = table.New("share-link", linkStates, linkEvents,
	// (none)
	table.Refuse[State, Event](None, OnPublicAccess, "ErrShareLinkNotFound"),
	table.Refuse[State, Event](None, OnRevoke, "ErrShareLinkNotFound"),
	table.Refuse[State, Event](None, OnExtend, "ErrShareLinkNotFound"),
	table.Refuse[State, Event](None, OnUpdateSettings, "ErrShareLinkNotFound"),
	table.Refuse[State, Event](None, OnDelete, "ErrShareLinkNotFound"),
	// active
	table.Go(Active, OnPublicAccess, Active),
	table.Go(Active, OnRevoke, Revoked),
	table.Go(Active, OnExtend, Active),
	table.Go(Active, OnUpdateSettings, Active),
	table.Refuse[State, Event](Active, OnDelete, "ErrShareLinkNotDeletable"),
	// expired
	table.Refuse[State, Event](Expired, OnPublicAccess, "ErrShareLinkNotFound"),
	table.Go(Expired, OnRevoke, Revoked),
	table.Go(Expired, OnExtend, Active),
	table.Go(Expired, OnUpdateSettings, Expired),
	table.Go(Expired, OnDelete, Deleted),
	// revoked
	table.Refuse[State, Event](Revoked, OnPublicAccess, "ErrShareLinkNotFound"),
	table.Go(Revoked, OnRevoke, Revoked),
	table.Go(Revoked, OnExtend, Revoked),
	table.Go(Revoked, OnUpdateSettings, Revoked),
	table.Go(Revoked, OnDelete, Deleted),
	// deleted
	table.Refuse[State, Event](Deleted, OnPublicAccess, "ErrShareLinkNotFound"),
	table.Refuse[State, Event](Deleted, OnRevoke, "ErrShareLinkNotFound"),
	table.Refuse[State, Event](Deleted, OnExtend, "ErrShareLinkNotFound"),
	table.Refuse[State, Event](Deleted, OnUpdateSettings, "ErrShareLinkNotFound"),
	table.Refuse[State, Event](Deleted, OnDelete, "ErrShareLinkNotFound"),
	// second table
	table.Go(None, OnCreate, Active),
	table.Go(None, OnTTLElapses, None),
	table.Go(None, OnServerRestart, None),
	table.Go(None, OnAssetPurged, None),
	table.Go(None, OnOwnerRemoved, None),
	table.Go(Active, OnCreate, Active),
	table.Go(Active, OnTTLElapses, Expired),
	table.Go(Active, OnServerRestart, Active),
	table.Go(Active, OnAssetPurged, Deleted, Active),
	table.Go(Active, OnOwnerRemoved, Deleted),
	table.Go(Expired, OnCreate, Expired),
	table.Go(Expired, OnTTLElapses, Expired),
	table.Go(Expired, OnServerRestart, Expired),
	table.Go(Expired, OnAssetPurged, Deleted, Expired),
	table.Go(Expired, OnOwnerRemoved, Deleted),
	table.Go(Revoked, OnCreate, Revoked),
	table.Go(Revoked, OnTTLElapses, Revoked),
	table.Go(Revoked, OnServerRestart, Revoked),
	table.Go(Revoked, OnAssetPurged, Deleted, Revoked),
	table.Go(Revoked, OnOwnerRemoved, Deleted),
	table.Go(Deleted, OnCreate, Deleted),
	table.Go(Deleted, OnTTLElapses, Deleted),
	table.Go(Deleted, OnServerRestart, Deleted),
	table.Go(Deleted, OnAssetPurged, Deleted),
	table.Go(Deleted, OnOwnerRemoved, Deleted),
)
