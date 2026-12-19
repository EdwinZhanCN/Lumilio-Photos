// Package ops is the agent service: the runs of the signed-in user's
// assistant (chat, resume, cancel and the stream between them), the reads of
// session refs and effects, and the pin board (DESIGN 6.2, 9.5).
package ops

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"

	"github.com/cloudwego/eino/components/model"

	browseops "lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/llm"
	searchops "lumilio.dev/server/internal/search/ops"
)

// The refusals the transport answers: ErrBadRequest is the about:blank 400 and
// ErrNotFound the about:blank 404 of the old handlers (agent.go:316-322). Any
// other error is a 500.
var (
	ErrBadRequest = errors.New("agent: invalid request")
	ErrNotFound   = errors.New("agent: not found")
)

// ChatModels builds the chat model of the stored LLM configuration (llm/ops).
type ChatModels func(ctx context.Context, cfg llm.Config) (model.ToolCallingChatModel, error)

// LLMConfig reads the stored LLM configuration (settings/ops).
type LLMConfig func(r *catalog.Reader, dl wait.Deadline) (llm.Config, error)

// Config is what the service is made of.
type Config struct {
	// Foreground is the writer of requests; Background the writer of the
	// pump's finish after the stream is gone (DESIGN 9.5).
	Foreground *catalog.Writer
	Background *catalog.Writer
	// Reader is the generation's reader, for the reads a run makes outside
	// any request (its tools).
	Reader *catalog.Reader
	Clock  clock.Clock
	Group  *run.Group
	Log    *slog.Logger
	LLM    LLMConfig
	Models ChatModels
	// Browse and Search are the services browse and search-svc provide: the
	// pin source seams and the semantic and text set retrieval (DESIGN 6.3,
	// amendment 551).
	Browse *browseops.Service
	Search *searchops.Service
}

// Service is the agent service of one generation. Its memory (the
// conversations and the run registry) lives as long as the generation.
type Service struct {
	cfg           Config
	conversations *Conversations
	runs          *Registry
	// counters is the threads' ref counters (DESIGN 6.4 "Agent ref
	// counters", amendment 553).
	counters *RefCounters
	// perm draws sample's random members (the old math/rand Perm).
	perm func(int) []int
}

// New makes the service.
func New(cfg Config) *Service {
	return &Service{cfg: cfg, conversations: NewConversations(), runs: NewRegistry(), counters: NewRefCounters(), perm: rand.Perm}
}

// view reads in one snapshot of r under the ReadSnapshot budget.
func view[T any](r *catalog.Reader, dl wait.Deadline, read db.Read[T]) (T, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), read)
}

// foreground writes on the request lane under the WriteForeground budget.
func foreground[T any](s *Service, dl wait.Deadline, write db.Write[T]) (T, error) {
	return catalog.Transact(s.cfg.Foreground, dl.Within(wait.WriteForeground), write)
}

// background writes on the loop lane under the WriteBackground budget.
func background[T any](s *Service, dl wait.Deadline, write db.Write[T]) (T, error) {
	return catalog.Transact(s.cfg.Background, dl.Within(wait.WriteBackground), write)
}

// notFound wraps err as the 404.
func notFound(err error) error { return errors.Join(ErrNotFound, err) }

// badRequest wraps err as the 400.
func badRequest(err error) error { return errors.Join(ErrBadRequest, err) }

// Reader is the generation's reader, for the reads of a Write route that
// holds no ReadScope.
func (s *Service) Reader() *catalog.Reader { return s.cfg.Reader }

// RefCounters is the generation's ref counters.
func (s *Service) RefCounters() *RefCounters { return s.counters }
