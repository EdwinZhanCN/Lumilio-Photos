package ops

import (
	"fmt"
	"log/slog"
	"strings"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/cloud"
	cloudstore "lumilio.dev/server/internal/cloud/store"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/statefs"
)

// Request is what the steps of a request ask for their deadlines (*httpapi.Call
// is one).
type Request interface {
	Deadline(b wait.Budget) wait.Deadline
}

// Within is the Request of work that has a deadline already, a test's: every
// budget is cut at it.
type Within wait.Deadline

// Deadline is the budget b, never later than the deadline w is.
func (w Within) Deadline(b wait.Budget) wait.Deadline { return wait.Deadline(w).Within(b) }

// Access identifies the caller of an owner-scoped operation: an administrator
// reaches every credential, run and binding, another user only their own
// (legacy: CredentialAccess).
type Access struct {
	User  owner.UserID
	Admin bool
}

// Scope is the owner scope of the access.
func (a Access) Scope() owner.Scope {
	if a.Admin {
		return owner.Everyone()
	}
	return owner.Of(a.User)
}

// Activities is the generation's registry of activity holders.
type Activities interface {
	WithActivity(holder string, fn func() error) error
}

// SidecarReader is what the materialize uses of repofs.SidecarFS.
type SidecarReader interface {
	ReadSidecar(repo repofs.Repo, entry repofs.Path, content repofs.SidecarContent) (repofs.SidecarRecord, error)
}

var _ SidecarReader = repofs.SidecarFS{}

// Config is what New needs.
type Config struct {
	// Reader is the generation's catalog reader, which Admit reads the Repository
	// on; Catalog is everything else the operations ask of the catalog.
	Reader    *catalog.Reader
	Catalog   Catalog
	Providers *Registry
	// Admit is storage/ops.Service.Admit, the one maker of an admission (11).
	Admit func(r *catalog.Reader, dl wait.Deadline, rid id.ID, expectedBytes uint64) (proof.Admission, error)
	// Stamper stamps the read of a Repository's row with the cutover sequence a
	// handle made from it carries (access.View, DESIGN 11, amendment 530).
	Stamper access.Stamper
	Upload  repofs.UploadFS
	Scan    repofs.ScanFS
	// Sidecars reads the sidecar at the target of a materialized file; nil reads
	// none (a test).
	Sidecars SidecarReader
	// Go starts a goroutine of the generation's group (run.Group.Go); an import
	// is one.
	Go func(name string, f func(stop wait.Deadline))
	// Activities registers the holder of a Repository's importing activity for
	// as long as the import runs (access.Coordinator.WithActivity, DESIGN 6.6).
	Activities Activities
	Clock      clock.Clock
	IDs        id.Source
	Log        *slog.Logger
}

// Service is the cloud unit's operations that write. Its read operations are
// on Reads.
type Service struct {
	cfg   Config
	log   *slog.Logger
	state *cell.Cell[memory]
}

// memory is what the process remembers of credentials and runs: the
// authentication entries that wait for a challenge, and the runs that have a
// goroutine (legacy: pendingAuth and activeImports).
type memory struct {
	pending map[id.ID]pendingAuth
	active  map[id.ID]*activeRun
}

type pendingLookup struct {
	p  pendingAuth
	ok bool
}

type pendingAuth struct {
	provider ProviderKind
	state    any
}

// New returns the service.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{cfg: cfg, log: log, state: cell.New(memory{pending: map[id.ID]pendingAuth{}, active: map[id.ID]*activeRun{}})}
}

// ProviderTitle is the title key of a provider; an unknown provider is its own
// title (legacy: ProviderTitle).
func (s *Service) ProviderTitle(provider string) string {
	if p, err := s.cfg.Providers.Get(ProviderKind(provider)); err == nil {
		return p.Descriptor().Title
	}
	return provider
}

// CreateIn is a credential to create.
type CreateIn struct {
	Provider    string
	DisplayName string
	Inputs      map[string]string
	Access      Access
}

// AuthOut is the answer of a creation, a challenge or a reconnect.
type AuthOut struct {
	Credential cloud.Credential
	AuthStatus string
	Challenge  *Challenge
}

// CreateCredential authenticates with a provider and saves the credential of
// the caller (legacy: CreateCredential). An account that has a row is updated
// in place when the caller sees its owner.
func (s *Service) CreateCredential(rq Request, in CreateIn) (AuthOut, error) {
	rq = Within(rq.Deadline(wait.CloudProvider))
	provider, err := s.cfg.Providers.Get(ProviderKind(in.Provider))
	if err != nil {
		return AuthOut{}, err
	}
	identity, err := provider.Identity(in.Inputs)
	if err != nil {
		return AuthOut{}, err
	}
	credential := s.cfg.IDs.New()
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		displayName = identity.DefaultName
	}
	artifactDir := provider.DefaultArtifactDir(credential)
	scope := in.Access.Scope()
	existing, err := s.cfg.Catalog.CredentialByIdentity(rq.Deadline(wait.ReadSnapshot), scope, in.Provider, identity.Hash)
	if err != nil {
		return AuthOut{}, err
	}
	if existing != nil {
		credential = existing.ID
		if strings.TrimSpace(existing.DisplayName) != "" {
			displayName = existing.DisplayName
		}
		if strings.TrimSpace(existing.ArtifactDir) != "" {
			artifactDir = existing.ArtifactDir
		}
	}
	res, err := provider.Authenticate(rq.Deadline(wait.CloudProvider), AuthInput{
		Credential: credential, DisplayName: displayName, Inputs: in.Inputs, ArtifactDir: artifactDir, Identity: identity,
	})
	if err != nil {
		return AuthOut{}, err
	}
	created, err := s.cfg.Catalog.CreateCredential(rq.Deadline(wait.WriteForeground), scope, in.Access.User, cloudstore.NewCredential{
		ID: credential, Provider: in.Provider, DisplayName: displayName, IdentityHash: identity.Hash, MaskedIdentity: identity.Masked,
		Auth: authResult(res),
	})
	if err != nil {
		return AuthOut{}, err
	}
	s.remember(created.Credential.ID, ProviderKind(in.Provider), res.Pending)
	return AuthOut{Credential: created.Credential, AuthStatus: res.AuthStatus, Challenge: res.Challenge}, nil
}

func authResult(r AuthResult) cloudstore.AuthResult {
	return cloudstore.AuthResult{Status: r.Status, PublicConfig: r.Public, ArtifactDir: r.ArtifactDir}
}

// remember keeps the state a provider's pending challenge needs.
func (s *Service) remember(credential id.ID, provider ProviderKind, state any) {
	if state == nil {
		return
	}
	cell.Do(s.state, func(m *memory) struct{} {
		m.pending[credential] = pendingAuth{provider: provider, state: state}
		return struct{}{}
	})
}

// forget drops the pending challenge of a credential and returns the gates of
// the runs that use it, to be opened.
func (s *Service) forget(credential id.ID) []*activeRun {
	return cell.Do(s.state, func(m *memory) []*activeRun {
		delete(m.pending, credential)
		var runs []*activeRun
		for _, r := range m.active {
			if r.credential == credential {
				runs = append(runs, r)
			}
		}
		return runs
	})
}

// VerifyChallenge submits the answer to a challenge (legacy:
// VerifyCredentialChallenge). A refused answer puts the credential in error.
//
// The row is read whatever its owner: the caller who does not own it is
// refused by the verify cell, first, before the pending entry is looked at
// and before the provider is asked (sync_service.go:310-320; amendment 525).
func (s *Service) VerifyChallenge(rq Request, credential id.ID, inputs map[string]string, access Access) (AuthOut, error) {
	rq = Within(rq.Deadline(wait.CloudProvider))
	scope := access.Scope()
	cur, err := s.cfg.Catalog.Credential(rq.Deadline(wait.ReadSnapshot), owner.System(), credential)
	if err != nil {
		return AuthOut{}, err
	}
	pend := cell.Do(s.state, func(m *memory) pendingLookup {
		p, ok := m.pending[credential]
		return pendingLookup{p, ok}
	})
	if err := verifyRefusal(cur.Status, scope.Sees(cur.Owner), pend.ok); err != nil {
		return AuthOut{}, err
	}
	provider, err := s.cfg.Providers.Get(pend.p.provider)
	if err != nil {
		return AuthOut{}, err
	}
	res, err := provider.VerifyChallenge(rq.Deadline(wait.CloudProvider), ChallengeInput{Credential: cur, Inputs: inputs, Pending: pend.p.state})
	if err != nil {
		if _, werr := s.cfg.Catalog.Verify(rq.Deadline(wait.WriteForeground), scope, credential, true, nil); werr != nil {
			s.log.Warn("cloud: mark credential error", "credential", credential.String(), "error", werr)
		}
		return AuthOut{}, err
	}
	stored := authResult(res)
	updated, err := s.cfg.Catalog.Verify(rq.Deadline(wait.WriteForeground), scope, credential, true, &stored)
	if err != nil {
		return AuthOut{}, err
	}
	s.forget(credential)
	return AuthOut{Credential: updated, AuthStatus: res.AuthStatus}, nil
}

// verifyRefusal is what the verify cells refuse before the provider is asked:
// the owner refusal of a caller who does not own the row, then, with no
// pending entry, the no-pending-challenge refusal (cloud.DecideVerify). nil
// lets the provider be asked; the write steps the cell again with its answer.
func verifyRefusal(from cloud.CredentialState, owns, pending bool) error {
	if owns && pending {
		return nil
	}
	if _, err := cloud.DecideVerify(from, owns, pending, false, ""); err != nil {
		return err
	}
	return fmt.Errorf("%w: %s x verify refused nothing for a caller who owns %v with a pending entry %v", cloud.ErrTarget, from, owns, pending)
}

// Disconnect pauses a credential: it cannot start imports and the runs that
// use it are cancelled (legacy: DisconnectCredential).
func (s *Service) Disconnect(rq Request, credential id.ID, access Access) error {
	if _, err := s.cfg.Catalog.Disconnect(rq.Deadline(wait.WriteForeground), access.Scope(), credential); err != nil {
		return err
	}
	s.cancelCredentialWork(credential)
	return nil
}

func (s *Service) cancelCredentialWork(credential id.ID) {
	for _, r := range s.forget(credential) {
		r.cancel()
	}
}

// Reconnect authenticates a credential again, with the stored session when no
// password is given (legacy: ReconnectCredential).
func (s *Service) Reconnect(rq Request, credential id.ID, inputs map[string]string, access Access) (AuthOut, error) {
	rq = Within(rq.Deadline(wait.CloudProvider))
	scope := access.Scope()
	password := strings.TrimSpace(inputs["password"])
	cur, err := s.cfg.Catalog.CheckReconnect(rq.Deadline(wait.ReadSnapshot), scope, credential, password != "")
	if err != nil {
		return AuthOut{}, fmt.Errorf("credential not found: %w", err)
	}
	if cur.Status == cloud.CredConnected && len(inputs) == 0 {
		return AuthOut{Credential: cur, AuthStatus: AuthConnected}, nil
	}
	provider, err := s.cfg.Providers.Get(ProviderKind(cur.Provider))
	if err != nil {
		return AuthOut{}, err
	}
	if password == "" {
		if !sessionValid(rq, provider, cur) {
			return AuthOut{Credential: cur, AuthStatus: AuthPasswordRequired}, nil
		}
		updated, err := s.cfg.Catalog.ReconnectSession(rq.Deadline(wait.WriteForeground), scope, credential)
		if err != nil {
			return AuthOut{}, err
		}
		return AuthOut{Credential: updated, AuthStatus: AuthConnected}, nil
	}
	// The old server derived the identity from the masked account, which fails
	// for want of a password and left the identity empty; the provider
	// authenticates from the inputs.
	identity, _ := provider.Identity(map[string]string{"username": cur.MaskedIdentity, "domain": cur.PublicConfig["domain"]})
	res, err := provider.Authenticate(rq.Deadline(wait.CloudProvider), AuthInput{
		Credential: credential, DisplayName: cur.DisplayName, Inputs: inputs, ArtifactDir: cur.ArtifactDir, Identity: identity,
	})
	if err != nil {
		return AuthOut{}, fmt.Errorf("reconnect authentication failed: %w", err)
	}
	updated, err := s.cfg.Catalog.ReconnectPassword(rq.Deadline(wait.WriteForeground), scope, credential, authResult(res))
	if err != nil {
		return AuthOut{}, err
	}
	s.remember(credential, ProviderKind(cur.Provider), res.Pending)
	return AuthOut{Credential: updated, AuthStatus: res.AuthStatus, Challenge: res.Challenge}, nil
}

// sessionValid reports whether the stored session of a credential opens and
// is accepted: a session that cannot be opened or is not valid asks for the
// password (sync_service.go:381-397), so its error is no failure of the
// request.
func sessionValid(rq Request, provider Provider, cur cloud.Credential) bool {
	importer, err := provider.NewImporter(rq.Deadline(wait.CloudProvider), cur)
	if err != nil {
		return false
	}
	return importer.ForceAuth(rq.Deadline(wait.CloudProvider)) == nil
}

// RemoveCredential retires a credential: its bindings are disabled, its
// secrets and identity cleared in place so that the runs, cursors and files
// that refer to it stay (legacy: RemoveCredential).
func (s *Service) RemoveCredential(rq Request, credential id.ID, access Access) error {
	removed, err := s.cfg.Catalog.Remove(rq.Deadline(wait.WriteForeground), access.Scope(), credential)
	if err != nil {
		return fmt.Errorf("retire credential: %w", err)
	}
	s.cancelCredentialWork(credential)
	if dir := removed.Previous.ArtifactDir; dir != "" {
		if err := statefs.RemoveTree(dir); err != nil {
			s.log.Warn("cloud: remove credential artifact directory", "dir", dir, "error", err)
		}
	}
	return nil
}

// Run reads an import run the caller sees.
func (s *Service) Run(rq Request, run id.ID, access Access) (cloud.ImportRun, error) {
	return s.cfg.Catalog.Run(rq.Deadline(wait.ReadSnapshot), access.Scope(), run)
}

// Recover is startup step 6 for import runs: what a dead process left active is
// settled (legacy: RecoverInterruptedRuns; the Repositories' activity is the
// storage unit's).
func (s *Service) Recover(dl wait.Deadline) error {
	r, err := s.cfg.Catalog.Recover(dl)
	if err != nil {
		return err
	}
	if r.Cancelled+r.Interrupted > 0 {
		s.log.Info("cloud import runs settled at start", "cancelled", r.Cancelled, "interrupted", r.Interrupted)
	}
	return nil
}

// sidecarAt reads the sidecar of the file now at target for the content just
// proven for it (legacy: storage/scan/known.go:62-69, readSidecarAt); none, one
// for other bytes and a read that fails are nil.
func (s *Service) sidecarAt(t Target, target repofs.Path, content sidecar.Content) *sidecar.Record {
	if s.cfg.Sidecars == nil {
		return nil
	}
	rec, err := s.cfg.Sidecars.ReadSidecar(t.Handle, target, repofs.SidecarContent{
		HashAlgorithm: content.HashAlgorithm, ContentHash: content.ContentHash, Size: content.Size,
	})
	if err != nil {
		s.log.Debug("cloud: sidecar not applied", "path", target.String(), "error", err)
		return nil
	}
	return &sidecar.Record{Content: content, Facts: sidecar.Facts{Rating: rec.Rating, Liked: rec.Liked, Tags: rec.Tags}, UpdatedAt: rec.UpdatedAt}
}
