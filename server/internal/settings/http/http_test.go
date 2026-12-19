package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/settings"
	"lumilio.dev/server/internal/settings/ops"
)

func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}, &fakeAPI{}) })
}

type fakeAPI struct {
	view     ops.View
	err      error
	draftErr error
	patch    settings.Patch
	by       owner.UserID
	draft    ops.Draft
	draftDL  wait.Deadline
	updates  int
	info     settings.RuntimeInfo
}

func (f *fakeAPI) System(*catalog.Reader, wait.Deadline) (ops.View, error) { return f.view, f.err }

func (f *fakeAPI) Update(_ wait.Deadline, by owner.UserID, p settings.Patch) (ops.View, error) {
	f.updates++
	f.by, f.patch = by, p
	return f.view, f.err
}

func (f *fakeAPI) ValidateDraft(dl wait.Deadline, d ops.Draft) error {
	f.draftDL = dl
	f.draft = d
	return f.draftErr
}

func (f *fakeAPI) RuntimeInfo() settings.RuntimeInfo { return f.info }

const admin, bob = owner.UserID(1), owner.UserID(2)

func newHandler(t *testing.T, api *fakeAPI) nethttp.Handler {
	t.Helper()
	return newHandlerLog(t, api, nil)
}

func newHandlerLog(t *testing.T, api *fakeAPI, log *slog.Logger) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "bob": {User: bob}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, api, api) }},
		Deps: httpapi.GateDeps{
			Ready: func(wait.Deadline) (bool, error) { return true, nil },
			Authenticate: func(_ wait.Deadline, token string) (httpapi.Principal, error) {
				p, ok := tokens[token]
				if !ok {
					return httpapi.Principal{}, errors.New("bad token")
				}
				return p, nil
			},
			AgentEnabled: func(wait.Deadline) (bool, error) { return false, nil },
		},
		Origin: httpapi.OriginPolicy{
			Resolve: func(f httpapi.Facts) (httpapi.Origin, error) {
				return httpapi.Origin{TargetOrigin: "http://" + f.Host, BrowserOrigin: "http://" + f.Host}, nil
			},
			Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return nil },
			Normalize:   func(s string) (string, error) { return s, nil },
			CORSAllowed: func(string) bool { return false },
		},
		Clock: clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)), IDs: &id.Sequence{}, Log: log,
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func do(h nethttp.Handler, method, path, as, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func fresh() ops.View {
	return ops.View{Settings: settings.Seed(), Geocoding: place.DefaultGeocoding()}
}

func asMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return m
}

// The recorded fresh answer of settings-defaults-runtime-info: the blocks, the
// eight providers in product order, no updated_by, the epoch for updated_at.
func TestSystemDefaultsWire(t *testing.T) {
	h := newHandler(t, &fakeAPI{view: fresh()})
	rec := do(h, "GET", "/api/v1/settings/system", "admin", "")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	m := asMap(t, rec)
	if m["updated_at"] != "1970-01-01T00:00:00Z" {
		t.Errorf("updated_at %v", m["updated_at"])
	}
	if _, ok := m["updated_by"]; ok {
		t.Error("updated_by present")
	}
	llm := m["llm"].(map[string]any)
	if _, ok := llm["base_url"]; ok || llm["provider"] != "" || llm["model_name"] != "" || llm["api_key_configured"] != false || llm["agent_enabled"] != false {
		t.Errorf("llm %v", llm)
	}
	var ids []string
	for _, p := range llm["supported_providers"].([]any) {
		ids = append(ids, p.(map[string]any)["id"].(string))
	}
	if strings.Join(ids, ",") != "ark,openai,deepseek,ollama,claude,gemini,qwen,openrouter" {
		t.Errorf("providers %v", ids)
	}
	ml := m["ml"].(map[string]any)
	if ml["video_max_frames"] != float64(8) || ml["video_scene_threshold"] != 0.4 || ml["semantic_enabled"] != false {
		t.Errorf("ml %v", ml)
	}
	if b := m["backup"].(map[string]any); b["enabled"] != true || b["interval_hours"] != float64(24) || b["keep_last"] != float64(14) {
		t.Errorf("backup %v", b)
	}
	if g := m["geocoding"].(map[string]any); g["provider"] != "disabled" || g["language"] != "en" || g["user_agent"] != "Lumilio-Photos/1.0" {
		t.Errorf("geocoding %v", g)
	}
}

// An LLMSettingsDTO without providers carries supported_providers as [],
// never null (DESIGN 9.1 "Types", INV-73).
func TestNoProvidersIsAnEmptyList(t *testing.T) {
	for _, d := range []LLMSettingsDTO{{}, {SupportedProviders: httpapi.List[LLMProviderDescriptorDTO]{}}} {
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(b, []byte(`"supported_providers":[]`)) {
			t.Errorf("%s", b)
		}
	}
}

func TestSystemWithKeyAndStamp(t *testing.T) {
	v := fresh()
	by := owner.UserID(1)
	v.Settings.LLM = settings.LLM{Provider: "ollama", ModelName: "m", BaseURL: "http://h", KeyConfigured: true}
	v.Settings.UpdatedBy = &by
	v.Settings.UpdatedAt = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	rec := do(newHandler(t, &fakeAPI{view: v}), "GET", "/api/v1/settings/system", "admin", "")
	m := asMap(t, rec)
	llm := m["llm"].(map[string]any)
	if llm["base_url"] != "http://h" || llm["api_key_configured"] != true || m["updated_by"] != float64(1) || m["updated_at"] != "2026-03-04T05:06:07Z" {
		t.Errorf("%v", m)
	}
	if strings.Contains(rec.Body.String(), "api_key\"") {
		t.Error("a key field is served")
	}
}

func TestPatchMapsTheBodyAndStampsTheCaller(t *testing.T) {
	api := &fakeAPI{view: fresh()}
	h := newHandler(t, api)
	body := `{"llm":{"provider":"openai","api_key":"k","agent_enabled":false},"ml":{"video_max_frames":12,"video_scene_threshold":0.5},"backup":{"keep_last":5},"geocoding":{"language":"de"}}`
	rec := do(h, "PATCH", "/api/v1/settings/system", "admin", body)
	if rec.Code != 200 || api.updates != 1 || api.by != admin {
		t.Fatalf("%d %s (%d, %v)", rec.Code, rec.Body.String(), api.updates, api.by)
	}
	p := api.patch
	if *p.LLM.Provider != "openai" || *p.LLM.APIKey != "k" || *p.LLM.AgentEnabled || p.LLM.ModelName != nil ||
		*p.ML.VideoMaxFrames != 12 || *p.ML.VideoSceneThreshold != 0.5 || p.ML.FaceEnabled != nil ||
		*p.Backup.KeepLast != 5 || p.Backup.Enabled != nil || *p.Geocoding.Language != "de" || p.Geocoding.Provider != nil {
		t.Errorf("%+v", p)
	}
	// An empty object is a patch with no block.
	rec = do(h, "PATCH", "/api/v1/settings/system", "admin", `{}`)
	if rec.Code != 200 || api.patch.LLM != nil || api.patch.ML != nil || api.patch.Backup != nil || api.patch.Geocoding != nil {
		t.Errorf("%d %+v", rec.Code, api.patch)
	}
}

// The contract's bounds and shapes are the router's: the operations are not reached.
func TestPatchRefusedByTheContractNeverReachesTheOperations(t *testing.T) {
	api := &fakeAPI{view: fresh()}
	h := newHandler(t, api)
	for name, body := range map[string]string{
		"frames high": `{"ml":{"video_max_frames":33}}`, "frames zero": `{"ml":{"video_max_frames":0}}`,
		"threshold low": `{"ml":{"video_long_threshold_seconds":29}}`, "scene high": `{"ml":{"video_scene_threshold":0.96}}`,
		"interval zero": `{"backup":{"interval_hours":0}}`, "interval high": `{"backup":{"interval_hours":721}}`,
		"keep high": `{"backup":{"keep_last":366}}`, "geocoding enum": `{"geocoding":{"provider":"google"}}`,
		"bool type": `{"ml":{"semantic_enabled":"yes"}}`, "block type": `{"ml":"on"}`, "unknown block": `{"cloud":{}}`,
		"unknown field": `{"ml":{"turbo":true}}`, "malformed": `{not json`, "array": `[]`,
	} {
		if rec := do(h, "PATCH", "/api/v1/settings/system", "admin", body); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if api.updates != 0 {
		t.Errorf("%d updates reached the operations", api.updates)
	}
}

// ErrInvalid is a 400 about/bad-request; the three sentinels the old service
// answered 500 are each their own row (amendment 457); anything else is the
// plain about/internal-server-error.
func TestPatchRefusals(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		code   problem.Code
	}{
		{fmt.Errorf("%w: %w", settings.ErrInvalid, place.ErrInvalid), 400, problem.AboutBadRequest},
		{fmt.Errorf("%w %q", settings.ErrUnsupportedProvider, "skynet"), 500, problem.SettingsLLMProviderUnsupported},
		{settings.ErrAgentIncomplete, 500, problem.SettingsLLMAgentIncomplete},
		{fmt.Errorf("%w: %q", settings.ErrProviderNotStored, "claude"), 500, problem.SettingsLLMProviderNotStored},
		{errors.New("disk"), 500, problem.AboutInternalServerError},
	} {
		var logs bytes.Buffer
		h := newHandlerLog(t, &fakeAPI{err: c.err}, slog.New(slog.NewTextHandler(&logs, nil)))
		rec := do(h, "PATCH", "/api/v1/settings/system", "admin", `{"ml":{"face_enabled":true}}`)
		m := asMap(t, rec)
		if rec.Code != c.status || rec.Header().Get("Content-Type") != "application/problem+json" || m["type"] != "about:blank" || m["status"] != float64(c.status) {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body.String())
		}
		if len(m) != 3 || m["instance"] == nil {
			t.Errorf("%v: members %v", c.err, m)
		}
		if !strings.Contains(logs.String(), "problem_code="+string(c.code)+" ") && !strings.HasSuffix(strings.TrimSpace(logs.String()), "problem_code="+string(c.code)) {
			t.Errorf("%v: row %s not logged: %s", c.err, c.code, logs.String())
		}
	}
}

func TestValidateLLM(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	rec := do(h, "POST", "/api/v1/settings/system/validate-llm", "admin", `{"provider":" OLLAMA ","model_name":"m","base_url":"http://h","api_key":"k","use_stored_api_key":true}`)
	if rec.Code != 200 || asMap(t, rec)["valid"] != true {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if api.draft != (ops.Draft{Provider: " OLLAMA ", ModelName: "m", BaseURL: "http://h", APIKey: "k", UseStoredAPIKey: true}) {
		t.Errorf("%+v", api.draft)
	}
	// The request's budget is ProviderValidation, 15 s from now.
	ctx, cancel := api.draftDL.Context()
	defer cancel()
	if at, ok := ctx.Deadline(); !ok || at.After(time.Date(2026, 3, 4, 5, 6, 22, 0, time.UTC)) {
		t.Errorf("deadline %v %v", at, ok)
	}
	// Whatever fails is a 400 with no detail; a body the contract refuses is the router's.
	api.draftErr = errors.New("provider body with sk-secret")
	rec = do(h, "POST", "/api/v1/settings/system/validate-llm", "admin", `{"provider":"openai","model_name":"m"}`)
	if rec.Code != 400 || strings.Contains(rec.Body.String(), "secret") || asMap(t, rec)["type"] != "about:blank" {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{`{}`, `{"provider":"","model_name":"m"}`, `{"provider":"ollama","model_name":""}`, `[`} {
		api.draft = ops.Draft{ModelName: "untouched"}
		if rec := do(h, "POST", "/api/v1/settings/system/validate-llm", "admin", body); rec.Code != 400 || api.draft.ModelName != "untouched" {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
}

func TestRuntimeInfoWire(t *testing.T) {
	exp := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	api := &fakeAPI{info: settings.RuntimeInfo{
		Environment: "test", ServerListen: "127.0.0.1:1", TLSMode: "off", PasskeyEnabled: true, LogLevel: "info",
		StorageLocation: "/data", HardwareAccel: "none", RepositoryScanIntervalSeconds: 3600,
		Certificate: settings.Certificate{Status: "not_applicable"},
	}}
	m := asMap(t, do(newHandler(t, api), "GET", "/api/v1/settings/runtime-info", "admin", ""))
	want := map[string]any{
		"environment": "test", "server_listen": "127.0.0.1:1", "tls_mode": "off", "passkey_enabled": true, "acme_certificate_status": "not_applicable",
		"log_level": "info", "storage_location": "/data", "hardware_accel": "none", "repository_scan_interval_seconds": float64(3600), "lumen_discovery_enabled": false,
	}
	if len(m) != len(want) {
		t.Errorf("keys %v", m)
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s: %v want %v", k, m[k], v)
		}
	}
	api.info.Certificate = settings.Certificate{Hostname: "h.example", Status: "active", ExpiresAt: &exp, LastManagedAt: &exp}
	m = asMap(t, do(newHandler(t, api), "GET", "/api/v1/settings/runtime-info", "admin", ""))
	if m["acme_certificate_hostname"] != "h.example" || m["acme_certificate_expires_at"] != "2027-01-02T03:04:05Z" || m["acme_last_managed_at"] != "2027-01-02T03:04:05Z" {
		t.Errorf("%v", m)
	}
}

// The gate is the settings guard's: a signed-in non-administrator is refused
// and nothing reaches the operations.
func TestNonAdminIsRefused(t *testing.T) {
	api := &fakeAPI{view: fresh()}
	h := newHandler(t, api)
	for _, r := range [][3]string{
		{"GET", "/api/v1/settings/system", ""}, {"PATCH", "/api/v1/settings/system", `{}`},
		{"POST", "/api/v1/settings/system/validate-llm", `{"provider":"ollama","model_name":"m"}`}, {"GET", "/api/v1/settings/runtime-info", ""},
	} {
		if rec := do(h, r[0], r[1], "bob", r[2]); rec.Code != 403 {
			t.Errorf("%s %s: %d", r[0], r[1], rec.Code)
		}
		if rec := do(h, r[0], r[1], "", r[2]); rec.Code != 401 {
			t.Errorf("anonymous %s %s: %d", r[0], r[1], rec.Code)
		}
	}
	if api.updates != 0 || api.draft != (ops.Draft{}) {
		t.Error("a refused call reached the operations")
	}
}
