package settings_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"testing/quick"
	"time"

	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/settings"
)

var now = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

func apply(t *testing.T, cur settings.Settings, p settings.Patch) settings.Result {
	t.Helper()
	r, err := settings.Apply(cur, place.DefaultGeocoding(), p, now, nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return r
}

func TestSeedIsTheBaselinesRow(t *testing.T) {
	s := settings.Seed()
	if s.ML.SemanticEnabled || s.ML.BioCLIPEnabled || s.ML.OCREnabled || s.ML.FaceEnabled || s.ML.VideoSemanticEnabled {
		t.Errorf("seed enables a task: %+v", s.ML)
	}
	if s.ML.VideoMaxFrames != 8 || s.ML.VideoLongThresholdSeconds != 300 || s.ML.VideoSceneThreshold != 0.4 {
		t.Errorf("sampling: %+v", s.ML)
	}
	if s.Backup != (settings.Backup{Enabled: true, IntervalHours: 24, KeepLast: 14}) {
		t.Errorf("backup: %+v", s.Backup)
	}
	if !s.UpdatedAt.Equal(time.Unix(0, 0)) || s.UpdatedBy != nil {
		t.Errorf("stamp: %v %v", s.UpdatedAt, s.UpdatedBy)
	}
}

func TestCheckStoredProvider(t *testing.T) {
	if got := settings.StoredProviders; len(got) != 4 || got[0] != "ark" || got[1] != "openai" || got[2] != "deepseek" || got[3] != "ollama" {
		t.Fatalf("%v", got)
	}
	for _, p := range []string{"", "ark", "openai", "deepseek", "ollama"} {
		if err := settings.CheckStoredProvider(p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
	for _, p := range []string{"claude", "gemini", "qwen", "openrouter", "skynet"} {
		err := settings.CheckStoredProvider(p)
		if !errors.Is(err, settings.ErrProviderNotStored) || !strings.Contains(err.Error(), p) {
			t.Errorf("%q: %v", p, err)
		}
	}
}

func TestEffectiveKnobs(t *testing.T) {
	for _, c := range []struct {
		scene float64
		want  float64
	}{{0, 0.4}, {-1, 0.4}, {1, 0.4}, {1.5, 0.4}, {0.5, 0.5}, {0.01, 0.01}} {
		if got := (settings.ML{VideoSceneThreshold: c.scene}).EffectiveVideoSceneThreshold(); got != c.want {
			t.Errorf("scene %v: %v", c.scene, got)
		}
	}
	if (settings.ML{}).EffectiveVideoMaxFrames() != 8 || (settings.ML{VideoMaxFrames: -2}).EffectiveVideoMaxFrames() != 8 || (settings.ML{VideoMaxFrames: 5}).EffectiveVideoMaxFrames() != 5 {
		t.Error("max frames")
	}
	if (settings.ML{}).EffectiveVideoLongThresholdSeconds() != 300 || (settings.ML{VideoLongThresholdSeconds: 60}).EffectiveVideoLongThresholdSeconds() != 60 {
		t.Error("long threshold")
	}
	if (settings.ML{}).HasManualTasksEnabled() || !(settings.ML{OCREnabled: true}).HasManualTasksEnabled() {
		t.Error("manual tasks")
	}
}

func TestClamps(t *testing.T) {
	r := apply(t, settings.Seed(), settings.Patch{
		ML:     &settings.MLPatch{VideoMaxFrames: ptr(int32(99)), VideoLongThresholdSeconds: ptr(int32(1)), VideoSceneThreshold: ptr(0.99)},
		Backup: &settings.BackupPatch{IntervalHours: ptr(int32(10000)), KeepLast: ptr(int32(-4))},
	})
	if r.Settings.ML.VideoMaxFrames != 32 || r.Settings.ML.VideoLongThresholdSeconds != 30 || r.Settings.ML.VideoSceneThreshold != 0.95 {
		t.Errorf("ml %+v", r.Settings.ML)
	}
	if r.Settings.Backup.IntervalHours != 720 || r.Settings.Backup.KeepLast != 1 {
		t.Errorf("backup %+v", r.Settings.Backup)
	}
	r = apply(t, settings.Seed(), settings.Patch{ML: &settings.MLPatch{VideoMaxFrames: ptr(int32(-3)), VideoLongThresholdSeconds: ptr(int32(99999)), VideoSceneThreshold: ptr(0.0)}})
	if r.Settings.ML.VideoMaxFrames != 1 || r.Settings.ML.VideoLongThresholdSeconds != 3600 || r.Settings.ML.VideoSceneThreshold != 0.05 {
		t.Errorf("ml %+v", r.Settings.ML)
	}
}

// A patch is partial: what it does not name is what it was, and the stamp is
// always the patch's (an empty patch is still a write).
func TestPartialPatchKeepsTheRest(t *testing.T) {
	cur := settings.Seed()
	cur.ML.OCREnabled = true
	cur.Backup.KeepLast = 3
	by := owner.UserID(7)
	r, err := settings.Apply(cur, place.DefaultGeocoding(), settings.Patch{}, now, &by)
	if err != nil {
		t.Fatal(err)
	}
	if r.Settings.ML != cur.ML || r.Settings.Backup != cur.Backup || r.Settings.LLM != cur.LLM || !r.Settings.UpdatedAt.Equal(now) || *r.Settings.UpdatedBy != 7 {
		t.Errorf("%+v", r.Settings)
	}
	if r.Key != settings.KeyKeep || r.GeocodingChanged || r.Geocoding != place.DefaultGeocoding() {
		t.Errorf("%+v", r)
	}
}

func openai() settings.Settings {
	s := settings.Seed()
	s.LLM = settings.LLM{Provider: "openai", ModelName: "m", KeyConfigured: true, AgentEnabled: true}
	return s
}

func TestProviderUnknownIsRefusedAndNoneClears(t *testing.T) {
	_, err := settings.Apply(openai(), place.DefaultGeocoding(), settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("skynet")}}, now, nil)
	if !errors.Is(err, settings.ErrUnsupportedProvider) || errors.Is(err, settings.ErrInvalid) {
		t.Errorf("unknown provider: %v", err)
	}
	_, err = settings.Apply(openai(), place.DefaultGeocoding(), settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("")}}, now, nil)
	if !errors.Is(err, settings.ErrUnsupportedProvider) {
		t.Errorf("empty provider: %v", err)
	}
	r := apply(t, openai(), settings.Patch{LLM: &settings.LLMPatch{Provider: ptr(" NONE "), APIKey: ptr("sk-new")}})
	if r.Settings.LLM != (settings.LLM{}) || r.Key != settings.KeyClear || r.NewKey != "" {
		t.Errorf("none: %+v", r)
	}
	// Model and base URL named in a patch with no provider are dropped too.
	r = apply(t, settings.Seed(), settings.Patch{LLM: &settings.LLMPatch{ModelName: ptr("x"), BaseURL: ptr("http://y"), AgentEnabled: ptr(true)}})
	if r.Settings.LLM != (settings.LLM{}) {
		t.Errorf("no provider: %+v", r.Settings.LLM)
	}
}

// CheckProvider is Apply's provider refusal alone, for every provider text.
func TestCheckProviderIsApplysRefusal(t *testing.T) {
	if err := settings.CheckProvider(settings.Patch{}); err != nil {
		t.Errorf("no block: %v", err)
	}
	if err := settings.CheckProvider(settings.Patch{LLM: &settings.LLMPatch{ModelName: ptr("m")}}); err != nil {
		t.Errorf("no provider: %v", err)
	}
	for _, given := range []string{"", " ", "none", " NONE ", "skynet", "openai", " OpenAI ", "claude", "ark", "gemini", "qwen", "openrouter", "ollama", "deepseek", "open ai"} {
		p := settings.Patch{LLM: &settings.LLMPatch{Provider: ptr(given)}}
		_, applied := settings.Apply(openai(), place.DefaultGeocoding(), p, now, nil)
		checked := settings.CheckProvider(p)
		if errors.Is(applied, settings.ErrUnsupportedProvider) != errors.Is(checked, settings.ErrUnsupportedProvider) {
			t.Errorf("%q: apply %v, check %v", given, applied, checked)
		}
		if checked != nil && !errors.Is(checked, settings.ErrUnsupportedProvider) {
			t.Errorf("%q: %v", given, checked)
		}
	}
}

func TestCredentialIsBoundToItsProvider(t *testing.T) {
	// Same provider (after normalising): the key stays.
	r := apply(t, openai(), settings.Patch{LLM: &settings.LLMPatch{Provider: ptr(" OpenAI "), ModelName: ptr("  m2 ")}})
	if r.Key != settings.KeyKeep || !r.Settings.LLM.KeyConfigured || r.Settings.LLM.ModelName != "m2" {
		t.Errorf("same provider: %+v", r)
	}
	// Another provider and no key in the patch: the key goes, and the agent cannot stay enabled.
	cur := openai()
	cur.LLM.AgentEnabled = false
	r = apply(t, cur, settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("claude"), ModelName: ptr("c")}})
	if r.Key != settings.KeyClear || r.Settings.LLM.KeyConfigured {
		t.Errorf("provider change: %+v", r)
	}
	// Another provider with a key in the same patch: the key is the new one, trimmed.
	r = apply(t, cur, settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("gemini"), APIKey: ptr("  k  ")}})
	if r.Key != settings.KeySet || r.NewKey != "k" || !r.Settings.LLM.KeyConfigured {
		t.Errorf("provider and key: %+v", r)
	}
	// A blank key clears.
	r = apply(t, cur, settings.Patch{LLM: &settings.LLMPatch{APIKey: ptr("   ")}})
	if r.Key != settings.KeyClear || r.Settings.LLM.KeyConfigured {
		t.Errorf("blank key: %+v", r)
	}
	// A provider the patch does not change but whose stored form was empty and now is not: it is a change.
	r = apply(t, settings.Seed(), settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("ollama")}})
	if r.Key != settings.KeyClear {
		t.Errorf("first provider: %+v", r)
	}
}

func TestAgentNeedsACompleteConfiguration(t *testing.T) {
	type c struct {
		name  string
		cur   settings.LLM
		patch settings.LLMPatch
		ok    bool
	}
	for _, x := range []c{
		{"openai without key", settings.LLM{Provider: "openai", ModelName: "m"}, settings.LLMPatch{AgentEnabled: ptr(true)}, false},
		{"openai with key", settings.LLM{Provider: "openai", ModelName: "m", KeyConfigured: true}, settings.LLMPatch{AgentEnabled: ptr(true)}, true},
		{"openai key in the patch", settings.LLM{Provider: "openai", ModelName: "m"}, settings.LLMPatch{AgentEnabled: ptr(true), APIKey: ptr("k")}, true},
		{"no model", settings.LLM{Provider: "openai", KeyConfigured: true}, settings.LLMPatch{AgentEnabled: ptr(true)}, false},
		{"ollama needs a base url", settings.LLM{Provider: "ollama", ModelName: "m"}, settings.LLMPatch{AgentEnabled: ptr(true)}, false},
		{"ollama with a base url", settings.LLM{Provider: "ollama", ModelName: "m"}, settings.LLMPatch{AgentEnabled: ptr(true), BaseURL: ptr(" http://h ")}, true},
		{"qwen needs both", settings.LLM{Provider: "qwen", ModelName: "m", BaseURL: "http://h"}, settings.LLMPatch{AgentEnabled: ptr(true)}, false},
		{"clearing the key of an enabled agent", settings.LLM{Provider: "openai", ModelName: "m", KeyConfigured: true, AgentEnabled: true}, settings.LLMPatch{APIKey: ptr("")}, false},
		{"disabling needs nothing", settings.LLM{Provider: "openai", AgentEnabled: true}, settings.LLMPatch{AgentEnabled: ptr(false)}, true},
	} {
		cur := settings.Seed()
		cur.LLM = x.cur
		p := x.patch
		_, err := settings.Apply(cur, place.DefaultGeocoding(), settings.Patch{LLM: &p}, now, nil)
		if x.ok != (err == nil) || (err != nil && !errors.Is(err, settings.ErrAgentIncomplete)) {
			t.Errorf("%s: %v", x.name, err)
		}
	}
	// The check is only run on a patch that names the agent block's fields; a
	// patch of another block never touches it.
	r := apply(t, openai(), settings.Patch{ML: &settings.MLPatch{FaceEnabled: ptr(true)}})
	if !r.Settings.LLM.AgentEnabled {
		t.Error("an ml patch dropped the agent")
	}
}

func TestGeocodingCandidate(t *testing.T) {
	r := apply(t, settings.Seed(), settings.Patch{Geocoding: &settings.GeocodingPatch{Provider: ptr(" Nominatim "), Language: ptr("DE")}})
	if !r.GeocodingChanged || r.Geocoding.Provider != "nominatim" || r.Geocoding.Language != "de" || r.Geocoding.NominatimEndpoint != place.DefaultGeocoding().NominatimEndpoint {
		t.Errorf("%+v", r)
	}
	// The same aggregate is no change.
	r = apply(t, settings.Seed(), settings.Patch{Geocoding: &settings.GeocodingPatch{Language: ptr(" EN ")}})
	if r.GeocodingChanged {
		t.Errorf("same aggregate: %+v", r)
	}
	for name, g := range map[string]settings.GeocodingPatch{
		"provider": {Provider: ptr("google")},
		"endpoint": {Provider: ptr("nominatim"), NominatimEndpoint: ptr("ftp://x/y")},
		"blank":    {NominatimEndpoint: ptr("  ")},
		"language": {Language: ptr("")},
		"agent":    {UserAgent: ptr("")},
	} {
		_, err := settings.Apply(settings.Seed(), place.DefaultGeocoding(), settings.Patch{Geocoding: &g}, now, nil)
		if !errors.Is(err, settings.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The old order decides which refusal a patch with two faults meets: the
// provider (500) before the geocoding candidate (400) before the agent (500).
func TestRefusalOrder(t *testing.T) {
	bad := settings.GeocodingPatch{Provider: ptr("google")}
	_, err := settings.Apply(settings.Seed(), place.DefaultGeocoding(), settings.Patch{LLM: &settings.LLMPatch{Provider: ptr("skynet")}, Geocoding: &bad}, now, nil)
	if !errors.Is(err, settings.ErrUnsupportedProvider) {
		t.Errorf("provider first: %v", err)
	}
	cur := settings.Seed()
	cur.LLM = settings.LLM{Provider: "openai", ModelName: "m"}
	_, err = settings.Apply(cur, place.DefaultGeocoding(), settings.Patch{LLM: &settings.LLMPatch{AgentEnabled: ptr(true)}, Geocoding: &bad}, now, nil)
	if !errors.Is(err, settings.ErrInvalid) {
		t.Errorf("geocoding before agent: %v", err)
	}
}

func TestDraftKeyBelongs(t *testing.T) {
	for _, c := range []struct {
		stored, draft string
		has, want     bool
	}{
		{"openai", "openai", true, true},
		{"openai", " OpenAI ", true, true},
		{"openai", "claude", true, false},
		{"openai", "openai", false, false},
		{"", "", true, true}, // the draft is refused later, by the provider rule
	} {
		if got := settings.DraftKeyBelongs(c.stored, c.draft, c.has); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// Property: whatever a patch holds, a successful Apply leaves every knob in its
// bounds, a provider that is empty or one of the eight, no agent without a
// complete configuration, and a credential flag that agrees with the key action.
func TestApplyInvariants(t *testing.T) {
	prop := func(seed uint64) bool { return checkApplyRun(t, seed) }
	if err := quick.Check(prop, &quick.Config{MaxCount: 40}); err != nil {
		t.Fatal(err)
	}
}

// prng is xorshift64*: a deterministic stream from a seed.
type prng struct{ s uint64 }

func (r *prng) next() uint64 {
	r.s ^= r.s >> 12
	r.s ^= r.s << 25
	r.s ^= r.s >> 27
	return r.s * 2685821657736338717
}

func (r *prng) Intn(n int) int { return int(r.next() % uint64(n)) }

func (r *prng) Float64() float64 { return float64(r.next()>>11) / (1 << 53) }

// checkApplyRun walks one stream of random patches from the seed.
func checkApplyRun(t *testing.T, seed uint64) bool {
	rng := &prng{s: seed | 1}
	providers := []string{"", "none", "openai", "OLLAMA", "qwen", "claude", "skynet", " gemini "}
	str := func(vals ...string) *string { return ptr(vals[rng.Intn(len(vals))]) }
	flag := func() *bool {
		if rng.Intn(3) == 0 {
			return nil
		}
		return ptr(rng.Intn(2) == 0)
	}
	cur := settings.Seed()
	for i := 0; i < 200; i++ {
		p := settings.Patch{}
		if rng.Intn(2) == 0 {
			p.LLM = &settings.LLMPatch{AgentEnabled: flag()}
			if rng.Intn(2) == 0 {
				p.LLM.Provider = str(providers...)
			}
			if rng.Intn(2) == 0 {
				p.LLM.ModelName = str("", "m", " m2 ")
			}
			if rng.Intn(2) == 0 {
				p.LLM.BaseURL = str("", "http://h")
			}
			if rng.Intn(2) == 0 {
				p.LLM.APIKey = str("", "  ", "k")
			}
		}
		if rng.Intn(2) == 0 {
			p.ML = &settings.MLPatch{SemanticEnabled: flag(), FaceEnabled: flag()}
			if rng.Intn(2) == 0 {
				p.ML.VideoMaxFrames = ptr(int32(rng.Intn(200) - 50))
			}
			if rng.Intn(2) == 0 {
				p.ML.VideoLongThresholdSeconds = ptr(int32(rng.Intn(10000) - 100))
			}
			if rng.Intn(2) == 0 {
				p.ML.VideoSceneThreshold = ptr(rng.Float64()*3 - 1)
			}
		}
		if rng.Intn(2) == 0 {
			p.Backup = &settings.BackupPatch{Enabled: flag()}
			if rng.Intn(2) == 0 {
				p.Backup.IntervalHours = ptr(int32(rng.Intn(2000) - 100))
			}
			if rng.Intn(2) == 0 {
				p.Backup.KeepLast = ptr(int32(rng.Intn(800) - 100))
			}
		}
		r, err := settings.Apply(cur, place.DefaultGeocoding(), p, now, nil)
		if err != nil {
			continue // a refusal changes nothing: cur is not replaced
		}
		s := r.Settings
		if s.ML.VideoMaxFrames < 1 || s.ML.VideoMaxFrames > 32 || s.ML.VideoLongThresholdSeconds < 30 || s.ML.VideoLongThresholdSeconds > 3600 ||
			s.ML.VideoSceneThreshold < 0.05 || s.ML.VideoSceneThreshold > 0.95 || math.IsNaN(s.ML.VideoSceneThreshold) {
			t.Fatalf("ml out of bounds: %+v", s.ML)
		}
		if s.Backup.IntervalHours < 1 || s.Backup.IntervalHours > 720 || s.Backup.KeepLast < 1 || s.Backup.KeepLast > 365 {
			t.Fatalf("backup out of bounds: %+v", s.Backup)
		}
		l := s.LLM
		if l.Provider != "" && !contains([]string{"ark", "openai", "deepseek", "ollama", "claude", "gemini", "qwen", "openrouter"}, l.Provider) {
			t.Fatalf("provider %q", l.Provider)
		}
		if l.Provider == "" && (l.AgentEnabled || l.ModelName != "" || l.BaseURL != "" || l.KeyConfigured) {
			t.Fatalf("agent fields without a provider: %+v", l)
		}
		if l.AgentEnabled && !l.Configured() {
			t.Fatalf("incomplete agent: %+v", l)
		}
		if (r.Key == settings.KeyClear && l.KeyConfigured) || (r.Key == settings.KeySet && !l.KeyConfigured) || (r.Key == settings.KeyKeep && l.KeyConfigured != cur.LLM.KeyConfigured) {
			t.Fatalf("key action %v disagrees with %+v (was %+v)", r.Key, l, cur.LLM)
		}
		if r.Key == settings.KeySet && r.NewKey == "" {
			t.Fatal("set without a key")
		}
		cur = s
	}
	return true
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
