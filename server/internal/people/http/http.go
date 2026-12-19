// Package http is the HTTP edge of the people unit: the people, one person and
// its corrections, its faces and their crops, its Assets, and the rebuild,
// registered through huma as the old server registered them (DESIGN 9.1,
// amendment 483; legacy: server/internal/api/people). huma has already checked
// the gates of gates.tsv and the parameters and JSON bodies against the
// contract; a handler maps what it is given to internal/people/ops and the
// answers to the contract's DTOs.
package http

import (
	"errors"
	nethttp "net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	authops "lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/browse"
	browseops "lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/ops"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/repofs"
)

// Reads is what the Read operations ask of the unit, on the request's own
// reader (DESIGN 9.3).
type Reads interface {
	List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q peoplestore.ListQuery) (peoplestore.Page, error)
	Get(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, repo id.ID) (people.Person, error)
	Faces(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, repo id.ID, limit, offset int) (peoplestore.FacePage, error)
	Cover(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, repo id.ID) (ops.Located, error)
	Crop(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, face people.FaceID, repo id.ID) (ops.Located, error)
}

// Writes is what the Write operations ask of the unit.
type Writes interface {
	Rebuild(req ops.Request, sc owner.Scope, repo id.ID) (ops.Result, error)
	Rename(req ops.Request, sc owner.Scope, cluster people.ClusterID, name string) (people.Person, error)
	SetHidden(req ops.Request, sc owner.Scope, cluster people.ClusterID, hidden bool) (people.Person, error)
	SetCover(req ops.Request, sc owner.Scope, cluster people.ClusterID, face people.FaceID) (*people.Person, error)
	Merge(req ops.Request, sc owner.Scope, target people.ClusterID, sources []people.ClusterID) (*people.Person, error)
	Move(req ops.Request, sc owner.Scope, path people.ClusterID, face people.FaceID, target people.ClusterID) (*people.Person, error)
	Remove(req ops.Request, sc owner.Scope, cluster people.ClusterID, face people.FaceID) (*people.Person, error)
}

// Browse is the gallery's list, which a person's Assets reuse (legacy:
// QueryBrowseItems with the person filter).
type Browse interface {
	List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, req browse.Request) (browseops.ListResult, error)
}

// MediaTokenCheck checks the media token of an image request without a
// session on the request's reader (DESIGN 9.5); nil refuses every token.
type MediaTokenCheck func(r *catalog.Reader, dl wait.Deadline, token string) (authops.MediaClaims, error)

// Deps are what the operations call.
type Deps struct {
	Reads      Reads
	Writes     Writes
	Browse     Browse
	MediaToken MediaTokenCheck
	// Streams opens a crop; nil is the request's own repofs.Reads.
	Streams Streams
}

var (
	_ Reads  = ops.Reads{}
	_ Writes = (*ops.Service)(nil)
	_ Browse = (*browseops.Service)(nil)
)

var peopleTags = []string{"people"}

// The documented error responses of the people group (legacy: people.go:197-201).
var (
	badRequest   = httpapi.Problem{Status: nethttp.StatusBadRequest, Description: "Invalid request parameters"}
	unauthorized = httpapi.Problem{Status: nethttp.StatusUnauthorized, Description: "Unauthorized"}
	internal     = httpapi.Problem{Status: nethttp.StatusInternalServerError, Description: "Internal server error"}
)

func notFoundProblem(description string) httpapi.Problem {
	return httpapi.Problem{Status: nethttp.StatusNotFound, Description: description}
}

// faceCropMediaType is the media type of every face crop.
const faceCropMediaType = "image/webp"

// Register adds the people operations to api, in the old registration order
// (legacy: people.go:186-561). The GETs are Read operations; the POST of a
// person's Assets is a read of the gallery and is one too.
func Register(api *httpapi.API, d Deps) {
	h := handlers{d}
	httpapi.Register[ListPeopleInput, ListPeopleOutput](api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/people", Summary: "List people",
		Description: "List recognized people for the current repository scope.",
		Tags:        peopleTags, Access: httpapi.Read, Success: "People listed successfully",
		Problems: []httpapi.Problem{badRequest, internal},
	}, h.list)
	httpapi.Register[RebuildPeopleInput, RebuildPeopleOutput](api, httpapi.Operation{
		Method: nethttp.MethodPost, Path: "/api/v1/people/rebuild", Summary: "Rebuild people clusters",
		Description: "Rebuild recognized people for the selected repository scope using HDBSCAN over face embeddings.",
		Tags:        peopleTags, Access: httpapi.Write, Success: "People clusters rebuilt successfully",
		Problems: []httpapi.Problem{badRequest, unauthorized, internal},
	}, h.rebuild)
	httpapi.Register[PersonInput, PersonOutput](api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/people/{id}", Summary: "Get person",
		Description: "Get a single recognized person by cluster ID.",
		Tags:        peopleTags, Access: httpapi.Read, Success: "Person fetched successfully",
		Problems: []httpapi.Problem{badRequest, notFoundProblem("Person not found"), internal},
	}, h.get)
	httpapi.Register[UpdatePersonInput, PersonOutput](api, httpapi.Operation{
		Method: nethttp.MethodPatch, Path: "/api/v1/people/{id}", Summary: "Update person",
		Description: "Rename a recognized person. Successful updates mark the person as confirmed.",
		Tags:        peopleTags, Access: httpapi.Write, Success: "Person updated successfully",
		Problems: []httpapi.Problem{badRequest, notFoundProblem("Person not found"), internal},
	}, h.rename)
	httpapi.Register[ListPersonAssetsInput, ListPersonAssetsOutput](api, httpapi.Operation{
		Method: nethttp.MethodPost, Path: "/api/v1/people/{id}/assets/list", Summary: "List person assets",
		Description: "List assets scoped to a specific person while reusing the unified asset query filters.",
		Tags:        peopleTags, Access: httpapi.Read, Success: "Assets listed successfully",
		Problems: []httpapi.Problem{
			badRequest, notFoundProblem("Person not found"),
			{Status: nethttp.StatusServiceUnavailable, Description: "Image Semantic Analysis unavailable"}, internal,
		},
	}, h.assets)
	httpapi.Register[MergePeopleInput, CorrectionOutput](api, httpapi.Operation{
		Method: nethttp.MethodPost, Path: "/api/v1/people/{id}/merge", Summary: "Merge people",
		Description: "Merge one or more source people into the target person. Assets remain in the Lumilio catalog and corrections become manual.",
		Tags:        peopleTags, Access: httpapi.Write, Success: "People merged successfully",
		Problems: []httpapi.Problem{badRequest, notFoundProblem("Person not found"), internal},
	}, h.merge)
	httpapi.Register[SetPersonCoverInput, CorrectionOutput](api, httpapi.Operation{
		Method: nethttp.MethodPut, Path: "/api/v1/people/{id}/cover", Summary: "Set person cover",
		Description: "Set the representative cover face for a person. The face must belong to the person.",
		Tags:        peopleTags, Access: httpapi.Write, Success: "Cover updated successfully",
		Problems: []httpapi.Problem{badRequest, notFoundProblem("Person or face not found"), internal},
	}, h.setCover)
	httpapi.Register[SetPersonHiddenInput, CorrectionOutput](api, httpapi.Operation{
		Method: nethttp.MethodPut, Path: "/api/v1/people/{id}/hidden", Summary: "Set person hidden",
		Description: "Hide or unhide a person from the default people grid. Faces, assets and names are preserved.",
		Tags:        peopleTags, Access: httpapi.Write, Success: "Hidden state updated successfully",
		Problems: []httpapi.Problem{badRequest, notFoundProblem("Person not found"), internal},
	}, h.setHidden)

	cropProblems := func(notFound string) []httpapi.Problem {
		return []httpapi.Problem{badRequest, unauthorized, notFoundProblem(notFound), internal}
	}
	notModified := []httpapi.Response{{Status: nethttp.StatusNotModified, Description: "The crop matches If-None-Match"}}
	httpapi.Register[PersonCoverInput, huma.StreamResponse](api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/people/{id}/cover", Summary: "Get person cover",
		Description: "Serve the representative face crop image for a recognized person.",
		Tags:        peopleTags, Access: httpapi.Read, Success: "Face crop",
		Stream: []string{faceCropMediaType}, Responses: notModified, Problems: cropProblems("Person cover not found"),
	}, h.cover)
	httpapi.Register[ListPersonFacesInput, ListPersonFacesOutput](api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/people/{id}/faces", Summary: "List person faces",
		Description: "List the individual face crops assigned to a person for correction workflows.",
		Tags:        peopleTags, Access: httpapi.Read, Success: "Faces listed successfully",
		Problems: []httpapi.Problem{badRequest, notFoundProblem("Person not found"), internal},
	}, h.faces)
	httpapi.Register[FaceCropInput, huma.StreamResponse](api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/people/{id}/faces/{faceId}/crop", Summary: "Get person face crop",
		Description: "Serve the face crop image for a single face belonging to a person.",
		Tags:        peopleTags, Access: httpapi.Read, Success: "Face crop",
		Stream: []string{faceCropMediaType}, Responses: notModified, Problems: cropProblems("Face crop not found"),
	}, h.crop)
	httpapi.Register[MoveFaceInput, CorrectionOutput](api, httpapi.Operation{
		Method: nethttp.MethodPost, Path: "/api/v1/people/{id}/faces/{faceId}/move", Summary: "Move face to another person",
		Description: "Reassign a single face from this person to another person as a manual correction.",
		Tags:        peopleTags, Access: httpapi.Write, Success: "Face moved successfully",
		Problems: []httpapi.Problem{badRequest, notFoundProblem("Person or face not found"), internal},
	}, h.move)
	httpapi.Register[FaceInput, CorrectionOutput](api, httpapi.Operation{
		Method: nethttp.MethodPost, Path: "/api/v1/people/{id}/faces/{faceId}/remove", Summary: "Remove face from person",
		Description: "Detach a face from this person, leaving the original asset unchanged.",
		Tags:        peopleTags, Access: httpapi.Write, Success: "Face removed successfully",
		Problems: []httpapi.Problem{badRequest, notFoundProblem("Person or face not found"), internal},
	}, h.remove)
}

type handlers struct{ d Deps }

// ---- inputs and outputs (legacy: people.go:55-178) ----

// RepositoryScope optionally scopes a read to one repository.
type RepositoryScope struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
}

// repository is the optional repository filter, trimmed; one that is not a
// UUID is a 400 (legacy: people.go:565-575).
func (s RepositoryScope) repository() (id.ID, error) {
	raw := strings.TrimSpace(s.RepositoryID)
	if raw == "" {
		return id.ID{}, nil
	}
	v, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, problem.Refuse(problem.AboutBadRequest, err)
	}
	return v, nil
}

// ListPeopleInput filters and pages the people. A limit outside 1–100 is
// the default 24 or the maximum 100, and a negative offset 0.
type ListPeopleInput struct {
	RepositoryScope
	IncludeHidden bool `query:"include_hidden" default:"false" doc:"Include people hidden from the default grid"`
	Limit         int  `query:"limit" default:"24" doc:"Maximum number of results (max 100)"`
	Offset        int  `query:"offset" default:"0" doc:"Number of results to skip"`
}

// ListPeopleOutput is one page of people.
type ListPeopleOutput struct {
	Body ListPeopleResponseDTO
}

// RebuildPeopleInput scopes the rebuild.
type RebuildPeopleInput struct {
	RepositoryScope
}

// RebuildPeopleOutput summarizes the rebuild.
type RebuildPeopleOutput struct {
	Body FaceClusterRebuildResponseDTO
}

// PersonInput names a person.
type PersonInput struct {
	ID int32 `path:"id" doc:"Person ID"`
	RepositoryScope
}

// PersonOutput is one person.
type PersonOutput struct {
	Body PersonDetailDTO
}

// UpdatePersonInput renames a person.
type UpdatePersonInput struct {
	ID   int32 `path:"id" doc:"Person ID"`
	Body UpdatePersonRequestDTO
}

// ListPersonAssetsInput is an asset-wall query scoped to a person.
type ListPersonAssetsInput struct {
	ID   int32 `path:"id" doc:"Person ID"`
	Body dto.AssetQueryRequestDTO
}

// ListPersonAssetsOutput is one page of a person's Assets.
type ListPersonAssetsOutput struct {
	Body dto.QueryAssetsResponseDTO
}

// MediaToken admits an image request without a session, such as an <img>
// that cannot send the Authorization header.
type MediaToken struct {
	MediaToken string `query:"mt" doc:"Media token, for a request without a session"`
}

// PersonCoverInput names a person's cover.
type PersonCoverInput struct {
	ID int32 `path:"id" doc:"Person ID"`
	RepositoryScope
	MediaToken
}

// ListPersonFacesInput pages a person's faces. A limit outside 1–200 is the
// default 60 or the maximum 200, and a negative offset 0.
type ListPersonFacesInput struct {
	ID int32 `path:"id" doc:"Person ID"`
	RepositoryScope
	Limit  int `query:"limit" default:"60" doc:"Maximum number of results (max 200)"`
	Offset int `query:"offset" default:"0" doc:"Number of results to skip"`
}

// ListPersonFacesOutput is one page of a person's faces.
type ListPersonFacesOutput struct {
	Body ListPersonFacesResponseDTO
}

// FaceCropInput names one face of a person.
type FaceCropInput struct {
	ID     int32 `path:"id" doc:"Person ID"`
	FaceID int32 `path:"faceId" doc:"Face ID"`
	RepositoryScope
	MediaToken
}

// MergePeopleInput names the people to merge into the target.
type MergePeopleInput struct {
	ID   int32 `path:"id" doc:"Target person ID"`
	Body MergePeopleRequestDTO
}

// MoveFaceInput moves a face to another person.
type MoveFaceInput struct {
	ID     int32 `path:"id" doc:"Source person ID"`
	FaceID int32 `path:"faceId" doc:"Face ID"`
	Body   MoveFaceRequestDTO
}

// FaceInput names one face of a person.
type FaceInput struct {
	ID     int32 `path:"id" doc:"Person ID"`
	FaceID int32 `path:"faceId" doc:"Face ID"`
}

// SetPersonCoverInput chooses a person's cover face.
type SetPersonCoverInput struct {
	ID   int32 `path:"id" doc:"Person ID"`
	Body SetPersonCoverRequestDTO
}

// SetPersonHiddenInput hides or shows a person.
type SetPersonHiddenInput struct {
	ID   int32 `path:"id" doc:"Person ID"`
	Body SetPersonHiddenRequestDTO
}

// CorrectionOutput is the person after a correction.
type CorrectionOutput struct {
	Body PersonCorrectionResponseDTO
}

// ---- the DTOs, field for field and tag for tag the old server's (legacy:
// api/people/types.go) ----

// PersonSummaryDTO is one person of a list.
type PersonSummaryDTO struct {
	PersonID    int32      `json:"person_id"`
	Name        *string    `json:"name,omitempty"`
	IsConfirmed bool       `json:"is_confirmed"`
	IsHidden    bool       `json:"is_hidden"`
	HiddenAt    *time.Time `json:"hidden_at,omitempty"`
	MemberCount int64      `json:"member_count"`
	AssetCount  int64      `json:"asset_count"`
	// HasCover reports whether GET /people/{id}/cover serves a face crop.
	HasCover              bool      `json:"has_cover"`
	RepresentativeAssetID *string   `json:"representative_asset_id,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// PersonDetailDTO is one person.
type PersonDetailDTO struct {
	PersonSummaryDTO
}

// ListPeopleResponseDTO is one page of people.
type ListPeopleResponseDTO struct {
	People httpapi.List[PersonSummaryDTO] `json:"people"`
	Total  int                            `json:"total"`
	Limit  int                            `json:"limit"`
	Offset int                            `json:"offset"`
}

// FaceClusterRebuildResponseDTO summarizes a rebuild.
type FaceClusterRebuildResponseDTO struct {
	Algorithm       string  `json:"algorithm"`
	RepositoryID    *string `json:"repository_id,omitempty"`
	CandidateFaces  int     `json:"candidate_faces"`
	ClusteredFaces  int     `json:"clustered_faces"`
	NoiseFaces      int     `json:"noise_faces"`
	ClustersCreated int     `json:"clusters_created"`
	ClustersReused  int     `json:"clusters_reused"`
	ClustersTotal   int     `json:"clusters_total"`
	DurationMs      int64   `json:"duration_ms"`
}

// UpdatePersonRequestDTO is a person's new name.
type UpdatePersonRequestDTO struct {
	Name string `json:"name" minLength:"1"`
}

// PersonFaceDTO is a UI-safe view of one face that belongs to a person. It
// deliberately omits embeddings, bounding boxes, pose angles and demographic
// attributes.
type PersonFaceDTO struct {
	FaceID           int32      `json:"face_id"`
	AssetID          string     `json:"asset_id"`
	Confidence       float32    `json:"confidence"`
	IsRepresentative bool       `json:"is_representative"`
	IsManual         bool       `json:"is_manual"`
	HasCrop          bool       `json:"has_crop"`
	Filename         string     `json:"filename,omitempty"`
	TakenTime        *time.Time `json:"taken_time,omitempty"`
	UploadTime       *time.Time `json:"upload_time,omitempty"`
}

// ListPersonFacesResponseDTO is one page of a person's faces.
type ListPersonFacesResponseDTO struct {
	Faces  httpapi.List[PersonFaceDTO] `json:"faces"`
	Total  int                         `json:"total"`
	Limit  int                         `json:"limit"`
	Offset int                         `json:"offset"`
}

// MergePeopleRequestDTO names the people merged into the target.
type MergePeopleRequestDTO struct {
	SourcePersonIDs []int32 `json:"source_person_ids" minItems:"1"`
}

// MoveFaceRequestDTO names the person a face moves to.
type MoveFaceRequestDTO struct {
	TargetPersonID int32 `json:"target_person_id" doc:"Person to move the face to; never 0 or the source person"`
}

// SetPersonCoverRequestDTO names the cover face.
type SetPersonCoverRequestDTO struct {
	FaceID int32 `json:"face_id" doc:"Face of the person; never 0"`
}

// SetPersonHiddenRequestDTO hides or shows a person.
type SetPersonHiddenRequestDTO struct {
	Hidden bool `json:"hidden" required:"false" doc:"Absent means false"`
}

// PersonCorrectionResponseDTO is the focused result of a correction action. The
// person field is the updated target person, or null when the action emptied
// and removed the source person (for example moving its last face away).
type PersonCorrectionResponseDTO struct {
	Person *PersonDetailDTO `json:"person,omitempty"`
}

func summaryDTO(p people.Person) PersonSummaryDTO {
	d := PersonSummaryDTO{
		PersonID: int32(p.ID), Name: p.Name, IsConfirmed: p.IsConfirmed, IsHidden: p.IsHidden, HiddenAt: utc(p.HiddenAt),
		MemberCount: p.MemberCount, AssetCount: p.AssetCount, HasCover: p.CoverFace != 0,
		CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(),
	}
	if !p.RepresentativeAsset.IsZero() {
		s := p.RepresentativeAsset.String()
		d.RepresentativeAssetID = &s
	}
	return d
}

func detailDTO(p people.Person) PersonDetailDTO {
	return PersonDetailDTO{PersonSummaryDTO: summaryDTO(p)}
}

func faceDTO(f people.PersonFace) PersonFaceDTO {
	return PersonFaceDTO{
		FaceID: int32(f.ID), AssetID: f.Asset.String(), Confidence: float32(f.Confidence), IsRepresentative: f.IsRepresentative,
		IsManual: f.IsManual, HasCrop: f.HasCrop, Filename: f.Filename, TakenTime: utc(f.TakenTime), UploadTime: utc(f.UploadTime),
	}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func correction(p *people.Person) *CorrectionOutput {
	if p == nil {
		return &CorrectionOutput{}
	}
	d := detailDTO(*p)
	return &CorrectionOutput{Body: PersonCorrectionResponseDTO{Person: &d}}
}

// ---- answers of the operations' errors (legacy: people.go:593-608) ----

// notFound answers a person or face the caller cannot see with 404; any other
// error is answered as it is.
func notFound(err error) error {
	if errors.Is(err, people.ErrNotFound) {
		return problem.Refuse(problem.AboutNotFound, err)
	}
	return err
}

// correctionFailure answers a correction across owners with 400, a merge with
// no source left with person/merge-into-self (amendment 561), and a missing
// person or face with 404.
func correctionFailure(err error) error {
	switch {
	case errors.Is(err, people.ErrMergeNoSource):
		return problem.Refuse(problem.PersonMergeIntoSelf, err)
	case errors.Is(err, people.ErrCrossOwner):
		return problem.Refuse(problem.AboutBadRequest, err)
	}
	return notFound(err)
}

func badRequestOf(message string) error {
	return problem.Refuse(problem.AboutBadRequest, errors.New(message))
}

// caller is the signed-in principal of a Write operation; the gate refused
// anonymous callers, so this guard is unreachable.
func caller(c *httpapi.Call) (httpapi.Principal, error) {
	if c.Principal == nil {
		return httpapi.Principal{}, problem.Refuse(problem.AboutUnauthorized, errors.New("unauthorized"))
	}
	return *c.Principal, nil
}

// ---- the operations ----

// list is GET /api/v1/people (legacy: people.go:209-226): a signed-in
// caller's people, every owner's for an administrator (c.Read.Scope); an
// anonymous caller is refused before anything is read (amendment 567).
func (h handlers) list(c *httpapi.Call, in *ListPeopleInput) (*ListPeopleOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repo, err := in.repository()
	if err != nil {
		return nil, err
	}
	limit, offset := page(in.Limit, in.Offset, people.PeoplePageDefault, people.PeoplePageMax)
	got, err := h.d.Reads.List(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, peoplestore.ListQuery{
		Repository: repo, IncludeHidden: in.IncludeHidden, Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	items := make(httpapi.List[PersonSummaryDTO], 0, len(got.People))
	for _, p := range got.People {
		items = append(items, summaryDTO(p))
	}
	return &ListPeopleOutput{Body: ListPeopleResponseDTO{People: items, Total: int(got.Total), Limit: limit, Offset: offset}}, nil
}

// page clamps a page as the people operations always have (legacy:
// people.go:580-591).
func page(limit, offset, def, maxLimit int) (int, int) {
	if limit <= 0 {
		limit = def
	}
	return min(limit, maxLimit), max(offset, 0)
}

// rebuild is POST /api/v1/people/rebuild (legacy: people.go:237-247): the
// caller's scope, every owner for an administrator.
//
// TODO(port): a rebuild while one is active is 409 about/conflict (amendment
// 563), a status the contract does not document for this operation; the old
// server ran the two concurrently. The refusal is kept, being the more
// conservative answer.
func (h handlers) rebuild(c *httpapi.Call, in *RebuildPeopleInput) (*RebuildPeopleOutput, error) {
	repo, err := in.repository()
	if err != nil {
		return nil, err
	}
	who, err := caller(c)
	if err != nil {
		return nil, err
	}
	res, err := h.d.Writes.Rebuild(c, who.Scope(), repo)
	if errors.Is(err, people.ErrConflict) {
		return nil, problem.Refuse(problem.AboutConflict, err)
	}
	if err != nil {
		return nil, err
	}
	out := FaceClusterRebuildResponseDTO{
		Algorithm: ops.Algorithm, CandidateFaces: res.CandidateFaces, ClusteredFaces: res.ClusteredFaces,
		NoiseFaces: res.NoiseFaces, ClustersCreated: res.ClustersCreated, ClustersReused: res.ClustersReused,
		ClustersTotal: res.ClustersTotal, DurationMs: res.DurationMs,
	}
	if !repo.IsZero() {
		s := repo.String()
		out.RepositoryID = &s
	}
	return &RebuildPeopleOutput{Body: out}, nil
}

// get is GET /api/v1/people/{id} (legacy: people.go:258-268), in
// c.Read.Scope; an anonymous caller is refused before the person is looked
// up, so an unknown id is 401, not 404 (amendment 567).
func (h handlers) get(c *httpapi.Call, in *PersonInput) (*PersonOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repo, err := in.repository()
	if err != nil {
		return nil, err
	}
	p, err := h.d.Reads.Get(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, people.ClusterID(in.ID), repo)
	if err != nil {
		return nil, notFound(err)
	}
	return &PersonOutput{Body: detailDTO(p)}, nil
}

// rename is PATCH /api/v1/people/{id} (legacy: people.go:279-295): a blank
// name is refused before the person is looked up.
func (h handlers) rename(c *httpapi.Call, in *UpdatePersonInput) (*PersonOutput, error) {
	name := strings.TrimSpace(in.Body.Name)
	if name == "" {
		return nil, badRequestOf("name cannot be empty")
	}
	who, err := caller(c)
	if err != nil {
		return nil, err
	}
	p, err := h.d.Writes.Rename(c, who.Scope(), people.ClusterID(in.ID), name)
	if err != nil {
		return nil, notFound(err)
	}
	return &PersonOutput{Body: detailDTO(p)}, nil
}

// assets is POST /api/v1/people/{id}/assets/list (legacy: people.go:317-364):
// an anonymous caller is refused first (amendment 567); then the request is
// checked, the person looked up in c.Read.Scope, and the gallery lists the
// person's Assets in assetScope's, both in the one ReadSnapshot of the
// request (DESIGN 9.3).
func (h handlers) assets(c *httpapi.Call, in *ListPersonAssetsInput) (*ListPersonAssetsOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	body := in.Body
	limit, offset := browse.NormalizePagination(body.Pagination.Limit, body.Pagination.Offset)
	for _, check := range []error{browse.ValidateSearchType(body.SearchType), browse.ValidateSortBy(body.SortBy), browse.ValidateStackMode(body.StackMode)} {
		if check != nil {
			return nil, problem.Refuse(problem.AboutBadRequest, check)
		}
	}
	if body.SearchType == "" {
		body.SearchType = "filename"
	}
	var repo id.ID
	if raw := body.Filter.RepositoryID; raw != nil && strings.TrimSpace(*raw) != "" {
		v, err := id.Parse(strings.TrimSpace(*raw))
		if err != nil {
			return nil, problem.Refuse(problem.AboutBadRequest, err)
		}
		repo = v
	}
	dl := c.Deadline(wait.ReadSnapshot)
	if _, err := h.d.Reads.Get(c.Read.Reader, dl, c.Read.Scope, people.ClusterID(in.ID), repo); err != nil {
		return nil, notFound(err)
	}
	filter := galleryFilter(body.Filter)
	person := int64(in.ID)
	filter.PersonID = &person
	res, err := h.d.Browse.List(c.Read.Reader, dl, assetScope(p, body.Filter), browse.Request{
		Query: body.Query, SearchType: body.SearchType, Filter: filter, SortBy: body.SortBy,
		ViewerTimezone: body.ViewerTimezone, StackMode: body.StackMode, Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	return &ListPersonAssetsOutput{Body: listResponse(res, limit, offset)}, nil
}

// merge is POST /api/v1/people/{id}/merge (legacy: people.go:375-385).
func (h handlers) merge(c *httpapi.Call, in *MergePeopleInput) (*CorrectionOutput, error) {
	if len(in.Body.SourcePersonIDs) == 0 {
		return nil, badRequestOf("source_person_ids cannot be empty")
	}
	who, err := caller(c)
	if err != nil {
		return nil, err
	}
	sources := make([]people.ClusterID, 0, len(in.Body.SourcePersonIDs))
	for _, s := range in.Body.SourcePersonIDs {
		sources = append(sources, people.ClusterID(s))
	}
	p, err := h.d.Writes.Merge(c, who.Scope(), people.ClusterID(in.ID), sources)
	if err != nil {
		return nil, correctionFailure(err)
	}
	return correction(p), nil
}

// setCover is PUT /api/v1/people/{id}/cover (legacy: people.go:396-406).
func (h handlers) setCover(c *httpapi.Call, in *SetPersonCoverInput) (*CorrectionOutput, error) {
	if in.Body.FaceID == 0 {
		return nil, badRequestOf("face_id is required")
	}
	who, err := caller(c)
	if err != nil {
		return nil, err
	}
	p, err := h.d.Writes.SetCover(c, who.Scope(), people.ClusterID(in.ID), people.FaceID(in.Body.FaceID))
	if err != nil {
		return nil, notFound(err)
	}
	return correction(p), nil
}

// setHidden is PUT /api/v1/people/{id}/hidden (legacy: people.go:417-424).
func (h handlers) setHidden(c *httpapi.Call, in *SetPersonHiddenInput) (*CorrectionOutput, error) {
	who, err := caller(c)
	if err != nil {
		return nil, err
	}
	p, err := h.d.Writes.SetHidden(c, who.Scope(), people.ClusterID(in.ID), in.Body.Hidden)
	if err != nil {
		return nil, notFound(err)
	}
	return correction(&p), nil
}

// faces is GET /api/v1/people/{id}/faces (legacy: people.go:477-492), in
// c.Read.Scope; an anonymous caller is refused before the person is looked
// up (amendment 567).
func (h handlers) faces(c *httpapi.Call, in *ListPersonFacesInput) (*ListPersonFacesOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repo, err := in.repository()
	if err != nil {
		return nil, err
	}
	limit, offset := page(in.Limit, in.Offset, people.FacesPageDefault, people.FacesPageMax)
	got, err := h.d.Reads.Faces(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, people.ClusterID(in.ID), repo, limit, offset)
	if err != nil {
		return nil, notFound(err)
	}
	items := make(httpapi.List[PersonFaceDTO], 0, len(got.Faces))
	for _, f := range got.Faces {
		items = append(items, faceDTO(f))
	}
	return &ListPersonFacesOutput{Body: ListPersonFacesResponseDTO{Faces: items, Total: int(got.Total), Limit: limit, Offset: offset}}, nil
}

// move is POST /api/v1/people/{id}/faces/{faceId}/move (legacy:
// people.go:530-543).
func (h handlers) move(c *httpapi.Call, in *MoveFaceInput) (*CorrectionOutput, error) {
	target := in.Body.TargetPersonID
	if target == 0 {
		return nil, badRequestOf("target_person_id is required")
	}
	if target == in.ID {
		return nil, badRequestOf("target person must differ from source")
	}
	who, err := caller(c)
	if err != nil {
		return nil, err
	}
	p, err := h.d.Writes.Move(c, who.Scope(), people.ClusterID(in.ID), people.FaceID(in.FaceID), people.ClusterID(target))
	if err != nil {
		return nil, correctionFailure(err)
	}
	return correction(p), nil
}

// remove is POST /api/v1/people/{id}/faces/{faceId}/remove (legacy:
// people.go:554-560).
func (h handlers) remove(c *httpapi.Call, in *FaceInput) (*CorrectionOutput, error) {
	who, err := caller(c)
	if err != nil {
		return nil, err
	}
	p, err := h.d.Writes.Remove(c, who.Scope(), people.ClusterID(in.ID), people.FaceID(in.FaceID))
	if err != nil {
		return nil, notFound(err)
	}
	return correction(p), nil
}

// streams is the opener of a crop: the request's own repofs.Reads unless the
// Deps name one.
func (h handlers) streams(c *httpapi.Call) Streams {
	if h.d.Streams != nil {
		return h.d.Streams
	}
	return c.Read.Reads
}

var _ Streams = repofs.Reads{}
