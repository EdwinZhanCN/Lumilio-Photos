package ops

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/scan/compose"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/storage"
	uploadops "lumilio.dev/server/internal/upload/ops"
)

// supported reports a file whose name says it is a media type the server
// indexes (legacy: IsSupportedExtension); the listing skips every other.
func supported(name string) bool {
	_, err := uploadops.ValidateFile(name)
	return err == nil
}

// HashTurn is what one bounded hash pass did (legacy: scan.HashResult).
type HashTurn struct {
	Bound    int
	Deferred int
	Errors   int
	// More is true when pending rows remain after this pass.
	More bool
}

// HashPending hashes up to limit pending_hash rows of one Repository and binds
// each to its Asset (legacy: hash.go HashTurn). Reading and hashing happen
// outside any transaction; each commit is a compare-and-swap on the row's
// revision.
func (s *Service) HashPending(dl wait.Deadline, rid id.ID, limit int) (HashTurn, error) {
	var out HashTurn
	if limit <= 0 || limit > maxBatch {
		limit = maxBatch
	}
	cat := s.cfg.Catalog
	rows, err := cat.Pending(nil, dl, rid, int64(limit))
	if err != nil || len(rows) == 0 {
		return out, err
	}
	out.More = len(rows) == limit
	stamped, err := cat.Repository(nil, s.cfg.Stamper, dl, rid)
	if err != nil {
		return out, err
	}
	found := stamped.Value
	if !found.Found {
		return out, storage.ErrRepositoryNotFound
	}
	if found.Repo.DefaultOwner == nil || *found.Repo.DefaultOwner <= 0 {
		return out, fmt.Errorf("repository %s has no owner for scanned files", rid)
	}
	repo := handle(found.Repo, stamped.Cutover)
	for _, row := range rows {
		if err := dl.Err(); err != nil {
			return out, err
		}
		p, err := repofs.ParseMedia(row.Path)
		if err != nil {
			out.Errors++
			continue
		}
		checked := s.now()
		stat := row.Stat
		stat.CheckedNS = checked.UnixNano()
		// The file is opened before its name is judged, as the old pass
		// inspected it first (legacy: hash.go:68-98): the handle's open decides
		// the row's reachability (DESIGN 11, amendment 529), so a Repository
		// that is not reachable marks nothing unsupported.
		h, err := s.cfg.Scan.Hash(repo, p)
		if err == nil {
			err = s.stable(repo, p, h)
		}
		switch {
		case err == nil:
		case isOffline(err):
			// Pending rows wait for the Repository to come back. More stays
			// len(rows) == limit, as the old page did (legacy: hash.go:71-73).
			return out, nil
		case errors.Is(err, repofs.ErrBusy):
			return out, err
		case errors.Is(err, errUnstable), errors.Is(err, fs.ErrNotExist):
			// Changed while hashing, or gone before it was hashed: the row stays
			// pending, and the next walk proves an absence.
			out.Deferred++
			continue
		case errors.Is(err, repofs.ErrEntryUnsupported):
			if err := s.markUnsupported(dl, row, stat); err != nil {
				return out, err
			}
			continue
		default:
			s.log.Warn("scan: hash a pending file", "repository", rid.String(), "path", row.Path, "error", err)
			out.Errors++
			continue
		}
		media, verr := uploadops.ValidateFile(path.Base(row.Path))
		if verr != nil {
			if err := s.markUnsupported(dl, row, stat); err != nil {
				return out, err
			}
			continue
		}
		quick, version := h.Quick, repofs.QuickFingerprintVersion
		observed := asset.Stat{
			Size: h.Size, MtimeNS: h.MtimeNs, CtimeNS: h.CtimeNs, FileID: h.FileID, CheckedNS: checked.UnixNano(),
			QuickFingerprint: &quick, QuickFingerprintVersion: &version,
		}
		content := sidecar.Content{HashAlgorithm: sidecar.HashAlgorithm, ContentHash: h.Hash, Size: h.Size}
		facts, err := s.sidecarAt(repo, p, content)
		switch {
		case isOffline(err):
			return out, nil
		case err != nil:
			return out, err
		}
		hashed, err := cat.CommitHash(dl, compose.HashCommit{
			Entry: row.ID, Revision: row.Revision, Repository: rid, Owner: *found.Repo.DefaultOwner, Path: row.Path,
			FullHash: strings.ToLower(h.Hash), Stat: observed, Type: media.Type, MimeType: media.Mime,
			Facts: facts,
		})
		switch {
		case compose.IsStale(err):
			out.Deferred++
		case err != nil:
			return out, err
		default:
			out.Bound++
			if hashed.Restore != sidecar.RestoreNone {
				s.log.Debug("scan: asset sidecar read", "path", row.Path, "asset", hashed.Asset.String(), "outcome", string(hashed.Restore))
			}
		}
	}
	return out, nil
}

// maxBatch bounds a hash pass as it bounds a walk's write batch.
const maxBatch = 256

// errUnstable is a file that changed while it was hashed (legacy:
// ErrRepositoryFileUnstable).
var errUnstable = errors.New("repository file changed during inspection")

// stable checks that the file is still the one that was hashed: the stat tuple
// taken from the descriptor before the hash is the one the path has after it.
func (s *Service) stable(handle repofs.Repo, p repofs.Path, h repofs.HashResult) error {
	e, err := s.cfg.Scan.Lstat(handle, p)
	if err != nil {
		return err
	}
	if e.Kind != repofs.KindFile || e.Size != h.Size || e.MtimeNs != h.MtimeNs || !sameInt(e.CtimeNs, h.CtimeNs) || !sameText(e.FileID, h.FileID) {
		return fmt.Errorf("%w: %s", errUnstable, p)
	}
	return nil
}

func sameInt(a, b *int64) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

func sameText(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

// markUnsupported is B2 for a row whose file is not a supported media type: the
// row keeps the tuple it had, checked now (legacy: markUnsupported). A row that
// moved on is left for the next pass.
func (s *Service) markUnsupported(dl wait.Deadline, row scan.Row, stat asset.Stat) error {
	err := s.cfg.Catalog.MarkUnsupported(dl, row.ID, row.Revision, stat)
	if compose.IsStale(err) {
		return nil
	}
	return err
}

// sidecarAt reads the sidecar of the file just hashed for the content just
// proven for it (legacy: ReadSidecar). Only a sidecar written for exactly that
// content is returned; none, one for other bytes, one this build cannot read and
// a read that fails are nil, and never fail the scan. A refusal of the read's
// handle (busy, the open's offline, or the generation's fence closed at a
// shutdown or a generation switch, which leaves ScanFS's hash open) is
// returned: the old pass read the sidecar under the handle that hashed the
// file (legacy: hash.go inspect), so its read could not be refused alone, and
// a bind without the facts the sidecar holds would lose them.
func (s *Service) sidecarAt(handle repofs.Repo, p repofs.Path, content sidecar.Content) (*sidecar.Record, error) {
	if s.cfg.Sidecars == nil {
		return nil, nil
	}
	rec, err := s.cfg.Sidecars.ReadSidecar(handle, p, repofs.SidecarContent{
		HashAlgorithm: content.HashAlgorithm, ContentHash: content.ContentHash, Size: content.Size,
	})
	switch {
	case isOffline(err) || errors.Is(err, repofs.ErrBusy) || errors.Is(err, repofs.ErrStopped):
		return nil, fmt.Errorf("read sidecar of %s: %w", p.String(), err)
	case err != nil:
		s.log.Debug("scan: sidecar not applied", "path", p.String(), "error", err)
		return nil, nil
	}
	return &sidecar.Record{
		Content:   content,
		Facts:     sidecar.Facts{Rating: rec.Rating, Liked: rec.Liked, Tags: rec.Tags},
		UpdatedAt: rec.UpdatedAt,
	}, nil
}
