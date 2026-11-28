package lumen

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"desktop/internal/control/dto"

	pb "github.com/edwinzhancn/lumen-sdk/proto/home_native/v2"
	control "github.com/edwinzhancn/lumen-sdk/proto/lumi/control/v2"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestValidateControlStatusMatchesPinnedRelease(t *testing.T) {
	status := &control.StatusSnapshot{
		InstanceId: "lumi-test", Phase: control.Phase_PHASE_STARTING, Version: "0.1.1",
		Models: []*control.ModelStatus{{Backend: "metal"}},
	}
	if err := validateControlStatus(status, "v0.1.1", "darwin-arm64-metal"); err != nil {
		t.Fatal(err)
	}
	if err := validateControlStatus(status, "v0.1.1", "darwin-arm64-cpu"); err == nil {
		t.Fatal("unexpected backend accepted")
	}
	if err := validateControlStatus(status, "v0.1.2", "darwin-arm64-metal"); err == nil {
		t.Fatal("unexpected version accepted")
	}
	status.Phase = control.Phase_PHASE_FAILED
	if err := validateControlStatus(status, "v0.1.1", "darwin-arm64-metal"); err == nil {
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
	updates := watchControlStatus(ctx, listener.Addr().String(), "v0.1.1", "darwin-arm64-cpu", "managed")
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
