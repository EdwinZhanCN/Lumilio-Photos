package store

import (
	"fmt"
	"slices"
	"strings"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/search"
)

// Embeddings is the only writer of embedding_spaces, embeddings,
// search_embeddings and asset_quality_scores: the vector spaces, the vectors
// stored in them and the aesthetic scores. The semantic vectors of photos (one
// row) and videos (one row per frame) are search_embeddings; the follower
// triggers of this schema keep semantic_vector_index_state's count of them
// (events E1 and E2 of semantic-vector-index).
type Embeddings struct{}

type spaceRow struct {
	ID         int64
	Type       string
	Model      string
	Dimensions int64
	Default    bool
}

func (s spaceRow) space() search.Space {
	return search.Space{ID: s.ID, Model: s.Model, Dimensions: s.Dimensions}
}

// ensureSpace upserts the space of a type, model and size and reads it back.
func ensureSpace(tx db.Tx, typ search.EmbeddingType, model string, dims int64) (spaceRow, error) {
	if err := upsertSpace(tx, upsertSpaceParams{
		EmbeddingType: string(typ), ModelID: model, Dimensions: dims, DistanceMetric: search.DistanceL2, CreatedAt: db.TimeOf(tx.Now()),
	}); err != nil {
		return spaceRow{}, fmt.Errorf("upsert embedding space: %w", err)
	}
	row, err := spaceOf(tx, spaceOfParams{EmbeddingType: string(typ), ModelID: model, Dimensions: dims, DistanceMetric: search.DistanceL2})
	if err != nil {
		return spaceRow{}, fmt.Errorf("read embedding space: %w", err)
	}
	return spaceRow{ID: row.ID, Type: row.EmbeddingType, Model: row.ModelID, Dimensions: row.Dimensions, Default: row.IsDefaultSearch != 0}, nil
}

// promoteOrUseDefault makes the space the default of its type when the type has
// none, else returns the default (legacy: promoteOrUseDefaultSpace).
func promoteOrUseDefault(tx db.Tx, typ search.EmbeddingType, space spaceRow) (spaceRow, error) {
	n, err := promoteSpace(tx, promoteSpaceParams{ID: space.ID, EmbeddingType: string(typ), UpdatedAt: db.TimeOf(tx.Now())})
	if err != nil {
		return spaceRow{}, fmt.Errorf("promote embedding space as default: %w", err)
	}
	if n == 1 {
		space.Default = true
		return space, nil
	}
	row, err := defaultSpace(tx, defaultSpaceParams{EmbeddingType: string(typ)})
	if noRows(err) {
		return space, nil
	}
	if err != nil {
		return spaceRow{}, fmt.Errorf("load default embedding space: %w", err)
	}
	return spaceRow{ID: row.ID, Type: row.EmbeddingType, Model: row.ModelID, Dimensions: row.Dimensions, Default: true}, nil
}

// ResolveSpace is the default space of a type for a query embedding (legacy:
// ResolveDefaultSearchSpace): the space of the model and size is made (it may
// become the type's default when none is), and the type's default must be it,
// else the query cannot be answered: search.ErrSemanticUnavailable.
func (Embeddings) ResolveSpace(typ search.EmbeddingType, model string, dims int) db.Write[search.Space] {
	return func(tx db.Tx) (search.Space, error) {
		if dims <= 0 {
			return search.Space{}, fmt.Errorf("%w: invalid embedding dimensions: %d", search.ErrIncomplete, dims)
		}
		space, err := ensureSpace(tx, typ, model, int64(dims))
		if err != nil {
			return search.Space{}, err
		}
		def, err := promoteOrUseDefault(tx, typ, space)
		if err != nil {
			return search.Space{}, err
		}
		if def.Model != model || def.Dimensions != int64(dims) {
			return search.Space{}, fmt.Errorf("%w: default %s search space is %s/%d, query embedding is %s/%d",
				search.ErrSemanticUnavailable, typ, def.Model, def.Dimensions, model, dims)
		}
		return def.space(), nil
	}
}

// Put stores one computed embedding in the transaction of the pipeline's
// enrich apply (legacy: ApplyEmbeddingTx). A semantic one is brought into the
// canonical space, put in the type's default space (which this model's space
// becomes when the type has none) and replaces every vector of the Asset; any
// other type is one row per Asset, type and model.
func (Embeddings) Put(tx db.Tx, asset id.ID, typ search.EmbeddingType, model string, vector []float32, primary bool) error {
	if asset.IsZero() || strings.TrimSpace(model) == "" || len(vector) == 0 {
		return fmt.Errorf("%w: embedding commit", search.ErrIncomplete)
	}
	if typ == search.EmbeddingSemantic {
		vector = search.CanonicalizeSemantic(vector)
	}
	space, err := ensureSpace(tx, typ, model, int64(len(vector)))
	if err != nil {
		return err
	}
	at := db.TimeOf(tx.Now())
	if typ == search.EmbeddingSemantic {
		space, err = promoteOrUseDefault(tx, typ, space)
		if err != nil {
			return err
		}
		if err := clearSearchEmbeddings(tx, clearSearchEmbeddingsParams{AssetID: asset.String()}); err != nil {
			return fmt.Errorf("clear search embeddings: %w", err)
		}
		if err := insertSearchEmbedding(tx, insertSearchEmbeddingParams{
			AssetID: asset.String(), SpaceID: space.ID, Vector: db.Vector(vector), ModelID: model, CreatedAt: at,
		}); err != nil {
			return fmt.Errorf("insert search embedding: %w", err)
		}
		return nil
	}
	if err := upsertEmbedding(tx, upsertEmbeddingParams{
		AssetID: asset.String(), EmbeddingType: string(typ), EmbeddingModel: model, EmbeddingDimensions: int64(len(vector)),
		SpaceID: space.ID, Vector: db.Vector(vector), IsPrimary: boolInt(primary), CreatedAt: at,
	}); err != nil {
		return fmt.Errorf("upsert embedding: %w", err)
	}
	return nil
}

// PutFrames stores the sampled frames of a video in the transaction of the
// pipeline's enrich apply (legacy: ApplyVideoFrameEmbeddingsTx): every frame
// canonical, in the semantic default space, replacing every vector of the
// Asset.
func (Embeddings) PutFrames(tx db.Tx, asset id.ID, model string, frames []search.Frame) error {
	if asset.IsZero() || strings.TrimSpace(model) == "" {
		return fmt.Errorf("%w: video frame embedding commit", search.ErrIncomplete)
	}
	canonical, err := search.CanonicalFrames(frames)
	if err != nil {
		return err
	}
	space, err := ensureSpace(tx, search.EmbeddingSemantic, model, int64(len(canonical[0].Vector)))
	if err != nil {
		return err
	}
	if space, err = promoteOrUseDefault(tx, search.EmbeddingSemantic, space); err != nil {
		return err
	}
	if err := clearSearchEmbeddings(tx, clearSearchEmbeddingsParams{AssetID: asset.String()}); err != nil {
		return fmt.Errorf("clear video search embeddings: %w", err)
	}
	at := db.TimeOf(tx.Now())
	for _, f := range canonical {
		if err := insertFrameEmbedding(tx, insertFrameEmbeddingParams{
			AssetID: asset.String(), SpaceID: space.ID, FrameTsMs: int64(f.TsMs), Vector: db.Vector(f.Vector), ModelID: model, CreatedAt: at,
		}); err != nil {
			return fmt.Errorf("insert video frame embedding at ts=%d: %w", f.TsMs, err)
		}
	}
	return nil
}

// PutScore stores an aesthetic score (legacy: ApplyAestheticScoreTx); the
// schema refuses one outside 1..10.
func (Embeddings) PutScore(tx db.Tx, asset id.ID, score float32, modelVersion string) error {
	if asset.IsZero() || strings.TrimSpace(modelVersion) == "" {
		return fmt.Errorf("%w: aesthetic score commit", search.ErrIncomplete)
	}
	at := db.TimeOf(tx.Now())
	if err := upsertScore(tx, upsertScoreParams{AssetID: asset.String(), Score: float64(score), ModelVersion: modelVersion, CreatedAt: at}); err != nil {
		return fmt.Errorf("upsert aesthetic score: %w", err)
	}
	return nil
}

// Reset empties the semantic index for a model swap, on the first page of a
// reset rebuild (legacy: DeleteAllSearchEmbeddings and
// ClearDefaultSearchSpaceByType): every search vector goes, row by row so the
// count follows (E11 of semantic-vector-index), and the semantic type has no
// default space.
func (Embeddings) Reset(tx db.Tx) error {
	if err := deleteAllSearchEmbeddings(tx); err != nil {
		return fmt.Errorf("reset semantic index: delete embeddings: %w", err)
	}
	if err := clearDefaultSpace(tx, clearDefaultSpaceParams{EmbeddingType: string(search.EmbeddingSemantic), UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
		return fmt.Errorf("reset semantic index: clear default space: %w", err)
	}
	return nil
}

// Count is the vectors of the search index.
func (Embeddings) Count() db.Read[int64] {
	return func(q db.Query) (int64, error) {
		row, err := searchEmbeddingCount(q)
		return row.Total, err
	}
}

// Default reads the default search space of a type; ok is false when it has
// none.
func (Embeddings) Default(typ search.EmbeddingType) db.Read[*search.Space] {
	return func(q db.Query) (*search.Space, error) {
		row, err := defaultSpace(q, defaultSpaceParams{EmbeddingType: string(typ)})
		if noRows(err) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read default embedding space: %w", err)
		}
		return &search.Space{ID: row.ID, Model: row.ModelID, Dimensions: row.Dimensions}, nil
	}
}

// QueryVector is the stored vector an Asset is searched by.
type QueryVector struct {
	Space  int64
	Model  string
	Vector []float32
}

// Query reads the vector used as a visual-similarity query: the photo's row,
// else the earliest frame of a video (legacy: GetSearchQueryEmbedding). An
// Asset the scope does not see, or with no vector, is
// search.ErrEmbeddingMissing.
func (Embeddings) Query(sc owner.Scope, asset id.ID) db.Read[QueryVector] {
	return func(q db.Query) (QueryVector, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return QueryVector{}, search.ErrEmbeddingMissing
		}
		row, err := queryEmbedding(q, queryEmbeddingParams{AssetID: asset.String(), OwnerID: arg})
		if noRows(err) {
			return QueryVector{}, search.ErrEmbeddingMissing
		}
		if err != nil {
			return QueryVector{}, fmt.Errorf("read search query embedding: %w", err)
		}
		if len(row.Vector) == 0 {
			return QueryVector{}, fmt.Errorf("search query embedding has no vector")
		}
		return QueryVector{Space: row.SpaceID, Model: row.ModelID, Vector: row.Vector}, nil
	}
}

// NearestQuery is what an exact nearest-vector read asks for.
type NearestQuery struct {
	Space  int64
	Vector []float32
	// Lifecycle is the lifecycle state of the Assets; empty is active.
	Lifecycle string
	// Owner restricts to one owner's Assets (the filter's owner), zero for any;
	// the scope restricts further.
	Owner owner.UserID
	// Types restricts to Assets of these types, nil for any.
	Types []string
	// Assets restricts to these Assets, nil for any; an empty non-nil list
	// admits none. KNN retrieval leaves it nil: it reads Limit =
	// search.ExpandedKNN(topK) vectors under the space, lifecycle, owner and
	// type alone and applies the relational filters (album, person, tag,
	// Repository, dates, places) afterwards, through search.GroupHits with
	// allow = those filters (legacy: retrievers.go:56-58,72-102,139-158;
	// DESIGN 15 U6). Assets is only for set retrieval's exact-cutoff path
	// (legacy: setretrieve.go:274-295).
	Assets []id.ID
	// Limit is how many vectors are kept, nearest first; the old request read
	// search.ExpandedKNN(topK) of them.
	Limit int
	// MaxDistance2, when positive, keeps only vectors at or under this squared
	// distance (the set retrieval's cutoff squared).
	MaxDistance2 float64
}

// Nearest reads the vectors of one space that are nearest the query, exactly:
// the squared distance of each (search.L2Squared) over every stored vector of
// the space whose Asset passes the query's own filters and the scope's, the
// best Limit of them in search.HitLess order (legacy: the `nearest` CTE of
// EmbeddingRetriever.Retrieve and retrieveExactWithinCutoff; DESIGN 15 U6).
// The caller groups them by Asset with search.GroupHits, after the relational
// filters of the request. A stored vector of another length than the query's is
// an error: it cannot be compared.
func (Embeddings) Nearest(sc owner.Scope, nq NearestQuery) db.Read[[]search.Hit] {
	return func(q db.Query) ([]search.Hit, error) {
		arg, ok := ownerArg(sc)
		if !ok || nq.Limit <= 0 || len(nq.Vector) == 0 || (nq.Assets != nil && len(nq.Assets) == 0) {
			return nil, nil
		}
		life := nq.Lifecycle
		if life == "" {
			life = search.LifecycleActive
		}
		var filterOwner any
		if nq.Owner > 0 {
			filterOwner = int64(nq.Owner)
		}
		var types, assets *string
		if nq.Types != nil {
			types = db.StringsParam(nq.Types)
		}
		if nq.Assets != nil {
			assets = db.IDsParam(nq.Assets)
		}
		// sqlc:unsupported json_each the type and Asset lists are json_each tables
		rows := q.Rows(`SELECT e.asset_id, e.frame_ts_ms, e.vector FROM search_embeddings e
			JOIN assets a ON a.asset_id = e.asset_id
			WHERE e.space_id = ?1 AND a.lifecycle_state = ?2
			  AND (?3 IS NULL OR a.owner_id = ?3) AND (?4 IS NULL OR a.owner_id = ?4)
			  AND (?5 IS NULL OR a.type IN (SELECT value FROM json_each(?5)))
			  AND (?6 IS NULL OR e.asset_id IN (SELECT value FROM json_each(?6)))`,
			nq.Space, life, arg, filterOwner, types, assets)
		defer func() { _ = rows.Close() }()
		var kept []search.Hit
		trim := func(to int) {
			slices.SortFunc(kept, func(a, b search.Hit) int {
				switch {
				case search.HitLess(a, b):
					return -1
				case search.HitLess(b, a):
					return 1
				}
				return 0
			})
			if len(kept) > to {
				kept = kept[:to]
			}
		}
		for rows.Next() {
			var s string
			var ts *int64
			var vec db.Vector
			if err := rows.Scan(&s, &ts, &vec); err != nil {
				return nil, fmt.Errorf("read search embeddings: %w", err)
			}
			if len(vec) != len(nq.Vector) {
				return nil, fmt.Errorf("search embedding of %s has %d components, the query %d", s, len(vec), len(nq.Vector))
			}
			d := search.L2Squared(vec, nq.Vector)
			if nq.MaxDistance2 > 0 && d > nq.MaxDistance2 {
				continue
			}
			a, err := parseID(s)
			if err != nil {
				return nil, err
			}
			h := search.Hit{Asset: a, Distance: d}
			if ts != nil {
				v := int32(*ts)
				h.FrameTs = &v
			}
			kept = append(kept, h)
			if len(kept) >= 2*nq.Limit+16 {
				trim(nq.Limit)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		trim(nq.Limit)
		return kept, nil
	}
}
