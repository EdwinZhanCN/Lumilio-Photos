package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
)

// Stages is the only Go writer of asset_pipeline_state, asset_pipeline_failures
// and asset_pipeline_receipt_stages: machine asset-pipeline-stage. A stage is
// made pending by RequestStages (E1), applied or ended by Acknowledge (E2, E4,
// E5), and a failed execution is recorded by Fail (E3, E4, E5). The state of a
// stage is derived from its rows and the instant of the transaction; E6 to
// E10 write nothing and are read by Execution and Due.
type Stages struct{}

// Identity names one generation of one stage of one Asset: what a delivery
// carries, and what an outcome is compared with (legacy: AssetExecutionIdentity).
type Identity struct {
	Asset   id.ID
	Fence   id.ID
	Stage   pipeline.Stage
	Version string
	Desired int64
}

func (i Identity) check() error {
	if i.Asset.IsZero() || i.Fence.IsZero() || i.Version == "" || i.Desired <= 0 || !i.Stage.Valid() {
		return fmt.Errorf("%w: a stage identity names the Asset, the source, the stage, the version and the generation", pipeline.ErrInvalid)
	}
	return nil
}

func (i Identity) matches(r *pipeline.Row) bool {
	return r != nil && r.Fence == i.Fence && r.Version == i.Version && r.Desired == i.Desired
}

// stageRow is a state row left-joined to its failure row, as StageFacts,
// AssetStages and DueCandidates read it.
type stageRow = stageFactsRow

// factsOf maps a state row and its failure row to the facts at now.
func factsOf(r stageRow, now time.Time) (pipeline.Facts, error) {
	a, err := parseID(r.AssetID)
	if err != nil {
		return pipeline.Facts{}, err
	}
	fc, err := parseID(r.SourceContentID)
	if err != nil {
		return pipeline.Facts{}, err
	}
	row := &pipeline.Row{Asset: a, Stage: pipeline.Stage(r.Stage), Fence: fc, Version: r.PipelineVersion, Desired: r.DesiredVersion,
		Applied: r.AppliedVersion, Priority: pipeline.Class(r.Priority), UpdatedAt: instant(r.UpdatedAt)}
	if r.TerminalError != nil {
		row.Terminal = *r.TerminalError
	}
	f := pipeline.Facts{Row: row, Now: now}
	if r.FSourceContentID != nil {
		if r.FPipelineVersion == nil || r.FDesiredVersion == nil || r.FFailureCount == nil || r.FFailureCode == nil {
			return pipeline.Facts{}, fmt.Errorf("pipeline store: the failure row of %s %s is partly NULL", r.Stage, r.AssetID)
		}
		xf, err := parseID(*r.FSourceContentID)
		if err != nil {
			return pipeline.Facts{}, err
		}
		f.Failure = &pipeline.Failure{Fence: xf, Version: *r.FPipelineVersion, Desired: *r.FDesiredVersion, Count: int(*r.FFailureCount),
			RetryAfter: instant(r.FRetryAfter), Code: *r.FFailureCode}
	}
	return f, nil
}

// loadFacts reads a stage row and its failure row; Row is nil for none.
func loadFacts(q db.Query, asset id.ID, stage pipeline.Stage, now time.Time) (pipeline.Facts, error) {
	r, err := stageFacts(q, stageFactsParams{AssetID: asset.String(), Stage: string(stage)})
	if noRows(err) {
		return pipeline.Facts{Now: now}, nil
	}
	if err != nil {
		return pipeline.Facts{}, fmt.Errorf("read stage %s of %s: %w", stage, asset, err)
	}
	f, err := factsOf(r, now)
	if err != nil {
		return pipeline.Facts{}, fmt.Errorf("read stage %s of %s: %w", stage, asset, err)
	}
	return f, nil
}

// loadAll reads every stage row of an Asset with its failure row, in stage order.
func loadAll(q db.Query, asset id.ID, now time.Time) ([]pipeline.Facts, error) {
	rows, err := assetStages(q, assetStagesParams{AssetID: asset.String()})
	if err != nil {
		return nil, fmt.Errorf("read stages of %s: %w", asset, err)
	}
	var out []pipeline.Facts
	for _, r := range rows {
		f, err := factsOf(stageRow(r), now)
		if err != nil {
			return nil, fmt.Errorf("read stages of %s: %w", asset, err)
		}
		out = append(out, f)
	}
	return out, nil
}

func rowsOf(facts []pipeline.Facts) []pipeline.Row {
	out := make([]pipeline.Row, 0, len(facts))
	for _, f := range facts {
		out = append(out, *f.Row)
	}
	return out
}

// Facts reads the facts a stage's state is derived from at now.
func (Stages) Facts(asset id.ID, stage pipeline.Stage, now time.Time) db.Read[pipeline.Facts] {
	return func(q db.Query) (pipeline.Facts, error) { return loadFacts(q, asset, stage, now) }
}

// State is the state of a stage at an instant; none for a stage never requested.
func (Stages) State(asset id.ID, stage pipeline.Stage, now time.Time) db.Read[pipeline.StageState] {
	return func(q db.Query) (pipeline.StageState, error) {
		f, err := loadFacts(q, asset, stage, now)
		return pipeline.StageOf(f), err
	}
}

// ForAsset lists the facts of every stage of an Asset, in stage order.
func (Stages) ForAsset(asset id.ID, now time.Time) db.Read[[]pipeline.Facts] {
	return func(q db.Query) ([]pipeline.Facts, error) { return loadAll(q, asset, now) }
}

// assetFacts is what an execution reads of the Asset of a stage.
type assetFacts struct {
	found   bool
	typ     asset.Type
	active  bool
	content id.ID
}

func loadAsset(q db.Query, aid id.ID) (assetFacts, error) {
	r, err := stageAsset(q, stageAssetParams{AssetID: aid.String()})
	if noRows(err) {
		return assetFacts{}, nil
	}
	if err != nil {
		return assetFacts{}, fmt.Errorf("read asset %s: %w", aid, err)
	}
	c, err := parseID(r.ContentID)
	if err != nil {
		return assetFacts{}, err
	}
	return assetFacts{found: true, typ: asset.Type(r.Type), active: r.LifecycleState == string(asset.LifecycleActive), content: c}, nil
}

// Execution is what a worker's pre-checks answer for a delivery.
type Execution struct {
	Gate  pipeline.Gate
	State pipeline.StageState
	// Failures is the failure count of the row's generation, which the worker
	// hands back with its failure (PreviousFailures).
	Failures int
	// RetryAfter is the end of the cooldown, the zero time for none.
	RetryAfter time.Time
}

// Execution runs the pre-checks of a delivery in the old order (legacy:
// guardAssetExecution): is the stage executable for this generation and Asset,
// are its prerequisites applied, is its cooldown over. Each is an event of the
// table that leaves the row as it is (E8, E10, E6).
func (Stages) Execution(i Identity, now time.Time) db.Read[Execution] {
	return func(q db.Query) (Execution, error) {
		if err := i.check(); err != nil {
			return Execution{}, err
		}
		facts, err := loadFacts(q, i.Asset, i.Stage, now)
		if err != nil {
			return Execution{}, err
		}
		a, err := loadAsset(q, i.Asset)
		if err != nil {
			return Execution{}, err
		}
		gf := pipeline.GateFacts{State: pipeline.StageOf(facts), Matches: i.matches(facts.Row),
			AssetCurrent: a.found && a.active && a.content == i.Fence, Ready: true}
		if gf.Matches && gf.AssetCurrent && pipeline.Executable(gf.State) && i.Stage == pipeline.Enrich {
			all, err := loadAll(q, i.Asset, now)
			if err != nil {
				return Execution{}, err
			}
			gf.Ready = pipeline.Ready(i.Stage, a.typ, i.Fence, i.Version, rowsOf(all))
		}
		g, err := pipeline.DecideGate(gf)
		if err != nil {
			return Execution{}, err
		}
		ex := Execution{Gate: g, State: gf.State}
		if gf.Matches {
			ex.Failures, ex.RetryAfter = facts.Failures(), facts.RetryAfter()
		}
		return ex, nil
	}
}

// DueStage is a stage the deriver asks a delivery for.
type DueStage struct {
	Identity Identity
	Class    pipeline.Class
	// Rank orders deliveries of one class, lower first (pipeline.Priority).
	Rank int
}

// DuePlan is what the stage deriver reads in one snapshot: the stages that may
// run at now, and the earliest instant at which a stage not yet due becomes
// due, so the scheduler wakes for it (zero for none; DESIGN 7.3, legacy:
// ingest/queue/scheduler.go:81-98).
type DuePlan struct {
	Stages []DueStage
	Next   time.Time
}

// Due lists up to limit stages that may run at now, in the order they are
// taken: by pipeline.Priority, then by class, then by when they were requested,
// then by Asset and stage (legacy: scheduler.derive). The SQL is a prefilter that narrows the
// candidates to the stages that are pending, whose Asset is active with the
// row's source and whose failure has cooled; each candidate is read again with
// the facts of its Asset (lifecycle, current content) and of its failure row
// and pipeline.DueOf decides it (the prefilter's EXISTS over a present file
// entry is the fact K3 passed as present), and an enrich behind an unapplied
// prerequisite is passed over (INV-71, DESIGN 7.3, amendment 440). Next is the
// earliest end of a cooldown still running on a pending stage of an active
// Asset (legacy: repository_scan_index.sql:515-516, MIN(retry_after) over
// asset_pipeline_failures with retry_after after now). The enrichments hold
// names are passed over in the SQL, so however many of them wait, the batch is
// filled with stages that can run.
func (Stages) Due(now time.Time, limit int, hold pipeline.Hold) db.Read[DuePlan] {
	return func(q db.Query) (DuePlan, error) {
		var plan DuePlan
		if limit <= 0 {
			return plan, nil
		}
		next, err := nextRetry(q, nextRetryParams{RetryAfter: micros(now)})
		if err != nil {
			return DuePlan{}, fmt.Errorf("read next stage retry: %w", err)
		}
		plan.Next = instant(next.NextRetry)
		page := max(limit, 64)
		for offset := 0; len(plan.Stages) < limit; offset += page {
			cands, err := loadCandidates(q, now, hold, page, offset)
			if err != nil {
				return DuePlan{}, err
			}
			for _, c := range cands {
				var rows []pipeline.Row
				if c.facts.Row.Stage == pipeline.Enrich {
					all, err := loadAll(q, c.facts.Row.Asset, now)
					if err != nil {
						return DuePlan{}, err
					}
					rows = rowsOf(all)
				}
				row := c.facts.Row
				if !pipeline.DueOf(c.facts, c.typ, c.active, c.present, c.content, rows) {
					continue
				}
				plan.Stages = append(plan.Stages, DueStage{
					Identity: Identity{Asset: row.Asset, Fence: row.Fence, Stage: row.Stage, Version: row.Version, Desired: row.Desired},
					Class:    row.Priority, Rank: pipeline.Priority(row.Stage, row.Applied),
				})
				if len(plan.Stages) == limit {
					return plan, nil
				}
			}
			if len(cands) < page {
				break
			}
		}
		return plan, nil
	}
}

// candidate is a stage row with its failure row and the facts of its Asset.
type candidate struct {
	facts   pipeline.Facts
	typ     asset.Type
	active  bool
	present bool
	content id.ID
}

func loadCandidates(q db.Query, now time.Time, hold pipeline.Hold, limit, offset int) ([]candidate, error) {
	rows, err := dueCandidates(q, dueCandidatesParams{HoldPhotos: hold.Photos, HoldVideos: hold.Videos, RetryAfter: micros(now), Limit: int64(limit), Offset: int64(offset)})
	if err != nil {
		return nil, fmt.Errorf("read due stages: %w", err)
	}
	var out []candidate
	for _, r := range rows {
		f, err := factsOf(stageRow{AssetID: r.AssetID, Stage: r.Stage, SourceContentID: r.SourceContentID, PipelineVersion: r.PipelineVersion,
			DesiredVersion: r.DesiredVersion, AppliedVersion: r.AppliedVersion, Priority: r.Priority, TerminalError: r.TerminalError,
			UpdatedAt: r.UpdatedAt, FSourceContentID: r.FSourceContentID, FPipelineVersion: r.FPipelineVersion,
			FDesiredVersion: r.FDesiredVersion, FFailureCount: r.FFailureCount, FRetryAfter: r.FRetryAfter, FFailureCode: r.FFailureCode}, now)
		if err != nil {
			return nil, fmt.Errorf("read due stages: %w", err)
		}
		c, err := parseID(r.ContentID)
		if err != nil {
			return nil, err
		}
		out = append(out, candidate{facts: f, typ: asset.Type(r.Type), active: r.LifecycleState == string(asset.LifecycleActive), present: r.Present, content: c})
	}
	return out, nil
}

// errInternal marks a state the decision and the write disagree on.
var errInternal = errors.New("pipeline store: the derived state is not the decided one")

// expect derives the stage again after a write and compares it with the state
// the cell decided (amendment 442: a derived state is derived again).
func expect(tx db.Tx, asset id.ID, stage pipeline.Stage, want pipeline.StageState) error {
	f, err := loadFacts(tx, asset, stage, tx.Now())
	if err != nil {
		return err
	}
	if got := pipeline.StageOf(f); got != want {
		return fmt.Errorf("%w: %s of %s is %s, the cell decided %s", errInternal, stage, asset, got, want)
	}
	return nil
}
