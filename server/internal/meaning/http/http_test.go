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
	"lumilio.dev/server/internal/meaning"
	"lumilio.dev/server/internal/meaning/ops"
	"lumilio.dev/server/internal/meaning/store"
)

const admin = owner.UserID(1)

var (
	at             = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	top, inner     = id.Nth(1), id.Nth(2)
	one, two, lone = id.Nth(11), id.Nth(12), id.Nth(13)
)

// fake answers what a test sets and keeps what it was asked.
type fake struct {
	err    error
	m      ops.Map
	shown  store.Shown
	user   owner.UserID
	change store.Correction
	after  int64
	limit  int
}

func (f *fake) Map(_ *catalog.Reader, _ wait.Deadline, user owner.UserID) (ops.Map, error) {
	f.user = user
	return f.m, f.err
}

func (f *fake) Arrivals(_ *catalog.Reader, _ wait.Deadline, _ owner.UserID, _, after int64) (store.Shown, error) {
	f.after = after
	return f.shown, f.err
}

func (f *fake) Unread(_ *catalog.Reader, _ wait.Deadline, _ owner.UserID, limit int) (store.Unread, error) {
	f.limit = limit
	return store.Unread{Assets: []meaning.Unread{{Asset: one, Color: "#0a0b0c"}, {Asset: two}}, Total: 9}, f.err
}

func (f *fake) Detail(_ *catalog.Reader, _ wait.Deadline, _ owner.UserID, _ id.ID) (ops.Detail, error) {
	return ops.Detail{Found: meaning.Found{Name: "a.jpg", Region: top, Faces: 2}, Beside: []meaning.Named{{Asset: two, Name: "b.jpg"}}}, f.err
}

func (f *fake) Around(_ *catalog.Reader, _ wait.Deadline, _ owner.UserID, _ id.ID) ([]meaning.Area, error) {
	return []meaning.Area{{ID: top, Title: meaning.Title{Kind: meaning.KindTag, Key: "Garden"}}}, f.err
}

func (f *fake) Correct(_ wait.Deadline, _ owner.UserID, region id.ID, c store.Correction) (meaning.Area, error) {
	f.change = c
	return meaning.Area{ID: region, Custom: "Ours", Hidden: true}, f.err
}

func handler(t *testing.T, f *fake) nethttp.Handler {
	t.Helper()
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, f, f) }},
		Deps: httpapi.GateDeps{
			Ready: func(wait.Deadline) (bool, error) { return true, nil },
			Authenticate: func(_ wait.Deadline, token string) (httpapi.Principal, error) {
				if token != "admin" {
					return httpapi.Principal{}, errors.New("bad token")
				}
				return httpapi.Principal{User: admin, Admin: true}, nil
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
		Reader: &catalog.Reader{}, Clock: clock.NewFake(at), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func do(h nethttp.Handler, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer admin")
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fake{}, &fake{}) })
}

func TestMap(t *testing.T) {
	f := &fake{}
	h := handler(t, f)
	empty := do(h, "GET", "/api/v1/lumen/map", "")
	if got := strings.TrimSpace(empty.Body.String()); got != `{"revision":0,"cursor":0,"assets":{"ids":[],"x":[],"y":[],"colors":[],"regions":[]},"regions":[]}` {
		t.Errorf("no map: %s", got)
	}
	f.m = ops.Map{
		Shown: store.Shown{
			Head: &meaning.Head{Revision: 3, LastSeq: 8, ComputedAt: at},
			Points: []meaning.Placed{
				{Asset: one, At: meaning.Point{X: 0.25, Y: 0.5}, Region: inner, Color: "#102030"},
				{Asset: two, At: meaning.Point{X: 1, Y: 0}, Region: top},
				{Asset: lone},
			},
		},
		Areas: []meaning.Area{{ID: top, Custom: "Ours"}, {ID: inner, Parent: top, Level: 1, Hidden: true}},
	}
	m := decode[LumenMapDTO](t, do(h, "GET", "/api/v1/lumen/map", ""))
	// The administrator's map is of their own pictures, not of everyone's.
	if f.user != admin {
		t.Errorf("read the map of %v", f.user)
	}
	a := m.Assets
	if m.Revision != 3 || m.Cursor != 8 || a.X[0] != 250_000 || a.Y[0] != 500_000 || a.Colors[0] != 0x102030 || a.Colors[1] != -1 ||
		a.Regions[0] != 1 || a.Regions[1] != 0 || a.Regions[2] != -1 {
		t.Errorf("map %+v", m)
	}
	if r := m.Regions; r[0].Count != 2 || r[1].Count != 1 || r[1].ParentID != top.String() || r[0].CustomName != "Ours" || !r[1].Hidden {
		t.Errorf("regions %+v", r)
	}
}

func TestTitle(t *testing.T) {
	for _, c := range []struct {
		title  meaning.Title
		en, zh string
	}{
		{meaning.Title{}, "", ""},
		{meaning.Title{Kind: meaning.KindAlbum, Key: "Our summer"}, "Our summer", "Our summer"},
		{meaning.Title{Kind: meaning.KindConcept, Key: "beaches"}, "Beaches", "沙滩"},
		{meaning.Title{Kind: meaning.KindConcept, Key: "beaches", Second: "sunsets"}, "Beaches · Sunsets", "沙滩 · 日落"},
		{meaning.Title{Kind: meaning.KindConcept, Key: "no longer there"}, "", ""},
	} {
		got := title(c.title)
		if c.en == "" {
			if got != nil {
				t.Errorf("%+v reads %+v", c.title, got)
			}
		} else if got == nil || got.En != c.en || got.Zh != c.zh {
			t.Errorf("%+v reads %+v, want %s, %s", c.title, got, c.en, c.zh)
		}
	}
}

func TestArrivalsWaitingAndDetail(t *testing.T) {
	f := &fake{shown: store.Shown{Head: &meaning.Head{Revision: 3, LastSeq: 9}, Points: []meaning.Placed{{Asset: one, At: meaning.Point{X: 0.1}, Region: top, Seq: 9}}}}
	h := handler(t, f)
	a := decode[LumenArrivalsDTO](t, do(h, "GET", "/api/v1/lumen/map/arrivals?revision=3&after=8", ""))
	if f.after != 8 || a.Cursor != 9 || len(a.Assets) != 1 || a.Assets[0].RegionID != top.String() || a.Assets[0].X != 100_000 {
		t.Errorf("arrivals after %d: %+v", f.after, a)
	}
	w := decode[LumenWaitingDTO](t, do(h, "GET", "/api/v1/lumen/map/waiting", ""))
	if f.limit != 1200 || w.Total != 9 || w.Assets[0].Color != 0x0a0b0c || w.Assets[1].Color != -1 {
		t.Errorf("waiting, limit %d: %+v", f.limit, w)
	}
	d := decode[LumenAssetDetailDTO](t, do(h, "GET", "/api/v1/lumen/map/assets/"+one.String(), ""))
	if d.Name != "a.jpg" || d.Faces != 2 || d.RegionID != top.String() || len(d.Neighbours) != 1 || d.Species == nil {
		t.Errorf("detail %+v", d)
	}
	in := decode[LumenAssetRegionsDTO](t, do(h, "GET", "/api/v1/lumen/map/assets/"+one.String()+"/regions", ""))
	if len(in.Regions) != 1 || in.Regions[0].ID != top.String() || in.Regions[0].Name.En != "Garden" {
		t.Errorf("regions %+v", in)
	}
	f.err = store.ErrNotFound
	if rec := do(h, "GET", "/api/v1/lumen/map/assets/"+one.String(), ""); rec.Code != nethttp.StatusNotFound {
		t.Errorf("an asset that is not there: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/v1/lumen/map/assets/"+one.String()+"/regions", ""); rec.Code != nethttp.StatusNotFound {
		t.Errorf("the regions of an asset that is not there: %d", rec.Code)
	}
}

func TestCorrect(t *testing.T) {
	f := &fake{}
	h := handler(t, f)
	path := "/api/v1/lumen/map/regions/" + top.String()
	r := decode[LumenRegionNameDTO](t, do(h, "PATCH", path, `{"name":"  Ours "}`))
	if *f.change.Name != "Ours" || f.change.Hidden != nil || r.CustomName != "Ours" || r.ID != top.String() {
		t.Errorf("change %+v, answer %+v", f.change, r)
	}
	if _ = decode[LumenRegionNameDTO](t, do(h, "PATCH", path, `{"name":"","hidden":false}`)); *f.change.Name != "" || *f.change.Hidden {
		t.Errorf("change %+v", f.change)
	}
	for _, body := range []string{`{}`, `{"name":"a\u0000b"}`, `{"name":"` + strings.Repeat("山", meaning.MaxName+1) + `"}`} {
		if rec := do(h, "PATCH", path, body); rec.Code != nethttp.StatusBadRequest {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
	f.err = store.ErrNotFound
	if rec := do(h, "PATCH", path, `{"hidden":true}`); rec.Code != nethttp.StatusNotFound {
		t.Errorf("a region that is not there: %d", rec.Code)
	}
}
