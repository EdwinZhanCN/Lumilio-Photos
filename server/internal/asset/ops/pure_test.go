package ops_test

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"slices"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/ops"
	"lumilio.dev/server/internal/pipeline"
)

// NormalizeSpecific cell by cell: the type of the Asset against the document
// the request sent. The decode keeps the members of the type, drops the rest
// and refuses a member of the wrong JSON type (legacy: UnmarshalByType and
// MarshalMeta).
func TestNormalizeSpecific(t *testing.T) {
	cases := []struct {
		name string
		typ  asset.Type
		in   string // "" is an absent document
		want string // "" is an error
	}{
		{"photo absent", asset.Photo, "", `{}`},
		{"photo null", asset.Photo, `null`, `{}`},
		{"photo empty object", asset.Photo, `{}`, `{}`},
		{"photo keeps its members", asset.Photo, `{"camera_make":"Edited","camera_model":"Edited R5","description":"from metadata","iso_speed":800}`,
			`{"camera_make":"Edited","camera_model":"Edited R5","iso_speed":800,"description":"from metadata"}`},
		{"photo drops a video member", asset.Photo, `{"codec":"h264","camera_make":"X"}`, `{"camera_make":"X"}`},
		{"photo drops zero values", asset.Photo, `{"camera_make":"","iso_speed":0,"is_raw":false}`, `{}`},
		{"photo float32 member", asset.Photo, `{"f_number":2.8,"focal_length":35}`, `{"f_number":2.8,"focal_length":35}`},
		{"photo exposure compensation keeps zero", asset.Photo, `{"exposure_compensation":0}`, `{"exposure_compensation":0}`},
		{"photo wrong member type", asset.Photo, `{"iso_speed":"fast"}`, ""},
		{"photo a string", asset.Photo, `"text"`, ""},
		{"photo an array", asset.Photo, `[]`, ""},
		{"photo a number", asset.Photo, `5`, ""},
		{"video keeps its members", asset.Video, `{"codec":"h264","bitrate":42640,"frame_rate":15,"iso_speed":1}`, `{"codec":"h264","bitrate":42640,"frame_rate":15}`},
		{"video a string", asset.Video, `"text"`, ""},
		{"video empty", asset.Video, ``, `{}`},
		{"audio keeps its members", asset.Audio, `{"title":"T","track_number":3,"compilation":false,"artists":["a","b"],"camera_make":"X"}`,
			`{"title":"T","artists":["a","b"],"track_number":3,"compilation":false}`},
		{"audio wrong member type", asset.Audio, `{"track_number":"3"}`, ""},
		{"audio empty list is dropped", asset.Audio, `{"artists":[]}`, `{}`},
		{"unknown type", asset.Type("DOC"), `{}`, ""},
		{"no type", asset.Type(""), ``, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ops.NormalizeSpecific(c.typ, json.RawMessage(c.in))
			if c.want == "" {
				if !errors.Is(err, ops.ErrSpecificMetadata) {
					t.Fatalf("got %s, %v; want ErrSpecificMetadata", got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if string(got) != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// Normalizing twice is normalizing once, and what it returns is valid JSON of
// an object: the stored document is a fixed point of its own decode.
func TestNormalizeSpecificIsIdempotent(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 1))
	members := []string{"camera_make", "iso_speed", "codec", "title", "unknown", "artists", "compilation", "f_number"}
	values := []string{`"x"`, `3`, `0`, `2.5`, `true`, `["a"]`, `null`, `""`}
	for range 400 {
		doc := map[string]json.RawMessage{}
		for range rng.IntN(5) {
			doc[members[rng.IntN(len(members))]] = json.RawMessage(values[rng.IntN(len(values))])
		}
		raw, _ := json.Marshal(doc)
		for _, typ := range []asset.Type{asset.Photo, asset.Video, asset.Audio} {
			once, err := ops.NormalizeSpecific(typ, raw)
			if err != nil {
				continue // a member of the wrong type: refused, nothing to normalize
			}
			twice, err := ops.NormalizeSpecific(typ, once)
			if err != nil || string(twice) != string(once) {
				t.Fatalf("%s %s: once %s, twice %s, %v", typ, raw, once, twice, err)
			}
			var obj map[string]any
			if json.Unmarshal(once, &obj) != nil || obj == nil {
				t.Fatalf("%s %s: %s is not an object", typ, raw, once)
			}
		}
	}
}

func TestValidateStages(t *testing.T) {
	for _, ok := range [][]string{nil, {}, {"analyze"}, {"analyze", "derivatives", "transcode", "enrich"}, {"enrich", "enrich"}} {
		if err := ops.ValidateStages(ok); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"nope"}, "invalid pipeline stage: nope"},
		{[]string{"analyze", "Analyze"}, "invalid pipeline stage: Analyze"},
		{[]string{"", "analyze"}, "invalid pipeline stage: "},
		{[]string{"enrich", "queue", "bad"}, "invalid pipeline stage: queue"},
		{[]string{"ingest"}, "invalid pipeline stage: ingest"},
	} {
		err := ops.ValidateStages(c.in)
		if !errors.Is(err, ops.ErrInvalidStage) || err.Error() != c.want {
			t.Errorf("%v: %v, want %q", c.in, err, c.want)
		}
	}
}

// RequestedStages cell by cell: the type against no tasks, tasks, and a full
// retry (legacy: requestedAssetStages).
func TestRequestedStages(t *testing.T) {
	st := func(s ...pipeline.Stage) []pipeline.Stage { return s }
	cases := []struct {
		name  string
		typ   asset.Type
		tasks []string
		full  bool
		want  []pipeline.Stage
	}{
		{"photo, nothing asked", asset.Photo, nil, false, st(pipeline.Analyze, pipeline.Enrich, pipeline.Derivatives)},
		{"video, nothing asked", asset.Video, nil, false, st(pipeline.Analyze, pipeline.Enrich, pipeline.Derivatives, pipeline.Transcode)},
		{"audio, nothing asked", asset.Audio, nil, false, st(pipeline.Analyze, pipeline.Enrich, pipeline.Transcode)},
		{"photo, full retry", asset.Photo, nil, true, st(pipeline.Analyze, pipeline.Enrich, pipeline.Derivatives)},
		{"video, tasks and a full retry: the full set", asset.Video, []string{"enrich"}, true, st(pipeline.Analyze, pipeline.Enrich, pipeline.Derivatives, pipeline.Transcode)},
		{"photo, one task", asset.Photo, []string{"derivatives"}, false, st(pipeline.Derivatives)},
		{"photo, tasks as given", asset.Photo, []string{"enrich", "analyze", "enrich"}, false, st(pipeline.Enrich, pipeline.Analyze, pipeline.Enrich)},
		{"audio, a task its type lacks is still requested", asset.Audio, []string{"derivatives"}, false, st(pipeline.Derivatives)},
		{"empty tasks are no tasks", asset.Audio, []string{}, false, st(pipeline.Analyze, pipeline.Enrich, pipeline.Transcode)},
		{"unknown type: the two common stages", asset.Type("DOC"), nil, false, st(pipeline.Analyze, pipeline.Enrich)},
	}
	for _, c := range cases {
		if got := ops.RequestedStages(c.typ, c.tasks, c.full); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Whatever is asked, a valid request yields only valid stages, never none, and
// the full set is inside the stages the type's activation requests.
func TestRequestedStagesProperties(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 2))
	for range 500 {
		var tasks []string
		for range rng.IntN(5) {
			tasks = append(tasks, string(pipeline.Stages[rng.IntN(len(pipeline.Stages))]))
		}
		typ := []asset.Type{asset.Photo, asset.Video, asset.Audio}[rng.IntN(3)]
		full := rng.IntN(2) == 0
		if err := ops.ValidateStages(tasks); err != nil {
			t.Fatalf("%v: %v", tasks, err)
		}
		got := ops.RequestedStages(typ, tasks, full)
		if len(got) == 0 {
			t.Fatalf("%v %v %v: no stage", typ, tasks, full)
		}
		for _, s := range got {
			if !s.Valid() {
				t.Fatalf("%v: invalid stage %q", got, s)
			}
		}
		if len(tasks) == 0 || full {
			// Legacy reprocess asks no derivatives of an audio, where an
			// activation does: the full set is inside the activation's.
			active := pipeline.ForAsset(typ)
			for _, s := range got {
				if !slices.Contains(active, s) {
					t.Fatalf("%v full: %v is not a stage activation requests (%v)", typ, s, active)
				}
			}
			if !slices.Contains(got, pipeline.Analyze) || !slices.Contains(got, pipeline.Enrich) {
				t.Fatalf("%v full: %v lacks analyze or enrich", typ, got)
			}
			if typ != asset.Audio && !slices.Contains(got, pipeline.Derivatives) {
				t.Fatalf("%v full: %v lacks derivatives", typ, got)
			}
			if typ != asset.Photo && !slices.Contains(got, pipeline.Transcode) {
				t.Fatalf("%v full: %v lacks transcode", typ, got)
			}
		}
	}
}
