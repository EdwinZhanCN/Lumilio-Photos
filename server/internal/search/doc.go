// Package search answers library queries by fusing independent retrievers.
//
// Each [Retriever] is self-thresholded and returns [Candidate] values:
// [EmbeddingRetriever] (Vec1 semantic vectors with a cosine floor),
// [TextRetriever] for places, and [BleveOCRRetriever] over the OCR sidecar.
// [FuseSet] merges channels with weighted reciprocal-rank fusion and no TopK;
// [AggregateService] runs the retrievers for a [Request], applies the
// [Filter], and [HydrateAssets] loads the ranked catalog rows.
//
// The package also holds the pure math for zero-shot classification:
// prompt-ensemble prototypes ([EnsemblePrototype]), contrastive scoring
// against L2-normalized embeddings ([ContrastiveScore]), and confidence
// calibration ([ScoreToConfidence]). It has no ML or imaging (libvips)
// dependency, so it is cheap to unit-test. The indexes the retrievers read are
// built by [server/internal/search/indexing].
package search
