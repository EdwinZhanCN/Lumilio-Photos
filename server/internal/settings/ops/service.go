// Package ops is the operations of the settings unit: the system settings
// read, the PATCH, the LLM draft validation, the runtime info, and the reads
// that later units take (the stored LLM configuration with its key opened, the
// ML and backup values). Every transaction body is a function of
// settings/store; the API key is sealed and opened here with the generation's
// secret key file (legacy: system/settings.go encrypt/decrypt).
package ops

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/llm"
	llmops "lumilio.dev/server/internal/llm/ops"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/settings"
	"lumilio.dev/server/internal/settings/store"
	"lumilio.dev/server/internal/statefs"
)

// keyScope is the scope of the box that seals the API key.
const keyScope = "settings.llm-api-key"

// Catalog is what the operations ask of the catalog: the read and the one
// write of settings/store, each on its lane and under its budget in the
// production form. A test gives the operations a fake, so what is tested is
// their own decisions and the transaction bodies are tested in settings/store.
// A read takes the request's reader, or the generation's own when it is nil.
type Catalog interface {
	Get(r *catalog.Reader, dl wait.Deadline) (store.Stored, error)
	Update(dl wait.Deadline, sc owner.Scope, by owner.UserID, p settings.Patch, sealed []byte) (store.Updated, error)
	TailscaleEnabled(dl wait.Deadline) (bool, error)
}

// NewCatalog is the Catalog over the generation's catalog: the read on the
// reader, the PATCH on the foreground writer.
func NewCatalog(reader *catalog.Reader, foreground *catalog.Writer) Catalog {
	return liveCatalog{reader: reader, fg: foreground}
}

type liveCatalog struct {
	reader *catalog.Reader
	fg     *catalog.Writer
}

var table = store.Settings{}

func (c liveCatalog) Get(r *catalog.Reader, dl wait.Deadline) (store.Stored, error) {
	if r == nil {
		r = c.reader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), table.Get())
}

func (c liveCatalog) Update(dl wait.Deadline, sc owner.Scope, by owner.UserID, p settings.Patch, sealed []byte) (store.Updated, error) {
	return catalog.Transact(c.fg, dl, table.Update(sc, by, p, sealed))
}

func (c liveCatalog) TailscaleEnabled(dl wait.Deadline) (bool, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), table.TailscaleEnabled())
}

// Validator is the provider check of a draft: one reply from the model.
type Validator func(ctx context.Context, cfg llm.Config) error

// Config is what New needs.
type Config struct {
	Catalog Catalog
	Clock   clock.Clock
	// SecretKeyFile is `auth.secret_key_file`.
	SecretKeyFile string
	// Runtime is the runtime-immutable configuration reported by the runtime info.
	Runtime settings.RuntimeInfo
	// Validate is the provider check; nil is llm/ops.ValidateChatModel.
	Validate Validator
	Log      *slog.Logger
}

// Service is the settings unit's operations.
type Service struct {
	cfg Config
	log *slog.Logger

	box *cell.Cell[*statefs.Box]
	// changed is notified after every PATCH that was written.
	changed wait.Signal
}

// New returns the service.
func New(cfg Config) *Service {
	if cfg.Validate == nil {
		cfg.Validate = llmops.ValidateChatModel
	}
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{cfg: cfg, log: log, box: cell.New[*statefs.Box](nil)}
}

// View is the system settings as the API serves them.
type View struct {
	Settings  settings.Settings
	Geocoding place.Geocoding
}

// System is GET /settings/system.
func (s *Service) System(r *catalog.Reader, dl wait.Deadline) (View, error) {
	st, err := s.cfg.Catalog.Get(r, dl)
	if err != nil {
		return View{}, err
	}
	return View{Settings: st.Settings, Geocoding: st.Geocoding}, nil
}

// Update is PATCH /settings/system. A refusal is settings.ErrInvalid,
// settings.ErrUnsupportedProvider or settings.ErrAgentIncomplete (each a
// 400), or the storage's own error. The scope of the geocoding change is the
// administrator's.
//
// A new API key is sealed here, before the transaction begins: the secret key
// file is read or created and the box's lock taken outside the catalog's write
// (DESIGN D5, 6.2). The transaction receives the sealed bytes only. The seal
// stands where the old PATCH sealed: after the provider check, so an
// unsupported provider creates no secret key file and answers its own row even
// when the file cannot be made, and before the geocoding and agent checks,
// whose refusals leave the file the seal made (legacy:
// system/settings.go:232-236, :253-265, :329-332, :351-353).
func (s *Service) Update(dl wait.Deadline, by owner.UserID, p settings.Patch) (View, error) {
	if err := settings.CheckProvider(p); err != nil {
		return View{}, err
	}
	var sealed []byte
	if p.LLM != nil && p.LLM.APIKey != nil {
		if key := strings.TrimSpace(*p.LLM.APIKey); key != "" {
			var err error
			if sealed, err = s.seal(key); err != nil {
				return View{}, fmt.Errorf("seal the api key: %w", err)
			}
		}
	}
	up, err := s.cfg.Catalog.Update(dl, owner.Everyone(), by, p, sealed)
	if err != nil {
		return View{}, err
	}
	s.changed.Notify()
	return View{Settings: up.Settings, Geocoding: up.Geocoding}, nil
}

// boxOf is the box of the secret key file, made on first use (the file is
// created when absent, as the old lazy load did).
func (s *Service) boxOf() (*statefs.Box, error) {
	if b := cell.Do(s.box, func(b **statefs.Box) *statefs.Box { return *b }); b != nil {
		return b, nil
	}
	// The file is touched outside the cell; two first uses make equal boxes.
	b, err := statefs.NewBoxFromFile(s.cfg.SecretKeyFile, keyScope)
	if err != nil {
		return nil, err
	}
	return cell.Do(s.box, func(held **statefs.Box) *statefs.Box {
		if *held == nil {
			*held = b
		}
		return *held
	}), nil
}

func (s *Service) seal(plaintext string) ([]byte, error) {
	b, err := s.boxOf()
	if err != nil {
		return nil, err
	}
	return b.Encrypt(plaintext)
}

func (s *Service) open(sealed []byte) (string, error) {
	b, err := s.boxOf()
	if err != nil {
		return "", err
	}
	return b.Decrypt(sealed)
}

// LLM is the stored LLM configuration with the key opened: what a chat model
// is built from (legacy: GetLLMConfig). The API never serves it.
func (s *Service) LLM(r *catalog.Reader, dl wait.Deadline) (llm.Config, error) {
	st, err := s.cfg.Catalog.Get(r, dl)
	if err != nil {
		return llm.Config{}, err
	}
	l := st.Settings.LLM
	c := llm.Config{AgentEnabled: l.AgentEnabled, Provider: l.Provider, ModelName: l.ModelName, BaseURL: l.BaseURL}
	if len(st.Sealed) > 0 {
		if c.APIKey, err = s.open(st.Sealed); err != nil {
			return llm.Config{}, err
		}
	}
	return c, nil
}

// ML is the stored ML configuration (legacy: GetMLConfig, which is also
// GetEffectiveMLConfig).
func (s *Service) ML(r *catalog.Reader, dl wait.Deadline) (settings.ML, error) {
	st, err := s.cfg.Catalog.Get(r, dl)
	return st.Settings.ML, err
}

// Backup is the stored backup schedule (legacy: GetBackupConfig).
func (s *Service) Backup(r *catalog.Reader, dl wait.Deadline) (settings.Backup, error) {
	st, err := s.cfg.Catalog.Get(r, dl)
	return st.Settings.Backup, err
}

// TailscaleEnabled is the stored Tailscale switch.
func (s *Service) TailscaleEnabled(dl wait.Deadline) (bool, error) {
	return s.cfg.Catalog.TailscaleEnabled(dl)
}

// Changed is notified after every PATCH that was written.
func (s *Service) Changed() *wait.Signal { return &s.changed }

// Draft is the body of POST /settings/system/validate-llm.
type Draft struct {
	Provider        string
	ModelName       string
	BaseURL         string
	APIKey          string
	UseStoredAPIKey bool
}

// ValidateDraft checks the draft's configuration and asks the provider for one
// reply, saving nothing. A draft that asks for the stored key gets it only for
// the provider it belongs to. Every failure is a plain error: the old handler
// answered all of them 400 with no detail, and the provider's text is
// sanitised by llm/ops.
func (s *Service) ValidateDraft(dl wait.Deadline, d Draft) error {
	cfg := llm.Config{
		Provider:  llm.Normalize(d.Provider),
		ModelName: strings.TrimSpace(d.ModelName),
		BaseURL:   strings.TrimSpace(d.BaseURL),
		APIKey:    strings.TrimSpace(d.APIKey),
	}
	if d.UseStoredAPIKey {
		stored, err := s.LLM(nil, dl.Within(wait.ReadSnapshot))
		if err != nil {
			return err
		}
		if !settings.DraftKeyBelongs(stored.Provider, cfg.Provider, strings.TrimSpace(stored.APIKey) != "") {
			return settings.ErrDraftKey
		}
		cfg.APIKey = stored.APIKey
	}
	ctx, cancel := dl.Context()
	defer cancel()
	if err := s.cfg.Validate(ctx, cfg); err != nil {
		return fmt.Errorf("validate llm draft: %w", err)
	}
	return nil
}

// RuntimeInfo is GET /settings/runtime-info: the configuration snapshot.
func (s *Service) RuntimeInfo() settings.RuntimeInfo { return s.cfg.Runtime }
