package assetsidecar

import (
	"context"
	"testing"

	"server/internal/catalog/repo"
	"server/internal/storage"
)

// Passes never overlap: a pass that starts while another runs returns an
// empty Batch at once, before it reads the catalog or opens a handle. That
// is what keeps Delete's pruning of an emptied mirror directory from racing
// another pass's Write into it.
func TestPublishBacksOffWhileAnotherPassRuns(t *testing.T) {
	d := NewDrainer(&repo.Queries{}, &storage.RepositoryFSFactory{}, nil)
	d.running.Lock()
	defer d.running.Unlock()
	batch, err := d.Publish(context.Background(), DefaultBatchSize)
	if err != nil || len(batch.Assets) != 0 || batch.More {
		t.Fatalf("overlapping Publish = %+v, %v; want an empty Batch", batch, err)
	}
}
