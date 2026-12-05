// Package indexing builds and maintains what library search reads: semantic
// embeddings, OCR text, zero-shot classifier tags, and the rebuild requests
// that refill them.
//
// [Service] (built by [New]) reports index coverage as [Stats] per [Task] and
// queues rebuilds ([Service.EnqueueReindexAssets]) as receipts whose bounded
// pages a rebuild macro prepares ([PreparedReindex]) and the commit
// coordinator applies with [Service.ApplyPreparedReindexTx].
// [IsTaskRuntimeAvailable] reports whether a healthy Lumen node can run a
// task.
//
// [EmbeddingService] resolves the default search space as a
// [server/internal/search.EmbeddingSpace] and reads an Asset's stored vector
// as a visual-similarity query; it writes nothing else, since every stored
// embedding arrives through the commit coordinator. Every semantic vector,
// stored or queried, passes through
// [CanonicalizeSemanticVector] into the one [CanonicalEmbeddingDim]
// unit-length space. [ClassifierService] scores stored image embeddings
// against cached prompt prototypes, built with the classify math in
// [server/internal/search.EnsemblePrototype]. A query or classifier that
// cannot run fails with [ErrSemanticSearchUnavailable].
//
// Asynchronous results reach the catalog only through the commit
// coordinator, which calls the transaction-scoped writers
// [ApplyEmbeddingTx], [ApplyVideoFrameEmbeddingsTx], [ApplyAestheticScoreTx],
// [ApplyOCRResultsTx] (which also queues the OCR search-index projection),
// and [ApplyAIGeneratedTagsTx] (which replaces only generated tag sources,
// never [AssetTagSourceUser] tags).
package indexing
