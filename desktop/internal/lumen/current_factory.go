package lumen

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"desktop/internal/control/dto"
	controlv2 "github.com/edwinzhancn/lumen-sdk/proto/lumi/control/v2"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/emptypb"
)

type CurrentFactory struct {
	Root             string
	ConfigPath       string
	OwnerLock        string
	Endpoint         string
	SupervisorBinary string
	Prepare          func(ctx context.Context, profile, hubBinary string) error
}

// Start resolves current.json for every generation so a newly installed Hub
// can start without restarting Desktop and an old version is never selected by
// directory scanning or PATH lookup.
func (f CurrentFactory) Start(ctx context.Context, id uint64, profile string) (Process, error) {
	current, err := LoadCurrent(f.Root)
	if err != nil {
		return Process{}, err
	}
	if current.Profile != profile {
		return Process{}, fmt.Errorf("installed Lumi profile %q does not match requested profile %q", current.Profile, profile)
	}
	hubBinary, err := safeJoin(f.Root, current.Binary)
	if err != nil {
		return Process{}, err
	}
	if f.Prepare != nil {
		if err := f.Prepare(ctx, profile, hubBinary); err != nil {
			return Process{}, fmt.Errorf("prepare Lumi configuration: %w", err)
		}
	}
	supervisor := f.SupervisorBinary
	if supervisor == "" {
		supervisor, err = os.Executable()
		if err != nil {
			return Process{}, err
		}
	}
	endpoint := f.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	control, err := localControlEndpoint(endpoint)
	if err != nil {
		return Process{}, err
	}
	var instanceID string
	process, err := (ExecFactory{
		Binary:       supervisor,
		Args:         SupervisorArgs(hubBinary, f.ConfigPath),
		WorkDir:      filepath.Dir(hubBinary),
		OwnerLock:    f.OwnerLock,
		Profile:      profile,
		Endpoint:     endpoint,
		Probe:        captureControlReadiness(control, current.Version, &instanceID),
		ProbeTimeout: ReadyBudget,
	}).Start(ctx, id, profile)
	if err != nil {
		return Process{}, err
	}
	lifetime := process.Lifetime
	if lifetime == nil {
		lifetime = ctx
	}
	process.Status = watchControlStatus(lifetime, control, current.Version, profile, instanceID)
	go monitorControlFailure(lifetime, control, current.Version, profile, instanceID, process.Cancel)
	return process, nil
}

func localControlEndpoint(inferenceEndpoint string) (string, error) {
	host, rawPort, err := net.SplitHostPort(inferenceEndpoint)
	if err != nil {
		return "", fmt.Errorf("invalid Lumi inference endpoint: %w", err)
	}
	address := net.ParseIP(host)
	port, err := strconv.ParseUint(rawPort, 10, 16)
	if err != nil || port < 1 || port >= 65535 || address == nil || !address.IsLoopback() {
		return "", fmt.Errorf("invalid managed Lumi inference endpoint %q", inferenceEndpoint)
	}
	return net.JoinHostPort(host, strconv.FormatUint(port+1, 10)), nil
}

func captureControlReadiness(endpoint, expectedVersion string, instanceID *string) ReadinessProbe {
	return func(ctx context.Context, profile, _ string) error {
		connection, err := grpc.NewClient(endpoint, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			return err
		}
		defer connection.Close()
		client := controlv2.NewControlClient(connection)
		var lastErr error
		for {
			probeCtx, cancel := context.WithTimeout(ctx, time.Second)
			status, callErr := client.GetStatus(probeCtx, &emptypb.Empty{})
			cancel()
			if callErr == nil {
				if err := validateControlStatus(status, expectedVersion, profile); err != nil {
					return err
				}
				*instanceID = status.GetInstanceId()
				return nil
			}
			lastErr = callErr
			select {
			case <-ctx.Done():
				if lastErr != nil {
					return fmt.Errorf("Lumi control plane unavailable: %w", lastErr)
				}
				return ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
}

func validateControlStatus(status *controlv2.StatusSnapshot, expectedVersion, expectedProfile string) error {
	if err := validateControlIdentity(status, expectedVersion, expectedProfile); err != nil {
		return err
	}
	if status.GetPhase() == controlv2.Phase_PHASE_FAILED {
		return fmt.Errorf("Lumi startup failed: %s", strings.TrimSpace(status.GetError()))
	}
	if status.GetPhase() == controlv2.Phase_PHASE_UNSPECIFIED || status.GetPhase() == controlv2.Phase_PHASE_STOPPING {
		return fmt.Errorf("Lumi control plane reported invalid startup phase %s", status.GetPhase())
	}
	return nil
}

func validateControlIdentity(status *controlv2.StatusSnapshot, expectedVersion, expectedProfile string) error {
	if status == nil {
		return errors.New("Lumi control plane returned no status")
	}
	actualVersion := strings.TrimPrefix(strings.TrimSpace(status.GetVersion()), "v")
	wantVersion := strings.TrimPrefix(strings.TrimSpace(expectedVersion), "v")
	if actualVersion == "" || actualVersion != wantVersion {
		return fmt.Errorf("Lumi control plane version %q does not match installed version %q", status.GetVersion(), expectedVersion)
	}
	wantBackend := releaseProfileBackend(expectedProfile)
	if status.GetInstanceId() == "" {
		return errors.New("Lumi control plane did not identify the process")
	}
	for _, model := range status.GetModels() {
		if wantBackend != "" && model.GetBackend() == wantBackend {
			return nil
		}
	}
	return fmt.Errorf("Lumi control plane does not offer backend %q", wantBackend)
}

func watchControlStatus(ctx context.Context, endpoint, version, profile, instanceID string) <-chan dto.LumenControlStatus {
	updates := make(chan dto.LumenControlStatus, 1)
	go func() {
		defer close(updates)
		for ctx.Err() == nil {
			connection, err := grpc.NewClient(endpoint, grpc.WithTransportCredentials(insecure.NewCredentials()))
			if err == nil {
				stream, streamErr := controlv2.NewControlClient(connection).WatchStatus(ctx, &emptypb.Empty{})
				if streamErr == nil {
					for {
						status, receiveErr := stream.Recv()
						if receiveErr != nil {
							break
						}
						if status.GetInstanceId() != instanceID || validateControlIdentity(status, version, profile) != nil {
							continue
						}
						publishLatestControlStatus(updates, controlStatusDTO(status))
					}
				}
				_ = connection.Close()
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(300 * time.Millisecond):
			}
		}
	}()
	return updates
}

func publishLatestControlStatus(updates chan dto.LumenControlStatus, status dto.LumenControlStatus) {
	select {
	case updates <- status:
		return
	default:
	}
	select {
	case <-updates:
	default:
	}
	select {
	case updates <- status:
	default:
	}
}

func controlStatusDTO(status *controlv2.StatusSnapshot) dto.LumenControlStatus {
	result := dto.LumenControlStatus{
		Connected: true, Phase: controlPhaseDTO(status.GetPhase()),
		InferenceReady: status.GetPhase() == controlv2.Phase_PHASE_READY,
		Version:        status.GetVersion(), Sequence: status.GetSequence(),
	}
	if message := strings.TrimSpace(status.GetError()); message != "" {
		result.Error = &dto.Error{Code: dto.ErrorRuntimeNotReady, Message: message}
	}
	if started := status.GetStartedAt(); started != nil {
		result.StartedAtUnixMS = started.AsTime().UnixMilli()
	}
	result.Services = make([]dto.LumenServiceStatus, 0, len(status.GetModels()))
	for _, model := range status.GetModels() {
		if result.Backend == "" {
			result.Backend = model.GetBackend()
		}
		item := dto.LumenServiceStatus{Service: model.GetModel().GetId(), Phase: modelPhaseDTO(model.GetPhase())}
		if download := model.GetDownload(); download != nil && result.Download == nil {
			result.Download = &dto.LumenDownloadProgress{Model: item.Service,
				BytesDone: download.GetBytesDone(), BytesTotal: download.GetBytesTotal()}
		}
		if message := strings.TrimSpace(model.GetError()); message != "" {
			item.Error = &dto.Error{Code: dto.ErrorRuntimeNotReady, Message: message}
		}
		result.Services = append(result.Services, item)
	}

	return result
}

func controlPhaseDTO(phase controlv2.Phase) dto.LumenControlPhase {
	switch phase {
	case controlv2.Phase_PHASE_STARTING:
		return dto.LumenControlStarting
	case controlv2.Phase_PHASE_READY:
		return dto.LumenControlReady
	case controlv2.Phase_PHASE_FAILED:
		return dto.LumenControlFailed
	case controlv2.Phase_PHASE_STOPPING:
		return dto.LumenControlStopping
	default:
		return dto.LumenControlUnspecified
	}
}

func modelPhaseDTO(phase controlv2.ModelPhase) dto.LumenControlPhase {
	switch phase {
	case controlv2.ModelPhase_MODEL_PHASE_DOWNLOADING:
		return dto.LumenControlDownloading
	case controlv2.ModelPhase_MODEL_PHASE_LOADING:
		return dto.LumenControlLoading
	case controlv2.ModelPhase_MODEL_PHASE_WARMING_UP:
		return dto.LumenControlWarmup
	case controlv2.ModelPhase_MODEL_PHASE_READY:
		return dto.LumenControlReady
	case controlv2.ModelPhase_MODEL_PHASE_FAILED:
		return dto.LumenControlFailed
	default:
		return dto.LumenControlUnspecified
	}
}

func readControlLogs(ctx context.Context, endpoint string, backlog uint32, minLevel string) ([]dto.LumenLogEntry, error) {
	control, err := localControlEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	connection, err := grpc.NewClient(control, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	defer connection.Close()
	stream, err := controlv2.NewControlClient(connection).TailLogs(ctx, &controlv2.TailLogsRequest{
		BacklogLines: backlog, MinSeverity: controlv2.Severity(controlv2.Severity_value["SEVERITY_"+strings.ToUpper(minLevel)]),
	})
	if err != nil {
		return nil, err
	}
	logs := make([]dto.LumenLogEntry, 0, backlog)
	for {
		entry, receiveErr := stream.Recv()
		if errors.Is(receiveErr, io.EOF) {
			return logs, nil
		}
		if receiveErr != nil {
			return nil, receiveErr
		}
		logs = append(logs, dto.LumenLogEntry{
			TimeUnixMS: entry.GetTimestamp().AsTime().UnixMilli(), Level: strings.TrimPrefix(entry.GetSeverity().String(), "SEVERITY_"),
			Target: entry.GetTarget(), Message: entry.GetMessage(),
		})
	}
}

func monitorControlFailure(ctx context.Context, endpoint, version, profile, instanceID string, stop context.CancelFunc) {
	connection, err := grpc.NewClient(endpoint, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return
	}
	defer connection.Close()
	client := controlv2.NewControlClient(connection)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			probeCtx, cancel := context.WithTimeout(ctx, time.Second)
			status, callErr := client.GetStatus(probeCtx, &emptypb.Empty{})
			cancel()
			if callErr != nil {
				continue
			}
			if validateControlStatus(status, version, profile) != nil || status.GetInstanceId() != instanceID {
				if stop != nil {
					stop()
				}
				return
			}
		}
	}
}

func releaseProfileBackend(profile string) string {
	switch {
	case strings.HasSuffix(profile, "-metal"):
		return "metal"
	case strings.HasSuffix(profile, "-gpu"):
		return "vulkan"
	case strings.HasSuffix(profile, "-cpu"):
		return "cpu"
	default:
		return ""
	}
}

var _ Factory = CurrentFactory{}
