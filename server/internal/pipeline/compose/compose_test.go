package compose_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/species"
)

func extracted(i compose.Identity, taken time.Time) assetstore.Extracted {
	return assetstore.Extracted{
		Asset: i.Asset, SpecificMetadata: json.RawMessage(`{"camera_make":"Acme"}`), ExifRaw: json.RawMessage(`{"a":1}`),
		TakenTime: &taken,
	}
}

func TestAnalyzeWritesFactsAndAcknowledges(t *testing.T) {
	w := newWorld(t)
	in, id := w.asset("a.jpg", asset.Photo)
	taken := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	before := w.count(`SELECT COALESCE(SUM(source_revision), 0) FROM event_owner_state`)

	got := must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: id, Extracted: extracted(id, taken)}}))
	if got.Outcome != pipeline.Applied {
		t.Fatalf("outcome %s", got.Outcome)
	}
	if s := w.state(in, pipeline.Analyze); s != pipeline.StageApplied {
		t.Errorf("analyze is %s, want applied", s)
	}
	if w.text(`SELECT exif_raw FROM assets WHERE asset_id = ?1`, in.Asset.String()) != `{"a":1}` {
		t.Error("the raw metadata was not written")
	}
	if g := w.count(`SELECT taken_time FROM assets WHERE asset_id = ?1`, in.Asset.String()); g != taken.UnixMicro() {
		t.Errorf("taken_time %d, want %d", g, taken.UnixMicro())
	}
	if after := w.count(`SELECT COALESCE(SUM(source_revision), 0) FROM event_owner_state`); after <= before {
		t.Errorf("the owner's events were not invalidated (%d -> %d)", before, after)
	}
	if w.status(in) != "processing" {
		t.Errorf("status %s: the other stages are pending", w.status(in))
	}
}

func TestAnalyzeAudioSyncsTheTrack(t *testing.T) {
	w := newWorld(t)
	in, id := w.asset("song.mp3", asset.Audio)
	x := extracted(id, w.now)
	x.SpecificMetadata = json.RawMessage(`{"title":"Song","artist":"Band","album":"LP"}`)
	must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: id, Extracted: x}}))
	if n := w.count(`SELECT COUNT(*) FROM music_tracks WHERE track_id = ?1 AND title = 'Song'`, in.Asset.String()); n != 1 {
		t.Errorf("the track of the Asset has %d rows named Song, want 1", n)
	}
	// a photo has none
	ph, pid := w.asset("p.jpg", asset.Photo)
	must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: pid, Extracted: extracted(pid, w.now)}}))
	if n := w.count(`SELECT COUNT(*) FROM music_tracks WHERE track_id = ?1`, ph.Asset.String()); n != 0 {
		t.Errorf("a photo has %d tracks", n)
	}
}

func TestAnalyzeStaleAndDuplicateWriteNothing(t *testing.T) {
	w := newWorld(t)
	in, id := w.asset("a.jpg", asset.Photo)
	other := id
	other.Desired++
	before := w.digest()
	if got := must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: other, Extracted: extracted(other, w.now)}})); got.Outcome != pipeline.Stale {
		t.Errorf("another generation: %s, want stale", got.Outcome)
	}
	fenced := id
	fenced.Fence = in.Entry // any id but the source
	if got := must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: fenced, Extracted: extracted(fenced, w.now)}})); got.Outcome != pipeline.Stale {
		t.Errorf("another source: %s, want stale", got.Outcome)
	}
	if w.digest() != before {
		t.Error("a stale analysis changed the catalog")
	}

	must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: id, Extracted: extracted(id, w.now)}}))
	after := w.digest()
	w.tick(time.Minute)
	if got := must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: id, Extracted: extracted(id, w.now)}})); got.Outcome != pipeline.Duplicate {
		t.Errorf("the same generation again: %s, want duplicate", got.Outcome)
	}
	if w.digest() != after {
		t.Error("a duplicate analysis changed the catalog")
	}
}

func TestAnalyzeOfAnAssetThatLeftIsStale(t *testing.T) {
	w := newWorld(t)
	in, id := w.asset("a.jpg", asset.Photo)
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.Trash(tx, in)
		return err
	})
	if st := w.text(`SELECT lifecycle_state FROM assets WHERE asset_id = ?1`, in.Asset.String()); st != "trashed" {
		t.Fatalf("setup: the Asset is %s, want trashed", st)
	}
	before := w.digest()
	got := must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: id, Extracted: extracted(id, w.now)}}))
	if got.Outcome != pipeline.Stale {
		t.Errorf("an inactive Asset: %s, want stale", got.Outcome)
	}
	if w.digest() != before {
		t.Error("the apply wrote for an inactive Asset")
	}
}

// The stack apply of the first analysis defers while another Asset of the
// Repository has not read its metadata; the last one runs the detection over
// the whole Repository (DESIGN 12, amendment 071).
func TestStackDetectionWaitsForTheLastFirstRead(t *testing.T) {
	w := newWorld(t)
	_, raw := w.asset("IMG_1.cr2", asset.Photo)
	_, jpg := w.asset("IMG_1.jpg", asset.Photo)
	items := func() int64 { return w.count(`SELECT COUNT(DISTINCT media_item_id) FROM media_item_assets`) }
	if items() != 2 {
		t.Fatalf("setup: %d media items, want 2", items())
	}

	first := must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: raw, Extracted: extracted(raw, w.now)}}))
	if !first.Stack.Deferred || first.Outcome != pipeline.Applied {
		t.Fatalf("the first analysis: %+v, want applied and deferred", first)
	}
	if items() != 2 {
		t.Errorf("the detection ran with a first read outstanding: %d media items", items())
	}
	last := must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: jpg, Extracted: extracted(jpg, w.now)}}))
	if last.Stack.Deferred {
		t.Fatalf("the last analysis deferred: %+v", last)
	}
	if items() != 1 {
		t.Errorf("the RAW and JPEG files were not merged by the last analysis: %d media items", items())
	}
}

func TestStackIsStaleForAnotherGenerationAndWithoutAPlace(t *testing.T) {
	w := newWorld(t)
	in, id := w.asset("a.jpg", asset.Photo)
	old := id
	old.Desired--
	got := must(w, db.Write[compose.StackResult](func(tx db.Tx) (compose.StackResult, error) { return compose.ApplyStack(tx, old) }))
	if got.Outcome != pipeline.Stale {
		t.Errorf("an old generation: %s, want stale", got.Outcome)
	}
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.Trash(tx, in)
		return err
	})
	got = must(w, db.Write[compose.StackResult](func(tx db.Tx) (compose.StackResult, error) { return compose.ApplyStack(tx, id) }))
	if got.Outcome != pipeline.Stale {
		t.Errorf("an Asset with no place: %s, want stale", got.Outcome)
	}
}

func TestDerivativesRecordTheArtifactsAndAcknowledge(t *testing.T) {
	w := newWorld(t)
	in, _ := w.asset("a.jpg", asset.Photo)
	id := w.identity(in, pipeline.Derivatives)
	arts := []compose.Artifact{
		{Size: pipeline.Small, Name: "small.webp", MimeType: "image/webp", Repository: w.repo},
		{Size: pipeline.Medium, Name: "medium.webp", MimeType: "image/webp", Repository: w.repo},
	}
	if got := must(w, compose.ApplyDerivatives(compose.Derivatives{Identity: id, Artifacts: arts})); got != pipeline.Applied {
		t.Fatalf("outcome %s", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM thumbnails WHERE asset_id = ?1`, in.Asset.String()); n != 2 {
		t.Errorf("%d thumbnails, want 2", n)
	}
	if s := w.state(in, pipeline.Derivatives); s != pipeline.StageApplied {
		t.Errorf("derivatives is %s", s)
	}
	stored := func() string {
		return w.text(`SELECT COALESCE(colors, '') FROM assets WHERE asset_id = ?1`, in.Asset.String())
	}
	if c := stored(); c != "" {
		t.Errorf("thumbnails with no colours wrote %q", c)
	}

	// a second request: the identical artifact is left alone, a changed one replaced
	must(w, stages.Request(pipelinestore.Request{Asset: in.Asset, Content: in.Content, Stages: []pipeline.Stage{pipeline.Derivatives},
		Version: pipeline.Version, Class: pipeline.Background}))
	id2 := w.identity(in, pipeline.Derivatives)
	created := w.count(`SELECT created_at FROM thumbnails WHERE asset_id = ?1 AND size = 'small'`, in.Asset.String())
	w.tick(time.Hour)
	arts[1].MimeType = "image/png"
	colors := asset.Colors{Average: "#102030", Top: "#405060", Bottom: "#708090"}
	must(w, compose.ApplyDerivatives(compose.Derivatives{Identity: id2, Artifacts: arts, Colors: &colors}))
	if c := stored(); c != colors.Column() {
		t.Errorf("colours = %q", c)
	}
	if g := w.count(`SELECT created_at FROM thumbnails WHERE asset_id = ?1 AND size = 'small'`, in.Asset.String()); g != created {
		t.Error("an identical thumbnail row was rewritten")
	}
	if m := w.text(`SELECT mime_type FROM thumbnails WHERE asset_id = ?1 AND size = 'medium'`, in.Asset.String()); m != "image/png" {
		t.Errorf("the changed artifact was not replaced: %q", m)
	}
}

func TestDerivativesStaleDoesNotAcknowledge(t *testing.T) {
	w := newWorld(t)
	in, _ := w.asset("a.jpg", asset.Photo)
	id := w.identity(in, pipeline.Derivatives)
	id.Desired++
	before := w.digest()
	got := must(w, compose.ApplyDerivatives(compose.Derivatives{Identity: id, Artifacts: []compose.Artifact{
		{Size: pipeline.Small, Name: "small.webp", MimeType: "image/webp", Repository: w.repo}}}))
	if got != pipeline.Stale {
		t.Errorf("outcome %s, want stale", got)
	}
	if w.digest() != before {
		t.Error("a stale derivatives result changed the catalog: marking it applied would let the enrichment run without its thumbnail")
	}
	if _, err := writeErr(w, compose.ApplyDerivatives(compose.Derivatives{Identity: w.identity(in, pipeline.Derivatives),
		Artifacts: []compose.Artifact{{Size: "huge", Name: "x", MimeType: "image/webp", Repository: w.repo}}})); !errors.Is(err, compose.ErrInvalid) {
		t.Errorf("an artifact of an unknown size: %v, want ErrInvalid", err)
	}
	// the artifact is refused after the fence (legacy catalog_handlers.go:357-362):
	// a stale result with an invalid artifact is stale
	if got, err := writeErr(w, compose.ApplyDerivatives(compose.Derivatives{Identity: id,
		Artifacts: []compose.Artifact{{Size: "huge", Name: "x", MimeType: "image/webp", Repository: w.repo}}})); err != nil || got != pipeline.Stale {
		t.Errorf("a stale result with an invalid artifact: %s, %v, want stale", got, err)
	}
}

func TestTranscodedAcknowledges(t *testing.T) {
	w := newWorld(t)
	in, _ := w.asset("v.mp4", asset.Video)
	id := w.identity(in, pipeline.Transcode)
	stale := id
	stale.Desired++
	if got := must(w, compose.Transcoded(stale)); got != pipeline.Stale {
		t.Errorf("another generation: %s", got)
	}
	if got := must(w, compose.Transcoded(id)); got != pipeline.Applied {
		t.Errorf("outcome %s", got)
	}
	if got := must(w, compose.Transcoded(id)); got != pipeline.Duplicate {
		t.Errorf("the same again: %s, want duplicate", got)
	}
	if s := w.state(in, pipeline.Transcode); s != pipeline.StageApplied {
		t.Errorf("transcode is %s", s)
	}
}

func TestEnrichmentWritesEveryPartAndAcknowledges(t *testing.T) {
	w := newWorld(t)
	in, _ := w.asset("a.jpg", asset.Photo)
	id := w.identity(in, pipeline.Enrich)
	tags := []search.AITag{{Name: "Dog", Confidence: 0.9, Source: "zeroshot", Category: "animal"}, {Name: "dog", Confidence: 0.5, Source: "zeroshot"}}
	got := must(w, compose.Enrich(compose.Enrichment{
		Identity: id,
		PHash:    &compose.Embedding{Type: search.EmbeddingPHash, Model: "dct-phash-v1", Vector: make([]float32, 64), Primary: true},
		Tags:     &tags,
		OCR: &compose.OCR{Model: "ocr-1", Regions: []search.Region{
			{Text: "hello", Confidence: 0.8, Polygon: [][2]float32{{0, 0}, {10, 0}, {10, 5}, {0, 5}}}}},
	}))
	if got != pipeline.Applied {
		t.Fatalf("outcome %s", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM embeddings WHERE asset_id = ?1 AND embedding_type = 'phash'`, in.Asset.String()); n != 1 {
		t.Errorf("%d phash vectors, want 1", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM asset_tags at JOIN tags t ON t.tag_id = at.tag_id WHERE at.asset_id = ?1 AND t.tag_name = 'Dog' AND at.source = 'zeroshot'`, in.Asset.String()); n != 1 {
		t.Errorf("%d zeroshot tags named Dog, want 1 (the repeat is the less confident one)", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM ocr_text_items WHERE asset_id = ?1`, in.Asset.String()); n != 1 {
		t.Errorf("%d OCR items, want 1", n)
	}
	if s := w.state(in, pipeline.Enrich); s != pipeline.StageApplied {
		t.Errorf("enrich is %s", s)
	}

	// a second generation replaces the generated tags and keeps the user's
	w.run(func(tx db.Tx) error {
		_, err := (assetstore.Tags{}).AddManual(tx, in.Asset, "mine")
		return err
	})
	must(w, stages.Request(pipelinestore.Request{Asset: in.Asset, Content: in.Content, Stages: []pipeline.Stage{pipeline.Enrich},
		Version: pipeline.Version, Class: pipeline.Background}))
	none := []search.AITag{}
	must(w, compose.Enrich(compose.Enrichment{Identity: w.identity(in, pipeline.Enrich), Tags: &none}))
	if n := w.count(`SELECT COUNT(*) FROM asset_tags WHERE asset_id = ?1 AND source = 'zeroshot'`, in.Asset.String()); n != 0 {
		t.Errorf("%d generated tags survived an empty result", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM asset_tags WHERE asset_id = ?1 AND source = 'user'`, in.Asset.String()); n != 1 {
		t.Errorf("%d user tags, want 1", n)
	}
}

// The species part re-reads the bio-album membership in its own transaction
// (amendment 459): an Asset that left its last bio album after the run read it
// keeps no predictions, whatever the run computed.
func TestEnrichmentSpeciesReadsTheMembershipInItsTransaction(t *testing.T) {
	w := newWorld(t)
	member, _ := w.asset("in.jpg", asset.Photo)
	loose, _ := w.asset("out.jpg", asset.Photo)
	w.bio("birds", member.Asset)
	preds := []species.Prediction{{Label: "robin", Score: 0.9}}

	for _, tc := range []struct {
		name string
		in   func() (pipeline.Outcome, compose.Identity)
		want int64
	}{
		{"in a bio album", func() (pipeline.Outcome, compose.Identity) {
			id := w.identity(member, pipeline.Enrich)
			return must(w, compose.Enrich(compose.Enrichment{Identity: id, Species: &preds})), id
		}, 1},
		{"in no bio album", func() (pipeline.Outcome, compose.Identity) {
			id := w.identity(loose, pipeline.Enrich)
			return must(w, compose.Enrich(compose.Enrichment{Identity: id, Species: &preds})), id
		}, 0},
	} {
		out, id := tc.in()
		if out != pipeline.Applied {
			t.Fatalf("%s: outcome %s", tc.name, out)
		}
		if n := w.count(`SELECT COUNT(*) FROM species_predictions WHERE asset_id = ?1`, id.Asset.String()); n != tc.want {
			t.Errorf("%s: %d predictions, want %d", tc.name, n, tc.want)
		}
	}

	// an empty species part clears and reads no membership
	must(w, stages.Request(pipelinestore.Request{Asset: member.Asset, Content: member.Content, Stages: []pipeline.Stage{pipeline.Enrich},
		Version: pipeline.Version, Class: pipeline.Background}))
	empty := []species.Prediction{}
	must(w, compose.Enrich(compose.Enrichment{Identity: w.identity(member, pipeline.Enrich), Species: &empty}))
	if n := w.count(`SELECT COUNT(*) FROM species_predictions WHERE asset_id = ?1`, member.Asset.String()); n != 0 {
		t.Errorf("%d predictions after an empty species part", n)
	}
}

func TestEnrichmentStaleAndDuplicateWriteNothing(t *testing.T) {
	w := newWorld(t)
	in, _ := w.asset("a.jpg", asset.Photo)
	id := w.identity(in, pipeline.Enrich)
	emb := &compose.Embedding{Type: search.EmbeddingPHash, Model: "m", Vector: make([]float32, 64), Primary: true}
	before := w.digest()
	stale := id
	stale.Desired++
	if got := must(w, compose.Enrich(compose.Enrichment{Identity: stale, PHash: emb})); got != pipeline.Stale {
		t.Errorf("another generation: %s", got)
	}
	if w.digest() != before {
		t.Error("a stale enrichment changed the catalog")
	}
	must(w, compose.Enrich(compose.Enrichment{Identity: id, PHash: emb}))
	after := w.digest()
	if got := must(w, compose.Enrich(compose.Enrichment{Identity: id, PHash: &compose.Embedding{Type: search.EmbeddingPHash, Model: "other", Vector: make([]float32, 64)}})); got != pipeline.Duplicate {
		t.Errorf("the same generation again: %s", got)
	}
	if w.digest() != after {
		t.Error("a duplicate enrichment changed the catalog")
	}
}

func TestLocateReadsTheSourceOfTheDelivery(t *testing.T) {
	w := newWorld(t)
	in, id := w.asset("a.jpg", asset.Photo)
	l := view(w, compose.Locate(owner.System(), id))
	if l.Asset != in.Asset || l.Type != asset.Photo || l.Size != 1000 || len(l.Places) != 1 || l.Places[0].Path != "a.jpg" || l.Places[0].Repository.ID != w.repo {
		t.Errorf("located %+v", l)
	}
	other := id
	other.Fence = in.Entry
	if _, err := catalogReadErr(w, compose.Locate(owner.System(), other)); !errors.Is(err, compose.ErrStale) {
		t.Errorf("another source: %v, want ErrStale", err)
	}
	if _, err := catalogReadErr(w, compose.Locate(owner.Of(w.alice), id)); !errors.Is(err, compose.ErrInvalid) {
		t.Errorf("a request scope: %v, want ErrInvalid", err)
	}
}

func TestThumbnailReadsTheArtifactAndNamesWhatIsMissing(t *testing.T) {
	w := newWorld(t)
	in, _ := w.asset("a.jpg", asset.Photo)
	id := w.identity(in, pipeline.Derivatives)
	if _, err := catalogReadErr(w, compose.Thumbnail(id, pipeline.Medium)); !errors.Is(err, compose.ErrNotReady) {
		t.Errorf("before the stage: %v, want ErrNotReady", err)
	}
	must(w, compose.ApplyDerivatives(compose.Derivatives{Identity: id, Artifacts: []compose.Artifact{
		{Size: pipeline.Medium, Name: "medium.webp", MimeType: "image/webp", Repository: w.repo}}}))
	d := view(w, compose.Thumbnail(id, pipeline.Medium))
	if d.Thumbnail.Name != "medium.webp" || d.Repository.ID != w.repo {
		t.Errorf("thumbnail %+v", d)
	}
	other := id
	other.Fence = in.Entry
	if _, err := catalogReadErr(w, compose.Thumbnail(other, pipeline.Medium)); !errors.Is(err, compose.ErrStale) {
		t.Errorf("another source: %v, want ErrStale", err)
	}
}
