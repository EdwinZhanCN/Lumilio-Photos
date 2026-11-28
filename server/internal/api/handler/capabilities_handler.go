package handler

import (
	"sort"
	"time"

	"server/internal/api"
	"server/internal/api/dto"
	"server/internal/service"

	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	"github.com/gin-gonic/gin"
)

type capabilitiesHandler struct {
	settingsService service.SettingsService
	lumenService    service.LumenService
}

// NewCapabilitiesHandler creates a new read-only public capabilities handler.
func NewCapabilitiesHandler(
	settingsService service.SettingsService,
	lumenService service.LumenService,
) *capabilitiesHandler {
	return &capabilitiesHandler{
		settingsService: settingsService,
		lumenService:    lumenService,
	}
}

// GetCapabilities returns the current public runtime capabilities.
// @Summary Get public runtime capabilities
// @Description Return a de-sensitized view of backend ML and LLM runtime capabilities without exposing secrets.
// @Tags capabilities
// @Accept json
// @Produce json
// @Success 200 {object} dto.CapabilitiesResponseDTO "Capabilities retrieved successfully"
// @Router /api/v1/capabilities [get]
func (h *capabilitiesHandler) GetCapabilities(c *gin.Context) {
	systemSettings, err := h.settingsService.GetSystemSettings(c.Request.Context())
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}

	effectiveMLConfig, err := h.settingsService.GetEffectiveMLConfig(c.Request.Context())
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}

	runtimeSnapshot := service.NewDisabledLumenService().RuntimeSnapshot()
	taskAvailability := make(map[string]bool, len(service.LumenTasks))
	if h.lumenService != nil {
		runtimeSnapshot = h.lumenService.RuntimeSnapshot()
		for _, task := range service.LumenTasks {
			taskAvailability[task] = h.lumenService.IsTaskAvailable(task)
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

	response := dto.CapabilitiesResponseDTO{
		ML: dto.MLCapabilitiesDTO{
			DiscoveryState:        string(runtimeSnapshot.DiscoveryState),
			DiscoveredNodeCount:   counts.Discovered,
			ActiveNodeCount:       counts.Active,
			ConnectingNodeCount:   counts.Connecting,
			UnavailableNodeCount:  counts.Unavailable,
			PendingNodeCount:      counts.Pending,
			IncompatibleNodeCount: counts.Incompatible,
			Tasks: dto.MLTaskSetDTO{
				SemanticImageEmbed: dto.MLTaskCapabilityDTO{
					Enabled:   effectiveMLConfig.SemanticEnabled,
					Available: taskAvailability[service.LumenTaskSemanticImageEmbed],
				},
				SemanticTextEmbed: dto.MLTaskCapabilityDTO{
					Enabled:   effectiveMLConfig.SemanticEnabled,
					Available: taskAvailability[service.LumenTaskSemanticTextEmbed],
				},
				BioClipClassify: dto.MLTaskCapabilityDTO{
					Enabled:   effectiveMLConfig.BioCLIPEnabled,
					Available: taskAvailability[service.LumenTaskSpeciesClassify],
				},
				OCR: dto.MLTaskCapabilityDTO{
					Enabled:   effectiveMLConfig.OCREnabled,
					Available: taskAvailability[service.LumenTaskOCR],
				},
				FaceRecognition: dto.MLTaskCapabilityDTO{
					Enabled:   effectiveMLConfig.FaceEnabled,
					Available: taskAvailability[service.LumenTaskFaceRecognition],
				},
			},
		},
		LLM: dto.LLMCapabilitiesDTO{
			Availability: llmAvailability,
			AgentEnabled: systemSettings.LLM.AgentEnabled,
			Configured:   llmConfigured,
			Provider:     systemSettings.LLM.Provider,
			ModelName:    systemSettings.LLM.ModelName,
		},
	}

	api.JSONOK(c, response)
}

// GetLumenRuntime returns the authenticated administrator projection of Lumen
// discovery, transport, compatibility, and task state.
// @Summary Get Lumen runtime diagnostics
// @Description Return bounded per-backend and per-node Lumen runtime diagnostics for administrators.
// @Tags capabilities
// @Accept json
// @Produce json
// @Security BearerAuth
// @Success 200 {object} dto.LumenRuntimeDTO "Lumen runtime diagnostics retrieved successfully"
// @Router /api/v1/admin/lumen/runtime [get]
func (h *capabilitiesHandler) GetLumenRuntime(c *gin.Context) {
	snapshot := service.NewDisabledLumenService().RuntimeSnapshot()
	if h.lumenService != nil {
		snapshot = h.lumenService.RuntimeSnapshot()
	}
	api.JSONOK(c, lumenRuntimeDTO(snapshot))
}

func lumenRuntimeDTO(snapshot service.LumenRuntimeSnapshot) dto.LumenRuntimeDTO {
	result := dto.LumenRuntimeDTO{
		CapturedAt:     snapshot.CapturedAt,
		DiscoveryState: string(snapshot.DiscoveryState),
		Counts:         countLumenNodes(snapshot.Nodes),
		Backends:       make([]dto.LumenBackendStatusDTO, 0, len(snapshot.Backends)),
		Nodes:          make([]dto.LumenNodeRuntimeDTO, 0, len(snapshot.Nodes)),
	}
	for _, backend := range snapshot.Backends {
		result.Backends = append(result.Backends, dto.LumenBackendStatusDTO{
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
		result.Nodes = append(result.Nodes, dto.LumenNodeRuntimeDTO{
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
func countLumenNodes(nodes []homenative.Node) dto.LumenRuntimeCountsDTO {
	counts := dto.LumenRuntimeCountsDTO{Discovered: len(nodes)}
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
func lumenNodeTasks(node homenative.Node) []dto.LumenNodeTaskDTO {
	tasks := make([]dto.LumenNodeTaskDTO, 0)
	if node.Problem != "" {
		return tasks
	}
	seen := make(map[dto.LumenNodeTaskDTO]struct{})
	for _, offering := range node.Descriptor.GetOfferings() {
		task := dto.LumenNodeTaskDTO{Task: service.LumenOfferingTask(offering), Model: offering.GetModel().GetId()}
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
