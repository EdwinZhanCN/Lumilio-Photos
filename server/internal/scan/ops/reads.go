package ops

import (
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/scan"
)

// ReadCatalog is what the read operations ask of the catalog: each method takes
// the request's reader first (DESIGN 9.3, amendment 468).
type ReadCatalog interface {
	Get(r *catalog.Reader, dl wait.Deadline, rid, sid id.ID) (scan.Scan, error)
	Latest(r *catalog.Reader, dl wait.Deadline, rid id.ID) (scan.Scan, error)
	List(r *catalog.Reader, dl wait.Deadline, rid id.ID, limit, offset int64) ([]scan.Scan, error)
}

// ReadsConfig is what NewReads needs: the read seam and nothing else.
type ReadsConfig struct {
	Catalog ReadCatalog
}

// Reads is the scan unit's read operations; it holds no writer.
type Reads struct{ catalog ReadCatalog }

// NewReads returns the read operations.
func NewReads(cfg ReadsConfig) *Reads { return &Reads{catalog: cfg.Catalog} }

// Get is one scan of a Repository (legacy: GetScan): a scan of another
// Repository is not found.
func (s *Reads) Get(r *catalog.Reader, dl wait.Deadline, repository, operation string) (scan.Scan, error) {
	rid, sid, err := parseIDs(repository, operation)
	if err != nil {
		return scan.Scan{}, err
	}
	return s.catalog.Get(r, dl, rid, sid)
}

// Latest is the newest scan of a Repository; ErrScanNotFound when it has none
// (an unknown Repository has none).
func (s *Reads) Latest(r *catalog.Reader, dl wait.Deadline, repository string) (scan.Scan, error) {
	rid, err := parseID(repository)
	if err != nil {
		return scan.Scan{}, err
	}
	return s.catalog.Latest(r, dl, rid)
}

// List is a Repository's scans, newest first. A limit outside 1 to 100 is 20, a
// negative offset 0; an unknown Repository has none.
func (s *Reads) List(r *catalog.Reader, dl wait.Deadline, repository string, limit, offset int64) ([]scan.Scan, error) {
	rid, err := parseID(repository)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > ListLimit {
		limit = DefaultList
	}
	return s.catalog.List(r, dl, rid, limit, max(offset, 0))
}
