package lumen

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"desktop/internal/control/dto"
	"desktop/internal/operation"

	pb "github.com/edwinzhancn/lumen-sdk/proto/home_native/v2"
	control "github.com/edwinzhancn/lumen-sdk/proto/lumi/control/v2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestValidateControlStatusMatchesPinnedRelease(t *testing.T) {
	status := &control.StatusSnapshot{
		InstanceId: "lumi-test", Phase: control.Phase_PHASE_STARTING, Version: "0.1.1",
		Models: []*control.ModelStatus{{Backend: "metal"}},
	}
	if err := validateControlStatus(status, "v0.1.1", "metal"); err != nil {
		t.Fatal(err)
	}
	if err := validateControlStatus(status, "v0.1.1", "cpu"); err == nil {
		t.Fatal("unexpected runtime accepted")
	}
	if err := validateControlStatus(status, "v0.1.2", "metal"); err == nil {
		t.Fatal("unexpected version accepted")
	}
	status.Phase = control.Phase_PHASE_FAILED
	if err := validateControlStatus(status, "v0.1.1", "metal"); err == nil {
		t.Fatal("failed process accepted")
	}
}

func TestControlStatusDTOCarriesPerModelProgressAndFailure(t *testing.T) {
	status := &control.StatusSnapshot{
		InstanceId: "lumi-test", Phase: control.Phase_PHASE_READY, Version: "0.1.1", Sequence: 4,
		StartedAt: timestamppb.New(time.Unix(40, 0)),
		Models: []*control.ModelStatus{
			{Model: &pb.ModelRef{Id: "siglip"}, Phase: control.ModelPhase_MODEL_PHASE_READY, Backend: "metal"},
			{Model: &pb.ModelRef{Id: "other"}, Phase: control.ModelPhase_MODEL_PHASE_FAILED, Error: "missing"},
		},
	}
	result := controlStatusDTO(status)
	if !result.InferenceReady || result.Sequence != 4 || result.StartedAtUnixMS != 40000 ||
		len(result.Services) != 2 || result.Services[1].Phase != dto.LumenControlFailed || result.Services[1].Error == nil {
		t.Fatalf("unexpected v2 status mapping: %+v", result)
	}
}

func TestWatchControlStatusResubscribesForSameInstance(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	defer server.Stop()
	control.RegisterControlServer(server, &reconnectControlServer{})
	go func() { _ = server.Serve(listener) }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	updates := make(chan dto.LumenControlStatus, 1)
	go watchControlStatus(ctx, listener.Addr().String(), "v0.1.1", "cpu", "managed", updates)
	for _, want := range []uint64{1, 2} {
		select {
		case update := <-updates:
			if update.Sequence != want {
				t.Fatalf("read sequence %d, want %d", update.Sequence, want)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for status sequence %d", want)
		}
	}
}

type reconnectControlServer struct {
	control.UnimplementedControlServer
	subscriptions atomic.Uint64
}

func (s *reconnectControlServer) WatchStatus(_ *emptypb.Empty, stream grpc.ServerStreamingServer[control.StatusSnapshot]) error {
	sequence := s.subscriptions.Add(1)
	status := &control.StatusSnapshot{
		InstanceId: "managed", Version: "0.1.1", Sequence: sequence,
		Phase: control.Phase_PHASE_READY, Models: []*control.ModelStatus{{Backend: "cpu"}},
	}
	if sequence == 2 {
		if err := stream.Send(&control.StatusSnapshot{
			InstanceId: "replacement", Version: status.Version, Sequence: 100,
			Phase: status.Phase, Models: status.Models,
		}); err != nil {
			return err
		}
	}
	return stream.Send(status)
}

// controlServer serves a Lumi control endpoint on loopback for a test.
func controlServer(t *testing.T, implementation control.ControlServer) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	control.RegisterControlServer(server, implementation)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return listener.Addr().String()
}

type shutdownControlServer struct {
	control.UnimplementedControlServer
	token    string
	shutdown chan struct{}
}

func (s *shutdownControlServer) GetStatus(context.Context, *emptypb.Empty) (*control.StatusSnapshot, error) {
	return &control.StatusSnapshot{InstanceId: "standalone", Version: "0.1.2", Phase: control.Phase_PHASE_READY}, nil
}

func (s *shutdownControlServer) Shutdown(ctx context.Context, _ *control.ShutdownRequest) (*emptypb.Empty, error) {
	values := metadata.ValueFromIncomingContext(ctx, "authorization")
	if len(values) != 1 || values[0] != "Bearer "+s.token {
		return nil, status.Error(codes.Unauthenticated, "bad token")
	}
	close(s.shutdown)
	return &emptypb.Empty{}, nil
}

func TestGracefulStopShutsLumidDownWithItsToken(t *testing.T) {
	server := &shutdownControlServer{token: "secret", shutdown: make(chan struct{})}
	endpoint := controlServer(t, server)
	tokenPath := filepath.Join(t.TempDir(), "lumid.token")
	if err := os.WriteFile(tokenPath, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lifetime, exited := context.WithCancel(context.Background())
	forced := make(chan struct{})
	stop := gracefulStop(lifetime, endpoint, tokenPath, 5*time.Second, func() { close(forced) })
	stop()
	stop() // A second stop is the same request.
	select {
	case <-server.shutdown:
	case <-time.After(5 * time.Second):
		t.Fatal("lumid received no Shutdown")
	}
	select {
	case <-forced:
		t.Fatal("the process tree was killed before lumid exited")
	case <-time.After(100 * time.Millisecond):
	}
	exited()
	select {
	case <-forced:
	case <-time.After(5 * time.Second):
		t.Fatal("the stop did not finish after lumid exited")
	}
}

func TestGracefulStopKillsWhenShutdownIsRefused(t *testing.T) {
	server := &shutdownControlServer{token: "secret", shutdown: make(chan struct{})}
	endpoint := controlServer(t, server)
	tokenPath := filepath.Join(t.TempDir(), "lumid.token")
	if err := os.WriteFile(tokenPath, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	forced := make(chan struct{})
	gracefulStop(context.Background(), endpoint, tokenPath, time.Hour, func() { close(forced) })()
	select {
	case <-forced:
	case <-time.After(5 * time.Second):
		t.Fatal("a refused Shutdown did not fall back to killing the process tree")
	}
}

func TestExternalNodeIsReportedBeforeStarting(t *testing.T) {
	endpoint := controlServer(t, &shutdownControlServer{})
	version, running := externalNode(context.Background(), endpoint)
	if !running || version != "0.1.2" {
		t.Fatalf("external node = %q, %v", version, running)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	free := listener.Addr().String()
	_ = listener.Close()
	if _, running := externalNode(context.Background(), free); running {
		t.Fatal("a closed port was reported as a node")
	}
}

func TestCurrentFactoryRefusesToStartBesideAnExternalNode(t *testing.T) {
	endpoint := controlServer(t, &shutdownControlServer{})
	host, port, _ := net.SplitHostPort(endpoint)
	control, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	root := installFakeRelease(t)
	prepared := false
	_, err = CurrentFactory{
		Root: root, ConfigPath: filepath.Join(root, "home", "lumid.toml"), OwnerLock: filepath.Join(root, "owner.lock"),
		Endpoint: net.JoinHostPort(host, strconv.Itoa(control-1)),
		Prepare:  func(context.Context, string, string) error { prepared = true; return nil },
	}.Start(context.Background(), 1, "cpu")
	if operation.ErrorCodeOf(err) != dto.ErrorLumenExternal {
		t.Fatalf("start beside an external node = %v", err)
	}
	if prepared {
		t.Fatal("the configuration was rewritten for a node that cannot start")
	}
}
