package http

import (
	"encoding/json"
	"errors"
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
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/settings"
	settingsops "lumilio.dev/server/internal/settings/ops"
)

func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) {
		Register(a, Reads{Settings: &fakeSettings{}, Runtime: fakeRuntime{}})
	})
}

type fakeSettings struct {
	view  settingsops.View
	err   error
	reads int
}

func (f *fakeSettings) System(*catalog.Reader, wait.Deadline) (settingsops.View, error) {
	f.reads++
	return f.view, f.err
}

type fakeRuntime struct {
	snap  lumen.Snapshot
	avail map[string]bool
}

func (f fakeRuntime) Snapshot() lumen.Snapshot { return f.snap }
func (f fakeRuntime) Available(t string) bool  { return f.avail[t] }

var now = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

func handler(t *testing.T, set Settings, rt Runtime) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: 1, Admin: true}, "bob": {User: owner.UserID(2)}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, Reads{Settings: set, Runtime: rt}) }},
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
		Clock: clock.NewFake(now), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func get(h nethttp.Handler, path, as string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(nethttp.MethodGet, path, strings.NewReader(""))
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func fresh() settingsops.View {
	return settingsops.View{Settings: settings.Seed(), Geocoding: place.DefaultGeocoding()}
}

func disabledRT() fakeRuntime {
	return fakeRuntime{snap: lumenops.Disabled{Clock: clock.NewFake(now)}.Snapshot()}
}

func asMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return m
}

func TestCapabilitiesWithoutNode(t *testing.T) {
	set := &fakeSettings{view: fresh()}
	h := handler(t, set, disabledRT())
	for _, as := range []string{"", "bob", "admin"} {
		rec := get(h, "/api/v1/capabilities", as)
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("as %q: %d %q %s", as, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
		const want = `{"ml":{"discovery_state":"disabled","discovered_node_count":0,"active_node_count":0,"connecting_node_count":0,` +
			`"unavailable_node_count":0,"pending_node_count":0,"incompatible_node_count":0,"tasks":{` +
			`"semantic_image_embed":{"enabled":false,"available":false},"semantic_text_embed":{"enabled":false,"available":false},` +
			`"bioclip_classify":{"enabled":false,"available":false},"ocr":{"enabled":false,"available":false},` +
			`"face_recognition":{"enabled":false,"available":false}}},"llm":{"availability":"disabled","agent_enabled":false,"configured":false},"tailscale":{"available":true}}`
		if got := strings.TrimSpace(rec.Body.String()); got != want {
			t.Fatalf("as %q:\n got %s\nwant %s", as, got, want)
		}
	}
	if set.reads != 3 {
		t.Fatalf("settings read %d times, want once per request", set.reads)
	}
}

// Enabled follows the settings, available follows the node, and each task is
// wired to its own switch and its own availability.
func TestCapabilitiesTasksAreWiredToTheirOwnSwitches(t *testing.T) {
	for _, task := range lumen.Tasks {
		v := fresh()
		set := &fakeSettings{view: v}
		switch task {
		case lumen.TaskSemanticImageEmbed, lumen.TaskSemanticTextEmbed:
			set.view.Settings.ML.SemanticEnabled = true
		case lumen.TaskSpeciesClassify:
			set.view.Settings.ML.BioCLIPEnabled = true
		case lumen.TaskOCR:
			set.view.Settings.ML.OCREnabled = true
		case lumen.TaskFaceRecognition:
			set.view.Settings.ML.FaceEnabled = true
		}
		rt := disabledRT()
		rt.avail = map[string]bool{task: true}
		m := asMap(t, get(handler(t, set, rt), "/api/v1/capabilities", ""))
		tasks := m["ml"].(map[string]any)["tasks"].(map[string]any)
		sibling := map[string]string{lumen.TaskSemanticImageEmbed: lumen.TaskSemanticTextEmbed, lumen.TaskSemanticTextEmbed: lumen.TaskSemanticImageEmbed}
		for name, raw := range tasks {
			c := raw.(map[string]any)
			wantAvail := name == task
			wantEnabled := name == task || name == sibling[task]
			if c["available"] != wantAvail || c["enabled"] != wantEnabled {
				t.Errorf("task %s: %s = %v, want enabled=%v available=%v", task, name, c, wantEnabled, wantAvail)
			}
		}
	}
}

func TestCapabilitiesLLMAvailability(t *testing.T) {
	cases := []struct {
		name         string
		agent        bool
		key          bool
		wantAvail    string
		wantConfig   bool
		provider, md string
	}{
		{"disabled", false, true, "disabled", true, "ollama", "m"},
		{"not configured", true, false, "not_configured", false, "openai", "m"},
		{"ready", true, true, "ready", true, "ollama", "m"},
	}
	for _, c := range cases {
		set := &fakeSettings{view: fresh()}
		set.view.Settings.LLM = settings.LLM{AgentEnabled: c.agent, Provider: c.provider, ModelName: c.md, BaseURL: "http://127.0.0.1:1", KeyConfigured: c.key}
		l := asMap(t, get(handler(t, set, disabledRT()), "/api/v1/capabilities", ""))["llm"].(map[string]any)
		if l["availability"] != c.wantAvail || l["configured"] != c.wantConfig || l["agent_enabled"] != c.agent || l["provider"] != c.provider || l["model_name"] != c.md {
			t.Errorf("%s: %v", c.name, l)
		}
	}
}

func TestCapabilitiesSettingsFailureIs500(t *testing.T) {
	h := handler(t, &fakeSettings{err: errors.New("read failed")}, disabledRT())
	if rec := get(h, "/api/v1/capabilities", ""); rec.Code != 500 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestRuntimeIsAdminOnly(t *testing.T) {
	h := handler(t, &fakeSettings{view: fresh()}, disabledRT())
	if rec := get(h, "/api/v1/admin/lumen/runtime", ""); rec.Code != 401 {
		t.Errorf("anonymous: %d %s", rec.Code, rec.Body.String())
	}
	if rec := get(h, "/api/v1/admin/lumen/runtime", "bob"); rec.Code != 403 {
		t.Errorf("user: %d %s", rec.Code, rec.Body.String())
	}
	rec := get(h, "/api/v1/admin/lumen/runtime", "admin")
	if rec.Code != 200 {
		t.Fatalf("admin: %d %s", rec.Code, rec.Body.String())
	}
	// Empty lists are [] and never null (INV-73); the disabled snapshot's one backend carries no times.
	const want = `{"captured_at":"2026-03-04T05:06:07Z","discovery_state":"disabled","counts":{"discovered":0,"active":0,"connecting":0,` +
		`"unavailable":0,"pending":0,"incompatible":0},"backends":[{"source":"lumen","state":"disabled","consecutive_failures":0,` +
		`"matched_count":0,"rejected_count":0}],"nodes":[]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestRuntimeProjection(t *testing.T) {
	seen := time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("x", 3600))
	snap := lumen.Snapshot{
		CapturedAt: now, State: lumen.StateHealthy,
		Backends: []lumen.Backend{
			{Source: "static", State: lumen.StateHealthy, LastScanSucceededAt: seen, LastOutcome: "success", MatchedCount: 2},
			{Source: "broker", State: lumen.StateDegraded, ConsecutiveFailures: 2, LastErrorCode: "e"},
		},
		Nodes: []lumen.Node{
			{ID: "z", Address: "z:1", Described: true, Version: "lumi/1", LastObserved: seen,
				Offerings: []lumen.Offering{{Contract: lumen.ContractOCR, Model: "m2"}, {Contract: lumen.ContractOCR, Model: "m1"}}},
			{ID: "a", Address: "a:1", LastError: "dial"},
			{ID: "m", Address: "m:1", Described: true, Problem: "v1", Sources: []string{"static"}},
		},
	}
	h := handler(t, &fakeSettings{view: fresh()}, fakeRuntime{snap: snap})
	m := asMap(t, get(h, "/api/v1/admin/lumen/runtime", "admin"))
	counts := m["counts"].(map[string]any)
	for k, want := range map[string]float64{"discovered": 3, "active": 1, "connecting": 0, "unavailable": 1, "pending": 1, "incompatible": 1} {
		if counts[k] != want {
			t.Errorf("counts.%s = %v, want %v", k, counts[k], want)
		}
	}
	bs := m["backends"].([]any)
	if bs[0].(map[string]any)["source"] != "broker" || bs[1].(map[string]any)["source"] != "static" {
		t.Errorf("backends not ordered by source: %v", bs)
	}
	if got := bs[1].(map[string]any)["last_scan_succeeded_at"]; got != "2025-12-31T23:00:00Z" {
		t.Errorf("time not UTC: %v", got)
	}
	if _, ok := bs[0].(map[string]any)["last_scan_started_at"]; ok {
		t.Error("a zero time was sent")
	}
	ns := m["nodes"].([]any)
	order := []string{ns[0].(map[string]any)["id"].(string), ns[1].(map[string]any)["id"].(string), ns[2].(map[string]any)["id"].(string)}
	if strings.Join(order, "") != "amz" {
		t.Errorf("nodes not ordered by id: %v", order)
	}
	a, mm, z := ns[0].(map[string]any), ns[1].(map[string]any), ns[2].(map[string]any)
	if a["transport"] != "unavailable" || a["error_code"] != "transport_unavailable" || a["sources"] == nil || len(a["sources"].([]any)) != 0 || len(a["tasks"].([]any)) != 0 {
		t.Errorf("unavailable node: %v", a)
	}
	if mm["compatibility"] != "incompatible" || mm["error_code"] != "protocol_incompatible" || len(mm["tasks"].([]any)) != 0 {
		t.Errorf("incompatible node: %v", mm)
	}
	tasks := z["tasks"].([]any)
	if z["version"] != "lumi/1" || len(tasks) != 2 || tasks[0].(map[string]any)["model"] != "m1" || tasks[1].(map[string]any)["model"] != "m2" {
		t.Errorf("ready node: %v", z)
	}
	if _, ok := z["error_code"]; ok {
		t.Errorf("a compatible node has an error code: %v", z)
	}
}
