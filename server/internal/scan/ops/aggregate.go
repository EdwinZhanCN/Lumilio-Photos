package ops

import (
	"path/filepath"
	"strings"

	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/scan"
)

// The watcher's numbers (legacy: scan/watcher.go).
const (
	// WatchFullScanEvents is the number of events after which a batch is a
	// full scan.
	WatchFullScanEvents = 512
)

// Batch aggregates the filesystem events of one Repository the way Syncthing's
// watch aggregator does: the directories the events touched, or, once the
// count passes the limit, the whole Repository. A batch opens with its first
// event; the caller closes it a delay later (legacy: watcher.go aggregate).
type Batch struct {
	directories map[string]struct{}
	count       int
	full        bool
}

// Add records one event at a Repository-relative path.
func (b *Batch) Add(relative string) {
	b.count++
	if b.count > WatchFullScanEvents {
		b.full = true
		b.directories = nil
		return
	}
	if b.directories == nil {
		b.directories = map[string]struct{}{}
	}
	b.directories[scan.ParentOf(relative)] = struct{}{}
}

// Overflow records that events were dropped: the batch is a full scan.
func (b *Batch) Overflow() { b.full, b.directories = true, nil }

// Scope is the smallest directory that covers every directory of the batch,
// "" (the whole Repository) when the batch grew past the limit.
func (b *Batch) Scope() string {
	if b.full {
		return ""
	}
	scope, first := "", true
	for directory := range b.directories {
		if first {
			scope, first = directory, false
			continue
		}
		scope = scan.CommonAncestor(scope, directory)
	}
	return scope
}

// Empty reports a batch that holds no event.
func (b *Batch) Empty() bool { return b.count == 0 && !b.full }

// WatchedRelative maps an event path to a Repository-relative path, dropping
// the names the layout reserves (the private tree, markers, locks,
// temporaries), so Lumilio's own writes cannot feed back, and everything that
// is not below the root.
func WatchedRelative(root, eventPath string) (string, bool) {
	relative, err := filepath.Rel(root, eventPath)
	if err != nil || relative == "." || strings.HasPrefix(relative, "..") {
		return "", false
	}
	relative = filepath.ToSlash(relative)
	if repofs.IsReserved(relative) {
		return "", false
	}
	return relative, true
}
