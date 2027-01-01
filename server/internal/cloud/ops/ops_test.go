package ops_test

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/cloud/ops"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload/compose"
)

// A credential is created connected, listed to its owner only, and the same
// account created again is updated in place (legacy: upsertCredentialForAuth).
func TestCreateCredentialAndList(t *testing.T) {
	r := newRig(t)
	in := ops.CreateIn{Provider: "fake", DisplayName: " Mine ", Inputs: map[string]string{"username": "alice@x", "password": "pw"}, Access: r.access(r.alice)}
	out, err := r.svc.CreateCredential(r.rq(), in)
	if err != nil {
		t.Fatal(err)
	}
	c := out.Credential
	if out.AuthStatus != ops.AuthConnected || c.Status != cloud.CredConnected || c.DisplayName != "Mine" || c.Owner != r.alice ||
		c.MaskedIdentity != "m***alice@x" || c.ArtifactDir == "" || c.PublicConfig["domain"] != "com" {
		t.Fatalf("out = %+v", out)
	}
	again, err := r.svc.CreateCredential(r.rq(), in)
	if err != nil || again.Credential.ID != c.ID || again.Credential.DisplayName != "Mine" {
		t.Fatalf("again = %+v %v", again, err)
	}
	rows, err := r.reads.Credentials(nil, r.rq().Deadline(wait.ReadSnapshot), r.access(r.alice).Scope())
	if err != nil || len(rows) != 1 {
		t.Fatalf("alice rows = %v %v", rows, err)
	}
	if rows, _ = r.reads.Credentials(nil, r.rq().Deadline(wait.ReadSnapshot), r.access(r.bob).Scope()); len(rows) != 0 {
		t.Errorf("bob sees %v", rows)
	}
	if rows, _ = r.reads.Credentials(nil, r.rq().Deadline(wait.ReadSnapshot), r.access(r.admin).Scope()); len(rows) != 1 {
		t.Errorf("admin sees %v", rows)
	}
	// Another user's account is theirs: bob may not take it over.
	in.Access = r.access(r.bob)
	if _, err := r.svc.CreateCredential(r.rq(), in); !errors.Is(err, cloud.ErrAccessDenied) {
		t.Errorf("bob err = %v", err)
	}
}

// Every refusal that comes before a credential exists is a plain error, which
// the transport answers 500 (cloud-credentials-refusals).
func TestCreateCredentialRefusals(t *testing.T) {
	r := newRig(t)
	cases := []struct {
		name string
		in   ops.CreateIn
		want error
	}{
		{"unknown provider", ops.CreateIn{Provider: "zzz", Inputs: map[string]string{}}, ops.ErrUnsupportedProvider},
		{"empty inputs", ops.CreateIn{Provider: "fake", Inputs: map[string]string{}}, nil},
		{"no password", ops.CreateIn{Provider: "fake", Inputs: map[string]string{"username": "u"}}, nil},
		{"provider refuses", ops.CreateIn{Provider: "fake", Inputs: map[string]string{"username": "u", "password": "wrong"}}, nil},
	}
	for _, c := range cases {
		c.in.Access = r.access(r.alice)
		_, err := r.svc.CreateCredential(r.rq(), c.in)
		if err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
	rows, _ := r.reads.Credentials(nil, r.rq().Deadline(wait.ReadSnapshot), owner.Everyone())
	if len(rows) != 0 {
		t.Errorf("credentials = %v", rows)
	}
}

// A sign-in that needs a challenge is pending until its code is accepted; a
// refused code puts the credential in error; with no pending entry nothing is
// decided (legacy: VerifyCredentialChallenge).
func TestChallengeFlow(t *testing.T) {
	r := newRig(t)
	r.prov.challenge = "2fa"
	out, err := r.svc.CreateCredential(r.rq(), ops.CreateIn{Provider: "fake", Inputs: map[string]string{"username": "a", "password": "2fa"}, Access: r.access(r.alice)})
	if err != nil || out.AuthStatus != ops.AuthChallengeRequired || out.Credential.Status != cloud.CredPendingChallenge || out.Challenge == nil {
		t.Fatalf("out = %+v %v", out, err)
	}
	cid := out.Credential.ID
	if _, err := r.svc.VerifyChallenge(r.rq(), cid, map[string]string{"code": "123456"}, r.access(r.bob)); !errors.Is(err, cloud.ErrAccessDenied) {
		t.Errorf("bob err = %v", err)
	}
	if _, err := r.svc.VerifyChallenge(r.rq(), id.Nth(99), nil, r.access(r.alice)); !errors.Is(err, cloud.ErrNotFound) {
		t.Errorf("unknown err = %v", err)
	}
	if _, err := r.svc.VerifyChallenge(r.rq(), cid, map[string]string{"code": "000000"}, r.access(r.alice)); err == nil {
		t.Fatal("a wrong code was accepted")
	}
	got, _ := catalogtest.Read(t, r.d, credentials.Get(owner.Everyone(), cid))
	if got.Status != cloud.CredError {
		t.Fatalf("status = %s", got.Status)
	}
	// The pending entry survives a refused code, so the right one still verifies.
	ok, err := r.svc.VerifyChallenge(r.rq(), cid, map[string]string{"code": "123456"}, r.access(r.alice))
	if err != nil || ok.AuthStatus != ops.AuthConnected || ok.Credential.Status != cloud.CredConnected {
		t.Fatalf("ok = %+v %v", ok, err)
	}
	if _, err := r.svc.VerifyChallenge(r.rq(), cid, map[string]string{"code": "123456"}, r.access(r.alice)); !errors.Is(err, cloud.ErrNoPendingChallenge) {
		t.Errorf("second verify err = %v", err)
	}
}

// Disconnect pauses a credential and drops its pending challenge; a reconnect
// without a password reuses the stored session when it is valid and otherwise
// asks for the password (legacy: ReconnectCredential).
func TestDisconnectAndReconnect(t *testing.T) {
	r := newRig(t)
	c := r.credential(r.alice, "a")
	if err := r.svc.Disconnect(r.rq(), c.ID, r.access(r.bob)); !errors.Is(err, cloud.ErrAccessDenied) {
		t.Errorf("bob disconnect = %v", err)
	}
	if err := r.svc.Disconnect(r.rq(), c.ID, r.access(r.alice)); err != nil {
		t.Fatal(err)
	}
	if got, _ := catalogtest.Read(t, r.d, credentials.Get(owner.Everyone(), c.ID)); got.Status != cloud.CredDisabled {
		t.Fatalf("status = %s", got.Status)
	}
	r.prov.sessionOK = false
	out, err := r.svc.Reconnect(r.rq(), c.ID, nil, r.access(r.alice))
	if err != nil || out.AuthStatus != ops.AuthPasswordRequired || out.Credential.Status != cloud.CredDisabled {
		t.Fatalf("expired session: %+v %v", out, err)
	}
	r.prov.sessionOK = true
	if out, err = r.svc.Reconnect(r.rq(), c.ID, nil, r.access(r.alice)); err != nil || out.AuthStatus != ops.AuthConnected || out.Credential.Status != cloud.CredConnected {
		t.Fatalf("valid session: %+v %v", out, err)
	}
	// A connected credential asked to reconnect with no inputs is as it was.
	if out, err = r.svc.Reconnect(r.rq(), c.ID, nil, r.access(r.alice)); err != nil || out.AuthStatus != ops.AuthConnected {
		t.Fatalf("connected: %+v %v", out, err)
	}
	if _, err := r.svc.Reconnect(r.rq(), c.ID, map[string]string{"username": "a", "password": "wrong"}, r.access(r.alice)); err == nil || !strings.Contains(err.Error(), "reconnect authentication failed") {
		t.Errorf("wrong password err = %v", err)
	}
	if out, err = r.svc.Reconnect(r.rq(), c.ID, map[string]string{"username": "a", "password": "pw"}, r.access(r.alice)); err != nil || out.Credential.Status != cloud.CredConnected {
		t.Fatalf("password: %+v %v", out, err)
	}
	if _, err := r.svc.Reconnect(r.rq(), id.Nth(98), nil, r.access(r.alice)); !errors.Is(err, cloud.ErrNotFound) {
		t.Errorf("unknown = %v", err)
	}
}

// A removed credential is retired in place, listed no more, its bindings are
// disabled and its session directory removed.
func TestRemoveCredential(t *testing.T) {
	r := newRig(t)
	c := r.credential(r.alice, "a")
	if _, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	if err := r.svc.RemoveCredential(r.rq(), c.ID, r.access(r.bob)); !errors.Is(err, cloud.ErrAccessDenied) {
		t.Fatalf("bob remove = %v", err)
	}
	if err := r.svc.RemoveCredential(r.rq(), c.ID, r.access(r.alice)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(c.ArtifactDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("artifact directory %s after remove: %v", c.ArtifactDir, err)
	}
	got, _ := catalogtest.Read(t, r.d, credentials.Get(owner.Everyone(), c.ID))
	if got.Status != cloud.CredRemoved || got.MaskedIdentity != "" || got.ArtifactDir != "" {
		t.Errorf("credential = %+v", got)
	}
	bs, _ := catalogtest.Read(t, r.d, bindings.List(owner.Everyone(), r.repo))
	if len(bs) != 1 || bs[0].Enabled {
		t.Errorf("bindings = %+v", bs)
	}
	if rows, _ := r.reads.Credentials(nil, r.rq().Deadline(wait.ReadSnapshot), owner.Everyone()); len(rows) != 0 {
		t.Errorf("listed = %v", rows)
	}
	if err := r.svc.RemoveCredential(r.rq(), id.Nth(97), r.access(r.alice)); !errors.Is(err, cloud.ErrNotFound) {
		t.Errorf("unknown remove = %v", err)
	}
}

// An import lists, downloads, hashes, records and materializes every file of the
// source; the run counts them, the files are in the Repository, and a second
// import skips what is synced (legacy: runImport, CloudSyncConsumer.Run).
func TestImportMaterializesAndSkipsWhatIsSynced(t *testing.T) {
	r := newRig(t)
	r.prov.pages = [][]ops.RemoteFile{
		{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}, {Key: "k2", Filename: "b.mov", Size: 4, ETag: "e2"}, {Key: "gone", Filename: "c.jpg", Deleted: true}},
		{{Key: "k3", Filename: "d.png", Size: 3, ETag: "e3"}},
	}
	r.prov.content = map[string][]byte{"k1": []byte("hello"), "k2": []byte("mov!"), "k3": []byte("png")}
	c := r.credential(r.alice, "a")
	started, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, RemoteScope: map[string]string{"album": "Holiday"}, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	r.settle()
	run, err := r.svc.Run(r.rq(), started.ID, r.access(r.alice))
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != cloud.RunCompleted || run.TotalSeen != 4 || run.DownloadedCount != 3 || run.ImportedCount != 3 || run.SkippedCount != 1 ||
		run.FailedCount != 0 || run.StartedAt.IsZero() || run.FinishedAt.IsZero() {
		t.Fatalf("run = %+v", run)
	}
	files := r.mediaFiles()
	if len(files) != 3 || files["inbox/a.jpg"] != "hello" || files["inbox/b.mov"] != "mov!" || files["inbox/d.png"] != "png" {
		t.Fatalf("files = %v", files)
	}
	src := cloud.Source{Repository: r.repo, Credential: c.ID, Provider: "fake"}
	if cur, _ := catalogtest.Read(t, r.d, cursors.Get(src)); cur != "1" {
		t.Errorf("cursor = %q", cur)
	}
	f, _ := catalogtest.Read(t, r.d, syncFiles.Get(src, "k1"))
	if f == nil || f.Etag != "e1" || f.Asset.IsZero() {
		t.Errorf("sync file = %+v", f)
	}
	row, _ := catalogtest.Read(t, r.d, repositories.ByID(r.repo))
	if row.Repo.Activity != storage.ActivityIdle {
		t.Errorf("activity = %s", row.Repo.Activity)
	}
	// The entry records the identity and the check time of the file it made
	// (legacy: storage/scan known.go:91-94).
	if len(r.knowns) != 3 {
		t.Fatalf("bound = %d", len(r.knowns))
	}
	for _, k := range r.knowns {
		identified := k.Stat.FileID != nil && strings.Contains(*k.Stat.FileID, ":") && k.Stat.CtimeNS != nil
		if identified == (runtime.GOOS == "windows") || k.Stat.CheckedNS != 0 { // Windows records none
			t.Errorf("stat of %s = %+v", k.Path, k.Stat)
		}
	}
	// The binding remembers the run.
	bs, _ := catalogtest.Read(t, r.d, bindings.List(owner.Everyone(), r.repo))
	if len(bs) != 1 || bs[0].LastRun != started.ID || bs[0].RemoteScope["album"] != "Holiday" {
		t.Errorf("bindings = %+v", bs)
	}
	// The cursor of the first run was reset by the bind and saved per page; the
	// second run starts at the saved one and everything on it is synced.
	r.prov.cursor = nil
	second, err := r.svc.StartImport(r.rq(), ops.StartIn{Repository: r.repo, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	r.settle()
	run, _ = r.svc.Run(r.rq(), second.ID, r.access(r.alice))
	if run.Status != cloud.RunCompleted || run.DownloadedCount != 0 || run.ImportedCount != 0 {
		t.Fatalf("second run = %+v", run)
	}
	if len(r.prov.cursor) == 0 || r.prov.cursor[0] != "1" {
		t.Errorf("second run started at %v", r.prov.cursor)
	}
}

// A file whose download fails fails the run, which keeps its text, quarantines
// the staged bytes and can be resumed by a new run (legacy: ResumeImportRun).
func TestImportFailureAndResume(t *testing.T) {
	r := newRig(t)
	r.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}, {Key: "k2", Filename: "b.jpg", Size: 2, ETag: "e2"}}}
	r.prov.content = map[string][]byte{"k1": []byte("hello"), "k2": []byte("ok")}
	r.prov.download = map[string]error{"k2": errors.New("network down")}
	c := r.credential(r.alice, "a")
	started, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	r.settle()
	run, _ := r.svc.Run(r.rq(), started.ID, r.access(r.alice))
	if run.Status != cloud.RunFailed || !strings.Contains(run.Error, "download cloud file k2: network down") || run.FailedCount != 1 || run.ImportedCount != 1 {
		t.Fatalf("run = %+v", run)
	}
	for name := range r.mediaFiles() {
		if name != "inbox/a.jpg" {
			t.Errorf("file %s", name)
		}
	}
	// A cancel or a resume of a run in another state is refused.
	if _, err := r.svc.CancelRun(r.rq(), started.ID, r.access(r.alice)); !errors.Is(err, cloud.ErrNotCancellable) {
		t.Errorf("cancel of a failed run = %v", err)
	}
	if _, err := r.svc.ResumeRun(r.rq(), started.ID, r.access(r.bob)); !errors.Is(err, cloud.ErrAccessDenied) {
		t.Errorf("bob resume = %v", err)
	}
	r.prov.download = map[string]error{}
	resumed, err := r.svc.ResumeRun(r.rq(), started.ID, r.access(r.alice))
	if err != nil {
		t.Fatal(err)
	}
	if resumed.ID == started.ID || resumed.ResumeOf != started.ID {
		t.Fatalf("resumed = %+v", resumed)
	}
	r.settle()
	run, _ = r.svc.Run(r.rq(), resumed.ID, r.access(r.alice))
	if run.Status != cloud.RunCompleted || run.ImportedCount != 1 || run.SkippedCount != 1 {
		t.Fatalf("resumed run = %+v", run)
	}
	if _, err := r.svc.ResumeRun(r.rq(), resumed.ID, r.access(r.alice)); !errors.Is(err, cloud.ErrNotResumable) {
		t.Errorf("resume of a completed run = %v", err)
	}
}

// A file the Repository does not take (an unsupported type) fails the run and
// its bytes are quarantined, not placed.
func TestImportUnsupportedFileFailsTheRun(t *testing.T) {
	r := newRig(t)
	r.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "notes.txt", Size: 2, ETag: "e1"}}}
	r.prov.content = map[string][]byte{"k1": []byte("hi")}
	c := r.credential(r.alice, "a")
	started, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	r.settle()
	run, _ := r.svc.Run(r.rq(), started.ID, r.access(r.alice))
	if run.Status != cloud.RunFailed || !strings.Contains(run.Error, "file validation failed") || run.FailedCount != 1 {
		t.Fatalf("run = %+v", run)
	}
	if len(r.mediaFiles()) != 0 {
		t.Errorf("files = %v", r.mediaFiles())
	}
}

// A session the provider no longer accepts fails the run and puts the
// credential in error (legacy: ForceAuth in runImport).
func TestImportWithAnInvalidSession(t *testing.T) {
	r := newRig(t)
	c := r.credential(r.alice, "a")
	r.prov.sessionOK = false
	started, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	r.settle()
	run, _ := r.svc.Run(r.rq(), started.ID, r.access(r.alice))
	if run.Status != cloud.RunFailed || run.Error != "cloud credential session is not valid; reconnect the credential" {
		t.Fatalf("run = %+v", run)
	}
	if got, _ := catalogtest.Read(t, r.d, credentials.Get(owner.Everyone(), c.ID)); got.Status != cloud.CredError {
		t.Errorf("credential = %s", got.Status)
	}
}

// A cancel stops the run, waits for its goroutine and finalizes it: the file in
// flight is not imported, the Repository is idle again.
func TestCancelStopsARunningImport(t *testing.T) {
	r := newRig(t)
	r.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", ETag: "e1"}}}
	r.prov.spin = "k1"
	c := r.credential(r.alice, "a")
	started, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.CancelRun(r.rq(), started.ID, r.access(r.bob)); !errors.Is(err, cloud.ErrAccessDenied) {
		t.Errorf("bob cancel = %v", err)
	}
	cancelled, err := r.svc.CancelRun(r.rq(), started.ID, r.access(r.alice))
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != cloud.RunCancelled {
		t.Fatalf("cancelled = %+v", cancelled)
	}
	r.settle()
	if again, err := r.svc.CancelRun(r.rq(), started.ID, r.access(r.alice)); err != nil || again.Status != cloud.RunCancelled {
		t.Errorf("repeated cancel = %+v %v", again, err)
	}
	if len(r.mediaFiles()) != 0 {
		t.Errorf("files = %v", r.mediaFiles())
	}
	row, _ := catalogtest.Read(t, r.d, repositories.ByID(r.repo))
	if row.Repo.Activity != storage.ActivityIdle {
		t.Errorf("activity = %s", row.Repo.Activity)
	}
	// A cancelled run may be resumed.
	r.prov.spin = ""
	r.prov.content = map[string][]byte{"k1": []byte("x")}
	if _, err := r.svc.ResumeRun(r.rq(), started.ID, r.access(r.alice)); err != nil {
		t.Errorf("resume of a cancelled run = %v", err)
	}
	r.settle()
}

// A provider call blocked in List or in Download ends with the run's cancel,
// through CancelRun (the row is cancelled) or through Disconnect (interrupted).
func TestCancelEndsABlockedProviderCall(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*rig)
		end   func(*rig, id.ID, ops.Access, id.ID) error
	}{
		{"list", func(r *rig) { r.prov.hold = wait.NewGate() }, nil},
		{"download", func(r *rig) { r.prov.downloadHold = wait.NewGate() }, nil},
		{"disconnect", func(r *rig) { r.prov.downloadHold = wait.NewGate() }, func(r *rig, c id.ID, a ops.Access, _ id.ID) error {
			return r.svc.Disconnect(r.rq(), c, a)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 1, ETag: "e1"}}}
			r.prov.content = map[string][]byte{"k1": []byte("x")}
			tc.setup(r)
			c := r.credential(r.alice, "a")
			started, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
			if err != nil {
				t.Fatal(err)
			}
			if tc.end != nil {
				if err := tc.end(r, c.ID, r.access(r.alice), started.ID); err != nil {
					t.Fatal(err)
				}
				r.settle()
				got, _ := r.svc.Run(r.rq(), started.ID, r.access(r.alice))
				// A credential's cancel ends the run `interrupted` (ctx-cancel).
				if got.Status != cloud.RunInterrupted {
					t.Fatalf("run = %+v", got)
				}
				return
			}
			got, err := r.svc.CancelRun(r.rq(), started.ID, r.access(r.alice))
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != cloud.RunCancelled {
				t.Fatalf("run = %+v", got)
			}
		})
	}
}

// One import runs on a Repository at a time, and a second start is refused
// while the first holds it (legacy: activeImports).
func TestSingleFlightPerRepository(t *testing.T) {
	r := newRig(t)
	r.prov.hold = wait.NewGate()
	c := r.credential(r.alice, "a")
	first, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.StartImport(r.rq(), ops.StartIn{Repository: r.repo, Access: r.access(r.alice)}); !errors.Is(err, cloud.ErrImportRunning) {
		t.Errorf("second start = %v", err)
	}
	// A bind restarts paging, which a run in flight refuses.
	if _, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)}); !errors.Is(err, cloud.ErrImportRunning) {
		t.Errorf("bind during a run = %v", err)
	}
	r.prov.hold.Open()
	r.settle()
	if run, _ := r.svc.Run(r.rq(), first.ID, r.access(r.alice)); run.Status != cloud.RunCompleted {
		t.Errorf("first = %+v", run)
	}
}

// The refusals of a start come in the old order: no binding, a binding of
// another user, a Repository that does not admit writes.
func TestStartRefusals(t *testing.T) {
	r := newRig(t)
	rq := r.rq()
	if _, err := r.svc.StartImport(rq, ops.StartIn{Repository: r.repo, Access: r.access(r.alice)}); !errors.Is(err, cloud.ErrNoBinding) {
		t.Errorf("no binding = %v", err)
	}
	if _, err := r.svc.StartImport(rq, ops.StartIn{Repository: id.Nth(55), Access: r.access(r.admin)}); !errors.Is(err, cloud.ErrNoBinding) {
		t.Errorf("unknown repository = %v", err)
	}
	if _, err := r.svc.BindAndStart(rq, ops.BindIn{Repository: r.repo, Credential: id.Nth(56), Access: r.access(r.admin)}); !errors.Is(err, cloud.ErrNotFound) {
		t.Errorf("unknown credential = %v", err)
	}
	c := r.credential(r.alice, "a")
	if _, err := r.svc.BindAndStart(rq, ops.BindIn{Repository: id.Nth(57), Credential: c.ID, Access: r.access(r.alice)}); !errors.Is(err, cloud.ErrNotFound) {
		t.Errorf("unknown repository to bind = %v", err)
	}
	if _, err := r.svc.BindAndStart(rq, ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.bob)}); !errors.Is(err, cloud.ErrAccessDenied) {
		t.Errorf("bob binds alice's credential = %v", err)
	}
	// Bound by alice, started by bob: refused for the owner.
	r.prov.hold = wait.NewGate()
	r.prov.hold.Open()
	if _, err := r.svc.BindAndStart(rq, ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	if _, err := r.svc.StartImport(rq, ops.StartIn{Repository: r.repo, Access: r.access(r.bob)}); !errors.Is(err, cloud.ErrAccessDenied) {
		t.Errorf("bob start = %v", err)
	}
	// A Repository the admission refuses starts nothing and no run row.
	r.view = func(row storagestore.Repo) storagestore.Repo { row.Reachability = storage.ReachOffline; return row }
	if _, err := r.svc.StartImport(rq, ops.StartIn{Repository: r.repo, Access: r.access(r.alice)}); !errors.Is(err, storage.ErrRepositoryOffline) {
		t.Errorf("offline = %v", err)
	}
	r.view = nil
	// The start takes no live admission; the import's own check of the first
	// file does, and fails the run (legacy: cloud import capacity preflight).
	r.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}}}
	r.admit = func(id.ID) error { return storage.ErrRepositoryUploadPaused }
	again, err := r.svc.StartImport(rq, ops.StartIn{Repository: r.repo, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	r.settle()
	run, _ := r.svc.Run(rq, again.ID, r.access(r.alice))
	if run.Status != cloud.RunFailed || !strings.Contains(run.Error, "capacity preflight for k1") {
		t.Errorf("run = %+v", run)
	}
	// A disconnected credential cannot start.
	r.admit = nil
	if err := r.svc.Disconnect(rq, c.ID, r.access(r.alice)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.StartImport(rq, ops.StartIn{Repository: r.repo, Access: r.access(r.alice)}); !errors.Is(err, cloud.ErrNotConnected) {
		t.Errorf("disconnected = %v", err)
	}
	if _, err := r.svc.BindAndStart(rq, ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)}); !errors.Is(err, cloud.ErrNotConnected) {
		t.Errorf("bind of a disconnected credential = %v", err)
	}
}

// The status of a Repository lists the sources the caller sees, newest first,
// with the last run of each; a Repository with none is empty.
func TestRepositoryStatus(t *testing.T) {
	r := newRig(t)
	dl := r.rq().Deadline(wait.ReadSnapshot)
	if st, err := r.reads.RepositoryStatus(nil, dl, owner.Everyone(), r.repo); err != nil || len(st.Sources) != 0 {
		t.Fatalf("empty = %+v %v", st, err)
	}
	if st, err := r.reads.RepositoryStatus(nil, dl, owner.Everyone(), id.Nth(3)); err != nil || len(st.Sources) != 0 {
		t.Fatalf("unknown = %+v %v", st, err)
	}
	c := r.credential(r.alice, "a")
	run, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	r.settle()
	st, err := r.reads.RepositoryStatus(nil, dl, owner.Everyone(), r.repo)
	if err != nil || len(st.Sources) != 1 {
		t.Fatalf("status = %+v %v", st, err)
	}
	got := st.Sources[0]
	if got.Credential.ID != c.ID || got.LatestRun == nil || got.LatestRun.ID != run.ID || !got.Binding.Enabled {
		t.Errorf("source = %+v", got)
	}
	if st, _ = r.reads.RepositoryStatus(nil, dl, r.access(r.bob).Scope(), r.repo); len(st.Sources) != 0 {
		t.Errorf("bob sees %+v", st)
	}
	if r.reads.ProviderTitle("fake") != "fake.title" || r.reads.ProviderTitle("zzz") != "zzz" {
		t.Error("provider titles")
	}
}

// Startup settles what a dead process left active (cloud-import-run x
// startup-recovery).
func TestRecoverSettlesActiveRuns(t *testing.T) {
	r := newRig(t)
	c := r.credential(r.alice, "a")
	r.prov.hold = wait.NewGate()
	run, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Recover(r.rq().Deadline(wait.WriteBackground)); err != nil {
		t.Fatal(err)
	}
	got, _ := r.svc.Run(r.rq(), run.ID, r.access(r.alice))
	if got.Status != cloud.RunInterrupted || got.FinishedAt.IsZero() {
		t.Errorf("run = %+v", got)
	}
	r.prov.hold.Open()
	r.settle()
}

// A materialized import leaves no staging commit that still owns bytes (the
// staging sweep keeps the files of a pending one).
func TestImportLeavesNoPendingStagingCommit(t *testing.T) {
	r := newRig(t)
	r.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}}}
	r.prov.content = map[string][]byte{"k1": []byte("hello")}
	c := r.credential(r.alice, "a")
	if _, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	pending, err := catalogtest.Read(t, r.d, compose.PendingPaths(r.repo))
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending = %v %v", pending, err)
	}
	if len(r.mediaFiles()) != 1 {
		t.Errorf("files = %v", r.mediaFiles())
	}
}

// An orderly stop of the group while a run is in flight moves the run to
// interrupted and releases the Repository: the bookkeeping is on a Cleanup
// deadline of its own, not on the stop that ended the import (machine
// cloud-import-run `running x ctx-cancel`; legacy: runImport's CleanupContext).
func TestStopSettlesTheRunAndReleasesTheActivity(t *testing.T) {
	r := newRig(t)
	r.prov.hold = wait.NewGate()
	c := r.credential(r.alice, "a")
	started, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	r.group.Stop()
	r.settle()
	got, err := r.svc.Run(r.rq(), started.ID, r.access(r.alice))
	if err != nil || got.Status != cloud.RunInterrupted {
		t.Fatalf("run = %+v %v", got, err)
	}
	row, _ := catalogtest.Read(t, r.d, repositories.ByID(r.repo))
	if row.Repo.Activity != storage.ActivityIdle {
		t.Errorf("activity = %s", row.Repo.Activity)
	}
}

// A start whose writer wait runs out before the run row is written leaves no
// run, no activity and no goroutine: the activity and the row are taken on the
// request's deadline before the request answers (legacy:
// StartRepositoryImport).
func TestStartThatTimesOutLeavesNothing(t *testing.T) {
	r := newRig(t)
	c := r.credential(r.alice, "a")
	first, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	r.settle()
	r.beforeStartRun = func() { r.clk.Advance(6 * time.Second) }
	_, err = r.svc.StartImport(r.rq(), ops.StartIn{Repository: r.repo, Access: r.access(r.alice)})
	if err == nil {
		t.Fatal("a start whose writer wait expired succeeded")
	}
	r.settle()
	if running := r.group.Running(); len(running) != 0 {
		t.Errorf("goroutines = %v", running)
	}
	if bs, _ := catalogtest.Read(t, r.d, bindings.List(owner.System(), r.repo)); len(bs) != 1 || bs[0].LastRun != first.ID {
		t.Errorf("bindings = %+v: a run was made", bs)
	}
	if active, _ := catalogtest.Read(t, r.d, runs.Active(owner.System(), r.repo)); active != nil {
		t.Errorf("active run = %+v", active)
	}
	row, _ := catalogtest.Read(t, r.d, repositories.ByID(r.repo))
	if row.Repo.Activity != storage.ActivityIdle {
		t.Errorf("activity = %s", row.Repo.Activity)
	}
}

// A run cancelled while the provider's ForceAuth is blocked is a cancelled run,
// not a refused session: the credential stays connected (legacy:
// provider_icloud.go ForceAuth ignores its context; machine cloud-credential
// import-forceauth-fail is a refused session).
func TestCancelDuringForceAuthKeepsTheCredential(t *testing.T) {
	r := newRig(t)
	r.prov.authHold = wait.NewGate()
	c := r.credential(r.alice, "a")
	started, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.CancelRun(r.rq(), started.ID, r.access(r.alice))
	if err != nil || got.Status != cloud.RunCancelled {
		t.Fatalf("cancel = %+v %v", got, err)
	}
	r.settle()
	if cred, _ := catalogtest.Read(t, r.d, credentials.Get(owner.Everyone(), c.ID)); cred.Status != cloud.CredConnected {
		t.Errorf("credential = %s", cred.Status)
	}
}

// A cancel whose drain wait gives up leaves the row `cancelling`, and the
// goroutine's end leaves it so: its finish is refused and is a no-op, only the
// cancel handler finalizes (machine cloud-import-run: cancelling x finish
// "finish no-op", cancelling x cancel; sync_service.go:820-826, 742). The run
// keeps fencing a start until a repeated cancel finalizes it (amendment 526).
func TestAbandonedCancelStaysCancellingWhenTheGoroutineEnds(t *testing.T) {
	r := newRig(t)
	r.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 1, ETag: "e1"}}}
	r.prov.content = map[string][]byte{"k1": []byte("x")}
	r.prov.stuck, r.prov.entered = wait.NewGate(), wait.NewGate()
	c := r.credential(r.alice, "a")
	started, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.prov.entered.Wait(wait.Quiesce.Start(r.clk)); err != nil {
		t.Fatal(err)
	}
	dl, cancel := wait.Quiesce.Start(r.clk).WithCancel()
	r.afterBeginCancel = cancel
	if _, err := r.svc.CancelRun(ops.Within(dl), started.ID, r.access(r.alice)); err == nil {
		t.Fatal("a cancel whose drain wait ended succeeded")
	}
	r.afterBeginCancel = nil
	r.prov.stuck.Open()
	r.settle()
	if row, _ := r.svc.Run(r.rq(), started.ID, r.access(r.alice)); row.Status != cloud.RunCancelling {
		t.Fatalf("run after the goroutine ended = %+v", row)
	}
	r.prov.stuck = nil
	if _, err := r.svc.StartImport(r.rq(), ops.StartIn{Repository: r.repo, Access: r.access(r.alice)}); !errors.Is(err, cloud.ErrImportRunning) {
		t.Fatalf("start beside a cancelling run = %v", err)
	}
	if got, err := r.svc.CancelRun(r.rq(), started.ID, r.access(r.alice)); err != nil || got.Status != cloud.RunCancelled {
		t.Fatalf("repeated cancel = %+v %v", got, err)
	}
	if _, err := r.svc.StartImport(r.rq(), ops.StartIn{Repository: r.repo, Access: r.access(r.alice)}); err != nil {
		t.Fatalf("start after the cancel finalized = %v", err)
	}
	r.settle()
}

// The Repository's admission is asked again at the file's real size before the
// commit; a refusal there quarantines the staged file and journals nothing
// (legacy: materializer.go admission, ingest_source.go).
func TestAdmissionRefusedAfterTheDownloadQuarantines(t *testing.T) {
	r := newRig(t)
	r.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}}}
	r.prov.content = map[string][]byte{"k1": []byte("hello")}
	calls := 0
	r.admit = func(id.ID) error {
		calls++
		if calls >= 2 {
			return storage.ErrRepositoryUploadPaused
		}
		return nil
	}
	c := r.credential(r.alice, "a")
	started, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	r.settle()
	row, _ := r.svc.Run(r.rq(), started.ID, r.access(r.alice))
	if row.Status != cloud.RunFailed || row.FailedCount != 1 {
		t.Fatalf("run = %+v", row)
	}
	if r.commitsMade != 0 {
		t.Errorf("commits = %d", r.commitsMade)
	}
	if len(r.mediaFiles()) != 0 {
		t.Errorf("files = %v", r.mediaFiles())
	}
	quarantined := 0
	for name := range repofstest.Snapshot(t, r.fx.Dir) {
		if strings.Contains(name, "quarantine/uploads/") && strings.HasSuffix(name, "a.jpg") {
			quarantined++
		}
	}
	if quarantined != 1 {
		t.Errorf("quarantined = %d in %v", quarantined, repofstest.Names(repofstest.Snapshot(t, r.fx.Dir)))
	}
}

// A request whose deadline ends between the run row's commit and the answer
// still reports the run it wrote.
func TestStartAnswersAWrittenRow(t *testing.T) {
	r := newRig(t)
	c := r.credential(r.alice, "a")
	if _, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	r.afterStartRun = func() { r.clk.Advance(6 * time.Second) }
	got, err := r.svc.StartImport(r.rq(), ops.StartIn{Repository: r.repo, Access: r.access(r.alice)})
	if err != nil || got.ID.IsZero() {
		t.Fatalf("start = %+v %v", got, err)
	}
	r.settle()
}

// ownerRefused reports whether err is the owner refusal stepped from a cell:
// ErrAccessDenied wrapping the table's refusal, not a scoped read's.
func ownerRefused(err error) bool {
	var refusal *table.Refusal
	return errors.Is(err, cloud.ErrAccessDenied) && errors.As(err, &refusal)
}

// Another user's credential is read and refused by the verify cell, first:
// before the pending entry (none here) and before the provider (amendment
// 525); the owner's own verify without an entry is the no-pending refusal.
func TestVerifyOfAnotherUsersCredentialIsTheCellsOwnerRefusal(t *testing.T) {
	r := newRig(t)
	r.prov.challenge = "2fa"
	out, err := r.svc.CreateCredential(r.rq(), ops.CreateIn{Provider: "fake", Inputs: map[string]string{"username": "a", "password": "2fa"}, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	cid := out.Credential.ID
	if _, err := r.svc.VerifyChallenge(r.rq(), cid, map[string]string{"code": "123456"}, r.access(r.bob)); !ownerRefused(err) {
		t.Errorf("bob with a pending entry = %v", err)
	}
	if got, _ := catalogtest.Read(t, r.d, credentials.Get(owner.Everyone(), cid)); got.Status != cloud.CredPendingChallenge {
		t.Errorf("status after bob's verify = %s", got.Status)
	}
	if _, err := r.svc.VerifyChallenge(r.rq(), cid, map[string]string{"code": "123456"}, r.access(r.alice)); err != nil {
		t.Fatal(err)
	}
	// No pending entry now: bob is still refused as the owner refusal, first.
	if _, err := r.svc.VerifyChallenge(r.rq(), cid, nil, r.access(r.bob)); !ownerRefused(err) || errors.Is(err, cloud.ErrNoPendingChallenge) {
		t.Errorf("bob without a pending entry = %v", err)
	}
	if _, err := r.svc.VerifyChallenge(r.rq(), cid, nil, r.access(r.alice)); !errors.Is(err, cloud.ErrNoPendingChallenge) {
		t.Errorf("alice without a pending entry = %v", err)
	}
	if _, err := r.svc.VerifyChallenge(r.rq(), cid, nil, r.access(r.admin)); !errors.Is(err, cloud.ErrNoPendingChallenge) {
		t.Errorf("admin without a pending entry = %v", err)
	}
	// The other credential requests refuse bob from their cells too.
	if err := r.svc.Disconnect(r.rq(), cid, r.access(r.bob)); !ownerRefused(err) {
		t.Errorf("bob disconnect = %v", err)
	}
	if _, err := r.svc.Reconnect(r.rq(), cid, nil, r.access(r.bob)); !ownerRefused(err) {
		t.Errorf("bob reconnect = %v", err)
	}
	if err := r.svc.RemoveCredential(r.rq(), cid, r.access(r.bob)); !ownerRefused(err) {
		t.Errorf("bob remove = %v", err)
	}
}

// Another user's run is refused by the cancel and resume cells before every
// other answer: a failed run is not "not cancellable" to bob, a cancelled run
// is not answered as it is, a running run is not "not resumable" (amendment
// 526).
func TestCancelAndResumeOfAnotherUsersRunAreTheCellsOwnerRefusal(t *testing.T) {
	r := newRig(t)
	r.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}}}
	r.prov.content = map[string][]byte{"k1": []byte("hello")}
	r.prov.download = map[string]error{"k1": errors.New("network down")}
	c := r.credential(r.alice, "a")
	failed, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	r.settle()
	if _, err := r.svc.CancelRun(r.rq(), failed.ID, r.access(r.bob)); !ownerRefused(err) || errors.Is(err, cloud.ErrNotCancellable) {
		t.Errorf("bob cancels a failed run = %v", err)
	}
	if _, err := r.svc.CancelRun(r.rq(), failed.ID, r.access(r.alice)); !errors.Is(err, cloud.ErrNotCancellable) {
		t.Errorf("alice cancels a failed run = %v", err)
	}
	r.prov.download = map[string]error{}
	r.prov.hold = wait.NewGate()
	running, err := r.svc.ResumeRun(r.rq(), failed.ID, r.access(r.alice))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.ResumeRun(r.rq(), running.ID, r.access(r.bob)); !ownerRefused(err) || errors.Is(err, cloud.ErrNotResumable) {
		t.Errorf("bob resumes an active run = %v", err)
	}
	if _, err := r.svc.ResumeRun(r.rq(), running.ID, r.access(r.alice)); !errors.Is(err, cloud.ErrNotResumable) {
		t.Errorf("alice resumes an active run = %v", err)
	}
	cancelled, err := r.svc.CancelRun(r.rq(), running.ID, r.access(r.alice))
	if err != nil || cancelled.Status != cloud.RunCancelled {
		t.Fatalf("cancel = %+v %v", cancelled, err)
	}
	r.settle()
	if _, err := r.svc.CancelRun(r.rq(), running.ID, r.access(r.bob)); !ownerRefused(err) {
		t.Errorf("bob cancels a cancelled run = %v", err)
	}
	if again, err := r.svc.CancelRun(r.rq(), running.ID, r.access(r.admin)); err != nil || again.Status != cloud.RunCancelled {
		t.Errorf("admin cancels a cancelled run = %+v %v", again, err)
	}
}

// The single-flight refusal is the Absent x start cell's: the start's error
// wraps the table's refusal, not a bare error decided beside the table
// (amendment 526).
func TestSingleFlightIsTheAbsentCellsRefusal(t *testing.T) {
	r := newRig(t)
	r.prov.hold = wait.NewGate()
	c := r.credential(r.alice, "a")
	if _, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)}); err != nil {
		t.Fatal(err)
	}
	_, err := r.svc.StartImport(r.rq(), ops.StartIn{Repository: r.repo, Access: r.access(r.alice)})
	var refusal *table.Refusal
	if !errors.Is(err, cloud.ErrImportRunning) || !errors.As(err, &refusal) {
		t.Errorf("second start = %v", err)
	}
	r.prov.hold.Open()
	r.settle()
}

// A resume first waits for the previous run's goroutine; when the wait ends
// first it answers "still draining", starts no run and leaves the old row as
// it was (amendment 526; sync_service.go:762-774).
func TestResumeWaitsForThePreviousGoroutine(t *testing.T) {
	r := newRig(t)
	r.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}}}
	r.prov.content = map[string][]byte{"k1": []byte("hello")}
	r.prov.download = map[string]error{"k1": errors.New("network down")}
	r.finishHold, r.finishEntered = wait.NewGate(), wait.NewGate()
	t.Cleanup(r.finishHold.Open) // before the rig's: its group waits for the run
	c := r.credential(r.alice, "a")
	failed, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		t.Fatal(err)
	}
	// The row is final once the goroutine reaches the activity's release.
	if err := r.finishEntered.Wait(wait.Quiesce.Start(r.clk)); err != nil {
		t.Fatal(err)
	}
	dl, cancel := wait.Quiesce.Start(r.clk).WithCancel()
	cancel()
	_, err = r.svc.ResumeRun(ops.Within(dl), failed.ID, r.access(r.alice))
	if err == nil || !strings.Contains(err.Error(), "previous cloud import is still draining") {
		t.Fatalf("resume while draining = %v", err)
	}
	if bs, _ := catalogtest.Read(t, r.d, bindings.List(owner.System(), r.repo)); len(bs) != 1 || bs[0].LastRun != failed.ID {
		t.Errorf("bindings = %+v: a run was started", bs)
	}
	if row, _ := r.svc.Run(r.rq(), failed.ID, r.access(r.alice)); row.Status != cloud.RunFailed {
		t.Errorf("old run = %+v", row)
	}
	// With a live budget the resume waits for the goroutine, still held, and
	// queues its run once that goroutine has returned.
	r.prov.download = map[string]error{}
	r.clk.BlockUntil(1) // the held goroutine waits on its release
	armed := r.clk.Armed()
	// The test's own waits run on another clock, so only the service's arm
	// timers on the rig's.
	side := clock.NewFake(epoch)
	type answer struct {
		run     cloud.ImportRun
		err     error
		waiting bool
	}
	answers := wait.NewQueue[answer](2)
	g := run.NewGroup(side)
	g.Go("resume", func(wait.Deadline) {
		resumed, err := r.svc.ResumeRun(r.rq(), failed.ID, r.access(r.alice))
		_ = answers.Put(wait.Quiesce.Start(side), answer{run: resumed, err: err})
	})
	g.Go("armed", func(wait.Deadline) {
		r.clk.BlockUntil(armed + 1) // the resume waits on the goroutine's end
		_ = answers.Put(wait.Quiesce.Start(side), answer{waiting: true})
	})
	first, err := answers.Take(wait.Quiesce.Start(side))
	if err != nil || !first.waiting {
		t.Fatalf("resume answered before the previous goroutine returned: %+v %v", first, err)
	}
	r.finishHold.Open()
	a, err := answers.Take(wait.Quiesce.Start(side))
	if err != nil || a.err != nil || a.run.ResumeOf != failed.ID {
		t.Fatalf("resume = %+v %v %v", a.run, a.err, err)
	}
	if _, err := g.Wait(wait.Quiesce.Start(side)); err != nil {
		t.Fatal(err)
	}
	r.settle()
}
