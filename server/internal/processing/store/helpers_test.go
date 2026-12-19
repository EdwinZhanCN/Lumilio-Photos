package store_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/event"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	placestore "lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/processing/store"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/scan"
	scanstore "lumilio.dev/server/internal/scan/store"
	searchstore "lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var monitor = store.Monitor{}

// world is a catalog holding every table the monitor reads, with two users
// and a Repository.
type world struct {
	t     *testing.T
	d     *catalogtest.DB
	alice owner.UserID
	bob   owner.UserID
	repo  id.ID
	now   time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		pipelinestore.Schema, eventstore.Schema, placestore.Schema, scanstore.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	d.SetNow(w.now)
	user := func(name string) owner.UserID {
		r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return r.User.ID
	}
	w.alice, w.bob = user("alice"), user("bob")
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	r, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"}, Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	}))
	if err != nil {
		t.Fatalf("primary: %v", err)
	}
	w.repo = r.ID
	return w
}

// user registers one more user.
func (w *world) user(name string) owner.UserID {
	w.t.Helper()
	r, err := catalogtest.Write(w.t, w.d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
	if err != nil {
		w.t.Fatalf("register %s: %v", name, err)
	}
	return r.User.ID
}

func (w *world) tick(d time.Duration) {
	w.now = w.now.Add(d)
	w.d.SetNow(w.now)
}

func write[T any](w *world, x db.Write[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Write(w.t, w.d, x)
}

func must[T any](w *world, x db.Write[T]) T {
	w.t.Helper()
	v, err := catalogtest.Write(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}

func view[T any](w *world, x db.Read[T]) T {
	w.t.Helper()
	v, err := catalogtest.Read(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	return v
}

// at moves the clock to t, which every later write sees as its instant.
func (w *world) at(t time.Time) {
	w.now = t
	w.d.SetNow(t)
}

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	}))
}

// asset makes a bound Asset of the user through the fixture seam, so no stage
// is requested.
func (w *world) asset(who owner.UserID, name string) assetstoretest.Inserted {
	w.t.Helper()
	return must(w, db.Write[assetstoretest.Inserted](func(tx db.Tx) (assetstoretest.Inserted, error) {
		return assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: who, Repository: w.repo, Name: name, Type: asset.Photo})
	}))
}

func (w *world) request(in assetstoretest.Inserted, rid id.ID, ss ...pipeline.Stage) {
	w.t.Helper()
	must(w, pipelinestore.Stages{}.Request(pipelinestore.Request{
		Asset: in.Asset, Content: in.Content, Stages: ss, Version: pipeline.Version, Class: pipeline.Background, Correlation: rid,
	}))
}

func (w *world) identity(in assetstoretest.Inserted, stage pipeline.Stage) pipelinestore.Identity {
	w.t.Helper()
	f := view(w, pipelinestore.Stages{}.Facts(in.Asset, stage, w.now))
	if f.Row == nil {
		w.t.Fatalf("no row for %s", stage)
	}
	return pipelinestore.Identity{Asset: in.Asset, Fence: in.Content, Stage: stage, Version: pipeline.Version, Desired: f.Row.Desired}
}

// failTerminal ends the stage of the Asset with a terminal error: unsupported
// media at once.
func (w *world) failTerminal(in assetstoretest.Inserted, stage pipeline.Stage) {
	w.t.Helper()
	must(w, pipelinestore.Stages{}.FailWrite(pipelinestore.Failed{Identity: w.identity(in, stage), Unsupported: true}))
}

// backOff records one ordinary failure: the stage waits out a cooldown.
func (w *world) backOff(in assetstoretest.Inserted, stage pipeline.Stage) {
	w.t.Helper()
	must(w, pipelinestore.Stages{}.FailWrite(pipelinestore.Failed{Identity: w.identity(in, stage)}))
}

func (w *world) apply(in assetstoretest.Inserted, stage pipeline.Stage) {
	w.t.Helper()
	must(w, pipelinestore.Stages{}.Acknowledge(pipelinestore.Ack{Identity: w.identity(in, stage)}))
}

// trash trashes the Asset through the fixture seam: it leaves every card.
func (w *world) trash(in assetstoretest.Inserted) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := assetstoretest.Trash(tx, in)
		return struct{}{}, err
	}))
}

// eventRequest makes the event projection row of the user pending at source.
func (w *world) eventRequest(user owner.UserID, source uint64) {
	w.t.Helper()
	must(w, eventstore.Pipeline{}.Request(owner.System(), user, event.PipeOnFactChanged, source))
}

func (w *world) eventFail(user owner.UserID, source uint64, msg string) {
	w.t.Helper()
	if !must(w, eventstore.Pipeline{}.TerminalFailure(owner.System(), user, source, 1, msg)) {
		w.t.Fatal("the event projection failure was not recorded")
	}
}

// placeFail ends the location projection of (repository, user), which an
// Asset of the user in the repository made pending at revision 1.
func (w *world) placeFail(user owner.UserID, msg string) {
	w.t.Helper()
	must(w, placestore.Projection{}.Fail(owner.System(), w.repo, user, 1, msg))
}

func (w *world) resolutionRequest(revision uint64) {
	w.t.Helper()
	must(w, placestore.Resolution{}.RequestWrite(revision))
}

func (w *world) resolutionFail(revision uint64, msg string) {
	w.t.Helper()
	must(w, placestore.Resolution{}.Fail(revision, 1, msg))
}

// ocrPending opens the text search pass: the Asset's text is waiting for the index.
func (w *world) ocrPending(in assetstoretest.Inserted) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := searchstore.OCROutbox{}.Saved(tx, in.Asset)
		return struct{}{}, err
	}))
	if !must(w, searchstore.OCRPass{}.Open()) {
		w.t.Fatal("the OCR pass did not open")
	}
}

func (w *world) ocrFail(msg string) {
	w.t.Helper()
	if !must(w, searchstore.OCRPass{}.Fail(1, 1, msg)) {
		w.t.Fatal("the OCR failure was not recorded")
	}
}

// receipt makes a pending receipt of kind about subject.
func (w *world) receipt(kind receipt.Kind, subject string) id.ID {
	w.t.Helper()
	return must(w, db.Write[id.ID](func(tx db.Tx) (id.ID, error) {
		rid := tx.NewID()
		return rid, receiptstore.Create(tx, rid, kind, subject)
	}))
}

// ingest makes a pending ingest receipt of the staging commit; terminal, when
// not empty, fails it with that error.
func (w *world) ingest(terminal string) id.ID {
	w.t.Helper()
	commit := id.Nth(uint64(5000 + w.count(`SELECT COUNT(*) FROM catalog_operation_receipts`)))
	rid := w.receipt(receipt.KindIngest, commit.String())
	if terminal != "" {
		must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
			_, err := receiptstore.SettleIngest(tx, rid, commit, terminal)
			return struct{}{}, err
		}))
	}
	return rid
}

// scanQueued queues a manual scan of the Repository.
func (w *world) scanQueued() {
	w.t.Helper()
	must(w, scanstore.Scans{}.Request(w.repo, scan.Request{Trigger: scan.TriggerManual}))
}

// scanFailed runs the queued scan and ends it in failure with cause.
func (w *world) scanFailed(cause string) {
	w.t.Helper()
	b := must(w, scanstore.Scans{}.Begin(w.repo))
	if b.Scan == nil {
		w.t.Fatal("no scan to begin")
	}
	must(w, scanstore.Scans{}.Finish(scanstore.Ending{Scan: b.Scan.ID, Outcome: scan.Failed, Cause: cause}))
}
