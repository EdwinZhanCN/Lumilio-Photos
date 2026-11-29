package queue

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"server/config"
	"server/internal/catalog"
	"server/internal/work/jobs"
	"server/internal/work/pipeline"
	"server/internal/work/qos"
)

func TestAssetJobArgsAreTypedAndRejectUnknownStages(t *testing.T) {
	assetID, sourceFence := uuid.New(), uuid.New()
	tests := []struct {
		name  string
		stage pipeline.Stage
		want  any
	}{
		{"analyze", pipeline.StageAnalyze, jobs.AnalyzeAssetArgs{}},
		{"derivatives", pipeline.StageDerivatives, jobs.GenerateAssetDerivativesArgs{}},
		{"transcode", pipeline.StageTranscode, jobs.TranscodeMediaArgs{}},
		{"enrich", pipeline.StageEnrich, jobs.EnrichAssetArgs{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := assetJobArgs(assetID, sourceFence, 7, pipeline.AssetPipelineVersion, test.stage)
			if err != nil {
				t.Fatal(err)
			}
			switch test.want.(type) {
			case jobs.AnalyzeAssetArgs:
				if _, ok := got.(jobs.AnalyzeAssetArgs); !ok {
					t.Fatalf("got %T, want analyze args", got)
				}
			case jobs.GenerateAssetDerivativesArgs:
				if _, ok := got.(jobs.GenerateAssetDerivativesArgs); !ok {
					t.Fatalf("got %T, want derivatives args", got)
				}
			case jobs.TranscodeMediaArgs:
				if _, ok := got.(jobs.TranscodeMediaArgs); !ok {
					t.Fatalf("got %T, want transcode args", got)
				}
			case jobs.EnrichAssetArgs:
				if _, ok := got.(jobs.EnrichAssetArgs); !ok {
					t.Fatalf("got %T, want enrich args", got)
				}
			}
		})
	}
	if _, err := assetJobArgs(assetID, sourceFence, 7, pipeline.AssetPipelineVersion, pipeline.Stage("unknown")); err == nil {
		t.Fatal("unknown asset stage was silently converted to a job")
	}
}

// A queued scan deferred by not_before (a settle follow-up) must start when it
// falls due, not on the next periodic pass: nothing commits at that moment to
// wake the scheduler.
func TestSchedulerRunsADeferredScanWhenItFallsDue(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	database, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(root, "catalog.sqlite3")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	location, repositoryID := uuid.New(), uuid.New()
	due := time.Now().Add(500 * time.Millisecond)
	if _, err := database.SQL.ExecContext(ctx, `
 INSERT INTO storage_locations(storage_location_id,name,path,kind,created_at,updated_at) VALUES(?,'location','/media','external',1,1);
 INSERT INTO repositories(repo_id,name,path,created_at,updated_at,storage_location_id,path_case,path_normalization) VALUES(?,'deferred','/deferred',1,1,?,'sensitive','none');
 INSERT INTO repository_scans(scan_id,repository_id,trigger,scope_path,status,not_before,created_at,updated_at) VALUES(?,?,'settle','','queued',?,1,1);`,
		location, repositoryID, location, uuid.New(), repositoryID, due.UnixMicro()); err != nil {
		t.Fatal(err)
	}

	started := make(chan time.Time, 1)
	workers := river.NewWorkers()
	river.AddWorker(workers, &ScanRepositoryBatchWorker{Execute: func(context.Context, qos.Class, jobs.ScanRepositoryBatchArgs) (bool, error) {
		select {
		case started <- time.Now():
		default:
		}
		return false, nil
	}})
	client := startTestClient(t, workers, nil)
	scheduler, err := NewScheduler(database.Reader, database.Writer, database.ReaderQueries, client, make(chan struct{}), 8, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	runCtx, stop := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = scheduler.Run(runCtx) }()
	defer func() { stop(); <-stopped }()

	select {
	case at := <-started:
		if at.Before(due) {
			t.Fatalf("the deferred scan started %s before its not_before", due.Sub(at))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a deferred scan did not start when it fell due: it is waiting for the periodic pass")
	}
}
