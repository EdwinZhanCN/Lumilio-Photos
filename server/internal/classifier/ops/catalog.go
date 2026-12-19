package ops

import (
	"errors"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/classifier"
	classifierstore "lumilio.dev/server/internal/classifier/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
)

// Catalog is what the service asks of the catalog: one method for each read
// and the one write it makes. Its production form (NewCatalog) runs a read on
// the generation's reader within ReadSnapshot of the caller's deadline and
// the write on the background writer within WriteBackground of it (DESIGN
// 6.1, 6.5, amendment 565). A test gives the service a catalog of its own; the
// statements are tested in classifier/store.
type Catalog interface {
	// Enabled is the enabled definitions, built or not, in id order.
	Enabled(dl wait.Deadline) ([]classifier.Definition, error)
	// Scored is the enabled definitions with a positive prototype, in id order.
	Scored(dl wait.Deadline) ([]classifier.Definition, error)
	// SavePrototypes replaces one definition's prototype columns.
	SavePrototypes(dl wait.Deadline, def int64, positive, negative []float32, model string) error
	// DefaultSpace is the semantic default search space, nil when there is
	// none: the read search-svc uses, never a write of embedding_spaces.
	DefaultSpace(dl wait.Deadline) (*search.Space, error)
	// Frames is every search vector of an active Asset in space that sc
	// sees (INV-07).
	Frames(dl wait.Deadline, sc owner.Scope, space int64) ([]classifier.Frame, error)
}

// NewCatalog is the Catalog over the generation's reader and background
// writer.
func NewCatalog(r *catalog.Reader, background *catalog.Writer) Catalog {
	return liveCatalog{r: r, bg: background}
}

var errNoCatalog = errors.New("classifier: the catalog is not wired")

var definitions = classifierstore.Definitions{}

type liveCatalog struct {
	r  *catalog.Reader
	bg *catalog.Writer
}

func read[T any](c liveCatalog, dl wait.Deadline, x db.Read[T]) (T, error) {
	if c.r == nil {
		var zero T
		return zero, errNoCatalog
	}
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), x)
}

func (c liveCatalog) Enabled(dl wait.Deadline) ([]classifier.Definition, error) {
	return read(c, dl, definitions.Enabled())
}

func (c liveCatalog) Scored(dl wait.Deadline) ([]classifier.Definition, error) {
	return read(c, dl, definitions.Scored())
}

func (c liveCatalog) SavePrototypes(dl wait.Deadline, def int64, positive, negative []float32, model string) error {
	if c.bg == nil {
		return errNoCatalog
	}
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), definitions.SavePrototypes(def, positive, negative, model))
	return err
}

func (c liveCatalog) DefaultSpace(dl wait.Deadline) (*search.Space, error) {
	return read(c, dl, searchstore.Embeddings{}.Default(search.EmbeddingSemantic))
}

func (c liveCatalog) Frames(dl wait.Deadline, sc owner.Scope, space int64) ([]classifier.Frame, error) {
	return read(c, dl, classifierstore.Frames{}.Active(sc, space))
}
