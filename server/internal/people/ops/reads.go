package ops

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// Reads is what the Read operations ask of the unit, on the request's own
// reader (DESIGN 9.3). It holds no writer.
type Reads struct {
	// Stamper stamps the read of a crop's Repository with the cutover a
	// handle on it carries (access.View, DESIGN 11, amendment 530).
	Stamper access.Stamper
}

var errNoReader = errors.New("people: no reader")

// List is GET /api/v1/people: a page of the scope's people.
func (Reads) List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q peoplestore.ListQuery) (peoplestore.Page, error) {
	if r == nil {
		return peoplestore.Page{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), clusters.List(sc, q))
}

// Get is GET /api/v1/people/{id}: a person with a face on an active Asset in
// the Repository, when one is named.
func (Reads) Get(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, repo id.ID) (people.Person, error) {
	if r == nil {
		return people.Person{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), clusters.Get(sc, cluster, repo))
}

// Faces is GET /api/v1/people/{id}/faces: a page of the person's faces.
func (Reads) Faces(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, repo id.ID, limit, offset int) (peoplestore.FacePage, error) {
	if r == nil {
		return peoplestore.FacePage{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), clusters.Faces(sc, cluster, repo, limit, offset))
}

// ErrNoCover is a person with no cover face (legacy: people.go:451-453,
// "person cover not found", 404).
var ErrNoCover = fmt.Errorf("%w: person cover not found", people.ErrNotFound)

// Located is a crop as a response opens it: the Repository handle, the path
// of the artifact and its file name.
type Located struct {
	Face people.FaceID
	Repo repofs.Repo
	Path repofs.Path
	Name string
}

// Cover is GET /api/v1/people/{id}/cover (legacy: people.go:430-466): the
// person, then its cover face's crop.
func (x Reads) Cover(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, repo id.ID) (Located, error) {
	p, err := x.Get(r, dl, sc, cluster, repo)
	if err != nil {
		return Located{}, err
	}
	if p.CoverFace == 0 {
		return Located{}, ErrNoCover
	}
	return x.Crop(r, dl, sc, cluster, p.CoverFace, repo)
}

// Crop is GET /api/v1/people/{id}/faces/{faceId}/crop (legacy:
// people.go:505-519): the crop of a face of the person, and the Repository
// that holds it.
func (x Reads) Crop(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, face people.FaceID, repo id.ID) (Located, error) {
	if r == nil {
		return Located{}, errNoReader
	}
	c, err := catalog.View(r, dl.Within(wait.ReadSnapshot), clusters.Crop(sc, cluster, face, repo))
	if err != nil {
		return Located{}, err
	}
	path, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: c.Crop.Fence, Stage: CropStage, PipelineVersion: c.Crop.Version, Name: c.Crop.Name})
	if err != nil {
		// legacy: a crop whose artifact path does not parse is an internal
		// error: notFoundFile (people.go:665-668, 696-701) passes the path
		// error on unchanged, since it is not fs.ErrNotExist
		// (storage/artifact/store.go:33-39, storage/layout/paths.go:41-44),
		// and httpx.answer made it a 500 (api/httpx/problem.go:117-121).
		return Located{}, fmt.Errorf("people: the crop path of face %d: %w", c.Face, err)
	}
	row, err := access.View(x.Stamper, r, dl.Within(wait.ReadSnapshot), storagestore.Repositories{}.ByID(c.Repository))
	if err != nil {
		return Located{}, err
	}
	if !row.Value.Found {
		// TODO(port): the old OpenPrivate of a Repository that is gone
		// answered its own error, which no handler mapped (people.go:669-671,
		// a 500). Unknown what it was; the plain error, a 500, is kept.
		return Located{}, fmt.Errorf("people: the Repository %s of face %d's crop is gone", c.Repository, c.Face)
	}
	return Located{Face: c.Face, Repo: handle(row.Value.Repo, row.Cutover), Path: path, Name: c.Crop.Name}, nil
}

// CropStage is the artifact stage of the face crops (pipeline/ops/enrich.go).
const CropStage = "faces"

// handle is the Repository as repofs opens it: its row, with the row's
// reachability, which repofs decides after the barrier admitted the handle
// (DESIGN 11, amendment 529), and the cutover of the access.View that read the
// row (amendment 530).
func handle(r storagestore.Repo, cutover repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path,
		Rules:        repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)},
		Cutover:      cutover,
		Reachability: string(r.Reachability)}
}
