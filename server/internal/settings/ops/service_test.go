package ops_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/llm"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/settings"
	"lumilio.dev/server/internal/settings/ops"
	"lumilio.dev/server/internal/settings/store"
)

// fake holds the stored state in memory and applies patches with the domain's
// own Apply: the transaction body is settings/store's, tested there.
type fake struct {
	st      store.Stored
	updates int      // Catalog.Update calls: a transaction begun
	sealed  [][]byte // what each call was handed
}

func (f *fake) Get(*catalog.Reader, wait.Deadline) (store.Stored, error) { return f.st, nil }

func (f *fake) Update(_ wait.Deadline, _ owner.Scope, by owner.UserID, p settings.Patch, sealed []byte) (store.Updated, error) {
	f.updates++
	f.sealed = append(f.sealed, sealed)
	res, err := settings.Apply(f.st.Settings, f.st.Geocoding, p, time.Unix(100, 0).UTC(), &by)
	if err != nil {
		return store.Updated{}, err
	}
	switch res.Key {
	case settings.KeyKeep:
	case settings.KeyClear:
		f.st.Sealed = nil
	case settings.KeySet:
		f.st.Sealed = sealed
	}
	f.st.Settings, f.st.Geocoding = res.Settings, res.Geocoding
	return store.Updated{Settings: res.Settings, Geocoding: res.Geocoding}, nil
}

func ptr[T any](v T) *T { return &v }

func newSvc(t *testing.T, f *fake, v ops.Validator) *ops.Service {
	t.Helper()
	return ops.New(ops.Config{
		Catalog: f, Clock: clock.System(), SecretKeyFile: filepath.Join(t.TempDir(), "secret.key"), Validate: v,
		Runtime: settings.RuntimeInfo{Environment: "test", TLSMode: "acme", Certificate: settings.Certificate{Status: "initializing"}},
	})
}

func newFake() *fake {
	return &fake{st: store.Stored{Settings: settings.Seed(), Geocoding: place.DefaultGeocoding()}}
}

var dl = wait.WriteForeground.Start(clock.System())

func TestKeyIsSealedWithTheSecretFileAndOpenedForLaterUnits(t *testing.T) {
	f := newFake()
	s := newSvc(t, f, nil)
	if _, err := s.Update(dl, 1, settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("openai"), ModelName: ptr("m"), APIKey: ptr(" sk-secret ")}}); err != nil {
		t.Fatal(err)
	}
	if len(f.st.Sealed) == 0 || strings.Contains(string(f.st.Sealed), "sk-secret") {
		t.Fatalf("stored %q", f.st.Sealed)
	}
	cfg, err := s.LLM(nil, dl)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "sk-secret" || cfg.Provider != "openai" || cfg.ModelName != "m" {
		t.Errorf("%+v", cfg)
	}
	// A ciphertext that was altered does not open.
	f.st.Sealed = append([]byte(nil), f.st.Sealed...)
	f.st.Sealed[len(f.st.Sealed)-1] ^= 1
	if _, err := s.LLM(nil, dl); err == nil {
		t.Error("a tampered ciphertext opened")
	}
}

func TestSystemHidesTheKey(t *testing.T) {
	f := newFake()
	s := newSvc(t, f, nil)
	v, err := s.Update(dl, 1, settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("openai"), ModelName: ptr("m"), APIKey: ptr("k")}})
	if err != nil || !v.Settings.LLM.KeyConfigured {
		t.Fatalf("%+v %v", v, err)
	}
	got, err := s.System(nil, dl)
	if err != nil || got.Settings.LLM.KeyConfigured != true || got.Settings.UpdatedBy == nil || *got.Settings.UpdatedBy != 1 {
		t.Errorf("%+v %v", got, err)
	}
}

func TestRefusalsAreTheDomainsAndWriteNothing(t *testing.T) {
	f := newFake()
	s := newSvc(t, f, nil)
	before := f.st
	for name, want := range map[string]struct {
		p   settings.Patch
		err error
	}{
		"provider":  {settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("skynet")}}, settings.ErrUnsupportedProvider},
		"geocoding": {settings.Patch{Geocoding: &settings.GeocodingPatch{Provider: ptr("google")}}, settings.ErrInvalid},
	} {
		if _, err := s.Update(dl, 1, want.p); !errors.Is(err, want.err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The fake applies a patch with the domain's Apply, so a refusal is the
	// domain's and the state is the same value; what the service itself must not
	// do on a refusal is write (the stamp would move through a second call). The
	// provider is refused before the transaction (settings.CheckProvider), the
	// geocoding candidate inside it.
	if f.updates != 1 || !reflect.DeepEqual(f.st, before) {
		t.Errorf("calls %d, state changed: %+v", f.updates, f.st)
	}
}

// The key is sealed before the transaction: a seal that fails (the secret key
// file cannot be made) begins no transaction, and the transaction is handed
// sealed bytes, never the plaintext.
func TestSealHappensBeforeTheTransaction(t *testing.T) {
	f := newFake()
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := ops.New(ops.Config{Catalog: f, Clock: clock.System(), SecretKeyFile: filepath.Join(notDir, "secret.key")})
	patch := settings.Patch{ML: &settings.MLPatch{FaceEnabled: ptr(true)}, LLM: &settings.LLMPatch{Provider: ptr("openai"), APIKey: ptr("sk-1")}}
	if _, err := s.Update(dl, 1, patch); err == nil {
		t.Fatal("an unsealable key was written")
	}
	if f.updates != 0 || f.st.Settings.ML.FaceEnabled {
		t.Errorf("a transaction began after a seal failure: %d calls", f.updates)
	}
	// A patch without a key needs no seal and no secret file.
	if _, err := s.Update(dl, 1, settings.Patch{ML: &settings.MLPatch{FaceEnabled: ptr(true)}}); err != nil {
		t.Fatal(err)
	}
	if len(f.sealed) != 1 || f.sealed[0] != nil {
		t.Errorf("handed %q", f.sealed)
	}
	// With a usable file the transaction gets ciphertext only.
	s = newSvc(t, f, nil)
	if _, err := s.Update(dl, 1, patch); err != nil {
		t.Fatal(err)
	}
	if got := f.sealed[len(f.sealed)-1]; len(got) == 0 || strings.Contains(string(got), "sk-1") {
		t.Errorf("handed %q", got)
	}
}

// The old PATCH refused an unsupported provider before it sealed the key and
// sealed before the geocoding and agent checks (legacy:
// system/settings.go:232-236, :253-265, :329-332, :351-353): a patch with an
// unsupported provider and a key creates no secret key file and answers the
// provider's refusal even where the file cannot be made; a patch refused by
// the geocoding block or the agent switch has created it.
func TestSealStandsAfterTheProviderCheck(t *testing.T) {
	key := ptr("sk-1")
	t.Run("unsupported provider: no file", func(t *testing.T) {
		f := newFake()
		file := filepath.Join(t.TempDir(), "secret.key")
		s := ops.New(ops.Config{Catalog: f, Clock: clock.System(), SecretKeyFile: file})
		_, err := s.Update(dl, 1, settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("skynet"), APIKey: key}})
		if !errors.Is(err, settings.ErrUnsupportedProvider) {
			t.Fatalf("%v", err)
		}
		if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the secret key file was touched: %v", err)
		}
		if f.updates != 0 {
			t.Errorf("%d transactions", f.updates)
		}
	})
	t.Run("unsupported provider and an unsealable key: the provider's refusal", func(t *testing.T) {
		notDir := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(notDir, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		s := ops.New(ops.Config{Catalog: newFake(), Clock: clock.System(), SecretKeyFile: filepath.Join(notDir, "secret.key")})
		_, err := s.Update(dl, 1, settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("skynet"), APIKey: key}})
		if !errors.Is(err, settings.ErrUnsupportedProvider) {
			t.Errorf("%v", err)
		}
	})
	for name, p := range map[string]settings.Patch{
		"geocoding": {LLM: &settings.LLMPatch{Provider: ptr("openai"), APIKey: key}, Geocoding: &settings.GeocodingPatch{Provider: ptr("google")}},
		"agent":     {LLM: &settings.LLMPatch{Provider: ptr("openai"), APIKey: key, AgentEnabled: ptr(true)}},
	} {
		t.Run(name+": the file is made", func(t *testing.T) {
			f := newFake()
			file := filepath.Join(t.TempDir(), "secret.key")
			s := ops.New(ops.Config{Catalog: f, Clock: clock.System(), SecretKeyFile: file})
			if _, err := s.Update(dl, 1, p); err == nil || errors.Is(err, settings.ErrUnsupportedProvider) {
				t.Fatalf("%v", err)
			}
			if _, err := os.Stat(file); err != nil {
				t.Errorf("the seal did not run before the refusal: %v", err)
			}
		})
	}
}

var deadlineSeen = func(context.Context) {}

func TestValidateDraft(t *testing.T) {
	f := newFake()
	var got []llm.Config
	boom := errors.New("provider says no")
	var fail error
	s := newSvc(t, f, func(ctx context.Context, cfg llm.Config) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("the provider call has no deadline")
		}
		deadlineSeen(ctx)
		got = append(got, cfg)
		return fail
	})
	// The provider call's context ends no later than the validation budget
	// from the request's deadline (amendment 457: ProviderValidation, 15 s).
	var at time.Time
	vdl := wait.ProviderValidation.Start(clock.System())
	reqCtx, reqCancel := vdl.Context()
	defer reqCancel()
	reqAt, _ := reqCtx.Deadline()
	deadlineSeen = func(ctx context.Context) { at, _ = ctx.Deadline() }
	// The draft is normalised and nothing is saved.
	if err := s.ValidateDraft(vdl, ops.Draft{Provider: " OLLAMA ", ModelName: " m ", BaseURL: " http://h ", APIKey: " k "}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != (llm.Config{Provider: "ollama", ModelName: "m", BaseURL: "http://h", APIKey: "k"}) {
		t.Errorf("%+v", got)
	}
	if now := clock.System().Now(); at.After(now.Add(15*time.Second)) || at.Before(now) {
		t.Errorf("provider call deadline %v, request deadline is 15s from now", at)
	}
	if !at.Equal(reqAt) && at.After(reqAt) {
		t.Errorf("provider call outlives the request: %v > %v", at, reqAt)
	}
	if f.st.Settings.UpdatedBy != nil || f.st.Sealed != nil {
		t.Error("a draft was saved")
	}
	// A provider failure is wrapped, not replaced.
	fail = boom
	if err := s.ValidateDraft(dl, ops.Draft{Provider: "ollama", ModelName: "m"}); !errors.Is(err, boom) {
		t.Errorf("%v", err)
	}
	fail = nil
	// The stored key: refused when none, or for another provider; used for the same one.
	n := len(got)
	if err := s.ValidateDraft(dl, ops.Draft{Provider: "openai", ModelName: "m", UseStoredAPIKey: true}); !errors.Is(err, settings.ErrDraftKey) {
		t.Errorf("no key stored: %v", err)
	}
	if _, err := s.Update(dl, 1, settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("openai"), ModelName: ptr("m"), APIKey: ptr("sk-stored")}}); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateDraft(dl, ops.Draft{Provider: "deepseek", ModelName: "m", UseStoredAPIKey: true}); !errors.Is(err, settings.ErrDraftKey) {
		t.Errorf("other provider: %v", err)
	}
	if len(got) != n {
		t.Error("the provider was called for a refused draft")
	}
	if err := s.ValidateDraft(dl, ops.Draft{Provider: "OpenAI", ModelName: "m", UseStoredAPIKey: true, APIKey: "ignored"}); err != nil {
		t.Fatal(err)
	}
	if last := got[len(got)-1]; last.APIKey != "sk-stored" {
		t.Errorf("stored key not used: %+v", last)
	}
}

func TestRuntimeInfoTakesTheCertificateOnceReported(t *testing.T) {
	exp := time.Unix(5000, 0).UTC()
	ready := false
	s := ops.New(ops.Config{
		Catalog: newFake(), Clock: clock.System(), SecretKeyFile: filepath.Join(t.TempDir(), "k"),
		Runtime: settings.RuntimeInfo{Environment: "e", Certificate: settings.Certificate{Status: "initializing"}},
		Certificate: func() (settings.Certificate, bool) {
			return settings.Certificate{Hostname: "h", Status: "active", ExpiresAt: &exp}, ready
		},
	})
	if got := s.RuntimeInfo(); got.Certificate.Status != "initializing" || got.Certificate.Hostname != "" {
		t.Errorf("before: %+v", got)
	}
	ready = true
	got := s.RuntimeInfo()
	if got.Certificate.Status != "active" || got.Certificate.Hostname != "h" || got.Environment != "e" {
		t.Errorf("after: %+v", got)
	}
}
