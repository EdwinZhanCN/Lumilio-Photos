package ops

import (
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
)

// ApplyWrite and ApplyRemoval apply one manifest operation as the writer does
// (applyManifest), so a test sees the answer of the handle each one opens: the
// write's from targetOf, the removal's from reachable (DESIGN 11, amendments
// 470, 529).
func (s *Service) ApplyWrite(session, repository string, m repofs.UploadManifest) error {
	return s.applyManifest(&ManifestOp{ID: session, Repository: repository, Kind: opWrite, Manifest: m})
}

// ApplyRemoval removes the session's manifest, or with whole its directory.
func (s *Service) ApplyRemoval(session, repository string, whole bool) error {
	kind := opRemoveManifest
	if whole {
		kind = opRemoveDir
	}
	return s.applyManifest(&ManifestOp{ID: session, Repository: repository, Kind: kind})
}

// Complete is the end of a batch for the single file filename staged in
// session sid, whose live session is snap, on the primary Repository: the
// completion of a session no request of this server can make, one restored
// from a manifest the old server wrote under "anonymous" (amendment 571).
func (s *Service) Complete(rq Request, snap Snapshot, sid id.ID, filename string) (BatchResult, error) {
	row, err := s.ResolveRepository(rq, "")
	if err != nil {
		return BatchResult{}, err
	}
	t, err := s.Open(rq, row.Value, row.Cutover, 0)
	if err != nil {
		return BatchResult{}, err
	}
	p, err := repofs.UploadFilePath(sid, stagedName(filename))
	if err != nil {
		return BatchResult{}, err
	}
	return s.complete(rq, t, filename, snap, sid, p)
}
