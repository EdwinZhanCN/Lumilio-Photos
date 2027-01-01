// Package http is the HTTP edge of the lumen unit: GET /api/v1/capabilities
// (open to an anonymous caller) and GET /api/v1/admin/lumen/runtime
// (administrators), both Read operations of the tag capabilities, registered
// through huma as the old server registered them (DESIGN 9.1, amendment 483;
// legacy: server/internal/api/system/capabilities.go). The gates come from
// gates.tsv. The handlers hold the settings reads and a diagnostic view of
// discovery, never an inference client: a read cannot start inference
// (DESIGN 9.3).
package http

import (
	nethttp "net/http"
	"sort"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	settingsops "lumilio.dev/server/internal/settings/ops"
)

// Settings is what capabilities asks of the settings unit; its
// *ops.Service is it.
type Settings interface {
	System(r *catalog.Reader, dl wait.Deadline) (settingsops.View, error)
}

// Runtime is the diagnostic view of discovery. It names no inference method.
type Runtime interface {
	Snapshot() lumen.Snapshot
	Available(task string) bool
}

var _ Settings = (*settingsops.Service)(nil)

// Reads is what the two Read operations ask: the settings row on the
// request's own reader and the discovery view. It is a counted site of
// DESIGN 9.3 (U21): the settings service and the client are held as these
// interfaces until the check read-handlers converts it.
type Reads struct {
	Settings Settings
	Runtime  Runtime
}

var capabilitiesTags = []string{"capabilities"}

// Register adds the two operations to api (legacy:
// server/internal/api/system/capabilities.go:20-52). Neither documents an
// error response, as the old registrations did not.
func Register(api *httpapi.API, reads Reads) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/capabilities",
		Summary:     "Get public runtime capabilities",
		Description: "Return a de-sensitized view of backend ML and LLM runtime capabilities without exposing secrets.",
		Tags:        capabilitiesTags,
		Access:      httpapi.Read,
		Success:     "Capabilities retrieved successfully",
	}, read(reads, capabilities))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/admin/lumen/runtime",
		Summary:     "Get Lumen runtime diagnostics",
		Description: "Return bounded per-backend and per-node Lumen runtime diagnostics for administrators.",
		Tags:        capabilitiesTags,
		Access:      httpapi.Read,
		Success:     "Lumen runtime diagnostics retrieved successfully",
	}, read(reads, runtime))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

// CapabilitiesOutput is the capabilities answer (legacy: capabilities.go:16).
type CapabilitiesOutput struct{ Body CapabilitiesResponseDTO }

// LumenRuntimeOutput is the diagnostics answer (legacy: capabilities.go:18).
type LumenRuntimeOutput struct{ Body LumenRuntimeDTO }

// The DTOs, field for field and tag for tag the old server's (legacy:
// server/internal/api/system/capabilities_types.go).

// CapabilitiesResponseDTO is the contract's CapabilitiesResponseDTO.
type CapabilitiesResponseDTO struct {
	ML  MLCapabilitiesDTO  `json:"ml"`
	LLM LLMCapabilitiesDTO `json:"llm"`
	// Tailscale says that the server can serve on a tailnet itself.
	Tailscale TailscaleCapabilitiesDTO `json:"tailscale"`
}

// TailscaleCapabilitiesDTO is the contract's TailscaleCapabilitiesDTO.
type TailscaleCapabilitiesDTO struct {
	Available bool `json:"available"`
}

// MLCapabilitiesDTO is the contract's MLCapabilitiesDTO.
type MLCapabilitiesDTO struct {
	DiscoveryState        string       `json:"discovery_state" enum:"disabled,starting,healthy,degraded" example:"healthy"`
	DiscoveredNodeCount   int          `json:"discovered_node_count" example:"2"`
	ActiveNodeCount       int          `json:"active_node_count" example:"1"`
	ConnectingNodeCount   int          `json:"connecting_node_count" example:"0"`
	UnavailableNodeCount  int          `json:"unavailable_node_count" example:"0"`
	PendingNodeCount      int          `json:"pending_node_count" example:"1"`
	IncompatibleNodeCount int          `json:"incompatible_node_count" example:"0"`
	Tasks                 MLTaskSetDTO `json:"tasks"`
}

// MLTaskSetDTO is the contract's MLTaskSetDTO.
type MLTaskSetDTO struct {
	SemanticImageEmbed MLTaskCapabilityDTO `json:"semantic_image_embed"`
	SemanticTextEmbed  MLTaskCapabilityDTO `json:"semantic_text_embed"`
	BioClipClassify    MLTaskCapabilityDTO `json:"bioclip_classify"`
	OCR                MLTaskCapabilityDTO `json:"ocr"`
	FaceRecognition    MLTaskCapabilityDTO `json:"face_recognition"`
}

// MLTaskCapabilityDTO is the contract's MLTaskCapabilityDTO.
type MLTaskCapabilityDTO struct {
	Enabled   bool `json:"enabled"`
	Available bool `json:"available"`
}

// LLMCapabilitiesDTO is the contract's LLMCapabilitiesDTO.
type LLMCapabilitiesDTO struct {
	Availability string `json:"availability" enum:"disabled,not_configured,ready" example:"ready"`
	AgentEnabled bool   `json:"agent_enabled"`
	Configured   bool   `json:"configured"`
	Provider     string `json:"provider,omitempty" example:"openai"`
	ModelName    string `json:"model_name,omitempty" example:"gpt-4.1-mini"`
}

// LumenRuntimeDTO is the contract's LumenRuntimeDTO.
type LumenRuntimeDTO struct {
	CapturedAt     time.Time                           `json:"captured_at"`
	DiscoveryState string                              `json:"discovery_state" enum:"disabled,starting,healthy,degraded"`
	Counts         LumenRuntimeCountsDTO               `json:"counts"`
	Backends       httpapi.List[LumenBackendStatusDTO] `json:"backends"`
	Nodes          httpapi.List[LumenNodeRuntimeDTO]   `json:"nodes"`
}

// LumenRuntimeCountsDTO is the contract's LumenRuntimeCountsDTO.
type LumenRuntimeCountsDTO struct {
	Discovered   int `json:"discovered"`
	Active       int `json:"active"`
	Connecting   int `json:"connecting"`
	Unavailable  int `json:"unavailable"`
	Pending      int `json:"pending"`
	Incompatible int `json:"incompatible"`
}

// LumenBackendStatusDTO is the contract's LumenBackendStatusDTO.
type LumenBackendStatusDTO struct {
	Source              string     `json:"source"`
	State               string     `json:"state" enum:"disabled,starting,healthy,degraded"`
	LastScanStartedAt   *time.Time `json:"last_scan_started_at,omitempty"`
	LastScanCompletedAt *time.Time `json:"last_scan_completed_at,omitempty"`
	LastScanSucceededAt *time.Time `json:"last_scan_succeeded_at,omitempty"`
	NextScanAt          *time.Time `json:"next_scan_at,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	LastErrorCode       string     `json:"last_error_code,omitempty"`
	MatchedCount        int        `json:"matched_count"`
	RejectedCount       int        `json:"rejected_count"`
	LastOutcome         string     `json:"last_outcome,omitempty" enum:"success,failed,timed_out,cancelled"`
}

// LumenNodeRuntimeDTO is the contract's LumenNodeRuntimeDTO.
type LumenNodeRuntimeDTO struct {
	ID             string                         `json:"id"`
	Endpoint       string                         `json:"endpoint"`
	Sources        httpapi.List[string]           `json:"sources"`
	LastObservedAt *time.Time                     `json:"last_observed_at,omitempty"`
	Transport      string                         `json:"transport" enum:"connecting,ready,unavailable"`
	Compatibility  string                         `json:"compatibility" enum:"pending,compatible,incompatible"`
	Version        string                         `json:"version,omitempty"`
	ErrorCode      string                         `json:"error_code,omitempty"`
	Tasks          httpapi.List[LumenNodeTaskDTO] `json:"tasks"`
	RatePerMinute  *float64                       `json:"rate_per_minute,omitempty" doc:"Pictures finished a minute over the last five minutes, by the node's busiest task, a video counting for each frame read of it; absent when several nodes could have done the work"`
}

// LumenNodeTaskDTO is the contract's LumenNodeTaskDTO.
type LumenNodeTaskDTO struct {
	Task  string `json:"task" enum:"semantic_image_embed,semantic_text_embed,bioclip_classify,ocr,face_recognition"`
	Model string `json:"model"`
}

// LLM availability values of the contract.
const (
	llmReady         = "ready"
	llmDisabled      = "disabled"
	llmNotConfigured = "not_configured"
)

// capabilities is the de-sensitized runtime view (legacy:
// capabilities.go:56-127): one read of the settings row gives the ML switches
// and the LLM block; a failed read is the 500.
func capabilities(reads Reads, c *httpapi.Call, _ *struct{}) (*CapabilitiesOutput, error) {
	v, err := reads.Settings.System(c.Read.Reader, c.Deadline(wait.ReadSnapshot))
	if err != nil {
		return nil, err
	}
	snap := reads.Runtime.Snapshot()
	avail := make(map[string]bool, len(lumen.Tasks))
	for _, t := range lumen.Tasks {
		avail[t] = reads.Runtime.Available(t)
	}
	return &CapabilitiesOutput{Body: capabilitiesDTO(v, snap, avail)}, nil
}

func capabilitiesDTO(v settingsops.View, snap lumen.Snapshot, avail map[string]bool) CapabilitiesResponseDTO {
	ml, l := v.Settings.ML, v.Settings.LLM
	counts := lumen.Count(snap.Nodes)
	configured := l.Configured()
	availability := llmReady
	if !l.AgentEnabled {
		availability = llmDisabled
	} else if !configured {
		availability = llmNotConfigured
	}
	task := func(enabled bool, name string) MLTaskCapabilityDTO {
		return MLTaskCapabilityDTO{Enabled: enabled, Available: avail[name]}
	}
	return CapabilitiesResponseDTO{
		ML: MLCapabilitiesDTO{
			DiscoveryState:        string(snap.State),
			DiscoveredNodeCount:   counts.Discovered,
			ActiveNodeCount:       counts.Active,
			ConnectingNodeCount:   counts.Connecting,
			UnavailableNodeCount:  counts.Unavailable,
			PendingNodeCount:      counts.Pending,
			IncompatibleNodeCount: counts.Incompatible,
			Tasks: MLTaskSetDTO{
				SemanticImageEmbed: task(ml.SemanticEnabled, lumen.TaskSemanticImageEmbed),
				SemanticTextEmbed:  task(ml.SemanticEnabled, lumen.TaskSemanticTextEmbed),
				BioClipClassify:    task(ml.BioCLIPEnabled, lumen.TaskSpeciesClassify),
				OCR:                task(ml.OCREnabled, lumen.TaskOCR),
				FaceRecognition:    task(ml.FaceEnabled, lumen.TaskFaceRecognition),
			},
		},
		LLM: LLMCapabilitiesDTO{
			Availability: availability, AgentEnabled: l.AgentEnabled, Configured: configured,
			Provider: l.Provider, ModelName: l.ModelName,
		},
		Tailscale: TailscaleCapabilitiesDTO{Available: true},
	}
}

// runtime is the administrators' diagnostics (legacy: capabilities.go:45-51).
func runtime(reads Reads, _ *httpapi.Call, _ *struct{}) (*LumenRuntimeOutput, error) {
	return &LumenRuntimeOutput{Body: runtimeDTO(reads.Runtime.Snapshot())}, nil
}

func runtimeDTO(s lumen.Snapshot) LumenRuntimeDTO {
	counts := lumen.Count(s.Nodes)
	out := LumenRuntimeDTO{
		CapturedAt:     s.CapturedAt,
		DiscoveryState: string(s.State),
		Counts: LumenRuntimeCountsDTO{
			Discovered: counts.Discovered, Active: counts.Active, Connecting: counts.Connecting,
			Unavailable: counts.Unavailable, Pending: counts.Pending, Incompatible: counts.Incompatible,
		},
		Backends: make(httpapi.List[LumenBackendStatusDTO], 0, len(s.Backends)),
		Nodes:    make(httpapi.List[LumenNodeRuntimeDTO], 0, len(s.Nodes)),
	}
	for _, b := range s.Backends {
		out.Backends = append(out.Backends, LumenBackendStatusDTO{
			Source: b.Source, State: string(b.State),
			LastScanStartedAt: optionalTime(b.LastScanStartedAt), LastScanCompletedAt: optionalTime(b.LastScanCompletedAt),
			LastScanSucceededAt: optionalTime(b.LastScanSucceededAt), NextScanAt: optionalTime(b.NextScanAt),
			ConsecutiveFailures: b.ConsecutiveFailures, LastErrorCode: b.LastErrorCode,
			MatchedCount: b.MatchedCount, RejectedCount: b.RejectedCount, LastOutcome: b.LastOutcome,
		})
	}
	for _, n := range s.Nodes {
		st := lumen.Classify(n)
		node := LumenNodeRuntimeDTO{
			ID: n.ID, Endpoint: n.Address, Sources: append(httpapi.List[string](nil), n.Sources...),
			LastObservedAt: optionalTime(n.LastObserved), Transport: st.Transport, Compatibility: st.Compatibility,
			Version: n.Version, ErrorCode: st.ErrorCode, Tasks: httpapi.List[LumenNodeTaskDTO]{}, RatePerMinute: n.RatePerMinute,
		}
		for _, t := range lumen.NodeTasks(n) {
			node.Tasks = append(node.Tasks, LumenNodeTaskDTO{Task: t.Task, Model: t.Model})
		}
		out.Nodes = append(out.Nodes, node)
	}
	sort.Slice(out.Backends, func(i, j int) bool { return out.Backends[i].Source < out.Backends[j].Source })
	sort.Slice(out.Nodes, func(i, j int) bool { return out.Nodes[i].ID < out.Nodes[j].ID })
	return out
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}
