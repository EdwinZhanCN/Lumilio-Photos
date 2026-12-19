package event

import (
	"errors"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

// The five cells amendment 545 changed, each against its cell of
// migration/design/machines/event-status.md, copied here by hand, outcomes in
// file order and the note cut (a pure package reads no file; tabletest.Conform
// sees only whether a cell refuses): the table's refusals are the file's, one
// for one and in its order, each the start of the file's refused(...) text
// ("->" written "-"), and its outcome is the file's. The expected text is the
// file's, not the table's constants, so a reorder, a missing or an extra
// refusal, or a reason the file does not open with, fails here.
func TestAmendment545Cells(t *testing.T) {
	for _, c := range []struct {
		s    StatusState
		ev   StatusEvent
		file []string
	}{
		{StatusActive, StatusOnRead, []string{
			"refused(ErrNotFound -> 404: the Event holds no member of kind photo, video or live_photo, resolver.go:160-167, :198-204)",
			"refused(repository_id not a UUID -> 400: GET /events/{id} only, events.go:296-299, :617-628)",
			"refused(ErrNotFound -> 404: GET /events/{id} with a repository_id in which the Event holds no member of kind photo, video or live_photo, events.go:300-305, resolver.go:121-123)",
			"-> active",
		}},
		{StatusActive, StatusOnPatchUserState, []string{
			"refused(ErrNotFound -> 404: the Event holds no member of kind photo, video or live_photo, resolver.go:160-167, :198-204, events.go:381-384)",
			"refused(blank title -> 400, events.go:389-392)",
			"refused(cover not a UUID -> 400, events.go:402-404)",
			"-> active",
		}},
		{StatusActive, StatusOnShare, []string{
			"refused(ErrNotFound -> 404: the Event holds no member of kind photo, video or live_photo, resolver.go:160-167, :198-204 via commands.go:286)",
			"-> active",
		}},
		{StatusRedirected, StatusOnRead, []string{
			"refused(ErrNotFound -> 404: the redirect's target is not active or holds no member of kind photo, video or live_photo, resolver.go:139-143, :160-167, :198-204)",
			"refused(repository_id not a UUID -> 400: GET /events/{id} only, events.go:296-299)",
			"refused(ErrNotFound -> 404: GET /events/{id} with a repository_id in which the target holds no member of kind photo, video or live_photo, events.go:300-305, resolver.go:121-123)",
			"-> redirected",
		}},
		{StatusRedirected, StatusOnShare, []string{
			"refused(ErrNotFound -> 404: the redirect's target is not active or holds no member of kind photo, video or live_photo, resolver.go:139-143, :160-167, :198-204 via commands.go:286)",
			"-> redirected",
		}},
	} {
		var refusals, next []string
		for _, o := range c.file {
			if r, ok := strings.CutPrefix(o, "refused("); ok {
				refusals = append(refusals, strings.ReplaceAll(strings.TrimSuffix(r, ")"), "->", "-"))
			} else {
				next = append(next, o)
			}
		}
		outs, err := StatusTable.Step(c.s, c.ev)
		if len(next) != 1 || len(outs) != 1 || outs[0].Kind != table.To || "-> "+string(outs[0].State) != next[0] {
			t.Errorf("%v x %v: outcomes %v, the file's %v", c.s, c.ev, outs, next)
		}
		var r *table.Refusal
		if !errors.As(err, &r) {
			t.Errorf("%v x %v: no refusal", c.s, c.ev)
			continue
		}
		got := strings.Split(r.Reason, " ; ")
		if len(got) != len(refusals) {
			t.Errorf("%v x %v: %d refusals %q, the file lists %d", c.s, c.ev, len(got), got, len(refusals))
			continue
		}
		for i := range got {
			if !strings.HasPrefix(refusals[i], got[i]) {
				t.Errorf("%v x %v: refusal %d is %q, the file's is %q", c.s, c.ev, i+1, got[i], refusals[i])
			}
		}
	}
	// The cells whose notes alone changed keep their outcomes.
	if outs, err := StatusTable.Step(StatusActive, StatusOnMemberMediaDeleted); err != nil || len(outs) != 1 || outs[0].State != StatusActive {
		t.Errorf("active x member-media-deleted: %v, %v", outs, err)
	}
	if outs, err := StatusTable.Step(StatusRedirected, StatusOnPatchUserState); err == nil || len(outs) != 0 {
		t.Errorf("redirected x patch-user-state: %v, %v", outs, err)
	}
}

// isCell reports an error that is the cell's refusal and wraps cause.
func isCell(err, cause error) bool { return errors.Is(err, cause) && Refused(err) }

// The read's refusals come from the cell in the old order: the resolution's
// 404 before a bad repository_id's 400, that before a Repository miss's 404.
func TestDecideReadOrder(t *testing.T) {
	repo := id.Nth(7)
	for _, from := range []StatusState{StatusActive, StatusRedirected} {
		if _, err := DecideRead(from, ReadFacts{Visible: false, Repository: "not-a-uuid"}); !isCell(err, ErrNotFound) || errors.Is(err, ErrInvalid) {
			t.Errorf("%v: no member and a bad repository_id: %v", from, err)
		}
		if _, err := DecideRead(from, ReadFacts{Visible: false, Repository: repo.String()}); !isCell(err, ErrNotFound) {
			t.Errorf("%v: no member: %v", from, err)
		}
		if _, err := DecideRead(from, ReadFacts{Visible: true, Repository: " not-a-uuid "}); !isCell(err, ErrRepositoryInvalid) || errors.Is(err, ErrNotFound) {
			t.Errorf("%v: a bad repository_id: %v", from, err)
		}
		if _, err := DecideRead(from, ReadFacts{Visible: true, Repository: repo.String()}); !isCell(err, ErrNotFound) {
			t.Errorf("%v: a Repository the Event has no member in: %v", from, err)
		}
		if got, err := DecideRead(from, ReadFacts{Visible: true, Repository: " " + strings.ToUpper(repo.String()), InRepository: true}); err != nil || got != repo {
			t.Errorf("%v: a Repository with a member: %v, %v", from, got, err)
		}
		if got, err := DecideRead(from, ReadFacts{Visible: true, Repository: "  "}); err != nil || !got.IsZero() {
			t.Errorf("%v: no repository_id: %v, %v", from, got, err)
		}
	}
	for _, from := range []StatusState{StatusAbsent, StatusRetired} {
		if _, err := DecideRead(from, ReadFacts{Visible: true, Repository: "bad", InRepository: true}); !isCell(err, ErrNotFound) || errors.Is(err, ErrInvalid) {
			t.Errorf("%v: %v", from, err)
		}
	}
}

func TestDecideShare(t *testing.T) {
	for _, from := range []StatusState{StatusActive, StatusRedirected} {
		if err := DecideShare(from, false); !isCell(err, ErrNotFound) {
			t.Errorf("%v not visible: %v", from, err)
		}
		if err := DecideShare(from, true); err != nil {
			t.Errorf("%v visible: %v", from, err)
		}
	}
	for _, from := range []StatusState{StatusAbsent, StatusRetired} {
		if err := DecideShare(from, true); !isCell(err, ErrNotFound) {
			t.Errorf("%v: %v", from, err)
		}
	}
}

// The patch's refusals come from the cell in the old order: the resolution's
// 404, a blank title, a cover that is not a UUID; then the cover's integrity.
func TestDecidePatchUserStateOrder(t *testing.T) {
	a, other := id.Nth(1), id.Nth(3)
	b, err := id.Parse("0a0b0c0d-0e0f-4a1b-8c2d-3e4f5a6b7c8d")
	if err != nil {
		t.Fatal(err)
	}
	old := "Old"
	cur := Event{Status: StatusActive, TitleOverride: &old, CoverOverride: a, Hidden: true}
	members := map[id.ID]bool{a: true, b: true}
	facts := PatchFacts{Visible: true, Current: cur, Members: members, Eligible: members}
	str := func(s string) *string { return &s }
	yes := false

	hidden := PatchFacts{Visible: false, Current: cur, Members: members, Eligible: members}
	if _, err := DecidePatchUserState(StatusActive, hidden, Patch{Title: str("  "), Cover: str("bad")}); !isCell(err, ErrNotFound) || errors.Is(err, ErrInvalid) {
		t.Errorf("no member before a blank title: %v", err)
	}
	if _, err := DecidePatchUserState(StatusActive, facts, Patch{Title: str(" \t"), Cover: str("bad")}); !isCell(err, ErrBlankTitle) || errors.Is(err, ErrCoverInvalid) {
		t.Errorf("a blank title before a bad cover: %v", err)
	}
	if _, err := DecidePatchUserState(StatusActive, facts, Patch{Title: str("x"), Cover: str("bad")}); !isCell(err, ErrCoverInvalid) {
		t.Errorf("a bad cover: %v", err)
	}
	if _, err := DecidePatchUserState(StatusActive, facts, Patch{Cover: str(other.String())}); !errors.Is(err, ErrConstraintConflict) || !errors.Is(err, ErrCoverNotMember) {
		t.Errorf("a cover that is not a member: %v", err)
	}
	if _, err := DecidePatchUserState(StatusActive, facts, Patch{Cover: str(strings.ToUpper(b.String()))}); !errors.Is(err, ErrConstraintConflict) {
		t.Errorf("a member's id not as stored: %v", err)
	}
	for _, from := range []StatusState{StatusAbsent, StatusRedirected, StatusRetired} {
		if _, err := DecidePatchUserState(from, facts, Patch{Title: str(" ")}); !isCell(err, ErrNotFound) || errors.Is(err, ErrInvalid) {
			t.Errorf("%v: %v", from, err)
		}
	}
	// Fields the request leaves are kept; a title is trimmed.
	ch, err := DecidePatchUserState(StatusActive, facts, Patch{Hidden: &yes})
	if err != nil || ch.Title != &old || ch.Cover != a || ch.Hidden {
		t.Errorf("hidden only: %+v, %v", ch, err)
	}
	ch, err = DecidePatchUserState(StatusActive, facts, Patch{Title: str("  Trip "), Cover: str(b.String())})
	if err != nil || ch.Title == nil || *ch.Title != "Trip" || ch.Cover != b || !ch.Hidden {
		t.Errorf("title and cover: %+v, %v", ch, err)
	}
	ch, err = DecidePatchUserState(StatusActive, facts, Patch{ClearTitle: true, ClearCover: true})
	if err != nil || ch.Title != nil || !ch.Cover.IsZero() {
		t.Errorf("clear: %+v, %v", ch, err)
	}
}

// The cover a patch leaves is the resolver's: the override when it is a member
// of kind photo, video or live_photo, else NULL (legacy: events.go:398,
// resolver.go:160-177).
func TestDecidePatchUserStateKeepsAnEligibleCover(t *testing.T) {
	photo, sound := id.Nth(1), id.Nth(2)
	members := map[id.ID]bool{photo: true, sound: true}
	eligible := map[id.ID]bool{photo: true}
	title, yes := "Trip", true
	for _, c := range []struct {
		cover id.ID
		want  id.ID
	}{{photo, photo}, {sound, id.ID{}}} {
		facts := PatchFacts{Visible: true, Current: Event{Status: StatusActive, CoverOverride: c.cover}, Members: members, Eligible: eligible}
		for _, p := range []Patch{{Title: &title}, {Hidden: &yes}} {
			ch, err := DecidePatchUserState(StatusActive, facts, p)
			if err != nil || ch.Cover != c.want {
				t.Errorf("override %v, patch %+v: cover %v, %v; want %v", c.cover, p, ch.Cover, err, c.want)
			}
		}
	}
}

// The nil UUID is a UUID but no member: 409, never a silent clear (legacy:
// commands.go:84-88, the trigger event_cover_membership_update).
func TestDecidePatchUserStateNilCover(t *testing.T) {
	a := id.Nth(1)
	members := map[id.ID]bool{a: true}
	facts := PatchFacts{Visible: true, Current: Event{Status: StatusActive, CoverOverride: a}, Members: members, Eligible: members}
	nilUUID := "00000000-0000-0000-0000-000000000000"
	ch, err := DecidePatchUserState(StatusActive, facts, Patch{Cover: &nilUUID})
	if !errors.Is(err, ErrConstraintConflict) || !errors.Is(err, ErrCoverNotMember) || ch != (UserStateChange{}) {
		t.Errorf("a nil-UUID cover: %+v, %v", ch, err)
	}
}

// A refusal stepped from a cell that does not list it wraps neither its cause
// nor a refusal: there is no way round the table.
func TestStepRefusalNeedsTheCell(t *testing.T) {
	err := stepRefusal(StatusActive, StatusOnShare, statusBlankTitleRefusal, ErrBlankTitle)
	if err == nil || errors.Is(err, ErrBlankTitle) || Refused(err) {
		t.Errorf("an unlisted refusal: %v", err)
	}
}
