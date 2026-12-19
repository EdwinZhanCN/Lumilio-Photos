// Package ops is the classifier unit's service (legacy:
// server/internal/search/indexing/classifier.go, CS; server/app/app.go:1527-1566,
// APP): the startup build of the zero-shot prototypes (the loop
// classifier-prototypes, DESIGN 8.2 "The prototype build"), the zero-shot
// classification of an enrichment's semantic vector, which the pipeline's
// service calls through its Classifier seam, and the admin's preview (DESIGN
// 12 "The zero-shot tags", amendment 565).
package ops

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"lumilio.dev/server/internal/classifier"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	lumenops "lumilio.dev/server/internal/lumen/ops"
)

const (
	// PrototypeRetry is how often the startup build looks again for the
	// semantic text-embed task and retries a failed build (legacy: the
	// ticker of buildClassifierPrototypes, app.go:1547).
	PrototypeRetry = 10 * time.Second
	// DefinitionsTTL bounds how long the scored definitions are kept in
	// memory, so the per-asset enrichment does not read the catalog every
	// job (legacy: classifierCacheTTL, classifier.go:19-21).
	DefinitionsTTL = 60 * time.Second
)

// Config is what New needs.
type Config struct {
	// Enabled is the old Lumen.Enabled(): the configuration's
	// lumen.discovery_enabled (legacy: config.go:185). Without it the
	// prototype build returns at once.
	Enabled bool
	Catalog Catalog
	// Lumen is the inference client; nil is the disabled one.
	Lumen lumenops.Client
	Clock clock.Clock
	Log   *slog.Logger
}

// memo is the service's one cell (DESIGN 6.4, amendment 565 decision 3): the
// scored definitions and the instant they expire (loaded is false while none
// were read or after a pass dropped them), and the background prototype of
// the last pass, nil until one ran in this generation.
type memo struct {
	defs       []classifier.Definition
	loaded     bool
	expires    time.Time
	background []float32
}

// Service is the classifier of one generation.
type Service struct {
	cfg  Config
	log  *slog.Logger
	memo *cell.Cell[memo]
}

// New returns the service. A nil logger discards; a nil inference client is
// the disabled one.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.Lumen == nil {
		cfg.Lumen = lumenops.Disabled{Clock: cfg.Clock}
	}
	return &Service{cfg: cfg, log: log, memo: cell.New(memo{})}
}

// errNoPrompts is a prompt list with nothing in it (CS:114-116).
var errNoPrompts = errors.New("no prompts")

// prototype embeds each prompt with no space selector and ensembles the
// vectors into one prototype, returning the prompts' model (CS:110-143). The
// first embed that fails, an empty vector, or a prompt of another model than
// the first ends it.
func (s *Service) prototype(dl wait.Deadline, prompts []string) ([]float32, string, error) {
	if len(prompts) == 0 {
		return nil, "", errNoPrompts
	}
	vectors := make([][]float32, 0, len(prompts))
	model := ""
	for _, p := range prompts {
		emb, err := s.cfg.Lumen.EmbedText(dl, p, "")
		if err != nil {
			return nil, "", fmt.Errorf("embed prompt %q: %w", p, err)
		}
		if len(emb.Vector) == 0 {
			return nil, "", fmt.Errorf("empty embedding for prompt %q", p)
		}
		if model == "" {
			model = emb.Space
		} else if model != emb.Space {
			return nil, "", fmt.Errorf("%w: %s != %s", classifier.ErrPromptModel, model, emb.Space)
		}
		vectors = append(vectors, emb.Vector)
	}
	proto, err := classifier.Prototype(vectors)
	if err != nil {
		return nil, "", fmt.Errorf("ensemble prompts: %w", err)
	}
	return proto, model, nil
}
