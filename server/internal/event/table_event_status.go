package event

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine event-status (DESIGN 5.3): the cells of
// migration/design/machines/event-status.md, checked cell by cell by tabletest.Conform.

// StatusState is a state of event-status; its text is the row label of the machine file.
type StatusState string

// StatusEvent is an event of event-status; its text is the column of the machine file.
type StatusEvent string

// States of event-status.
const (
	StatusAbsent     StatusState = "Absent"
	StatusActive     StatusState = "active"
	StatusRedirected StatusState = "redirected"
	StatusRetired    StatusState = "retired"
)

// Events of event-status.
const (
	StatusOnPublishAssign      StatusEvent = "publish-assign"
	StatusOnPublishRetire      StatusEvent = "publish-retire"
	StatusOnPublishRedirect    StatusEvent = "publish-redirect"
	StatusOnRestart            StatusEvent = "restart"
	StatusOnMergeSurvivor      StatusEvent = "merge-survivor"
	StatusOnMergeSource        StatusEvent = "merge-source"
	StatusOnSplitSource        StatusEvent = "split-source"
	StatusOnSplitCreate        StatusEvent = "split-create"
	StatusOnPatchUserState     StatusEvent = "patch-user-state"
	StatusOnAddMembers         StatusEvent = "add-members"
	StatusOnRemoveMember       StatusEvent = "remove-member"
	StatusOnMemberMediaDeleted StatusEvent = "member-media-deleted"
	StatusOnShare              StatusEvent = "share"
	StatusOnRead               StatusEvent = "read"
	StatusOnOwnerDeleted       StatusEvent = "owner-deleted"
	StatusOnTimeout            StatusEvent = "timeout"
)

// The refusals the resolution and the routes decide after the row's read, from
// facts no state carries (the Event's members, the request), in the old order
// (amendment 545). A cell lists its refusals joined by " ; ", first to last;
// stepRefusal names one of them. Each is the start of the machine file's
// refused(...) text in every cell that lists it, "->" written "-"
// (TestAmendment545Cells).
const (
	statusNoMemberRefusal          = "ErrNotFound - 404: the Event holds no member of kind photo, video or live_photo"
	statusTargetNoMemberRefusal    = "ErrNotFound - 404: the redirect's target is not active or holds no member of kind photo, video or live_photo"
	statusRepositoryInvalidRefusal = "repository_id not a UUID - 400"
	statusRepositoryMissRefusal    = "ErrNotFound - 404: GET /events/{id} with a repository_id in which"
	statusBlankTitleRefusal        = "blank title - 400"
	statusCoverInvalidRefusal      = "cover not a UUID - 400"
)

var statusTableStates = []StatusState{StatusAbsent, StatusActive, StatusRedirected, StatusRetired}
var statusTableEvents = []StatusEvent{StatusOnPublishAssign, StatusOnPublishRetire, StatusOnPublishRedirect, StatusOnRestart, StatusOnMergeSurvivor, StatusOnMergeSource, StatusOnSplitSource, StatusOnSplitCreate, StatusOnPatchUserState, StatusOnAddMembers, StatusOnRemoveMember, StatusOnMemberMediaDeleted, StatusOnShare, StatusOnRead, StatusOnOwnerDeleted, StatusOnTimeout}

// StatusTable is migration/design/machines/event-status.md.
var StatusTable = table.New("event-status", statusTableStates, statusTableEvents,
	// Absent
	table.Go(StatusAbsent, StatusOnPublishAssign, StatusActive),
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnPublishRetire, "no row"),
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnPublishRedirect, "no row"),
	table.Go(StatusAbsent, StatusOnRestart, StatusAbsent),
	// active
	table.Go(StatusActive, StatusOnPublishAssign, StatusActive),
	table.Go(StatusActive, StatusOnPublishRetire, StatusRetired),
	table.Go(StatusActive, StatusOnPublishRedirect, StatusRedirected),
	table.Go(StatusActive, StatusOnRestart, StatusActive),
	// redirected
	table.Go(StatusRedirected, StatusOnPublishAssign, StatusActive),
	table.Refuse[StatusState, StatusEvent](StatusRedirected, StatusOnPublishRetire, "no active row matches"),
	table.Refuse[StatusState, StatusEvent](StatusRedirected, StatusOnPublishRedirect, "not-applicable"),
	table.Go(StatusRedirected, StatusOnRestart, StatusRedirected),
	// retired
	table.Go(StatusRetired, StatusOnPublishAssign, StatusActive),
	table.Refuse[StatusState, StatusEvent](StatusRetired, StatusOnPublishRetire, "no active row matches"),
	table.Go(StatusRetired, StatusOnPublishRedirect, StatusRedirected),
	table.Go(StatusRetired, StatusOnRestart, StatusRetired),
	// Absent
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnMergeSurvivor, "ErrNotFound - HTTP 404"),
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnMergeSource, "ErrNotFound - 404"),
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnSplitSource, "ErrConstraintConflict - 409"),
	table.Go(StatusAbsent, StatusOnSplitCreate, StatusActive),
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnPatchUserState, "ErrNotFound - 404"),
	// active
	table.Go(StatusActive, StatusOnMergeSurvivor, StatusActive),
	table.Go(StatusActive, StatusOnMergeSource, StatusRedirected),
	table.Go(StatusActive, StatusOnSplitSource, StatusActive),
	table.Refuse[StatusState, StatusEvent](StatusActive, StatusOnSplitCreate, "PRIMARY KEY events.event_id"),
	table.Go(StatusActive, StatusOnPatchUserState, StatusActive).OrRefuse(statusNoMemberRefusal+" ; "+statusBlankTitleRefusal+" ; "+statusCoverInvalidRefusal),
	// redirected
	table.Refuse[StatusState, StatusEvent](StatusRedirected, StatusOnMergeSurvivor, "the active-target trigger refuses"),
	table.Refuse[StatusState, StatusEvent](StatusRedirected, StatusOnMergeSource, "PRIMARY KEY event_redirects.old_event_id"),
	table.Refuse[StatusState, StatusEvent](StatusRedirected, StatusOnSplitSource, "ErrConstraintConflict - 409"),
	table.Refuse[StatusState, StatusEvent](StatusRedirected, StatusOnSplitCreate, "PRIMARY KEY events.event_id"),
	table.Refuse[StatusState, StatusEvent](StatusRedirected, StatusOnPatchUserState, "ErrNotFound - 404"),
	// retired
	table.Refuse[StatusState, StatusEvent](StatusRetired, StatusOnMergeSurvivor, "no members to move"),
	table.Go(StatusRetired, StatusOnMergeSource, StatusRedirected),
	table.Refuse[StatusState, StatusEvent](StatusRetired, StatusOnSplitSource, "ErrConstraintConflict - 409"),
	table.Refuse[StatusState, StatusEvent](StatusRetired, StatusOnSplitCreate, "PRIMARY KEY events.event_id"),
	table.Refuse[StatusState, StatusEvent](StatusRetired, StatusOnPatchUserState, "ErrNotFound - 404"),
	// Absent
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnAddMembers, "ErrNotFound - 404"),
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnRemoveMember, "ErrWouldBeEmpty - 409"),
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnMemberMediaDeleted, "no membership rows exist"),
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnShare, "ErrNotFound - 404"),
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnRead, "ErrNotFound - 404"),
	table.Refuse[StatusState, StatusEvent](StatusAbsent, StatusOnOwnerDeleted, "no row"),
	// active
	table.Go(StatusActive, StatusOnAddMembers, StatusActive),
	table.Go(StatusActive, StatusOnRemoveMember, StatusActive),
	table.Go(StatusActive, StatusOnMemberMediaDeleted, StatusActive),
	table.Go(StatusActive, StatusOnShare, StatusActive).OrRefuse(statusNoMemberRefusal),
	table.Go(StatusActive, StatusOnRead, StatusActive).OrRefuse(statusNoMemberRefusal+" ; "+statusRepositoryInvalidRefusal+" ; "+statusRepositoryMissRefusal),
	table.Go(StatusActive, StatusOnOwnerDeleted, StatusAbsent),
	// redirected
	table.Refuse[StatusState, StatusEvent](StatusRedirected, StatusOnAddMembers, "ErrNotFound - 404"),
	table.Refuse[StatusState, StatusEvent](StatusRedirected, StatusOnRemoveMember, "ErrWouldBeEmpty - 409"),
	table.Refuse[StatusState, StatusEvent](StatusRedirected, StatusOnMemberMediaDeleted, "redirected events hold no member rows"),
	table.Go(StatusRedirected, StatusOnShare, StatusRedirected).OrRefuse(statusTargetNoMemberRefusal),
	table.Go(StatusRedirected, StatusOnRead, StatusRedirected).OrRefuse(statusTargetNoMemberRefusal+" ; "+statusRepositoryInvalidRefusal+" ; "+statusRepositoryMissRefusal),
	table.Go(StatusRedirected, StatusOnOwnerDeleted, StatusAbsent),
	// retired
	table.Refuse[StatusState, StatusEvent](StatusRetired, StatusOnAddMembers, "ErrNotFound - 404"),
	table.Refuse[StatusState, StatusEvent](StatusRetired, StatusOnRemoveMember, "ErrWouldBeEmpty - 409"),
	table.Refuse[StatusState, StatusEvent](StatusRetired, StatusOnMemberMediaDeleted, "retired events hold no member rows"),
	table.Refuse[StatusState, StatusEvent](StatusRetired, StatusOnShare, "ErrNotFound - 404"),
	table.Refuse[StatusState, StatusEvent](StatusRetired, StatusOnRead, "ErrNotFound - 404"),
	table.Go(StatusRetired, StatusOnOwnerDeleted, StatusAbsent),
	// Absent
	table.Go(StatusAbsent, StatusOnTimeout, StatusAbsent),
	// active
	table.Go(StatusActive, StatusOnTimeout, StatusActive),
	// redirected
	table.Go(StatusRedirected, StatusOnTimeout, StatusRedirected),
	// retired
	table.Go(StatusRetired, StatusOnTimeout, StatusRetired),
)
