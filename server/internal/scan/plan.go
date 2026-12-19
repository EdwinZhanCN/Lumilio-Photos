package scan

import (
	"sort"
	"strings"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
)

// RacyGranularity is the mtime resolution assumed when deciding whether an
// unchanged stat tuple can be trusted (Git's "racily clean" rule); two seconds
// cover FAT and exFAT (legacy: scan.RacyGranularity).
const RacyGranularity = 2 * time.Second

// Row is a catalog entry of the directory being walked: the facts the diff
// reads of a repository_entries row.
type Row struct {
	ID       id.ID
	Revision int64
	Path     string
	PathKey  string
	Kind     asset.EntryKind
	State    asset.EntryState
	Stat     asset.Stat
	// Bound: the row has an Asset (a missing or present file that was hashed).
	Bound     bool
	UpdatedAt time.Time
}

// Seen is a name the listing of the directory returned. An empty Key is a name
// whose comparison key could not be made on this volume (counted as an error).
type Seen struct {
	Path string
	Key  string
	Kind asset.EntryKind
	// Stat is the tuple observed: CheckedNS is set by the plan, not the caller.
	Stat asset.Stat
}

// Issue is a child the listing could not read or classified away. Key is its
// comparison key, "" when it has none. Benign issues (an unsupported entry, a
// nested Repository) are expected; every other is counted as an error.
type Issue struct {
	Key    string
	Benign bool
}

// Listing is what one directory listing returned.
type Listing struct {
	Seen   []Seen
	Issues []Issue
}

// Policy is the walk's timing: the settle window (a file modified more
// recently is deferred; 0 turns it off) and the clock.
type Policy struct {
	Settle time.Duration
	Now    time.Time
}

// Write is one planned entry change, computed from a snapshot outside any
// transaction and applied by compare-and-swap on the row's revision.
type Write struct {
	// Event is the repository-entry event: A1 (insert) or A2, A3, A4a, A4b
	// (observe the row). A vanish is not a Write: it needs a proof (Gone).
	Event asset.EntryEvent
	// Row is the catalog row the event is about; nil for A1.
	Row  *Row
	Seen Seen // A1 to A4b: what the disk showed
	// ParentKey is the key of the walked directory (A1).
	ParentKey string
}

// Gone is a live row the walk proved absent on the disk: the row, the vanish
// event (A6 for a row whose path is gone, which asset/store turns into A7 when
// the Asset has another entry; A8 for a row whose path now holds the other
// kind) and the proof ScanFS.ProveAbsent returned for that row's Repository,
// path and kind.
type Gone struct {
	Row    Row
	Event  asset.EntryEvent
	Absent proof.Absence
}

// DirectoryPlan is the diff of one directory.
type DirectoryPlan struct {
	Writes []Write
	// KindChanged are the live rows the listing shows as the other kind (A8):
	// the caller proves each absent (its path holds another kind) and commits
	// it as a Gone before the write of the new entry at its key, which the
	// plan also holds (the name falls through as new). A directory row is
	// swept first (commit.go ApplyDirectory refuses it as a Gone).
	KindChanged []Row
	// Absent are the live rows the listing lacks and no issue explains: each is
	// gone only on positive evidence, which the caller probes on the disk
	// before it makes a vanish (A6) of the row.
	Absent []Row
	// Subdirectories are the names of the directories to walk next, sorted.
	Subdirectories []string
	// Deferred are the files too new to hash (A5), whose latest settle time
	// sets the follow-up scan.
	Deferred     []Seen
	LatestSettle time.Time
	// Counters are the counts of this diff: the vanish counters are the
	// store's, from what each vanish did.
	Counters Counters
	// Files is the number of names listed, which the turn's budget counts.
	Files int
}

func sameTuple(row Row, o asset.Stat) bool {
	r := row.Stat
	return r.Size == o.Size && r.MtimeNS == o.MtimeNS &&
		(r.CtimeNS == nil || (o.CtimeNS != nil && *r.CtimeNS == *o.CtimeNS)) &&
		(r.FileID == nil || (o.FileID != nil && *r.FileID == *o.FileID))
}

// unrecorded: the row lacks a ctime or file id the disk now shows, so the
// observation re-records them (after a relocation).
func unrecorded(row Row, o asset.Stat) bool {
	return (row.Stat.CtimeNS == nil && o.CtimeNS != nil) || (row.Stat.FileID == nil && o.FileID != nil)
}

// racilyClean is Git's rule: a tuple checked within the timestamp granularity
// of the file's mtime cannot prove the content unchanged.
func racilyClean(row Row) bool {
	return row.Stat.MtimeNS >= row.Stat.CheckedNS-RacyGranularity.Nanoseconds()
}

// PlanDirectory diffs one listed directory against its catalog rows (legacy:
// walk.go diff, :330-580). rows are those of assetstore.Entries.Children: the
// live and missing children of the directory (parent_key = its key), trashed
// rows excluded; directoryKey is the key of the directory itself. A name or
// row that needs no write still goes through the repository-entry table (A3,
// A5), so the plan names no outcome the table does not.
//
// Per name on disk: a live row of the same kind that is unchanged is left (A3
// writes only when the path's case or an unrecorded identifier changed); a
// changed file is A2 and counts changed; a new or changed file inside the
// settle window is A5 (deferred, no write); a missing row of the same kind
// that returns is A4a when its tuple is unchanged, not racily clean and bound,
// else A4b (a directory is always A4a); a name with no row is A1; a live row of
// another kind is a KindChanged row (A8) and the name is then treated as new. Every
// live row the listing lacks and no issue covers is an absent candidate.
func PlanDirectory(p Policy, directoryKey string, rows []Row, l Listing) DirectoryPlan {
	var plan DirectoryPlan
	live := make(map[string]Row, len(rows))
	missing := make(map[string]Row)
	for _, r := range rows {
		if r.State == asset.EntryMissing {
			if cur, ok := missing[r.PathKey]; !ok || r.UpdatedAt.After(cur.UpdatedAt) {
				missing[r.PathKey] = r
			}
			continue
		}
		live[r.PathKey] = r
	}
	issues := make(map[string]Issue, len(l.Issues))
	for _, is := range l.Issues {
		if is.Key != "" {
			issues[is.Key] = is
		}
		if !is.Benign {
			plan.Counters.Errors++
		}
	}
	plan.Files = len(l.Seen)
	onDisk := make(map[string]bool, len(l.Seen))
	now := p.Now.UnixNano()
	for _, s := range l.Seen {
		if s.Key == "" || onDisk[s.Key] {
			// Two names that compare equal on this volume cannot both be
			// indexed; the second is reported, not guessed at.
			plan.Counters.Errors++
			continue
		}
		onDisk[s.Key] = true
		plan.Counters.Seen++
		s.Stat.CheckedNS = now
		if s.Kind == asset.Directory {
			plan.Subdirectories = append(plan.Subdirectories, s.Path[strings.LastIndexByte(s.Path, '/')+1:])
		}
		settling := s.Kind == asset.File && p.Settle > 0 && p.Now.Sub(time.Unix(0, s.Stat.MtimeNS)) < p.Settle
		if row, ok := live[s.Key]; ok {
			if row.Kind != s.Kind {
				plan.KindChanged = append(plan.KindChanged, row)
				// The name is now new: it falls through.
			} else {
				unchanged := sameTuple(row, s.Stat) && (s.Kind == asset.Directory || !racilyClean(row))
				r := row
				switch {
				case unchanged && row.Path == s.Path && !unrecorded(row, s.Stat):
					// A3 with nothing to write: the row stays as it is.
					plan.stays(row.State, asset.EntryOnA3Unchanged)
				case unchanged:
					// A case-only rename, or a tuple to re-record after a
					// relocation, keeps the row, its state and its binding.
					plan.Writes = append(plan.Writes, Write{Event: asset.EntryOnA3Unchanged, Row: &r, Seen: s})
				case settling:
					plan.deferFile(p, row.State, s)
				case s.Kind == asset.Directory:
					plan.Writes = append(plan.Writes, Write{Event: asset.EntryOnA2TupleChanged, Row: &r, Seen: s})
				default:
					plan.Counters.Changed++
					plan.Writes = append(plan.Writes, Write{Event: asset.EntryOnA2TupleChanged, Row: &r, Seen: s})
				}
				continue
			}
		}
		if _, isLive := live[s.Key]; !isLive {
			// Only a missing row of the other kind holds the key: the kind
			// differs, so the row is not matched and a new one is inserted
			// beside it (missing x A8 -> missing).
			if row, ok := missing[s.Key]; ok && row.Kind != s.Kind {
				plan.stays(row.State, asset.EntryOnA8KindChanged)
			}
		}
		if settling {
			// A5 of the row the name has: a missing row that returns, or
			// none.
			state := asset.EntryNone
			if row, ok := missing[s.Key]; ok && row.Kind == s.Kind {
				state = row.State
			}
			plan.deferFile(p, state, s)
			continue
		}
		if row, ok := missing[s.Key]; ok && row.Kind == s.Kind {
			// The file came back. Only an unchanged tuple over content that is
			// still the Asset's restores without a hash.
			ev := asset.EntryOnA4bFileReturnedChanged
			if s.Kind == asset.Directory || (sameTuple(row, s.Stat) && !racilyClean(row) && row.Bound) {
				ev = asset.EntryOnA4aFileReturnedUnchanged
			}
			plan.Counters.Restored++
			r := row
			plan.Writes = append(plan.Writes, Write{Event: ev, Row: &r, Seen: s})
			continue
		}
		plan.Counters.NewEntries++
		plan.Writes = append(plan.Writes, Write{Event: asset.EntryOnA1FileAppeared, Seen: s, ParentKey: directoryKey})
	}
	// Catalog rows with no disk entry are gone only on positive evidence.
	keys := make([]string, 0, len(live))
	for k := range live {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if onDisk[k] {
			continue
		}
		if _, ok := issues[k]; ok {
			continue
		}
		plan.Absent = append(plan.Absent, live[k])
	}
	sort.Strings(plan.Subdirectories)
	return plan
}

// stays steps the repository-entry table for an event that writes nothing: the
// row (or its absence) stays in its state. A refusal of the table is a row the
// diff should not have been given: it is counted as an error and the caller
// does not act on it.
func (d *DirectoryPlan) stays(state asset.EntryState, ev asset.EntryEvent) bool {
	if asset.GuardEntry(state, ev, state) != nil {
		d.Counters.Errors++
		return false
	}
	return true
}

// deferFile is A5: the file is too new to hash, nothing is written and a
// follow-up scan is due when it has settled. state is the row the name has, or
// asset.EntryNone.
func (d *DirectoryPlan) deferFile(p Policy, state asset.EntryState, s Seen) {
	if !d.stays(state, asset.EntryOnA5Settling) {
		return
	}
	d.Counters.Deferred++
	d.Deferred = append(d.Deferred, s)
	due := time.Unix(0, s.Stat.MtimeNS).Add(p.Settle)
	if due.After(d.LatestSettle) {
		d.LatestSettle = due
	}
}

// SettleFollowUp is the scan queued behind a walk that deferred files: its
// scope is the common ancestor of the directories that deferred, its start the
// latest settle time (legacy: walk.go settleFollowUp). nil when nothing was
// deferred.
type SettleFollowUp struct {
	Scope     string
	NotBefore time.Time
}

// FollowUp is the settle follow-up of the directories that deferred a file, in
// walk order, and the latest settle time.
func FollowUp(deferredDirs []string, latest time.Time) *SettleFollowUp {
	if len(deferredDirs) == 0 {
		return nil
	}
	scope := deferredDirs[0]
	for _, d := range deferredDirs[1:] {
		scope = CommonAncestor(scope, d)
	}
	return &SettleFollowUp{Scope: scope, NotBefore: latest}
}

// Within reports whether a relative path is the scope or below it.
func Within(scope, relative string) bool {
	return scope == "" || relative == scope || strings.HasPrefix(relative, scope+"/")
}

// ParentOf is the directory of a relative path, "" at the top.
func ParentOf(relative string) string {
	if i := strings.LastIndexByte(relative, '/'); i >= 0 {
		return relative[:i]
	}
	return ""
}

// Join is a child path of a directory.
func Join(directory, name string) string {
	if directory == "" {
		return name
	}
	return directory + "/" + name
}
