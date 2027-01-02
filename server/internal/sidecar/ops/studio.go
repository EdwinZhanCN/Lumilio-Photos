package ops

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/sidecar/compose"
	"lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/storage"
)

// Source describes the original a Studio edit applies to (legacy:
// LumilioSidecarSourceDTO, filled in by the server).
type Source struct {
	OriginalFilename string
	StoragePath      string
	MimeType         string
	FileSize         int64
	Hash             string
	Width, Height    *int32
}

// Located is an active Asset the caller may use, with the Repository that keeps
// its Studio record and the description of its original.
type Located struct {
	Asset  id.ID
	Source Source
	repo   repofs.Repo
}

// Repository is the Repository that keeps the Studio record.
func (l Located) Repository() id.ID { return l.repo.ID }

// Locate is the common start of both operations, read on the request's reader (legacy: activeAsset, then
// sidecarSource; DESIGN 6.3 "Asset access on the request path"): the Asset's
// owner is read without a scope (about/not-found), asset.Authorize decides
// the caller (auth/authentication-required for nobody, auth/permission-denied
// for another user) and gives the Asset's own scope, the Asset is read with
// that scope (about/not-found), and one of its present originals must open.
// The open's handle decides the row's reachability (amendment 529): a
// Repository under maintenance or under a barrier is busy, one that is not
// active otherwise or whose tree is unreachable is a conflict the user can act
// on, anything else is an internal error; busy wins over offline.
//
// The GET's entry point takes the request's reader and the request's
// repofs.Reads, so it holds no writer and no reader of the wiring's own; the
// PUT's is LocateForWrite.
func (s *Service) Locate(r *catalog.Reader, reads Originals, dl wait.Deadline, who asset.Caller, aid id.ID) (Located, error) {
	return s.locate(r, reads, dl, who, aid)
}

// LocateForWrite is Locate for the PUT: a Write route carries no request
// reader (httpapi sets ReadScope on Read routes only), so it reads on the
// service's own reader and opens the original with the service's own reads.
func (s *Service) LocateForWrite(dl wait.Deadline, who asset.Caller, aid id.ID) (Located, error) {
	return s.locate(s.cfg.Reader, s.cfg.Reads, dl, who, aid)
}

func (s *Service) locate(r *catalog.Reader, reads Originals, dl wait.Deadline, who asset.Caller, aid id.ID) (Located, error) {
	assetOwner, err := s.cfg.Catalog.OwnerOf(r, dl, aid)
	if errors.Is(err, assetstore.ErrNotFound) {
		return Located{}, problem.Refuse(problem.AboutNotFound, err)
	}
	if err != nil {
		return Located{}, err
	}
	sc, err := asset.Authorize(assetOwner, who)
	if err != nil {
		return Located{}, err
	}
	sl, err := s.cfg.Catalog.Locate(r, s.cfg.Stamper, dl, sc, aid)
	if errors.Is(err, compose.ErrNoAsset) {
		return Located{}, problem.Refuse(problem.AboutNotFound, err)
	}
	if err != nil {
		return Located{}, err
	}
	l := sl.Value
	var unavailable []error
	for _, p := range l.Places {
		// The row's reachability is not decided here: the handle call decides
		// it after admission (repofs core.run, DESIGN 11, amendment 529), so a
		// Repository a barrier covers is busy whatever its row reads, and one
		// under maintenance is repofs.ErrBusy, one not active repofs.ErrOffline
		// (legacy: locations/resolver.go:86-102, repository_fs.go:124-185).
		media, err := repofs.ParseMedia(p.Path)
		if err != nil {
			unavailable = append(unavailable, err)
			continue
		}
		h := handle(p.Repository, sl.Cutover)
		// The legacy locator opened the original and closed it again: the
		// Repository that keeps the record is one whose file is there.
		if err := reads.WithStream(h, media, func(io.ReadSeeker, int64, int64) error { return nil }); err != nil {
			unavailable = append(unavailable, err)
			continue
		}
		return Located{Asset: aid, repo: h, Source: sourceOf(l, p)}, nil
	}
	err = errors.Join(unavailable...)
	switch {
	case err == nil:
		return Located{}, errors.New("asset is unavailable: no present original")
	case errors.Is(err, storage.ErrRepositoryBusy), errors.Is(err, repofs.ErrBusy):
		// busy wins over offline (legacy: api/httpx/problem.go:36-41)
		return Located{}, problem.Refuse(problem.RepositoryBusy, err)
	case errors.Is(err, storage.ErrRepositoryOffline), errors.Is(err, repofs.ErrOffline):
		return Located{}, problem.Refuse(problem.AboutConflict, err)
	}
	return Located{}, fmt.Errorf("asset is unavailable: %w", err)
}

func sourceOf(l compose.Located, p compose.Place) Source {
	src := Source{OriginalFilename: l.OriginalFilename, StoragePath: p.Path, MimeType: l.MimeType, FileSize: l.Size, Hash: l.Hash}
	if l.Width != nil {
		v := int32(*l.Width)
		src.Width = &v
	}
	if l.Height != nil {
		v := int32(*l.Height)
		src.Height = &v
	}
	return src
}

// ReadStudio reads the Studio record of the Asset with the request's reads;
// nil when none was written (legacy: repo_manager.go:1316-1319).
func (s *Service) ReadStudio(reads StudioReads, _ wait.Deadline, l Located) ([]byte, error) {
	p, err := repofs.StudioPath(l.Asset)
	if err != nil {
		return nil, err
	}
	data, err := reads.ReadAll(l.repo, p, studioLimit)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case errors.Is(err, repofs.ErrBusy):
		return nil, problem.Refuse(problem.RepositoryBusy, err)
	}
	return data, err
}

// studioLimit is the bound of every Studio record read (DESIGN 9.3).
const studioLimit = 8 << 20

// WriteStudio writes the Studio record under the Repository's processing
// activity (legacy: WriteRepositorySidecar): a Repository that is not active
// and idle is busy. The record is written through a temporary file and a rename,
// and then the list of edited Assets follows it.
//
// SidecarFS.WriteStudio verifies the marker before the write (amendment 472).
//
// The begin, the file write and the finish run inside the generation's
// registration of the holder, so the token is live whenever a row can carry
// it (DESIGN 6.6, amendment 445).
func (s *Service) WriteStudio(dl wait.Deadline, l Located, data []byte) error {
	holder := "sidecar-studio:" + s.cfg.IDs.New().String()
	return s.cfg.Activities.WithActivity(holder, func() error {
		if err := s.cfg.Catalog.BeginStudio(dl, l.repo.ID, holder); err != nil {
			if errors.Is(err, storage.ErrRepositoryBusy) {
				return problem.Refuse(problem.RepositoryBusy, fmt.Errorf("repository is unavailable or has active work: %w", err))
			}
			return err
		}
		defer func() {
			if ferr := s.cfg.Catalog.EndStudio(wait.Cleanup.Start(s.cfg.Clock), l.repo.ID, holder); ferr != nil {
				s.log.Warn("studio write: activity not released", "repository", l.repo.ID.String(), "err", ferr)
			}
		}()
		err := s.cfg.Sidecars.WriteStudio(l.repo, l.Asset, data)
		if errors.Is(err, repofs.ErrBusy) {
			return problem.Refuse(problem.RepositoryBusy, err)
		}
		if err != nil {
			return err
		}
		s.listStudio(dl, l, data)
		return nil
	})
}

// listStudio keeps the list of edited Assets in step with the record just
// written. The record is the truth and is on disk, so a failure is no failure of
// the save: the next complete scan lists it.
func (s *Service) listStudio(dl wait.Deadline, l Located, data []byte) {
	savedAt, edited, err := sidecar.ReadStudioEdit(data)
	if err == nil {
		err = s.cfg.Catalog.SaveStudioEdit(dl, sidecar.StudioEdit{Asset: l.Asset, Repository: l.repo.ID, EditedAt: savedAt}, edited)
	}
	if err != nil {
		s.log.Warn("studio write: the edit is not listed", "asset", l.Asset.String(), "err", err)
	}
}

// MirrorStudio reads the Studio records of a Repository and makes the list of
// edited Assets say what they do: after a complete scan, and after records were
// moved to their Assets, so the edits that came with a Repository are listed
// too. A record that cannot be read leaves its Asset as it is listed; one that is
// no Studio record is no edit.
func (s *Service) MirrorStudio(dl wait.Deadline, repository id.ID) error {
	found := store.Found{Asked: s.cfg.Clock.Now()}
	f, err := s.cfg.Catalog.Repository(s.cfg.Stamper, dl, repository)
	if err != nil {
		return fmt.Errorf("read repository %s: %w", repository, err)
	}
	if !f.Value.Found {
		return fmt.Errorf("read repository %s: %w", repository, storage.ErrRepositoryNotFound)
	}
	repo := handle(f.Value.Repo, f.Cutover)
	names, err := s.cfg.Scan.ReadDir(repo, repofs.StudioDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("list the Studio records of %s: %w", repository, err)
	}
	for _, n := range names {
		if err := dl.Err(); err != nil {
			return err
		}
		aid, ok := studioAsset(n)
		if !ok {
			continue
		}
		p, err := repofs.StudioPath(aid)
		if err != nil {
			return err
		}
		data, err := s.cfg.Records.ReadAll(repo, p, studioLimit)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue // moved or removed since the listing
		case errors.Is(err, repofs.ErrBusy), errors.Is(err, repofs.ErrOffline):
			return fmt.Errorf("read the Studio records of %s: %w", repository, err)
		case err != nil:
			s.log.Warn("studio record not read", "asset", aid.String(), "err", err)
			found.Unread = append(found.Unread, aid)
			continue
		}
		savedAt, edited, err := sidecar.ReadStudioEdit(data)
		if err != nil {
			s.log.Warn("studio record not listed", "asset", aid.String(), "err", err)
			continue
		}
		if !edited {
			continue
		}
		if savedAt.IsZero() {
			savedAt = time.Unix(0, n.MtimeNs)
		}
		found.Edits = append(found.Edits, sidecar.StudioEdit{Asset: aid, Repository: repository, EditedAt: savedAt})
	}
	return s.cfg.Catalog.MirrorStudioEdits(dl, repository, found)
}

// studioAsset is the Asset whose Studio record a directory entry is.
func studioAsset(e repofs.Entry) (id.ID, bool) {
	if e.Kind != repofs.KindFile {
		return id.ID{}, false
	}
	p, err := repofs.StudioDir().Child(e.Name)
	if err != nil {
		return id.ID{}, false
	}
	return repofs.StudioAsset(p)
}

// EditedAssets reads a page of the edited Assets the scope sees, on the
// request's reader.
func (s *Service) EditedAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.EditedQuery) (store.EditedPage, error) {
	return s.cfg.Catalog.EditedAssets(r, dl, sc, q)
}
