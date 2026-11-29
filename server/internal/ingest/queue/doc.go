// Package queue adapts River to Lumilio's catalog-owned work model.
//
// [Scheduler] is the bounded pass that derives disposable River macro jobs
// from catalog desired/applied state; [SchedulerWake] coalesces commit hints
// so new work is noticed promptly while the periodic pass remains the recovery
// path. Two wakes cover work no commit announces: a pass runs when a deferred
// scan or asset retry falls due, and after River commits a finished job, so a
// request skipped as a duplicate of that running job is derived again at once.
//
// [New] builds the River client over QueueDB. Its driver tells the producer
// about every committed insert and short snooze directly, because River's
// notification limiter drops an insert that follows another within the fetch
// cooldown and the fetch poll is only a fallback. The macro workers
// ([IngestMacroWorker], [AnalyzeAssetWorker],
// [GenerateAssetDerivativesWorker], [TranscodeMediaWorker],
// [EnrichAssetWorker], [ScanRepositoryBatchWorker],
// [RebuildProjectionBatchWorker], [BackupCatalogWorker]) run processors and
// hand results to the commit coordinator. [EnrichmentRunner] executes ML
// enrichment steps against Lumen.
//
// River never decides whether product work exists; a lost QueueDB only delays
// work until the next scheduler pass.
//
// River has one catalog_macro queue and exactly eight durable kinds (see
// [server/internal/work/jobs.RuntimeJobCatalog]). Request QoS stays in the
// catalog and is emitted as River priority, never as job arguments. River
// uniqueness is by immutable macro arguments, never a time window; discarded
// deliveries do not keep uniqueness, so a still-runnable catalog generation
// starts a fresh bounded delivery. asset_pipeline_failures is catalog product
// state fenced by source content, pipeline version, and desired version: River
// delivery attempts never decide retry or terminal outcomes.
//
// [RequeueOrphanedJobs] runs at startup, before the River client starts and
// only once the Server holds the QueueDB ownership lock: it returns the jobs a
// forcibly stopped Server left running to available, so they run again at
// once instead of waiting out River's hour-long stuck-job rescue.
package queue
