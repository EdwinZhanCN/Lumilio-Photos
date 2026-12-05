package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	pb "github.com/edwinzhancn/lumen-sdk/proto/home_native/v2"
	"google.golang.org/protobuf/encoding/protojson"
)

// Fixture layout (committed under server/tools/fakelumen/fixtures/):
//
//	manifest.json                     schema version, recording provenance, and
//	                                  the upstream offerings of every recorded
//	                                  contract
//	records/<contract>/<sha256>.json  one recorded invocation: request identity
//	                                  by body hash, response items verbatim
//
// The contract directory is the contract ID with "/" written as "@", for
// example records/hn.face.recognize@1/. Replay looks a request up by
// (contract, sha256(body)). The body is the encoded derivative the server
// sends, so fixtures recorded through the containerized E2E stack replay
// byte-identically in CI. A miss falls back to the deterministic builtin
// response and increments the per-contract miss counter; recording again is
// the re-sync procedure when seeds, specs, or derivatives change.
const fixtureSchemaVersion = 2

const (
	manifestFilename = "manifest.json"
	recordsDirname   = "records"
)

type fixtureManifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	RecordedFrom  string            `json:"recordedFrom,omitempty"`
	RecordedAt    string            `json:"recordedAt,omitempty"`
	Note          string            `json:"note,omitempty"`
	Offerings     []json.RawMessage `json:"offerings,omitempty"`
}

type fixtureModel struct {
	ID       string `json:"id"`
	Revision string `json:"revision,omitempty"`
}

type fixtureRecord struct {
	Contract    string `json:"contract"`
	BodySHA256  string `json:"bodySha256"`
	BodyBytes   int    `json:"bodyBytes"`
	ContentType string `json:"contentType,omitempty"`
	// BodyText keeps small text bodies readable in review; binary bodies
	// (images) are identified by hash only.
	BodyText            string            `json:"bodyText,omitempty"`
	Params              string            `json:"params,omitempty"`
	Model               *fixtureModel     `json:"model,omitempty"`
	ResponseContentType string            `json:"responseContentType"`
	Items               []json.RawMessage `json:"items,omitempty"`
	ItemsBase64         []string          `json:"itemsBase64,omitempty"`
}

func (r *fixtureRecord) responseItems() ([][]byte, error) {
	items := make([][]byte, 0, len(r.Items)+len(r.ItemsBase64))
	for _, item := range r.Items {
		items = append(items, item)
	}
	for _, encoded := range r.ItemsBase64 {
		item, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("fixture %s/%s: %w", r.Contract, r.BodySHA256, err)
		}
		items = append(items, item)
	}
	return items, nil
}

func (r *fixtureRecord) model() *pb.ModelRef {
	if r.Model == nil {
		return nil
	}
	return &pb.ModelRef{Id: r.Model.ID, Revision: r.Model.Revision}
}

func bodyDigest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func recordKey(contract, digest string) string { return contract + "\x00" + digest }

// contractDir is the records subdirectory of a contract.
func contractDir(contract string) string { return strings.ReplaceAll(contract, "/", "@") }

// fixtureStore indexes recorded invocations and the recorded offerings. It is
// read-only in replay mode; record mode writes through to dir.
//
// The manifest persists an upstream offering only once its contract has a
// recorded fixture. Replay overrides the builtin offerings of exactly those
// contracts, so recording one contract (say, face recognition) never swaps
// the model identity or embedding space of contracts whose requests still
// fall back to builtin responses.
type fixtureStore struct {
	mu        sync.Mutex
	manifest  fixtureManifest
	offerings []*pb.Offering
	records   map[string]*fixtureRecord
	dir       string // non-empty only when opened writable for recording
	// upstream is the latest offering set the recording node described,
	// including contracts that have no recorded fixture yet.
	upstream     []*pb.Offering
	upstreamAddr string
}

// loadFixtureStore reads a fixture tree from any fs.FS (the embedded default
// or an override directory). A missing manifest yields an empty store: replay
// then serves only the deterministic builtin offerings.
func loadFixtureStore(fsys fs.FS) (*fixtureStore, error) {
	store := &fixtureStore{records: map[string]*fixtureRecord{}}

	manifestBytes, err := fs.ReadFile(fsys, manifestFilename)
	switch {
	case err == nil:
		if err := json.Unmarshal(manifestBytes, &store.manifest); err != nil {
			return nil, fmt.Errorf("parse %s: %w", manifestFilename, err)
		}
		if store.manifest.SchemaVersion != fixtureSchemaVersion {
			return nil, fmt.Errorf("%s schemaVersion %d is not the supported %d",
				manifestFilename, store.manifest.SchemaVersion, fixtureSchemaVersion)
		}
		for i, raw := range store.manifest.Offerings {
			offering := &pb.Offering{}
			if err := protojson.Unmarshal(raw, offering); err != nil {
				return nil, fmt.Errorf("parse manifest offering %d: %w", i, err)
			}
			store.offerings = append(store.offerings, offering)
		}
	case os.IsNotExist(err):
		store.manifest = fixtureManifest{SchemaVersion: fixtureSchemaVersion}
	default:
		return nil, fmt.Errorf("read %s: %w", manifestFilename, err)
	}

	err = fs.WalkDir(fsys, recordsDirname, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}
		raw, err := fs.ReadFile(fsys, path)
		if err != nil {
			return fmt.Errorf("read fixture %s: %w", path, err)
		}
		record := &fixtureRecord{}
		if err := json.Unmarshal(raw, record); err != nil {
			return fmt.Errorf("parse fixture %s: %w", path, err)
		}
		if record.Contract == "" || record.BodySHA256 == "" {
			return fmt.Errorf("fixture %s is missing contract or bodySha256", path)
		}
		if want := filepath.ToSlash(filepath.Join(recordsDirname, contractDir(record.Contract), record.BodySHA256+".json")); path != want {
			return fmt.Errorf("fixture %s belongs at %s", path, want)
		}
		store.records[recordKey(record.Contract, record.BodySHA256)] = record
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return store, nil
}

// openFixtureDir loads a fixture tree from disk and keeps it writable so
// record mode can append fixtures and persist the upstream offerings.
func openFixtureDir(dir string) (*fixtureStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create fixtures dir: %w", err)
	}
	store, err := loadFixtureStore(os.DirFS(dir))
	if err != nil {
		return nil, err
	}
	store.dir = dir
	return store, nil
}

func (s *fixtureStore) lookup(contract, digest string) (*fixtureRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[recordKey(contract, digest)]
	return record, ok
}

func (s *fixtureStore) size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.records)
}

func (s *fixtureStore) recordedOfferings() []*pb.Offering {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.offerings)
}

// put indexes a recorded fixture and writes it to the store directory.
// Re-recording an identical (contract, body) pair overwrites in place, so a
// repeated recording run converges instead of accumulating duplicates.
func (s *fixtureStore) put(record *fixtureRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return fmt.Errorf("fixture store is read-only; recording requires -fixtures <dir>")
	}
	s.records[recordKey(record.Contract, record.BodySHA256)] = record

	dir := filepath.Join(s.dir, recordsDirname, contractDir(record.Contract))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create record dir: %w", err)
	}
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return fmt.Errorf("encode fixture: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, record.BodySHA256+".json"), append(raw, '\n'), 0o644); err != nil {
		return fmt.Errorf("write fixture: %w", err)
	}
	// The first fixture of a contract persists that contract's offerings.
	if !offersContract(s.offerings, record.Contract) && offersContract(s.upstream, record.Contract) {
		return s.writeManifestLocked()
	}
	return nil
}

// setUpstream remembers the offerings the recording node described and
// persists those of recorded contracts, so a later replay advertises exactly
// what the recording node advertised for them.
func (s *fixtureStore) setUpstream(offerings []*pb.Offering, upstream string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return fmt.Errorf("fixture store is read-only; recording requires -fixtures <dir>")
	}
	s.upstream = slices.Clone(offerings)
	s.upstreamAddr = upstream
	return s.writeManifestLocked()
}

// writeManifestLocked recomputes the recorded offerings — the upstream
// offerings of every recorded contract, plus previously persisted offerings
// of recorded contracts this upstream does not offer — and writes the
// manifest.
func (s *fixtureStore) writeManifestLocked() error {
	recorded := make([]*pb.Offering, 0, len(s.upstream))
	for _, offering := range s.upstream {
		if s.hasRecordLocked(offering.GetContract()) {
			recorded = append(recorded, offering)
		}
	}
	for _, offering := range s.offerings {
		if !offersContract(s.upstream, offering.GetContract()) && s.hasRecordLocked(offering.GetContract()) {
			recorded = append(recorded, offering)
		}
	}

	s.offerings = recorded
	s.manifest.SchemaVersion = fixtureSchemaVersion
	s.manifest.RecordedFrom = s.upstreamAddr
	s.manifest.RecordedAt = time.Now().UTC().Format(time.RFC3339)
	s.manifest.Offerings = s.manifest.Offerings[:0]
	marshal := protojson.MarshalOptions{UseProtoNames: true}
	for _, offering := range recorded {
		raw, err := marshal.Marshal(offering)
		if err != nil {
			return fmt.Errorf("encode offering: %w", err)
		}
		s.manifest.Offerings = append(s.manifest.Offerings, json.RawMessage(raw))
	}
	raw, err := json.MarshalIndent(s.manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, manifestFilename), append(raw, '\n'), 0o644); err != nil {
		return fmt.Errorf("write manifest: %w", err)
	}
	return nil
}

func (s *fixtureStore) hasRecordLocked(contract string) bool {
	for _, record := range s.records {
		if record.Contract == contract {
			return true
		}
	}
	return false
}

func offersContract(offerings []*pb.Offering, contract string) bool {
	return slices.ContainsFunc(offerings, func(offering *pb.Offering) bool {
		return offering.GetContract() == contract
	})
}

// newFixtureRecord captures one completed upstream exchange. Text bodies are
// kept inline for review; anything non-UTF-8 or large stays hash-only.
func newFixtureRecord(request *invocation, response *invocationResult) *fixtureRecord {
	header := request.header
	record := &fixtureRecord{
		Contract:            header.GetContract(),
		BodySHA256:          bodyDigest(request.body),
		BodyBytes:           len(request.body),
		ContentType:         header.GetContentType(),
		Params:              header.GetParams(),
		ResponseContentType: response.contentType,
	}
	if model := response.model; model.GetId() != "" {
		record.Model = &fixtureModel{ID: model.GetId(), Revision: model.GetRevision()}
	}
	if mediaType, _, _ := mime.ParseMediaType(header.GetContentType()); strings.HasPrefix(mediaType, "text/") &&
		len(request.body) <= 4096 && utf8.Valid(request.body) {
		record.BodyText = string(request.body)
	}
	jsonItems := true
	if mediaType, _, _ := mime.ParseMediaType(response.contentType); mediaType != "application/json" {
		jsonItems = false
	}
	for _, item := range response.items {
		if !json.Valid(item) {
			jsonItems = false
		}
	}
	for _, item := range response.items {
		if jsonItems {
			record.Items = append(record.Items, json.RawMessage(item))
		} else {
			record.ItemsBase64 = append(record.ItemsBase64, base64.StdEncoding.EncodeToString(item))
		}
	}
	return record
}
