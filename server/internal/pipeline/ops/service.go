package ops

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	"lumilio.dev/server/internal/native/ffmpeg"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/settings"
	settingsstore "lumilio.dev/server/internal/settings/store"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// Gated is what the gate in front of a delivery's work answers.
type Gated = compose.Gated

// Catalog is what the operations ask of the catalog: one method for each read
// and each write of the stage deliveries. Its production form (NewCatalog)
// puts each on its lane and under its budget; a test gives the operations a
// fake, so what is tested here is the operations' own decisions and the
// transaction bodies are tested in pipeline/compose and pipeline/store.
type Catalog interface {
	// Gate runs the pre-checks of a delivery at now.
	Gate(dl wait.Deadline, i compose.Identity, now time.Time) (Gated, error)
	// Locate reads the source the delivery works on (compose.ErrStale when
	// it is not current), through access.View: a handle on its place carries
	// the Stamped cutover (DESIGN 11, amendment 530).
	Locate(st access.Stamper, dl wait.Deadline, i compose.Identity) (access.Stamped[compose.Located], error)
	// Thumbnail reads the derivative an enrichment loads (compose.ErrNotReady
	// or compose.ErrStale when it cannot), through access.View as Locate does.
	Thumbnail(st access.Stamper, dl wait.Deadline, i compose.Identity, size pipeline.ThumbnailSize) (access.Stamped[compose.Derived], error)
	// ML reads the effective ML switches.
	ML(dl wait.Deadline) (settings.ML, error)
	// InBioAlbum reads whether the Asset is in a bio album (amendment 459).
	InBioAlbum(dl wait.Deadline, asset compose.Identity) (bool, error)
	// The commits of the four stages (background lane).
	Analyzed(dl wait.Deadline, a compose.Analysis) (compose.Analyzed, error)
	// AnalyzeSourceChanged acknowledges an analysis whose original is not the
	// size its content has, without metadata and without the stack apply (K4).
	AnalyzeSourceChanged(dl wait.Deadline, i compose.Identity) (pipeline.Outcome, error)
	Derived(dl wait.Deadline, d compose.Derivatives) (pipeline.Outcome, error)
	Transcoded(dl wait.Deadline, i compose.Identity) (pipeline.Outcome, error)
	Enriched(dl wait.Deadline, e compose.Enrichment) (pipeline.Outcome, error)
	// Failed records a failed execution (background lane).
	Failed(dl wait.Deadline, f pipelinestore.Failed) (pipeline.Outcome, error)
}

// NewCatalog is the Catalog over the generation's catalog: reads on the
// reader, every commit on the background writer (DESIGN 6.1, amendment 413).
func NewCatalog(reader *catalog.Reader, background *catalog.Writer) Catalog {
	return liveCatalog{reader: reader, bg: background}
}

type liveCatalog struct {
	reader *catalog.Reader
	bg     *catalog.Writer
}

var (
	stages     = pipelinestore.Stages{}
	mlSettings = settingsstore.Settings{}
)

// system is the scope of a delivery: it works for no request.
func system() owner.Scope { return owner.System() }

func (c liveCatalog) Gate(dl wait.Deadline, i compose.Identity, now time.Time) (Gated, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), compose.Gate(i, now))
}

func (c liveCatalog) Locate(st access.Stamper, dl wait.Deadline, i compose.Identity) (access.Stamped[compose.Located], error) {
	return access.View(st, c.reader, dl.Within(wait.ReadSnapshot), compose.Locate(system(), i))
}

func (c liveCatalog) Thumbnail(st access.Stamper, dl wait.Deadline, i compose.Identity, size pipeline.ThumbnailSize) (access.Stamped[compose.Derived], error) {
	return access.View(st, c.reader, dl.Within(wait.ReadSnapshot), compose.Thumbnail(i, size))
}

func (c liveCatalog) ML(dl wait.Deadline) (settings.ML, error) {
	s, err := catalog.View(c.reader, dl.Within(wait.ReadSnapshot), mlSettings.Get())
	return s.Settings.ML, err
}

func (c liveCatalog) InBioAlbum(dl wait.Deadline, i compose.Identity) (bool, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), albumstore.InBioAlbum(i.Asset))
}

func (c liveCatalog) Analyzed(dl wait.Deadline, a compose.Analysis) (compose.Analyzed, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), compose.Analyze(a))
}

func (c liveCatalog) AnalyzeSourceChanged(dl wait.Deadline, i compose.Identity) (pipeline.Outcome, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), compose.AnalyzeSourceChanged(i))
}

func (c liveCatalog) Derived(dl wait.Deadline, d compose.Derivatives) (pipeline.Outcome, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), compose.ApplyDerivatives(d))
}

func (c liveCatalog) Transcoded(dl wait.Deadline, i compose.Identity) (pipeline.Outcome, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), compose.Transcoded(i))
}

func (c liveCatalog) Enriched(dl wait.Deadline, e compose.Enrichment) (pipeline.Outcome, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), compose.Enrich(e))
}

func (c liveCatalog) Failed(dl wait.Deadline, f pipelinestore.Failed) (pipeline.Outcome, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), stages.FailWrite(f))
}

// Files is what the operations use of repofs.Reads.
type Files interface {
	ReadAll(repo repofs.Repo, p repofs.Path, limit int64) ([]byte, error)
	WithStream(repo repofs.Repo, p repofs.Path, fn func(f io.ReadSeeker, size, mtimeNs int64) error) error
	WithPinned(repo repofs.Repo, p repofs.Path, fn func(abs string) error) error
}

// Artifacts is what the operations use of repofs.ArtifactFS. A name already
// taken is adopted whatever its bytes (amendment 463), so no caller reads
// adopted or names repofs.ErrImmutableConflict to decide an outcome.
type Artifacts interface {
	Publish(repo repofs.Repo, art repofs.ArtifactID, data []byte) (adopted bool, err error)
	PublishFile(repo repofs.Repo, art repofs.ArtifactID, src hostfs.File) (adopted bool, err error)
	PublishCopy(repo repofs.Repo, art repofs.ArtifactID, src repofs.Path, size int64) (adopted bool, err error)
}

var (
	_ Files     = repofs.Reads{}
	_ Artifacts = repofs.ArtifactFS{}
)

// Admission is the governor of the host's resources, as a delivery's steps
// use it (work.Governor).
type Admission interface {
	Demands() states.DemandCatalog
	Run(dl wait.Deadline, d work.Demand, fn func() error) error
}

var _ Admission = (*work.Governor)(nil)

// Config is what New needs.
type Config struct {
	Catalog   Catalog
	Clock     clock.Clock
	Reads     Files
	Artifacts Artifacts
	Admission Admission
	// Stamper stamps the reads of a delivery's source and derivatives with the
	// cutover sequence a handle on them carries (access.View, DESIGN 11,
	// amendment 530).
	Stamper access.Stamper
	// FFmpeg runs ffmpeg and ffprobe: the manifest's programs with its threads
	// and preset (ffmpeg.New); the runs are package functions over it.
	FFmpeg *ffmpeg.Tools
	// Accel is the hardware backend the transcode and the thumbnail frame use.
	Accel ffmpeg.Accel
	// Metadata is the exiftool extractor of each kind.
	Metadata MetadataTools
	// Imaging makes the derivatives of an image and the crops of faces (libvips).
	Imaging Imaging
	// Scratch holds the files the native tools write; the zero value is the
	// host's temporary directory.
	Scratch hostfs.Scratch
	// Lumen is the inference client; Disabled when the integration is off.
	Lumen lumenops.Client
	Log   *slog.Logger
}

// Service is the pipeline unit's operations.
type Service struct {
	cfg Config
	log *slog.Logger

	// classifier is the one zero-shot classifier the classifier unit registers.
	classifier atomic.Pointer[registered]
	// rebuilds is the people rebuild people-svc registers (RegisterRebuildEnds);
	// nil until then, and in a build without it.
	rebuilds *cell.Cell[RebuildEnds]
}

type registered struct{ c Classifier }

// New returns the service. A nil logger is a discarding one and a nil inference
// client is the disabled one (INV-74).
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.Lumen == nil {
		cfg.Lumen = lumenops.Disabled{Clock: cfg.Clock}
	}
	return &Service{cfg: cfg, log: log, rebuilds: cell.New[RebuildEnds](nil)}
}

// Classifier is the zero-shot classification of an enrichment's semantic
// embedding (legacy: queue.EnrichmentClassifier, search/indexing/classifier.go),
// served by the unit classifier, which registers it (DESIGN 12).
type Classifier interface {
	Classify(dl wait.Deadline, vector []float32, model string) ([]search.AITag, error)
}

// ErrClassifier is a registration the service refuses: no classifier, or a
// second one.
var ErrClassifier = errors.New("pipeline: the classifier registration is refused")

// RegisterClassifier keeps c for the enrichment's zero-shot step. A build
// without the classifier unit never calls it, and the step is skipped with the
// Asset's tags as they were. nil, or a second registration, is refused.
func (s *Service) RegisterClassifier(c Classifier) error {
	if c == nil {
		return fmt.Errorf("%w: nil", ErrClassifier)
	}
	if !s.classifier.CompareAndSwap(nil, &registered{c}) {
		return fmt.Errorf("%w: already registered", ErrClassifier)
	}
	return nil
}

// zeroShot is the registered classifier, nil in a build without the unit.
func (s *Service) zeroShot() Classifier {
	if r := s.classifier.Load(); r != nil {
		return r.c
	}
	return nil
}

// RebuildEnds is the people rebuild as a face apply reads it: the rebuilds that
// reached done or failed (DESIGN 8.2, amendment 564). people-svc's
// *people/ops.Service is one.
type RebuildEnds interface{ Ended() []people.Fence }

// ErrRebuildEnds is a registration the service refuses: none, or a second one.
var ErrRebuildEnds = errors.New("pipeline: the people rebuild registration is refused")

// RegisterRebuildEnds keeps r in a cell of the service, for the enrichment's
// publish step. Its one caller outside tests is people-svc's wire_people.go,
// once, before any delivery or step runs (amendment 564). nil, or a second
// registration, is refused with ErrRebuildEnds and the first stays.
func (s *Service) RegisterRebuildEnds(r RebuildEnds) error {
	if r == nil {
		return fmt.Errorf("%w: nil", ErrRebuildEnds)
	}
	return cell.Do(s.rebuilds, func(v *RebuildEnds) error {
		if *v != nil {
			return fmt.Errorf("%w: already registered", ErrRebuildEnds)
		}
		*v = r
		return nil
	})
}

// rebuildsEnded are the fences of the rebuilds the registered people rebuild
// says ended, read now; nil when nothing is registered (a fence then refuses
// the apply, which snoozes, until the next rebuild's first transaction or
// startup step 6 clears it).
func (s *Service) rebuildsEnded() []people.Fence {
	r := cell.Do(s.rebuilds, func(v *RebuildEnds) RebuildEnds { return *v })
	if r == nil {
		return nil
	}
	return r.Ended()
}

// errUnconfigured is a service asked for what its config does not hold.
var errUnconfigured = errors.New("pipeline: the operations are not configured for this step")
