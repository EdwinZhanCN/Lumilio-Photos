package repofs_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
)

var local8 = time.FixedZone("", 8*3600)

func TestRepoMarkerEncodeIsTheContractText(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 123456789, local8)
	m, err := repofs.NewRepoMarker(id.Nth(1), " Inherited ", ts, repofs.StrategyFlat, "")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := m.Encode()
	want := "version: \"1.0\"\nid: 00000000-0000-4000-8000-000000000001\nname: Inherited\n" +
		"created_at: 2026-01-02T03:04:05.123456789+08:00\nstorage_strategy: flat\nlocal_settings:\n    handle_duplicate_filenames: rename\n"
	if string(b) != want {
		t.Fatalf("got %q", b)
	}
	d, _ := repofs.NewRepoMarker(id.Nth(1), "x", ts, "", "")
	if d.Strategy() != repofs.StrategyDate || d.Duplicate() != repofs.DuplicateRename {
		t.Errorf("creation defaults: %s %s", d.Strategy(), d.Duplicate())
	}
	r, _ := repofs.NewRootMarker(id.Nth(2), " Default storage ", ts)
	rb, _ := r.Encode()
	if string(rb) != "version: \"1.0\"\nid: 00000000-0000-4000-8000-000000000002\nname: Default storage\ncreated_at: 2026-01-02T03:04:05.123456789+08:00\n" {
		t.Fatalf("root %q", rb)
	}
	// the offset is whatever the writer carried, and a reader accepts any
	back := repofs.DecodeRepoMarker(b)
	if back.State != repofs.MarkerValid || back.Marker.CreatedAt().Format(time.RFC3339Nano) != "2026-01-02T03:04:05.123456789+08:00" {
		t.Fatalf("round trip: %+v", back)
	}
}

func TestNewRepoMarkerRefusals(t *testing.T) {
	ts := time.Unix(1, 0)
	for name, f := range map[string]func() (repofs.RepoMarker, error){
		"zero id":        func() (repofs.RepoMarker, error) { return repofs.NewRepoMarker(id.ID{}, "n", ts, "", "") },
		"blank name":     func() (repofs.RepoMarker, error) { return repofs.NewRepoMarker(id.Nth(1), "  ", ts, "", "") },
		"zero time":      func() (repofs.RepoMarker, error) { return repofs.NewRepoMarker(id.Nth(1), "n", time.Time{}, "", "") },
		"strategy case":  func() (repofs.RepoMarker, error) { return repofs.NewRepoMarker(id.Nth(1), "n", ts, "Date", "") },
		"strategy other": func() (repofs.RepoMarker, error) { return repofs.NewRepoMarker(id.Nth(1), "n", ts, "tree", "") },
		"dup case":       func() (repofs.RepoMarker, error) { return repofs.NewRepoMarker(id.Nth(1), "n", ts, "", "RENAME") },
		"dup other":      func() (repofs.RepoMarker, error) { return repofs.NewRepoMarker(id.Nth(1), "n", ts, "", "skip") },
	} {
		if _, err := f(); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	var zero repofs.RepoMarker
	if _, err := zero.Encode(); err == nil {
		t.Error("a zero marker encodes")
	}
	if _, err := zero.WithName("x"); err == nil {
		t.Error("a zero marker is renamed")
	}
}

const goodRepo = "version: \"1.0\"\nid: 00000000-0000-4000-8000-000000000001\nname: N\ncreated_at: 2026-01-02T03:04:05+08:00\nstorage_strategy: date\nlocal_settings:\n    handle_duplicate_filenames: uuid\n"

// Every decode state of 2.2, one case each.
func TestDecodeRepoMarkerStates(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want repofs.ReadState
	}{
		{"valid", goodRepo, repofs.MarkerValid},
		{"unknown keys are ignored", goodRepo + "future_key: 1\n# comment\n", repofs.MarkerValid},
		{"version trimmed", strings.Replace(goodRepo, `"1.0"`, `" 1.0 "`, 1), repofs.MarkerValid},
		{"not yaml", "version: [", repofs.MarkerCorrupt},
		{"empty", "", repofs.MarkerCorrupt},
		{"empty version", strings.Replace(goodRepo, `"1.0"`, `""`, 1), repofs.MarkerCorrupt},
		{"newer version", strings.Replace(goodRepo, `"1.0"`, `"2.0"`, 1), repofs.MarkerUnsupportedVersion},
		{"older version string", strings.Replace(goodRepo, `"1.0"`, `"0.9"`, 1), repofs.MarkerUnsupportedVersion},
		{"bad id", strings.Replace(goodRepo, "00000000-0000-4000-8000-000000000001", "nope", 1), repofs.MarkerCorrupt},
		{"no created_at", strings.Replace(goodRepo, "created_at: 2026-01-02T03:04:05+08:00\n", "", 1), repofs.MarkerCorrupt},
		{"empty name", strings.Replace(goodRepo, "name: N", `name: ""`, 1), repofs.MarkerCorrupt},
		// the old server's Validate refuses only an empty name, and uuid.Parse accepts the nil UUID
		{"blank name is valid", strings.Replace(goodRepo, "name: N", `name: " "`, 1), repofs.MarkerValid},
		{"nil uuid is valid", strings.Replace(goodRepo, "00000000-0000-4000-8000-000000000001", "00000000-0000-0000-0000-000000000000", 1), repofs.MarkerValid},
		{"strategy wrong case", strings.Replace(goodRepo, "date", "Date", 1), repofs.MarkerCorrupt},
		{"strategy unknown", strings.Replace(goodRepo, "storage_strategy: date", "storage_strategy: tree", 1), repofs.MarkerCorrupt},
		{"dup wrong case", strings.Replace(goodRepo, "uuid", "UUID", 1), repofs.MarkerCorrupt},
		{"no strategy", strings.Replace(goodRepo, "storage_strategy: date\n", "", 1), repofs.MarkerCorrupt},
		{"no local_settings", "version: \"1.0\"\nid: 00000000-0000-4000-8000-000000000001\nname: N\ncreated_at: 2026-01-02T03:04:05Z\nstorage_strategy: date\n", repofs.MarkerCorrupt},
	}
	for _, c := range cases {
		got := repofs.DecodeRepoMarker([]byte(c.in))
		if got.State != c.want {
			t.Errorf("%s: %s (%v), want %s", c.name, got.State, got.Err, c.want)
		}
		wantID := id.Nth(1)
		if c.name == "nil uuid is valid" {
			wantID = id.ID{}
		}
		if got.State == repofs.MarkerValid && (!got.Marker.Valid() || got.Marker.ID() != wantID) {
			t.Errorf("%s: marker not usable", c.name)
		}
		if got.State != repofs.MarkerValid && got.Marker.Valid() {
			t.Errorf("%s: a %s reading carries a usable marker", c.name, got.State)
		}
	}
	if got := repofs.DecodeRepoMarker([]byte(strings.Replace(goodRepo, `"1.0"`, `"2.0"`, 1))); got.Version != "2.0" {
		t.Errorf("version of a newer marker is reported: %q", got.Version)
	}
}

func TestDecodeRootMarkerStates(t *testing.T) {
	good := "version: \"1.0\"\nid: 00000000-0000-4000-8000-000000000002\nname: Default storage\ncreated_at: 2026-01-02T03:04:05+08:00\n"
	cases := map[string]repofs.ReadState{
		good: repofs.MarkerValid,
		strings.Replace(good, `"1.0"`, `"1.1"`, 1):                              repofs.MarkerUnsupportedVersion,
		strings.Replace(good, `"1.0"`, `""`, 1):                                 repofs.MarkerCorrupt,
		strings.Replace(good, "00000000-0000-4000-8000-000000000002", "x", 1):   repofs.MarkerCorrupt,
		strings.Replace(good, "created_at: 2026-01-02T03:04:05+08:00\n", "", 1): repofs.MarkerCorrupt,
		strings.Replace(good, "name: Default storage", `name: "  "`, 1):         repofs.MarkerCorrupt,
		"::": repofs.MarkerCorrupt,
	}
	for in, want := range cases {
		if got := repofs.DecodeRootMarker([]byte(in)); got.State != want {
			t.Errorf("%q: %s, want %s", in, got.State, want)
		}
	}
}

// Property: encode then decode keeps every field, whatever the offset.
func TestMarkerRoundTripProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	names := []string{"Primary", "Inherited", "Привет", "a: b", "# not a comment", "- dash", "multi word name", "0123", "true", "null", "'q'", `"dq"`}
	for i := 0; i < 500; i++ {
		ts := time.Date(2000+rng.IntN(60), time.Month(1+rng.IntN(12)), 1+rng.IntN(28), rng.IntN(24), rng.IntN(60), rng.IntN(60), rng.IntN(1e9), time.FixedZone("", (rng.IntN(48)-24)*1800))
		st := []repofs.Strategy{repofs.StrategyDate, repofs.StrategyCAS, repofs.StrategyFlat}[rng.IntN(3)]
		du := []repofs.DuplicateMode{repofs.DuplicateRename, repofs.DuplicateUUID}[rng.IntN(2)]
		name := names[rng.IntN(len(names))]
		m, err := repofs.NewRepoMarker(id.Nth(uint64(1+rng.IntN(1000))), name, ts, st, du)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := m.Encode()
		got := repofs.DecodeRepoMarker(b)
		if got.State != repofs.MarkerValid {
			t.Fatalf("%q: %s %v", b, got.State, got.Err)
		}
		g := got.Marker
		if g.ID() != m.ID() || g.Name() != name || !g.CreatedAt().Equal(ts) || g.Strategy() != st || g.Duplicate() != du {
			t.Fatalf("round trip lost a field: %q", b)
		}
		if b2, _ := g.Encode(); !bytes.Equal(b, b2) {
			t.Fatalf("not stable: %q vs %q", b, b2)
		}
	}
}

func TestWithNameAndWithIDKeepEverythingElse(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, local8)
	m, _ := repofs.NewRepoMarker(id.Nth(1), "Old", ts, repofs.StrategyCAS, repofs.DuplicateUUID)
	r, err := m.WithName("New")
	if err != nil || r.Name() != "New" || r.ID() != m.ID() || r.Strategy() != repofs.StrategyCAS || !r.CreatedAt().Equal(ts) {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := m.WithName(" "); err == nil {
		t.Error("blank rename")
	}
	c, err := m.WithID(id.Nth(9))
	if err != nil || c.ID() != id.Nth(9) || c.Name() != "Old" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := m.WithID(id.ID{}); err == nil {
		t.Error("zero id")
	}
}

func TestTrashRecord(t *testing.T) {
	rec := repofs.TrashRecord{TrashID: id.Nth(1), RepositoryID: id.Nth(2), OriginalPath: "inbox/photo-a.jpg", AssetID: id.Nth(3),
		ContentHash: "abcd", Size: 22237, MtimeNs: 1700000000123456789, DeletedAt: time.Date(2026, 12, 9, 10, 0, 0, 5, local8), Actor: "web:user:1"}
	b, err := rec.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"format\": 1,\n  \"trash_id\": \"00000000-0000-4000-8000-000000000001\",\n  \"repository_id\": \"00000000-0000-4000-8000-000000000002\",\n" +
		"  \"original_path\": \"inbox/photo-a.jpg\",\n  \"asset_id\": \"00000000-0000-4000-8000-000000000003\",\n  \"hash_algorithm\": \"blake3-v1\",\n" +
		"  \"content_hash\": \"abcd\",\n  \"size\": 22237,\n  \"mtime_ns\": 1700000000123456789,\n  \"deleted_at\": \"2026-12-09T02:00:00.000000005Z\",\n  \"actor\": \"web:user:1\"\n}\n"
	if string(b) != want {
		t.Fatalf("got\n%s", b)
	}
	back, err := repofs.ParseTrashRecord(b)
	if err != nil || back.TrashID != rec.TrashID || !back.DeletedAt.Equal(rec.DeletedAt) {
		t.Fatalf("%+v %v", back, err)
	}
	// reader rules: unknown fields accepted, actor and mtime unvalidated
	extra := strings.Replace(string(b), `"actor": "web:user:1"`, `"actor": "", "future": [1,2]`, 1)
	if _, err := repofs.ParseTrashRecord([]byte(extra)); err != nil {
		t.Errorf("extra field: %v", err)
	}
	mutate := func(from, to string) []byte { return []byte(strings.Replace(string(b), from, to, 1)) }
	bad := map[string][]byte{
		"no format":     mutate(`"format": 1,`, ""),
		"format 2":      mutate(`"format": 1`, `"format": 2`),
		"bad trash_id":  mutate("00000000-0000-4000-8000-000000000001", "zz"),
		"bad repo id":   mutate("00000000-0000-4000-8000-000000000002", ""),
		"bad asset id":  mutate("00000000-0000-4000-8000-000000000003", "1"),
		"reserved path": mutate("inbox/photo-a.jpg", ".lumilio/x"),
		"relative path": mutate("inbox/photo-a.jpg", "../x"),
		"empty hash":    mutate(`"content_hash": "abcd"`, `"content_hash": ""`),
		"no algorithm":  mutate(`"hash_algorithm": "blake3-v1"`, `"hash_algorithm": ""`),
		"negative size": mutate(`"size": 22237`, `"size": -1`),
		"zero deletion": mutate("2026-12-09T02:00:00.000000005Z", "0001-01-01T00:00:00Z"),
		"not json":      []byte("{"),
	}
	for name, data := range bad {
		if _, err := repofs.ParseTrashRecord(data); !errors.Is(err, repofs.ErrTrashRecord) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// the writer refuses what the reader would
	rec.Size = -5
	if _, err := rec.Marshal(); err == nil {
		t.Error("marshalled a negative size")
	}
	// reader: a hash algorithm other than blake3-v1 is accepted (non-empty)
	other := strings.Replace(string(b), "blake3-v1", "sha-3", 1)
	if _, err := repofs.ParseTrashRecord([]byte(other)); err != nil {
		t.Errorf("other algorithm: %v", err)
	}
}

func TestSidecarRecord(t *testing.T) {
	four := 4
	rec := repofs.SidecarRecord{
		SidecarContent: repofs.SidecarContent{HashAlgorithm: "blake3-v1", ContentHash: "00ff", Size: 22237},
		SidecarFacts:   repofs.SidecarFacts{Rating: &four, Liked: true, Tags: []string{"kept", "a", "kept"}},
		UpdatedAt:      time.Date(2026, 12, 9, 10, 0, 0, 0, local8),
	}
	b, err := rec.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"format\": 1,\n  \"hash_algorithm\": \"blake3-v1\",\n  \"content_hash\": \"00ff\",\n  \"size\": 22237,\n  \"rating\": 4,\n  \"liked\": true,\n  \"tags\": [\n    \"a\",\n    \"kept\"\n  ],\n  \"updated_at\": \"2026-12-09T02:00:00Z\"\n}\n"
	if string(b) != want {
		t.Fatalf("got\n%s", b)
	}
	// rating null, tags [] (never null)
	rec.Rating, rec.Tags, rec.Liked = nil, nil, false
	b, _ = rec.Marshal()
	if !strings.Contains(string(b), `"rating": null`) || !strings.Contains(string(b), `"tags": []`) {
		t.Fatalf("nil facts: %s", b)
	}
	back, err := repofs.ParseSidecar(b)
	if err != nil || back.Tags == nil || back.Rating != nil {
		t.Fatalf("%+v %v", back, err)
	}
	if !back.Empty() {
		t.Error("empty facts")
	}
	zero := 0
	if !(repofs.SidecarFacts{Rating: &zero}).Empty() || (repofs.SidecarFacts{Liked: true}).Empty() || (repofs.SidecarFacts{Tags: []string{"x"}}).Empty() {
		t.Error("Empty cells")
	}
	for name, mut := range map[string]func(*repofs.SidecarRecord){
		"upper hex":    func(r *repofs.SidecarRecord) { r.ContentHash = "ABCD" },
		"non hex":      func(r *repofs.SidecarRecord) { r.ContentHash = "xyz" },
		"empty hash":   func(r *repofs.SidecarRecord) { r.ContentHash = "" },
		"no algorithm": func(r *repofs.SidecarRecord) { r.HashAlgorithm = "" },
		"neg size":     func(r *repofs.SidecarRecord) { r.Size = -1 },
		"rating 6":     func(r *repofs.SidecarRecord) { six := 6; r.Rating = &six },
		"rating -1":    func(r *repofs.SidecarRecord) { m := -1; r.Rating = &m },
		"empty tag":    func(r *repofs.SidecarRecord) { r.Tags = []string{"a", ""} },
		"no time":      func(r *repofs.SidecarRecord) { r.UpdatedAt = time.Time{} },
	} {
		r := repofs.SidecarRecord{SidecarContent: repofs.SidecarContent{HashAlgorithm: "blake3-v1", ContentHash: "00", Size: 1}, UpdatedAt: time.Unix(1, 0)}
		mut(&r)
		if _, err := r.Marshal(); !errors.Is(err, repofs.ErrSidecarFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, in := range []string{`{}`, `{"format":2}`, `[`, `{"format":1,"hash_algorithm":"blake3-v1","content_hash":"0","size":0,"rating":9,"liked":false,"tags":[],"updated_at":"2026-01-01T00:00:00Z"}`} {
		if _, err := repofs.ParseSidecar([]byte(in)); !errors.Is(err, repofs.ErrSidecarFormat) {
			t.Errorf("%s: %v", in, err)
		}
	}
}

func TestStudioRecords(t *testing.T) {
	a := id.Nth(5)
	rec := `{"version":1,"asset_id":"` + a.String() + `","source":{"original_filename":"x.jpg","storage_path":"inbox/old.jpg","mime_type":"image/jpeg","file_size":22237,"hash":"` + strings.Repeat("a", 64) + `"},"adjustments":{"exposure":0.5,"big":12345678901},"future":{"z":1,"a":[1,2]},"updated_at":"2026-01-01T00:00:00Z"}`
	got, err := repofs.StudioHeader([]byte(rec))
	if err != nil || got != a {
		t.Fatalf("%v %v", got, err)
	}
	src, err := repofs.StudioSourceOf([]byte(rec))
	if err != nil || src.FileSize != 22237 || src.StoragePath != "inbox/old.jpg" || len(src.Hash) != 64 {
		t.Fatalf("%+v %v", src, err)
	}
	for _, bad := range []string{`{`, `{"asset_id":"` + a.String() + `"}`, `{"version":2,"asset_id":"` + a.String() + `"}`, `{"version":1,"asset_id":"nope"}`, `{"version":1}`} {
		if _, err := repofs.StudioHeader([]byte(bad)); !errors.Is(err, repofs.ErrStudioRecord) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	out, err := repofs.RewriteStudio([]byte(rec), id.Nth(6), "inbox/new.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(out, []byte("}\n")) {
		t.Error("a rewritten record ends with a newline")
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if m["asset_id"] != id.Nth(6).String() || m["source"].(map[string]any)["storage_path"] != "inbox/new.jpg" || m["source"].(map[string]any)["file_size"] != float64(22237) {
		t.Errorf("rewrite: %v", m)
	}
	if _, ok := m["future"]; !ok {
		t.Error("an unknown field was dropped")
	}
	// keys sorted at every level, two-space indent
	s := string(out)
	if strings.Index(s, `"adjustments"`) > strings.Index(s, `"asset_id"`) || strings.Index(s, `"asset_id"`) > strings.Index(s, `"future"`) || !strings.Contains(s, "\n  \"adjustments\": {\n    \"big\": 12345678901,") {
		t.Errorf("not sorted / indented:\n%s", s)
	}
	if _, err := repofs.RewriteStudio([]byte("[1]"), a, "x"); err == nil {
		t.Error("rewrote an array")
	}
	// the legacy encoder escapes & < >, and a record without `source` never gets one
	amp, err := repofs.RewriteStudio([]byte(`{"version":1,"asset_id":"x","title":"Tom & Jerry <x>"}`), id.Nth(6), "inbox/new.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\n  \"asset_id\": \"" + id.Nth(6).String() + "\",\n  \"title\": \"Tom \\u0026 Jerry \\u003cx\\u003e\",\n  \"version\": 1\n}\n"; string(amp) != want {
		t.Errorf("escaping or a created source:\n%s\nwant\n%s", amp, want)
	}
	// a source that is not an object, and an empty path, are left alone
	for _, in := range []string{`{"version":1,"source":"x"}`, `{"version":1,"source":{"hash":"h"}}`} {
		path := "inbox/new.jpg"
		if strings.Contains(in, `"hash"`) {
			path = ""
		}
		got, err := repofs.RewriteStudio([]byte(in), id.Nth(6), path)
		if err != nil || strings.Contains(string(got), "storage_path") {
			t.Errorf("%s: %s %v", in, got, err)
		}
	}
}

func TestUploadManifest(t *testing.T) {
	ts := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	m := repofs.UploadManifest{SessionID: id.Nth(1).String(), Filename: "a.jpg", TotalSize: 10, TotalChunks: 2, ContentType: "image/jpeg",
		RepositoryID: id.Nth(2).String(), UserID: "1", Status: "pending", CreatedAt: ts, LastActivity: ts}
	b, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"received_chunks":null`) || strings.Contains(string(b), "chunk_sizes") || strings.Contains(string(b), `"error"`) || strings.HasSuffix(string(b), "\n") || strings.Contains(string(b), " ") && !strings.Contains(string(b), `"filename":"a.jpg"`) {
		t.Fatalf("compact, null while empty, optional omitted: %s", b)
	}
	if !strings.Contains(string(b), `"client_fingerprint":""`) {
		t.Errorf("client_fingerprint is always present: %s", b)
	}
	// order of the first fields is the file's
	if !strings.HasPrefix(string(b), `{"session_id":"`) || strings.Index(string(b), `"filename"`) > strings.Index(string(b), `"total_size"`) {
		t.Errorf("field order: %s", b)
	}
	m.ReceivedChunks, m.ChunkSizes, m.Error, m.ReceiptID = []int{2, 0, 1}, map[int]int64{0: 5, 1: 5, 2: 3}, "x", "r"
	b, _ = m.Marshal()
	if !strings.Contains(string(b), `"received_chunks":[0,1,2]`) || !strings.Contains(string(b), `"chunk_sizes":{"0":5,"1":5,"2":3}`) {
		t.Errorf("%s", b)
	}
	for _, in := range []string{string(b), strings.Replace(string(b), `"received_chunks":[0,1,2]`, `"received_chunks":[]`, 1), strings.Replace(string(b), `"status":"pending"`, `"status":"someday"`, 1)} {
		if _, err := repofs.ParseUploadManifest([]byte(in)); err != nil {
			t.Errorf("%s: %v", in, err)
		}
	}
	if _, err := repofs.ParseUploadManifest([]byte(`{"session_id":"x"}`)); err == nil {
		t.Error("bad session id")
	}
	// reload keeps a chunk only when its file has exactly the recorded size
	sizes := map[int]int64{0: 5, 1: 4}
	kept := m.KeptChunks(func(i int) (int64, bool) { s, ok := sizes[i]; return s, ok })
	if len(kept.ReceivedChunks) != 1 || kept.ReceivedChunks[0] != 0 || kept.BytesReceived != 5 || len(kept.ChunkSizes) != 3 {
		t.Errorf("%+v", kept)
	}
	if len(m.ReceivedChunks) != 3 {
		t.Error("KeptChunks changed its receiver")
	}
	// a received chunk with no recorded size reads 0 (legacy map lookup); ChunkSizes is never rewritten
	nosize := repofs.UploadManifest{ReceivedChunks: []int{0, 1}, ChunkSizes: map[int]int64{1: 3}, BytesReceived: 99}
	got := nosize.KeptChunks(func(i int) (int64, bool) { return map[int]int64{0: 0, 1: 3}[i], true })
	if len(got.ReceivedChunks) != 2 || got.BytesReceived != 3 || len(got.ChunkSizes) != 1 || got.ChunkSizes[1] != 3 {
		t.Errorf("%+v", got)
	}
}

func TestReceiptAndItemID(t *testing.T) {
	// UUIDv5 in the URL namespace, as python uuid.uuid5(NAMESPACE_URL, ...)
	if got := repofs.RecoveryItemID("00000000-0000-0000-0000-000000000001", ".lumilio/work/tmp/x"); got != "f27a0229-7efe-5cfd-af0f-8aa90a97ff8f" {
		t.Errorf("item id %s", got)
	}
	ts := time.Date(2026, 12, 9, 10, 0, 0, 0, local8)
	rc := repofs.Receipt{ReceiptID: id.Nth(1).String(), Event: repofs.EventOpen, RecordedAt: ts, SourceRepositoryID: id.Nth(2).String(), RepositoryID: id.Nth(2).String()}
	b, err := rc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"items": []`) || !strings.Contains(string(b), `"recorded_at": "2026-12-09T02:00:00Z"`) || !strings.HasSuffix(string(b), "}\n") || strings.Contains(string(b), "actor") {
		t.Fatalf("%s", b)
	}
	if !strings.HasPrefix(string(b), "{\n  \"format\": 1,\n  \"receipt_id\"") {
		t.Errorf("order: %s", b)
	}
	if _, err := repofs.ParseReceipt(b); err != nil {
		t.Fatal(err)
	}
	rc.Items = []repofs.RecoveryItem{{ItemID: "x", Class: repofs.ClassItemStaging, Path: ".lumilio/work/uploads/s/f", Disposition: repofs.DispMoved, MovedTo: ".lumilio/quarantine/recovery/r/work/uploads/s/f"}}
	b, _ = rc.Marshal()
	back, err := repofs.ParseReceipt(b)
	if err != nil || back.Items[0].CurrentPath() != ".lumilio/quarantine/recovery/r/work/uploads/s/f" {
		t.Fatalf("%+v %v", back, err)
	}
	if (repofs.RecoveryItem{Path: "p"}).CurrentPath() != "p" {
		t.Error("CurrentPath")
	}
	bad := []repofs.Receipt{
		{ReceiptID: "x", Event: repofs.EventOpen, RecordedAt: ts},
		{ReceiptID: id.Nth(1).String(), Event: "weird", RecordedAt: ts},
		{ReceiptID: id.Nth(1).String(), Event: repofs.EventAdopt},
		{ReceiptID: id.Nth(1).String(), Event: repofs.EventStartup, RecordedAt: ts, Items: []repofs.RecoveryItem{{Path: "inbox/x"}}},
		{ReceiptID: id.Nth(1).String(), Event: repofs.EventStartup, RecordedAt: ts, Items: []repofs.RecoveryItem{{Path: ".lumilio/x", MovedTo: "../y"}}},
	}
	for i, r := range bad {
		if _, err := r.Marshal(); !errors.Is(err, repofs.ErrReceipt) {
			t.Errorf("bad %d: %v", i, err)
		}
	}
	for _, in := range []string{`{}`, `{"format":2}`, `x`} {
		if _, err := repofs.ParseReceipt([]byte(in)); !errors.Is(err, repofs.ErrReceipt) {
			t.Errorf("%s: %v", in, err)
		}
	}
}
