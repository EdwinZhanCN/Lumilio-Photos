package trash

import (
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"

	"server/internal/storage"
)

// claims is the Trash's in-process exclusion. A Delete, Restore, purge,
// recovery, or rebuild claims what it touches (catalog entries, trash
// records, restore targets, its journal) for its whole run, and releases
// them when it returns. A second action that needs a key already claimed is
// refused at once with [storage.ErrRepositoryBusy]; nothing ever waits for a
// claim. So an action may hold its claims while it waits for the commit
// coordinator without making any other action wait behind it.
type claims struct {
	mu   sync.Mutex
	held map[string]struct{}
}

// errClaimed wraps a refusal so the request answers as busy and retries.
func errClaimed(key string) error {
	return fmt.Errorf("%w: another Trash action holds %s", storage.ErrRepositoryBusy, key)
}

// claim takes every key or none. The release is idempotent.
func (c *claims) claim(keys ...string) (func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, key := range keys {
		if _, taken := c.held[key]; taken {
			return func() {}, errClaimed(key)
		}
	}
	if c.held == nil {
		c.held = map[string]struct{}{}
	}
	taken := make([]string, 0, len(keys))
	for _, key := range keys {
		if _, duplicate := c.held[key]; !duplicate {
			c.held[key] = struct{}{}
			taken = append(taken, key)
		}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			for _, key := range taken {
				delete(c.held, key)
			}
		})
	}, nil
}

// holds reports whether key is claimed right now.
func (c *claims) holds(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, taken := c.held[key]
	return taken
}

// releases collects the releases of claims taken one at a time.
type releases []func()

func (r releases) release() {
	for _, release := range r {
		release()
	}
}

func entryKey(id uuid.UUID) string   { return "entry:" + id.String() }
func trashKey(id uuid.UUID) string   { return "trash:" + id.String() }
func rebuildKey(id uuid.UUID) string { return "rebuild:" + id.String() }
func targetKey(repositoryID uuid.UUID, path string) string {
	return "target:" + repositoryID.String() + ":" + strings.ToLower(path)
}
