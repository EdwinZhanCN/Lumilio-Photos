package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Events is the only writer of events, event_media_items, event_redirects and
// event_constraints: machine event-status. The integrity refusals of the old
// triggers run in every write path (INV-24): a membership is written only
// after event.DecideMembership, a cover after event.DecideCover, an event
// leaves active only after event.DecideLeaveActive, and a redirect row is
// written only after event.DecideRedirect.
type Events struct{}

// Get reads an event of the owner in any status; nil is no such event.
func (Events) Get(scope owner.Scope, user owner.UserID, ev id.ID) db.Read[*event.Event] {
	return func(q db.Query) (*event.Event, error) {
		if err := checkOwner(scope, user); err != nil {
			return nil, err
		}
		e, found, err := eventRow(q, user, ev)
		if err != nil || !found {
			return nil, err
		}
		return &e, nil
	}
}

// Members lists the members of an event in order.
func (Events) Members(scope owner.Scope, user owner.UserID, ev id.ID) db.Read[[]event.Member] {
	return func(q db.Query) ([]event.Member, error) {
		if err := checkOwner(scope, user); err != nil {
			return nil, err
		}
		rows, err := members(q, membersParams{EventID: idParam(ev), OwnerID: int64(user)})
		if err != nil {
			return nil, err
		}
		var out []event.Member
		for _, r := range rows {
			var m event.Member
			if m.Event, err = parseID(r.EventID); err != nil {
				return nil, err
			}
			if m.Media, err = parseID(r.MediaItemID); err != nil {
				return nil, err
			}
			if m.DerivationRun, err = parseOptID(r.DerivationRunID); err != nil {
				return nil, err
			}
			m.Position, m.Source, m.Evidence, m.CreatedAt = int(r.Position), event.MemberSource(r.Source), r.Evidence, timeOf(r.CreatedAt)
			out = append(out, m)
		}
		return out, nil
	}
}

// Resolved is the event a request for an id lands on.
type Resolved struct {
	// Event is the active event: the one asked for, or the target of its redirect.
	Event id.ID
	// From is the redirected event that was asked for, the zero id when the
	// event asked for is itself active.
	From id.ID
	// Repository is the repository_id of a read, parsed; the zero id when the
	// read named none.
	Repository id.ID
}

// Lookup is what a resolving route asks of an id: the column of event-status
// it steps, event.StatusOnRead (GET /events/{id}, /relations) or
// event.StatusOnShare (the Event share), and for GET /events/{id} the
// repository_id as sent ("" none; a share takes none).
type Lookup struct {
	On         event.StatusEvent
	Repository string
}

// Resolve follows at most one redirect (INV-24) from an event of the owner to
// an active event, and steps the cell of the row asked for (legacy:
// resolver.go:134-218): every refusal is the cell's, in the old order
// (amendment 545). An event that is absent or retired, an active one with no
// member of kind photo, video or live_photo, or a redirected one whose target
// is not active or holds none, is event.ErrNotFound; for a read, then, a
// repository_id that is not a UUID is event.ErrRepositoryInvalid and one in
// which the Event holds no displayable member event.ErrNotFound. Nothing is
// written.
func (Events) Resolve(scope owner.Scope, user owner.UserID, ev id.ID, l Lookup) db.Read[Resolved] {
	return func(q db.Query) (Resolved, error) {
		if err := checkOwner(scope, user); err != nil {
			return Resolved{}, err
		}
		if l.On != event.StatusOnRead && (l.On != event.StatusOnShare || l.Repository != "") {
			return Resolved{}, fmt.Errorf("%w: resolve on %q with repository %q", event.ErrTarget, l.On, l.Repository)
		}
		st, err := statusOf(q, user, ev)
		if err != nil {
			return Resolved{}, err
		}
		target, ok, err := resolution(q, user, ev, st)
		if err != nil {
			return Resolved{}, err
		}
		res := Resolved{Event: target}
		if st == event.StatusRedirected {
			res.From = ev
		}
		if l.On == event.StatusOnShare {
			return res, event.DecideShare(st, ok)
		}
		f := event.ReadFacts{Visible: ok, Repository: l.Repository}
		if repo, given, perr := event.RepositoryParam(l.Repository); perr == nil && given && ok {
			_, err := hasMemberInRepository(q, hasMemberInRepositoryParams{
				EventID: idParam(target), OwnerID: int64(user), RepositoryID: idParam(repo),
			})
			if f.InRepository, err = present(err); err != nil {
				return Resolved{}, err
			}
		}
		if res.Repository, err = event.DecideRead(st, f); err != nil {
			return Resolved{}, err
		}
		return res, nil
	}
}

// resolution is where the row of status st lands and whether it is visible
// there (legacy: resolver.go:139-143, :160-167, :198-204): an active row is
// its own target, visible when it holds a member of an eligible kind; a
// redirected row's target is its one hop, visible when that is active and
// holds one. An absent or retired row, or a redirect with no row, lands
// nowhere. Deciding is the cell's (event.DecideRead, DecideShare,
// DecidePatchUserState).
func resolution(q db.Query, user owner.UserID, ev id.ID, st event.StatusState) (target id.ID, visible bool, err error) {
	switch st {
	case event.StatusActive:
		ok, err := hasVisible(q, user, ev)
		return ev, ok, err
	case event.StatusRedirected:
		to, err := redirectTarget(q, redirectTargetParams{OldEventID: idParam(ev), OwnerID: int64(user)})
		if noRows(err) {
			return id.ID{}, false, nil
		}
		if err != nil {
			return id.ID{}, false, err
		}
		if target, err = parseID(to.NewEventID); err != nil {
			return id.ID{}, false, err
		}
		ts, err := statusOf(q, user, target)
		if err != nil || ts != event.StatusActive {
			return target, false, err
		}
		ok, err := hasVisible(q, user, target)
		return target, ok, err
	case event.StatusAbsent, event.StatusRetired:
	}
	return id.ID{}, false, nil
}

// hasVisible is whether the event holds a member of an eligible kind
// (legacy: resolver.go:165-167, :202-204, HAVING count > 0).
func hasVisible(q db.Query, user owner.UserID, ev id.ID) (bool, error) {
	_, err := hasVisibleMember(q, hasVisibleMemberParams{EventID: idParam(ev), OwnerID: int64(user)})
	return present(err)
}

// RedirectOf reads the redirect row of an old event; nil is none.
func (Events) RedirectOf(scope owner.Scope, user owner.UserID, old id.ID) db.Read[*event.Redirect] {
	return func(q db.Query) (*event.Redirect, error) {
		if err := checkOwner(scope, user); err != nil {
			return nil, err
		}
		row, err := redirectOf(q, redirectOfParams{OldEventID: idParam(old), OwnerID: int64(user)})
		if noRows(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		r := event.Redirect{Reason: row.Reason, CreatedAt: timeOf(row.CreatedAt)}
		if r.Old, err = parseID(row.OldEventID); err != nil {
			return nil, err
		}
		if r.New, err = parseID(row.NewEventID); err != nil {
			return nil, err
		}
		return &r, nil
	}
}

// Constraints lists the owner's corrections, oldest first (the projection's
// input, legacy: loadConstraints).
func (Events) Constraints(scope owner.Scope, user owner.UserID) db.Read[[]event.Constraint] {
	return func(q db.Query) ([]event.Constraint, error) {
		if err := checkOwner(scope, user); err != nil {
			return nil, err
		}
		rows, err := constraints(q, constraintsParams{OwnerID: int64(user)})
		if err != nil {
			return nil, err
		}
		var out []event.Constraint
		for _, r := range rows {
			var c event.Constraint
			if c.ID, err = parseID(r.ConstraintID); err != nil {
				return nil, err
			}
			c.Kind = event.ConstraintKind(r.Kind)
			if c.Event, err = parseOptID(r.EventID); err != nil {
				return nil, err
			}
			if c.Left, err = parseID(r.LeftMediaItemID); err != nil {
				return nil, err
			}
			if c.Right, err = parseOptID(r.RightMediaItemID); err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, nil
	}
}

// mapMissing turns the refusal of a status cell for an absent event into
// ErrNotFound and keeps every other refusal as it is.
func mapMissing(from event.StatusState, err error) error {
	if err != nil && from == event.StatusAbsent {
		return fmt.Errorf("%w: %w", event.ErrNotFound, err)
	}
	return err
}

// leaveActive moves an active event to to (redirected or retired) after the
// integrity refusal: it holds no member and no cover (event_redirect_requires_empty).
func leaveActive(tx db.Tx, user owner.UserID, ev id.ID, via event.StatusEvent, to event.StatusState) error {
	cur, err := statusOf(tx, user, ev)
	if err != nil {
		return err
	}
	if _, err := event.DecideStatus(cur, via, to); err != nil {
		return mapMissing(cur, err)
	}
	{
		n, err := memberCount(tx, user, ev)
		if err != nil {
			return err
		}
		covers, err := countCovers(tx, countCoversParams{EventID: idParam(ev), OwnerID: int64(user)})
		if err != nil {
			return err
		}
		if err := event.DecideLeaveActive(n, covers.Count > 0); err != nil {
			return err
		}
	}
	err = setEventStatus(tx, setEventStatusParams{EventID: idParam(ev), OwnerID: int64(user), Status: string(to), UpdatedAt: micros(tx.Now())})
	if err != nil {
		return fmt.Errorf("update event status: %w", err)
	}
	return nil
}

// redirect writes the redirect row old -> to after event.DecideRedirect,
// without touching any other row (INV-24: a redirect is one hop).
func redirect(tx db.Tx, user owner.UserID, old, to id.ID, reason string) error {
	end := func(ev id.ID) (event.RedirectEnd, error) {
		st, err := statusOf(tx, user, ev)
		if err != nil {
			return event.RedirectEnd{}, err
		}
		e := event.RedirectEnd{Event: ev, Owner: user, Status: st}
		_, err = isRedirected(tx, isRedirectedParams{OldEventID: idParam(ev)})
		e.Redirected, err = present(err)
		return e, err
	}
	oe, err := end(old)
	if err != nil {
		return err
	}
	te, err := end(to)
	if err != nil {
		return err
	}
	if err := event.DecideRedirect(oe, te); err != nil {
		return err
	}
	err = writeRedirect(tx, writeRedirectParams{OldEventID: idParam(old), OwnerID: int64(user), NewEventID: idParam(to), Reason: reason, CreatedAt: micros(tx.Now())})
	if err != nil {
		return fmt.Errorf("insert event redirect: %w", err)
	}
	return nil
}

// addMember writes one membership after event.DecideMembership.
func addMember(tx db.Tx, user owner.UserID, ev, media id.ID, position int, source event.MemberSource, evidence string, run id.ID) error {
	st, err := statusOf(tx, user, ev)
	if err != nil {
		return err
	}
	if err := event.DecideMembership(st); err != nil {
		return err
	}
	// INV-21: audio never influences events; a media item that is not the
	// owner's is no member either (the composite key refuses it as well).
	kind, err := kindOf(tx, user, media)
	if err != nil {
		if noRows(err) {
			return fmt.Errorf("%w: media item %s of the owner", event.ErrNotFound, media)
		}
		return err
	}
	if !event.Eligible(kind) {
		return fmt.Errorf("%w: media item %s is %s", event.ErrInvalid, media, kind)
	}
	if evidence == "" {
		evidence = "{}"
	}
	err = insertMember(tx, insertMemberParams{
		EventID: idParam(ev), OwnerID: int64(user), MediaItemID: idParam(media), Position: int64(position),
		Source: string(source), Evidence: evidence, DerivationRunID: optID(run), CreatedAt: micros(tx.Now()),
	})
	if err != nil {
		return fmt.Errorf("insert event member: %w", err)
	}
	return nil
}

// writeCovers writes the covers of an active event after event.DecideCover:
// each is a member of it.
func writeCovers(tx db.Tx, user owner.UserID, ev, generated, override id.ID) error {
	st, err := statusOf(tx, user, ev)
	if err != nil {
		return err
	}
	ms, err := membersOf(tx, user, ev)
	if err != nil {
		return err
	}
	set := memberSet(ms)
	for _, c := range []id.ID{generated, override} {
		if err := event.DecideCover(st, c, set); err != nil {
			return err
		}
	}
	err = setCovers(tx, setCoversParams{
		EventID: idParam(ev), OwnerID: int64(user), GeneratedCoverMediaItemID: optID(generated),
		CoverOverrideMediaItemID: optID(override), UpdatedAt: micros(tx.Now()),
	})
	if err != nil {
		return fmt.Errorf("write event covers: %w", err)
	}
	return nil
}

// Published is what a publish wrote.
type Published struct {
	Events, Members, Retired, Redirected int
}

// PublishedEvent is one event of a publication: a segment of the projection
// with the identity the reconciliation assigned it.
type PublishedEvent struct {
	ID            id.ID
	Start, End    time.Time
	Timezone      string
	TitleOverride *string
	Hidden        bool
	// Members are the media items, in position order.
	Members        []id.ID
	GeneratedCover id.ID
	CoverOverride  id.ID
}

// Publication is the immutable output of one projection compute pass.
type Publication struct {
	// Expected is the source revision the pass was prepared at; 0 is the
	// owner's current one. A publish at an older revision is refused (INV-22).
	Expected uint64
	// DerivationRun and Evidence are written on every automatic membership.
	DerivationRun id.ID
	Evidence      string
	Events        []PublishedEvent
	// Redirects name unassigned events that overlap a new one.
	Redirects []event.Redirect
}

// Publish is the owner's projection publish: events publish-assign,
// publish-retire and publish-redirect, one transaction (legacy: publishTx,
// service.go:434-748). It is refused with event.ErrPaused while the owner's
// rebuilds are paused and event.ErrStaleRevision when Expected is not the
// source revision, before it writes anything but the owner's row.
func (Events) Publish(scope owner.Scope, user owner.UserID, p Publication) db.Write[Published] {
	return func(tx db.Tx) (Published, error) {
		if err := checkOwner(scope, user); err != nil {
			return Published{}, err
		}
		return publishTx(tx, user, p)
	}
}

func publishTx(tx db.Tx, user owner.UserID, p Publication) (Published, error) {
	st, found, err := ownerStateOf(tx, user)
	if err != nil {
		return Published{}, err
	}
	if !found {
		if _, err := event.DecideInit(event.PauseUninitialized, event.PauseOnInitByPublish); err != nil {
			return Published{}, err
		}
		if err := newOwnerState(tx, user, false, 0); err != nil {
			return Published{}, err
		}
	}
	if _, err := event.DecidePublishAttempt(event.PauseOf(found, st.Paused)); err != nil {
		return Published{}, err
	}
	revision, err := event.DecidePublishRevision(st.SourceRevision, p.Expected)
	if err != nil {
		return Published{}, err
	}
	// The identities of the publication, and the events of the owner as they are.
	assigned := map[id.ID]bool{}
	for _, e := range p.Events {
		if e.ID.IsZero() || assigned[e.ID] || e.End.Before(e.Start) {
			return Published{}, fmt.Errorf("%w: event %s of a publication", event.ErrInvalid, e.ID)
		}
		assigned[e.ID] = true
	}
	prev, err := statusesOf(tx, user)
	if err != nil {
		return Published{}, err
	}

	// Constraints that name ineligible media cannot take part in a rebuild.
	if err := dropIneligibleConstraints(tx, dropIneligibleConstraintsParams{OwnerID: int64(user)}); err != nil {
		return Published{}, fmt.Errorf("drop ineligible event constraints: %w", err)
	}
	// The old complete membership set goes before the new one is written: a
	// media item is in one event at a time (idx_event_media_items_current).
	if err := clearOwnerCovers(tx, clearOwnerCoversParams{OwnerID: int64(user), UpdatedAt: micros(tx.Now())}); err != nil {
		return Published{}, fmt.Errorf("clear event covers: %w", err)
	}
	if err := clearOwnerMembers(tx, clearOwnerMembersParams{OwnerID: int64(user)}); err != nil {
		return Published{}, fmt.Errorf("clear event members: %w", err)
	}

	var out Published
	for _, e := range p.Events {
		from, known := prev[e.ID]
		if !known {
			from = event.StatusAbsent
			_, err := eventExists(tx, eventExistsParams{EventID: idParam(e.ID)})
			if other, err := present(err); err != nil {
				return Published{}, err
			} else if other {
				return Published{}, fmt.Errorf("%w: event %s belongs to another owner", event.ErrInvalid, e.ID)
			}
		}
		if _, err := event.DecideStatus(from, event.StatusOnPublishAssign, event.StatusActive); err != nil {
			return Published{}, err
		}
		if from == event.StatusRedirected {
			// A redirect row exists only for a redirected event (INV-24).
			if err := dropRedirect(tx, dropRedirectParams{OldEventID: idParam(e.ID), OwnerID: int64(user)}); err != nil {
				return Published{}, fmt.Errorf("drop event redirect: %w", err)
			}
		}
		err := publishEvent(tx, publishEventParams{
			EventID: idParam(e.ID), OwnerID: int64(user), StartAt: micros(e.Start), EndAt: micros(e.End),
			Timezone: optString(e.Timezone), TitleOverride: e.TitleOverride, IsHidden: flag(e.Hidden),
			AlgorithmVersion: event.AlgorithmVersion, CreatedAt: micros(tx.Now()),
		})
		if err != nil {
			return Published{}, fmt.Errorf("publish event: %w", err)
		}
	}
	for _, e := range p.Events {
		for i, m := range e.Members {
			if err := addMember(tx, user, e.ID, m, i, event.SourceAutomatic, p.Evidence, p.DerivationRun); err != nil {
				return Published{}, err
			}
			out.Members++
		}
		// Covers go after the complete member set: a cover is a member.
		if err := writeCovers(tx, user, e.ID, e.GeneratedCover, e.CoverOverride); err != nil {
			return Published{}, err
		}
	}
	out.Events = len(p.Events)

	// Events with no partition left are retired; one that overlaps a new
	// event is redirected to it, and only then (no unrelated redirect).
	var retired []id.ID
	for ev, st := range prev {
		if st == event.StatusActive && !assigned[ev] {
			retired = append(retired, ev)
		}
	}
	sortIDs(retired)
	for _, ev := range retired {
		if err := leaveActive(tx, user, ev, event.StatusOnPublishRetire, event.StatusRetired); err != nil {
			return Published{}, err
		}
		out.Retired++
	}
	for _, r := range p.Redirects {
		if err := leaveActive(tx, user, r.Old, event.StatusOnPublishRedirect, event.StatusRedirected); err != nil {
			return Published{}, err
		}
	}
	for _, r := range p.Redirects {
		if err := redirect(tx, user, r.Old, r.New, event.ReasonAutomatic); err != nil {
			return Published{}, err
		}
		out.Redirected++
	}

	n, err := publishRevision(tx, publishRevisionParams{
		OwnerID: int64(user), ActiveAlgorithmVersion: event.AlgorithmVersion, LastFullRebuildAt: micros(tx.Now()), PublishedRevision: int64(revision),
	})
	if err != nil {
		return Published{}, fmt.Errorf("write event published revision: %w", err)
	}
	if n != 1 {
		return Published{}, event.ErrStaleRevision
	}
	if err := completeRuns(tx, user, revision, out.Events, out.Members); err != nil {
		return Published{}, err
	}
	return out, nil
}

func statusesOf(q db.Query, user owner.UserID) (map[id.ID]event.StatusState, error) {
	rows, err := ownerStatuses(q, ownerStatusesParams{OwnerID: int64(user)})
	if err != nil {
		return nil, err
	}
	out := map[id.ID]event.StatusState{}
	for _, r := range rows {
		ev, err := parseID(r.EventID)
		if err != nil {
			return nil, err
		}
		st, ok := event.StatusOf(r.Status)
		if !ok {
			return nil, fmt.Errorf("event store: event %s has status %q", r.EventID, r.Status)
		}
		out[ev] = st
	}
	return out, nil
}

func sortIDs(ids []id.ID) {
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j].String() < ids[j-1].String(); j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
}

// CommitPublication is the commit of one projection delivery (events
// commit-matching, commit-mismatch and commit-rejected; legacy:
// catalog_handlers.go:589-618): when the row of event_projection_pipeline_state
// is still at (source, version) and not applied, the publication is made and the
// row becomes applied, in this transaction. A row that is gone or moved on is
// Stale, an applied one a Duplicate, and a publish refused as paused or stale
// is Stale; none of these writes. Any other error aborts.
func (Pipeline) CommitPublication(scope owner.Scope, user owner.UserID, source, version uint64, p Publication) db.Write[event.CommitOutcome] {
	return func(tx db.Tx) (event.CommitOutcome, error) {
		if err := checkOwner(scope, user); err != nil {
			return 0, err
		}
		prev, err := pipelineOf(tx, user)
		if err != nil {
			return 0, err
		}
		out, _, err := event.DecideCommit(prev, source, version)
		if err != nil || out != event.CommitApplied {
			return out, err
		}
		p.Expected = source
		if _, err := publishTx(tx, user, p); err != nil {
			if errors.Is(err, event.ErrStaleRevision) || errors.Is(err, event.ErrPaused) {
				return event.CommitStale, nil
			}
			return 0, err
		}
		return commitTx(tx, user, source, version)
	}
}

// ---- corrections: merge, split, remove, add, patch ----

// Merge is events merge-survivor and merge-source (POST /events/merge): the
// members of every other event move to the survivor in the order of ids, each
// source becomes redirected to it, the corrections follow, and the survivor's
// range and cover are repaired (legacy: Service.Merge, service.go:762-870). ids
// holds at least two events and the survivor. It returns the survivor.
func (Events) Merge(scope owner.Scope, user owner.UserID, ids []id.ID, survivor id.ID) db.Write[id.ID] {
	return func(tx db.Tx) (id.ID, error) {
		if err := checkOwner(scope, user); err != nil {
			return id.ID{}, err
		}
		if len(ids) < 2 || !containsID(ids, survivor) {
			return id.ID{}, event.ErrConstraintConflict
		}
		now := tx.Now()
		position := 0
		var bridge id.ID
		survivorChecked := false
		for _, ev := range ids {
			st, err := statusOf(tx, user, ev)
			if err != nil {
				return id.ID{}, err
			}
			evt := event.StatusOnMergeSource
			if ev == survivor {
				evt = event.StatusOnMergeSurvivor
			}
			// The cell: a redirected survivor or source is refused or a no-op by
			// its members, which an inactive event has none of (INV-24).
			if st == event.StatusAbsent {
				return id.ID{}, mapMissing(st, tableRefusal(st, evt))
			}
			// The survivor's cell is taken once, at the first id that is not
			// the survivor, after that id's 404 and before anything of it is
			// written (amendment 436).
			if ev != survivor {
				if !survivorChecked {
					if err := checkSurvivor(tx, user, survivor); err != nil {
						return id.ID{}, err
					}
					survivorChecked = true
				}
				if st == event.StatusRedirected {
					return id.ID{}, fmt.Errorf("%w: %w", event.ErrAbsorbed, tableRefusal(st, evt))
				}
			}
			ms, err := membersOf(tx, user, ev)
			if err != nil {
				return id.ID{}, err
			}
			if ev != survivor {
				if err := dropEventMembers(tx, dropEventMembersParams{EventID: idParam(ev), OwnerID: int64(user)}); err != nil {
					return id.ID{}, fmt.Errorf("move event members: %w", err)
				}
			}
			for _, m := range ms {
				if ev != survivor {
					if err := addMember(tx, user, survivor, m, position, event.SourceUser, "", id.ID{}); err != nil {
						return id.ID{}, err
					}
				}
				if err := addConstraint(tx, user, event.ConstraintInclude, survivor, m, id.ID{}); err != nil {
					return id.ID{}, err
				}
				if !bridge.IsZero() {
					left, right := event.CanonicalPair(bridge, m)
					if err := dropCannotLink(tx, dropCannotLinkParams{OwnerID: int64(user), LeftMediaItemID: idParam(left), RightMediaItemID: optString(idParam(right))}); err != nil {
						return id.ID{}, fmt.Errorf("drop cannot_link: %w", err)
					}
					if err := addConstraint(tx, user, event.ConstraintMustLink, id.ID{}, left, right); err != nil {
						return id.ID{}, err
					}
					bridge = id.ID{}
				}
				position++
			}
			if len(ms) > 0 {
				bridge = ms[len(ms)-1]
			}
			if ev == survivor {
				continue
			}
			if err := moveConstraints(tx, moveConstraintsParams{ToEventID: optString(idParam(survivor)), UpdatedAt: micros(now), OwnerID: int64(user), FromEventID: optString(idParam(ev))}); err != nil {
				return id.ID{}, fmt.Errorf("move event constraints: %w", err)
			}
			if err := clearEventCovers(tx, clearEventCoversParams{EventID: idParam(ev), OwnerID: int64(user), UpdatedAt: micros(now)}); err != nil {
				return id.ID{}, fmt.Errorf("clear event covers: %w", err)
			}
			if err := leaveActiveOrRetired(tx, user, ev); err != nil {
				return id.ID{}, err
			}
			if err := redirect(tx, user, ev, survivor, event.ReasonManualMerge); err != nil {
				return id.ID{}, err
			}
		}
		if !survivorChecked {
			if err := checkSurvivor(tx, user, survivor); err != nil {
				return id.ID{}, err
			}
		}
		held, err := membersOf(tx, user, survivor)
		if err != nil {
			return id.ID{}, err
		}
		if len(held) == 0 {
			// BUG(port): legacy scans a NULL range and answers 500 (B7).
			return id.ID{}, fmt.Errorf("%w: event %s", event.ErrMergeEmpty, survivor)
		}
		if err := repairEvent(tx, user, survivor); err != nil {
			return id.ID{}, err
		}
		if _, err := markFactsChanged(tx, user, "manual_merge"); err != nil {
			return id.ID{}, err
		}
		return survivor, nil
	}
}

// checkSurvivor is the merge-survivor cell: an absent survivor is ErrNotFound,
// a redirected one is ErrAbsorbed (BUG(port): legacy 500, B7) and a retired one
// is ErrConstraintConflict.
func checkSurvivor(tx db.Tx, user owner.UserID, survivor id.ID) error {
	st, err := statusOf(tx, user, survivor)
	if err != nil {
		return err
	}
	_, err = event.DecideStatus(st, event.StatusOnMergeSurvivor, event.StatusActive)
	if err == nil {
		return nil
	}
	switch st {
	case event.StatusRedirected:
		return fmt.Errorf("%w: %w", event.ErrAbsorbed, err)
	case event.StatusRetired:
		return fmt.Errorf("%w: %w", event.ErrConstraintConflict, err)
	case event.StatusAbsent, event.StatusActive:
	}
	return mapMissing(st, err)
}

// leaveActiveOrRetired is the merge-source cell: active -> redirected, and
// retired -> redirected (service.go:851); a redirected source refuses.
func leaveActiveOrRetired(tx db.Tx, user owner.UserID, ev id.ID) error {
	st, err := statusOf(tx, user, ev)
	if err != nil {
		return err
	}
	if _, err := event.DecideStatus(st, event.StatusOnMergeSource, event.StatusRedirected); err != nil {
		return err
	}
	return leaveActive(tx, user, ev, event.StatusOnMergeSource, event.StatusRedirected)
}

func tableRefusal(from event.StatusState, ev event.StatusEvent) error {
	_, err := event.DecideStatus(from, ev, from)
	return err
}

func containsID(ids []id.ID, x id.ID) bool {
	for _, i := range ids {
		if i == x {
			return true
		}
	}
	return false
}

// addConstraint writes one correction, ignoring one that exists (legacy:
// INSERT OR IGNORE).
func addConstraint(tx db.Tx, user owner.UserID, kind event.ConstraintKind, ev, left, right id.ID) error {
	err := insertConstraint(tx, insertConstraintParams{
		ConstraintID: idParam(tx.NewID()), OwnerID: int64(user), Kind: string(kind), EventID: optID(ev),
		LeftMediaItemID: idParam(left), RightMediaItemID: optID(right), CreatedAt: micros(tx.Now()),
	})
	if err != nil {
		return fmt.Errorf("insert event constraint: %w", err)
	}
	return nil
}

// Split is events split-source and split-create (POST /events/{id}/split):
// the members from beforeMedia on move to a new active event, a cannot_link
// separates the pair at the cut, every member is pinned by an include, and
// both halves are repaired (legacy: Service.Split, service.go:873-957). A cut
// that leaves either half empty is event.ErrConstraintConflict. It returns the
// new event.
func (Events) Split(scope owner.Scope, user owner.UserID, ev, beforeMedia id.ID) db.Write[id.ID] {
	return func(tx db.Tx) (id.ID, error) {
		if err := checkOwner(scope, user); err != nil {
			return id.ID{}, err
		}
		// The split-source cell first: an event that is not active holds no
		// member and refuses (ErrConstraintConflict, service.go:901-903); an
		// active one is cut only between two members (G7).
		st, err := statusOf(tx, user, ev)
		if err != nil {
			return id.ID{}, err
		}
		if _, err := event.DecideStatus(st, event.StatusOnSplitSource, event.StatusActive); err != nil {
			return id.ID{}, fmt.Errorf("%w: %w", event.ErrConstraintConflict, err)
		}
		ms, err := membersOf(tx, user, ev)
		if err != nil {
			return id.ID{}, err
		}
		at := -1
		for i, m := range ms {
			if m == beforeMedia {
				at = i
			}
		}
		if at <= 0 || at >= len(ms) {
			return id.ID{}, event.ErrConstraintConflict
		}
		fresh := tx.NewID()
		if _, err := event.DecideStatus(event.StatusAbsent, event.StatusOnSplitCreate, event.StatusActive); err != nil {
			return id.ID{}, err
		}
		src, _, err := eventRow(tx, user, ev)
		if err != nil {
			return id.ID{}, err
		}
		err = insertSplitEvent(tx, insertSplitEventParams{
			EventID: idParam(fresh), OwnerID: int64(user), StartAt: micros(src.Start), EndAt: micros(src.End),
			AlgorithmVersion: src.Algorithm, CreatedAt: micros(tx.Now()),
		})
		if err != nil {
			return id.ID{}, fmt.Errorf("insert split event: %w", err)
		}
		for pos, m := range ms[at:] {
			if err := event.DecideMembership(event.StatusActive); err != nil {
				return id.ID{}, err
			}
			if err := moveSplitMember(tx, moveSplitMemberParams{
				ToEventID: idParam(fresh), Position: int64(pos), FromEventID: idParam(ev), OwnerID: int64(user), MediaItemID: idParam(m),
			}); err != nil {
				return id.ID{}, fmt.Errorf("move event member: %w", err)
			}
		}
		for pos, m := range ms[:at] {
			if err := reorderMember(tx, reorderMemberParams{Position: int64(pos), EventID: idParam(ev), OwnerID: int64(user), MediaItemID: idParam(m)}); err != nil {
				return id.ID{}, fmt.Errorf("reorder event member: %w", err)
			}
		}
		left, right := event.CanonicalPair(ms[at-1], ms[at])
		if err := insertCannotLink(tx, insertCannotLinkParams{
			ConstraintID: idParam(tx.NewID()), OwnerID: int64(user), LeftMediaItemID: idParam(left), RightMediaItemID: optString(idParam(right)), CreatedAt: micros(tx.Now()),
		}); err != nil {
			return id.ID{}, fmt.Errorf("insert cannot_link: %w", err)
		}
		for _, half := range []struct {
			ev id.ID
			ms []id.ID
		}{{ev, ms[:at]}, {fresh, ms[at:]}} {
			for _, m := range half.ms {
				if err := addConstraint(tx, user, event.ConstraintInclude, half.ev, m, id.ID{}); err != nil {
					return id.ID{}, err
				}
			}
			if err := repairEvent(tx, user, half.ev); err != nil {
				return id.ID{}, err
			}
			reason := "manual_split"
			if _, err := markFactsChanged(tx, user, reason); err != nil {
				return id.ID{}, err
			}
		}
		return fresh, nil
	}
}

// RemoveMember is event remove-member (DELETE /events/{id}/members/{media}):
// an event keeps at least one member, the member's include is replaced by an
// exclude, and the event is repaired (service.go:960-999).
func (Events) RemoveMember(scope owner.Scope, user owner.UserID, ev, media id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if err := checkOwner(scope, user); err != nil {
			return struct{}{}, err
		}
		// The remove-member cell: an event that is not active holds no member
		// and refuses (ErrWouldBeEmpty, service.go:967-972); an active one keeps
		// at least one member (G3).
		st, err := statusOf(tx, user, ev)
		if err != nil {
			return struct{}{}, err
		}
		if _, err := event.DecideStatus(st, event.StatusOnRemoveMember, event.StatusActive); err != nil {
			return struct{}{}, fmt.Errorf("%w: %w", event.ErrWouldBeEmpty, err)
		}
		n, err := memberCount(tx, user, ev)
		if err != nil {
			return struct{}{}, err
		}
		if n <= 1 {
			return struct{}{}, event.ErrWouldBeEmpty
		}
		k, err := dropMember(tx, dropMemberParams{EventID: idParam(ev), OwnerID: int64(user), MediaItemID: idParam(media)})
		if err != nil {
			return struct{}{}, fmt.Errorf("remove event member: %w", err)
		}
		if k != 1 {
			return struct{}{}, event.ErrNotFound
		}
		if err := dropInclude(tx, dropIncludeParams{OwnerID: int64(user), LeftMediaItemID: idParam(media)}); err != nil {
			return struct{}{}, fmt.Errorf("drop include: %w", err)
		}
		if err := addConstraint(tx, user, event.ConstraintExclude, ev, media, id.ID{}); err != nil {
			return struct{}{}, err
		}
		if err := repairEvent(tx, user, ev); err != nil {
			return struct{}{}, err
		}
		_, err = markFactsChanged(tx, user, "member_removed")
		return struct{}{}, err
	}
}

// AddMembers is event add-members (POST /events/{id}/members): each media item
// of the owner (photo, video or live photo) joins the active event, leaving
// the event it was in, which must keep another member (service.go:1002-1099).
// The caller has resolved assets to media items; one that is not the owner's or
// not eligible is event.ErrNotFound. A target that is not active is
// event.ErrNotFound.
func (Events) AddMembers(scope owner.Scope, user owner.UserID, ev id.ID, media []id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if err := checkOwner(scope, user); err != nil {
			return struct{}{}, err
		}
		if len(media) == 0 {
			return struct{}{}, event.ErrConstraintConflict
		}
		st, err := statusOf(tx, user, ev)
		if err != nil {
			return struct{}{}, err
		}
		if _, err := event.DecideStatus(st, event.StatusOnAddMembers, event.StatusActive); err != nil {
			return struct{}{}, errors.Join(event.ErrNotFound, err)
		}
		if err := event.DecideMembership(st); err != nil {
			return struct{}{}, err
		}
		pos, err := nextPosition(tx, nextPositionParams{EventID: idParam(ev), OwnerID: int64(user)})
		if err != nil {
			return struct{}{}, err
		}
		next := int(pos.NextPosition)
		for _, m := range media {
			kind, err := kindOf(tx, user, m)
			if err != nil {
				if noRows(err) {
					return struct{}{}, event.ErrNotFound
				}
				return struct{}{}, err
			}
			if !event.Eligible(kind) {
				return struct{}{}, event.ErrNotFound
			}
			var source id.ID
			cur, err := eventOfMedia(tx, eventOfMediaParams{MediaItemID: idParam(m), OwnerID: int64(user)})
			switch {
			case noRows(err):
			case err != nil:
				return struct{}{}, err
			default:
				if source, err = parseID(cur.EventID); err != nil {
					return struct{}{}, err
				}
			}
			if !source.IsZero() && source != ev {
				k, err := memberCount(tx, user, source)
				if err != nil {
					return struct{}{}, err
				}
				if k <= 1 {
					return struct{}{}, event.ErrWouldBeEmpty
				}
				if _, err := dropMember(tx, dropMemberParams{EventID: idParam(source), OwnerID: int64(user), MediaItemID: idParam(m)}); err != nil {
					return struct{}{}, fmt.Errorf("move event member: %w", err)
				}
				if err := dropInclude(tx, dropIncludeParams{OwnerID: int64(user), LeftMediaItemID: idParam(m)}); err != nil {
					return struct{}{}, fmt.Errorf("drop include: %w", err)
				}
				if err := addConstraint(tx, user, event.ConstraintExclude, source, m, id.ID{}); err != nil {
					return struct{}{}, err
				}
				if err := repairEvent(tx, user, source); err != nil {
					return struct{}{}, err
				}
				if _, err := markFactsChanged(tx, user, "member_moved"); err != nil {
					return struct{}{}, err
				}
			}
			if source.IsZero() || source != ev {
				if err := addMember(tx, user, ev, m, next, event.SourceUser, "", id.ID{}); err != nil {
					return struct{}{}, err
				}
				next++
			}
			if err := dropExclude(tx, dropExcludeParams{OwnerID: int64(user), EventID: optString(idParam(ev)), LeftMediaItemID: idParam(m)}); err != nil {
				return struct{}{}, fmt.Errorf("drop exclude: %w", err)
			}
			if err := addConstraint(tx, user, event.ConstraintInclude, ev, m, id.ID{}); err != nil {
				return struct{}{}, err
			}
		}
		if err := repairEvent(tx, user, ev); err != nil {
			return struct{}{}, err
		}
		_, err = markFactsChanged(tx, user, "members_added")
		return struct{}{}, err
	}
}

// UserState is the presentation state a user sets on an active event, whole.
type UserState struct {
	// Title is the title override; nil clears it.
	Title *string
	// Cover is the cover override, a member of the event; the zero id clears it.
	Cover  id.ID
	Hidden bool
}

// PatchUserState is event patch-user-state on the row ev itself with the whole
// user state u: the cell's refusals and write of Patch, with every field set
// (nil title and zero cover cleared) and no redirect followed, so a
// redirected row is its own cell's refusal, event.ErrNotFound.
func (Events) PatchUserState(scope owner.Scope, user owner.UserID, ev id.ID, u UserState) db.Write[struct{}] {
	p := event.Patch{Title: u.Title, ClearTitle: u.Title == nil, ClearCover: u.Cover.IsZero(), Hidden: &u.Hidden}
	if !u.Cover.IsZero() {
		c := u.Cover.String()
		p.Cover = &c
	}
	return func(tx db.Tx) (struct{}, error) {
		if err := checkOwner(scope, user); err != nil {
			return struct{}{}, err
		}
		st, err := statusOf(tx, user, ev)
		if err != nil {
			return struct{}{}, err
		}
		_, ok, err := resolution(tx, user, ev, st)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, patchRow(tx, user, ev, st, ok, p)
	}
}

// Patch is PATCH /events/{id}: the id is resolved through at most one
// redirect, as the old route did (events.go:381-384), and the Event it lands
// on takes patch-user-state (legacy: UpdateUserState, commands.go:76-98): its
// title override, cover override and hidden flag, each kept where p leaves it,
// with the owner's source revision advanced in the same transaction so a
// projection prepared before the edit cannot revert it (INV-22). Every refusal
// is the cell's, in the old order (amendment 545): the resolution's
// event.ErrNotFound (absent, retired, no displayable member, a redirect whose
// target does not resolve), event.ErrBlankTitle, event.ErrCoverInvalid; then a
// cover that is not a member, event.ErrConstraintConflict. It answers where the
// id landed.
func (Events) Patch(scope owner.Scope, user owner.UserID, ev id.ID, p event.Patch) db.Write[Resolved] {
	return func(tx db.Tx) (Resolved, error) {
		if err := checkOwner(scope, user); err != nil {
			return Resolved{}, err
		}
		st, err := statusOf(tx, user, ev)
		if err != nil {
			return Resolved{}, err
		}
		target, ok, err := resolution(tx, user, ev, st)
		if err != nil {
			return Resolved{}, err
		}
		res := Resolved{Event: target}
		if st == event.StatusRedirected && ok {
			// The target resolves: it takes active x patch-user-state
			// (event-status.md, redirected x patch-user-state).
			res.From, st = ev, event.StatusActive
		}
		if err := patchRow(tx, user, target, st, ok, p); err != nil {
			return Resolved{}, err
		}
		return res, nil
	}
}

// patchRow steps patch-user-state on the row ev of status st (visible the
// resolution's fact) and, when the cell takes it, writes the change and
// advances the source revision.
func patchRow(tx db.Tx, user owner.UserID, ev id.ID, st event.StatusState, visible bool, p event.Patch) error {
	f := event.PatchFacts{Visible: visible}
	if st == event.StatusActive {
		cur, found, err := eventRow(tx, user, ev)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("event store: active event %s has no row", ev)
		}
		ms, err := membersOf(tx, user, ev)
		if err != nil {
			return err
		}
		eligible, err := eligibleMembersOf(tx, user, ev)
		if err != nil {
			return err
		}
		f.Current, f.Members, f.Eligible = cur, memberSet(ms), eligible
	}
	ch, err := event.DecidePatchUserState(st, f, p)
	if err != nil {
		return err
	}
	err = patchUserState(tx, patchUserStateParams{
		EventID: idParam(ev), OwnerID: int64(user), TitleOverride: ch.Title, CoverOverrideMediaItemID: optID(ch.Cover),
		IsHidden: flag(ch.Hidden), UpdatedAt: micros(tx.Now()),
	})
	if err != nil {
		return fmt.Errorf("%w: %w", event.ErrConstraintConflict, err)
	}
	_, err = markFactsChanged(tx, user, "event_user_state_changed")
	return err
}

// repairEvent recomputes an active event's range from its members' capture
// times and its generated cover: the first eligible member, else the first
// (legacy: repairEventTx, service.go:1101-1137). An event with no member keeps
// its range and has no generated cover.
func repairEvent(tx db.Tx, user owner.UserID, ev id.ID) error {
	span, err := eventCaptureRange(tx, eventCaptureRangeParams{EventID: idParam(ev), OwnerID: int64(user)})
	if err != nil {
		return err
	}
	cover, err := generatedCover(tx, generatedCoverParams{EventID: idParam(ev), OwnerID: int64(user)})
	if err != nil {
		return err
	}
	generated, err := parseOptID(cover.Cover)
	if err != nil {
		return err
	}
	if span.RangeStart.Valid && span.RangeEnd.Valid {
		if err := repairRange(tx, repairRangeParams{
			EventID: idParam(ev), OwnerID: int64(user), StartAt: span.RangeStart, EndAt: span.RangeEnd, UpdatedAt: micros(tx.Now()),
		}); err != nil {
			return fmt.Errorf("repair event range: %w", err)
		}
	}
	e, found, err := eventRow(tx, user, ev)
	if err != nil || !found {
		return err
	}
	override := e.CoverOverride
	if !override.IsZero() {
		ms, err := membersOf(tx, user, ev)
		if err != nil {
			return err
		}
		if !memberSet(ms)[override] {
			// TODO(port): the old code aborted here (the cover trigger found the
			// override not a member of the event, a 500 on removing, moving or
			// splitting off the cover); the override is cleared instead.
			override = id.ID{}
		}
	}
	return writeCovers(tx, user, ev, generated, override)
}

// kindOf is the kind of a media item of the owner; a miss is db.ErrNoRows.
func kindOf(q db.Query, user owner.UserID, media id.ID) (asset.MediaKind, error) {
	o := int64(user)
	r, err := mediaKind(q, mediaKindParams{MediaItemID: idParam(media), OwnerID: &o})
	return asset.MediaKind(r.MediaKind), err
}
