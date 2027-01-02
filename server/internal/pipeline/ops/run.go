package ops

import (
	"errors"
	"fmt"
	"io"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/exiftool"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/repofs"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// run is one delivery the gate let through.
type run struct {
	compose.Identity
	Class pipeline.Class
}

// Registrations are the four routes the unit serves, each with the budget of
// its kind (DESIGN 6.5).
func (s *Service) Registrations() []work.Registration {
	return []work.Registration{
		{Kind: KindAnalyze, Budget: wait.DeliveryAnalyze, Handler: s.handler(pipeline.Analyze, s.analyze)},
		{Kind: KindDerivatives, Budget: wait.DeliveryDerivatives, Handler: s.handler(pipeline.Derivatives, s.derivatives)},
		{Kind: KindTranscode, Budget: wait.DeliveryTranscode, Handler: s.handler(pipeline.Transcode, s.transcode)},
		{Kind: KindEnrich, Budget: wait.DeliveryEnrich, Handler: s.handler(pipeline.Enrich, s.enrich)},
	}
}

// Sources is the deriver's one read: the stages that may run now, in the order
// they are taken, and the earliest instant a cooling stage becomes due (DESIGN
// 7.3, amendment 445; legacy: ingest/queue/scheduler.go derive). An enrichment
// whose capabilities the connected Lumi nodes do not all offer waits until they
// do: the deriver looks again at least every DeriverIdle.
func (s *Service) Sources() []work.Source {
	return []work.Source{{Name: "asset-stages", Read: func(now time.Time) db.Read[states.Plan] {
		return func(q db.Query) (states.Plan, error) {
			hold, err := s.hold(q)
			if err != nil {
				return states.Plan{}, err
			}
			return compose.Map(stages.Due(now, DeriveBatch, hold), PlanOf)(q)
		}
	}}}
}

// PlanOf turns the due stages into the deliveries to insert, each of the kind
// of its stage and the class and rank the stage has (INV-71).
func PlanOf(due pipelinestore.DuePlan) states.Plan {
	p := states.Plan{Next: due.Next}
	for _, d := range due.Stages {
		p.Due = append(p.Due, states.Insert{
			Kind: Kinds[d.Identity.Stage], Key: Key(d.Identity),
			Priority: states.Class(d.Class), Rank: d.Rank,
		})
	}
	return p
}

// errStale is a delivery whose source is no longer the one it was derived for,
// found by the catalog (K1 to K3 of DESIGN 7.3): the Asset is gone, inactive,
// of other content, or has no present file.
var errStale = compose.ErrStale

// errSourceChanged is the original on disk not being the size its content has
// (K4 of DESIGN 7.3): a fact only the disk holds, which the deriver cannot
// see, so it never ends a delivery Stale. Each stage maps it by the table of
// 7.3: analyze acknowledges without metadata, derivatives and transcode snooze
// DeriverIdle, enrich skips the part.
var errSourceChanged = errors.New("pipeline: the original is not the size of its content")

// sourceChanged is K4 however it was found: the verify, the photo read,
// exiftool.ExtractFile or repofs.PublishCopy.
func sourceChanged(err error) bool {
	return errors.Is(err, errSourceChanged) || errors.Is(err, exiftool.ErrSourceChanged) || errors.Is(err, repofs.ErrSourceChanged)
}

// commitError is the failure of a catalog commit (a writer's refusal, a
// transaction error, the settle mismatch): not a failure of the Asset's stage,
// so the delivery is retried and no failure is recorded (legacy:
// app/pipeline_failure.go:37-38, ingest/commit/typed_catalog.go:12-31).
type commitError struct{ err error }

func (e commitError) Error() string { return "commit: " + e.err.Error() }
func (e commitError) Unwrap() error { return e.err }

// committed marks err, the answer of a Catalog commit, as a commit failure.
func committed(err error) error {
	if err == nil {
		return nil
	}
	return commitError{err}
}

// frozen is a clock that stands still at one instant.
type frozen struct {
	clock.Clock
	at time.Time
}

func (f frozen) Now() time.Time { return f.at }

// snoozeFor is the length of a budget: a deadline of it started and read on a
// clock that does not move, so neither the time the work took nor the time
// between two reads is in it (legacy: ingest/queue/repository_busy.go:16,24).
func (s *Service) snoozeFor(b wait.Budget) time.Duration {
	at := s.cfg.Clock.Now()
	return b.Start(frozen{s.cfg.Clock, at}).At().Sub(at)
}

// handler is the delivery of one stage: the arguments, the gate, the work, and
// what the work's end means (legacy: app/pipeline_failure.go
// guardAssetExecution). A delivery of a generation that is not executable ends
// without work; a stage backing off waits for the end of its cooldown without
// spending an attempt; the end of the delivery's deadline or of the generation
// is retried without a failure, before a busy refusal is read (legacy:
// pipeline_failure.go:37-45); a repository that is busy snoozes; a face apply the fence of a people
// rebuild refuses snoozes BusySnooze without spending an attempt (DESIGN 6.6,
// amendments 004, 013); a face apply of an Asset whose last file has gone is
// stale; a failed catalog commit is retried without a failure; a
// changed original is the snooze of K4; an enrichment whose Lumi node has gone
// snoozes DeriverIdle and is no failure; any other error is a failure of the
// Asset's stage, recorded in the catalog, and the delivery is complete: the
// catalog owns the cooldown, the failure budget and the terminal outcome
// (INV-68).
func (s *Service) handler(stage pipeline.Stage, work_ func(dl wait.Deadline, r run) error) work.Handler {
	return func(dl wait.Deadline, d work.Delivery) work.Outcome {
		i, err := ParseKey(stage, d.Key)
		if err != nil {
			return work.Cancel(err)
		}
		now := s.cfg.Clock.Now()
		g, err := s.cfg.Catalog.Gate(dl, i, now)
		if err != nil {
			return work.Retry(err)
		}
		switch g.Gate {
		case pipeline.Skip:
			return work.Stale()
		case pipeline.Wait:
			return work.Snooze(untilRetry(g.RetryAfter, now))
		case pipeline.Run:
		}
		err = work_(dl, run{Identity: i, Class: g.Class})
		switch {
		case err == nil:
			return work.Done()
		case errors.Is(err, people.ErrRebuildRunning):
			return work.Snooze(s.snoozeFor(wait.BusySnooze))
		case errors.Is(err, errNoNode):
			return work.Snooze(s.snoozeFor(wait.DeriverIdle))
		case errors.Is(err, people.ErrNoActiveLocation):
			return work.Stale()
		case errors.As(err, new(commitError)):
			return work.Retry(err)
		case errors.Is(err, errStale):
			return work.Stale()
		case sourceChanged(err):
			return work.Snooze(s.snoozeFor(wait.DeriverIdle))
		case dl.Err() != nil || errors.Is(err, repofs.ErrStopped):
			return work.Retry(err)
		case errors.Is(err, repofs.ErrBusy):
			return work.Snooze(s.snoozeFor(wait.BusySnooze))
		}
		out, ferr := s.cfg.Catalog.Failed(dl, pipelinestore.Failed{
			Identity: i, Previous: g.Failures, Unsupported: errors.Is(err, pipeline.ErrUnsupportedMedia),
		})
		if ferr != nil {
			return work.Retry(errors.Join(err, ferr))
		}
		if out == pipeline.Applied {
			s.log.Warn("asset processing failure recorded", "asset", i.Asset.String(), "stage", string(i.Stage),
				"desired", i.Desired, "failures", g.Failures+1, "err", err)
		}
		return work.Done()
	}
}

// step runs fn as one step of the delivery under the governor: the demand of
// the step for the media type, at the class the stage was requested at (legacy:
// execution.Engine.Run with demand.Demand).
func (s *Service) step(dl wait.Deadline, r run, step states.Step, media states.MediaType, fn func() error) error {
	if s.cfg.Admission == nil {
		return fmt.Errorf("%w: no governor", errUnconfigured)
	}
	res, err := s.cfg.Admission.Demands().Demand(step, media)
	if err != nil {
		return err
	}
	class, err := states.ClassFromQoS(states.Class(r.Class))
	if err != nil {
		return err
	}
	return s.cfg.Admission.Run(dl, work.Demand{Class: class, Resources: res}, fn)
}

// handle is the Repository as repofs opens it: its row, and the cutover of
// the access.View that read the row. Admission is refused at once when a
// barrier covers the Repository or committed a change after that read (INV-52).
// The row's reachability is decided by repofs after the admission (amendment
// 529): maintenance is repofs.ErrBusy, which the handler snoozes; any other
// state not active is repofs.ErrOffline, a failure of the stage, as the old
// guardAssetExecution answered OpenContext's ErrRepositoryUnavailable.
func handle(r storagestore.Repo, cutover repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path,
		Rules:        repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)},
		Cutover:      cutover,
		Reachability: string(r.Reachability)}
}

// source is the original the delivery reads, as the Repository handle repofs
// opens and the media path in it: the source's places are tried in the order
// the catalog read them (Repository, then path; nothing is preferred), and the
// first that opens is the one read (legacy: processors/asset_source.go
// resolveCurrentAssetSource, storage/locations/resolver.go OpenAsset). A place
// whose path does not parse, whose handle is refused or whose open fails
// before the file is observed adds its failure and the next is tried; when
// none opens the answer is every failure joined, so a busy Repository among
// them snoozes the delivery and offline ones fail it (legacy:
// app/pipeline_failure.go). The file opened not being the size of its content
// ends the search at once (K4 of DESIGN 7.3; legacy: asset_source.go, the size
// compare). cutover is that of the access.View that read src.
func (s *Service) source(src compose.Located, cutover repofs.Cutover) (repofs.Repo, repofs.Path, error) {
	if len(src.Places) == 0 {
		return repofs.Repo{}, repofs.Path{}, errStale
	}
	var failed []error
	for _, p := range src.Places {
		path, err := repofs.ParseMedia(p.Path)
		if err != nil {
			failed = append(failed, fmt.Errorf("the path of the original: %w", err))
			continue
		}
		repo := handle(p.Repository, cutover)
		observed, got := false, int64(0)
		err = s.cfg.Reads.WithStream(repo, path, func(_ io.ReadSeeker, n, _ int64) error {
			observed, got = true, n
			return nil
		})
		switch {
		case !observed:
			failed = append(failed, err)
		case err != nil:
			return repofs.Repo{}, repofs.Path{}, err
		case got != src.Size:
			return repofs.Repo{}, repofs.Path{}, errSourceChanged
		default:
			return repo, path, nil
		}
	}
	return repofs.Repo{}, repofs.Path{}, errors.Join(failed...)
}
