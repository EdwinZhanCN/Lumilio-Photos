package system

import (
	"context"
	"net/http"
	"sort"
	"time"

	"server/internal/api/httpx"
	"server/internal/lumen"

	"github.com/danielgtaylor/huma/v2"
	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
)

type capabilitiesOutput struct{ Body CapabilitiesResponseDTO }

type lumenRuntimeOutput struct{ Body LumenRuntimeDTO }

func registerCapabilities(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/capabilities",
		Summary:     "Get public runtime capabilities",
		Description: "Return a de-sensitized view of backend ML and LLM runtime capabilities without exposing secrets.",
		Tags:        []string{"capabilities"},
		Guards:      []httpx.Guard{httpx.OptionalAuth},
		Success:     "Capabilities retrieved successfully",
	}, func(ctx context.Context, _ *struct{}) (*capabilitiesOutput, error) {
		response, err := capabilities(ctx, deps)
		if err != nil {
			return nil, err
		}
		return &capabilitiesOutput{Body: response}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/admin/lumen/runtime",
		Summary:     "Get Lumen runtime diagnostics",
		Description: "Return bounded per-backend and per-node Lumen runtime diagnostics for administrators.",
		Tags:        []string{"capabilities"},
		Guards:      []httpx.Guard{httpx.Auth, httpx.Admin, httpx.Initialized},
		Success:     "Lumen runtime diagnostics retrieved successfully",
	}, func(context.Context, *struct{}) (*lumenRuntimeOutput, error) {
		snapshot := lumen.NewDisabled().RuntimeSnapshot()
		if deps.Lumen != nil {
			snapshot = deps.Lumen.RuntimeSnapshot()
		}
		return &lumenRuntimeOutput{Body: lumenRuntimeDTO(snapshot)}, nil
	})
}

// capabilities is the de-sensitized runtime view: Lumen discovery and task
// availability, and whether the Agent can run.
func capabilities(ctx context.Context, deps Deps) (CapabilitiesResponseDTO, error) {
	systemSettings, err := deps.Settings.GetSystemSettings(ctx)
	if err != nil {
		return CapabilitiesResponseDTO{}, err
	}

	effectiveMLConfig, err := deps.Settings.GetEffectiveMLConfig(ctx)
	if err != nil {
		return CapabilitiesResponseDTO{}, err
	}

	runtimeSnapshot := lumen.NewDisabled().RuntimeSnapshot()
	taskAvailability := make(map[string]bool, len(lumen.Tasks))
	if deps.Lumen != nil {
		runtimeSnapshot = deps.Lumen.RuntimeSnapshot()
		for _, task := range lumen.Tasks {
			taskAvailability[task] = deps.Lumen.IsTaskAvailable(task)
		}
	}
	counts := countLumenNodes(runtimeSnapshot.Nodes)

	llmConfigured := systemSettings.LLM.IsConfigured()
	llmAvailability := "ready"
	if !systemSettings.LLM.AgentEnabled {
		llmAvailability = "disabled"
	} else if !llmConfigured {
		llmAvailability = "not_configured"
	}

	response := CapabilitiesResponseDTO{
		ML: MLCapabilitiesDTO{
			DiscoveryState:        string(runtimeSnapshot.DiscoveryState),
			DiscoveredNodeCount:   counts.Discovered,
			ActiveNodeCount:       counts.Active,
			ConnectingNodeCount:   counts.Connecting,
			UnavailableNodeCount:  counts.Unavailable,
			PendingNodeCount:      counts.Pending,
			IncompatibleNodeCount: counts.Incompatible,
			Tasks: MLTaskSetDTO{
				SemanticImageEmbed: MLTaskCapabilityDTO{
					Enabled:   effectiveMLConfig.SemanticEnabled,
					Available: taskAvailability[lumen.TaskSemanticImageEmbed],
				},
				SemanticTextEmbed: MLTaskCapabilityDTO{
					Enabled:   effectiveMLConfig.SemanticEnabled,
					Available: taskAvailability[lumen.TaskSemanticTextEmbed],
				},
				BioClipClassify: MLTaskCapabilityDTO{
					Enabled:   effectiveMLConfig.BioCLIPEnabled,
					Available: taskAvailability[lumen.TaskSpeciesClassify],
				},
				OCR: MLTaskCapabilityDTO{
					Enabled:   effectiveMLConfig.OCREnabled,
					Available: taskAvailability[lumen.TaskOCR],
				},
				FaceRecognition: MLTaskCapabilityDTO{
					Enabled:   effectiveMLConfig.FaceEnabled,
					Available: taskAvailability[lumen.TaskFaceRecognition],
				},
			},
		},
		LLM: LLMCapabilitiesDTO{
			Availability: llmAvailability,
			AgentEnabled: systemSettings.LLM.AgentEnabled,
			Configured:   llmConfigured,
			Provider:     systemSettings.LLM.Provider,
			ModelName:    systemSettings.LLM.ModelName,
		},
	}

	return response, nil
}

func lumenRuntimeDTO(snapshot lumen.RuntimeSnapshot) LumenRuntimeDTO {
	result := LumenRuntimeDTO{
		CapturedAt:     snapshot.CapturedAt,
		DiscoveryState: string(snapshot.DiscoveryState),
		Counts:         countLumenNodes(snapshot.Nodes),
		Backends:       make([]LumenBackendStatusDTO, 0, len(snapshot.Backends)),
		Nodes:          make([]LumenNodeRuntimeDTO, 0, len(snapshot.Nodes)),
	}
	for _, backend := range snapshot.Backends {
		result.Backends = append(result.Backends, LumenBackendStatusDTO{
			Source:              backend.Source,
			State:               string(backend.State),
			LastScanStartedAt:   optionalTime(backend.LastScanStartedAt),
			LastScanCompletedAt: optionalTime(backend.LastScanCompletedAt),
			LastScanSucceededAt: optionalTime(backend.LastScanSucceededAt),
			NextScanAt:          optionalTime(backend.NextScanAt),
			ConsecutiveFailures: backend.ConsecutiveFailures,
			LastErrorCode:       backend.LastErrorCode,
			MatchedCount:        backend.MatchedCount,
			RejectedCount:       backend.RejectedCount,
			LastOutcome:         string(backend.LastOutcome),
		})
	}
	for _, node := range snapshot.Nodes {
		state := classifyLumenNode(node)
		result.Nodes = append(result.Nodes, LumenNodeRuntimeDTO{
			ID:             node.ID,
			Endpoint:       node.Address,
			Sources:        append([]string(nil), node.Sources...),
			LastObservedAt: optionalTime(node.LastObserved),
			Transport:      state.transport,
			Compatibility:  state.compatibility,
			Version:        node.Descriptor.GetNode().GetSoftware(),
			ErrorCode:      state.errorCode,
			Tasks:          lumenNodeTasks(node),
		})
	}
	sort.Slice(result.Backends, func(i, j int) bool { return result.Backends[i].Source < result.Backends[j].Source })
	sort.Slice(result.Nodes, func(i, j int) bool { return result.Nodes[i].ID < result.Nodes[j].ID })
	return result
}

type lumenNodeState struct {
	transport, compatibility, errorCode string
}

// classifyLumenNode reports whether a node is reachable and whether it speaks
// a supported protocol version. A node without a descriptor is still
// connecting, or unavailable once an attempt to reach it has failed.
func classifyLumenNode(node homenative.Node) lumenNodeState {
	switch {
	case node.Descriptor == nil && node.LastError != "":
		return lumenNodeState{"unavailable", "pending", "transport_unavailable"}
	case node.Descriptor == nil:
		return lumenNodeState{"connecting", "pending", ""}
	case node.Problem != "":
		return lumenNodeState{"ready", "incompatible", "protocol_incompatible"}
	default:
		return lumenNodeState{"ready", "compatible", ""}
	}
}

// countLumenNodes counts nodes by state. An active node is compatible and
// offers at least one Photos task.
func countLumenNodes(nodes []homenative.Node) LumenRuntimeCountsDTO {
	counts := LumenRuntimeCountsDTO{Discovered: len(nodes)}
	for _, node := range nodes {
		state := classifyLumenNode(node)
		switch state.transport {
		case "connecting":
			counts.Connecting++
		case "unavailable":
			counts.Unavailable++
		}
		switch state.compatibility {
		case "pending":
			counts.Pending++
		case "incompatible":
			counts.Incompatible++
		case "compatible":
			if len(lumenNodeTasks(node)) != 0 {
				counts.Active++
			}
		}
	}
	return counts
}

// lumenNodeTasks lists the Photos tasks a node offers and the model behind
// each, ordered by task and model.
func lumenNodeTasks(node homenative.Node) []LumenNodeTaskDTO {
	tasks := make([]LumenNodeTaskDTO, 0)
	if node.Problem != "" {
		return tasks
	}
	seen := make(map[LumenNodeTaskDTO]struct{})
	for _, offering := range node.Descriptor.GetOfferings() {
		task := LumenNodeTaskDTO{Task: lumen.OfferingTask(offering), Model: offering.GetModel().GetId()}
		if task.Task == "" {
			continue
		}
		if _, ok := seen[task]; ok {
			continue
		}
		seen[task] = struct{}{}
		tasks = append(tasks, task)
	}
	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].Task != tasks[j].Task {
			return tasks[i].Task < tasks[j].Task
		}
		return tasks[i].Model < tasks[j].Model
	})
	return tasks
}

func optionalTime(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	copyValue := value.UTC()
	return &copyValue
}
