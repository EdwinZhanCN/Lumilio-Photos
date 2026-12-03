package search

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

const (
	SourceEmbedding = "embedding"
	SourceOCR       = "ocr"
	SourcePlace     = "place"
)

var ErrEmptyQuery = errors.New("aggregate search query is empty")

type Filter struct {
	AssetIDs         []uuid.UUID
	RepositoryID     *uuid.UUID
	PersonID         *int32
	AssetType        *string
	AssetTypes       []string
	OwnerID          *int32
	AlbumID          *int32
	FilenameValue    *string
	FilenameOperator *string
	DateFrom         *time.Time
	DateTo           *time.Time
	// LifecycleState selects Assets in one lifecycle state; nil means active.
	LifecycleState *string
	Rating         *int
	Liked          *bool
	CameraModel    *string
	LensModel      *string
	TagName        *string
	TagSource      *string
	TagNames       []string
	LocationNorth  *float64
	LocationSouth  *float64
	LocationEast   *float64
	LocationWest   *float64
}

type Request struct {
	Query string
	// QueryEmbedding is an optional precomputed query vector. When set,
	// EmbeddingRetriever skips semantic_text_embed and uses this vector.
	QueryEmbedding *QueryEmbedding
	Filter
	Limit  int
	Offset int
	TopK   int
	Debug  bool
}

type Response struct {
	// AssetIDs is the requested page of fused Asset IDs in rank order. The
	// caller loads the Assets; an ID whose Asset has left the requested
	// lifecycle state since retrieval is dropped there.
	AssetIDs          []uuid.UUID
	TotalCandidates   int
	CandidatePoolSize int
	Sources           []SourceMeta
	Debug             []AssetDebug
}

type SourceMeta struct {
	Type           string        `json:"type"`
	Weight         float64       `json:"weight"`
	CandidateCount int           `json:"candidate_count"`
	Duration       time.Duration `json:"-"`
	DurationMs     int64         `json:"duration_ms"`
	Error          string        `json:"error,omitempty"`
}

type Contribution struct {
	Rank     int     `json:"rank"`
	Weight   float64 `json:"weight"`
	RRFScore float64 `json:"rrf_score"`
	RawScore float64 `json:"raw_score"`
}

type AssetDebug struct {
	AssetID       string                  `json:"asset_id"`
	Score         float64                 `json:"score"`
	Contributions map[string]Contribution `json:"contributions"`
}

type Candidate struct {
	AssetID  uuid.UUID
	Source   string
	Rank     int
	RawScore float64
	// BestTsMs is the nearest matching frame timestamp for video assets
	// (frame_ts_ms of the max-pooled row). Nil for photos / non-embedding sources.
	BestTsMs *int32
}

type Retriever interface {
	Source() string
	Weight() float64
	Retrieve(ctx context.Context, req Request) ([]Candidate, error)
}

type QueryEmbedding struct {
	Model  string
	Vector []float32
}

type EmbedQueryFunc func(ctx context.Context, query string) (QueryEmbedding, error)
type ResolveEmbeddingSpaceFunc func(ctx context.Context, model string, dimensions int) (EmbeddingSpace, error)

// EmbeddingSpace is the catalog vector space a query embedding is searched
// in: its ID scopes the Vec1 rows, and ModelID and Dimensions describe the
// vectors stored there.
type EmbeddingSpace struct {
	ID         int64
	ModelID    string
	Dimensions int64
}

// LifecycleActive is the lifecycle state that browse and search show by
// default; "missing" and "trashed" Assets are listed only when asked for.
const LifecycleActive = "active"

func (f Filter) lifecycleState() string {
	if f.LifecycleState == nil || *f.LifecycleState == "" {
		return LifecycleActive
	}
	return *f.LifecycleState
}
