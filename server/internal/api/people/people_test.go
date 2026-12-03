package people

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"server/internal/api/assetquery"
	"server/internal/api/httpx"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/media/assetmeta"
	"server/internal/people"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakePeople answers the people operations; a method the test does not set
// panics through the embedded nil interface.
type fakePeople struct {
	people.Service
	list    func(repositoryID uuid.NullUUID, ownerID *int32, includeHidden bool, limit, offset int) ([]people.Person, int64, error)
	get     func(personID int32, repositoryID uuid.NullUUID, ownerID *int32) (*people.Person, error)
	rename  func(personID int32, name string) (*repo.FaceCluster, error)
	rebuild func(repositoryID uuid.NullUUID, ownerID *int32) (people.FaceClusterRebuildResult, error)
	move    func(faceID, targetID int32, ownerID *int32) error
	faces   func(personID int32, limit, offset int) ([]people.PersonFace, int64, error)
}

func (f fakePeople) ListPeople(_ context.Context, repositoryID uuid.NullUUID, ownerID *int32, includeHidden bool, limit, offset int) ([]people.Person, int64, error) {
	return f.list(repositoryID, ownerID, includeHidden, limit, offset)
}

func (f fakePeople) GetPerson(_ context.Context, personID int32, repositoryID uuid.NullUUID, ownerID *int32) (*people.Person, error) {
	return f.get(personID, repositoryID, ownerID)
}

func (f fakePeople) RenamePerson(_ context.Context, personID int32, name string) (*repo.FaceCluster, error) {
	return f.rename(personID, name)
}

func (f fakePeople) RebuildFaceClusters(_ context.Context, repositoryID uuid.NullUUID, ownerID *int32) (people.FaceClusterRebuildResult, error) {
	return f.rebuild(repositoryID, ownerID)
}

func (f fakePeople) MoveFace(_ context.Context, faceID, targetID int32, ownerID *int32) error {
	return f.move(faceID, targetID, ownerID)
}

func (f fakePeople) ListPersonFaces(_ context.Context, personID int32, _ uuid.NullUUID, _ *int32, limit, offset int) ([]people.PersonFace, int64, error) {
	return f.faces(personID, limit, offset)
}

type fakeAssets struct {
	assets.Service
	browse func(params assets.QueryAssetsParams) (assets.BrowseQueryResult, error)
}

func (f fakeAssets) QueryBrowseItems(_ context.Context, params assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
	return f.browse(params)
}

// newTestAPI signs a request in as user 7 when it carries an Authorization
// header, or as an administrator when that header is "admin".
func newTestAPI(t *testing.T, deps Deps) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		switch ctx.Header("Authorization") {
		case "":
		case "admin":
			ctx = huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: 1, Role: "admin"}))
		default:
			ctx = huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: 7, Role: "user"}))
		}
		next(ctx)
	})
	Register(api, deps)
	return api
}

func name(value string) *string { return &value }

func person(id int32) *people.Person {
	return &people.Person{
		PersonID: id, Name: name("Kai"), IsConfirmed: true, MemberCount: 1, AssetCount: 1,
		CreatedAt: time.Unix(1700000000, 0), UpdatedAt: time.Unix(1700003600, 0),
	}
}

const repositoryID = "550e8400-e29b-41d4-a716-446655440000"

func TestListPeopleClampsThePage(t *testing.T) {
	type call struct {
		repository    uuid.NullUUID
		owner         *int32
		hidden        bool
		limit, offset int
	}
	var got call
	api := newTestAPI(t, Deps{People: fakePeople{list: func(repositoryID uuid.NullUUID, ownerID *int32, includeHidden bool, limit, offset int) ([]people.Person, int64, error) {
		got = call{repositoryID, ownerID, includeHidden, limit, offset}
		return []people.Person{*person(7)}, 1, nil
	}}})

	response := api.Get("/api/v1/people?repository_id=" + repositoryID)
	require.Equal(t, http.StatusOK, response.Code)
	var body ListPeopleResponseDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, 1, body.Total)
	require.Equal(t, int32(7), body.People[0].PersonID)
	require.Equal(t, "Kai", *body.People[0].Name)
	require.True(t, got.repository.Valid)
	require.Nil(t, got.owner)
	require.Equal(t, 24, got.limit)

	require.Equal(t, http.StatusOK, api.Get("/api/v1/people?limit=1000&offset=-5&include_hidden=true", "Authorization: Bearer x").Code)
	require.Equal(t, 100, got.limit)
	require.Equal(t, 0, got.offset)
	require.True(t, got.hidden)
	require.EqualValues(t, 7, *got.owner)

	require.Equal(t, http.StatusOK, api.Get("/api/v1/people?limit=0").Code)
	require.Equal(t, 24, got.limit)

	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/people?repository_id=nope").Code)
}

func TestRebuildPeople(t *testing.T) {
	api := newTestAPI(t, Deps{People: fakePeople{rebuild: func(repository uuid.NullUUID, ownerID *int32) (people.FaceClusterRebuildResult, error) {
		require.True(t, repository.Valid)
		require.Nil(t, ownerID)
		return people.FaceClusterRebuildResult{Algorithm: "hdbscan", CandidateFaces: 12, ClustersTotal: 4}, nil
	}}})

	response := api.Post("/api/v1/people/rebuild?repository_id="+repositoryID, "Authorization: admin")
	require.Equal(t, http.StatusOK, response.Code)
	var body FaceClusterRebuildResponseDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "hdbscan", body.Algorithm)
	require.Equal(t, 12, body.CandidateFaces)
	require.Equal(t, 4, body.ClustersTotal)
}

func TestUpdatePersonTrimsTheName(t *testing.T) {
	current := person(9)
	current.Name = nil
	api := newTestAPI(t, Deps{People: fakePeople{
		get: func(personID int32, _ uuid.NullUUID, _ *int32) (*people.Person, error) {
			if personID != 9 {
				return nil, sql.ErrNoRows
			}
			copied := *current
			return &copied, nil
		},
		rename: func(personID int32, value string) (*repo.FaceCluster, error) {
			require.Equal(t, "Grace", value)
			current.Name = name(value)
			return &repo.FaceCluster{ClusterID: personID, ClusterName: &value}, nil
		},
	}})

	response := api.Patch("/api/v1/people/9", "Authorization: Bearer x", map[string]any{"name": "  Grace  "})
	require.Equal(t, http.StatusOK, response.Code)
	var body PersonDetailDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "Grace", *body.Name)

	require.Equal(t, http.StatusBadRequest, api.Patch("/api/v1/people/9", "Authorization: Bearer x", map[string]any{"name": "   "}).Code)
	require.Equal(t, http.StatusNotFound, api.Patch("/api/v1/people/10", "Authorization: Bearer x", map[string]any{"name": "Grace"}).Code)
}

func TestMoveFaceRefusesTheSourcePerson(t *testing.T) {
	var moved bool
	api := newTestAPI(t, Deps{People: fakePeople{
		move: func(faceID, targetID int32, _ *int32) error {
			if targetID == 99 {
				return people.ErrCrossOwner
			}
			moved = true
			return nil
		},
		get: func(int32, uuid.NullUUID, *int32) (*people.Person, error) { return nil, sql.ErrNoRows },
	}})

	for _, target := range []int{0, 3} {
		require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/people/3/faces/5/move", "Authorization: Bearer x", map[string]any{"target_person_id": target}).Code)
	}
	require.False(t, moved)
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/people/3/faces/5/move", "Authorization: Bearer x", map[string]any{"target_person_id": 99}).Code)

	response := api.Post("/api/v1/people/3/faces/5/move", "Authorization: Bearer x", map[string]any{"target_person_id": 4})
	require.Equal(t, http.StatusOK, response.Code)
	require.True(t, moved)
	require.JSONEq(t, `{}`, response.Body.String(), "a person the move emptied is a null person")
}

func TestListPersonFacesClampsThePage(t *testing.T) {
	var limit int
	api := newTestAPI(t, Deps{People: fakePeople{faces: func(_ int32, requested, _ int) ([]people.PersonFace, int64, error) {
		limit = requested
		return nil, 0, nil
	}}})
	response := api.Get("/api/v1/people/3/faces?limit=1000")
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"faces":[],"total":0,"limit":200,"offset":0}`, response.Body.String())
	require.Equal(t, 200, limit)
}

func TestFaceCropWithoutSessionOrTokenIsUnauthorized(t *testing.T) {
	api := newTestAPI(t, Deps{People: fakePeople{}})
	require.Equal(t, http.StatusUnauthorized, api.Get("/api/v1/people/3/faces/5/crop").Code)
	require.Equal(t, http.StatusUnauthorized, api.Get("/api/v1/people/3/cover").Code)
}

func browseAsset(t *testing.T, raw, filename string) assets.BrowseMediaItem {
	t.Helper()
	id := uuid.MustParse(raw)
	asset := assets.Asset{
		AssetID: id, Type: string(assetmeta.AssetTypePhoto), OriginalFilename: filename,
		MimeType: "image/jpeg", UploadTime: dbtypes.NewTimestamp(time.Unix(1700000000, 0)).Time,
	}
	return assets.BrowseMediaItem{MediaItemID: id, MediaKind: "photo", PrimaryAsset: asset, ComponentCount: 1, HasJPEG: true}
}

func personScope(t *testing.T) fakePeople {
	return fakePeople{get: func(personID int32, repository uuid.NullUUID, _ *int32) (*people.Person, error) {
		require.Equal(t, int32(12), personID)
		require.True(t, repository.Valid)
		return person(12), nil
	}}
}

func TestListPersonAssetsInjectsThePerson(t *testing.T) {
	stackID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	cover := browseAsset(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "person-cover.jpg")
	member := browseAsset(t, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", "person-member.jpg")
	members := []assets.BrowseStackMember{
		{MediaItemID: cover.MediaItemID, PrimaryAssetID: cover.PrimaryAsset.AssetID},
		{MediaItemID: member.MediaItemID, PrimaryAssetID: member.PrimaryAsset.AssetID},
	}
	cover.StackID, cover.StackKind = stackID, assetmeta.StackKindBurst

	api := newTestAPI(t, Deps{
		People: personScope(t),
		Assets: fakeAssets{browse: func(params assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
			require.NotNil(t, params.PersonID)
			require.Equal(t, int32(12), *params.PersonID)
			require.NotNil(t, params.RepositoryID)
			require.Equal(t, repositoryID, *params.RepositoryID)
			require.Equal(t, assets.StackModeCollapsed, params.StackMode)
			return assets.BrowseQueryResult{
				Items: []assets.BrowseItem{{
					Type: assets.BrowseItemTypeStack, ID: "stack:" + stackID.String(),
					Stack: &assets.BrowseStack{StackID: stackID, Kind: assetmeta.StackKindBurst, Cover: cover, Members: members, MatchedMembers: members[1:]},
				}},
				TotalVisible: 1, TotalMediaItems: 2, TotalFiles: 2, StackMode: assets.StackModeCollapsed,
			}, nil
		}},
	})

	// The gin-era request shape: date-only bounds and a case-insensitive
	// stack mode, which the schema does not describe, still bind.
	response := api.Post("/api/v1/people/12/assets/list", map[string]any{
		"filter": map[string]any{
			"repository_id": repositoryID,
			"date":          map[string]any{"from": "2024-01-01", "to": "2024-12-31"},
		},
		"pagination": map[string]any{"limit": 20, "offset": 0},
		"sort_by":    "date_captured",
		"stack_mode": "COLLAPSED",
	})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body assetquery.QueryAssetsResponseDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Len(t, body.Items, 1)
	require.Equal(t, "stack", body.Items[0].Type)
	require.Equal(t, "stack:"+stackID.String(), body.Items[0].ID)
	require.Equal(t, cover.MediaItemID.String(), body.Items[0].Stack.Cover.MediaItemID)
	require.Len(t, body.Items[0].Stack.Members, 2)
	require.Equal(t, 1, *body.TotalVisible)
	require.Equal(t, 2, *body.TotalMediaItems)
	require.Equal(t, 2, *body.TotalFiles)
}

func TestListPersonAssetsRefusesABadRequest(t *testing.T) {
	api := newTestAPI(t, Deps{People: personScope(t), Assets: fakeAssets{browse: func(assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
		t.Fatal("a bad request must not be queried")
		return assets.BrowseQueryResult{}, nil
	}}})
	for name, request := range map[string]map[string]any{
		"stack mode": {"filter": map[string]any{"repository_id": repositoryID}, "stack_mode": "fancy"},
		"sort":       {"filter": map[string]any{"repository_id": repositoryID}, "sort_by": "colour"},
	} {
		require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/people/12/assets/list", request).Code, name)
	}
}
