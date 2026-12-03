package people

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"server/internal/api/assetquery"
	"server/internal/api/dto"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/people"
	"server/internal/search/indexing"
	"server/internal/storage"
	"server/internal/storage/layout"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Deps are what the people operations call. They are used only when a
// request arrives, so the spec export registers with a zero Deps.
type Deps struct {
	People people.Service
	// Assets lists a person's Assets.
	Assets assets.Service
	// MediaTokens admits an image request that carries a media token
	// instead of a session; [server/internal/auth.Service] is the
	// production one.
	MediaTokens MediaTokens
	// Files opens face crops; [server/internal/storage/locations.Resolver]
	// is the production one.
	Files Files
}

// MediaTokens validates the short-lived media token of an image request.
type MediaTokens interface {
	ValidateMediaToken(ctx context.Context, token string) (*auth.MediaTokenClaims, error)
}

// Files opens a private file of a Repository.
type Files interface {
	OpenPrivate(ctx context.Context, repositoryID uuid.UUID, repositoryPath layout.Path) (*storage.RepositoryFS, *os.File, error)
}

// RepositoryScope optionally scopes a read to one repository.
type RepositoryScope struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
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

// faceCropMediaType is the media type of every face crop.
const faceCropMediaType = "image/webp"

// Register adds the people operations to api.
func Register(api huma.API, deps Deps) {
	registerPeople(api, deps)
	registerFaces(api, deps)
}

// The people group's guards: reads take an optional session and scope to
// it, and changes also require one.
var (
	read   = []httpx.Guard{httpx.Initialized, httpx.OptionalAuth}
	change = []httpx.Guard{httpx.Initialized, httpx.OptionalAuth, httpx.Auth}
)

var (
	badRequest   = httpx.Problem{Status: http.StatusBadRequest, Description: "Invalid request parameters"}
	unauthorized = httpx.Problem{Status: http.StatusUnauthorized, Description: "Unauthorized"}
	internal     = httpx.Problem{Status: http.StatusInternalServerError, Description: "Internal server error"}
)

func registerPeople(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/people",
		Summary:     "List people",
		Description: "List recognized people for the current repository scope.",
		Tags:        []string{"people"},
		Guards:      read,
		Success:     "People listed successfully",
		Problems:    []httpx.Problem{badRequest, internal},
	}, func(ctx context.Context, input *ListPeopleInput) (*ListPeopleOutput, error) {
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		limit, offset := page(input.Limit, input.Offset, 24, 100)
		found, total, err := deps.People.ListPeople(ctx, repositoryID, httpx.OwnerScope(ctx), input.IncludeHidden, limit, offset)
		if err != nil {
			return nil, err
		}
		items := make([]PersonSummaryDTO, 0, len(found))
		for _, person := range found {
			items = append(items, toPersonSummaryDTO(person))
		}
		return &ListPeopleOutput{Body: ListPeopleResponseDTO{People: items, Total: int(total), Limit: limit, Offset: offset}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/people/rebuild",
		Summary:     "Rebuild people clusters",
		Description: "Rebuild recognized people for the selected repository scope using HDBSCAN over face embeddings.",
		Tags:        []string{"people"},
		Guards:      change,
		Success:     "People clusters rebuilt successfully",
		Problems:    []httpx.Problem{badRequest, unauthorized, internal},
	}, func(ctx context.Context, input *RebuildPeopleInput) (*RebuildPeopleOutput, error) {
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		result, err := deps.People.RebuildFaceClusters(ctx, repositoryID, httpx.OwnerScope(ctx))
		if err != nil {
			return nil, err
		}
		return &RebuildPeopleOutput{Body: toFaceClusterRebuildResponseDTO(result)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/people/{id}",
		Summary:     "Get person",
		Description: "Get a single recognized person by cluster ID.",
		Tags:        []string{"people"},
		Guards:      read,
		Success:     "Person fetched successfully",
		Problems:    []httpx.Problem{badRequest, {Status: http.StatusNotFound, Description: "Person not found"}, internal},
	}, func(ctx context.Context, input *PersonInput) (*PersonOutput, error) {
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		person, err := deps.People.GetPerson(ctx, input.ID, repositoryID, httpx.OwnerScope(ctx))
		if err != nil {
			return nil, notFound(ctx, err)
		}
		return &PersonOutput{Body: toPersonDetailDTO(*person)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPatch,
		Path:        "/api/v1/people/{id}",
		Summary:     "Update person",
		Description: "Rename a recognized person. Successful updates mark the person as confirmed.",
		Tags:        []string{"people"},
		Guards:      change,
		Success:     "Person updated successfully",
		Problems:    []httpx.Problem{badRequest, {Status: http.StatusNotFound, Description: "Person not found"}, internal},
	}, func(ctx context.Context, input *UpdatePersonInput) (*PersonOutput, error) {
		name := strings.TrimSpace(input.Body.Name)
		if name == "" {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("name cannot be empty")))
		}
		ownerID := httpx.OwnerScope(ctx)
		if _, err := deps.People.GetPerson(ctx, input.ID, uuid.NullUUID{}, ownerID); err != nil {
			return nil, notFound(ctx, err)
		}
		if _, err := deps.People.RenamePerson(ctx, input.ID, name); err != nil {
			return nil, err
		}
		person, err := deps.People.GetPerson(ctx, input.ID, uuid.NullUUID{}, ownerID)
		if err != nil {
			return nil, err
		}
		return &PersonOutput{Body: toPersonDetailDTO(*person)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/people/{id}/assets/list",
		Summary:     "List person assets",
		Description: "List assets scoped to a specific person while reusing the unified asset query filters.",
		Tags:        []string{"people"},
		Guards:      read,
		Success:     "Assets listed successfully",
		Problems: []httpx.Problem{
			badRequest,
			{Status: http.StatusNotFound, Description: "Person not found"},
			{Status: http.StatusServiceUnavailable, Description: "Image Semantic Analysis unavailable"},
			internal,
		},
		// The asset query is the asset wall's gin-era request: its filter
		// takes date-only times and the legacy filename mode, which its
		// schema does not describe, and its paging is clamped, not refused.
		SkipValidateBody: true,
	}, func(ctx context.Context, input *ListPersonAssetsInput) (*ListPersonAssetsOutput, error) {
		request := input.Body
		assetquery.NormalizePagination(&request.Pagination)
		for _, check := range []error{
			assetquery.ValidateSearchType(request.SearchType),
			assetquery.ValidateSortBy(request.SortBy),
			assetquery.ValidateStackMode(request.StackMode),
		} {
			if check != nil {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, check))
			}
		}
		if request.SearchType == "" {
			request.SearchType = "filename"
		}
		repositoryID := uuid.NullUUID{}
		if raw := request.Filter.RepositoryID; raw != nil && strings.TrimSpace(*raw) != "" {
			id, err := uuid.Parse(strings.TrimSpace(*raw))
			if err != nil {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			repositoryID = uuid.NullUUID{UUID: id, Valid: true}
		}
		if _, err := deps.People.GetPerson(ctx, input.ID, repositoryID, httpx.OwnerScope(ctx)); err != nil {
			return nil, notFound(ctx, err)
		}

		params, err := assetquery.Build(request.Query, request.SearchType, request.SortBy, request.ViewerTimezone, request.StackMode, request.Filter, request.Pagination)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		personID := input.ID
		params.PersonID = &personID
		user, _ := httpx.Principal(ctx)
		params = assetquery.ScopeToOwner(params, user)

		result, err := deps.Assets.QueryBrowseItems(ctx, params)
		if err != nil {
			if errors.Is(err, assets.ErrInvalidBrowseFilter) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			if errors.Is(err, indexing.ErrSemanticSearchUnavailable) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusServiceUnavailable, err))
			}
			return nil, err
		}
		return &ListPersonAssetsOutput{Body: assetquery.BrowseResponse(result, request.Pagination.Limit, request.Pagination.Offset)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/people/{id}/merge",
		Summary:     "Merge people",
		Description: "Merge one or more source people into the target person. Assets remain in the Lumilio catalog and corrections become manual.",
		Tags:        []string{"people"},
		Guards:      change,
		Success:     "People merged successfully",
		Problems:    []httpx.Problem{badRequest, {Status: http.StatusNotFound, Description: "Person not found"}, internal},
	}, func(ctx context.Context, input *MergePeopleInput) (*CorrectionOutput, error) {
		if len(input.Body.SourcePersonIDs) == 0 {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("source_person_ids cannot be empty")))
		}
		ownerID := httpx.OwnerScope(ctx)
		if err := deps.People.MergePeople(ctx, input.ID, input.Body.SourcePersonIDs, ownerID); err != nil {
			return nil, correctionFailure(ctx, err)
		}
		return corrected(ctx, deps, input.ID, ownerID)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPut,
		Path:        "/api/v1/people/{id}/cover",
		Summary:     "Set person cover",
		Description: "Set the representative cover face for a person. The face must belong to the person.",
		Tags:        []string{"people"},
		Guards:      change,
		Success:     "Cover updated successfully",
		Problems:    []httpx.Problem{badRequest, {Status: http.StatusNotFound, Description: "Person or face not found"}, internal},
	}, func(ctx context.Context, input *SetPersonCoverInput) (*CorrectionOutput, error) {
		if input.Body.FaceID == 0 {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("face_id is required")))
		}
		ownerID := httpx.OwnerScope(ctx)
		if err := deps.People.SetPersonCover(ctx, input.ID, input.Body.FaceID, ownerID); err != nil {
			return nil, notFound(ctx, err)
		}
		return corrected(ctx, deps, input.ID, ownerID)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPut,
		Path:        "/api/v1/people/{id}/hidden",
		Summary:     "Set person hidden",
		Description: "Hide or unhide a person from the default people grid. Faces, assets and names are preserved.",
		Tags:        []string{"people"},
		Guards:      change,
		Success:     "Hidden state updated successfully",
		Problems:    []httpx.Problem{badRequest, {Status: http.StatusNotFound, Description: "Person not found"}, internal},
	}, func(ctx context.Context, input *SetPersonHiddenInput) (*CorrectionOutput, error) {
		person, err := deps.People.SetPersonHidden(ctx, input.ID, input.Body.Hidden, httpx.OwnerScope(ctx))
		if err != nil {
			return nil, notFound(ctx, err)
		}
		detail := toPersonDetailDTO(*person)
		return &CorrectionOutput{Body: PersonCorrectionResponseDTO{Person: &detail}}, nil
	})
}

func registerFaces(api huma.API, deps Deps) {
	cropProblems := func(notFound string) []httpx.Problem {
		return []httpx.Problem{badRequest, unauthorized, {Status: http.StatusNotFound, Description: notFound}, internal}
	}
	notModified := []httpx.Response{{Status: http.StatusNotModified, Description: "The crop matches If-None-Match"}}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/people/{id}/cover",
		Summary:     "Get person cover",
		Description: "Serve the representative face crop image for a recognized person.",
		Tags:        []string{"people"},
		Guards:      read,
		Success:     "Face crop",
		Stream:      []string{faceCropMediaType},
		Responses:   notModified,
		Problems:    cropProblems("Person cover not found"),
	}, func(ctx context.Context, input *PersonCoverInput) (*huma.StreamResponse, error) {
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		ownerID, err := mediaOwnerScope(ctx, deps.MediaTokens, input.MediaToken.MediaToken)
		if err != nil {
			return nil, err
		}
		person, err := deps.People.GetPerson(ctx, input.ID, repositoryID, ownerID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		if person.CoverFaceID == nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, errors.New("person cover not found")))
		}
		crop, err := deps.People.GetPersonFaceCrop(ctx, input.ID, *person.CoverFaceID, repositoryID, ownerID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, errors.New("person cover not found")))
			}
			return nil, err
		}
		return serveFaceCrop(ctx, deps.Files, input.ID, crop)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/people/{id}/faces",
		Summary:     "List person faces",
		Description: "List the individual face crops assigned to a person for correction workflows.",
		Tags:        []string{"people"},
		Guards:      read,
		Success:     "Faces listed successfully",
		Problems:    []httpx.Problem{badRequest, {Status: http.StatusNotFound, Description: "Person not found"}, internal},
	}, func(ctx context.Context, input *ListPersonFacesInput) (*ListPersonFacesOutput, error) {
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		limit, offset := page(input.Limit, input.Offset, 60, 200)
		faces, total, err := deps.People.ListPersonFaces(ctx, input.ID, repositoryID, httpx.OwnerScope(ctx), limit, offset)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		items := make([]PersonFaceDTO, 0, len(faces))
		for _, face := range faces {
			items = append(items, toPersonFaceDTO(face))
		}
		return &ListPersonFacesOutput{Body: ListPersonFacesResponseDTO{Faces: items, Total: int(total), Limit: limit, Offset: offset}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/people/{id}/faces/{faceId}/crop",
		Summary:     "Get person face crop",
		Description: "Serve the face crop image for a single face belonging to a person.",
		Tags:        []string{"people"},
		Guards:      read,
		Success:     "Face crop",
		Stream:      []string{faceCropMediaType},
		Responses:   notModified,
		Problems:    cropProblems("Face crop not found"),
	}, func(ctx context.Context, input *FaceCropInput) (*huma.StreamResponse, error) {
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		ownerID, err := mediaOwnerScope(ctx, deps.MediaTokens, input.MediaToken.MediaToken)
		if err != nil {
			return nil, err
		}
		crop, err := deps.People.GetPersonFaceCrop(ctx, input.ID, input.FaceID, repositoryID, ownerID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		return serveFaceCrop(ctx, deps.Files, input.ID, crop)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/people/{id}/faces/{faceId}/move",
		Summary:     "Move face to another person",
		Description: "Reassign a single face from this person to another person as a manual correction.",
		Tags:        []string{"people"},
		Guards:      change,
		Success:     "Face moved successfully",
		Problems:    []httpx.Problem{badRequest, {Status: http.StatusNotFound, Description: "Person or face not found"}, internal},
	}, func(ctx context.Context, input *MoveFaceInput) (*CorrectionOutput, error) {
		target := input.Body.TargetPersonID
		if target == 0 {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("target_person_id is required")))
		}
		if target == input.ID {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("target person must differ from source")))
		}
		ownerID := httpx.OwnerScope(ctx)
		if err := deps.People.MoveFace(ctx, input.FaceID, target, ownerID); err != nil {
			return nil, correctionFailure(ctx, err)
		}
		return corrected(ctx, deps, input.ID, ownerID)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/people/{id}/faces/{faceId}/remove",
		Summary:     "Remove face from person",
		Description: "Detach a face from this person, leaving the original asset unchanged.",
		Tags:        []string{"people"},
		Guards:      change,
		Success:     "Face removed successfully",
		Problems:    []httpx.Problem{badRequest, {Status: http.StatusNotFound, Description: "Person or face not found"}, internal},
	}, func(ctx context.Context, input *FaceInput) (*CorrectionOutput, error) {
		ownerID := httpx.OwnerScope(ctx)
		if err := deps.People.RemoveFaceFromPerson(ctx, input.FaceID, input.ID, ownerID); err != nil {
			return nil, notFound(ctx, err)
		}
		return corrected(ctx, deps, input.ID, ownerID)
	})
}

// repository is the optional repository filter; one that is not a UUID is
// a 400.
func (scope RepositoryScope) repository(ctx context.Context) (uuid.NullUUID, error) {
	raw := strings.TrimSpace(scope.RepositoryID)
	if raw == "" {
		return uuid.NullUUID{}, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.NullUUID{}, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	return uuid.NullUUID{UUID: id, Valid: true}, nil
}

// page clamps a page as the people operations always have: a limit below 1
// is the default, one above the maximum is the maximum, and a negative
// offset is 0.
func page(limit, offset, defaultLimit, maxLimit int) (int, int) {
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// notFound answers a person or face the caller cannot see with 404.
func notFound(ctx context.Context, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	}
	return err
}

// correctionFailure answers a missing person or face with 404 and a
// correction across owners with 400.
func correctionFailure(ctx context.Context, err error) error {
	if errors.Is(err, people.ErrCrossOwner) {
		return httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	return notFound(ctx, err)
}

// corrected reloads the target person after a correction. A person the
// correction emptied and removed is a null person, which the Web reads as a
// signal to navigate away.
func corrected(ctx context.Context, deps Deps, personID int32, ownerID *int32) (*CorrectionOutput, error) {
	person, err := deps.People.GetPerson(ctx, personID, uuid.NullUUID{}, ownerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return &CorrectionOutput{Body: PersonCorrectionResponseDTO{}}, nil
		}
		return nil, err
	}
	detail := toPersonDetailDTO(*person)
	return &CorrectionOutput{Body: PersonCorrectionResponseDTO{Person: &detail}}, nil
}

// mediaOwnerScope is the owner scope of an image request: the session's, or
// without one, the media token's. An administrator is unscoped. No session
// and no valid token is a 401.
func mediaOwnerScope(ctx context.Context, tokens MediaTokens, token string) (*int32, error) {
	if user, ok := httpx.Principal(ctx); ok {
		if auth.IsAdminRole(user.Role) {
			return nil, nil
		}
		ownerID := int32(user.UserID)
		return &ownerID, nil
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, errors.New("authentication required")))
	}
	if tokens == nil {
		return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, errors.New("media token authentication unavailable")))
	}
	claims, err := tokens.ValidateMediaToken(ctx, token)
	if err != nil {
		return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, errors.New("invalid or expired media token")))
	}
	if auth.IsAdminRole(claims.Role) {
		return nil, nil
	}
	ownerID := int32(claims.UserID)
	return &ownerID, nil
}

// serveFaceCrop opens a face crop in its Repository and streams it with an
// ETag of the person, face, and file time, and a day of public caching. A
// crop that is gone is 404; a Repository that cannot be resolved is 500.
func serveFaceCrop(ctx context.Context, files Files, personID int32, crop *people.PersonFaceCrop) (*huma.StreamResponse, error) {
	if files == nil {
		return nil, errors.New("repository filesystem unavailable")
	}
	repositoryID, err := uuid.Parse(crop.RepositoryID)
	if err != nil {
		return nil, err
	}
	repositoryPath, err := crop.Artifact.Path()
	if err != nil {
		return nil, notFoundFile(ctx, err)
	}
	repositoryFS, file, err := files.OpenPrivate(ctx, repositoryID, repositoryPath)
	if err != nil {
		return nil, notFoundFile(ctx, err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		_ = repositoryFS.Close()
		return nil, err
	}
	etag := fmt.Sprintf(`"%d-%d-%d"`, personID, crop.FaceID, info.ModTime().Unix())
	return httpx.Stream(func(w http.ResponseWriter, r *http.Request) {
		defer repositoryFS.Close()
		defer file.Close()
		header := w.Header()
		header.Set("ETag", etag)
		header.Set("Cache-Control", "public, max-age=86400, must-revalidate")
		header.Set("Vary", "Accept-Encoding")
		header.Set("Content-Type", faceCropMediaType)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		http.ServeContent(w, r, crop.Artifact.Name, info.ModTime(), file)
	}), nil
}

func notFoundFile(ctx context.Context, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	}
	return err
}
