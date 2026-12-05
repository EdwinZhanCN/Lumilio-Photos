//go:build darwin || linux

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

	control "github.com/edwinzhancn/lumen-sdk/proto/lumi/control/v2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

func TestExecFactoryPublishesUnexpectedChildExitAndReleasesOwner(t *testing.T) {
	ownerPath := filepath.Join(t.TempDir(), "owner.lock")
	process, err := (ExecFactory{
		Binary: "/usr/bin/true", OwnerLock: ownerPath, Endpoint: "test",
		Probe: func(context.Context, string, string) error { return nil },
	}).Start(context.Background(), 1, "test")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	select {
	case err := <-process.Done:
		if err != nil {
			t.Fatalf("child exit: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("child exit was not published")
	}
	select {
	case <-process.Lifetime.Done():
	default:
		t.Fatal("process lifetime remained active after exit")
	}
	owner, err := AcquireOwnerLock(ownerPath)
	if err != nil {
		t.Fatalf("owner lock was not released: %v", err)
	}
	_ = owner.Close()
}

// managedControlServer is the control API of the lumid that CurrentFactory
// starts: nothing answers the external-node probe, then instance "managed"
// serves.
type managedControlServer struct {
	control.UnimplementedControlServer
	calls atomic.Uint64
}

func (s *managedControlServer) snapshot(phase control.Phase) *control.StatusSnapshot {
	return &control.StatusSnapshot{
		InstanceId: "managed", Version: OfficialReleaseVersion, Phase: phase,
		Models: []*control.ModelStatus{{Backend: "cpu", Phase: control.ModelPhase_MODEL_PHASE_READY}},
	}
}

func (s *managedControlServer) GetStatus(context.Context, *emptypb.Empty) (*control.StatusSnapshot, error) {
	if s.calls.Add(1) == 1 {
		return nil, status.Error(codes.Unavailable, "not started")
	}
	return s.snapshot(control.Phase_PHASE_READY), nil
}

func (s *managedControlServer) WatchStatus(_ *emptypb.Empty, stream grpc.ServerStreamingServer[control.StatusSnapshot]) error {
	if err := stream.Send(s.snapshot(control.Phase_PHASE_READY)); err != nil {
		return err
	}
	<-stream.Context().Done()
	return nil
}

// TestCurrentFactoryFollowsTheInstanceItStarted is the regression for a watch
// and failure monitor that started before the handshake had learned the
// instance ID: they dropped every status and stopped a healthy lumid.
func TestCurrentFactoryFollowsTheInstanceItStarted(t *testing.T) {
	controlEndpoint := controlServer(t, &managedControlServer{})
	host, port, _ := net.SplitHostPort(controlEndpoint)
	number, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	root := installFakeRelease(t)
	supervisor := filepath.Join(t.TempDir(), "supervisor")
	if err := os.WriteFile(supervisor, []byte("#!/bin/sh\nexec sleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	process, err := CurrentFactory{
		Root: root, ConfigPath: filepath.Join(root, "home", "lumid.toml"), OwnerLock: filepath.Join(root, "owner.lock"),
		Endpoint: net.JoinHostPort(host, strconv.Itoa(number-1)), SupervisorBinary: supervisor,
		StopBudget: 100 * time.Millisecond,
	}.Start(context.Background(), 1, "cpu")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		process.Cancel()
		<-process.Lifetime.Done()
	})
	select {
	case <-process.Ready:
	case <-time.After(5 * time.Second):
		t.Fatal("the handshake did not report")
	}
	select {
	case update, ok := <-process.Status:
		if !ok || !update.InferenceReady || update.Phase != dto.LumenControlReady {
			t.Fatalf("status = %+v, %v", update, ok)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no status of the managed instance arrived")
	}
	select {
	case <-process.Lifetime.Done():
		t.Fatal("the failure monitor stopped a healthy node")
	case <-time.After(2500 * time.Millisecond):
	}
}
