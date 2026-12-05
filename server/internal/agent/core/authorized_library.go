package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"server/internal/agent/facets"
	"server/internal/agent/ref"
	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/event"
	"server/internal/search"

	"github.com/google/uuid"
)

// AuthorizedLibraryFactory is the only construction boundary for Agent
// data-plane access. Every request receives a library permanently bound to a
// non-optional owner id; tools never receive bare *repo.Queries.
type AuthorizedLibraryFactory struct {
	queries *repo.Queries
	search  RetrieverSearch
	reader  *catalogtx.Reader
}

// NewAuthorizedLibraryFactory binds libraries to queries and search; reader,
// the catalog's query-only reader, resolves Events and may be nil where no
// tool reads Events.
func NewAuthorizedLibraryFactory(queries *repo.Queries, search RetrieverSearch, reader *catalogtx.Reader) *AuthorizedLibraryFactory {
	return &AuthorizedLibraryFactory{queries: queries, search: search, reader: reader}
}

func (f *AuthorizedLibraryFactory) ForUser(userID int32) *AuthorizedLibrary {
	var resolver *event.Resolver
	if f.reader != nil {
		resolver = event.NewResolver(f.reader)
	}
	return &AuthorizedLibrary{userID: userID, queries: f.queries, search: f.search, resolver: resolver}
}

func (f *AuthorizedLibraryFactory) AuthorizeAssetIDs(ctx context.Context, userID int32, ids []uuid.UUID) ([]uuid.UUID, error) {
	return f.ForUser(userID).AuthorizeAssetIDs(ctx, userID, ids)
}

// AuthorizedLibrary is a user-bound facade over every read path used by the
// Agent, ref hydration, injection, and live-pin replay.
type AuthorizedLibrary struct {
	userID   int32
	queries  *repo.Queries
	search   RetrieverSearch
	resolver *event.Resolver
}

func (l *AuthorizedLibrary) UserID() int32 { return l.userID }

func uuidSet(ids []uuid.UUID) map[uuid.UUID]struct{} {
	out := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out
}

// AuthorizeAssetIDs is the membership assertion used by RefStore.Create and
// every ref consumer. It preserves input order and rejects the whole set if
// any member is missing, deleted, or owned by another user.
func (l *AuthorizedLibrary) AuthorizeAssetIDs(ctx context.Context, userID int32, ids []uuid.UUID) ([]uuid.UUID, error) {
	if userID != l.userID {
		return nil, sql.ErrNoRows
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := l.queries.GetAuthorizedAssetIDs(ctx, repo.GetAuthorizedAssetIDsParams{
		AssetIds: dbtypes.UUIDsJSONParam(ids),
		OwnerID:  &l.userID,
	})
	if err != nil {
		return nil, err
	}
	allowed := uuidSet(rows)
	if len(allowed) != len(ids) {
		return nil, sql.ErrNoRows
	}
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		if _, ok := allowed[id]; !ok {
			return nil, sql.ErrNoRows
		}
		out[i] = id
	}
	return out, nil
}

// FilterAssetIDs materializes the media-item refs matching the filter and
// returns one primary asset ID per logical media item (capture time desc).
func (l *AuthorizedLibrary) FilterAssetIDs(ctx context.Context, filter AssetFilter) ([]uuid.UUID, error) {
	if filter.AlbumID != nil {
		if _, err := l.Album(ctx, *filter.AlbumID); err != nil {
			return nil, sql.ErrNoRows
		}
	}
	rows, err := l.queries.GetMediaItemRefsUnified(ctx, mediaItemRefsParams(filter, &l.userID))
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.PrimaryAssetID
	}
	return ids, nil
}

func (l *AuthorizedLibrary) EventAssetIDs(ctx context.Context, eventID string, limit int64) ([]uuid.UUID, error) {
	if l.resolver == nil {
		return nil, errors.New("Event resolver unavailable")
	}
	assets, _, err := l.resolver.OrderedAssets(ctx, l.userID, eventID, int(limit))
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(assets))
	for _, asset := range assets {
		id, err := uuid.Parse(asset.AssetID)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (l *AuthorizedLibrary) LookupEvents(ctx context.Context, query *string, limit int64) ([]EventMatch, error) {
	rows, err := l.queries.AgentLookupEvents(ctx, repo.AgentLookupEventsParams{
		OwnerID: l.userID, TitleQuery: query, Limit: limit,
	})
	return toEventMatches(rows), err
}

func (l *AuthorizedLibrary) SearchSemantic(ctx context.Context, query string, strictness search.SetStrictness, maxResults int) ([]uuid.UUID, search.SetMeta, error) {
	if l.search == nil {
		return nil, search.SetMeta{}, errors.New("search unavailable")
	}
	return l.search.SearchAssetIDsSemanticForOwner(ctx, l.userID, query, strictness, maxResults)
}

func (l *AuthorizedLibrary) SearchOCR(ctx context.Context, query string, maxResults int) ([]uuid.UUID, error) {
	if l.search == nil {
		return nil, errors.New("search unavailable")
	}
	return l.search.SearchAssetIDsOCRForOwner(ctx, l.userID, query, maxResults)
}

func (l *AuthorizedLibrary) SearchPeople(ctx context.Context, personIDs []int32, limit int32) ([]uuid.UUID, error) {
	return l.queries.GetAssetIDsByPersonIDs(ctx, repo.GetAssetIDsByPersonIDsParams{
		UserID: &l.userID, PersonIds: dbtypes.IntegersJSONParam(personIDs), Limit: int64(limit),
	})
}

func (l *AuthorizedLibrary) LookupPeople(ctx context.Context, query *string, limit int32) ([]PersonMatch, error) {
	rows, err := l.queries.AgentLookupPeople(ctx, repo.AgentLookupPeopleParams{
		UserID: &l.userID, NameQuery: query, Limit: int64(limit),
	})
	return toPersonMatches(rows), err
}

func (l *AuthorizedLibrary) LookupAlbums(ctx context.Context, query *string, limit int32) ([]AlbumMatch, error) {
	rows, err := l.queries.AgentLookupAlbums(ctx, repo.AgentLookupAlbumsParams{
		UserID: &l.userID, TitleQuery: query, Limit: int64(limit),
	})
	return toAlbumMatches(rows), err
}

func (l *AuthorizedLibrary) Album(ctx context.Context, albumID int32) (Album, error) {
	album, err := l.queries.GetAlbumByID(ctx, albumID)
	if err != nil || album.UserID != l.userID {
		return Album{}, sql.ErrNoRows
	}
	return toAlbum(album), nil
}

func (l *AuthorizedLibrary) Person(ctx context.Context, personID int32) (Person, error) {
	row, err := l.queries.GetPersonByIDScoped(ctx, repo.GetPersonByIDScopedParams{
		ClusterID: personID,
		OwnerID:   &l.userID,
	})
	if err != nil {
		return Person{}, err
	}
	return toPerson(row), nil
}

// Assets reads the Assets of ids, all of which the owner must hold; the
// order is not ids' order.
func (l *AuthorizedLibrary) Assets(ctx context.Context, ids []uuid.UUID) ([]Asset, error) {
	if _, err := l.AuthorizeAssetIDs(ctx, l.userID, ids); err != nil {
		return nil, err
	}
	rows, err := l.queries.GetAssetsByIDsForOwner(ctx, repo.GetAssetsByIDsForOwnerParams{
		AssetIds: dbtypes.UUIDsJSONParam(ids), OwnerID: &l.userID,
	})
	return toAssets(rows), err
}

func (l *AuthorizedLibrary) BuildFacets(ctx context.Context, r *ref.Ref) (*ref.FacetSummary, error) {
	if _, err := l.AuthorizeAssetIDs(ctx, l.userID, r.AssetIDs); err != nil {
		return nil, err
	}
	return facets.Build(ctx, l.queries, r)
}

func (l *AuthorizedLibrary) AestheticScores(ctx context.Context, ids []uuid.UUID) ([]AestheticScore, error) {
	rows, err := l.queries.AgentAssetAestheticScores(ctx, repo.AgentAssetAestheticScoresParams{
		AssetIds: dbtypes.UUIDsJSONParam(ids), UserID: &l.userID,
	})
	return toAestheticScores(rows), err
}

func (l *AuthorizedLibrary) InspectAssets(ctx context.Context, ids []uuid.UUID) ([]AssetInspection, error) {
	rows, err := l.queries.AgentInspectAssets(ctx, repo.AgentInspectAssetsParams{
		AssetIds: dbtypes.UUIDsJSONParam(ids), UserID: &l.userID,
	})
	return toAssetInspections(rows), err
}

func (l *AuthorizedLibrary) ReadOCRDocuments(ctx context.Context, ids []uuid.UUID) ([]OCRText, error) {
	rows, err := l.queries.AgentReadOCRDocuments(ctx, repo.AgentReadOCRDocumentsParams{
		AssetIds: dbtypes.UUIDsJSONParam(ids), UserID: &l.userID,
	})
	return toOCRTexts(rows), err
}

func (l *AuthorizedLibrary) PeekAssets(ctx context.Context, ids []uuid.UUID) ([]AssetPeek, error) {
	rows, err := l.queries.AgentPeekAssets(ctx, repo.AgentPeekAssetsParams{
		AssetIds: dbtypes.UUIDsJSONParam(ids), UserID: &l.userID,
	})
	return toAssetPeeks(rows), err
}

func (l *AuthorizedLibrary) RankByTime(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return l.queries.AgentRankAssetIDsByTime(ctx, repo.AgentRankAssetIDsByTimeParams{
		AssetIds: dbtypes.UUIDsJSONParam(ids), UserID: &l.userID,
	})
}

func (l *AuthorizedLibrary) RankByQuality(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return l.queries.RankAssetIDsByQuality(ctx, repo.RankAssetIDsByQualityParams{
		AssetIds: dbtypes.UUIDsJSONParam(ids), UserID: &l.userID,
	})
}

func (l *AuthorizedLibrary) CapturedTimes(ctx context.Context, ids []uuid.UUID) ([]dbtypes.Timestamp, error) {
	return l.queries.AgentCapturedTimes(ctx, repo.AgentCapturedTimesParams{
		AssetIds: dbtypes.UUIDsJSONParam(ids), UserID: &l.userID,
	})
}

func (l *AuthorizedLibrary) PHashEmbeddings(ctx context.Context, ids []uuid.UUID) ([]PHashEmbedding, error) {
	authorized, err := l.AuthorizeAssetIDs(ctx, l.userID, ids)
	if err != nil {
		return nil, err
	}
	rows, err := l.queries.GetPHashEmbeddingsByAssetIDs(ctx, authorized)
	return toPHashEmbeddings(rows), err
}

func (l *AuthorizedLibrary) String() string {
	return fmt.Sprintf("authorized-library(user=%d)", l.userID)
}
