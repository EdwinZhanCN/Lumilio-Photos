package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"server/internal/api/dto"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/people"
	"server/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type stubPeopleFaceService struct {
	people.Service
	listFn    func(context.Context, uuid.NullUUID, *int32, bool, int, int) ([]people.Person, int64, error)
	getFn     func(context.Context, int32, uuid.NullUUID, *int32) (*people.Person, error)
	renameFn  func(context.Context, int32, string) (*repo.FaceCluster, error)
	rebuildFn func(context.Context, uuid.NullUUID, *int32) (people.FaceClusterRebuildResult, error)
}

func (s stubPeopleFaceService) ListPeople(ctx context.Context, repositoryID uuid.NullUUID, ownerID *int32, includeHidden bool, limit, offset int) ([]people.Person, int64, error) {
	return s.listFn(ctx, repositoryID, ownerID, includeHidden, limit, offset)
}

func (s stubPeopleFaceService) GetPerson(ctx context.Context, clusterID int32, repositoryID uuid.NullUUID, ownerID *int32) (*people.Person, error) {
	return s.getFn(ctx, clusterID, repositoryID, ownerID)
}

func (s stubPeopleFaceService) RenamePerson(ctx context.Context, clusterID int32, name string) (*repo.FaceCluster, error) {
	return s.renameFn(ctx, clusterID, name)
}

func (s stubPeopleFaceService) RebuildFaceClusters(ctx context.Context, repositoryID uuid.NullUUID, ownerID *int32) (people.FaceClusterRebuildResult, error) {
	return s.rebuildFn(ctx, repositoryID, ownerID)
}

func TestPeopleHandlerListPeople(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var capturedRepo uuid.NullUUID
	handler := NewPeopleHandler(
		stubAssetService{},
		stubPeopleFaceService{
			listFn: func(_ context.Context, repositoryID uuid.NullUUID, ownerID *int32, _ bool, limit, offset int) ([]people.Person, int64, error) {
				capturedRepo = repositoryID
				require.Nil(t, ownerID)
				require.Equal(t, 24, limit)
				require.Equal(t, 0, offset)
				return []people.Person{
					{
						PersonID:    7,
						Name:        strPtr("Alice"),
						IsConfirmed: true,
						MemberCount: 4,
						AssetCount:  3,
						CreatedAt:   time.Unix(1700000000, 0),
						UpdatedAt:   time.Unix(1700003600, 0),
					},
				}, 1, nil
			},
		},
		nil,
		nil,
		nil,
	)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/people?repository_id=550e8400-e29b-41d4-a716-446655440000", nil)

	handler.ListPeople(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.True(t, capturedRepo.Valid)

	var response dto.ListPeopleResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Equal(t, 1, response.Total)
	require.Len(t, response.People, 1)
	require.Equal(t, int32(7), response.People[0].PersonID)
	require.Equal(t, "Alice", *response.People[0].Name)
}

func TestPeopleHandlerRebuildPeople(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var capturedRepo uuid.NullUUID
	handler := NewPeopleHandler(
		stubAssetService{},
		stubPeopleFaceService{
			rebuildFn: func(_ context.Context, repositoryID uuid.NullUUID, ownerID *int32) (people.FaceClusterRebuildResult, error) {
				capturedRepo = repositoryID
				require.Nil(t, ownerID)
				return people.FaceClusterRebuildResult{
					Algorithm:       "immich-dbscan-sequential-v1",
					RepositoryID:    strPtr("550e8400-e29b-41d4-a716-446655440000"),
					CandidateFaces:  12,
					ClusteredFaces:  10,
					NoiseFaces:      2,
					ClustersCreated: 3,
					ClustersReused:  1,
					ClustersTotal:   4,
					DurationMs:      42,
				}, nil
			},
		},
		nil,
		nil,
		nil,
	)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/people/rebuild?repository_id=550e8400-e29b-41d4-a716-446655440000", nil)

	handler.RebuildPeople(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.True(t, capturedRepo.Valid)

	var response dto.FaceClusterRebuildResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Equal(t, "immich-dbscan-sequential-v1", response.Algorithm)
	require.Equal(t, 12, response.CandidateFaces)
	require.Equal(t, 4, response.ClustersTotal)
}

func TestPeopleHandlerUpdatePerson(t *testing.T) {
	gin.SetMode(gin.TestMode)

	current := people.Person{
		PersonID:    9,
		Name:        nil,
		IsConfirmed: false,
		MemberCount: 2,
		AssetCount:  2,
		CreatedAt:   time.Unix(1700000000, 0),
		UpdatedAt:   time.Unix(1700003600, 0),
	}

	handler := NewPeopleHandler(
		stubAssetService{},
		stubPeopleFaceService{
			getFn: func(_ context.Context, clusterID int32, _ uuid.NullUUID, ownerID *int32) (*people.Person, error) {
				require.Equal(t, int32(9), clusterID)
				require.Nil(t, ownerID)
				copy := current
				return &copy, nil
			},
			renameFn: func(_ context.Context, clusterID int32, name string) (*repo.FaceCluster, error) {
				require.Equal(t, int32(9), clusterID)
				require.Equal(t, "Grace", name)
				current.Name = strPtr(name)
				current.IsConfirmed = true
				return &repo.FaceCluster{ClusterID: clusterID, ClusterName: &name}, nil
			},
		},
		nil,
		nil,
		nil,
	)

	body, err := json.Marshal(dto.UpdatePersonRequestDTO{Name: "  Grace  "})
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/people/9", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: "9"}}

	handler.UpdatePerson(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)

	var response dto.PersonDetailDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Equal(t, "Grace", *response.Name)
	require.True(t, response.IsConfirmed)
}

func TestPeopleHandlerListPersonAssetsInjectsPersonScope(t *testing.T) {
	gin.SetMode(gin.TestMode)

	asset := testHandlerAsset(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "person-photo.jpg")
	handler := NewPeopleHandler(
		stubAssetService{
			queryFn: func(_ context.Context, params service.QueryAssetsParams) ([]repo.Asset, int64, error) {
				require.NotNil(t, params.PersonID)
				require.Equal(t, int32(12), *params.PersonID)
				require.NotNil(t, params.RepositoryID)
				require.Equal(t, "550e8400-e29b-41d4-a716-446655440000", *params.RepositoryID)
				return []repo.Asset{asset}, 1, nil
			},
		},
		stubPeopleFaceService{
			getFn: func(_ context.Context, clusterID int32, repositoryID uuid.NullUUID, _ *int32) (*people.Person, error) {
				require.Equal(t, int32(12), clusterID)
				require.True(t, repositoryID.Valid)
				return &people.Person{
					PersonID:    12,
					Name:        strPtr("Kai"),
					IsConfirmed: true,
					MemberCount: 1,
					AssetCount:  1,
					CreatedAt:   time.Unix(1700000000, 0),
					UpdatedAt:   time.Unix(1700003600, 0),
				}, nil
			},
		},
		nil,
		nil,
		nil,
	)

	body, err := json.Marshal(dto.AssetQueryRequestDTO{
		Filter: dto.AssetFilterDTO{
			RepositoryID: strPtr("550e8400-e29b-41d4-a716-446655440000"),
		},
		Pagination: dto.PaginationDTO{Limit: 20, Offset: 0},
		SortBy:     "date_captured",
	})
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/people/12/assets/list", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: "12"}}

	handler.ListPersonAssets(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
}

func strPtr(value string) *string {
	return &value
}

func TestPeopleHandlerListPersonAssets_StackModeCollapsed_ReturnsBrowseContract(t *testing.T) {
	gin.SetMode(gin.TestMode)

	stackID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	cover := testBrowseMediaItem(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "person-cover.jpg")
	member := testBrowseMediaItem(t, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", "person-member.jpg")

	members := []service.BrowseStackMember{
		{MediaItemID: cover.MediaItemID, PrimaryAssetID: cover.PrimaryAsset.AssetID},
		{MediaItemID: member.MediaItemID, PrimaryAssetID: member.PrimaryAsset.AssetID},
	}

	handler := NewPeopleHandler(
		stubAssetService{
			queryBrowseFn: func(_ context.Context, params service.QueryAssetsParams) (service.BrowseQueryResult, error) {
				require.NotNil(t, params.PersonID)
				require.Equal(t, int32(12), *params.PersonID)
				require.Equal(t, service.StackModeCollapsed, params.StackMode)
				return service.BrowseQueryResult{
					Items: []service.BrowseItem{
						testBrowseStackItem(t, stackID, dbtypes.StackKindBurst, cover, members, members[1:]),
					},
					TotalVisible:    1,
					TotalMediaItems: 2,
					TotalFiles:      2,
					StackMode:       service.StackModeCollapsed,
				}, nil
			},
		},
		stubPeopleFaceService{
			getFn: func(_ context.Context, clusterID int32, repositoryID uuid.NullUUID, _ *int32) (*people.Person, error) {
				require.Equal(t, int32(12), clusterID)
				require.True(t, repositoryID.Valid)
				return &people.Person{
					PersonID:    12,
					Name:        strPtr("Kai"),
					IsConfirmed: true,
					MemberCount: 1,
					AssetCount:  1,
					CreatedAt:   time.Unix(1700000000, 0),
					UpdatedAt:   time.Unix(1700003600, 0),
				}, nil
			},
		},
		nil,
		nil,
		nil,
	)

	body, err := json.Marshal(dto.AssetQueryRequestDTO{
		Filter: dto.AssetFilterDTO{
			RepositoryID: strPtr("550e8400-e29b-41d4-a716-446655440000"),
		},
		Pagination: dto.PaginationDTO{Limit: 20, Offset: 0},
		SortBy:     "date_captured",
		StackMode:  service.StackModeCollapsed,
	})
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/people/12/assets/list", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: "12"}}

	handler.ListPersonAssets(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)

	var response dto.QueryAssetsResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.Items, 1)
	require.Equal(t, "stack", response.Items[0].Type)
	require.Equal(t, "stack:"+stackID.String(), response.Items[0].ID)
	require.NotNil(t, response.Items[0].Stack)
	require.Equal(t, cover.MediaItemID.String(), response.Items[0].Stack.Cover.MediaItemID)
	require.Len(t, response.Items[0].Stack.Members, 2)
	require.NotNil(t, response.TotalVisible)
	require.Equal(t, 1, *response.TotalVisible)
	require.NotNil(t, response.TotalMediaItems)
	require.Equal(t, 2, *response.TotalMediaItems)
	require.NotNil(t, response.TotalFiles)
	require.Equal(t, 2, *response.TotalFiles)
}

func TestPeopleHandlerListPersonAssets_InvalidStackModeReturnsBadRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)

	handler := NewPeopleHandler(
		stubAssetService{},
		stubPeopleFaceService{
			getFn: func(_ context.Context, clusterID int32, repositoryID uuid.NullUUID, _ *int32) (*people.Person, error) {
				require.Equal(t, int32(12), clusterID)
				require.True(t, repositoryID.Valid)
				return &people.Person{
					PersonID:    12,
					Name:        strPtr("Kai"),
					IsConfirmed: true,
					MemberCount: 1,
					AssetCount:  1,
					CreatedAt:   time.Unix(1700000000, 0),
					UpdatedAt:   time.Unix(1700003600, 0),
				}, nil
			},
		},
		nil,
		nil,
		nil,
	)

	body, err := json.Marshal(dto.AssetQueryRequestDTO{
		Filter: dto.AssetFilterDTO{
			RepositoryID: strPtr("550e8400-e29b-41d4-a716-446655440000"),
		},
		Pagination: dto.PaginationDTO{Limit: 20, Offset: 0},
		SortBy:     "date_captured",
		StackMode:  "fancy",
	})
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/people/12/assets/list", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: "12"}}

	handler.ListPersonAssets(ctx)

	require.Equal(t, http.StatusBadRequest, recorder.Code)
}
