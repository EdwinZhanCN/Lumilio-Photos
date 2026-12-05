// Package search is the HTTP transport of AI indexing and zero-shot
// classification, registered on Huma through [server/internal/api/httpx]
// and calling [server/internal/search/indexing.Service] and
// [server/internal/search/indexing.ClassifierService].
//
// The indexing operations under /api/v1/assets/indexing are for an
// administrator: index coverage and queued jobs, a background rebuild of the
// missing (or, with reset_semantic, every) photo and video index, and the
// state of one rebuild receipt, which completes only once every page was
// requested and every stage it asked for applied. BioCLIP is rebuilt per
// album, never here. The classifier preview embeds ad-hoc prompts and
// answers 503 while Image Semantic Analysis is unavailable.
//
// Semantic and sectioned asset search stay with the asset operations, which
// call [server/internal/assets.Service].
package search
