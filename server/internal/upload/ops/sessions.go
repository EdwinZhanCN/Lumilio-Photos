package ops

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/upload"
)

// canon is the canonical form of a session id text, which the directory, the
// manifest and the claims of a session use; the sessions themselves are keyed by
// the text the client sent (legacy: session_manager.go:122-142), so a progress
// request for that text finds the session and answers that text. A text that is
// not an id stays as it is.
func canon(text string) string {
	if v, err := id.Parse(text); err == nil {
		return v.String()
	}
	return text
}

// canon is canon for the steps of the cell: a method of its own state.
func (st *sessionsState) canon(text string) string { return canon(text) }

// Sessions is the memory of the upload sessions of one run generation: the
// machines upload-session and upload-chunk, one cell (DESIGN 5.4, 6.4). Every
// step of a session is one `cell.Do` that calls only the pure decisions of
// package upload and the methods of its own state; a step that changes or ends
// a session takes the next revision of its id and returns the manifest
// operation the caller puts on the writer's queue (amendment 111).
type Sessions struct {
	cell *cell.Cell[sessionsState]
}

// NewSessions makes the empty memory of a generation.
func NewSessions() *Sessions {
	return &Sessions{cell: cell.New(sessionsState{
		live: map[string]*entry{}, ended: map[string]bool{}, claims: map[string]bool{}, revision: map[string]uint64{},
	})}
}

// entry is one live session.
type entry struct {
	id          string
	filename    string
	totalSize   int64
	totalChunks int
	repository  string
	user        string
	contentType string
	fingerprint string
	state       upload.SessionState
	received    map[int]int64 // recorded chunk -> size
	registered  map[int]bool  // recorded chunks registered for the merge
	receiving   map[int]bool  // indexes whose receive has claimed them
	created     time.Time
	last        time.Time
}

type sessionsState struct {
	live     map[string]*entry
	ended    map[string]bool   // ids that ended in this generation (amendment 113)
	claims   map[string]bool   // ids the staging sweep claims (amendment 114)
	revision map[string]uint64 // manifest revisions, never reset by an end
}

// Snapshot is a copy of a live session, safe to read outside the cell.
type Snapshot struct {
	ID, Filename, ContentType, Fingerprint, Repository, User string
	TotalSize                                                int64
	TotalChunks                                              int
	State                                                    upload.SessionState
	Received                                                 []int // ascending
	Sizes                                                    map[int]int64
	BytesReceived                                            int64
	Created, Last                                            time.Time
}

// Status is the text of the session's state in the API.
func (s Snapshot) Status() string { return string(s.State) }

// Has reports whether chunk index is recorded.
func (s Snapshot) Has(index int) bool { _, ok := s.Sizes[index]; return ok }

// Progress is the fraction of the chunks received (legacy: GetSessionProgress).
func (s Snapshot) Progress() float64 {
	if s.TotalChunks == 0 {
		return 0
	}
	return float64(len(s.Received)) / float64(s.TotalChunks)
}

func (e *entry) snapshot() Snapshot {
	out := Snapshot{
		ID: e.id, Filename: e.filename, ContentType: e.contentType, Fingerprint: e.fingerprint, Repository: e.repository, User: e.user,
		TotalSize: e.totalSize, TotalChunks: e.totalChunks, State: e.state, Created: e.created, Last: e.last,
		Sizes: make(map[int]int64, len(e.received)),
	}
	for index, size := range e.received {
		out.Received = append(out.Received, index)
		out.Sizes[index] = size
		out.BytesReceived += size
	}
	slices.Sort(out.Received)
	return out
}

// manifest is the session as `session.json` holds it.
func (e *entry) manifest() repofs.UploadManifest {
	m := repofs.UploadManifest{
		SessionID: canon(e.id), Filename: e.filename, TotalSize: e.totalSize, TotalChunks: e.totalChunks,
		ContentType: e.contentType, ClientFingerprint: e.fingerprint, RepositoryID: e.repository, UserID: e.user,
		Status: string(e.state), CreatedAt: e.created, LastActivity: e.last, ChunkSizes: map[int]int64{},
	}
	for index, size := range e.received {
		m.ReceivedChunks = append(m.ReceivedChunks, index)
		m.ChunkSizes[index] = size
		m.BytesReceived += size
	}
	return m
}

func (st *sessionsState) stateOf(id string) upload.SessionState {
	if e, ok := st.live[id]; ok {
		return e.state
	}
	if st.ended[st.canon(id)] {
		return upload.SessionEnded
	}
	return upload.SessionNone
}

// next takes the next manifest revision of id.
func (st *sessionsState) next(id string) uint64 {
	id = st.canon(id)
	st.revision[id]++
	return st.revision[id]
}

// write is the manifest operation that records e as it is now.
func (st *sessionsState) write(e *entry) *ManifestOp {
	return &ManifestOp{ID: st.canon(e.id), Repository: e.repository, Revision: st.next(e.id), Kind: opWrite, Manifest: e.manifest(), Answer: newAnswer()}
}

// end removes e from the live map and remembers the end; the operation removes
// what the end leaves on disk.
func (st *sessionsState) end(e *entry, kind opKind) *ManifestOp {
	delete(st.live, e.id)
	st.ended[st.canon(e.id)] = true
	return &ManifestOp{ID: st.canon(e.id), Repository: e.repository, Revision: st.next(e.id), Kind: kind, Answer: newAnswer()}
}

// ResumeIn is what create-or-resume and implicit-create ask of the cell.
type ResumeIn struct {
	Request  upload.SessionRequest
	ID       string
	Content  string
	Print    string
	Implicit bool
	// Manifest is the manifest read on disk with the cell released (nil when
	// none or unreadable), Kept the chunks of it whose file has the recorded
	// size, Sizes their sizes.
	Manifest *upload.ManifestFacts
	Kept     []int
	Sizes    map[int]int64
	Now      time.Time
}

// Resumed is the answer of Resume.
type Resumed struct {
	Session Snapshot
	Kind    upload.ResumeKind
	Op      *ManifestOp
}

// Resume is `create-or-resume` and `implicit-create` (INV-13; amendments
// 113, 114): one cell step decides along upload-session whether the session is
// made fresh, restored from its manifest, or the live one returned. A refusal
// is upload.ErrBusy while the sweep claims the id.
func (s *Sessions) Resume(in ResumeIn) (Resumed, error) {
	type result struct {
		out Resumed
		err error
	}
	r := cell.Do(s.cell, func(st *sessionsState) result {
		out, err := st.resume(in)
		return result{out, err}
	})
	return r.out, r.err
}

func (st *sessionsState) resume(in ResumeIn) (Resumed, error) {
	d, err := upload.DecideResume(upload.ResumeFacts{
		State: st.stateOf(in.ID), Claimed: st.claims[st.canon(in.ID)], Manifest: in.Manifest, Request: in.Request, Implicit: in.Implicit,
	})
	if err != nil {
		return Resumed{}, err
	}
	switch d.Kind {
	case upload.ResumeLive:
		e := st.live[in.ID]
		if err := st.register(e); err != nil {
			return Resumed{}, err
		}
		return Resumed{Session: e.snapshot(), Kind: d.Kind}, nil
	case upload.ResumeRestore:
		// The restore is the manifest's session: its content type, fingerprint,
		// creation and last activity are kept, and nothing is written, because
		// the step changes nothing on disk (legacy: session_manager.go:126-133;
		// DESIGN 6.4; UploadSession.tla CDecide R: rev, op, snap unchanged,
		// "LastActivity is the manifest's"). A fingerprint the request names is
		// the caller's SetFingerprint, a mutation of its own (service.go:429-430).
		m := in.Manifest
		e := &entry{
			id: in.ID, filename: m.Filename, totalSize: m.TotalSize, totalChunks: m.TotalChunks,
			repository: m.Repository, user: m.User, contentType: m.ContentType, fingerprint: m.Fingerprint,
			state: d.State, received: map[int]int64{}, registered: map[int]bool{}, receiving: map[int]bool{},
			created: m.CreatedAt, last: m.LastActivity,
		}
		for _, index := range in.Kept {
			e.received[index] = in.Sizes[index]
		}
		if err := st.register(e); err != nil {
			return Resumed{}, err
		}
		st.live[in.ID] = e
		delete(st.ended, st.canon(in.ID))
		return Resumed{Session: e.snapshot(), Kind: d.Kind}, nil
	case upload.ResumeFresh:
		e := &entry{
			id: in.ID, filename: upload.PortableFilename(in.Request.Filename), totalSize: in.Request.TotalSize, totalChunks: in.Request.TotalChunks,
			repository: in.Request.Repository, user: in.Request.User, contentType: in.Content, fingerprint: in.Print,
			state: d.State, received: map[int]int64{}, registered: map[int]bool{}, receiving: map[int]bool{},
			created: in.Now, last: in.Now,
		}
		st.live[in.ID] = e
		delete(st.ended, st.canon(in.ID))
		return Resumed{Session: e.snapshot(), Kind: d.Kind, Op: st.write(e)}, nil
	}
	return Resumed{}, upload.ErrInvalid
}

// register is upload-chunk `register`: every recorded chunk is registered for
// the merge, each through its cell. A step the table does not take changes
// nothing and is the error (a defect of the table).
func (st *sessionsState) register(e *entry) error {
	var todo []int
	for index := range e.received {
		if e.registered[index] {
			continue
		}
		if err := upload.Take(upload.ChunkTable, upload.ChunkStagedRecorded, upload.ChunkOnRegister, upload.ChunkRegisteredForMerge); err != nil {
			return err
		}
		todo = append(todo, index)
	}
	for _, index := range todo {
		e.registered[index] = true
	}
	return nil
}

// meta is what the batch metadata guard compares of a live session.
func (e *entry) meta() upload.SessionMeta {
	return upload.SessionMeta{Repository: e.repository, User: e.user, Filename: e.filename, TotalChunks: e.totalChunks}
}

// Get is a copy of a live session.
func (s *Sessions) Get(id string) (Snapshot, bool) {
	type result struct {
		snap Snapshot
		ok   bool
	}
	r := cell.Do(s.cell, func(st *sessionsState) result {
		e, ok := st.live[id]
		if !ok {
			return result{}
		}
		return result{e.snapshot(), true}
	})
	return r.snap, r.ok
}

// SetFingerprint records the client's fingerprint of a live session; the
// manifest operation is nil for a session that is not live.
func (s *Sessions) SetFingerprint(id, fingerprint string, now time.Time) *ManifestOp {
	return cell.Do(s.cell, func(st *sessionsState) *ManifestOp {
		e, ok := st.live[id]
		if !ok {
			return nil
		}
		e.fingerprint, e.last = fingerprint, now
		return st.write(e)
	})
}

// ErrNoSession is a step for an id that is not live.
var ErrNoSession = errors.New("upload: no such session")

// Claim is the first step of a receive (`receive`, `receive-duplicate`;
// amendment 116), one cell step for the file part of index that names the
// metadata part. First the batch metadata guard (upload-session
// metadata-mismatch, amendment 521), on the live session before its index is
// looked up: a part that names another user, Repository, chunk count or file
// name is refused with upload.ErrMetadataMismatch joined to the cell's refusal,
// and nothing changes, a part of an index already received included. Then a
// recorded index is skipped and stays as it is (dup); an index another receive
// holds is upload.ErrChunkClaimed; otherwise the receive holds the index and
// the session takes chunk-staged. The operation records that. An id that is not
// live is ErrNoSession.
func (s *Sessions) Claim(id string, index int, part upload.SessionMeta, now time.Time) (dup bool, op *ManifestOp, err error) {
	type result struct {
		dup bool
		op  *ManifestOp
		err error
	}
	r := cell.Do(s.cell, func(st *sessionsState) result {
		dup, op, err := st.claim(id, index, part, now)
		return result{dup, op, err}
	})
	return r.dup, r.op, r.err
}

func (st *sessionsState) claim(id string, index int, part upload.SessionMeta, now time.Time) (bool, *ManifestOp, error) {
	e, ok := st.live[id]
	if !ok {
		return false, nil, ErrNoSession
	}
	// A live session is pending, uploading or merging: the guard's cells that
	// compare (amendment 521).
	if err := upload.DecideMetadata(upload.MetadataFacts{State: e.state, Session: e.meta(), Part: part}); err != nil {
		return false, nil, err
	}
	_, recorded := e.received[index]
	cs := upload.ChunkAbsent
	if recorded {
		cs = upload.ChunkStagedRecorded
		if e.registered[index] {
			cs = upload.ChunkRegisteredForMerge
		}
	}
	if recorded {
		// receive-duplicate: the part is drained and ignored.
		if _, _, err := upload.DecideReceive(cs, false); err != nil {
			return false, nil, err
		}
		return true, nil, nil
	}
	if _, _, err := upload.DecideReceive(cs, e.receiving[index]); err != nil {
		return false, nil, err
	}
	// The old part writes `uploading` before it stages and again with the
	// record: one step's outcome, read here and at Record with no state between
	// (sweep of batch 22).
	to, err := upload.SessionAfter(e.state, upload.SessionOnChunkStaged)
	if err != nil {
		return false, nil, err
	}
	// Every claim refreshes the session's last activity and writes its
	// manifest, whatever the state was: the old `UpdateSessionStatus` before the
	// part stages goes through `mutate`, which sets LastActivity and writes
	// (legacy: service.go:555, session_manager.go:176-185). An `uploading`
	// session idle past the timeout is then not expired while its part stages.
	// The old expiry looks at LastActivity alone (session_manager.go:259-270),
	// so a receive in flight does not otherwise hold it.
	e.receiving[index] = true
	e.state, e.last = to, now
	return false, st.write(e), nil
}

// Release gives the index back when its receive failed before it was recorded.
func (s *Sessions) Release(id string, index int) {
	cell.Do(s.cell, func(st *sessionsState) struct{} {
		if e, ok := st.live[id]; ok {
			delete(e.receiving, index)
		}
		return struct{}{}
	})
}

// Record is `chunk-staged`: the chunk is recorded with its size, the session is
// `uploading`. The operation is the manifest the request waits for ("failed to
// persist upload session").
func (s *Sessions) Record(id string, index int, size int64, now time.Time) (*ManifestOp, error) {
	type result struct {
		op  *ManifestOp
		err error
	}
	r := cell.Do(s.cell, func(st *sessionsState) result {
		e, ok := st.live[id]
		if !ok {
			return result{nil, ErrNoSession}
		}
		to, err := upload.SessionAfter(e.state, upload.SessionOnChunkStaged)
		delete(e.receiving, index)
		if err != nil {
			return result{nil, err}
		}
		if _, dup := e.received[index]; !dup {
			e.received[index] = size
		}
		e.state, e.last = to, now
		return result{st.write(e), nil}
	})
	return r.op, r.err
}

// Finish is the one cell step of a batch request's end for a chunked session
// (amendment 117): it registers every recorded chunk and takes
// `all-chunks-merge` only when every chunk is registered; the session is then
// `merging`. complete says whether the merge starts. A session the cell
// refuses the merge (one already `merging` in another request's end) is not
// complete; a step the table does not take is the error.
func (s *Sessions) Finish(id string, now time.Time) (snap Snapshot, complete bool, op *ManifestOp, ok bool, err error) {
	type result struct {
		snap     Snapshot
		complete bool
		op       *ManifestOp
		ok       bool
		err      error
	}
	r := cell.Do(s.cell, func(st *sessionsState) result {
		e, live := st.live[id]
		if !live {
			return result{}
		}
		if err := st.register(e); err != nil {
			return result{ok: true, err: err}
		}
		registered := make([]int, 0, len(e.registered))
		for index := range e.registered {
			registered = append(registered, index)
		}
		var op *ManifestOp
		complete := upload.HasAllChunks(registered, e.totalChunks) && len(e.received) == e.totalChunks
		if complete {
			to, err := upload.SessionAfter(e.state, upload.SessionOnAllChunksMerge)
			switch {
			case err == nil:
				e.state, e.last = to, now
				op = st.write(e)
			case upload.Refused(err) && !errors.Is(err, upload.ErrTarget):
				complete = false
			default:
				return result{ok: true, err: err}
			}
		}
		return result{e.snapshot(), complete, op, true, nil}
	})
	return r.snap, r.complete, r.op, r.ok, r.err
}

// Settle is the end of a merge or of a single file: `merge-ok` and
// `single-complete` end the session (its manifest is removed), `merge-busy`
// returns it to `uploading` with its chunks, `merge-failed` ends it (the
// caller has quarantined its directory, which took the manifest with it). An id
// no longer live is nothing (legacy: EndSession of an absent id); a cell that
// refuses the event is the error, and the session is left as it is.
func (s *Sessions) Settle(id string, ev upload.SessionEvent, now time.Time) (*ManifestOp, error) {
	type result struct {
		op  *ManifestOp
		err error
	}
	r := cell.Do(s.cell, func(st *sessionsState) result {
		e, ok := st.live[id]
		if !ok {
			return result{}
		}
		to, err := upload.SessionAfter(e.state, ev)
		if err != nil {
			return result{nil, err}
		}
		if to == upload.SessionEnded {
			return result{st.end(e, opRemoveManifest), nil}
		}
		e.state, e.last = to, now
		return result{st.write(e), nil}
	})
	return r.op, r.err
}

// Expired is `expire`: every pending or uploading session idle longer than
// upload.SessionIdleTimeout ends, and its whole directory is removed; a merging
// session stays. A cell step that errs leaves its session as it is and is
// joined into the error; the other sessions are still stepped.
func (s *Sessions) Expired(now time.Time) ([]*ManifestOp, error) {
	type result struct {
		ops []*ManifestOp
		err error
	}
	r := cell.Do(s.cell, func(st *sessionsState) result {
		var ops []*ManifestOp
		var errs []error
		for _, e := range st.sorted() {
			if !upload.Idle(e.last, now) {
				continue // no expire event: the session is not stepped
			}
			to, err := upload.ExpireAfter(e.state)
			if err != nil {
				errs = append(errs, fmt.Errorf("expire session %s: %w", e.id, err))
				continue
			}
			if to == upload.SessionEnded {
				ops = append(ops, st.end(e, opRemoveDir))
			}
		}
		return result{ops, errors.Join(errs...)}
	})
	return r.ops, r.err
}

func (st *sessionsState) sorted() []*entry {
	out := make([]*entry, 0, len(st.live))
	for _, e := range st.live {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b *entry) int {
		switch {
		case a.id < b.id:
			return -1
		case a.id > b.id:
			return 1
		}
		return 0
	})
	return out
}

// Directory is a session directory of a Repository as the sweep read it: the
// instant of its newest file, and whether a pending staging commit names a
// staged file of it.
type Directory struct {
	ID      string
	Newest  time.Time
	Pending bool
}

// SweepClaim is the first cell step of `upload-staging-sweep` (amendment 114):
// it claims every directory it may remove (upload.SweepMayRemove over the live
// sessions and the claims of other steps) so a create for the id is refused
// busy until SweepRelease.
func (s *Sessions) SweepClaim(dirs []Directory, now time.Time) []string {
	return cell.Do(s.cell, func(st *sessionsState) []string {
		var claimed []string
		liveDirs := map[string]bool{}
		for sid := range st.live {
			liveDirs[st.canon(sid)] = true
		}
		for _, d := range dirs {
			live := liveDirs[st.canon(d.ID)]
			if upload.SweepMayRemove(upload.SweepFacts{Live: live, Pending: d.Pending, Claimed: st.claims[st.canon(d.ID)], Newest: d.Newest, Now: now}) {
				st.claims[st.canon(d.ID)] = true
				claimed = append(claimed, d.ID)
			}
		}
		return claimed
	})
}

// SweepRelease is the second step: the claims are returned and every id whose
// directory was removed is recorded as ended for the generation. A cell step
// that errs records nothing for its id and is joined into the error.
func (s *Sessions) SweepRelease(claimed []string, removed map[string]bool) error {
	return cell.Do(s.cell, func(st *sessionsState) error {
		var errs []error
		liveDirs := map[string]bool{}
		for sid := range st.live {
			liveDirs[st.canon(sid)] = true
		}
		for _, sid := range claimed {
			delete(st.claims, st.canon(sid))
			state := st.stateOf(sid)
			if liveDirs[st.canon(sid)] {
				continue
			}
			to, err := upload.SweepResult(state, removed[sid])
			if err != nil {
				errs = append(errs, fmt.Errorf("sweep session %s: %w", sid, err))
				continue
			}
			if to == upload.SessionEnded && state == upload.SessionNone {
				st.ended[st.canon(sid)] = true
			}
		}
		return errors.Join(errs...)
	})
}

// LiveIDs are the ids of the live sessions.
func (s *Sessions) LiveIDs() []string {
	return cell.Do(s.cell, func(st *sessionsState) []string {
		out := make([]string, 0, len(st.live))
		for id := range st.live {
			out = append(out, id)
		}
		slices.Sort(out)
		return out
	})
}

// UsedSince is whether a live session had a part, or was made, after t, or has
// one on the way or is merged now.
func (s *Sessions) UsedSince(t time.Time) bool {
	return cell.Do(s.cell, func(st *sessionsState) bool {
		for _, e := range st.live {
			if e.last.After(t) || len(e.receiving) > 0 || e.state == upload.SessionMerging {
				return true
			}
		}
		return false
	})
}

// ProgressOf is the read of the progress route: the sessions of user that are
// named by ids (all of the user's when ids is empty), in session-id order, and
// the number of live sessions of everyone (legacy: GetActiveSessionCount). It
// is data to data, wired into Reads as a method value.
func (s *Sessions) ProgressOf(user string, ids []string, all bool) ([]Snapshot, int) {
	type result struct {
		snaps  []Snapshot
		active int
	}
	r := cell.Do(s.cell, func(st *sessionsState) result {
		var out []Snapshot
		if all {
			for _, e := range st.sorted() {
				if e.user == user {
					out = append(out, e.snapshot())
				}
			}
		} else {
			for _, id := range ids {
				if e, ok := st.live[id]; ok && e.user == user {
					out = append(out, e.snapshot())
				}
			}
		}
		return result{out, len(st.live)}
	})
	return r.snaps, r.active
}
