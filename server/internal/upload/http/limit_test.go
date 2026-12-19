package http

import (
	"bytes"
	"encoding/json"
	nethttp "net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	albumstore "lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	scanstore "lumilio.dev/server/internal/scan/store"
	searchstore "lumilio.dev/server/internal/search/store"
	sidecarstore "lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload/ops"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

// limitCatalog is the operations' Catalog over a real catalog for the steps an
// upload request takes: the Repository rows and the upload commit. Any other
// step is not reached by these tests (the embedded nil interface panics).
type limitCatalog struct {
	ops.Catalog
	t *testing.T
	d *catalogtest.DB
	// onRepository, when set, runs at each read of a Repository by its id,
	// on the request's goroutine between two reads of its body.
	onRepository func()
}

func (c limitCatalog) Repository(_ access.Stamper, _ wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	if c.onRepository != nil {
		c.onRepository()
	}
	f, err := catalogtest.Read(c.t, c.d, storagestore.Repositories{}.ByID(rid))
	return access.Stamped[storagestore.Found]{Value: f}, err
}

func (c limitCatalog) Primary(access.Stamper, wait.Deadline) (access.Stamped[storagestore.Found], error) {
	f, err := catalogtest.Read(c.t, c.d, storagestore.Repositories{}.Primary())
	return access.Stamped[storagestore.Found]{Value: f}, err
}

func (c limitCatalog) Repositories(wait.Deadline) ([]storagestore.Repo, error) {
	return catalogtest.Read(c.t, c.d, storagestore.Repositories{}.List())
}

func (c limitCatalog) Enqueue(_ wait.Deadline, user owner.UserID, n uploadstore.New) (uploadstore.Created, error) {
	return catalogtest.Write(c.t, c.d, uploadstore.StagingCommits{}.Enqueue(owner.Of(user), n))
}

// limitRig is the upload routes over the real operations: a catalog with the
// users admin and alice, a primary Repository whose tree is a real directory,
// and the manifest writer running.
type limitRig struct {
	t   *testing.T
	fx  *repofstest.Fixture
	svc *ops.Service
	h   nethttp.Handler
}

func newLimitRig(t *testing.T) *limitRig {
	t.Helper()
	return newLimitRigWith(t, nil)
}

// newLimitRigWith is newLimitRig whose catalog runs onRepository at each read
// of a Repository by its id.
func newLimitRigWith(t *testing.T, onRepository func()) *limitRig {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		pipelinestore.Schema, sidecarstore.Schema, albumstore.Schema, uploadstore.Schema, scanstore.Schema)
	d.SetNow(epoch)
	clk := clock.NewFake(epoch)
	fx := repofstest.New(t, repofs.StrategyFlat, "")
	for _, u := range []struct {
		name string
		want owner.UserID
	}{{"admin", admin}, {"alice", alice}} {
		got, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{
			Username: u.name, PasswordHash: "h", UserHandle: []byte("handle-" + u.name),
		}))
		if err != nil || got.User.ID != u.want {
			t.Fatalf("register %s: %v %v", u.name, got.User.ID, err)
		}
	}
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: filepath.Dir(fx.Dir)}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	config := []byte(`{"storage_strategy":"` + string(fx.Marker.Strategy()) + `","local_settings":{"handle_duplicate_filenames":"` + string(fx.Marker.Duplicate()) + `"}}`)
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(1000), Name: "Primary", Path: fx.Dir, Location: loc.Location.ID, Config: config,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"}, Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("primary: %v", err)
	}
	svc := ops.New(ops.Config{
		Catalog: limitCatalog{t: t, d: d, onRepository: onRepository},
		Admit: func(_ *catalog.Reader, _ wait.Deadline, rid id.ID, _ uint64) (proof.Admission, error) {
			return proof.MintAdmission(rid, 1), nil
		},
		Upload: fx.Gen.Upload, Scan: fx.Scan, Reads: fx.Reads, Sidecars: fx.Gen.Sidecars, Clock: clk, IDs: &id.Sequence{}, Sessions: ops.NewSessions(),
	})
	group := run.NewGroup(clk)
	group.Go("upload-manifest-writer", svc.RunManifestWriter)
	t.Cleanup(func() {
		group.Stop()
		_, _ = group.Wait(wait.Shutdown.Start(clk))
	})
	return &limitRig{t: t, fx: fx, svc: svc, h: bindHandler(t, &fake{}, svc)}
}

// settled waits until the manifest writer has applied every operation queued
// so far: a batch's manifests are the writer's.
func (r *limitRig) settled() {
	r.t.Helper()
	if err := r.svc.Flush(ops.Within(wait.Quiesce.Start(clock.NewFake(epoch)))); err != nil {
		r.t.Fatal(err)
	}
}

// under is the part of the tree under prefix.
func (r *limitRig) under(prefix string) map[string]repofstest.Node {
	r.t.Helper()
	out := map[string]repofstest.Node{}
	for name, n := range repofstest.Snapshot(r.t, r.fx.Dir) {
		if strings.HasPrefix(name, prefix) {
			out[name] = n
		}
	}
	return out
}

const (
	quarantineDir = ".lumilio/quarantine/"
	workUploads   = ".lumilio/work/uploads/"
	sessionA      = "aaaaaaaa-1111-4111-8111-aaaaaaaaaaaa"
	sessionB      = "bbbbbbbb-2222-4222-8222-bbbbbbbbbbbb"
	// oneMiB is amendment 566's anonymous cut, gone since amendment 571:
	// a signed-in upload past it is accepted.
	oneMiB = 1 << 20
)

// sized is n bytes of file content.
func sized(n int) string { return strings.Repeat("x", n) }

// Through the real operations, an anonymous single or batch upload, with no
// header or with a token the verifier refuses, is refused 401
// auth/authentication-required before one byte of its body is read: nothing
// is staged, nothing quarantined, and no quarantine directory is made (DESIGN
// 9.2, amendment 571, B-566b; upload-anonymous "tree after anonymous
// uploads"). The chunked session is refused the same way, and no session
// directory is made.
func TestAnAnonymousUploadIsRefusedBeforeItsBody(t *testing.T) {
	r := newLimitRig(t)
	before := repofstest.Snapshot(t, r.fx.Dir)
	single, singleType := formBody(t, "file", "anon.jpg", sized(oneMiB/2))
	many, manyType := formBody(t, "single_"+sessionA, "anon.png", sized(oneMiB/2))
	for _, as := range []string{"", "junk"} {
		for _, c := range []struct {
			path, contentType string
			body              []byte
		}{
			{"/api/v1/assets", singleType, single},
			{"/api/v1/assets/batch", manyType, many},
			{"/api/v1/assets/batch/sessions", "application/json", []byte(`{"session_id":"` + sessionB + `","filename":"anon.jpg","total_chunks":2,"total_size":10}`)},
		} {
			body := &countingBody{r: bytes.NewReader(c.body)}
			req := httptest.NewRequest(nethttp.MethodPost, c.path, body)
			req.Header.Set("Content-Type", c.contentType)
			rec := serve(r.h, req, as)
			if status, typ := problemOf(t, rec); rec.Code != 401 || status != 401 || typ != authenticationRequired {
				t.Errorf("%s as %q: %d %s", c.path, as, rec.Code, rec.Body)
			}
			if c.contentType != "application/json" && body.n != 0 {
				t.Errorf("%s as %q: read %d bytes of the body", c.path, as, body.n)
			}
		}
	}
	r.settled()
	after := repofstest.Snapshot(t, r.fx.Dir)
	for name := range after {
		if _, ok := before[name]; !ok {
			t.Errorf("%s was made", name)
		}
	}
	for name := range after {
		if strings.HasPrefix(name, ".lumilio/quarantine") {
			t.Errorf("quarantine: %s", name)
		}
	}
}

// A signed-in caller's upload is not bounded: 2 MiB, past 566's old anonymous
// cut, is accepted on both routes.
func TestASignedInUploadOverOneMiBIsAccepted(t *testing.T) {
	r := newLimitRig(t)
	body := sized(2 * oneMiB)
	rec := postForm(r.h, "/api/v1/assets", "alice", mpart{"file", "big.jpg", body})
	var single UploadResponseDTO
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &single) != nil || single.Size != int64(len(body)) || single.ReceiptID == "" {
		t.Fatalf("single: %d %s", rec.Code, rec.Body)
	}
	rec = postForm(r.h, "/api/v1/assets/batch", "alice", mpart{"single_" + sessionA, "big.png", body})
	var batch BatchUploadResponseDTO
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &batch) != nil || len(batch.Results) != 1 ||
		!batch.Results[0].Success || batch.Results[0].Size == nil || *batch.Results[0].Size != int64(len(body)) {
		t.Fatalf("batch: %d %s", rec.Code, rec.Body)
	}
	r.settled()
	if got := r.under(quarantineDir); len(got) != 0 {
		t.Errorf("quarantined %v", keys(got))
	}
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
