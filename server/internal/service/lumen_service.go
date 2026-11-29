package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	lumenconfig "github.com/edwinzhancn/lumen-sdk/pkg/config"
	"github.com/edwinzhancn/lumen-sdk/pkg/discovery"
	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	pb "github.com/edwinzhancn/lumen-sdk/proto/home_native/v2"
	"go.uber.org/zap"

	"server/config"
	"server/internal/media/imagesource"
)

// Photos ML tasks, as the capabilities API names them. Each runs one Home
// Native contract with the selector in lumenTasks.
const (
	LumenTaskSemanticImageEmbed = "semantic_image_embed"
	LumenTaskSemanticTextEmbed  = "semantic_text_embed"
	LumenTaskSpeciesClassify    = "bioclip_classify"
	LumenTaskOCR                = "ocr"
	LumenTaskFaceRecognition    = "face_recognition"
)

// LumenTasks lists every Photos ML task.
var LumenTasks = []string{
	LumenTaskSemanticImageEmbed, LumenTaskSemanticTextEmbed, LumenTaskSpeciesClassify,
	LumenTaskOCR, LumenTaskFaceRecognition,
}

const (
	// speciesClassifyDomain is the classify.domain whose labels Photos stores
	// as species predictions.
	speciesClassifyDomain = "species"
	// aestheticScoreName is the image-embedding score Photos stores as the
	// asset's aesthetic score.
	aestheticScoreName = "aesthetic"
)

type lumenTask struct {
	contract string
	selector homenative.Selector
}

var lumenTasks = map[string]lumenTask{
	LumenTaskSemanticImageEmbed: {contract: homenative.ContractEmbedImage},
	LumenTaskSemanticTextEmbed:  {contract: homenative.ContractEmbedText},
	LumenTaskSpeciesClassify: {
		contract: homenative.ContractClassifyImage,
		selector: homenative.Selector{Attributes: map[string]string{homenative.AttrClassifyDomain: speciesClassifyDomain}},
	},
	LumenTaskOCR:             {contract: homenative.ContractOCR},
	LumenTaskFaceRecognition: {contract: homenative.ContractFaceRecognize},
}

// LumenOfferingTask names the Photos task an offering serves, or "" when
// Photos does not use the offering.
func LumenOfferingTask(offering *pb.Offering) string {
	for _, name := range LumenTasks {
		task := lumenTasks[name]
		if offering.GetContract() != task.contract {
			continue
		}
		matches := true
		for key, value := range task.selector.Attributes {
			if offering.GetAttributes()[key] != value {
				matches = false
				break
			}
		}
		if matches {
			return name
		}
	}
	return ""
}

// AestheticScore returns the aesthetic score an image embedding carries.
func AestheticScore(embedding *homenative.Embedding) (float32, bool) {
	if embedding == nil {
		return 0, false
	}
	score, ok := embedding.Scores[aestheticScoreName]
	return score, ok
}

// LumenRuntimeSnapshot is the diagnostic view of Home Native discovery.
type LumenRuntimeSnapshot struct {
	CapturedAt     time.Time
	DiscoveryState discovery.BackendState
	Backends       []discovery.ResolverStatus
	Nodes          []homenative.Node
}

// LumenService runs Photos ML tasks on Home Native nodes.
//
// It keeps no cache and adds no retry beyond the client's move to another
// node: when no node offers a task, the call fails at once, and River's
// backoff retries the job.
type LumenService interface {
	// SemanticTextEmbed embeds text. A non-empty space pins the result to
	// that embedding space; an empty one takes a default text embedder.
	SemanticTextEmbed(ctx context.Context, text, space string) (*homenative.Embedding, error)
	// SemanticImageEmbed embeds an image, pinned to space like
	// SemanticTextEmbed.
	SemanticImageEmbed(ctx context.Context, image *imagesource.MLImage, space string) (*homenative.Embedding, error)
	SpeciesClassify(ctx context.Context, image *imagesource.MLImage, topK int) (*homenative.Classification, error)
	FaceRecognition(ctx context.Context, image *imagesource.MLImage) (*homenative.Faces, error)
	OCR(ctx context.Context, image *imagesource.MLImage) (*homenative.TextRegions, error)

	Start(ctx context.Context) error
	Close() error

	RuntimeSnapshot() LumenRuntimeSnapshot
	// IsTaskAvailable reports whether a usable node offers a task named by
	// one of the LumenTask constants.
	IsTaskAvailable(task string) bool
}

// NewLumenServiceFromAppConfig builds the LumenService from the app-level
// [lumen] configuration. A disabled integration (discovery off, or no backend
// configured) yields a no-op service whose inference methods return
// ErrLumenDisabled, so the server boots and media management degrades
// gracefully without external ML.
func NewLumenServiceFromAppConfig(cfg config.LumenConfig, logger *zap.Logger) (LumenService, error) {
	if logger == nil {
		logger = zap.NewNop()
	}
	if !cfg.Enabled() {
		logger.Info("lumen ML integration disabled by config; media management runs without external ML")
		return NewDisabledLumenService(), nil
	}
	return NewLumenService(buildLumenDiscoveryConfig(cfg), logger)
}

// buildLumenDiscoveryConfig maps the complete Photos-owned Lumen manifest
// onto the SDK discovery config. It deliberately avoids SDK defaults and env
// loading.
func buildLumenDiscoveryConfig(cfg config.LumenConfig) lumenconfig.DiscoveryConfig {
	return lumenconfig.DiscoveryConfig{
		Enabled: cfg.DiscoveryEnabled, ServiceType: cfg.DiscoveryServiceType, Domain: cfg.DiscoveryDomain,
		DeploymentID: cfg.DeploymentID, ResolveTimeout: cfg.ResolveTimeout, ConnectTimeout: cfg.ConnectTimeout,
		ScanInterval: cfg.ScanInterval, MDNSEnabled: cfg.DiscoveryMDNSEnabled,
		BrokerURL: strings.TrimSpace(cfg.DiscoveryHubURL), StaticNodes: cfg.StaticNodes(),
	}
}

// NewLumenService builds a LumenService over the discovery sources cfg
// enables.
func NewLumenService(cfg lumenconfig.DiscoveryConfig, logger *zap.Logger) (LumenService, error) {
	client, err := homenative.NewClient(cfg, logger)
	if err != nil {
		return nil, fmt.Errorf("create lumen client: %w", err)
	}
	return &lumenService{client: client}, nil
}

// ErrLumenDisabled is returned by the disabled LumenService. Callers already
// treat any inference error as "ML unavailable", so it flows through the same
// degradation paths as a missing node.
var ErrLumenDisabled = errors.New("lumen ML integration is disabled")

// disabledLumenService keeps the server bootable when the Lumen integration is
// disabled by configuration: inference fails with ErrLumenDisabled and no task
// is ever available.
type disabledLumenService struct{}

// NewDisabledLumenService returns the no-op LumenService used when the Lumen
// integration is disabled by configuration.
func NewDisabledLumenService() LumenService { return disabledLumenService{} }

func (disabledLumenService) SemanticTextEmbed(context.Context, string, string) (*homenative.Embedding, error) {
	return nil, ErrLumenDisabled
}

func (disabledLumenService) SemanticImageEmbed(context.Context, *imagesource.MLImage, string) (*homenative.Embedding, error) {
	return nil, ErrLumenDisabled
}

func (disabledLumenService) SpeciesClassify(context.Context, *imagesource.MLImage, int) (*homenative.Classification, error) {
	return nil, ErrLumenDisabled
}

func (disabledLumenService) FaceRecognition(context.Context, *imagesource.MLImage) (*homenative.Faces, error) {
	return nil, ErrLumenDisabled
}

func (disabledLumenService) OCR(context.Context, *imagesource.MLImage) (*homenative.TextRegions, error) {
	return nil, ErrLumenDisabled
}

func (disabledLumenService) Start(context.Context) error { return nil }

func (disabledLumenService) Close() error { return nil }

func (disabledLumenService) RuntimeSnapshot() LumenRuntimeSnapshot {
	return LumenRuntimeSnapshot{
		CapturedAt:     time.Now().UTC(),
		DiscoveryState: discovery.BackendDisabled,
		Backends:       []discovery.ResolverStatus{{Source: "lumen", State: discovery.BackendDisabled}},
		Nodes:          []homenative.Node{},
	}
}

func (disabledLumenService) IsTaskAvailable(string) bool { return false }

type lumenService struct {
	client *homenative.Client
}

func (s *lumenService) Start(ctx context.Context) error { return s.client.Start(ctx) }

func (s *lumenService) Close() error { return s.client.Close() }

func (s *lumenService) RuntimeSnapshot() LumenRuntimeSnapshot {
	backends := s.client.DiscoveryStatuses()
	return LumenRuntimeSnapshot{
		CapturedAt: time.Now().UTC(), Backends: backends,
		DiscoveryState: discoveryState(backends), Nodes: s.client.Nodes(),
	}
}

// discoveryState folds the discovery sources into one state: degraded wins
// over starting, which wins over healthy.
func discoveryState(backends []discovery.ResolverStatus) discovery.BackendState {
	state := discovery.BackendDisabled
	for _, backend := range backends {
		switch backend.State {
		case discovery.BackendDegraded:
			state = discovery.BackendDegraded
		case discovery.BackendStarting:
			if state != discovery.BackendDegraded {
				state = discovery.BackendStarting
			}
		case discovery.BackendHealthy:
			if state == discovery.BackendDisabled {
				state = discovery.BackendHealthy
			}
		}
	}
	return state
}

func (s *lumenService) IsTaskAvailable(name string) bool {
	task, ok := lumenTasks[name]
	return ok && s.client.Available(task.contract, task.selector)
}

func (s *lumenService) SemanticTextEmbed(ctx context.Context, text, space string) (*homenative.Embedding, error) {
	return s.client.EmbedText(ctx, text, spaceSelector(space))
}

func (s *lumenService) SemanticImageEmbed(ctx context.Context, image *imagesource.MLImage, space string) (*homenative.Embedding, error) {
	if err := checkMLImage(image); err != nil {
		return nil, err
	}
	return s.client.EmbedImage(ctx, image.EncodedSource, image.ContentType, spaceSelector(space))
}

func spaceSelector(space string) homenative.Selector {
	if space == "" {
		return homenative.Selector{}
	}
	return homenative.Selector{Attributes: map[string]string{homenative.AttrEmbeddingSpace: space}}
}

func (s *lumenService) SpeciesClassify(ctx context.Context, image *imagesource.MLImage, topK int) (*homenative.Classification, error) {
	if err := checkMLImage(image); err != nil {
		return nil, err
	}
	return s.client.ClassifyImage(ctx, image.EncodedSource, image.ContentType, topK, lumenTasks[LumenTaskSpeciesClassify].selector)
}

func (s *lumenService) FaceRecognition(ctx context.Context, image *imagesource.MLImage) (*homenative.Faces, error) {
	if err := checkMLImage(image); err != nil {
		return nil, err
	}
	return s.client.RecognizeFaces(ctx, image.EncodedSource, image.ContentType, homenative.Selector{})
}

func (s *lumenService) OCR(ctx context.Context, image *imagesource.MLImage) (*homenative.TextRegions, error) {
	if err := checkMLImage(image); err != nil {
		return nil, err
	}
	return s.client.OCR(ctx, image.EncodedSource, image.ContentType, homenative.Selector{})
}

func checkMLImage(image *imagesource.MLImage) error {
	if image == nil || len(image.EncodedSource) == 0 || image.ContentType == "" {
		return errors.New("lumen inference needs an encoded image")
	}
	return nil
}
