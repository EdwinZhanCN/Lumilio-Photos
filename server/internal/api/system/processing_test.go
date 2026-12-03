package system

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"server/config"
	"server/internal/api/httpx"
	"server/internal/catalog"
	"server/internal/work/processing"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"
)

// The Processing operations run against a migrated SQLite: stage cards and
// delivery diagnostics are separate contracts, an unknown stage is 404, and
// retry needs its writer binding.
func TestProcessingOperationsRunAgainstMigratedSQLiteSchema(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	directory := t.TempDir()
	require.NoError(t, os.Chmod(directory, 0o700))
	database, err := catalog.Open(ctx, config.DatabaseConfig{
		Path: filepath.Join(directory, "processing.sqlite3"),
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, database.Close(context.Background()))
	})
	require.NoError(t, database.Migrate(ctx))

	deliveries, err := processing.NewReader(database.Reader, database.Reader).Deliveries(ctx, processing.DefaultErrorSamples)
	require.NoError(t, err)
	require.Empty(t, deliveries.Queues)

	serve := func(retry *processing.Retrier) humatest.TestAPI {
		_, api := humatest.New(t, httpx.Config())
		registerProcessing(api, Deps{
			Processing:      processing.NewReader(database.Reader, database.Reader),
			ProcessingRetry: retry,
		})
		return api
	}
	api := serve(nil)

	recorder := api.Get("/api/v1/admin/processing")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var shape map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &shape))
	require.Contains(t, shape, "stages")
	require.Contains(t, shape, "overview")
	require.NotContains(t, shape, "deliveries")

	recorder = api.Get("/api/v1/admin/processing/diagnostics?error_limit=0")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var stats DeliveryStatsDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &stats))
	require.NotNil(t, stats.Queues)

	recorder = api.Get("/api/v1/admin/processing/stages/reindex/items?state=failed")
	require.Equal(t, http.StatusNotFound, recorder.Code, "reindex is a source, not a stage")
	recorder = api.Get("/api/v1/admin/processing/stages/metadata/items?state=done")
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	recorder = api.Get("/api/v1/admin/processing/stages/metadata/items?state=failed")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	recorder = api.Post("/api/v1/admin/processing/stages/metadata/retry")
	require.Equal(t, http.StatusServiceUnavailable, recorder.Code, "retry requires an explicit writer binding")
	api = serve(processing.NewRetrier(database.Writer))
	recorder = api.Post("/api/v1/admin/processing/stages/backup/retry")
	require.Equal(t, http.StatusConflict, recorder.Code)
	recorder = api.Post("/api/v1/admin/processing/stages/reindex/retry")
	require.Equal(t, http.StatusNotFound, recorder.Code)
	recorder = api.Post("/api/v1/admin/processing/stages/metadata/retry")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
}

func TestClampErrorSamples(t *testing.T) {
	for requested, want := range map[int]int{-1: 5, 0: 0, 7: 7, 21: 20} {
		require.Equal(t, want, processing.ClampErrorSamples(requested), requested)
	}
}
