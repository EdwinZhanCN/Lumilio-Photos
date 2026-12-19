package ops

import (
	"encoding/json"

	"lumilio.dev/server/internal/asset/compose"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	assetsOf     = assetstore.Assets{}
	facts        = compose.Facts{}
	details      = compose.Detail{}
	tagsOf       = compose.Tags{}
	repositories = storagestore.Repositories{}
)

// NewReadCatalog is the ReadCatalog over the request's reader (DESIGN 9.3): it
// holds nothing, and each method reads on the reader it is given.
func NewReadCatalog() ReadCatalog { return liveReads{} }

type liveReads struct{}

func (liveReads) OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error) {
	return ownerOf(r, dl, aid, anyState)
}

func ownerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error) {
	if r == nil {
		return 0, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), assetsOf.OwnerOf(aid, anyState))
}

func (liveReads) Detail(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (compose.Read, error) {
	if r == nil {
		return compose.Read{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), details.Of(sc, aid))
}

func (liveReads) Exif(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (string, error) {
	if r == nil {
		return "", errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), facts.Exif(sc, aid))
}

func (liveReads) Tags(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) ([]assetstore.TagOn, error) {
	if r == nil {
		return nil, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), tagsOf.Of(sc, aid))
}

func (liveReads) Vocabulary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, query string, limit int) ([]assetstore.Tag, error) {
	if r == nil {
		return nil, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), tagsOf.Vocabulary(sc, query, limit))
}

// NewCatalog is the Catalog over the generation's catalog: reads on the
// reader, a request's write on the foreground writer (DESIGN 6.1).
func NewCatalog(foreground *catalog.Writer) Catalog { return liveCatalog{fg: foreground} }

type liveCatalog struct{ fg *catalog.Writer }

func (liveCatalog) OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error) {
	return ownerOf(r, dl, aid, anyState)
}

func (liveCatalog) Active(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (compose.Active, error) {
	if r == nil {
		return compose.Active{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), facts.Active(sc, aid))
}

func (liveCatalog) Places(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, aid id.ID) (access.Stamped[[]compose.Place], error) {
	if r == nil {
		return access.Stamped[[]compose.Place]{}, errNoReader
	}
	return access.View(st, r, dl.Within(wait.ReadSnapshot), facts.Places(sc, aid))
}

func (c liveCatalog) Rate(dl wait.Deadline, sc owner.Scope, aid id.ID, rating int64) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), facts.Rate(sc, aid, rating))
	return err
}

func (c liveCatalog) Like(dl wait.Deadline, sc owner.Scope, aid id.ID, liked bool) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), facts.Like(sc, aid, liked))
	return err
}

func (c liveCatalog) RateAndLike(dl wait.Deadline, sc owner.Scope, aid id.ID, rating int64, liked bool) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), facts.RateAndLike(sc, aid, rating, liked))
	return err
}

func (c liveCatalog) Describe(dl wait.Deadline, sc owner.Scope, aid id.ID, description string) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), facts.Describe(sc, aid, description))
	return err
}

func (c liveCatalog) SetSpecific(dl wait.Deadline, sc owner.Scope, aid id.ID, doc json.RawMessage) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), facts.SetSpecific(sc, aid, doc))
	return err
}

func (c liveCatalog) AddTag(dl wait.Deadline, sc owner.Scope, aid id.ID, name string) (assetstore.Tag, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), tagsOf.Add(sc, aid, name))
}

func (c liveCatalog) RemoveTag(dl wait.Deadline, sc owner.Scope, aid id.ID, tagID int64) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), tagsOf.Remove(sc, aid, tagID))
	return err
}

func (c liveCatalog) Reprocess(dl wait.Deadline, sc owner.Scope, aid id.ID, stages []pipeline.Stage) (compose.Reprocessed, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), compose.Reprocess(sc, aid, stages))
}

func (c liveCatalog) BeginWork(dl wait.Deadline, repository id.ID, holder string) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), repositories.BeginActivity(repository, storage.ActivityProcessing, holder))
	return err
}

func (c liveCatalog) EndWork(dl wait.Deadline, repository id.ID, holder string) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), repositories.FinishActivity(repository, storage.ActivityProcessing, holder))
	return err
}
