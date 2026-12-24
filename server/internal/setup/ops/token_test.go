package ops_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/setup/ops"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// defaultOnly is the storage service's Catalog as far as an assessment reads
// it (the Default Storage Location) and an admission: the journal, with no row of
// the request. Any other method is a nil call.
type defaultOnly struct {
	storageops.Catalog
	w       *world
	audited *[]storage.AuditInput
}

func (c defaultOnly) RecordAudit(_ storageops.Lane, _ wait.Deadline, in storage.AuditInput) error {
	*c.audited = append(*c.audited, in)
	return nil
}

func (c defaultOnly) DefaultLocation(*catalog.Reader, wait.Deadline) (storagestore.LocationFound, error) {
	return c.w.cat.DefaultLocation(nil, c.w.dl())
}

func (c defaultOnly) OperationByRequest(*catalog.Reader, wait.Deadline, string) (storagestore.OperationFound, error) {
	return storagestore.OperationFound{}, nil
}

// A token the storage service answers from POST /storage/assessments (intent
// setup_primary) is accepted by the adoption's admission: setup holds the
// generation's one keyed service (DESIGN 11, "The token key"; amendment 454).
func TestStorageServiceTokenIsAcceptedByTheAdoption(t *testing.T) {
	w := newWorld(t)
	w.admin()
	rid := id.Nth(9001)
	var audited []storage.AuditInput
	w.looseTree(rid, "Leftover")
	st := storageops.New(storageops.Config{
		TokenKey: []byte("0123456789abcdef0123456789abcdef"), Catalog: defaultOnly{w: w, audited: &audited}, Clock: w.clk, IDs: w.ids,
		Coordinator: w.coord, Lifecycle: w.fs.Lifecycle, Scan: w.fx.Scan, Reads: w.fx.Reads, DefaultPath: w.root,
	})
	svc := ops.New(ops.Config{
		Catalog: w.cat, Storage: st, Clock: w.clk, IDs: w.ids, Coordinator: w.coord,
		Lifecycle: w.fs.Lifecycle, DefaultPath: w.root, Host: "test-host",
	})
	assessed, err := st.Assess(w.dl(), policy.IntentSetupPrimary, id.ID{}, "")
	if err != nil || assessed.Token == "" {
		t.Fatalf("assess = %+v, %v", assessed, err)
	}
	// A token another key signed is refused as stale.
	other := storageops.New(storageops.Config{
		TokenKey: []byte("fedcba9876543210fedcba9876543210"), Catalog: defaultOnly{w: w, audited: &audited}, Clock: w.clk, IDs: w.ids,
		Coordinator: w.coord, Lifecycle: w.fs.Lifecycle, Scan: w.fx.Scan, Reads: w.fx.Reads, DefaultPath: w.root,
	})
	foreign, err := other.Assess(w.dl(), policy.IntentSetupPrimary, id.ID{}, "")
	if err != nil {
		t.Fatal(err)
	}
	var ref *policy.Refusal
	if _, err := svc.AdoptPrimary(w.dl(), req("t0"), ops.AdoptSpec{ExpectedRepositoryID: rid.String(), Consent: storageops.Consent{Token: foreign.Token}}); !errors.As(err, &ref) || ref.Stage != "assessment_stale" {
		t.Fatalf("a token of another key: %v", err)
	}
	if len(audited) != 1 || audited[0].FailureStage != "assessment_stale" {
		t.Fatalf("the refusal's audit = %+v", audited)
	}
	spec := ops.AdoptSpec{ExpectedRepositoryID: rid.String(), Consent: storageops.Consent{Token: assessed.Token}}
	if _, err := svc.AdoptPrimary(w.dl(), req("t1"), spec); err != nil {
		t.Fatalf("a setup_primary token from the storage service was refused: %v", err)
	}
	if !w.primary().Found {
		t.Fatal("the adoption registered no Primary")
	}
}
