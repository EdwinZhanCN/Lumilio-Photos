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

// NearestQuery is what a nearest-vector read asks for.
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
	// allow = those filters. Assets is for the reads that compare a vector with
	// every one of a known set: set retrieval's exact cutoff, and a picture's
	// place on the map of meaning.
	Assets []id.ID
	// Limit is how many vectors are kept, nearest first.
	Limit int
	// MaxDistance2, when positive, keeps only vectors at or under this squared
	// distance (the set retrieval's cutoff squared).
	MaxDistance2 float64
}

// vec1Params are the query parameters of a Vec1 nearest-neighbour read: k
// vectors, and the share of an ANN index's buckets probed (a flat index
// reads every vector).
func vec1Params(k int) string { return fmt.Sprintf(`{"k":%d,"nprobe":0.15}`, k) }

// Nearest reads the vectors of one space that are nearest the query, with
// their squared distances (vec1_l2_distance over the stored BLOBs), the best
// Limit of them in search.HitLess order. A KNN read (no Assets, no
// MaxDistance2) of a canonical-length query asks search_embeddings_vec for
// its Limit nearest under the space, lifecycle, owner and type: exactly
// when the index is flat, approximately (the probed buckets only) once it is
// ANN. Any other read compares every stored vector of the space whose Asset
// passes the query's filters, exactly. The caller groups the hits by Asset
// with search.GroupHits, after the relational filters of the request. A
// stored vector of another length than the query's is an error: it cannot be
// compared.
func (Embeddings) Nearest(sc owner.Scope, nq NearestQuery) db.Read[[]search.Hit] {
	return func(q db.Query) ([]search.Hit, error) {
		arg, ok := ownerArg(sc)
		if !ok || nq.Limit <= 0 || len(nq.Vector) == 0 || (nq.Assets != nil && len(nq.Assets) == 0) {
			return nil, nil
		}
		if nq.Assets == nil && nq.MaxDistance2 <= 0 && len(nq.Vector) == search.CanonicalDim {
			return nearestIndexed(q, arg, nq)
		}
		return nearestExact(q, arg, nq)
	}
}

// nearestIndexed is the KNN read through search_embeddings_vec. The filters
// are written into the statement only when set, so that Vec1 applies each
// before it picks its k vectors; the joined assets row is checked again.
func nearestIndexed(q db.Query, arg *int64, nq NearestQuery) ([]search.Hit, error) {
	life := nq.Lifecycle
	if life == "" {
		life = search.LifecycleActive
	}
	vector := db.Vector(nq.Vector)
	args := []any{vector, vec1Params(nq.Limit), nq.Space, life}
	where := []string{"v.space_id = ?3", "v.lifecycle_state = ?4", "a.lifecycle_state = ?4"}
	for _, o := range []*int64{arg, ownerFilter(nq.Owner)} {
		if o == nil {
			continue
		}
		args = append(args, *o)
		n := len(args)
		where = append(where, fmt.Sprintf("v.owner_id = ?%d", n), fmt.Sprintf("a.owner_id = ?%d", n))
	}
	if nq.Types != nil {
		args = append(args, db.StringsParam(nq.Types))
		where = append(where, fmt.Sprintf("v.asset_type IN (SELECT value FROM json_each(?%d))", len(args)))
	}
	// sqlc:unsupported vec1 search_embeddings_vec is a Vec1 table-valued function
	rows := q.Rows(`SELECT e.asset_id, e.frame_ts_ms, vec1_l2_distance(e.vector, ?1)
		FROM search_embeddings_vec(?1, ?2) AS v
		JOIN search_embeddings e ON e.id = v.rowid
		JOIN assets a ON a.asset_id = e.asset_id
		WHERE `+strings.Join(where, " AND "), args...)
	defer func() { _ = rows.Close() }()
	var hits []search.Hit
	for rows.Next() {
		var s string
		var ts *int64
		var d float64
		if err := rows.Scan(&s, &ts, &d); err != nil {
			return nil, fmt.Errorf("read nearest search embeddings: %w", err)
		}
		h, err := hitOf(s, ts, d)
		if err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read nearest search embeddings: %w", err)
	}
	return bestHits(hits, nq.Limit), nil
}

// nearestExact compares every stored vector of the space that passes the
// query's filters.
func nearestExact(q db.Query, arg *int64, nq NearestQuery) ([]search.Hit, error) {
	life := nq.Lifecycle
	if life == "" {
		life = search.LifecycleActive
	}
	var types, assets *string
	if nq.Types != nil {
		types = db.StringsParam(nq.Types)
	}
	if nq.Assets != nil {
		assets = db.IDsParam(nq.Assets)
	}
	var cutoff any
	if nq.MaxDistance2 > 0 {
		cutoff = nq.MaxDistance2
	}
	var filterOwner any
	if o := ownerFilter(nq.Owner); o != nil {
		filterOwner = *o
	}
	size := len(nq.Vector) * 4
	// A vector of another length has no distance; it is read so that it is an
	// error, not a silent miss.
	// sqlc:unsupported json_each the type and Asset lists are json_each tables
	rows := q.Rows(`SELECT e.asset_id, e.frame_ts_ms, length(e.vector),
			CASE WHEN length(e.vector) = ?8 THEN vec1_l2_distance(e.vector, ?7) END AS d
		FROM search_embeddings e
		JOIN assets a ON a.asset_id = e.asset_id
		WHERE e.space_id = ?1 AND a.lifecycle_state = ?2
		  AND (?3 IS NULL OR a.owner_id = ?3) AND (?4 IS NULL OR a.owner_id = ?4)
		  AND (?5 IS NULL OR a.type IN (SELECT value FROM json_each(?5)))
		  AND (?6 IS NULL OR e.asset_id IN (SELECT value FROM json_each(?6)))
		  AND (?9 IS NULL OR d IS NULL OR d <= ?9)`,
		nq.Space, life, arg, filterOwner, types, assets, db.Vector(nq.Vector), size, cutoff)
	defer func() { _ = rows.Close() }()
	var kept []search.Hit
	for rows.Next() {
		var s string
		var ts *int64
		var n int
		var d *float64
		if err := rows.Scan(&s, &ts, &n, &d); err != nil {
			return nil, fmt.Errorf("read search embeddings: %w", err)
		}
		if d == nil {
			return nil, fmt.Errorf("search embedding of %s has %d components, the query %d", s, n/4, len(nq.Vector))
		}
		h, err := hitOf(s, ts, *d)
		if err != nil {
			return nil, err
		}
		kept = append(kept, h)
		if len(kept) >= 2*nq.Limit+16 {
			kept = bestHits(kept, nq.Limit)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return bestHits(kept, nq.Limit), nil
}

func ownerFilter(u owner.UserID) *int64 {
	if u <= 0 {
		return nil
	}
	v := int64(u)
	return &v
}

func hitOf(asset string, ts *int64, d float64) (search.Hit, error) {
	a, err := parseID(asset)
	if err != nil {
		return search.Hit{}, err
	}
	h := search.Hit{Asset: a, Distance: d}
	if ts != nil {
		v := int32(*ts)
		h.FrameTs = &v
	}
	return h, nil
}

// bestHits sorts hits in search.HitLess order and keeps the first limit.
func bestHits(hits []search.Hit, limit int) []search.Hit {
	slices.SortFunc(hits, func(a, b search.Hit) int {
		switch {
		case search.HitLess(a, b):
			return -1
		case search.HitLess(b, a):
			return 1
		}
		return 0
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}
