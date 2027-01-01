package store

import (
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
)

// Playlists is the only writer of music_playlists and music_playlist_entries.
// A playlist has no machine (DESIGN 5.4): its revision moves with every change
// of its entries, and a writer names the revision it read.
type Playlists struct{}

// AgentPlaylist is the confirmed effect of an agent that saves a selection of
// tracks as a playlist, or adds them to one.
type AgentPlaylist struct {
	// Effect is the confirmed effect; the playlist and entry ids derive from
	// it, so the same effect never makes two of them.
	Effect id.ID
	Tracks []id.ID
	// Title names a new playlist; Target adds to an existing one instead, at
	// Revision.
	Title        string
	Target       id.ID
	Revision     int64
	SkipExisting bool
}

// playlistOf is a playlist with the number of its entries and how long they
// play, as SelectPlaylist reads it; PlaylistPage's rows convert to this one.
func playlistOf(r selectPlaylistRow) (music.Playlist, error) {
	p := music.Playlist{Owner: owner.UserID(r.OwnerID), Title: r.Title, Description: r.Description,
		Revision: r.Revision, EntryCount: r.EntryCount, Duration: r.Duration, UpdatedAt: r.UpdatedAt.Time}
	var err error
	if p.ID, err = parseID(r.PlaylistID); err != nil {
		return music.Playlist{}, err
	}
	return p, nil
}

func getPlaylist(q db.Query, user owner.UserID, playlist id.ID) (music.Playlist, error) {
	r, err := selectPlaylist(q, selectPlaylistParams{PlaylistID: idParam(playlist), OwnerID: int64(user)})
	if noRows(err) {
		return music.Playlist{}, music.ErrNotFound
	}
	if err != nil {
		return music.Playlist{}, err
	}
	return playlistOf(r)
}

// List is GET /music/playlists: the owner's playlists, newest change first.
// The cover shown for a playlist is derived by the reader from thumbnails, a
// later unit's table.
//
// TODO(port): the playlist cover (ListMusicPlaylists cover_asset_id) joins
// thumbnails of pipeline/store, built after this unit; music-svc composes it.
func (Playlists) List(scope owner.Scope, limit, offset int) db.Read[music.Page[music.Playlist]] {
	return func(q db.Query) (music.Page[music.Playlist], error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Page[music.Playlist]{}, err
		}
		limit, offset = music.ClampPage(limit, offset)
		rows, err := playlistPage(q, playlistPageParams{OwnerID: int64(user), Limit: int64(limit), Offset: int64(offset)})
		if err != nil {
			return music.Page[music.Playlist]{}, err
		}
		items := []music.Playlist{}
		for _, r := range rows {
			p, err := playlistOf(selectPlaylistRow(r))
			if err != nil {
				return music.Page[music.Playlist]{}, err
			}
			items = append(items, p)
		}
		count, err := countPlaylists(q, countPlaylistsParams{OwnerID: int64(user)})
		if err != nil {
			return music.Page[music.Playlist]{}, err
		}
		total := count.Total
		return music.Page[music.Playlist]{Items: items, Total: total, Offset: offset, Limit: limit}, nil
	}
}

// Get is GET /music/playlists/{id}.
func (Playlists) Get(scope owner.Scope, playlist id.ID) db.Read[music.Playlist] {
	return func(q db.Query) (music.Playlist, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Playlist{}, err
		}
		return getPlaylist(q, user, playlist)
	}
}

// Lookup finds the owner's playlists whose title contains query, by title, at
// most 20 (the agent's playlist lookup).
func (Playlists) Lookup(scope owner.Scope, query string) db.Read[[]music.Playlist] {
	return func(q db.Query) ([]music.Playlist, error) {
		user, err := userOf(scope)
		if err != nil {
			return nil, err
		}
		rows, err := lookupPlaylists(q, lookupPlaylistsParams{OwnerID: int64(user), Query: query})
		if err != nil {
			return nil, err
		}
		out := []music.Playlist{}
		for _, r := range rows {
			p := music.Playlist{Owner: user, Title: r.Title, Revision: r.Revision}
			if p.ID, err = parseID(r.PlaylistID); err != nil {
				return nil, err
			}
			out = append(out, p)
		}
		return out, nil
	}
}

// Create is POST /music/playlists.
func (Playlists) Create(scope owner.Scope, title, description string) db.Write[music.Playlist] {
	return func(tx db.Tx) (music.Playlist, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Playlist{}, err
		}
		title = strings.TrimSpace(title)
		if title == "" {
			return music.Playlist{}, fmt.Errorf("%w: playlist title is required", music.ErrInvalid)
		}
		pid := tx.NewID()
		if err := insertPlaylist(tx, user, pid, title, strings.TrimSpace(description)); err != nil {
			return music.Playlist{}, err
		}
		return getPlaylist(tx, user, pid)
	}
}

func insertPlaylist(tx db.Tx, user owner.UserID, playlist id.ID, title, description string) error {
	if err := createPlaylist(tx, createPlaylistParams{PlaylistID: idParam(playlist), OwnerID: int64(user), Title: title,
		Description: description, CreatedAt: micros(tx.Now())}); err != nil {
		return fmt.Errorf("create music playlist: %w", err)
	}
	return nil
}

// Update is PATCH /music/playlists/{id}: the title and description are set
// with the playlist's revision.
func (Playlists) Update(scope owner.Scope, playlist id.ID, title, description string, revision int64) db.Write[music.Playlist] {
	return func(tx db.Tx) (music.Playlist, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Playlist{}, err
		}
		cur, err := getPlaylist(tx, user, playlist)
		if err != nil {
			return music.Playlist{}, err
		}
		revision = expect(cur.Revision, revision)
		title = strings.TrimSpace(title)
		if title == "" {
			return music.Playlist{}, fmt.Errorf("%w: playlist title is required", music.ErrInvalid)
		}
		n, err := updatePlaylistRow(tx, updatePlaylistRowParams{PlaylistID: idParam(playlist), OwnerID: int64(user),
			Revision: revision, Title: title, Description: strings.TrimSpace(description), UpdatedAt: micros(tx.Now())})
		if err != nil {
			return music.Playlist{}, fmt.Errorf("update music playlist: %w", err)
		}
		if n == 0 {
			return music.Playlist{}, music.ErrConflict
		}
		return getPlaylist(tx, user, playlist)
	}
}

// Delete is DELETE /music/playlists/{id}; its entries go with it.
func (Playlists) Delete(scope owner.Scope, playlist id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(scope)
		if err != nil {
			return struct{}{}, err
		}
		if _, err := getPlaylist(tx, user, playlist); err != nil {
			return struct{}{}, err
		}
		if err := deletePlaylist(tx, deletePlaylistParams{PlaylistID: idParam(playlist), OwnerID: int64(user)}); err != nil {
			return struct{}{}, fmt.Errorf("delete music playlist: %w", err)
		}
		return struct{}{}, nil
	}
}

type entryRow struct {
	entry      music.PlaylistEntry
	trackTitle *string
	lifecycle  *string
}

func listEntryRows(q db.Query, user owner.UserID, playlist id.ID) ([]entryRow, error) {
	rows, err := entryRows(q, entryRowsParams{PlaylistID: idParam(playlist), OwnerID: int64(user)})
	if err != nil {
		return nil, err
	}
	var out []entryRow
	for _, row := range rows {
		r := entryRow{entry: music.PlaylistEntry{ID: row.EntryID, SavedTitle: row.SavedTitle, Position: row.Position,
			IdempotencyKey: row.IdempotencyKey}, trackTitle: row.Title, lifecycle: row.LifecycleState}
		if r.entry.Playlist, err = parseID(row.PlaylistID); err != nil {
			return nil, err
		}
		if r.entry.Track, err = parseOptID(row.TrackID); err != nil {
			return nil, err
		}
		r.entry.Available = row.TrackID != nil && r.trackTitle != nil && r.lifecycle != nil && *r.lifecycle == "active"
		out = append(out, r)
	}
	return out, nil
}

func playlistEntries(q db.Query, user owner.UserID, playlist id.ID) ([]music.PlaylistEntry, error) {
	if _, err := getPlaylist(q, user, playlist); err != nil {
		return nil, err
	}
	rows, err := listEntryRows(q, user, playlist)
	if err != nil {
		return nil, err
	}
	out := make([]music.PlaylistEntry, 0, len(rows))
	for _, r := range rows {
		e := r.entry
		if e.Available {
			t, err := getTrack(q, user, e.Track)
			switch {
			case err == nil:
				e.TrackValue = &t
			case errors.Is(err, music.ErrNotFound):
				e.Available = false
			default:
				return nil, err
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// Entries is GET /music/playlists/{id}/entries: the entries in order, each
// with its track when it is still available.
func (Playlists) Entries(scope owner.Scope, playlist id.ID) db.Read[[]music.PlaylistEntry] {
	return func(q db.Query) ([]music.PlaylistEntry, error) {
		user, err := userOf(scope)
		if err != nil {
			return nil, err
		}
		return playlistEntries(q, user, playlist)
	}
}

// bumpRevision moves a playlist's revision on from the one the writer read: a
// playlist that is not at that revision is music.ErrConflict.
func bumpRevision(tx db.Tx, user owner.UserID, playlist id.ID, expected int64) error {
	n, err := bumpPlaylist(tx, bumpPlaylistParams{PlaylistID: idParam(playlist), OwnerID: int64(user), Revision: expected,
		UpdatedAt: micros(tx.Now())})
	if err != nil {
		return fmt.Errorf("bump playlist revision: %w", err)
	}
	if n == 0 {
		return music.ErrConflict
	}
	return nil
}

// AddEntry is POST /music/playlists/{id}/entries: the track is appended at the
// next position and the playlist's revision moves on. A key the playlist
// already holds answers with that entry and changes nothing. The track must
// exist for the owner; the playlist must be at the revision named (0 or less
// names the current one).
func (Playlists) AddEntry(scope owner.Scope, playlist, track id.ID, idempotencyKey string, savedTitle *string, revision int64) db.Write[music.PlaylistEntry] {
	return func(tx db.Tx) (music.PlaylistEntry, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.PlaylistEntry{}, err
		}
		cur, err := getPlaylist(tx, user, playlist)
		if err != nil {
			return music.PlaylistEntry{}, err
		}
		t, err := getTrack(tx, user, track)
		if err != nil {
			return music.PlaylistEntry{}, err
		}
		revision = expect(cur.Revision, revision)
		key := strings.TrimSpace(idempotencyKey)
		var entryID string
		if key != "" {
			r, err := entryByKey(tx, entryByKeyParams{PlaylistID: idParam(playlist), IdempotencyKey: &key, OwnerID: int64(user)})
			if err != nil && !noRows(err) {
				return music.PlaylistEntry{}, err
			}
			entryID = r.EntryID
		}
		if entryID == "" {
			if cur.Revision != revision {
				return music.PlaylistEntry{}, music.ErrConflict
			}
			next, err := nextPosition(tx, nextPositionParams{PlaylistID: idParam(playlist)})
			if err != nil {
				return music.PlaylistEntry{}, err
			}
			saved := t.Title
			if savedTitle != nil {
				saved = strings.TrimSpace(*savedTitle)
			}
			entryID = tx.NewID().String()
			tid := idParam(track)
			if err := createPlaylistEntry(tx, createPlaylistEntryParams{EntryID: entryID, PlaylistID: idParam(playlist), TrackID: &tid,
				SavedTitle: saved, Position: next.NextPosition, IdempotencyKey: optText(key), CreatedAt: micros(tx.Now())}); err != nil {
				return music.PlaylistEntry{}, fmt.Errorf("add playlist entry: %w", err)
			}
			if err := bumpRevision(tx, user, playlist, revision); err != nil {
				return music.PlaylistEntry{}, err
			}
		}
		entries, err := playlistEntries(tx, user, playlist)
		if err != nil {
			return music.PlaylistEntry{}, err
		}
		for _, e := range entries {
			if e.ID == entryID {
				return e, nil
			}
		}
		return music.PlaylistEntry{}, music.ErrNotFound
	}
}

// RemoveEntry is DELETE /music/playlists/{id}/entries/{entryId}: the entry
// goes, the others close up in order, and the revision moves on.
func (Playlists) RemoveEntry(scope owner.Scope, playlist id.ID, entry string, revision int64) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(scope)
		if err != nil {
			return struct{}{}, err
		}
		cur, err := getPlaylist(tx, user, playlist)
		if err != nil {
			return struct{}{}, err
		}
		revision = expect(cur.Revision, revision)
		if cur.Revision != revision {
			return struct{}{}, music.ErrConflict
		}
		rows, err := listEntryRows(tx, user, playlist)
		if err != nil {
			return struct{}{}, err
		}
		found := false
		for _, r := range rows {
			found = found || r.entry.ID == entry
		}
		if !found {
			return struct{}{}, music.ErrNotFound
		}
		if err := deletePlaylistEntry(tx, deletePlaylistEntryParams{EntryID: entry, PlaylistID: idParam(playlist)}); err != nil {
			return struct{}{}, fmt.Errorf("delete playlist entry: %w", err)
		}
		position := int64(0)
		for _, r := range rows {
			if r.entry.ID == entry {
				continue
			}
			if err := setPosition(tx, playlist, r.entry.ID, position); err != nil {
				return struct{}{}, err
			}
			position++
		}
		return struct{}{}, bumpRevision(tx, user, playlist, revision)
	}
}

func setPosition(tx db.Tx, playlist id.ID, entry string, position int64) error {
	if err := moveEntry(tx, moveEntryParams{EntryID: entry, PlaylistID: idParam(playlist), Position: position, UpdatedAt: micros(tx.Now())}); err != nil {
		return fmt.Errorf("move playlist entry: %w", err)
	}
	return nil
}

// Reorder is PUT /music/playlists/{id}/entries/reorder: every entry is named
// once with a unique position that fills 0..n-1, and the revision moves on.
func (Playlists) Reorder(scope owner.Scope, playlist id.ID, positions []music.EntryPosition, revision int64) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(scope)
		if err != nil {
			return struct{}{}, err
		}
		cur, err := getPlaylist(tx, user, playlist)
		if err != nil {
			return struct{}{}, err
		}
		revision = expect(cur.Revision, revision)
		if cur.Revision != revision {
			return struct{}{}, music.ErrConflict
		}
		rows, err := listEntryRows(tx, user, playlist)
		if err != nil {
			return struct{}{}, err
		}
		if len(rows) != len(positions) {
			return struct{}{}, fmt.Errorf("%w: reorder must contain every playlist entry", music.ErrInvalid)
		}
		known := make(map[string]bool, len(rows))
		for _, r := range rows {
			known[r.entry.ID] = true
		}
		seenPos := make(map[int64]bool, len(positions))
		seenID := make(map[string]bool, len(positions))
		for _, p := range positions {
			switch {
			case !known[p.Entry]:
				return struct{}{}, fmt.Errorf("%w: reorder contains an unknown entry", music.ErrInvalid)
			case p.Position < 0 || p.Position >= int64(len(rows)):
				return struct{}{}, fmt.Errorf("%w: reorder position is out of range", music.ErrInvalid)
			case seenPos[p.Position]:
				return struct{}{}, fmt.Errorf("%w: reorder positions must be unique", music.ErrInvalid)
			case seenID[p.Entry]:
				return struct{}{}, fmt.Errorf("%w: reorder entries must be unique", music.ErrInvalid)
			}
			seenPos[p.Position], seenID[p.Entry] = true, true
		}
		for _, p := range positions {
			if err := setPosition(tx, playlist, p.Entry, p.Position); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, bumpRevision(tx, user, playlist, revision)
	}
}

// ApplyAgent is the music half of an agent effect's commit (legacy:
// ApplyAgentPlaylistTx): 1 to 100 distinct active tracks of the owner become
// entries of a new playlist, or of the target at the revision named, in the
// order given, under ids derived from the effect. It returns the playlist and
// the number of entries written (those already in the target are skipped when
// SkipExisting). Its caller is agent/store, in the transaction of the commit.
func (Playlists) ApplyAgent(scope owner.Scope, a AgentPlaylist) db.Write[AgentApplied] {
	return func(tx db.Tx) (AgentApplied, error) {
		user, err := userOf(scope)
		if err != nil {
			return AgentApplied{}, err
		}
		if len(a.Tracks) == 0 || len(a.Tracks) > music.MaxAgentPlaylist {
			return AgentApplied{}, fmt.Errorf("%w: playlist selection must contain 1-100 tracks", music.ErrInvalid)
		}
		titles := make([]string, len(a.Tracks))
		seen := make(map[id.ID]bool, len(a.Tracks))
		for i, tid := range a.Tracks {
			if seen[tid] {
				return AgentApplied{}, fmt.Errorf("%w: duplicate selection", music.ErrInvalid)
			}
			seen[tid] = true
			t, err := getTrack(tx, user, tid)
			if err != nil || t.Lifecycle != "active" {
				return AgentApplied{}, music.ErrNotFound
			}
			titles[i] = t.Title
		}
		target, revision := a.Target, a.Revision
		base := int64(0)
		if target.IsZero() {
			title := strings.TrimSpace(a.Title)
			if title == "" || len(title) > 300 {
				return AgentApplied{}, fmt.Errorf("%w: invalid playlist title", music.ErrInvalid)
			}
			target = music.DeriveID(a.Effect, "music-playlist")
			if _, err := getPlaylist(tx, user, target); err == nil {
				return AgentApplied{}, fmt.Errorf("%w: this effect already made its playlist", music.ErrConflict)
			}
			if err := insertPlaylist(tx, user, target, title, ""); err != nil {
				return AgentApplied{}, err
			}
			revision = 1
		} else {
			cur, err := getPlaylist(tx, user, target)
			if err != nil {
				return AgentApplied{}, err
			}
			if revision <= 0 || cur.Revision != revision {
				return AgentApplied{}, music.ErrConflict
			}
			next, err := nextPosition(tx, nextPositionParams{PlaylistID: idParam(target)})
			if err != nil {
				return AgentApplied{}, err
			}
			base = next.NextPosition
		}
		written := 0
		for i, tid := range a.Tracks {
			if a.SkipExisting {
				n, err := countTrackEntries(tx, countTrackEntriesParams{PlaylistID: idParam(target), TrackID: optID(tid)})
				if err != nil {
					return AgentApplied{}, err
				}
				if n.Total > 0 {
					continue
				}
			}
			entry := music.DeriveID(a.Effect, fmt.Sprintf("entry:%d", i)).String()
			if err := createAgentEntry(tx, createAgentEntryParams{EntryID: entry, PlaylistID: idParam(target), TrackID: optID(tid),
				SavedTitle: titles[i], Position: base + int64(i), CreatedAt: micros(tx.Now())}); err != nil {
				return AgentApplied{}, fmt.Errorf("add agent playlist entry: %w", err)
			}
			written++
		}
		if written > 0 {
			if err := bumpRevision(tx, user, target, revision); err != nil {
				return AgentApplied{}, err
			}
		}
		return AgentApplied{Playlist: target, Added: written}, nil
	}
}

// AgentApplied is what ApplyAgent did.
type AgentApplied struct {
	Playlist id.ID
	Added    int
}
