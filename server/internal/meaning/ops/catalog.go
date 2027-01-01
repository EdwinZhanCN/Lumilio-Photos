// Package ops is the operations of the meaning unit: the loop that keeps each
// owner's map of meaning, the reads of a map and the person's corrections of its
// regions. What a map looks like is decided by internal/meaning; this package
// decides when a map is computed and when a picture only joins it.
package ops

import (
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/meaning"
	"lumilio.dev/server/internal/meaning/store"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
)

// Catalog is what the service asks of the catalog, one transaction to a method.
// NewCatalog puts each on its lane and under its budget.
type Catalog interface {
	Due(dl wait.Deadline) ([]store.Due, error)
	// Space is the vector space searched today, nil while nothing was read.
	Space(dl wait.Deadline) (*search.Space, error)
	Head(dl wait.Deadline, user owner.UserID) (*meaning.Head, error)
	Assets(dl wait.Deadline, user owner.UserID, space int64) ([]id.ID, error)
	Arrived(dl wait.Deadline, user owner.UserID, limit int) ([]id.ID, error)
	Vectors(dl wait.Deadline, space int64, assets []id.ID) ([]store.Vector, error)
	Points(dl wait.Deadline, user owner.UserID) ([]meaning.Placed, error)
	// Reread is the share of the map's pictures with a vector in the space.
	Reread(dl wait.Deadline, user owner.UserID, space int64) (float64, error)
	Regions(dl wait.Deadline, user owner.UserID) ([]meaning.Area, error)
	// Nearest reads the vectors of the owner nearest a vector.
	Nearest(dl wait.Deadline, user owner.UserID, nq searchstore.NearestQuery) ([]search.Hit, error)
	Publish(dl wait.Deadline, user owner.UserID, c store.Computed) error
	Join(dl wait.Deadline, user owner.UserID, on meaning.Head, points []meaning.Placed, seen []id.ID) error
	Divided(dl wait.Deadline, space int64) ([]store.Divided, error)
	Subjects(dl wait.Deadline, user owner.UserID) (store.Subjects, error)
	Counted(dl wait.Deadline, user owner.UserID, kind meaning.Kind) ([]meaning.Counted, error)
	SaveNames(dl wait.Deadline, user owner.UserID, n store.Naming) error
	Words(dl wait.Deadline, space int64) ([]store.Word, error)
	SaveWords(dl wait.Deadline, space int64, learned []store.Word) error
	Correct(dl wait.Deadline, user owner.UserID, region id.ID, c store.Correction) (meaning.Area, error)
}

// NewCatalog is the Catalog over the generation's catalog: reads on the reader,
// the loop's writes on the background writer and a correction on the foreground
// one.
func NewCatalog(reader *catalog.Reader, foreground, background *catalog.Writer) Catalog {
	return liveCatalog{r: reader, fg: foreground, bg: background}
}

type liveCatalog struct {
	r      *catalog.Reader
	fg, bg *catalog.Writer
}

var (
	maps       = store.Maps{}
	embeddings = searchstore.Embeddings{}
)

func read[T any](c liveCatalog, dl wait.Deadline, x db.Read[T]) (T, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), x)
}

func (c liveCatalog) Due(dl wait.Deadline) ([]store.Due, error) { return read(c, dl, maps.Due()) }

func (c liveCatalog) Space(dl wait.Deadline) (*search.Space, error) {
	return read(c, dl, embeddings.Default(search.EmbeddingSemantic))
}

func (c liveCatalog) Head(dl wait.Deadline, user owner.UserID) (*meaning.Head, error) {
	return read(c, dl, maps.Head(user))
}

func (c liveCatalog) Assets(dl wait.Deadline, user owner.UserID, space int64) ([]id.ID, error) {
	return read(c, dl, maps.Assets(user, space))
}

func (c liveCatalog) Arrived(dl wait.Deadline, user owner.UserID, limit int) ([]id.ID, error) {
	return read(c, dl, maps.Arrived(user, limit))
}

func (c liveCatalog) Vectors(dl wait.Deadline, space int64, assets []id.ID) ([]store.Vector, error) {
	return read(c, dl, maps.Vectors(space, assets))
}

func (c liveCatalog) Points(dl wait.Deadline, user owner.UserID) ([]meaning.Placed, error) {
	return read(c, dl, maps.Points(user))
}

func (c liveCatalog) Reread(dl wait.Deadline, user owner.UserID, space int64) (float64, error) {
	return read(c, dl, maps.Reread(user, space))
}

func (c liveCatalog) Regions(dl wait.Deadline, user owner.UserID) ([]meaning.Area, error) {
	return read(c, dl, maps.Regions(user))
}

func (c liveCatalog) Nearest(dl wait.Deadline, user owner.UserID, nq searchstore.NearestQuery) ([]search.Hit, error) {
	return read(c, dl, embeddings.Nearest(owner.Of(user), nq))
}

func (c liveCatalog) Publish(dl wait.Deadline, user owner.UserID, m store.Computed) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), maps.Publish(user, m))
	return err
}

func (c liveCatalog) Join(dl wait.Deadline, user owner.UserID, on meaning.Head, points []meaning.Placed, seen []id.ID) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), maps.Join(user, on, points, seen))
	return err
}

func (c liveCatalog) Correct(dl wait.Deadline, user owner.UserID, region id.ID, m store.Correction) (meaning.Area, error) {
	return catalog.Transact(c.fg, dl, maps.Correct(user, region, m))
}

func (c liveCatalog) Divided(dl wait.Deadline, space int64) ([]store.Divided, error) {
	return read(c, dl, maps.Divided(space))
}

func (c liveCatalog) Subjects(dl wait.Deadline, user owner.UserID) (store.Subjects, error) {
	return read(c, dl, maps.Subjects(user))
}

func (c liveCatalog) Counted(dl wait.Deadline, user owner.UserID, kind meaning.Kind) ([]meaning.Counted, error) {
	return read(c, dl, maps.Counted(user, kind))
}

func (c liveCatalog) SaveNames(dl wait.Deadline, user owner.UserID, n store.Naming) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), maps.SaveNames(user, n))
	return err
}

func (c liveCatalog) Words(dl wait.Deadline, space int64) ([]store.Word, error) {
	return read(c, dl, maps.Words(space))
}

func (c liveCatalog) SaveWords(dl wait.Deadline, space int64, learned []store.Word) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), maps.SaveWords(space, learned))
	return err
}
