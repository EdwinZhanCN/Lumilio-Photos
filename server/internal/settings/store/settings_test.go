package store_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/llm"
	"lumilio.dev/server/internal/place"
	placestore "lumilio.dev/server/internal/place/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/settings"
	"lumilio.dev/server/internal/settings/store"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var st = store.Settings{}

func ptr[T any](v T) *T { return &v }

// sealed is what the caller of Update hands in for the patch's key: the
// transaction receives bytes, never a function (DESIGN D5).
func sealed(p settings.Patch) []byte {
	if p.LLM == nil || p.LLM.APIKey == nil || strings.TrimSpace(*p.LLM.APIKey) == "" {
		return nil
	}
	return append([]byte("sealed:"), strings.TrimSpace(*p.LLM.APIKey)...)
}

type world struct {
	t     *testing.T
	d     *catalogtest.DB
	admin owner.UserID
	now   time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, placestore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	d.SetNow(w.now)
	r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "admin", PasswordHash: "h", UserHandle: []byte("handle")}))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	w.admin = r.User.ID
	return w
}

// same compares two settings by value: UpdatedBy is a pointer.
func same(a, b settings.Settings) bool {
	if (a.UpdatedBy == nil) != (b.UpdatedBy == nil) || (a.UpdatedBy != nil && *a.UpdatedBy != *b.UpdatedBy) {
		return false
	}
	a.UpdatedBy, b.UpdatedBy = nil, nil
	return a == b
}

func (w *world) update(p settings.Patch) (store.Updated, error) {
	w.t.Helper()
	return catalogtest.Write(w.t, w.d, st.Update(owner.Everyone(), w.admin, p, sealed(p)))
}

func (w *world) get() store.Stored {
	w.t.Helper()
	v, err := catalogtest.Read(w.t, w.d, st.Get())
	if err != nil {
		w.t.Fatalf("get: %v", err)
	}
	return v
}

func TestAbsentRowReadsAsTheSeed(t *testing.T) {
	w := newWorld(t)
	got := w.get()
	if !same(got.Settings, settings.Seed()) || got.Geocoding != place.DefaultGeocoding() || got.Sealed != nil {
		t.Errorf("%+v", got)
	}
}

func TestUpdateRoundTripAndStamp(t *testing.T) {
	w := newWorld(t)
	up, err := w.update(settings.Patch{
		ML:           &settings.MLPatch{OCREnabled: ptr(true), VideoMaxFrames: ptr(int32(12))},
		Backup:       &settings.BackupPatch{Enabled: ptr(false), IntervalHours: ptr(int32(48)), KeepLast: ptr(int32(3))},
		LLM:          &settings.LLMPatch{Provider: ptr("Ollama"), ModelName: ptr(" llama "), BaseURL: ptr(" http://127.0.0.1:9 ")},
		Registration: &settings.RegistrationPatch{Open: ptr(true)},
		Tailscale:    &settings.TailscalePatch{Enabled: ptr(true)},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := w.get()
	if !same(got.Settings, up.Settings) {
		t.Errorf("read back\n%+v\nwant\n%+v", got.Settings, up.Settings)
	}
	s := got.Settings
	if !s.ML.OCREnabled || s.ML.VideoMaxFrames != 12 || s.Backup != (settings.Backup{IntervalHours: 48, KeepLast: 3}) || !s.Registration.Open || !s.Tailscale.Enabled ||
		s.LLM.Provider != "ollama" || s.LLM.ModelName != "llama" || s.LLM.BaseURL != "http://127.0.0.1:9" {
		t.Errorf("%+v", s)
	}
	if !s.UpdatedAt.Equal(w.now) || s.UpdatedBy == nil || *s.UpdatedBy != w.admin {
		t.Errorf("stamp: %v %v", s.UpdatedAt, s.UpdatedBy)
	}
	if on, err := catalogtest.Read(t, w.d, st.TailscaleEnabled()); err != nil || !on {
		t.Errorf("the switch alone: %t %v", on, err)
	}
	// An empty patch is still a write: the stamp moves, nothing else.
	w.d.SetNow(w.now.Add(time.Hour))
	if _, err := w.update(settings.Patch{}); err != nil {
		t.Fatal(err)
	}
	s2 := w.get().Settings
	if !s2.UpdatedAt.Equal(w.now.Add(time.Hour)) {
		t.Errorf("stamp did not move: %v", s2.UpdatedAt)
	}
	s2.UpdatedAt = s.UpdatedAt
	if !same(s2, s) {
		t.Errorf("an empty patch changed %+v to %+v", s, s2)
	}
}

func TestKeyIsSealedAndLifecycle(t *testing.T) {
	w := newWorld(t)
	if _, err := w.update(settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("openai"), ModelName: ptr("m"), APIKey: ptr("  sk-1  ")}}); err != nil {
		t.Fatal(err)
	}
	g := w.get()
	if !g.Settings.LLM.KeyConfigured || !bytes.Equal(g.Sealed, []byte("sealed:sk-1")) {
		t.Fatalf("%+v %q", g.Settings.LLM, g.Sealed)
	}
	// The same provider keeps the sealed key untouched.
	if _, err := w.update(settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("openai"), ModelName: ptr("m2")}}); err != nil {
		t.Fatal(err)
	}
	if g = w.get(); !bytes.Equal(g.Sealed, []byte("sealed:sk-1")) || g.Settings.LLM.ModelName != "m2" {
		t.Errorf("same provider: %+v %q", g.Settings.LLM, g.Sealed)
	}
	// Another provider drops it; a refused enable leaves the row as it was.
	if _, err := w.update(settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("deepseek"), ModelName: ptr("c")}}); err != nil {
		t.Fatal(err)
	}
	if g = w.get(); g.Sealed != nil || g.Settings.LLM.KeyConfigured {
		t.Errorf("provider change: %+v %q", g.Settings.LLM, g.Sealed)
	}
	before := w.get()
	if _, err := w.update(settings.Patch{LLM: &settings.LLMPatch{AgentEnabled: ptr(true)}}); !errors.Is(err, settings.ErrAgentIncomplete) {
		t.Fatalf("enable: %v", err)
	}
	if after := w.get(); !same(after.Settings, before.Settings) {
		t.Errorf("a refusal wrote: %+v", after.Settings)
	}
	// A patch that sets a key reaches the transaction sealed or not at all, and
	// the refusal rolls the other blocks back.
	_, err := catalogtest.Write(t, w.d, st.Update(owner.Everyone(), w.admin, settings.Patch{ML: &settings.MLPatch{FaceEnabled: ptr(true)}, LLM: &settings.LLMPatch{APIKey: ptr("k")}}, nil))
	if !errors.Is(err, store.ErrKeyNotSealed) || w.get().Settings.ML.FaceEnabled {
		t.Errorf("unsealed key: %v", err)
	}
}

// Every provider of llm.Providers is stored with its model, base URL and key,
// and read back as written (INV-65).
func TestEveryProviderIsStored(t *testing.T) {
	for _, d := range llm.Providers() {
		w := newWorld(t)
		_, err := w.update(settings.Patch{
			LLM:       &settings.LLMPatch{Provider: ptr(d.ID), ModelName: ptr("m"), BaseURL: ptr("http://h"), APIKey: ptr("k")},
			ML:        &settings.MLPatch{FaceEnabled: ptr(true)},
			Geocoding: &settings.GeocodingPatch{Provider: ptr("nominatim"), Language: ptr("de")},
		})
		if err != nil {
			t.Errorf("%s: %v", d.ID, err)
			continue
		}
		g := w.get()
		if g.Settings.LLM.Provider != d.ID || g.Settings.LLM.ModelName != "m" || !g.Settings.LLM.KeyConfigured || g.Sealed == nil || !g.Settings.ML.FaceEnabled {
			t.Errorf("%s: stored %+v", d.ID, g.Settings.LLM)
		}
	}
}

// The schema's CHECK is the set of llm.Providers and none: a raw write of
// each passes the column, and one outside it does not.
func TestColumnCheckIsTheProviders(t *testing.T) {
	ids := map[string]bool{"": true, "skynet": false}
	for _, d := range llm.Providers() {
		ids[d.ID] = true
	}
	for id, stored := range ids {
		d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, placestore.Schema, store.Schema)
		_, err := catalogtest.Write(t, d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
			_, err := tx.Exec(`INSERT INTO settings (id, llm_provider, updated_at) VALUES (1, ?1, 0)`, id)
			return struct{}{}, err
		}))
		if (err == nil) != stored {
			t.Errorf("%q: column accepts=%v, want %v (%v)", id, err == nil, stored, err)
		}
	}
}

func TestGeocodingPatchIsOneTransactionWithTheRow(t *testing.T) {
	w := newWorld(t)
	up, err := w.update(settings.Patch{
		ML:        &settings.MLPatch{FaceEnabled: ptr(true)},
		Geocoding: &settings.GeocodingPatch{Provider: ptr("nominatim"), Language: ptr("DE"), UserAgent: ptr(" judge/1 ")},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := place.Geocoding{Provider: "nominatim", NominatimEndpoint: place.DefaultGeocoding().NominatimEndpoint, Language: "de", UserAgent: "judge/1"}
	if up.Geocoding != want || w.get().Geocoding != want {
		t.Errorf("%+v / %+v", up.Geocoding, w.get().Geocoding)
	}
	rev, err := catalogtest.Read(t, w.d, (placestore.Geocoding{}).Get())
	if err != nil || rev.Revision != 2 {
		t.Errorf("revision %+v %v", rev, err)
	}
	// A bad candidate with a good ml block writes neither.
	_, err = w.update(settings.Patch{ML: &settings.MLPatch{OCREnabled: ptr(true)}, Geocoding: &settings.GeocodingPatch{Provider: ptr("google")}})
	if !errors.Is(err, settings.ErrInvalid) || !errors.Is(err, place.ErrInvalid) {
		t.Fatalf("bad candidate: %v", err)
	}
	if w.get().Settings.ML.OCREnabled {
		t.Error("the ml block of a refused patch was written")
	}
	// The same aggregate does not move the revision.
	if _, err := w.update(settings.Patch{Geocoding: &settings.GeocodingPatch{Language: ptr("de")}}); err != nil {
		t.Fatal(err)
	}
	if rev, _ = catalogtest.Read(t, w.d, (placestore.Geocoding{}).Get()); rev.Revision != 2 {
		t.Errorf("revision moved: %d", rev.Revision)
	}
}

func TestUpdatedByFollowsUsers(t *testing.T) {
	w := newWorld(t)
	_, err := catalogtest.Write(t, w.d, st.Update(owner.Everyone(), owner.UserID(999), settings.Patch{}, nil))
	if err == nil {
		t.Fatal("an unknown user stamped the settings")
	}
	var n int64
	if _, err := catalogtest.Read(t, w.d, db.Read[int64](func(q db.Query) (int64, error) {
		return n, q.Row(`SELECT count(*) FROM settings`).Scan(&n)
	})); err != nil || n != 0 {
		t.Errorf("rows %d %v", n, err)
	}
}
