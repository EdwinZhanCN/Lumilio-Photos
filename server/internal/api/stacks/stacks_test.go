package stacks

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"

	"server/internal/api/httpx"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/catalog/repo"
	"server/internal/stacks"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakeAssets owns every Asset in owners; any other is missing.
type fakeAssets struct {
	assets.Service
	owners map[uuid.UUID]*int32
}

func (f fakeAssets) GetAsset(_ context.Context, id uuid.UUID) (*repo.Asset, error) {
	return f.GetAssetAny(context.Background(), id)
}

func (f fakeAssets) GetAssetAny(_ context.Context, id uuid.UUID) (*repo.Asset, error) {
	owner, ok := f.owners[id]
	if !ok {
		return nil, sql.ErrNoRows
	}
	return &repo.Asset{AssetID: id, OwnerID: owner}, nil
}

type fakeStacks struct {
	stacks.Service
	stack   *stacks.StackInfo
	created []uuid.UUID
	removed []uuid.UUID
	err     error
}

func (f *fakeStacks) GetStackByAssetAny(context.Context, uuid.UUID, *int32) (*stacks.StackInfo, error) {
	if f.stack == nil {
		return nil, stacks.ErrStackNotFound
	}
	return f.stack, nil
}

func (f *fakeStacks) CreateManualStack(_ context.Context, ids []uuid.UUID) (*stacks.StackInfo, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.created = ids
	return f.stack, nil
}

func (f *fakeStacks) RemoveFromStack(_ context.Context, id uuid.UUID) error {
	f.removed = append(f.removed, id)
	return nil
}

func (f *fakeStacks) AutoDetectStacks(context.Context, uuid.UUID) (int, error) { return 3, nil }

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

func owner(id int32) *int32 { return &id }

func TestStackReadChecksTheAssetOwner(t *testing.T) {
	mine, theirs, unowned := uuid.New(), uuid.New(), uuid.New()
	stack := &stacks.StackInfo{StackID: uuid.New(), Kind: "burst", MemberCount: 1,
		Members: []stacks.StackMemberInfo{{MediaItemID: uuid.New(), AssetID: mine}}}
	api := newTestAPI(t, Deps{
		Stacks: &fakeStacks{stack: stack},
		Assets: fakeAssets{owners: map[uuid.UUID]*int32{mine: owner(7), theirs: owner(8), unowned: nil}},
	})

	response := api.Get("/api/v1/assets/"+mine.String()+"/stack", "Authorization: Bearer x")
	require.Equal(t, http.StatusOK, response.Code)
	var body StackByAssetResponseDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, mine.String(), body.AssetID)
	require.Equal(t, stack.StackID.String(), body.Stack.StackID)
	require.Equal(t, mine.String(), body.Stack.Members[0].PrimaryAssetID)

	require.Equal(t, http.StatusOK, api.Get("/api/v1/assets/"+unowned.String()+"/stack").Code)
	require.Equal(t, http.StatusUnauthorized, api.Get("/api/v1/assets/"+mine.String()+"/stack").Code)
	require.Equal(t, http.StatusForbidden, api.Get("/api/v1/assets/"+theirs.String()+"/stack", "Authorization: Bearer x").Code)
	require.Equal(t, http.StatusOK, api.Get("/api/v1/assets/"+theirs.String()+"/stack", "Authorization: admin").Code)
	require.Equal(t, http.StatusNotFound, api.Get("/api/v1/assets/"+uuid.NewString()+"/stack").Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/not-a-uuid/stack").Code)

	api = newTestAPI(t, Deps{Stacks: &fakeStacks{}, Assets: fakeAssets{owners: map[uuid.UUID]*int32{mine: owner(7)}}})
	require.Equal(t, http.StatusNotFound, api.Get("/api/v1/assets/"+mine.String()+"/stack", "Authorization: Bearer x").Code)
}

func TestCreateManualStack(t *testing.T) {
	first, second, foreign := uuid.New(), uuid.New(), uuid.New()
	stack := &stacks.StackInfo{StackID: uuid.New(), Kind: "manual", MemberCount: 2}
	fake := &fakeStacks{stack: stack}
	api := newTestAPI(t, Deps{
		Stacks: fake,
		Assets: fakeAssets{owners: map[uuid.UUID]*int32{first: owner(7), second: owner(7), foreign: owner(8)}},
	})

	response := api.Post("/api/v1/assets/stacks", "Authorization: Bearer x", map[string]any{"asset_ids": []string{first.String(), second.String()}})
	require.Equal(t, http.StatusCreated, response.Code)
	var body StackDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, stack.StackID.String(), body.StackID)
	require.Equal(t, []StackMemberDTO{}, body.Members)
	require.Equal(t, []uuid.UUID{first, second}, fake.created)

	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/stacks", "Authorization: Bearer x", map[string]any{"asset_ids": []string{first.String()}}).Code)
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/stacks", "Authorization: Bearer x", map[string]any{"asset_ids": []string{first.String(), "nope"}}).Code)
	require.Equal(t, http.StatusForbidden, api.Post("/api/v1/assets/stacks", "Authorization: Bearer x", map[string]any{"asset_ids": []string{first.String(), foreign.String()}}).Code)

	fake.err = stacks.ErrAssetAlreadyStacked
	require.Equal(t, http.StatusConflict, api.Post("/api/v1/assets/stacks", "Authorization: Bearer x", map[string]any{"asset_ids": []string{first.String(), second.String()}}).Code)
}

func TestUnstackAndDetect(t *testing.T) {
	mine := uuid.New()
	fake := &fakeStacks{}
	api := newTestAPI(t, Deps{Stacks: fake, Assets: fakeAssets{owners: map[uuid.UUID]*int32{mine: owner(7)}}})

	response := api.Delete("/api/v1/assets/"+mine.String()+"/stack", "Authorization: Bearer x")
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"message":"Asset removed from stack"}`, response.Body.String())
	require.Equal(t, []uuid.UUID{mine}, fake.removed)

	repositoryID := uuid.New()
	response = api.Post("/api/v1/repositories/"+repositoryID.String()+"/stacks/detect", "Authorization: admin")
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"repository_id":"`+repositoryID.String()+`","stacks_created":3}`, response.Body.String())
}
