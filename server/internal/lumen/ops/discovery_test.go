package ops

import (
	"errors"
	"testing"
	"time"

	"github.com/edwinzhancn/lumen-sdk/pkg/discovery"
	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	pb "github.com/edwinzhancn/lumen-sdk/proto/home_native/v2"

	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
)

// The domain spells the contracts out so it needs no SDK; this is the check
// that they are the SDK's.
func TestContractTextsAreTheSDKs(t *testing.T) {
	pairs := [][2]string{
		{lumen.ContractEmbedText, homenative.ContractEmbedText},
		{lumen.ContractEmbedImage, homenative.ContractEmbedImage},
		{lumen.ContractClassifyImage, homenative.ContractClassifyImage},
		{lumen.ContractFaceRecognize, homenative.ContractFaceRecognize},
		{lumen.ContractOCR, homenative.ContractOCR},
		{lumen.AttrEmbeddingSpace, homenative.AttrEmbeddingSpace},
		{lumen.AttrClassifyDomain, homenative.AttrClassifyDomain},
		{string(lumen.StateDisabled), string(discovery.BackendDisabled)},
		{string(lumen.StateStarting), string(discovery.BackendStarting)},
		{string(lumen.StateHealthy), string(discovery.BackendHealthy)},
		{string(lumen.StateDegraded), string(discovery.BackendDegraded)},
		{lumen.OutcomeSuccess, string(discovery.ScanOutcomeSuccess)},
		{lumen.OutcomeFailed, string(discovery.ScanOutcomeFailed)},
		{lumen.OutcomeTimedOut, string(discovery.ScanOutcomeTimedOut)},
		{lumen.OutcomeCancelled, string(discovery.ScanOutcomeCancelled)},
	}
	for _, p := range pairs {
		if p[0] != p[1] {
			t.Errorf("%q != SDK %q", p[0], p[1])
		}
	}
}

func disabledCfg(c clock.Clock) Config { return Config{Clock: c} }

func TestDisabledDiscoveryAnswersAsDisabled(t *testing.T) {
	now := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	d, err := New(disabledCfg(clock.NewFake(now)))
	if err != nil {
		t.Fatal(err)
	}
	if d.Enabled() {
		t.Fatal("a disabled manifest built an SDK client")
	}
	img, _ := lumen.NewEncodedImage([]byte{1}, "image/jpeg")
	if _, err := d.OCR(wait.Deadline{}, img); !errors.Is(err, lumen.ErrDisabled) {
		t.Fatalf("OCR = %v", err)
	}
	if _, err := d.EmbedText(wait.Deadline{}, "x", ""); !errors.Is(err, lumen.ErrDisabled) {
		t.Fatalf("EmbedText = %v", err)
	}
	for _, task := range lumen.Tasks {
		if d.Available(task) {
			t.Fatalf("%s available", task)
		}
	}
	if s := d.Snapshot(); s.State != lumen.StateDisabled || !s.CapturedAt.Equal(now) || len(s.Backends) != 1 || s.Backends[0].Source != "lumen" {
		t.Fatalf("snapshot = %+v", s)
	}
}

func staticCfg(c clock.Clock) Config {
	return Config{Clock: c, Lumen: config.LumenConfig{
		DiscoveryEnabled: true, DiscoveryStaticNodes: []string{"127.0.0.1:1"}, DiscoveryServiceType: "_homenative._tcp",
		DiscoveryDomain: "local", DeploymentID: "t", ResolveTimeout: time.Second, ConnectTimeout: time.Hour, ScanInterval: time.Hour,
	}}
}

// Before Run nothing has started: no node, no task, and the build did not
// wait for anything (INV-74).
func TestEnabledDiscoveryBeforeRun(t *testing.T) {
	d, err := New(staticCfg(clock.NewFake(time.Unix(100, 0))))
	if err != nil {
		t.Fatal(err)
	}
	if !d.Enabled() {
		t.Fatal("no client for an enabled manifest")
	}
	if d.Available(lumen.TaskOCR) || d.Available("not-a-task") {
		t.Fatal("a task is available with no node")
	}
	s := d.Snapshot()
	if len(s.Nodes) != 0 || !s.CapturedAt.Equal(time.Unix(100, 0).UTC()) {
		t.Fatalf("snapshot = %+v", s)
	}
}

func TestEnabledWithoutSourceFails(t *testing.T) {
	cfg := staticCfg(clock.NewFake(time.Unix(0, 0)))
	cfg.Lumen.DiscoveryStaticNodes = nil
	if _, err := New(cfg); err == nil {
		t.Fatal("an enabled integration with no source was built")
	}
}

// Run returns when the group stops, even while Start is still waiting for a
// first node (the connect timeout here is an hour). A Run that hung would block
// the join; fake time cannot bound it (the waiter is the one that advances it),
// so the test binary's -timeout does (amendment 410).
func TestRunReturnsOnStop(t *testing.T) {
	fk := clock.NewFake(time.Unix(0, 0))
	d, err := New(staticCfg(fk))
	if err != nil {
		t.Fatal(err)
	}
	g := run.NewGroup(fk)
	g.Go("lumen-discovery", d.Run)
	g.Stop()
	if j, err := g.Wait(wait.Quiesce.Start(fk)); err != nil || j.IsZero() {
		t.Fatalf("Wait = %v, %v", j, err)
	}
}

func TestNodeMapping(t *testing.T) {
	seen := time.Unix(50, 0)
	n := node(homenative.Node{
		ID: "n1", Address: "10.0.0.1:50051", Sources: []string{"static"}, LastObserved: seen,
		Descriptor: &pb.NodeDescriptor{
			Node: &pb.NodeInfo{Software: "lumi/0.1.0"},
			Offerings: []*pb.Offering{
				{Contract: homenative.ContractOCR, Model: &pb.ModelRef{Id: "ocr-1"}},
				{Contract: homenative.ContractClassifyImage, Model: &pb.ModelRef{Id: "bio"}, Attributes: map[string]string{homenative.AttrClassifyDomain: "species"}},
			},
		},
	})
	if !n.Described || n.Version != "lumi/0.1.0" || n.ID != "n1" || n.Address != "10.0.0.1:50051" || !n.LastObserved.Equal(seen) {
		t.Fatalf("node = %+v", n)
	}
	got := lumen.NodeTasks(n)
	if len(got) != 2 || got[0] != (lumen.NodeTask{Task: lumen.TaskSpeciesClassify, Model: "bio"}) || got[1] != (lumen.NodeTask{Task: lumen.TaskOCR, Model: "ocr-1"}) {
		t.Fatalf("tasks = %v", got)
	}
	if c := lumen.Count([]lumen.Node{n}); c.Active != 1 || c.Discovered != 1 {
		t.Fatalf("counts = %+v", c)
	}
	if u := node(homenative.Node{ID: "n2"}); u.Described || lumen.Classify(u).Transport != lumen.TransportConnecting {
		t.Fatalf("undescribed node = %+v", u)
	}
}

func TestBackendMapping(t *testing.T) {
	at := time.Unix(9, 0)
	b := backend(discovery.ResolverStatus{
		Source: "static", State: discovery.BackendDegraded, LastScanStartedAt: at, ConsecutiveFailures: 3,
		LastErrorCode: "resolve_failed", MatchedCount: 1, RejectedCount: 2, LastOutcome: discovery.ScanOutcomeFailed,
	})
	if b.Source != "static" || b.State != lumen.StateDegraded || !b.LastScanStartedAt.Equal(at) || b.ConsecutiveFailures != 3 ||
		b.LastErrorCode != "resolve_failed" || b.MatchedCount != 1 || b.RejectedCount != 2 || b.LastOutcome != "failed" {
		t.Fatalf("backend = %+v", b)
	}
}
