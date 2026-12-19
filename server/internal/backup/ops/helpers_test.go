package ops_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/backup/ops"
	"lumilio.dev/server/internal/backup/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	placestore "lumilio.dev/server/internal/place/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	settingsstore "lumilio.dev/server/internal/settings/store"
	setupstore "lumilio.dev/server/internal/setup/store"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

var epoch = time.Date(2026, 7, 11, 2, 0, 0, 0, time.UTC)

// testCatalog is ops.Catalog over a catalog of the test: the store's own
// transactions, with the readiness and failures the test sets.
type testCatalog struct {
	t        *testing.T
	d        *catalogtest.DB
	notReady bool
	settle   error // returned by Settle in place of the write
	requests int
}

func (c *testCatalog) Request(_ ops.Lane, _ wait.Deadline, force bool, class states.Class) (id.ID, error) {
	c.requests++
	return catalogtest.Write(c.t, c.d, store.Requests{}.Request(force, class))
}

func (c *testCatalog) Get(_ wait.Deadline, rid id.ID) (store.Request, error) {
	return catalogtest.Read(c.t, c.d, store.Requests{}.Get(rid))
}

func (c *testCatalog) Settle(_ wait.Deadline, rid id.ID) (backup.RequestState, error) {
	if c.settle != nil {
		return "", c.settle
	}
	return catalogtest.Write(c.t, c.d, store.Requests{}.Settle(rid))
}

func (c *testCatalog) Ready(wait.Deadline) (bool, error) { return !c.notReady, nil }

func (c *testCatalog) LibraryID(wait.Deadline) (string, error) {
	st, err := catalogtest.Read(c.t, c.d, setupstore.SystemState{}.Stored())
	return st.LibraryID, err
}

func (c *testCatalog) Snapshot(dl wait.Deadline, path string) error {
	return catalog.Snapshot(dl, c.d.Reader(), path)
}

// rig is a library catalog, a backups directory and the active catalog file
// a restore replaces.
type rig struct {
	t       *testing.T
	d       *catalogtest.DB
	cat     *testCatalog
	clk     *clock.Fake
	dir     string
	backups string
	live    string
	policy  ops.Policy
	svc     *ops.Service

	restarts int
}

func schemas() []string {
	return []string{authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, setupstore.Schema, placestore.Schema, settingsstore.Schema, store.Schema}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	d := catalogtest.Open(t, schemas()...)
	if _, err := catalogtest.Write(t, d, setupstore.SystemState{}.Reconcile()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if _, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "admin", PasswordHash: "h", UserHandle: []byte("h-admin")})); err != nil {
		t.Fatalf("register: %v", err)
	}
	dir := t.TempDir()
	r := &rig{t: t, d: d, clk: clock.NewFake(epoch), dir: dir, backups: filepath.Join(dir, "backups"),
		live: filepath.Join(dir, "state", "catalog.sqlite3"), policy: ops.Policy{Enabled: true, IntervalHours: 24, KeepLast: 7}}
	if err := os.Mkdir(filepath.Join(dir, "state"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.cat = &testCatalog{t: t, d: d}
	r.svc = r.service(func() { r.restarts++ })
	return r
}

func (r *rig) service(restart func()) *ops.Service {
	r.t.Helper()
	svc, err := ops.New(ops.Config{
		Catalog: r.cat, DatabasePath: r.live, BackupsPath: r.backups, Clock: r.clk, IDs: &id.Sequence{},
		Version: "dev", ConfigSchemaVersion: 1,
		Settings: func(wait.Deadline) (ops.Policy, error) { return r.policy, nil },
		Restart:  restart,
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return svc
}

func (r *rig) dl() wait.Deadline { return wait.DeliveryBackup.Start(r.clk) }

// deliver runs the handler of the delivery the deriver makes for rid.
func (r *rig) deliver(rid id.ID) work.Outcome {
	return r.svc.Registration().Handler(r.dl(), work.Delivery{Kind: ops.KindBackup, Key: rid.String()})
}

// backup is a forced backup, delivered: the name of its snapshot. The
// snapshot holds its own request still pending.
func (r *rig) backup() string {
	r.t.Helper()
	before := r.names()
	if err := r.svc.Trigger(r.dl()); err != nil {
		r.t.Fatal(err)
	}
	pending, err := catalogtest.Read(r.t, r.d, store.Requests{}.Pending(100))
	if err != nil || len(pending) == 0 {
		r.t.Fatalf("pending: %v, %v", pending, err)
	}
	if out := r.deliver(pending[len(pending)-1].Receipt); kind(out) != kindDone {
		r.t.Fatalf("delivery: %v", out)
	}
	r.clk.Advance(time.Second)
	for _, n := range r.names() {
		if !contains(before, n) {
			return n
		}
	}
	r.t.Fatal("no snapshot written")
	return ""
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// names are the snapshot names of the backups directory.
func (r *rig) names() []string {
	es, err := r.svc.List()
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name)
	}
	return out
}

// periodic adds n periodic requests to the library catalog.
func (r *rig) periodic(n int) {
	r.t.Helper()
	for range n {
		if _, err := catalogtest.Write(r.t, r.d, store.Requests{}.Request(false, states.Maintenance)); err != nil {
			r.t.Fatal(err)
		}
	}
}

// activate writes the library catalog as it is now to the active file.
func (r *rig) activate() {
	r.t.Helper()
	if err := catalog.Snapshot(r.dl(), r.d.Reader(), r.live); err != nil {
		r.t.Fatal(err)
	}
}

// pendingIn is how many requests are pending in a catalog file: which catalog
// it is.
func (r *rig) pendingIn(path string) int {
	r.t.Helper()
	_, rs, err := catalog.Inspect(r.dl(), path, store.Requests{}.Pending(100))
	if err != nil {
		r.t.Fatalf("inspect %s: %v", path, err)
	}
	return len(rs)
}

// staged is a rig whose active catalog holds 2 pending requests and whose
// backup (name) holds 1, with that backup's restore staged and accepted.
func stagedRig(t *testing.T) (*rig, string, backup.Operation) {
	t.Helper()
	r := newRig(t)
	name := r.backup()
	r.periodic(2)
	r.activate()
	if got := r.pendingIn(r.live); got != 2 {
		t.Fatalf("active holds %d pending", got)
	}
	op, err := r.svc.Restore(r.dl(), name)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	return r, name, op
}

func (r *rig) journal() *ops.Journal {
	r.t.Helper()
	j, err := ops.NewJournal(r.live, r.clk, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	return j
}

type markerFile struct {
	State        string `json:"state"`
	OperationID  string `json:"operation_id"`
	RestorePoint string `json:"restore_point"`
	FailureCode  string `json:"failure_code"`
}

// marker is the marker's state; "" when there is none.
func (r *rig) marker() markerFile {
	r.t.Helper()
	data, err := os.ReadFile(r.live + ".pending-restore.json")
	if errors.Is(err, os.ErrNotExist) {
		return markerFile{}
	}
	if err != nil {
		r.t.Fatal(err)
	}
	var m markerFile
	if err := json.Unmarshal(data, &m); err != nil {
		r.t.Fatal(err)
	}
	return m
}

func (r *rig) record() map[string]any {
	r.t.Helper()
	data, err := os.ReadFile(r.live + ".restore-operation.json")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		r.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		r.t.Fatal(err)
	}
	return m
}

func (r *rig) status() string {
	rec := r.record()
	if rec == nil {
		return ""
	}
	return fmt.Sprint(rec["status"])
}

func (r *rig) writeRecord(rec map[string]any) {
	r.t.Helper()
	data, err := json.Marshal(rec)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(r.live+".restore-operation.json", data, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) present(suffix string) bool {
	r.t.Helper()
	_, err := os.Stat(r.live + suffix)
	if err == nil {
		return true
	}
	if !errors.Is(err, os.ErrNotExist) {
		r.t.Fatal(err)
	}
	return false
}

// restorePoints are the restore point names of the backups directory.
func (r *rig) restorePoints() []string {
	var out []string
	es, err := r.svc.List()
	if err != nil {
		r.t.Fatal(err)
	}
	for _, e := range es {
		if e.RestorePoint {
			out = append(out, e.Name)
		}
	}
	return out
}

func kind(o work.Outcome) string { return fmt.Sprint(reflect.ValueOf(o).FieldByName("result")) }

var (
	kindDone   = kind(work.Done())
	kindStale  = kind(work.Stale())
	kindRetry  = kind(work.Retry(errors.New("x")))
	kindCancel = kind(work.Cancel(errors.New("x")))
)
