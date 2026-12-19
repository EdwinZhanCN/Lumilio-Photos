package agent

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine agent-ref (DESIGN 5.3): the cells of
// migration/design/machines/agent-ref.md, checked cell by cell by tabletest.Conform.

// RefState is a state of agent-ref; its text is the row label of the machine file.
type RefState string

// RefEvent is an event of agent-ref; its text is the column of the machine file.
type RefEvent string

// States of agent-ref.
const (
	RefAbsent  RefState = "absent"
	RefHot     RefState = "hot"
	RefCold    RefState = "cold"
	RefExpired RefState = "expired"
)

// Events of agent-ref.
const (
	RefOnCCreate            RefEvent = "C create"
	RefOnGGet               RefEvent = "G get"
	RefOnLList              RefEvent = "L list"
	RefOnVEvict             RefEvent = "V evict"
	RefOnYIdleTtl           RefEvent = "Y idle-ttl"
	RefOnMMembershipRevoked RefEvent = "M membership-revoked"
	RefOnRRelease           RefEvent = "R release"
	RefOnDDeleteScope       RefEvent = "D delete-scope"
	RefOnTTrim              RefEvent = "T trim"
	RefOnXExpiry            RefEvent = "X expiry"
	RefOnSSweep             RefEvent = "S sweep"
	RefOnUCascade           RefEvent = "U cascade"
	RefOnHRestart           RefEvent = "H restart"
	RefOnPPurgeExpired      RefEvent = "P purge-expired"
)

var refTableStates = []RefState{RefAbsent, RefHot, RefCold, RefExpired}
var refTableEvents = []RefEvent{RefOnCCreate, RefOnGGet, RefOnLList, RefOnVEvict, RefOnYIdleTtl, RefOnMMembershipRevoked, RefOnRRelease, RefOnDDeleteScope, RefOnTTrim, RefOnXExpiry, RefOnSSweep, RefOnUCascade, RefOnHRestart, RefOnPPurgeExpired}

// RefTable is migration/design/machines/agent-ref.md.
var RefTable = table.New("agent-ref", refTableStates, refTableEvents,
	// absent
	table.Go(RefAbsent, RefOnCCreate, RefHot),
	table.Refuse[RefState, RefEvent](RefAbsent, RefOnGGet, "no row -> `NotFound`"),
	table.Go(RefAbsent, RefOnLList, RefAbsent),
	table.Refuse[RefState, RefEvent](RefAbsent, RefOnVEvict, "nothing hot; loops over `sc.refs`"),
	table.Refuse[RefState, RefEvent](RefAbsent, RefOnYIdleTtl, "nothing hot"),
	table.Refuse[RefState, RefEvent](RefAbsent, RefOnMMembershipRevoked, "no ref"),
	table.Refuse[RefState, RefEvent](RefAbsent, RefOnRRelease, "UPDATE matches no row"),
	table.Go(RefAbsent, RefOnDDeleteScope, RefAbsent),
	table.Refuse[RefState, RefEvent](RefAbsent, RefOnTTrim, "no row"),
	table.Refuse[RefState, RefEvent](RefAbsent, RefOnXExpiry, "no row"),
	table.Refuse[RefState, RefEvent](RefAbsent, RefOnSSweep, "no row"),
	table.Go(RefAbsent, RefOnUCascade, RefAbsent),
	table.Go(RefAbsent, RefOnHRestart, RefAbsent),
	table.Go(RefAbsent, RefOnPPurgeExpired, RefAbsent),
	// hot
	table.Go(RefHot, RefOnCCreate, RefHot),
	table.Go(RefHot, RefOnGGet, RefHot),
	table.Go(RefHot, RefOnLList, RefHot),
	table.Go(RefHot, RefOnVEvict, RefCold),
	table.Go(RefHot, RefOnYIdleTtl, RefCold),
	table.Go(RefHot, RefOnMMembershipRevoked, RefCold),
	table.Go(RefHot, RefOnRRelease, RefHot),
	table.Go(RefHot, RefOnDDeleteScope, RefAbsent),
	table.Go(RefHot, RefOnTTrim, RefAbsent),
	table.Go(RefHot, RefOnXExpiry, RefExpired),
	table.Go(RefHot, RefOnSSweep, RefHot),
	table.Go(RefHot, RefOnUCascade, RefAbsent),
	table.Go(RefHot, RefOnHRestart, RefCold),
	table.Go(RefHot, RefOnPPurgeExpired, RefHot),
	// cold
	table.Go(RefCold, RefOnCCreate, RefHot),
	table.Go(RefCold, RefOnGGet, RefHot),
	table.Go(RefCold, RefOnLList, RefHot),
	table.Refuse[RefState, RefEvent](RefCold, RefOnVEvict, "not hot"),
	table.Refuse[RefState, RefEvent](RefCold, RefOnYIdleTtl, "not hot"),
	table.Go(RefCold, RefOnMMembershipRevoked, RefCold),
	table.Go(RefCold, RefOnRRelease, RefCold),
	table.Go(RefCold, RefOnDDeleteScope, RefAbsent),
	table.Go(RefCold, RefOnTTrim, RefAbsent),
	table.Go(RefCold, RefOnXExpiry, RefExpired),
	table.Go(RefCold, RefOnSSweep, RefCold),
	table.Go(RefCold, RefOnUCascade, RefAbsent),
	table.Go(RefCold, RefOnHRestart, RefCold),
	table.Go(RefCold, RefOnPPurgeExpired, RefCold),
	// expired
	table.Go(RefExpired, RefOnCCreate, RefExpired),
	table.Refuse[RefState, RefEvent](RefExpired, RefOnGGet, "`GetAgentRef` predicate hides it -> `NotFound`"),
	table.Refuse[RefState, RefEvent](RefExpired, RefOnLList, "`ListAgentRefs` same predicate"),
	table.Refuse[RefState, RefEvent](RefExpired, RefOnVEvict, "not hot"),
	table.Refuse[RefState, RefEvent](RefExpired, RefOnYIdleTtl, "not hot"),
	table.Refuse[RefState, RefEvent](RefExpired, RefOnMMembershipRevoked, "unreachable: `Get` fails first"),
	table.Go(RefExpired, RefOnRRelease, RefCold),
	table.Go(RefExpired, RefOnDDeleteScope, RefAbsent),
	table.Go(RefExpired, RefOnTTrim, RefAbsent),
	table.Go(RefExpired, RefOnXExpiry, RefExpired),
	table.Go(RefExpired, RefOnSSweep, RefAbsent),
	table.Go(RefExpired, RefOnUCascade, RefAbsent),
	table.Go(RefExpired, RefOnHRestart, RefExpired),
	table.Go(RefExpired, RefOnPPurgeExpired, RefAbsent),
)
