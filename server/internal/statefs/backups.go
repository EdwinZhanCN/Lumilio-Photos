package statefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/native/hostfs"
)

// ManifestFormatVersion is the snapshot manifest contract (legacy format 1).
const ManifestFormatVersion = 1

// TODO(port): the pending-restore marker, restore operation record and their swap files of the old
// backup/restore.go are not here; DESIGN 6.1 gives them to backup/ops.Journal and does not say
// which of their file steps statefs offers. WriteFileAtomic and Exists are the primitives.

// staleTmpAge is how old a leftover .tmp file must be before Prune removes it.
const staleTmpAge = time.Hour

// Manifest is the sidecar beside a snapshot. Field names are the old server's.
//
// TODO(port): RiverMigration and Vec1Version have no meaning in this catalog; the keys are kept
// (zero) so the manifest keeps the old shape. The design does not say whether to drop them.
type Manifest struct {
	FormatVersion        int       `json:"format_version"`
	AppVersion           string    `json:"app_version"`
	ConfigSchemaVersion  int       `json:"config_schema_version"`
	SchemaVersion        int64     `json:"schema_version"`
	RiverMigration       int64     `json:"river_migration_version"`
	SQLiteVersion        string    `json:"sqlite_version"`
	Vec1Version          string    `json:"vec1_version"`
	CreatedAt            time.Time `json:"created_at"`
	DatabaseSize         int64     `json:"database_size"`
	SHA256               string    `json:"sha256"`
	QuickCheck           string    `json:"quick_check"`
	ForeignKeyViolations int       `json:"foreign_key_violations"`
	LibraryID            string    `json:"library_id"`
}

// EncodeManifest is the manifest's file bytes: indented JSON and a newline.
func EncodeManifest(m Manifest) ([]byte, error) {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode snapshot manifest: %w", err)
	}
	return append(data, '\n'), nil
}

// ReadManifest loads a snapshot sidecar.
func ReadManifest(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("read snapshot manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("decode snapshot manifest: %w", err)
	}
	return m, nil
}

// Pair is a finalized snapshot and its manifest.
type Pair struct {
	Path         string
	ManifestPath string
	Manifest     Manifest
}

// WritePair makes one backup in dir. produce writes the standalone snapshot
// to the path it is given (which does not exist) and returns the manifest
// describing it, except FormatVersion and CreatedAt, which are set here, and
// SHA256/DatabaseSize, which are filled when produce leaves them empty. The
// snapshot is made 0600 and fsynced, the manifest written 0600 and fsynced,
// both renamed into place (database first), the directory fsynced. On any
// error neither final file nor temporary is left.
func WritePair(clk clock.Clock, dir, prefix string, produce func(tmpPath string) (Manifest, error)) (Pair, error) {
	if err := PrivateDir(dir); err != nil {
		return Pair{}, err
	}
	createdAt := clk.Now().UTC()
	name := prefix + SnapshotName(createdAt)
	final := filepath.Join(dir, name)
	finalManifest := filepath.Join(dir, ManifestName(name))
	tmp := final + TmpSuffix
	tmpManifest := finalManifest + TmpSuffix
	for _, p := range []string{final, finalManifest, tmp, tmpManifest} {
		ok, err := Exists(p)
		if err != nil {
			return Pair{}, fmt.Errorf("inspect backup artifact %s: %w", filepath.Base(p), err)
		}
		if ok {
			return Pair{}, fmt.Errorf("backup artifact already exists: %s", filepath.Base(p))
		}
	}
	defer func() { _ = os.Remove(tmp); _ = os.Remove(tmpManifest) }()

	m, err := produce(tmp)
	if err != nil {
		return Pair{}, err
	}
	if err := hostfs.ApplyFileMode(tmp, 0o600); err != nil {
		return Pair{}, fmt.Errorf("secure snapshot: %w", err)
	}
	if err := SyncFile(tmp); err != nil {
		return Pair{}, err
	}
	m.FormatVersion = ManifestFormatVersion
	m.CreatedAt = createdAt
	if m.SHA256 == "" {
		if m.SHA256, err = FileSHA256(tmp); err != nil {
			return Pair{}, err
		}
	}
	if m.DatabaseSize == 0 {
		st, err := os.Stat(tmp)
		if err != nil {
			return Pair{}, fmt.Errorf("stat snapshot: %w", err)
		}
		m.DatabaseSize = st.Size()
	}
	data, err := EncodeManifest(m)
	if err != nil {
		return Pair{}, err
	}
	if err := writeExclusive(tmpManifest, data); err != nil {
		return Pair{}, err
	}
	if err := os.Rename(tmp, final); err != nil {
		return Pair{}, fmt.Errorf("finalize snapshot: %w", err)
	}
	if err := os.Rename(tmpManifest, finalManifest); err != nil {
		_ = os.Remove(final)
		return Pair{}, fmt.Errorf("finalize snapshot manifest: %w", err)
	}
	if err := SyncDir(dir); err != nil {
		return Pair{}, err
	}
	return Pair{Path: final, ManifestPath: finalManifest, Manifest: m}, nil
}

func writeExclusive(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create %s: %w", filepath.Base(path), err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync %s: %w", filepath.Base(path), err)
	}
	return f.Close()
}

// Prune keeps the newest keep (at least 1) routine snapshot pairs of dir,
// removes the older pairs, and removes .tmp leftovers older than an hour.
// Restore points and pre-upgrade snapshots are never removed. It returns the
// names removed; an absent dir is nothing to do.
func Prune(clk clock.Clock, dir string, keep int) ([]string, error) {
	if keep < 1 {
		keep = 1
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read backup directory %s: %w", dir, err)
	}
	var routine, removed []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		switch {
		case IsRoutineName(name):
			routine = append(routine, name)
		case filepath.Ext(name) == TmpSuffix:
			if info, err := e.Info(); err == nil && clk.Now().Sub(info.ModTime()) > staleTmpAge {
				if os.Remove(filepath.Join(dir, name)) == nil {
					removed = append(removed, name)
				}
			}
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(routine)))
	for _, name := range routine[min(keep, len(routine)):] {
		for _, a := range []string{name, ManifestName(name)} {
			if err := os.Remove(filepath.Join(dir, a)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return removed, fmt.Errorf("prune %s: %w", a, err)
			}
		}
		removed = append(removed, name)
	}
	return removed, nil
}

// LatestRoutine is the newest routine snapshot time that has its manifest.
func LatestRoutine(dir string) (time.Time, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return time.Time{}, false
	}
	var latest time.Time
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		t, ok := ParseName(e.Name())
		if !ok {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, ManifestName(e.Name()))); err != nil {
			continue
		}
		if t.After(latest) {
			latest = t
		}
	}
	return latest, !latest.IsZero()
}
