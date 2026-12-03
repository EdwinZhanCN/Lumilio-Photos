package species

// SpeciesPredictionMeta is one species label the classifier gave an Asset,
// with its confidence score.
type SpeciesPredictionMeta struct {
	Label string  `json:"label"` // 物种标签
	Score float32 `json:"score"` // 置信度分数
}
