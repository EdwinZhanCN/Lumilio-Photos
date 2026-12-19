package upload

import (
	"errors"
	"path"
	"strings"
	"time"
)

// ErrBusy is a session request refused because the staging sweep claims the id
// (INV-52), or because a Repository is busy; the ops answer `repository/busy`
// (DESIGN 9.4). The session is never queued.
var ErrBusy = errors.New("upload: repository busy")

// PortableFilename is the portable base name of a client filename: `\`
// replaced by `/`, then path.Base, not trimmed (contract 5, `legacy:
// session_manager.go:137,342-344`).
func PortableFilename(name string) string {
	return path.Base(strings.ReplaceAll(name, `\`, "/"))
}

// SessionRequest is what a create-or-resume names.
type SessionRequest struct {
	Repository  string
	User        string
	Filename    string // as the client sent it
	TotalSize   int64
	TotalChunks int
}

// ManifestFacts is what the decision reads of a manifest on disk
// (repofs.UploadManifest): read with the cell released, decided in one step
// (amendment 113). ContentType, Fingerprint, CreatedAt and LastActivity are
// not decided on; a restore keeps them as the manifest holds them (legacy:
// session_manager.go:126-133 keeps the unmarshalled session, :423-425).
type ManifestFacts struct {
	Repository   string
	User         string
	Filename     string
	TotalSize    int64
	TotalChunks  int
	Status       string
	ContentType  string
	Fingerprint  string
	CreatedAt    time.Time
	LastActivity time.Time
}

// Matches reports whether a manifest may be restored for a request: filename,
// size, chunk count and user are those of the request and the manifest belongs
// to the same Repository (legacy: session_manager.go:126-135, 421-423).
func (m ManifestFacts) Matches(r SessionRequest) bool {
	return m.Repository == r.Repository && m.User == r.User &&
		m.Filename == PortableFilename(r.Filename) &&
		m.TotalSize == r.TotalSize && m.TotalChunks == r.TotalChunks
}

// RestoredState is the state a manifest restores to. A manifest that reads
// `merging` is restored `uploading` with the chunks it lists, because the
// merge did not complete (amendment 112). `pending` stays pending.
//
// TODO(port): a manifest status the design names no state for (`failed`, which
// only SetSessionError wrote, or any other text the contract says readers must
// accept) restores `uploading`, the most conservative state the table allows: the
// chunks the manifest lists are still checked against the disk.
func (m ManifestFacts) RestoredState() SessionState {
	if m.Status == "pending" {
		return SessionPending
	}
	return SessionUploading
}

// ResumeKind is what a create-or-resume does.
type ResumeKind uint8

const (
	// ResumeFresh makes a new session in `pending`, replacing a live pending one.
	ResumeFresh ResumeKind = iota + 1
	// ResumeRestore makes the session the manifest holds.
	ResumeRestore
	// ResumeLive returns the live session as it is.
	ResumeLive
)

// Resume is the decision of create-or-resume or implicit-create: the kind and
// the state the session is in afterwards.
type Resume struct {
	Kind  ResumeKind
	State SessionState
}

// ResumeFacts are the facts of one create-or-resume, read in one cell step.
type ResumeFacts struct {
	// State is the session's state in ops.Sessions: SessionNone for an id
	// neither live nor ended this generation, SessionEnded for one that ended.
	State SessionState
	// Claimed is whether the staging sweep claims the id.
	Claimed bool
	// Manifest is the manifest read on disk, nil when none or unreadable.
	Manifest *ManifestFacts
	Request  SessionRequest
	// Implicit is the batch request for an unknown non-chunk session id
	// (implicit-create). It restores a matching manifest as create-or-resume
	// does: the request names total size 0 and one chunk, so only a manifest
	// an earlier implicit create of the id wrote matches (amendment 501).
	Implicit bool
}

// DecideResume decides create-or-resume and implicit-create along
// upload-session (INV-13; amendments 113, 114, 501). An id the sweep claims is
// ErrBusy, joined with the table's refusal. A manifest is restored only for an
// id that is neither live nor ended this generation, and never over a live
// pending entry; a live uploading or merging session is returned, not replaced.
// An implicit create restores a matching manifest like create-or-resume
// (`legacy: service.go:531` calls the same CreateSession,
// `session_manager.go:126-134`); over a live session it is refused.
func DecideResume(f ResumeFacts) (Resume, error) {
	ev := SessionOnCreateOrResume
	if f.Implicit {
		ev = SessionOnImplicitCreate
	}
	if f.Claimed && (f.State == SessionNone || f.State == SessionEnded) {
		_, err := decide(SessionTable, f.State, ev, f.State, ErrBusy)
		return Resume{}, err
	}
	switch f.State {
	case SessionNone:
		if f.Manifest != nil && f.Manifest.Matches(f.Request) {
			to, err := decide(SessionTable, f.State, ev, f.Manifest.RestoredState(), nil)
			return Resume{Kind: ResumeRestore, State: to}, err
		}
		to, err := decide(SessionTable, f.State, ev, SessionPending, nil)
		return Resume{Kind: ResumeFresh, State: to}, err
	case SessionEnded:
		to, err := decide(SessionTable, f.State, ev, SessionPending, nil)
		return Resume{Kind: ResumeFresh, State: to}, err
	case SessionPending:
		to, err := decide(SessionTable, f.State, ev, SessionPending, nil)
		return Resume{Kind: ResumeFresh, State: to}, err
	case SessionUploading, SessionMerging:
		to, err := decide(SessionTable, f.State, ev, f.State, nil)
		return Resume{Kind: ResumeLive, State: to}, err
	}
	// Unreachable for a state of the table: a value outside it is a defect of the caller.
	return Resume{}, ErrInvalid
}

// Idle reports whether the expiry check meets a session as idle: its last
// activity is longer than SessionIdleTimeout ago. Only an idle session takes
// the event `expire` (upload-session: "Idle longer than 30 minutes"); a session
// that is not idle takes no event and is not stepped.
func Idle(lastActivity, now time.Time) bool {
	return now.Sub(lastActivity) > SessionIdleTimeout
}

// ExpireAfter is upload-session `expire` for an idle session (Idle): the state
// is the cell's one outcome. A pending or uploading session ends; a merging
// one stays merging (accepted open item, expiry skips it); a state whose cell
// names no single state answers the table's refusal or ErrTarget.
func ExpireAfter(s SessionState) (SessionState, error) {
	return after(SessionTable, s, SessionOnExpire)
}

// SweepFacts are the facts the staging sweep reads about one session directory
// of a Repository (amendment 114; legacy: session_manager.go:282-303,
// storage/staging_manager.go:303-317).
type SweepFacts struct {
	// Live is a live session of ops.Sessions has the id.
	Live bool
	// Pending is a repository_staging_commits row that is not terminal names a
	// staged file of the directory.
	Pending bool
	// Claimed is another step of the sweep already claims the id.
	Claimed bool
	// Newest is the modification time of the newest file of the directory.
	Newest time.Time
	Now    time.Time
}

// SweepMayRemove reports whether the sweep may claim the directory and remove
// it: nothing live, nothing pending, not claimed, and idle for longer than
// StagingMaxAge.
func SweepMayRemove(f SweepFacts) bool {
	return !f.Live && !f.Pending && !f.Claimed && f.Now.Sub(f.Newest) > StagingMaxAge
}

// SweepResult is the state of a session id after the sweep's second cell step:
// an id whose directory it removed is `(ended)` for the generation; a live one
// is not touched.
//
// The state is the cell's (one step of upload-session staging-sweep). A pair
// whose cell does not name the state (a live session whose directory was
// removed) answers ErrTarget, and the caller records nothing.
func SweepResult(s SessionState, removed bool) (SessionState, error) {
	want := s
	if s == SessionNone && removed {
		want = SessionEnded
	}
	return decide(SessionTable, s, SessionOnStagingSweep, want, nil)
}

// MergeEvent is the session event of the end of a merge: ok, a Repository
// refused busy (the chunks stay for the retry), or any other error.
func MergeEvent(ok, busy bool) SessionEvent {
	switch {
	case ok:
		return SessionOnMergeOk
	case busy:
		return SessionOnMergeBusy
	}
	return SessionOnMergeFailed
}

// SessionAfter is the state a session event leaves a live session in, for the
// events whose cell has one outcome; it asks the table and returns its
// refusal. For a cell with several outcomes the caller names the one it took
// through Take.
func SessionAfter(from SessionState, ev SessionEvent) (SessionState, error) {
	return after(SessionTable, from, ev)
}

// ErrMetadataMismatch is the batch metadata guard's refusal: a file part names
// a live session whose user, Repository, chunk count or portable filename is
// not the part's (upload-session metadata-mismatch, amendment 521; legacy:
// service.go:533-537). The batch answers it as an invalid upload, 400 for the
// whole request (legacy: uploads.go:256-257).
var ErrMetadataMismatch = errors.New("upload session metadata mismatch")

// SessionMeta is what the batch metadata guard compares: the Repository, the
// user, the filename and the chunk count.
type SessionMeta struct {
	Repository  string
	User        string
	Filename    string
	TotalChunks int
}

// MetadataFacts are the facts of the guard, read in the cell step that claims
// the part's index, first, before the index is looked up (amendment 521).
type MetadataFacts struct {
	// State is the session's state in ops.Sessions.
	State SessionState
	// Session is the live session's metadata; its Filename is the portable
	// filename the session was made with.
	Session SessionMeta
	// Part is what the file part names; its Filename is as the client sent it.
	Part SessionMeta
}

// mismatch reports whether the part names other metadata than the session
// (legacy: service.go:534).
func (f MetadataFacts) mismatch() bool {
	return f.Session.User != f.Part.User || f.Session.Repository != f.Part.Repository ||
		f.Session.TotalChunks != f.Part.TotalChunks || f.Session.Filename != PortableFilename(f.Part.Filename)
}

// DecideMetadata decides the batch metadata guard along upload-session
// (amendment 521). A part that matches its live session raises no event and
// the claim goes on (nil). A part that does not raises metadata-mismatch,
// which every cell refuses and which moves no state: on a live session the
// refusal is ErrMetadataMismatch joined with the cell's; on (no session) and
// (ended), where no live session is there to compare and the cell says the
// event is unreachable, it is the cell's refusal alone, a defect of the caller
// and never the guard's 400.
func DecideMetadata(f MetadataFacts) error {
	switch f.State {
	case SessionPending, SessionUploading, SessionMerging:
		if !f.mismatch() {
			return nil
		}
		_, err := decide(SessionTable, f.State, SessionOnMetadataMismatch, f.State, ErrMetadataMismatch)
		return err
	case SessionNone, SessionEnded:
		_, err := decide(SessionTable, f.State, SessionOnMetadataMismatch, f.State, nil)
		return err
	}
	// Unreachable for a state of the table: a value outside it is a defect of the caller.
	return ErrInvalid
}
