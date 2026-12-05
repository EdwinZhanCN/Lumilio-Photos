package search

// RebuildAssetIndexesRequestDTO scopes an index rebuild. Every field is
// optional; an empty request rebuilds the missing indexes of every
// repository, 200 Assets per page.
type RebuildAssetIndexesRequestDTO struct {
	RepositoryID string   `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Tasks        []string `json:"tasks,omitempty" example:"semantic,ocr"`
	Limit        int      `json:"limit,omitempty" minimum:"1" maximum:"500" example:"200"`
	MissingOnly  *bool    `json:"missing_only,omitempty" example:"true"`
	// ResetSemantic globally wipes all photo and video semantic vectors and
	// rebuilds both lanes from scratch. Use after switching the embedding model
	// (drop+refill) so no two models' vectors are mixed. Repository-scoped resets
	// are rejected; the semantic task must be included.
	ResetSemantic *bool `json:"reset_semantic,omitempty" example:"false"`
}

type RebuildAssetIndexesResponseDTO struct {
	Status         string   `json:"status" example:"queued"`
	Message        string   `json:"message" example:"Index rebuild job queued successfully"`
	ReceiptID      string   `json:"receipt_id,omitempty" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	RequestedTasks []string `json:"requested_tasks"`
	DisabledTasks  []string `json:"disabled_tasks,omitempty"`
	Limit          int      `json:"limit" example:"200"`
	MissingOnly    bool     `json:"missing_only" example:"true"`
	RepositoryID   *string  `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// AssetIndexingRebuildStatusDTO reports one rebuild receipt. "completed" means
// every page was requested and every enrichment stage it requested applied;
// index coverage alone cannot distinguish that from an earlier rebuild.
type AssetIndexingRebuildStatusDTO struct {
	ReceiptID     string `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	State         string `json:"state" enum:"pending,completed,failed" example:"pending"`
	TerminalError string `json:"terminal_error,omitempty" example:"attempts_exhausted"`
}

type AssetIndexingTaskStatsDTO struct {
	IndexedCount int `json:"indexed_count" example:"1200"`
	QueuedJobs   int `json:"queued_jobs" example:"12"`
	TotalCount   int `json:"total_count" example:"2400"`
}

type AssetIndexingTaskSetStatsDTO struct {
	Semantic      AssetIndexingTaskStatsDTO `json:"semantic"`
	BioCLIP       AssetIndexingTaskStatsDTO `json:"bioclip"`
	OCR           AssetIndexingTaskStatsDTO `json:"ocr"`
	Face          AssetIndexingTaskStatsDTO `json:"face"`
	VideoSemantic AssetIndexingTaskStatsDTO `json:"video_semantic"`
}

type AssetIndexingStatsResponseDTO struct {
	PhotoTotal  int                          `json:"photo_total" example:"2400"`
	VideoTotal  int                          `json:"video_total" example:"120"`
	ReindexJobs int                          `json:"reindex_jobs" example:"1"`
	Tasks       AssetIndexingTaskSetStatsDTO `json:"tasks"`
}

// ClassifierPreviewRequestDTO is an ad-hoc zero-shot classifier evaluated live
// over catalog assets, used to tune prompts and thresholds before saving.
type ClassifierPreviewRequestDTO struct {
	PositivePrompts []string `json:"positive_prompts" minItems:"1" doc:"At least one prompt; none may be empty"`
	NegativePrompts []string `json:"negative_prompts" required:"false"`
	Threshold       float64  `json:"threshold" required:"false"`
	Limit           int      `json:"limit" required:"false"`
}

// ClassifierPreviewMatchDTO is one asset that matched the preview classifier.
type ClassifierPreviewMatchDTO struct {
	AssetID string  `json:"asset_id"`
	Score   float64 `json:"score"`
}

// ClassifierPreviewResponseDTO is the ranked result of a preview run.
type ClassifierPreviewResponseDTO struct {
	Count   int                         `json:"count"`
	Matches []ClassifierPreviewMatchDTO `json:"matches"`
}
