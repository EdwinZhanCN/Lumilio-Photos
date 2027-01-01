package wait

import "time"

// Budget is a named bound. It has no public constructor: the closed list below
// is the whole of it, and another budget is an amendment (DESIGN 6.5).
type Budget struct {
	name string
	d    time.Duration
}

// Name is the budget's name, for logs.
func (b Budget) Name() string { return b.name }

const (
	minute = 60 * time.Second
	hour   = 60 * minute

	speciesRequest = 8 * time.Second
)

// The budgets of DESIGN 6.5, values the old server's where it had one.
var (
	TryOnly             = Budget{"TryOnly", 0}
	ProcessLock         = Budget{"ProcessLock", 5 * time.Second}
	Lease               = Budget{"Lease", 30 * time.Second}
	BarrierDrain        = Budget{"BarrierDrain", 30 * time.Second}
	WriteForeground     = Budget{"WriteForeground", 5 * time.Second}
	WriteBackground     = Budget{"WriteBackground", 60 * time.Second}
	ReadSnapshot        = Budget{"ReadSnapshot", 5 * time.Second}
	Cleanup             = Budget{"Cleanup", 30 * time.Second}
	Shutdown            = Budget{"Shutdown", 10 * time.Second}
	Quiesce             = Budget{"Quiesce", 15 * minute}
	AgentRun            = Budget{"AgentRun", 2 * hour}
	DeriverIdle         = Budget{"DeriverIdle", 30 * time.Second}
	DeriverRetry        = Budget{"DeriverRetry", 5 * time.Second}
	BusySnooze          = Budget{"BusySnooze", 5 * time.Second}
	Continuation        = Budget{"Continuation", 25 * time.Millisecond}
	DeliveryIngest      = Budget{"DeliveryIngest", 30 * minute}
	DeliveryAnalyze     = Budget{"DeliveryAnalyze", 10 * minute}
	DeliveryDerivatives = Budget{"DeliveryDerivatives", 30 * minute}
	DeliveryTranscode   = Budget{"DeliveryTranscode", 2 * hour}
	DeliveryEnrich      = Budget{"DeliveryEnrich", 2 * hour}
	DeliveryScan        = Budget{"DeliveryScan", 15 * minute}
	DeliveryProjection  = Budget{"DeliveryProjection", 30 * minute}
	DeliveryBackup      = Budget{"DeliveryBackup", 30 * minute}
	// StreamIdle is the old heartbeat interval of the agent run stream
	// (legacy: server/internal/api/agent/stream.go:22-23).
	StreamIdle = Budget{"StreamIdle", 30 * time.Second}
	// HostPoll: how long a route of the host interface holds its answer while
	// nothing changes.
	HostPoll = Budget{"HostPoll", 25 * time.Second}
	// SideEvent is as StreamIdle (amendment 161). TODO(port): the old send had no bound.
	SideEvent = Budget{"SideEvent", 30 * time.Second}
	// ProviderValidation: one outbound check of an LLM provider draft
	// (legacy: server/internal/system/settings.go:504; amendment 457).
	ProviderValidation = Budget{"ProviderValidation", 15 * time.Second}
	// CloudProvider: one cloud create, challenge or reconnect operation, catalog
	// reads and writes included (legacy: server/internal/api/cloud/cloud.go:20-21,
	// providerTimeout; amendment 471).
	CloudProvider = Budget{"CloudProvider", 30 * time.Second}
	// ImportDrain: how long a cancel or resume waits for the run's goroutine to
	// finish the file in hand (legacy:
	// server/internal/ingest/cloud/sync_service.go:735-740, :768-773; amendment
	// 471). TODO(port): the old wait had no bound; the bound of one file's materialize is DeliveryIngest.
	ImportDrain = Budget{"ImportDrain", 30 * minute}
	// SearchRequest: one search request that embeds its query, the inference
	// call and the request's reads (amendment 543), and one classifier preview,
	// POST /api/v1/classifiers/preview, which embeds its prompts (amendment
	// 565). TODO(port): the old search had no bound but the request's own end;
	// the old preview had none either (legacy:
	// server/internal/api/search/search.go:241-262).
	SearchRequest = Budget{"SearchRequest", 30 * time.Second}
	// ClassifierPrototypes: the startup build of the zero-shot prototypes, all
	// its passes together (legacy: server/app/app.go:1544, buildCtx; amendment
	// 565).
	ClassifierPrototypes = Budget{"ClassifierPrototypes", 5 * minute}
	// VectorTraining: one ANN training of the semantic vector index, on a
	// reader, over at most 100 000 vectors.
	VectorTraining = Budget{"VectorTraining", 10 * minute}
	// SpeciesRequest: one outbound GET of the species reference lookup, body
	// read included (legacy: server/internal/species/reference.go:62,68;
	// amendment 458).
	SpeciesRequest = Budget{"SpeciesRequest", speciesRequest}
	// SpeciesLookup: one GET /api/v1/species/reference: at most four
	// SpeciesRequest GETs (amendment 458).
	SpeciesLookup = Budget{"SpeciesLookup", 4 * speciesRequest}
	// TailnetCall: one question to the server's own Tailscale node, which
	// answers from memory.
	TailnetCall = Budget{"TailnetCall", 10 * time.Second}
	// TailnetCertificate: one certificate from the certificate authority, its
	// DNS challenge included.
	TailnetCertificate = Budget{"TailnetCertificate", 3 * minute}
	// TailnetPoll and TailnetIdle: how long between two looks at the node,
	// while somebody may be watching it come up and once it serves.
	TailnetPoll = Budget{"TailnetPoll", 2 * time.Second}
	TailnetIdle = Budget{"TailnetIdle", 30 * time.Second}
	// TailnetDrain: the requests over the tailnet when its listener goes. It is
	// well within Shutdown, in which the node is closed after them.
	TailnetDrain = Budget{"TailnetDrain", 3 * time.Second}
	// TailnetRetry: how long until a failed node is made again. The
	// certificate authority allows few failures an hour for one name.
	TailnetRetry = Budget{"TailnetRetry", 15 * minute}
)
