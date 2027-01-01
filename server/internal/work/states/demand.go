package states

import "fmt"

type Step int

const (
	StepIngestLoad Step = iota + 1
	StepIngestCompute
	StepIngestPublish
	StepAnalyzeLoad
	StepAnalyzeColors
	StepAnalyzeCompute
	StepAnalyzePublish
	StepDerivativesLoad
	StepDerivativesComputeThumb
	StepDerivativesComputeVideoFrame
	StepDerivativesComputeScale
	StepDerivativesPublish
	StepTranscodeLoad
	StepTranscodeCompute
	StepTranscodePublish
	StepEnrichLoad
	StepEnrichComputePHash
	StepEnrichComputeSemantic
	StepEnrichComputeFace
	StepEnrichComputeBioClip
	StepEnrichComputeOCR
	StepEnrichPublish
	StepScanRepository
	StepScanRepositoryTurn
	StepScanRepositoryHash
	StepScanRepositoryEpoch
	StepRebuildProjection
	StepRebuildProjectionOCR
	StepRebuildProjectionLocation
	StepRebuildProjectionReindex
	StepRebuildProjectionAssetSidecar
	StepBackupCatalog
)

type MediaType int

const (
	MediaUnknown MediaType = iota
	MediaPhoto
	MediaVideo
	MediaAudio
)

// DemandCatalog is the closed production catalog. It is instantiated from the
// immutable startup Budget, so CPU accounting and tool argv share one session.
type DemandCatalog struct{ session ToolSession }

func NewDemandCatalog(session ToolSession) DemandCatalog {
	if session.Threads < 1 {
		session.Threads = 1
	}
	return DemandCatalog{session: session}
}

// Demand returns the static resource reservation required for a pipeline step and media type.
// All production Resources composite literals are defined here.
func (c DemandCatalog) Demand(step Step, mediaType MediaType) (Resources, error) {
	if !validDemandKey(step, mediaType) {
		return Resources{}, fmt.Errorf("unknown execution demand key (step %d, media %d)", step, mediaType)
	}
	r := c.demand(step, mediaType)
	if r == (Resources{}) {
		return Resources{}, fmt.Errorf("execution demand catalog has no key for step %d", step)
	}
	return r, nil
}

func (c DemandCatalog) demand(step Step, mediaType MediaType) Resources {

	switch step {
	case StepIngestLoad, StepIngestCompute, StepIngestPublish:
		return Resources{CPU: 1, DiskIO: 1, MemoryBytes: 64 << 20}

	case StepAnalyzeLoad, StepAnalyzeCompute, StepAnalyzePublish:
		return Resources{CPU: 1, DiskIO: 1, MemoryBytes: 64 << 20}

	case StepDerivativesLoad:
		return Resources{CPU: 1, DiskIO: 1, MemoryBytes: 64 << 20}

	case StepAnalyzeColors:
		// The codec reads the original from disk.
		return Resources{CPU: 1, DiskIO: 1, ImageCodec: 1, MemoryBytes: 128 << 20}

	case StepDerivativesComputeThumb, StepDerivativesComputeScale:
		// Photo thumbnail generation requires ImageCodec, zero VideoCodec.
		return Resources{CPU: 1, ImageCodec: 1, MemoryBytes: 128 << 20}

	case StepDerivativesComputeVideoFrame:
		// Extracting a representative video frame is separate from vips scaling.
		return Resources{CPU: 1, VideoCodec: 1, MemoryBytes: 128 << 20}

	case StepDerivativesPublish:
		return Resources{DiskIO: 1, MemoryBytes: 64 << 20}

	case StepTranscodeLoad:
		return Resources{DiskIO: 1, MemoryBytes: 64 << 20}

	case StepTranscodeCompute:
		// CPU reservation matches ffmpeg -threads exactly.
		cpu := int64(c.session.Threads)
		// Hardware acceleration applies only to video. Audio still uses the
		// software libmp3lame encoder and consumes all configured threads.
		if mediaType == MediaVideo && c.session.HardwareAccel != "" && c.session.HardwareAccel != "none" {
			cpu = 1
		}
		return Resources{CPU: cpu, VideoCodec: 1, MemoryBytes: 256 << 20}

	case StepTranscodePublish:
		return Resources{DiskIO: 1, MemoryBytes: 64 << 20}

	case StepEnrichLoad:
		return Resources{CPU: 1, DiskIO: 1, MemoryBytes: 64 << 20}

	case StepEnrichComputePHash:
		return Resources{CPU: 1, DiskIO: 1, ImageCodec: 1, MemoryBytes: 64 << 20}

	case StepEnrichComputeSemantic:
		if mediaType == MediaVideo {
			return Resources{CPU: 1, DiskIO: 1, VideoCodec: 1, Inference: 1, MemoryBytes: 256 << 20}
		}
		return Resources{CPU: 1, DiskIO: 1, ImageCodec: 1, Inference: 1, MemoryBytes: 256 << 20}

	case StepEnrichComputeFace, StepEnrichComputeBioClip:
		return Resources{CPU: 1, DiskIO: 1, ImageCodec: 1, Inference: 1, MemoryBytes: 256 << 20}

	case StepEnrichComputeOCR:
		return Resources{CPU: 1, Inference: 1, MemoryBytes: 64 << 20}

	case StepEnrichPublish:
		return Resources{CPU: 1, MemoryBytes: 16 << 20}

	case StepScanRepository, StepScanRepositoryTurn, StepScanRepositoryHash:
		return Resources{CPU: 1, DiskIO: 1, MemoryBytes: 64 << 20}

	case StepScanRepositoryEpoch:
		return Resources{CPU: 1, MemoryBytes: 1 << 20}

	case StepRebuildProjection:
		return Resources{CPU: 1, MemoryBytes: 128 << 20}

	case StepRebuildProjectionOCR:
		return Resources{CPU: 1, DiskIO: 1, MemoryBytes: 128 << 20}

	case StepRebuildProjectionLocation:
		return Resources{CPU: 1, MemoryBytes: 64 << 20}

	case StepRebuildProjectionReindex:
		return Resources{CPU: 1, DiskIO: 1, MemoryBytes: 128 << 20}

	case StepRebuildProjectionAssetSidecar:
		// Small JSON files written one at a time into Repositories.
		return Resources{CPU: 1, DiskIO: 1, MemoryBytes: 16 << 20}

	case StepBackupCatalog:
		return Resources{CPU: 1, DiskIO: 1, MemoryBytes: 64 << 20}

	default:
		return Resources{}
	}
}

func validDemandKey(step Step, media MediaType) bool {
	//nolint:exhaustive // the catalogue is keyed by groups of steps; a step with no case has no demand and Demand refuses it
	switch step {
	case StepAnalyzeColors, StepDerivativesComputeThumb:
		return media == MediaPhoto
	case StepDerivativesComputeVideoFrame:
		return media == MediaVideo || media == MediaAudio
	case StepDerivativesComputeScale:
		return media == MediaPhoto || media == MediaVideo || media == MediaAudio
	case StepTranscodeCompute:
		return media == MediaVideo || media == MediaAudio
	case StepDerivativesPublish:
		return media == MediaPhoto || media == MediaVideo || media == MediaAudio
	case StepTranscodeLoad, StepTranscodePublish:
		return media == MediaVideo || media == MediaAudio
	case StepEnrichComputePHash, StepEnrichComputeOCR:
		return media == MediaPhoto
	case StepEnrichComputeSemantic, StepEnrichComputeFace, StepEnrichComputeBioClip:
		return media == MediaPhoto || media == MediaVideo
	default:
		return media == MediaUnknown
	}
}

// DemandForProjection maps projection kind names to their static resource demands.
func (c DemandCatalog) DemandForProjection(kind string) Resources {
	switch kind {
	case "ocr":
		return c.demand(StepRebuildProjectionOCR, MediaUnknown)
	case "location_resolution":
		return c.demand(StepRebuildProjectionLocation, MediaUnknown)
	case "asset_reindex":
		return c.demand(StepRebuildProjectionReindex, MediaUnknown)
	case "asset_sidecar":
		return c.demand(StepRebuildProjectionAssetSidecar, MediaUnknown)
	default:
		return c.demand(StepRebuildProjection, MediaUnknown)
	}
}
