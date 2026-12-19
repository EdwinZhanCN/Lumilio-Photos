// Package ops is the operations of the setup unit: the public status, the
// administrator's review of the Primary Repository target, the start-up
// reconcile of the bootstrap phase and the two commands that make the Primary
// Repository, create and adopt. Each command is a journaled step list under the
// lifecycle lease of its target (DESIGN 6.6, 6.8); every transaction body is a
// function of setup/store or storage/store, and every file is changed through
// repofs.LifecycleFS. The assessment and the consent gate are storage/ops's, so
// one key signs and checks every token (DESIGN 11, "The token key").
package ops

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// Storage is what setup asks of the storage service: the setup_primary review
// of the default Location and the consent gate with its rejected audit row.
// *storage/ops.Service is it.
type Storage interface {
	AssessPrimary(dl wait.Deadline) (storageops.Assessed, error)
	AdmitTarget(dl wait.Deadline, req storageops.Request, action string, c storageops.Consent, a storageops.Assessed) ([]policy.Risk, error)
}

var _ Storage = (*storageops.Service)(nil)

// Config is what New needs.
type Config struct {
	Catalog Catalog
	Storage Storage
	Clock   clock.Clock
	IDs     id.Source
	// Coordinator is the generation's access coordinator: lifecycle leases,
	// barriers and runtime ownership.
	Coordinator *access.Coordinator
	// Lifecycle is the generation's LifecycleFS. A command binds it to its
	// barrier before it changes an identity.
	Lifecycle repofs.LifecycleFS
	// DefaultPath is `storage.path`, the configured Default Storage Location.
	DefaultPath string
	// Host is the host instance id a command records (the old os.Hostname).
	Host string
	Log  *slog.Logger
}

// Service is the setup unit's operations.
type Service struct {
	cfg Config
	log *slog.Logger
}

// New returns the service. The recovery of the adoption journal is
// AdoptRecoverer, registered with the storage service, whose step 4 settles
// every incomplete row (DESIGN 8.2, amendment 454).
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.Host == "" {
		if h, err := os.Hostname(); err == nil {
			cfg.Host = strings.TrimSpace(h)
		}
	}
	return &Service{cfg: cfg, log: log}
}

// AdoptRecoverer is the recovery of an `adopt_primary_repository` row, in the
// form the storage service registers for a kind (storageops.Service
// .RegisterRecoverer): it runs under the lease of the row's target.
func (s *Service) AdoptRecoverer() storageops.Recoverer { return s.recoverAdopt }

func (s *Service) host(req storageops.Request) string {
	if strings.TrimSpace(req.HostInstanceID) != "" {
		return req.HostInstanceID
	}
	return s.cfg.Host
}

// Refusals of the setup commands (legacy: storage/setup_primary.go).
var (
	// ErrNotAdoptable is an adoption whose target is not in an adoptable state
	// on the facts sampled by the command; it is answered as a stale review.
	ErrNotAdoptable = errors.New("primary repository target is not adoptable")
	// ErrLayoutObstructed is a layout repair blocked by a file where a
	// directory belongs or by a denied directory. Nothing is replaced.
	ErrLayoutObstructed = errors.New("repository layout repair is obstructed")
	// ErrAssessmentStale is an adoption whose expected Repository identity is
	// not the one at the target.
	ErrAssessmentStale = errors.New("storage assessment is stale")
	// ErrAdminRequired is an adoption without an administrator caller.
	ErrAdminRequired = errors.New("setup adoption requires an administrator")
)

// begin inserts the journal row of a command, or finds the row of its request
// id (amendment 047).
func (s *Service) begin(dl wait.Deadline, req storageops.Request, kind string, payload []byte, state []byte, targetID string) (store.Began, error) {
	return s.cfg.Catalog.BeginOperation(storageops.Foreground, dl, store.BeginRequest{
		RequestID: strings.TrimSpace(req.RequestID), Kind: kind, Payload: payload,
		Actor: req.Actor, ActorUserID: req.ActorUserID, HostInstanceID: s.host(req),
		TargetType: "repository", TargetID: targetID, State: state,
	})
}

// acquire takes the lifecycle lease of a command. A lease that cannot be taken
// in time is the Repository being busy (legacy: acquireRepositoryMutationContext).
func (s *Service) acquire(dl wait.Deadline, sp access.Spec) (*access.Lease, error) {
	l, err := s.cfg.Coordinator.AcquireLifecycle(dl, sp)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err)
	}
	return l, nil
}
