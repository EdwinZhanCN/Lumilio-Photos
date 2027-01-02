package ops_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	"lumilio.dev/server/internal/native/vips"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	"lumilio.dev/server/internal/pipeline/ops"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	placestore "lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/settings"
	settingsstore "lumilio.dev/server/internal/settings/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
)

// admittedWorld is a world whose handles a real Coordinator admits.
func admittedWorld(t *testing.T) (*world, *access.Coordinator) {
	t.Helper()
	var coord *access.Coordinator
	w := newWorldOn(t, []repofstest.Option{func(e *repofs.Env) {
		coord = access.New(clock.NewFake(baseNow))
		e.Admit = coord
	}})
	return w, coord
}

// readsAs makes every Repository row the delivery's places and derivatives
// were read from read as state.
func (w *world) readsAs(state storage.ReachState) {
	for i := range w.cat.src.Places {
		w.cat.src.Places[i].Repository.Reachability = state
	}
	for size, d := range w.cat.derived {
		d.Repository.Reachability = state
		w.cat.derived[size] = d
	}
}

// stageSource is a source each stage reads from the Repository: a photo for
// the analysis, the derivatives and the enrichment (with the derivatives it
// loads), a video for the transcode.
func stageSource(t *testing.T, w *world, stage pipeline.Stage) compose.Identity {
	t.Helper()
	if stage == pipeline.Transcode {
		return w.put("clip-a.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	}
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	if stage == pipeline.Enrich {
		w.withDerivatives(t)
	}
	return i
}

// wroteNothing is whether no stage result was committed.
func (w *world) wroteNothing() bool {
	return len(w.cat.analysed)+len(w.cat.derivedOut)+len(w.cat.transcoded)+len(w.cat.enriched)+len(w.cat.unread) == 0
}

// busySnooze is the BusySnooze budget (legacy: ingest/queue/repository_busy.go:16).
const busySnooze = 5 * time.Second

var allStages = []pipeline.Stage{pipeline.Analyze, pipeline.Derivatives, pipeline.Transcode, pipeline.Enrich}

// A delivery on a Repository whose row does not admit a handle answers as the
// old guardAssetExecution answered OpenContext's refusal (DESIGN 11, amendment
// 529; repository-reachability handle-open; legacy: app/pipeline_failure.go:39-48,
// storage/repository_fs.go:176-185): a row in maintenance is busy, a snooze of
// the BusySnooze budget with no failure; any other state, and a place made from
// no row, is unavailable, a failure of the Asset's stage recorded in the
// catalog (asset-pipeline-stage E3), and the delivery completes. Nothing is
// read or written in the tree.
func TestADeliveryOnARepositoryThatIsNotActiveAnswersAsTheOldOpen(t *testing.T) {
	for _, stage := range allStages {
		for _, tc := range []struct {
			row  storage.ReachState
			busy bool
		}{
			{storage.ReachMaintenance, true},
			{storage.ReachOffline, false},
			{storage.ReachIdentityError, false},
			{storage.ReachRecoveryRequired, false},
			{"", false},
		} {
			t.Run(string(stage)+"/"+string(tc.row), func(t *testing.T) {
				w, _ := admittedWorld(t)
				i := stageSource(t, w, stage)
				w.readsAs(tc.row)
				got := w.deliver(stage, i)
				if !w.wroteNothing() {
					t.Fatalf("a refused handle committed a result: %+v", w.cat)
				}
				if tc.busy {
					if got != work.Snooze(busySnooze) || len(w.cat.failed) != 0 {
						t.Fatalf("%v, failures %+v: want the busy snooze and no failure", got, w.cat.failed)
					}
					return
				}
				if got != work.Done() || len(w.cat.failed) != 1 || w.cat.failed[0].Unsupported || w.cat.failed[0].Stage != stage {
					t.Fatalf("%v, failures %+v: want one recorded failure of the stage", got, w.cat.failed)
				}
			})
		}
	}
}

// A barrier on the Repository refuses the handle before the row's reachability
// is looked at, so the delivery is busy whatever its row reads, an offline one
// included (amendment 529: admission first, as OpenContext's AdmitHandle came
// before its reachabilityAdmitsHandle). Once the barrier leaves without a
// commit, an active row is admitted again.
func TestADeliveryUnderABarrierIsBusyWhateverTheRowReads(t *testing.T) {
	for _, stage := range allStages {
		for _, row := range []storage.ReachState{storage.ReachActive, storage.ReachOffline, storage.ReachIdentityError, storage.ReachMaintenance, ""} {
			t.Run(string(stage)+"/"+string(row), func(t *testing.T) {
				w, coord := admittedWorld(t)
				i := stageSource(t, w, stage)
				w.readsAs(row)
				b := coord.Enter(w.fx.Repo.ID)
				got := w.deliver(stage, i)
				b.Leave()
				if got != work.Snooze(busySnooze) || len(w.cat.failed) != 0 || !w.wroteNothing() {
					t.Fatalf("%v, failures %+v: want the busy snooze, no failure, nothing written", got, w.cat.failed)
				}
				if row != storage.ReachActive {
					return
				}
				if got := w.deliver(stage, i); got != work.Done() || len(w.cat.failed) != 0 || w.wroteNothing() {
					t.Fatalf("after the barrier: %v, failures %+v", got, w.cat.failed)
				}
			})
		}
	}
}

// liveRows is the fake catalog with the delivery's source read through the
// production adapter over a real catalog (amendment 533), so the stamp is
// access.View's.
type liveRows struct {
	*fakeCatalog
	live ops.Catalog
	// afterLocate runs once after the first source read; afterThumbnail once
	// after the first derivative read.
	afterLocate    func()
	afterThumbnail func()
}

func (c *liveRows) Locate(st access.Stamper, dl wait.Deadline, i compose.Identity) (access.Stamped[compose.Located], error) {
	got, err := c.live.Locate(st, dl, i)
	if c.afterLocate != nil {
		c.afterLocate()
		c.afterLocate = nil
	}
	return got, err
}

func (c *liveRows) Thumbnail(st access.Stamper, dl wait.Deadline, i compose.Identity, size pipeline.ThumbnailSize) (access.Stamped[compose.Derived], error) {
	got, err := c.live.Thumbnail(st, dl, i, size)
	if c.afterThumbnail != nil {
		c.afterThumbnail()
		c.afterThumbnail = nil
	}
	return got, err
}

// liveWorld is an admitted world whose source is an Asset of a judge fixture
// in a real catalog whose Repository row is the fixture's, read through
// ops.NewCatalog with the Coordinator's Stamper.
type liveWorld struct {
	*world
	coord *access.Coordinator
	db    *catalogtest.DB
	rows  *liveRows
	id    compose.Identity
}

// liveSource is the file a liveWorld's Asset is: its name in the tree (the
// entry's path), the judge fixture it holds, and the Asset's type. The
// catalog fixture gives the Asset the MIME type of its type.
type liveSource struct {
	name, fixture string
	typ           asset.Type
}

var (
	livePhoto = liveSource{"photo-a.jpg", "photo-a.jpg", asset.Photo}
	liveVideo = liveSource{"clip-a.mp4", "clip-a.mp4", asset.Video}
	liveAudio = liveSource{"track-03.mp3", "track-03.mp3", asset.Audio}
)

func newLiveWorld(t *testing.T, src liveSource) *liveWorld {
	t.Helper()
	w, coord := admittedWorld(t)
	data := fixture(t, src.fixture)
	w.fx.Write(t, src.name, string(data), 0o644)

	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, pipelinestore.Schema, placestore.Schema, settingsstore.Schema)
	d.SetNow(baseNow)
	reg, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	if err != nil {
		t.Fatal(err)
	}
	l, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: w.fx.Repo.Location, Name: "Default", Path: filepath.Dir(w.fx.Dir)}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: w.fx.Repo.ID, Name: "primary", Path: w.fx.Dir, Location: l.Location.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"},
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatal(err)
	}
	in, err := catalogtest.Write(t, d, bind(assetstoretest.Insert, assetstoretest.Fixture{
		Owner: reg.User.ID, Repository: w.fx.Repo.ID, Name: src.name, Type: src.typ, Size: int64(len(data)),
	}))
	if err != nil {
		t.Fatal(err)
	}
	rows := &liveRows{fakeCatalog: w.cat, live: ops.NewCatalog(d.Reader(), nil)}
	w.cfg.Catalog = rows
	w.cfg.Stamper = coord.Stamper()
	w.svc = ops.New(w.cfg)
	return &liveWorld{world: w, coord: coord, db: d, rows: rows,
		id: compose.Identity{Asset: in.Asset, Fence: in.Content, Version: pipeline.Version, Desired: 1}}
}

// withLiveDerivatives publishes the small and the medium derivative of the
// live Asset and writes their rows, which the enrichment reads through the
// production adapter.
func (l *liveWorld) withLiveDerivatives() {
	l.t.Helper()
	src := fixture(l.t, "photo-a.jpg")
	for _, size := range []pipeline.ThumbnailSize{pipeline.Small, pipeline.Medium} {
		data, err := vips.Thumbnail(src, size.MaxEdge(), size.MaxEdge())
		if err != nil {
			l.t.Fatal(err)
		}
		art := repofs.ArtifactID{SourceFence: l.id.Fence.String(), Stage: "derivatives", PipelineVersion: pipeline.Version, Name: size.FileName()}
		if _, err := l.fx.Gen.Artifacts.Publish(l.fx.Repo, art, data); err != nil {
			l.t.Fatal(err)
		}
		if _, err := catalogtest.Write(l.t, l.db, pipelinestore.Thumbnails{}.Write(pipelinestore.Thumbnail{
			Asset: l.id.Asset, Size: size, Fence: l.id.Fence, Version: pipeline.Version, Name: size.FileName(),
			MimeType: "image/webp", Repository: l.fx.Repo.ID,
		})); err != nil {
			l.t.Fatal(err)
		}
	}
}

// commitBarrier is a committed path or identity change of the Repository: a
// handle stamped before it is refused from now on (INV-52).
func (l *liveWorld) commitBarrier() {
	l.t.Helper()
	b := l.coord.Enter(l.fx.Repo.ID)
	defer b.Leave()
	if err := b.Commit(); err != nil {
		l.t.Fatal(err)
	}
}

// A delivery after a committed barrier on its Repository is admitted: its
// source is read through access.View with the generation's Stamper, so the
// handle carries the sequence read before the row (DESIGN 11, amendment 530).
// A zero Cutover is older than the commit and refused busy for good; a source
// stamped before the commit is refused busy once, and the next delivery reads
// it again and is admitted.
func TestADeliveryAfterACommittedBarrierIsAdmitted(t *testing.T) {
	t.Run("after the commit", func(t *testing.T) {
		l := newLiveWorld(t, livePhoto)
		l.commitBarrier()
		if got := l.deliver(pipeline.Analyze, l.id); got != work.Done() || len(l.cat.analysed) != 1 || len(l.cat.failed) != 0 {
			t.Fatalf("%v, failures %+v", got, l.cat.failed)
		}
	})
	t.Run("with the zero stamper", func(t *testing.T) {
		l := newLiveWorld(t, livePhoto)
		l.commitBarrier()
		l.cfg.Stamper = access.Stamper{}
		l.svc = ops.New(l.cfg)
		if got := l.deliver(pipeline.Analyze, l.id); got != work.Snooze(busySnooze) || !l.wroteNothing() || len(l.cat.failed) != 0 {
			t.Fatalf("a zero Cutover after a commit: %v, failures %+v", got, l.cat.failed)
		}
	})
	// the enrichment's derivatives are read through access.View too
	t.Run("enrich after the commit", func(t *testing.T) {
		l := newLiveWorld(t, livePhoto)
		l.withLiveDerivatives()
		l.commitBarrier()
		if got := l.deliver(pipeline.Enrich, l.id); got != work.Done() || len(l.cat.enriched) != 1 || l.cat.enriched[0].PHash == nil || len(l.cat.failed) != 0 {
			t.Fatalf("%v, enriched %+v, failures %+v", got, l.cat.enriched, l.cat.failed)
		}
	})
	t.Run("stamped before the commit", func(t *testing.T) {
		l := newLiveWorld(t, livePhoto)
		l.rows.afterLocate = l.commitBarrier
		if got := l.deliver(pipeline.Analyze, l.id); got != work.Snooze(busySnooze) || !l.wroteNothing() || len(l.cat.failed) != 0 {
			t.Fatalf("a source stamped before the commit: %v, failures %+v", got, l.cat.failed)
		}
		if got := l.deliver(pipeline.Analyze, l.id); got != work.Done() || len(l.cat.analysed) != 1 {
			t.Fatalf("the next delivery: %v, failures %+v", got, l.cat.failed)
		}
	})
}

// The handle's reachability is the stored column the source read found
// (amendment 529): a row the catalog put in maintenance is busy, a row a
// maintenance left offline is a recorded failure, through the production read.
func TestADeliveryReadsTheStoredReachability(t *testing.T) {
	l := newLiveWorld(t, livePhoto)
	if _, err := catalogtest.Write(t, l.db, storagestore.Repositories{}.BeginMaintenance(l.fx.Repo.ID)); err != nil {
		t.Fatal(err)
	}
	if got := l.deliver(pipeline.Analyze, l.id); got != work.Snooze(busySnooze) || len(l.cat.failed) != 0 || !l.wroteNothing() {
		t.Fatalf("a row in maintenance: %v, failures %+v", got, l.cat.failed)
	}
	if _, err := catalogtest.Write(t, l.db, storagestore.Repositories{}.EndMaintenance(l.fx.Repo.ID, storage.ReachOffline, storagestore.EndByCommand)); err != nil {
		t.Fatal(err)
	}
	if got := l.deliver(pipeline.Analyze, l.id); got != work.Done() || len(l.cat.failed) != 1 || !l.wroteNothing() {
		t.Fatalf("an offline row: %v, failures %+v", got, l.cat.failed)
	}
}

// bind is a fixture function of a transaction with its value (the fixture seam
// of asset-core): this test names no transaction and writes no body (rule
// tx-capability).
func bind[Tx, V, R any](f func(Tx, V) (R, error), v V) func(Tx) (R, error) {
	return func(tx Tx) (R, error) { return f(tx, v) }
}

// elsewhere is place p as the entry n of another Repository, n+1, whose row
// reads state: a handle on it is refused before its tree is opened.
func elsewhere(p compose.Place, n uint64, state storage.ReachState) compose.Place {
	p.Entry = id.Nth(n)
	p.Repository.ID = id.Nth(n + 1)
	p.Repository.Reachability = state
	return p
}

// sourceStages are the stages that read the original itself.
var sourceStages = []pipeline.Stage{pipeline.Analyze, pipeline.Derivatives, pipeline.Transcode}

// A stage reads the original at the first of the Asset's places that opens, in
// the order the catalog read them: a place whose handle is refused, or whose
// file does not open, is passed over for the next (legacy:
// processors/asset_source.go:62, storage/locations/resolver.go:77-110
// OpenAsset). What is written is the second place's.
func TestAStageReadsTheFirstPlaceThatOpens(t *testing.T) {
	for _, stage := range sourceStages {
		for _, tc := range []struct {
			name    string
			state   storage.ReachState
			barrier bool
			missing bool
		}{
			{name: "offline", state: storage.ReachOffline},
			{name: "maintenance", state: storage.ReachMaintenance},
			{name: "barriered", state: storage.ReachActive, barrier: true},
			{name: "missing file", missing: true},
		} {
			t.Run(string(stage)+"/"+tc.name, func(t *testing.T) {
				w, coord := admittedWorld(t)
				i := stageSource(t, w, stage)
				second := w.cat.src.Places[0]
				first := elsewhere(second, 1100, tc.state)
				if tc.missing {
					first = second
					first.Entry = id.Nth(1100)
					first.Path = "gone/" + second.Path
				}
				w.cat.src.Places = []compose.Place{first, second}
				if tc.barrier {
					b := coord.Enter(first.Repository.ID)
					defer b.Leave()
				}
				if got := w.deliver(stage, i); got != work.Done() || len(w.cat.failed) != 0 || w.wroteNothing() {
					t.Fatalf("%v, failures %+v: want the second place read", got, w.cat.failed)
				}
			})
		}
	}
}

// When no place opens, the answer is every refusal joined: a busy one among
// them (a row in maintenance, a barrier) snoozes the delivery with no failure,
// as the old guardAssetExecution found storage.ErrRepositoryBusy in the joined
// error (legacy: app/pipeline_failure.go:43); otherwise the stage fails E3.
func TestAStageWhoseEveryPlaceIsRefusedAnswersForThemAll(t *testing.T) {
	for _, stage := range sourceStages {
		for _, tc := range []struct {
			name    string
			first   storage.ReachState
			second  storage.ReachState
			barrier bool
			busy    bool
		}{
			{name: "all offline", first: storage.ReachOffline, second: storage.ReachIdentityError},
			{name: "busy last", first: storage.ReachOffline, second: storage.ReachMaintenance, busy: true},
			{name: "busy first", first: storage.ReachMaintenance, second: storage.ReachOffline, busy: true},
			{name: "barrier last", first: storage.ReachOffline, second: storage.ReachActive, barrier: true, busy: true},
		} {
			t.Run(string(stage)+"/"+tc.name, func(t *testing.T) {
				w, coord := admittedWorld(t)
				i := stageSource(t, w, stage)
				p := w.cat.src.Places[0]
				w.cat.src.Places = []compose.Place{elsewhere(p, 1100, tc.first), elsewhere(p, 1200, tc.second)}
				if tc.barrier {
					b := coord.Enter(id.Nth(1201))
					defer b.Leave()
				}
				got := w.deliver(stage, i)
				if !w.wroteNothing() {
					t.Fatalf("no place opened, yet a result was committed: %+v", w.cat)
				}
				if tc.busy {
					if got != work.Snooze(busySnooze) || len(w.cat.failed) != 0 {
						t.Fatalf("%v, failures %+v: want the busy snooze and no failure", got, w.cat.failed)
					}
					return
				}
				if got != work.Done() || len(w.cat.failed) != 1 || w.cat.failed[0].Stage != stage {
					t.Fatalf("%v, failures %+v: want one recorded failure of the stage", got, w.cat.failed)
				}
			})
		}
	}
}

// A place that opens but is not the size of its content ends the search: K4,
// whatever the next place holds (legacy: processors/asset_source.go:91-94, the
// first opened file is the one compared).
func TestAPlaceNotTheSizeOfItsContentEndsTheSearch(t *testing.T) {
	for _, stage := range []pipeline.Stage{pipeline.Analyze, pipeline.Derivatives} {
		t.Run(string(stage), func(t *testing.T) {
			w, _ := admittedWorld(t)
			i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
			whole := w.cat.src.Places[0]
			short := whole
			short.Entry, short.Path = id.Nth(1100), "a-short.jpg"
			w.fx.Write(t, short.Path, string(w.fixtureBytes[:len(w.fixtureBytes)/2]), 0o644)
			w.cat.src.Places = []compose.Place{short, whole}
			got := w.deliver(stage, i)
			if len(w.cat.failed)+len(w.cat.analysed)+len(w.cat.derivedOut) != 0 {
				t.Fatalf("%v: the second place was read: %+v", got, w.cat)
			}
			if stage == pipeline.Analyze {
				if got != work.Done() || len(w.cat.unread) != 1 {
					t.Fatalf("%v, acknowledged %v: want K4's acknowledgement", got, w.cat.unread)
				}
				return
			}
			if got != work.Snooze(30*time.Second) {
				t.Fatalf("%v: want the DeriverIdle snooze", got)
			}
		})
	}
}

// expiring is the fake catalog whose source read outlasts the budget of the
// delivery.
type expiring struct {
	*fakeCatalog
	clk *clock.Fake
}

func (c expiring) Locate(st access.Stamper, dl wait.Deadline, i compose.Identity) (access.Stamped[compose.Located], error) {
	c.clk.Advance(24 * time.Hour)
	return c.fakeCatalog.Locate(st, dl, i)
}

// A delivery whose deadline ended is retried before a busy refusal is read:
// the old guardAssetExecution returned on ctx.Err() before it snoozed a busy
// Repository (legacy: app/pipeline_failure.go:37-45).
func TestADeliveryPastItsDeadlineIsRetriedThoughTheRepositoryIsBusy(t *testing.T) {
	w := newWorld(t)
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.readsAs(storage.ReachMaintenance)
	w.cfg.Catalog = expiring{fakeCatalog: w.cat, clk: w.clk}
	w.svc = ops.New(w.cfg)
	if got := w.deliver(pipeline.Analyze, i); !isRetry(got) || len(w.cat.failed) != 0 || !w.wroteNothing() {
		t.Fatalf("%+v, failures %+v: want work.Retry", got, w.cat.failed)
	}
}

// withFaces is the live photo with its derivatives and face recognition on,
// the node finding one face.
func (l *liveWorld) withFaces() {
	l.withLiveDerivatives()
	l.cat.ml = settings.ML{FaceEnabled: true}
	l.lum.faces = lumen.Faces{Model: lumen.ModelRef{ID: "scrfd"}, Space: "arcface", Faces: []lumen.Face{
		{Box: lumen.Box{X: 10, Y: 20, Width: 30, Height: 40}, Confidence: 0.9, Embedding: []float32{1, 2}},
	}}
}

// withWebVideo is the live video with its web version published under its
// own fence and the video's semantic enrichment on.
func (l *liveWorld) withWebVideo() {
	l.t.Helper()
	art := repofs.ArtifactID{SourceFence: l.id.Fence.String(), Stage: "transcode", PipelineVersion: pipeline.Version, Name: "web.mp4"}
	if _, err := l.fx.Gen.Artifacts.Publish(l.fx.Repo, art, l.longClip(l.t)); err != nil {
		l.t.Fatal(err)
	}
	l.cat.ml = settings.ML{SemanticEnabled: true, VideoSemanticEnabled: true, VideoMaxFrames: 3}
	l.lum.embed = lumen.Embedding{Vector: []float32{1}, Space: "siglip"}
}

// facesDone is whether the enrichment committed one face whose crop is in the
// tree (read from the disk: a zero Cutover is refused after the commit).
func facesDone(l *liveWorld) bool {
	if len(l.cat.enriched) != 1 || l.cat.enriched[0].Faces == nil || len(l.cat.enriched[0].Faces.Faces) != 1 {
		return false
	}
	c := l.cat.enriched[0].Faces.Faces[0].Crop
	p, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: c.Fence, Stage: "faces", PipelineVersion: c.Version, Name: c.Name})
	if err != nil {
		return false
	}
	name, err := p.Local()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(l.fx.Dir, filepath.FromSlash(name)))
	return err == nil
}

// Every handle on the Asset's Repository a stage opens carries the stamp of
// the read that found the row (DESIGN 11, amendment 530): after a committed
// barrier each is admitted; read before the commit each is refused busy once,
// and the next delivery reads the row again and is admitted. The derivatives'
// and the transcode's source, the face crops and the web video the video
// enrichment samples are each opened under Locate's stamp.
func TestEveryStageOpensItsSourceUnderTheStampOfItsRead(t *testing.T) {
	for _, tc := range []struct {
		name  string
		src   liveSource
		stage pipeline.Stage
		setup func(l *liveWorld)
		done  func(l *liveWorld) bool
	}{
		{"derivatives of a photo", livePhoto, pipeline.Derivatives, nil, func(l *liveWorld) bool { return len(l.cat.derivedOut) == 1 }},
		{"transcode of a video", liveVideo, pipeline.Transcode, nil, func(l *liveWorld) bool { return len(l.cat.transcoded) == 1 }},
		{"transcode of an audio", liveAudio, pipeline.Transcode, nil, func(l *liveWorld) bool { return len(l.cat.transcoded) == 1 }},
		{"faces", livePhoto, pipeline.Enrich, (*liveWorld).withFaces, facesDone},
		{"video enrichment", liveVideo, pipeline.Enrich, (*liveWorld).withWebVideo, func(l *liveWorld) bool {
			return len(l.cat.enriched) == 1 && l.cat.enriched[0].Frames != nil && len(l.cat.enriched[0].Frames.Frames) > 0
		}},
	} {
		live := func(t *testing.T) *liveWorld {
			l := newLiveWorld(t, tc.src)
			if tc.setup != nil {
				tc.setup(l)
			}
			return l
		}
		t.Run(tc.name+"/after the commit", func(t *testing.T) {
			l := live(t)
			l.commitBarrier()
			if got := l.deliver(tc.stage, l.id); got != work.Done() || len(l.cat.failed) != 0 || !tc.done(l) {
				t.Fatalf("%v, failures %+v, wrote %+v", got, l.cat.failed, l.cat)
			}
		})
		t.Run(tc.name+"/stamped before the commit", func(t *testing.T) {
			l := live(t)
			l.rows.afterLocate = l.commitBarrier
			if got := l.deliver(tc.stage, l.id); got != work.Snooze(busySnooze) || !l.wroteNothing() || len(l.cat.failed) != 0 {
				t.Fatalf("a source stamped before the commit: %v, failures %+v", got, l.cat.failed)
			}
			if got := l.deliver(tc.stage, l.id); got != work.Done() || len(l.cat.failed) != 0 || !tc.done(l) {
				t.Fatalf("the next delivery: %v, failures %+v", got, l.cat.failed)
			}
		})
	}
}

// An enrichment reads each derivative under the stamp of the read that found
// the derivative's row, not Locate's (DESIGN 11, amendment 530): a commit
// after Locate and before the derivative read refuses nothing; a commit after
// the derivative read refuses its open busy, with nothing written and no
// failure.
func TestAnEnrichmentOpensItsDerivativesUnderTheirOwnStamp(t *testing.T) {
	t.Run("the source stamped before the commit", func(t *testing.T) {
		l := newLiveWorld(t, livePhoto)
		l.withLiveDerivatives()
		l.rows.afterLocate = l.commitBarrier
		if got := l.deliver(pipeline.Enrich, l.id); got != work.Done() || len(l.cat.enriched) != 1 || l.cat.enriched[0].PHash == nil || len(l.cat.failed) != 0 {
			t.Fatalf("%v, enriched %+v, failures %+v", got, l.cat.enriched, l.cat.failed)
		}
	})
	t.Run("the derivative stamped before the commit", func(t *testing.T) {
		l := newLiveWorld(t, livePhoto)
		l.withLiveDerivatives()
		l.rows.afterThumbnail = l.commitBarrier
		if got := l.deliver(pipeline.Enrich, l.id); got != work.Snooze(busySnooze) || !l.wroteNothing() || len(l.cat.failed) != 0 {
			t.Fatalf("%v, failures %+v: want the busy snooze", got, l.cat.failed)
		}
	})
}

// An enrichment is asked for only while the nodes offer all that is turned on
// for its Asset, and without anybody's doing once they do.
func TestTheDeriverHoldsAnEnrichmentUntilNodesOfferAllOfIt(t *testing.T) {
	for _, src := range []liveSource{livePhoto, liveVideo} {
		l := newLiveWorld(t, src)
		if _, err := catalogtest.Write(t, l.db, pipelinestore.Stages{}.Request(pipelinestore.Request{
			Asset: l.id.Asset, Content: l.id.Fence, Version: pipeline.Version, Class: pipeline.Background, Stages: []pipeline.Stage{pipeline.Enrich},
		})); err != nil {
			t.Fatal(err)
		}
		turn := func(p settings.MLPatch) {
			if _, err := catalogtest.Write(t, l.db, settingsstore.Settings{}.Update(owner.System(), 1, settings.Patch{ML: &p}, nil)); err != nil {
				t.Fatal(err)
			}
		}
		due := func() int {
			plan, err := catalogtest.Read(t, l.db, l.svc.Sources()[0].Read(baseNow.Add(time.Second)))
			if err != nil {
				t.Fatal(err)
			}
			return len(plan.Due)
		}
		on, off := true, false
		turn(settings.MLPatch{SemanticEnabled: &on, VideoSemanticEnabled: &on, OCREnabled: &on})
		// A node whose models become ready one after the other.
		ocr := 0 // only photos have their text read
		if src.typ == asset.Video {
			ocr = 1
		}
		for _, step := range []struct {
			away []string
			want int
		}{{lumen.Tasks, 0}, {[]string{lumen.TaskSemanticImageEmbed}, 0}, {[]string{lumen.TaskOCR}, ocr}, {nil, 1}} {
			l.lum.away = step.away
			if got := due(); got != step.want {
				t.Errorf("%s without %v: %d due, want %d", src.typ, step.away, got, step.want)
			}
		}
		l.lum.away = lumen.Tasks
		turn(settings.MLPatch{SemanticEnabled: &off, OCREnabled: &off})
		if got := due(); got != 1 {
			t.Errorf("%s with everything off: %d due", src.typ, got)
		}
	}
}
