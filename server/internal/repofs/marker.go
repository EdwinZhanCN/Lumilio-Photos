package repofs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"lumilio.dev/server/internal/kernel/id"
)

// MarkerVersion is the one version written; it is read forever and any other
// is refused (INV-50).
const MarkerVersion = "1.0"

// ReadState is how a marker read ended (2.2).
type ReadState string

// The six states shared by both markers.
const (
	MarkerValid              ReadState = "valid"
	MarkerAbsent             ReadState = "absent"
	MarkerPermissionDenied   ReadState = "permission_denied"
	MarkerUnknown            ReadState = "unknown"
	MarkerCorrupt            ReadState = "corrupt"
	MarkerUnsupportedVersion ReadState = "unsupported_version"
)

// Strategy is `storage_strategy`.
type Strategy string

// DuplicateMode is `local_settings.handle_duplicate_filenames`.
type DuplicateMode string

// The allowed values, case-sensitive.
const (
	StrategyDate Strategy = "date"
	StrategyCAS  Strategy = "cas"
	StrategyFlat Strategy = "flat"

	DuplicateRename DuplicateMode = "rename"
	DuplicateUUID   DuplicateMode = "uuid"
)

type localSettings struct {
	HandleDuplicateFilenames string `yaml:"handle_duplicate_filenames"`
}

// repoDoc is the `.lumiliorepo` document; the field order is the file order.
type repoDoc struct {
	Version       string        `yaml:"version"`
	ID            string        `yaml:"id"`
	Name          string        `yaml:"name"`
	CreatedAt     time.Time     `yaml:"created_at"`
	Strategy      string        `yaml:"storage_strategy"`
	LocalSettings localSettings `yaml:"local_settings"`
}

type rootDoc struct {
	Version   string    `yaml:"version"`
	ID        string    `yaml:"id"`
	Name      string    `yaml:"name"`
	CreatedAt time.Time `yaml:"created_at"`
}

// RepoMarker is a valid `.lumiliorepo`. Only DecodeRepoMarker and
// NewRepoMarker make one, so a value of this type has passed every rule of 2.2
// and is the only thing the guarded write accepts (INV-50).
type RepoMarker struct {
	id        id.ID
	name      string
	createdAt time.Time
	strategy  Strategy
	duplicate DuplicateMode
	ok        bool
}

// ID is the Repository identity.
func (m RepoMarker) ID() id.ID { return m.id }

// Name is the display name.
func (m RepoMarker) Name() string { return m.name }

// CreatedAt is the creation time with the offset the marker was written in.
func (m RepoMarker) CreatedAt() time.Time { return m.createdAt }

// Strategy is the placement strategy.
func (m RepoMarker) Strategy() Strategy { return m.strategy }

// Duplicate is the duplicate-filename mode.
func (m RepoMarker) Duplicate() DuplicateMode { return m.duplicate }

// Valid reports a marker made by this package.
func (m RepoMarker) Valid() bool { return m.ok }

// WithName is the marker renamed (2.5: only the name changes).
func (m RepoMarker) WithName(name string) (RepoMarker, error) {
	m.name = name
	return validateRepo(m)
}

// WithID is the marker with a fresh identity (register-copy, 2.5).
func (m RepoMarker) WithID(v id.ID) (RepoMarker, error) {
	m.id = v
	return validateRepo(m)
}

// NewRepoMarker makes the marker of a new Repository. Empty strategy and
// duplicate mode take the creation defaults, `date` and `rename`.
func NewRepoMarker(repo id.ID, name string, createdAt time.Time, s Strategy, d DuplicateMode) (RepoMarker, error) {
	if s == "" {
		s = StrategyDate
	}
	if d == "" {
		d = DuplicateRename
	}
	return validateRepo(RepoMarker{id: repo, name: strings.TrimSpace(name), createdAt: createdAt, strategy: s, duplicate: d})
}

// validateRepo is the strict rule of a marker this package makes (a new
// Repository, a rename, a fresh identity): a non-nil id and a name with
// something in it.
func validateRepo(m RepoMarker) (RepoMarker, error) {
	switch {
	case m.id.IsZero():
		return RepoMarker{}, errors.New("repofs: marker id is required")
	case strings.TrimSpace(m.name) == "":
		return RepoMarker{}, errors.New("repofs: marker name is required")
	}
	return validateRead(m)
}

// validateRead is the rule of a marker read from disk, the old server's
// (repocfg Validate): only an empty name is refused, and the nil UUID parses
// as an id (2.2).
func validateRead(m RepoMarker) (RepoMarker, error) {
	switch {
	case m.name == "":
		return RepoMarker{}, errors.New("repofs: marker name is required")
	case m.createdAt.IsZero():
		return RepoMarker{}, errors.New("repofs: marker created_at is required")
	case m.strategy != StrategyDate && m.strategy != StrategyCAS && m.strategy != StrategyFlat:
		return RepoMarker{}, fmt.Errorf("repofs: storage_strategy %q", m.strategy)
	case m.duplicate != DuplicateRename && m.duplicate != DuplicateUUID:
		return RepoMarker{}, fmt.Errorf("repofs: handle_duplicate_filenames %q", m.duplicate)
	}
	m.ok = true
	return m, nil
}

// Encode is the YAML of 2.2: 4-space indent, the listed key order.
func (m RepoMarker) Encode() ([]byte, error) {
	if !m.ok {
		return nil, errors.New("repofs: not a valid marker")
	}
	return encodeYAML(repoDoc{Version: MarkerVersion, ID: m.id.String(), Name: m.name, CreatedAt: m.createdAt,
		Strategy: string(m.strategy), LocalSettings: localSettings{string(m.duplicate)}})
}

func encodeYAML(v any) ([]byte, error) {
	var b bytes.Buffer
	e := yaml.NewEncoder(&b)
	e.SetIndent(4)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	if err := e.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// RepoReading is the result of reading a `.lumiliorepo`.
type RepoReading struct {
	State   ReadState
	Version string
	ID      string
	Marker  RepoMarker // valid only when State is MarkerValid
	Err     error
}

// DecodeRepoMarker reads the bytes of a `.lumiliorepo`: non-strict (unknown
// keys ignored), the version compared after trimming (2.2).
func DecodeRepoMarker(data []byte) RepoReading {
	var d repoDoc
	if err := yaml.Unmarshal(data, &d); err != nil {
		return RepoReading{State: MarkerCorrupt, Err: err}
	}
	r := RepoReading{Version: d.Version, ID: d.ID}
	switch v := strings.TrimSpace(d.Version); {
	case v == "":
		r.State, r.Err = MarkerCorrupt, errors.New("marker version is required")
		return r
	case v != MarkerVersion:
		r.State = MarkerUnsupportedVersion
		return r
	}
	repo, err := id.Parse(d.ID)
	if err != nil {
		r.State, r.Err = MarkerCorrupt, err
		return r
	}
	if d.CreatedAt.IsZero() {
		r.State, r.Err = MarkerCorrupt, errors.New("created_at is required")
		return r
	}
	m, err := validateRead(RepoMarker{id: repo, name: d.Name, createdAt: d.CreatedAt, strategy: Strategy(d.Strategy), duplicate: DuplicateMode(d.LocalSettings.HandleDuplicateFilenames)})
	if err != nil {
		r.State, r.Err = MarkerCorrupt, err
		return r
	}
	r.State, r.Marker = MarkerValid, m
	return r
}

// RootMarker is a valid `.lumilioroot` (section 1).
type RootMarker struct {
	id        id.ID
	name      string
	createdAt time.Time
	ok        bool
}

// ID is the Storage Location identity.
func (m RootMarker) ID() id.ID { return m.id }

// Name is the location name.
func (m RootMarker) Name() string { return m.name }

// CreatedAt is the creation time.
func (m RootMarker) CreatedAt() time.Time { return m.createdAt }

// Valid reports a marker made by this package.
func (m RootMarker) Valid() bool { return m.ok }

// NewRootMarker makes the marker of a new Storage Location; the name is trimmed.
func NewRootMarker(loc id.ID, name string, createdAt time.Time) (RootMarker, error) {
	name = strings.TrimSpace(name)
	if loc.IsZero() || name == "" || createdAt.IsZero() {
		return RootMarker{}, errors.New("repofs: root marker needs an id, a name and a time")
	}
	return RootMarker{id: loc, name: name, createdAt: createdAt, ok: true}, nil
}

// Encode is `version: "1.0"\nid: ...` with 4-space indent.
func (m RootMarker) Encode() ([]byte, error) {
	if !m.ok {
		return nil, errors.New("repofs: not a valid marker")
	}
	return encodeYAML(rootDoc{Version: MarkerVersion, ID: m.id.String(), Name: m.name, CreatedAt: m.createdAt})
}

// RootReading is the result of reading a `.lumilioroot`.
type RootReading struct {
	State   ReadState
	Version string
	ID      string
	Marker  RootMarker
	Err     error
}

// DecodeRootMarker reads the bytes of a `.lumilioroot`.
func DecodeRootMarker(data []byte) RootReading {
	var d rootDoc
	if err := yaml.Unmarshal(data, &d); err != nil {
		return RootReading{State: MarkerCorrupt, Err: err}
	}
	r := RootReading{Version: d.Version, ID: d.ID}
	switch v := strings.TrimSpace(d.Version); {
	case v == "":
		r.State, r.Err = MarkerCorrupt, errors.New("marker version is required")
		return r
	case v != MarkerVersion:
		r.State = MarkerUnsupportedVersion
		return r
	}
	loc, err := id.Parse(d.ID)
	if err != nil {
		r.State, r.Err = MarkerCorrupt, err
		return r
	}
	m, err := NewRootMarker(loc, d.Name, d.CreatedAt)
	if err != nil {
		r.State, r.Err = MarkerCorrupt, err
		return r
	}
	r.State, r.Marker = MarkerValid, m
	return r
}

// readErrState maps the error of a failed read to a ReadState.
func readErrState(err error) ReadState {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return MarkerAbsent
	case errors.Is(err, fs.ErrPermission):
		return MarkerPermissionDenied
	}
	return MarkerUnknown
}
