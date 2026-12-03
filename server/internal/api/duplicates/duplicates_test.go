package duplicates

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"server/internal/api/httpx"
	"server/internal/auth"
	"server/internal/catalog/repo"
	"server/internal/duplicates"
	"server/internal/storage/trash"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakeService answers the duplicate operations; a method the test does not
// set panics through the embedded nil interface.
type fakeService struct {
	duplicates.Service
	list    func(params duplicates.ListDuplicateGroupsParams) (duplicates.ListDuplicateGroupsResult, error)
	get     func(groupID uuid.UUID, owner *int32) (duplicates.DuplicateGroupDetail, error)
	assets  map[uuid.UUID]repo.Asset
	merge   func(params duplicates.MergeGroupParams) (duplicates.MergeGroupResult, error)
	dismiss func(groupID uuid.UUID, owner *int32) error
}

func (f fakeService) ListGroups(_ context.Context, params duplicates.ListDuplicateGroupsParams) (duplicates.ListDuplicateGroupsResult, error) {
	return f.list(params)
}

func (f fakeService) GetGroup(_ context.Context, groupID uuid.UUID, owner *int32) (duplicates.DuplicateGroupDetail, error) {
	return f.get(groupID, owner)
}

func (f fakeService) MemberAssets(context.Context, []duplicates.DuplicateGroupDetail) map[uuid.UUID]repo.Asset {
	return f.assets
}

func (f fakeService) MergeGroup(_ context.Context, params duplicates.MergeGroupParams) (duplicates.MergeGroupResult, error) {
	return f.merge(params)
}

func (f fakeService) DismissGroup(_ context.Context, groupID uuid.UUID, owner *int32) error {
	return f.dismiss(groupID, owner)
}

// newTestAPI signs every request in as user 7.
func newTestAPI(t *testing.T, service duplicates.Service) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		next(huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: 7, Role: "user"})))
	})
	Register(api, service)
	return api
}

func TestListGroupsClampsThePageAndScopesToTheUser(t *testing.T) {
	var got duplicates.ListDuplicateGroupsParams
	api := newTestAPI(t, fakeService{list: func(params duplicates.ListDuplicateGroupsParams) (duplicates.ListDuplicateGroupsResult, error) {
		got = params
		return duplicates.ListDuplicateGroupsResult{}, nil
	}})

	response := api.Get("/api/v1/duplicates/groups?limit=500&offset=-3")
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"groups":[],"total":0,"limit":20,"offset":0}`, response.Body.String())
	require.Equal(t, duplicates.DuplicateStatusPending, got.Status)
	require.Equal(t, 20, got.Limit)
	require.Equal(t, 0, got.Offset)
	require.NotNil(t, got.OwnerID)
	require.EqualValues(t, 7, *got.OwnerID)

	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/duplicates/groups?status=bogus").Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/duplicates/groups?repository_id=nope").Code)
}

func TestGetGroupRendersMembersAndEdges(t *testing.T) {
	groupID, keeper, gone := uuid.New(), uuid.New(), uuid.New()
	api := newTestAPI(t, fakeService{
		get: func(requested uuid.UUID, _ *int32) (duplicates.DuplicateGroupDetail, error) {
			if requested != groupID {
				return duplicates.DuplicateGroupDetail{}, duplicates.ErrDuplicateGroupNotFound
			}
			return duplicates.DuplicateGroupDetail{
				Group: repo.DuplicateGroup{GroupID: groupID, Method: "exact", Status: "pending", AssetCount: 2, TotalSize: 30},
				Assets: []repo.DuplicateGroupAsset{
					{GroupID: groupID, AssetID: keeper, Role: "keeper", FileSize: 20},
					{GroupID: groupID, AssetID: gone, Role: "duplicate", FileSize: 10},
				},
				Edges: []repo.DuplicateGroupEdge{{GroupID: groupID, AssetIDA: keeper, AssetIDB: gone, Method: "exact", Confidence: 1}},
			}, nil
		},
		assets: map[uuid.UUID]repo.Asset{keeper: {AssetID: keeper, OriginalFilename: "keeper.jpg"}},
	})

	response := api.Get("/api/v1/duplicates/groups/" + groupID.String())
	require.Equal(t, http.StatusOK, response.Code)
	var body DuplicateGroupDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, groupID.String(), body.GroupID)
	require.Len(t, body.Assets, 1, "a member whose Asset is gone is left out")
	require.Equal(t, keeper.String(), body.Assets[0].Asset.AssetID)
	require.Len(t, body.Edges, 1)

	require.Equal(t, http.StatusNotFound, api.Get("/api/v1/duplicates/groups/"+uuid.NewString()).Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/duplicates/groups/nope").Code)
}

func TestMergeMapsRefusals(t *testing.T) {
	groupID, keeper := uuid.New(), uuid.New()
	var got duplicates.MergeGroupParams
	result := error(nil)
	api := newTestAPI(t, fakeService{merge: func(params duplicates.MergeGroupParams) (duplicates.MergeGroupResult, error) {
		got = params
		if result != nil {
			return duplicates.MergeGroupResult{}, result
		}
		return duplicates.MergeGroupResult{GroupID: groupID, KeeperAssetID: keeper, RecoveredBytes: 10}, nil
	}})
	path := "/api/v1/duplicates/groups/" + groupID.String() + "/merge"
	body := map[string]any{"keeper_asset_id": keeper.String(), "policy": map[string]any{"faces": true, "tags": false}}

	response := api.Post(path, "Idempotency-Key: merge-1", body)
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"group_id":"`+groupID.String()+`","keeper_asset_id":"`+keeper.String()+`","merged_duplicates":[],"recovered_bytes":10}`, response.Body.String())
	require.Equal(t, keeper, got.KeeperAssetID)
	require.True(t, got.Policy.Faces)
	require.False(t, got.Policy.Tags)
	require.True(t, got.Policy.Albums)
	require.Equal(t, "merge-1", got.Trash.RequestID)
	require.Equal(t, "web:user:7", got.Trash.Actor)

	for err, status := range map[error]int{
		duplicates.ErrDuplicateGroupNotFound:                                                  http.StatusNotFound,
		duplicates.ErrDuplicateGroupAlreadyResolved:                                           http.StatusConflict,
		duplicates.ErrDuplicateKeeperInvalid:                                                  http.StatusBadRequest,
		&trash.Rejection{Reason: trash.ReasonRepositoryOffline, Cause: errors.New("offline")}: http.StatusConflict,
	} {
		result = err
		require.Equal(t, status, api.Post(path, body).Code, err.Error())
	}
	result = nil
	require.Equal(t, http.StatusBadRequest, api.Post(path, map[string]any{"keeper_asset_id": "nope"}).Code)
}

func TestDismiss(t *testing.T) {
	groupID := uuid.New()
	api := newTestAPI(t, fakeService{dismiss: func(requested uuid.UUID, _ *int32) error {
		if requested != groupID {
			return duplicates.ErrDuplicateGroupAlreadyResolved
		}
		return nil
	}})
	response := api.Post("/api/v1/duplicates/groups/" + groupID.String() + "/dismiss")
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"message":"Duplicate group dismissed"}`, response.Body.String())
	require.Equal(t, http.StatusConflict, api.Post("/api/v1/duplicates/groups/"+uuid.NewString()+"/dismiss").Code)
}
