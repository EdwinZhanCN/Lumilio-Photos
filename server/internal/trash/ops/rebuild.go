package ops

import (
	"errors"
	"fmt"
	"path"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
	uploadops "lumilio.dev/server/internal/upload/ops"
)

// sidecarLimit bounds the read of an asset sidecar of an adopted record
// (DESIGN 6.3, amendment 446).
const sidecarLimit = 1 << 20

// RebuildRepository is the trash rebuild of one Repository (trash-maintenance-pass
// pass_reconcile; legacy: trash.Service.Rebuild): it records every trashed file
// of the Repository that the catalog does not know, from the info records in
// its trash, and returns how many it adopted. It is the function the scan
// service runs at the end of a complete scan (`RegisterAdoption`, DESIGN 8.2,
// amendment 476) and the pass runs per `active` Repository.
func (s *Service) RebuildRepository(dl wait.Deadline, rid id.ID) (int, error) {
	leave, err := s.claims.Enter()
	if err != nil {
		return 0, err
	}
	defer leave()
	return s.rebuild(dl, rid)
}

// Adoption is RebuildRepository with its count discarded, the shape of
// `scanops.Service.RegisterAdoption`.
func (s *Service) Adoption(dl wait.Deadline, rid id.ID) error {
	_, err := s.RebuildRepository(dl, rid)
	return err
}

// rebuild records every trashed file of a Repository that the catalog does not
// know. Every adopted file is held: it never expires automatically until the
// user acts on it (accept retention, restore, or delete permanently, INV-30). A
// record in a format this build does not read is reported and left alone; a
// record whose file is gone is ignored. The records are read in one pass over
// the Repository; the adoption commits after it. A rebuild of the same
// Repository already running makes this one a no-op.
func (s *Service) rebuild(dl wait.Deadline, rid id.ID) (int, error) {
	release, err := s.claims.Claim(trash.RebuildKey(rid))
	if err != nil {
		return 0, nil
	}
	defer release()
	// A move a crash interrupted has a record before its catalog commit;
	// recovery owns it, so the rebuild waits until no journal is open.
	rows, err := s.cfg.Catalog.Incomplete(nil, dl)
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		if r.Kind == trash.KindTrashAssets || r.Kind == trash.KindRestoreAssets {
			return 0, nil
		}
	}
	stamped, err := s.cfg.Catalog.Repository(nil, s.cfg.Stamper, dl, rid)
	if err != nil {
		return 0, err
	}
	found := stamped.Value
	if !found.Found {
		return 0, storage.ErrRepositoryNotFound
	}
	if found.Repo.DefaultOwner == nil || *found.Repo.DefaultOwner <= 0 {
		return 0, fmt.Errorf("repository %s has no owner for trashed files", rid)
	}
	h, _, err := s.open(dl, rid)
	if err != nil {
		return 0, err
	}
	// The trash id of every record read is claimed until its adopt transaction
	// has committed (amendment 018): a Restore or purge of it answers busy and
	// expiry skips it; a record an in-flight Delete or Restore holds is that
	// action's own and is left to it.
	var held releases
	defer func() { held.release() }()
	records, err := s.readRecords(dl, h, &held)
	if err != nil {
		return 0, err
	}
	adopted := 0
	for start := 0; start < len(records); start += trash.PurgeBatch {
		if err := dl.Err(); err != nil {
			return adopted, err
		}
		batch := records[start:min(start+trash.PurgeBatch, len(records))]
		got, err := s.cfg.Catalog.Adopt(Background, dl, owner.Of(*found.Repo.DefaultOwner), store.AdoptIn{
			Repository: rid, Owner: *found.Repo.DefaultOwner, Records: batch,
		})
		adopted += got.Adopted
		if err != nil {
			return adopted, err
		}
	}
	return adopted, nil
}

// readRecords lists the trash records a Repository's info files describe
// (legacy: readSidecars), each with the asset sidecar of its original path
// proven to be of this content (legacy: scan.ReadSidecar; never fails the
// rebuild).
func (s *Service) readRecords(dl wait.Deadline, h repofs.Repo, held *releases) ([]store.AdoptRecord, error) {
	infos, unreadable, err := s.cfg.Trash.ListInfo(h)
	if err != nil {
		return nil, fmt.Errorf("list trash sidecars: %w", err)
	}
	for _, name := range unreadable {
		s.log.Warn("trash sidecar is not readable by this build; left as is", "repository_id", h.ID.String(), "path", name)
	}
	var out []store.AdoptRecord
	for _, info := range infos {
		if err := dl.Err(); err != nil {
			return nil, err
		}
		rec := info.Record
		release, err := s.claims.Claim(trash.TrashKey(rec.TrashID))
		if err != nil {
			continue
		}
		*held = append(*held, release)
		name := path.Base(rec.OriginalPath)
		if _, err := s.cfg.Trash.StatTrashed(h, rec.TrashID, name); err != nil {
			continue
		}
		original, err := repofs.ParseMedia(rec.OriginalPath)
		if err != nil {
			continue
		}
		media, verr := uploadops.ValidateFile(name)
		if verr != nil {
			// Not a supported media file: the catalog cannot hold it.
			continue
		}
		ar := store.AdoptRecord{
			TrashID: rec.TrashID, OriginalPath: rec.OriginalPath, HashAlgorithm: rec.HashAlgorithm, ContentHash: rec.ContentHash,
			Size: rec.Size, MtimeNS: rec.MtimeNs, DeletedAt: rec.DeletedAt, Type: media.Type, MimeType: media.Mime,
		}
		if k, err := h.Rules.Key(original); err == nil {
			ar.PathKey = k
		}
		if k, err := h.Rules.ParentKey(original); err == nil {
			ar.ParentKey = k
		}
		ar.Facts = s.readFacts(h, original, sidecar.Content{HashAlgorithm: rec.HashAlgorithm, ContentHash: rec.ContentHash, Size: rec.Size})
		out = append(out, ar)
	}
	return out, nil
}

// readFacts reads and proves the asset sidecar at an original path: nil when
// there is none, it cannot be read or decoded, or it is of other content.
func (s *Service) readFacts(h repofs.Repo, original repofs.Path, want sidecar.Content) *sidecar.Record {
	p, err := repofs.AssetSidecarPath(original)
	if err != nil {
		return nil
	}
	data, err := s.cfg.Reads.ReadAll(h, p, sidecarLimit)
	if err != nil {
		return nil
	}
	rec, err := sidecar.Decode(data)
	if err != nil || rec.Content != want {
		return nil
	}
	return &rec
}

// Repository kinds the pass ignores an offline Repository for.
func offline(err error) bool {
	var r *trash.Rejection
	return errors.As(err, &r) && r.Reason == trash.ReasonRepositoryOffline
}
