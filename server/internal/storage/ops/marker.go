package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
	"unicode"
	"unicode/utf8"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage/store"
)

const (
	maxNameRunes = 80
	maxNameBytes = 240
)

// ValidateName is the old ValidateRepositoryName (legacy:
// storage/repo_provisioning.go:389-412): valid UTF-8, 1 to 80 characters and
// 240 bytes, no leading or trailing space, no control character.
func ValidateName(name string) error {
	switch {
	case !utf8.ValidString(name):
		return fmt.Errorf("%w: name must be valid UTF-8", ErrInvalidName)
	case name == "":
		return fmt.Errorf("%w: name is required", ErrInvalidName)
	case len(name) > maxNameBytes:
		return fmt.Errorf("%w: name must not exceed %d UTF-8 bytes", ErrInvalidName, maxNameBytes)
	case utf8.RuneCountInString(name) > maxNameRunes:
		return fmt.Errorf("%w: name must not exceed %d characters", ErrInvalidName, maxNameRunes)
	case name[0] == ' ' || name[len(name)-1] == ' ':
		return fmt.Errorf("%w: name cannot start or end with a space", ErrInvalidName)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return fmt.Errorf("%w: control character %q is not allowed", ErrInvalidName, r)
		}
	}
	return nil
}

// MarkerConfig is the marker's content as the catalog caches it in
// `repositories.config` (legacy: repocfg.RepositoryConfig). The marker on disk
// is authoritative; the column is a cache the reconcile refreshes.
type MarkerConfig struct {
	Version         string        `json:"version"`
	ID              string        `json:"id"`
	Name            string        `json:"name"`
	CreatedAt       time.Time     `json:"created_at"`
	StorageStrategy string        `json:"storage_strategy"`
	LocalSettings   LocalSettings `json:"local_settings"`
}

// LocalSettings are the Repository's own settings of the marker.
type LocalSettings struct {
	HandleDuplicateFilenames string `json:"handle_duplicate_filenames"`
}

// ConfigOf is the cached config of a valid marker.
func ConfigOf(m repofs.RepoMarker) MarkerConfig {
	return MarkerConfig{
		Version: repofs.MarkerVersion, ID: m.ID().String(), Name: m.Name(), CreatedAt: m.CreatedAt(),
		StorageStrategy: string(m.Strategy()), LocalSettings: LocalSettings{HandleDuplicateFilenames: string(m.Duplicate())},
	}
}

func configJSON(m repofs.RepoMarker) db.JSON {
	b, err := json.Marshal(ConfigOf(m))
	if err != nil {
		return db.JSON("{}")
	}
	return db.JSON(b)
}

// DecodeConfig reads the cached config of a Repository row; a column that
// holds none decodes to the zero value.
func DecodeConfig(c db.JSON) MarkerConfig {
	var m MarkerConfig
	_ = json.Unmarshal(c, &m)
	return m
}

// seen is what the registered path of a Repository showed.
type seen struct {
	Observed store.Seen
	Marker   repofs.RepoMarker
	// Known is false for a path that could not be read: nothing is concluded.
	Known bool
}

// observe is the read of a registered Repository path (legacy:
// repositoryOriginalState and inspectRepositoryOnDisk). A path positively
// absent is offline; a readable path whose marker is missing, unreadable or
// another Repository's is an identity error; a path that cannot be read
// decides nothing (R6, no false Missing).
func (s *Service) observe(r store.Repo) seen {
	info, err := os.Stat(r.Path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return seen{Observed: store.SeenAbsent, Known: true}
	case err != nil:
		return seen{Observed: store.SeenUnreadable}
	case !info.IsDir():
		return seen{Observed: store.SeenIdentity, Known: true}
	}
	rd := s.cfg.Lifecycle.ReadRepoMarker(r.Path)
	switch rd.State {
	case repofs.MarkerValid:
		if rd.Marker.ID() != r.ID {
			return seen{Observed: store.SeenIdentity, Known: true}
		}
		return seen{Observed: store.SeenPresentValid, Marker: rd.Marker, Known: true}
	case repofs.MarkerPermissionDenied, repofs.MarkerUnknown:
		return seen{Observed: store.SeenUnreadable}
	case repofs.MarkerAbsent, repofs.MarkerCorrupt, repofs.MarkerUnsupportedVersion:
		return seen{Observed: store.SeenIdentity, Known: true}
	}
	return seen{Observed: store.SeenUnreadable}
}

// lifecycleRepo is the repofs.Repo of a Repository row, for a handle a command
// opens on it.
func lifecycleRepo(r store.Repo, cutover repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path, Rules: repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)}, Cutover: cutover, Reachability: string(r.Reachability)}
}

// jsonEqual compares two cached configs by their decoded content: the column
// holds the encoding the writer chose, so a byte comparison would refresh on
// every pass.
func jsonEqual(a, b db.JSON) bool {
	x, y := DecodeConfig(a), DecodeConfig(b)
	return x.Version == y.Version && x.ID == y.ID && x.Name == y.Name && x.CreatedAt.Equal(y.CreatedAt) &&
		x.StorageStrategy == y.StorageStrategy && x.LocalSettings == y.LocalSettings
}

// ConfigJSON is the cached config of a valid marker as a catalog column.
func ConfigJSON(m repofs.RepoMarker) db.JSON { return configJSON(m) }
