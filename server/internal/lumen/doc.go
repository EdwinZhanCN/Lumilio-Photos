// Package lumen is the ML client: it runs the Photos ML tasks on Home Native
// nodes that the Lumen SDK discovers.
//
// [Service] (built by [New], or by [NewFromAppConfig] from the manifest's
// lumen section) embeds text and images ([Service.SemanticTextEmbed],
// [Service.SemanticImageEmbed]), classifies species, recognizes faces, and
// reads text. Each Photos task ([Tasks], such as [TaskSemanticImageEmbed])
// runs one Home Native contract; [OfferingTask] names the task an offering
// serves, and [Service.IsTaskAvailable] reports whether a usable node offers
// it. [NewDisabled] is the Service of a Server with ML switched off: its
// inference calls fail with [ErrDisabled] and no task is available. The
// client keeps no cache and adds no retry beyond moving to another node, so a
// missing task fails at once and River's backoff retries the job.
//
// The Lumen SDK owns discovery — bounded DNS-SD scans, strict service
// correlation, transport state, and the in-band capability verdict — and the
// Server consumes one immutable SDK runtime snapshot ([RuntimeSnapshot])
// through [Service.RuntimeSnapshot]. It maps every SDK field it uses from the
// manifest's lumen section and never calls SDK defaults or environment
// loading. Failed scans keep prior observations; only consecutive successful
// omissions expire a node; mDNS, broker, and static sources are additive.
// GET /api/v1/capabilities exposes only aggregate discovery state and task
// availability, and the administrator-only GET /api/v1/admin/lumen/runtime
// adds bounded per-node diagnostics; neither returns raw TXT metadata or
// resolver errors.
package lumen
