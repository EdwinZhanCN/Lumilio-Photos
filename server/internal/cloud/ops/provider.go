// Package ops is the operations of the cloud service unit: the providers a
// credential is made with, the credentials, bindings and import runs of a
// signed-in user, and the import itself, which lists the remote files of a
// bound source, downloads each into a Repository's staging, hashes it, records
// a staging commit and materializes it (legacy: server/internal/ingest/cloud,
// ingest/sourcing). Every transaction body is a function of cloud/store or
// upload/compose; every file is changed through repofs.UploadFS under the
// proof of an admission (INV-11). This package decides the order, the lane, the
// budget and the refusal each failure is.
package ops

import (
	"errors"
	"fmt"
	"io"
	"time"

	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

// ProviderKind names a cloud storage backend (legacy: ProviderKind).
type ProviderKind string

// KindICloud is the one provider (legacy: ProviderICloud).
const KindICloud ProviderKind = "icloud"

// The statuses a provider descriptor and an authentication answer with.
const (
	ProviderEnabled = "enabled"

	AuthConnected         = "connected"
	AuthChallengeRequired = "challenge_required"
	AuthPasswordRequired  = "password_required"
)

// Option is a select option of a provider form.
type Option struct{ Value, Label string }

// Field is one provider-specific input. Label, Placeholder and HelpText are
// frontend i18n keys.
type Field struct {
	Name         string
	Label        string
	Type         string
	Required     bool
	Placeholder  string
	HelpText     string
	Options      []Option
	Autocomplete string
}

// Descriptor is the UI-safe description of a provider.
type Descriptor struct {
	ID              ProviderKind
	Title           string
	Description     string
	Status          string
	FormFields      []Field
	ChallengeFields []Field
	SecurityNote    string
}

// Challenge is a pending authentication challenge. Title and Description are
// frontend i18n keys; Params holds their interpolation values.
type Challenge struct {
	Type        string
	Title       string
	Description string
	Params      map[string]string
	Fields      []Field
}

// Identity is what the inputs of a credential say of its account.
type Identity struct {
	Hash        string
	Masked      string
	DefaultName string
	Public      map[string]string
}

// AuthInput is a full authentication.
type AuthInput struct {
	Credential  id.ID
	DisplayName string
	Inputs      map[string]string
	ArtifactDir string
	Identity    Identity
}

// AuthResult is what a provider's authentication or challenge answered. Status
// is connected or pending_challenge; Pending, when not nil, is what the next
// challenge needs and is kept in memory only.
type AuthResult struct {
	Status      cloud.CredentialState
	AuthStatus  string
	Public      map[string]string
	ArtifactDir string
	Challenge   *Challenge
	Pending     any
}

// ChallengeInput is the answer to a challenge.
type ChallengeInput struct {
	Credential cloud.Credential
	Inputs     map[string]string
	Pending    any
}

// RemoteFile is a file a provider listed (legacy: ReleaseAsset).
type RemoteFile struct {
	Key        string
	Filename   string
	Size       int64
	MIME       string
	ETag       string
	ModifiedAt time.Time
	Deleted    bool
}

// Page is a page of listed files. Cursor is the provider's marker to resume
// after the page, "" for none; HasMore says another page follows.
type Page struct {
	Files   []RemoteFile
	Cursor  string
	HasMore bool
}

// Importer is a provider's session for an import (legacy: CloudProvider with
// ForceAuth). Both calls take the deadline of the run, which ends with the
// generation; a run's own cancellation is seen by the sink Download writes to.
type Importer interface {
	// ForceAuth checks the stored session, signing in again when it can.
	ForceAuth(dl wait.Deadline) error
	// List returns the files after cursor ("" for the first page) in scope.
	List(dl wait.Deadline, cursor string, scope map[string]string) (Page, error)
	// Download streams a file to dst and returns the bytes written.
	Download(dl wait.Deadline, key string, dst io.Writer) (int64, error)
}

// Provider is one cloud backend (legacy: CredentialProvider).
type Provider interface {
	Descriptor() Descriptor
	Identity(inputs map[string]string) (Identity, error)
	DefaultArtifactDir(credential id.ID) string
	Authenticate(dl wait.Deadline, in AuthInput) (AuthResult, error)
	VerifyChallenge(dl wait.Deadline, in ChallengeInput) (AuthResult, error)
	NewImporter(dl wait.Deadline, c cloud.Credential) (Importer, error)
}

// ErrUnsupportedProvider is a provider the registry does not hold (legacy: a
// plain error, so HTTP 500).
var ErrUnsupportedProvider = errors.New("unsupported cloud provider")

// Registry holds the providers in the order they were added (legacy:
// ProviderRegistry).
type Registry struct {
	providers map[ProviderKind]Provider
	order     []ProviderKind
}

// NewRegistry makes a registry of providers; a later provider of the same id
// replaces the earlier one.
func NewRegistry(providers ...Provider) *Registry {
	r := &Registry{providers: make(map[ProviderKind]Provider, len(providers))}
	for _, p := range providers {
		kind := p.Descriptor().ID
		if _, dup := r.providers[kind]; !dup {
			r.order = append(r.order, kind)
		}
		r.providers[kind] = p
	}
	return r
}

// List is the providers in registration order.
func (r *Registry) List() []Provider {
	if r == nil {
		return nil
	}
	out := make([]Provider, 0, len(r.order))
	for _, kind := range r.order {
		out = append(out, r.providers[kind])
	}
	return out
}

// Descriptors is the descriptor of every provider, in order.
func (r *Registry) Descriptors() []Descriptor {
	list := r.List()
	out := make([]Descriptor, len(list))
	for i, p := range list {
		out[i] = p.Descriptor()
	}
	return out
}

// Get is the provider of a kind.
func (r *Registry) Get(kind ProviderKind) (Provider, error) {
	if r == nil {
		return nil, errors.New("cloud provider registry is not configured")
	}
	p := r.providers[kind]
	if p == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedProvider, kind)
	}
	return p, nil
}
