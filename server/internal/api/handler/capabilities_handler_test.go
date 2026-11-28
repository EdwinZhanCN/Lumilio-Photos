package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"server/internal/api/dto"
	"server/internal/foundation/settings"
	"server/internal/service"

	"github.com/edwinzhancn/lumen-sdk/pkg/discovery"
	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	pb "github.com/edwinzhancn/lumen-sdk/proto/home_native/v2"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubSettingsService struct {
	service.SettingsService
	getSystemSettingsFn func(ctx context.Context) (service.SystemSettings, error)
	getEffectiveMLFn    func(ctx context.Context) (settings.ML, error)
}

func (s stubSettingsService) GetSystemSettings(ctx context.Context) (service.SystemSettings, error) {
	return s.getSystemSettingsFn(ctx)
}

func (s stubSettingsService) GetEffectiveMLConfig(ctx context.Context) (settings.ML, error) {
	return s.getEffectiveMLFn(ctx)
}

type stubLumenService struct {
	service.LumenService
	runtime       service.LumenRuntimeSnapshot
	isTaskAvailFn func(string) bool
}

func (s stubLumenService) RuntimeSnapshot() service.LumenRuntimeSnapshot {
	if s.runtime.CapturedAt.IsZero() {
		s.runtime.CapturedAt = time.Now().UTC()
		s.runtime.DiscoveryState = discovery.BackendHealthy
	}
	return s.runtime
}

func describedNode(id string, offerings ...*pb.Offering) homenative.Node {
	return homenative.Node{
		ID: id, Address: id + ":5866", Sources: []string{"mdns"},
		Descriptor: &pb.NodeDescriptor{
			InstanceId: id, ProtocolVersion: "2.0",
			Node:      &pb.NodeInfo{Name: id, Software: "lumi 0.3.0"},
			Offerings: offerings,
		},
	}
}

func imageEmbedOffering(model string) *pb.Offering {
	return &pb.Offering{
		Contract: homenative.ContractEmbedImage, Model: &pb.ModelRef{Id: model},
		Attributes: map[string]string{homenative.AttrEmbeddingSpace: model + "/v1"},
	}
}

func TestCapabilitiesHandlerCountsNodesByState(t *testing.T) {
	gin.SetMode(gin.TestMode)
	incompatible := describedNode("old-node", imageEmbedOffering("siglip2"))
	incompatible.Problem = "unsupported protocol version 3.0"
	idle := describedNode("idle-node")
	runtime := service.LumenRuntimeSnapshot{
		CapturedAt:     time.Now().UTC(),
		DiscoveryState: discovery.BackendDegraded,
		Nodes: []homenative.Node{
			describedNode("active-node", imageEmbedOffering("siglip2")),
			idle,
			incompatible,
			{ID: "connecting-node", Address: "connecting-node:5866"},
			{ID: "down-node", Address: "down-node:5866", LastError: "connection refused"},
		},
	}
	handler := NewCapabilitiesHandler(
		stubSettingsService{
			getSystemSettingsFn: func(context.Context) (service.SystemSettings, error) {
				return service.SystemSettings{}, nil
			},
			getEffectiveMLFn: func(context.Context) (settings.ML, error) { return settings.ML{}, nil },
		},
		stubLumenService{runtime: runtime},
	)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil)
	handler.GetCapabilities(ctx)

	var response dto.CapabilitiesResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Equal(t, "degraded", response.ML.DiscoveryState)
	require.Equal(t, 5, response.ML.DiscoveredNodeCount)
	require.Equal(t, 1, response.ML.ActiveNodeCount)
	require.Equal(t, 1, response.ML.ConnectingNodeCount)
	require.Equal(t, 1, response.ML.UnavailableNodeCount)
	require.Equal(t, 2, response.ML.PendingNodeCount)
	require.Equal(t, 1, response.ML.IncompatibleNodeCount)
}

func TestLumenRuntimeProjectionIsTypedAndDropsRawDiagnostics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Now().UTC()
	species := &pb.Offering{
		Contract: homenative.ContractClassifyImage, Model: &pb.ModelRef{Id: "bioclip-2"},
		Attributes: map[string]string{homenative.AttrClassifyDomain: "species", homenative.AttrClassifyLabelSet: "tol"},
	}
	unusedByPhotos := &pb.Offering{Contract: homenative.ContractOpenAIEmbeddings, Model: &pb.ModelRef{Id: "siglip2"}}
	node := describedNode("lab-node-1", imageEmbedOffering("siglip2"), species, imageEmbedOffering("siglip2"), unusedByPhotos)
	node.LastObserved = now
	down := homenative.Node{ID: "lab-node-2", LastError: "raw dial detail that must not cross the API"}
	runtime := service.LumenRuntimeSnapshot{
		CapturedAt:     now,
		DiscoveryState: discovery.BackendHealthy,
		Backends: []discovery.ResolverStatus{{
			Source: "mdns", State: discovery.BackendHealthy, LastScanCompletedAt: now,
			MatchedCount: 2, RejectedCount: 3,
		}},
		Nodes: []homenative.Node{down, node},
	}
	handler := NewCapabilitiesHandler(nil, stubLumenService{runtime: runtime})
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/lumen/runtime", nil)
	handler.GetLumenRuntime(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response dto.LumenRuntimeDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.Nodes, 2)
	ready := response.Nodes[0]
	require.Equal(t, "lab-node-1", ready.ID)
	require.Equal(t, "ready", ready.Transport)
	require.Equal(t, "compatible", ready.Compatibility)
	require.Equal(t, "lumi 0.3.0", ready.Version)
	require.Equal(t, []dto.LumenNodeTaskDTO{
		{Task: service.LumenTaskSpeciesClassify, Model: "bioclip-2"},
		{Task: service.LumenTaskSemanticImageEmbed, Model: "siglip2"},
	}, ready.Tasks)
	require.Equal(t, "unavailable", response.Nodes[1].Transport)
	require.Equal(t, "transport_unavailable", response.Nodes[1].ErrorCode)
	require.Equal(t, 1, response.Counts.Active)
	require.NotContains(t, recorder.Body.String(), "raw dial detail")
}

func (s stubLumenService) IsTaskAvailable(taskName string) bool {
	if s.isTaskAvailFn != nil {
		return s.isTaskAvailFn(taskName)
	}
	return false
}

func TestCapabilitiesHandlerGetCapabilities_IncludesSemanticCapabilities(t *testing.T) {
	gin.SetMode(gin.TestMode)

	handler := NewCapabilitiesHandler(
		stubSettingsService{
			getSystemSettingsFn: func(ctx context.Context) (service.SystemSettings, error) {
				return service.SystemSettings{
					LLM: service.LLMSettings{
						AgentEnabled:     true,
						Provider:         "openai",
						ModelName:        "gpt-4.1-mini",
						APIKeyConfigured: true,
					},
					ML: service.MLSettings{
						SemanticEnabled: true,
					},
				}, nil
			},
			getEffectiveMLFn: func(ctx context.Context) (settings.ML, error) {
				return settings.ML{
					SemanticEnabled: true,
					BioCLIPEnabled:  true,
					OCREnabled:      true,
				}, nil
			},
		},
		stubLumenService{
			isTaskAvailFn: func(taskName string) bool {
				return taskName == "semantic_image_embed" ||
					taskName == "semantic_text_embed" ||
					taskName == "bioclip_classify"
			},
		},
	)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil)

	handler.GetCapabilities(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)

	var response dto.CapabilitiesResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.ML.Tasks.SemanticImageEmbed.Enabled)
	require.True(t, response.ML.Tasks.SemanticImageEmbed.Available)
	require.True(t, response.ML.Tasks.SemanticTextEmbed.Enabled)
	require.True(t, response.ML.Tasks.SemanticTextEmbed.Available)
	require.True(t, response.ML.Tasks.BioClipClassify.Enabled)
	require.True(t, response.ML.Tasks.BioClipClassify.Available)
	require.Equal(t, "ready", response.LLM.Availability)
}

func TestCapabilitiesHandlerReportsTruthfulAgentAvailability(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name string
		llm  service.LLMSettings
		want string
	}{
		{name: "disabled", llm: service.LLMSettings{}, want: "disabled"},
		{
			name: "enabled but incomplete",
			llm:  service.LLMSettings{AgentEnabled: true, Provider: "openai", ModelName: "gpt-4.1-mini"},
			want: "not_configured",
		},
		{
			name: "ready",
			llm: service.LLMSettings{
				AgentEnabled: true, Provider: "openai", ModelName: "gpt-4.1-mini", APIKeyConfigured: true,
			},
			want: "ready",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := NewCapabilitiesHandler(
				stubSettingsService{
					getSystemSettingsFn: func(context.Context) (service.SystemSettings, error) {
						return service.SystemSettings{LLM: tt.llm}, nil
					},
					getEffectiveMLFn: func(context.Context) (settings.ML, error) {
						return settings.ML{}, nil
					},
				},
				nil,
			)
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil)
			handler.GetCapabilities(ctx)

			require.Equal(t, http.StatusOK, recorder.Code)
			var response dto.CapabilitiesResponseDTO
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
			require.Equal(t, tt.want, response.LLM.Availability)
			require.Equal(t, tt.llm.AgentEnabled, response.LLM.AgentEnabled)
		})
	}
}
