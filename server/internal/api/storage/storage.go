package storage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/recovery"
	"server/internal/storage/scan"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Deps are what the storage operations call. They are used only when a
// request arrives, so the spec export registers with a zero Deps.
type Deps struct {
	Repositories storage.RepositoryManager
	// Counts are the catalog counts of the storage view; without them the
	// view reports no Asset, missing, or Trash counts.
	Counts   RepositoryCounter
	Scans    ScanService
	Recovery RecoveryService
	// Bootstrap refuses the setup primary command once setup is complete.
	Bootstrap BootstrapReader
	// NativeHost reports an in-process Desktop host that approves native
	// filesystem actions.
	NativeHost bool
}

// RepositoryCounter reads the storage view's catalog counts of one
// Repository.
type RepositoryCounter interface {
	Counts(ctx context.Context, repositoryID uuid.UUID) (recovery.Counts, error)
}

// ScanService queues, reads, and cancels Repository verifications.
type ScanService interface {
	RequestScan(ctx context.Context, repositoryID, trigger, requestedBy string) (scan.Receipt, error)
	GetScan(ctx context.Context, repositoryID, scanID string) (repo.RepositoryScan, error)
	GetLatestScan(ctx context.Context, repositoryID string) (repo.RepositoryScan, error)
	ListScans(ctx context.Context, repositoryID string, limit, offset int32) ([]repo.RepositoryScan, error)
	CancelScan(ctx context.Context, repositoryID, scanID string) (repo.RepositoryScan, error)
}

// RecoveryService is the private-recovery inventory the administrator's
// Storage page reads and acts on.
type RecoveryService interface {
	Inventory(ctx context.Context, repositoryID uuid.UUID) (recovery.Inventory, error)
	OpenItem(ctx context.Context, repositoryID uuid.UUID, itemID string) (io.ReadCloser, recovery.Item, error)
	DeleteItem(ctx context.Context, repositoryID uuid.UUID, itemID string, request recovery.Request) (recovery.Item, error)
}

// BootstrapReader reports whether first-run setup is complete.
type BootstrapReader interface {
	IsReady(ctx context.Context) (bool, error)
}

// Register adds the storage operations to api. Literal paths come before
// the {id} paths they share a prefix with, for a router that matches in
// registration order.
func Register(api huma.API, deps Deps) {
	registerSetup(api, deps)
	registerView(api, deps)
	registerRepositories(api, deps)
	registerVerifications(api, deps)
	registerRecovery(api, deps)
	registerLocations(api, deps)
	registerCandidates(api, deps)
	registerHostActions(api, deps)
	registerDiagnostics(api, deps)
}

// The guards of the storage routes: every one needs a session; all but the
// upload targets need an administrator; and all but the create commands
// (which first-run setup uses) need a completed setup.
var (
	targetGuards  = []httpx.Guard{httpx.Auth, httpx.Initialized}
	adminGuards   = []httpx.Guard{httpx.Auth, httpx.Admin, httpx.Initialized}
	createGuards  = []httpx.Guard{httpx.Auth, httpx.Admin}
	storageTags   = []string{"storage"}
	repoTags      = []string{"repositories"}
	hostTags      = []string{"host-actions"}
	setupTags     = []string{"setup"}
	repositoryIDs = "Repository UUID"
)

func documented(status int, description string) httpx.Problem {
	return httpx.Problem{Status: status, Description: description}
}

// requestKey is the Idempotency-Key a journaled command runs under: the
// client's, or a fresh one. (Huma binds no parameter of an embedded
// unexported struct, so every input spells its own header field.)
func requestKey(header string) string {
	if requestID := strings.TrimSpace(header); requestID != "" {
		return requestID
	}
	return uuid.NewString()
}

// keyed answers a journaled command's refusal with the Idempotency-Key it
// ran under, as its success is.
func keyed(ctx context.Context, requestID string, failure problem.Failure) error {
	return httpx.FailWith(ctx, failure, http.Header{"Idempotency-Key": []string{requestID}})
}

// adminID returns the signed-in administrator's user ID, or nil.
func adminID(ctx context.Context) *int32 {
	user, ok := httpx.Principal(ctx)
	if !ok || !auth.IsAdminRole(user.Role) {
		return nil
	}
	id := int32(user.UserID)
	return &id
}

// actor names the administrator in the lifecycle journal and audit log.
func actor(ctx context.Context, fallback string) string {
	if id := adminID(ctx); id != nil {
		return fmt.Sprintf("web:user:%d", *id)
	}
	return fallback
}

// lifecycleRequest is the journal identity of an administrator's storage
// command.
func lifecycleRequest(ctx context.Context, requestID string) storage.LifecycleRequest {
	return storage.LifecycleRequest{
		RequestID: requestID, Actor: actor(ctx, "web:admin"), ActorUserID: adminID(ctx), HostInstanceID: hostInstanceID(),
	}
}

// optionalOneOf refuses a value that is set and not one of allowed, as the
// gin binding "omitempty,oneof" did; the schema cannot say it without
// refusing an explicit empty string.
func optionalOneOf(ctx context.Context, field, value string, allowed ...string) error {
	if value == "" || slices.Contains(allowed, value) {
		return nil
	}
	return httpx.Fail(ctx, problem.About(http.StatusBadRequest, fmt.Errorf("%s must be one of %s", field, strings.Join(allowed, ", "))))
}

func hostInstanceID() string {
	host, err := os.Hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(host)
}
