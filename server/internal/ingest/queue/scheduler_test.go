package queue

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"server/config"
	"server/internal/catalog"
	"server/internal/work/jobs"
	"server/internal/work/pipeline"
	"server/internal/work/qos"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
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

// An asset joins the wall once its first analyze lands, so a first analyze is
// derived ahead of older work of every other stage. A re-analyze of an asset
// already on the wall keeps its place in time.
func TestSchedulerDerivesFirstAnalyzesFirst(t *testing.T) {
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
	shown, arriving := uuid.New(), uuid.New()
	shownContent, arrivingContent := uuid.New(), uuid.New()
	if _, err := database.SQL.ExecContext(ctx, `
 INSERT INTO users(username,password,display_name,role,webauthn_user_handle,created_at,updated_at) VALUES('owner','x','Owner','admin',x'01',1,1);
 INSERT INTO storage_locations(storage_location_id,name,path,kind,created_at,updated_at) VALUES(?,'location','/media','external',1,1);
 INSERT INTO repositories(repo_id,name,path,created_at,updated_at,storage_location_id,path_case,path_normalization) VALUES(?,'r','/r',1,1,?,'sensitive','none');`,
		location, repositoryID, location); err != nil {
		t.Fatal(err)
	}
	for _, asset := range []struct{ id, content uuid.UUID }{{shown, shownContent}, {arriving, arrivingContent}} {
		if _, err := database.SQL.ExecContext(ctx, `
 INSERT INTO content_objects(content_id,hash_algorithm,full_hash,file_size,created_at) VALUES(?,'blake3-v1',?,1,1);
 INSERT INTO assets(asset_id,owner_id,content_id,type,original_filename,mime_type,upload_time,updated_at) VALUES(?,1,?,'PHOTO','a.jpg','image/jpeg',1,1);
 INSERT INTO repository_entries(entry_id,repository_id,path,path_key,parent_key,kind,size,mtime_ns,stat_checked_ns,state,content_id,asset_id,revision,updated_at) VALUES(?,?,?,?,'','file',1,1,1,'present',?,?,1,1);`,
			asset.content, strings.Repeat(asset.content.String()[:2], 32), asset.id, asset.content,
			uuid.New(), repositoryID, asset.id.String()+".jpg", asset.id.String()+".jpg", asset.content, asset.id); err != nil {
			t.Fatal(err)
		}
	}
	// The shown asset is being re-analyzed and still needs its derivatives;
	// its requests are older than everything the arriving asset asked for.
	stage := `INSERT INTO asset_pipeline_state(asset_id,source_content_id,stage,pipeline_version,desired_version,applied_version,priority,updated_at) VALUES(?,?,?,?,?,?,2,?)`
	for _, row := range []struct {
		asset, content    uuid.UUID
		stage             pipeline.Stage
		desired, applied  int
		updatedAtMicroSec int64
	}{
		{shown, shownContent, pipeline.StageAnalyze, 2, 1, 1},
		{shown, shownContent, pipeline.StageDerivatives, 1, 0, 1},
		{arriving, arrivingContent, pipeline.StageAnalyze, 1, 0, 2},
		{arriving, arrivingContent, pipeline.StageDerivatives, 1, 0, 2},
	} {
		if _, err := database.SQL.ExecContext(ctx, stage, row.asset, row.content, string(row.stage), pipeline.AssetPipelineVersion, row.desired, row.applied, row.updatedAtMicroSec); err != nil {
			t.Fatal(err)
		}
	}

	scheduler := &Scheduler{reader: database.Reader, writer: database.Writer, queries: database.ReaderQueries, batchSize: 8, interval: time.Minute}
	work, err := scheduler.derive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	type step struct {
		asset uuid.UUID
		kind  string
	}
	var got []step
	for _, item := range work {
		switch args := item.args.(type) {
		case jobs.AnalyzeAssetArgs:
			got = append(got, step{args.AssetID, args.Kind()})
		case jobs.GenerateAssetDerivativesArgs:
			got = append(got, step{args.AssetID, args.Kind()})
		}
	}
	analyze, derivatives := jobs.AnalyzeAssetArgs{}.Kind(), jobs.GenerateAssetDerivativesArgs{}.Kind()
	want := []step{{arriving, analyze}, {shown, analyze}, {shown, derivatives}, {arriving, derivatives}}
	if len(got) != len(want) {
		t.Fatalf("derived %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("derived %v, want %v", got, want)
		}
	}
}

// A changed fact derives one asset sidecar drain delivery, at background QoS
// and with the fixed arguments that keep it single-flight in River. A drain
// deferred by retry_after derives nothing until it falls due, and the next
// pass is timed for that moment.
func TestSchedulerDerivesTheAssetSidecarDrain(t *testing.T) {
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
	location, repositoryID, contentID, assetID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err := database.SQL.ExecContext(ctx, `
 INSERT INTO users(username,password,display_name,role,webauthn_user_handle,created_at,updated_at) VALUES('owner','x','Owner','admin',x'01',1,1);
 INSERT INTO storage_locations(storage_location_id,name,path,kind,created_at,updated_at) VALUES(?,'location','/media','external',1,1);
 INSERT INTO repositories(repo_id,name,path,created_at,updated_at,storage_location_id,path_case,path_normalization) VALUES(?,'sidecars','/sidecars',1,1,?,'sensitive','none');
 INSERT INTO content_objects(content_id,hash_algorithm,full_hash,file_size,created_at) VALUES(?,'blake3-v1',?,1,1);
 INSERT INTO assets(asset_id,owner_id,content_id,type,original_filename,mime_type,upload_time,updated_at) VALUES(?,1,?,'PHOTO','a.jpg','image/jpeg',1,1);
 INSERT INTO repository_entries(entry_id,repository_id,path,path_key,parent_key,kind,size,mtime_ns,stat_checked_ns,state,content_id,asset_id,revision,updated_at) VALUES(?,?,'a.jpg','a.jpg','','file',1,1,1,'present',?,?,1,1);`,
		location, repositoryID, location, contentID, strings.Repeat("ab", 32), assetID, contentID, uuid.New(), repositoryID, contentID, assetID); err != nil {
		t.Fatal(err)
	}
	scheduler := &Scheduler{reader: database.Reader, writer: database.Writer, queries: database.ReaderQueries, batchSize: 8, interval: time.Minute}
	drains := func() []derivedWork {
		t.Helper()
		work, err := scheduler.derive(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var found []derivedWork
		for _, item := range work {
			if args, ok := item.args.(jobs.RebuildProjectionBatchArgs); ok && args.ProjectionKind == "asset_sidecar" {
				found = append(found, item)
			}
		}
		return found
	}
	if got := drains(); len(got) != 0 {
		t.Fatalf("an Asset with no facts change derived %d drains", len(got))
	}

	if _, err := database.SQL.ExecContext(ctx, `UPDATE assets SET liked = 1 WHERE asset_id = ?`, assetID); err != nil {
		t.Fatal(err)
	}
	got := drains()
	want := jobs.RebuildProjectionBatchArgs{ProjectionKind: "asset_sidecar", Scope: "all", SourceRevision: 1, ProjectionVersion: 1}
	if len(got) != 1 || got[0].args != want || got[0].qos != qos.Background {
		t.Fatalf("derived %+v, want one %+v at background QoS", got, want)
	}

	retryAt := time.Now().Add(20 * time.Second)
	if _, err := database.SQL.ExecContext(ctx, `UPDATE asset_sidecar_outbox SET retry_after = ? WHERE asset_id = ?`, retryAt.UnixMicro(), assetID); err != nil {
		t.Fatal(err)
	}
	if got := drains(); len(got) != 0 {
		t.Fatalf("a deferred drain derived %d deliveries before its retry", len(got))
	}
	if delay := scheduler.nextPassDelay(ctx); delay > 20*time.Second || delay < 15*time.Second {
		t.Fatalf("next pass in %s, want it timed for the retry 20s out, not the %s interval", delay, scheduler.interval)
	}
}
