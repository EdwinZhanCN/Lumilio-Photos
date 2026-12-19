package ops

import (
	"errors"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/cloud"
	cloudstore "lumilio.dev/server/internal/cloud/store"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// ReadCatalog is what the read operations ask of the catalog: each method takes
// the request's reader first and runs on a snapshot of it. A test gives the
// operations a fake.
type ReadCatalog interface {
	Credentials(r *catalog.Reader, dl wait.Deadline, scope owner.Scope) ([]cloud.Credential, error)
	Credential(r *catalog.Reader, dl wait.Deadline, scope owner.Scope, cid id.ID) (cloud.Credential, error)
	Run(r *catalog.Reader, dl wait.Deadline, scope owner.Scope, rid id.ID) (cloud.ImportRun, error)
	Bindings(r *catalog.Reader, dl wait.Deadline, scope owner.Scope, repository id.ID) ([]cloud.Binding, error)
}

// NewReadCatalog is the ReadCatalog over the request's reader (DESIGN 9.3).
func NewReadCatalog() ReadCatalog { return liveReads{} }

type liveReads struct{}

func (liveReads) Credentials(r *catalog.Reader, dl wait.Deadline, scope owner.Scope) ([]cloud.Credential, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), cloudstore.Credentials{}.List(scope))
}

func (liveReads) Credential(r *catalog.Reader, dl wait.Deadline, scope owner.Scope, cid id.ID) (cloud.Credential, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), cloudstore.Credentials{}.Get(scope, cid))
}

func (liveReads) Run(r *catalog.Reader, dl wait.Deadline, scope owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), cloudstore.ImportRuns{}.Get(scope, rid))
}

func (liveReads) Bindings(r *catalog.Reader, dl wait.Deadline, scope owner.Scope, repository id.ID) ([]cloud.Binding, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), cloudstore.Bindings{}.List(scope, repository))
}

// ReadsConfig is what NewReads needs. Providers are the descriptors the registry
// holds (data); the catalog is the store seam.
type ReadsConfig struct {
	Catalog   ReadCatalog
	Providers []Descriptor
	Clock     clock.Clock
}

// Reads is the cloud unit's read operations; it holds no writer.
type Reads struct {
	cfg ReadsConfig
}

// NewReads returns the read operations.
func NewReads(cfg ReadsConfig) *Reads { return &Reads{cfg: cfg} }

// Providers is the descriptor of every provider that can create a credential.
func (r *Reads) Providers() []Descriptor { return r.cfg.Providers }

// ProviderTitle is the title key of a provider; an unknown provider is its own
// title (legacy: ProviderTitle).
func (r *Reads) ProviderTitle(provider string) string {
	for _, d := range r.cfg.Providers {
		if string(d.ID) == provider {
			return d.Title
		}
	}
	return provider
}

// Credentials lists the credentials of the scope, without secrets.
func (r *Reads) Credentials(rd *catalog.Reader, dl wait.Deadline, scope owner.Scope) ([]cloud.Credential, error) {
	return r.cfg.Catalog.Credentials(rd, dl, scope)
}

// Run reads an import run the scope sees.
func (r *Reads) Run(rd *catalog.Reader, dl wait.Deadline, scope owner.Scope, run id.ID) (cloud.ImportRun, error) {
	return r.cfg.Catalog.Run(rd, dl, scope, run)
}

// Source is one credential bound to a Repository, with the newest run of its
// import (legacy: RepositoryCloudSource).
type Source struct {
	Binding    cloud.Binding
	Credential cloud.Credential
	LatestRun  *cloud.ImportRun
}

// Status is the cloud sources of a Repository, newest first (legacy:
// RepositoryCloudStatus). The first source is the legacy single binding.
type Status struct{ Sources []Source }

// RepositoryStatus reads the sources of a Repository that the scope sees. A
// Repository with none, or that does not exist, has none.
func (r *Reads) RepositoryStatus(rd *catalog.Reader, dl wait.Deadline, scope owner.Scope, repository id.ID) (Status, error) {
	bs, err := r.cfg.Catalog.Bindings(rd, dl, scope, repository)
	if err != nil {
		return Status{}, err
	}
	out := Status{Sources: make([]Source, 0, len(bs))}
	for _, b := range bs {
		cred, err := r.cfg.Catalog.Credential(rd, dl, owner.System(), b.Credential)
		if err != nil {
			return Status{}, err
		}
		src := Source{Binding: b, Credential: cred}
		if !b.LastRun.IsZero() {
			switch run, err := r.cfg.Catalog.Run(rd, dl, owner.System(), b.LastRun); {
			case err == nil:
				src.LatestRun = &run
			case !errors.Is(err, cloud.ErrNotFound):
				return Status{}, err
			}
		}
		out.Sources = append(out.Sources, src)
	}
	return out, nil
}
