package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/music"
)

// withSessionCell replaces one cell of music.SessionTable until the test ends,
// to show that a store function takes its outcome from the cell. No test of
// this package runs in parallel.
func withSessionCell(t *testing.T, c table.Cell[music.SessionState, music.SessionEvent]) {
	t.Helper()
	orig := music.SessionTable
	var cells []table.Cell[music.SessionState, music.SessionEvent]
	for _, s := range orig.States() {
		for _, e := range orig.Events() {
			if s == c.From && e == c.Event {
				cells = append(cells, c)
				continue
			}
			outs, refusal := orig.Step(s, e)
			cell := table.Cell[music.SessionState, music.SessionEvent]{From: s, Event: e, Next: outs}
			var r *table.Refusal
			if errors.As(refusal, &r) {
				cell.Refuses, cell.Reason = true, r.Reason
			}
			cells = append(cells, cell)
		}
	}
	music.SessionTable = table.New("music-playback-session", orig.States(), orig.Events(), cells...)
	t.Cleanup(func() { music.SessionTable = orig })
}

// The create stores the state the (none) x CreateAnother cell inserts, and a
// cell that refuses writes nothing (amendment 537).
func TestPlaybackCreateTakesTheNoneCell(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	src := music.PlaybackSource{Kind: "liked"}

	t.Run("another target", func(t *testing.T) {
		withSessionCell(t, table.Go(music.SessionNone, music.SessionOnCreateAnother, music.SessionExpired))
		s := must(w, sessions.Create(as, src))
		if s.Status != "expired" {
			t.Errorf("created %+v", s)
		}
		if n := w.count(`SELECT COUNT(*) FROM music_playback_sessions WHERE session_id = ? AND status = 'expired'`, s.ID.String()); n != 1 {
			t.Errorf("%d expired rows of the session", n)
		}
		if _, err := look(w, sessions.Entries(as, s.ID, 10, 0, w.now)); !errors.Is(err, music.ErrPlaybackExpired) {
			t.Errorf("entries of a session created expired: %v", err)
		}
	})
	t.Run("refused", func(t *testing.T) {
		withSessionCell(t, table.Refuse[music.SessionState, music.SessionEvent](music.SessionNone, music.SessionOnCreateAnother, "swapped"))
		before := w.count(`SELECT COUNT(*) FROM music_playback_sessions`)
		var ref *table.Refusal
		if _, err := do(w, sessions.Create(as, src)); !errors.As(err, &ref) || ref.State != string(music.SessionNone) {
			t.Errorf("create under a refusing cell: %v", err)
		}
		if after := w.count(`SELECT COUNT(*) FROM music_playback_sessions`); after != before {
			t.Errorf("a refused create wrote %d sessions", after-before)
		}
	})
	t.Run("restored", func(t *testing.T) {
		if s := must(w, sessions.Create(as, src)); s.Status != "active" {
			t.Errorf("created %+v", s)
		}
	})
}

// An id that names no session of the owner, another owner's included, is
// stepped from (none): the cell's refusal is music.ErrNotFound, and a cell
// that leaves (none) as it is answers with nothing written (amendment 537).
func TestPlaybackMissingIDStepsTheNoneRow(t *testing.T) {
	w := newWorld(t)
	as, bs := owner.Of(w.alice), owner.Of(w.bob)
	theirs := must(w, sessions.Create(bs, music.PlaybackSource{Kind: "liked"}))
	fromNone := func(err error, ev music.SessionEvent) {
		t.Helper()
		var ref *table.Refusal
		if !errors.Is(err, music.ErrNotFound) || !errors.As(err, &ref) || ref.State != string(music.SessionNone) || ref.Event != string(ev) {
			t.Errorf("%v on no session: %v", ev, err)
		}
	}
	for _, sid := range []id.ID{id.Nth(777), theirs.ID} {
		_, err := look(w, sessions.Entries(as, sid, 10, 0, w.now))
		fromNone(err, music.SessionOnListEntries)
		_, err = do(w, sessions.Expire(as, sid))
		fromNone(err, music.SessionOnExpireRequest)
	}
	if n := w.count(`SELECT COUNT(*) FROM music_playback_sessions WHERE status = 'active'`); n != 1 {
		t.Errorf("a refused expire wrote: %d active", n)
	}

	t.Run("cells that leave (none)", func(t *testing.T) {
		withSessionCell(t, table.Go(music.SessionNone, music.SessionOnListEntries, music.SessionNone))
		withSessionCell(t, table.Go(music.SessionNone, music.SessionOnExpireRequest, music.SessionNone))
		page, err := look(w, sessions.Entries(as, id.Nth(777), 10, 0, w.now))
		if err != nil || page.Total != 0 || len(page.Items) != 0 {
			t.Errorf("entries under a (none) cell: %+v, %v", page, err)
		}
		before := w.digest("music_playback_sessions")
		if _, err := do(w, sessions.Expire(as, theirs.ID)); err != nil {
			t.Errorf("expire under a (none) cell: %v", err)
		}
		if after := w.digest("music_playback_sessions"); after != before {
			t.Error("an expire of no session wrote a row")
		}
	})
}

// The expire writes the status of the state the present row's ExpireRequest
// cell names, and music.DecideExpire, not the target, says whether a row is
// written: a target that is not a stored status is refused with nothing
// written (DESIGN 5.3, amendments 441, 442).
func TestPlaybackExpireTakesTheCell(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	status := func(s music.PlaybackSession) string {
		t.Helper()
		var got string
		for _, st := range []string{"active", "expired", "deleted"} {
			if w.count(`SELECT COUNT(*) FROM music_playback_sessions WHERE session_id = ? AND status = ?`, s.ID.String(), st) == 1 {
				got = st
			}
		}
		return got
	}

	t.Run("a stay", func(t *testing.T) {
		s := must(w, sessions.Create(as, music.PlaybackSource{Kind: "liked"}))
		withSessionCell(t, table.Go(music.SessionActive, music.SessionOnExpireRequest, music.SessionActive))
		if _, err := do(w, sessions.Expire(as, s.ID)); err != nil {
			t.Fatalf("expire under a staying cell: %v", err)
		}
		if got := status(s); got != "active" {
			t.Errorf("a staying cell left the session %q", got)
		}
		if _, err := look(w, sessions.Entries(as, s.ID, 10, 0, w.now)); err != nil {
			t.Errorf("entries after a staying expire: %v", err)
		}
	})
	t.Run("another target", func(t *testing.T) {
		s := must(w, sessions.Create(as, music.PlaybackSource{Kind: "liked"}))
		withSessionCell(t, table.Go(music.SessionActive, music.SessionOnExpireRequest, music.SessionDeleted))
		if _, err := do(w, sessions.Expire(as, s.ID)); err != nil {
			t.Fatalf("expire under a swapped cell: %v", err)
		}
		if got := status(s); got != "deleted" {
			t.Errorf("a cell to deleted left the session %q", got)
		}
	})
	t.Run("a target that is no row", func(t *testing.T) {
		s := must(w, sessions.Create(as, music.PlaybackSource{Kind: "liked"}))
		withSessionCell(t, table.Go(music.SessionActive, music.SessionOnExpireRequest, music.SessionNone))
		before := w.digest("music_playback_sessions")
		if _, err := do(w, sessions.Expire(as, s.ID)); !errors.Is(err, music.ErrTarget) {
			t.Errorf("expire of a present row to (none): %v", err)
		}
		if after := w.digest("music_playback_sessions"); after != before {
			t.Error("a refused expire wrote a row")
		}
	})
	t.Run("restored", func(t *testing.T) {
		s := must(w, sessions.Create(as, music.PlaybackSource{Kind: "liked"}))
		if _, err := do(w, sessions.Expire(as, s.ID)); err != nil {
			t.Fatal(err)
		}
		if got := status(s); got != "expired" {
			t.Errorf("expired session is %q", got)
		}
	})
}
