package ops

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/blevesearch/bleve/v2"
	"github.com/blevesearch/bleve/v2/analysis/analyzer/custom"
	"github.com/blevesearch/bleve/v2/analysis/lang/cjk"
	"github.com/blevesearch/bleve/v2/analysis/lang/en"
	"github.com/blevesearch/bleve/v2/analysis/token/lowercase"
	"github.com/blevesearch/bleve/v2/analysis/tokenizer/unicode"
	"github.com/blevesearch/bleve/v2/mapping"
	"github.com/blevesearch/bleve/v2/search/query"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/statefs"
)

// The OCR text index is a Bleve index outside the catalog (DESIGN 6.1,
// amendment 006): the generation opens it at step 7.2 and closes it at
// shutdown, and a closed handle refuses every call. Its path, mapping and
// queries are the old server's (legacy: search/bleveocr), so an index the old
// server left is opened as it is.

const (
	// IndexDirectory is the index's directory name (legacy: bleveocr
	// indexDirectoryName).
	IndexDirectory = "ocr-v1"
	// MappingVersion is the mapping the index is built with; an index of
	// another is rebuilt.
	MappingVersion = "2"
	zhAnalyzerName = "lumilio_zh"
	zhBigramName   = "lumilio_cjk_bigram"
	// ocrPage is the page of one index search (legacy: bleveOCRPageSize).
	ocrPage = 256
)

var mappingVersionKey = []byte("lumilio.ocr.mapping_version")

// ErrClosed is a call on a closed index (legacy: bleveocr.ErrClosed).
var ErrClosed = errors.New("OCR Bleve index is closed")

// IndexPath is the index's directory beside the catalog file. TODO(port): the
// old path (bleveocr.PathForDatabase), kept so an existing index is reused;
// DESIGN names no state path for it.
func IndexPath(databasePath string) string {
	return filepath.Join(filepath.Dir(databasePath), "indexes", "bleve", IndexDirectory)
}

// Index is the generation's handle of the OCR index. Its zero value is closed.
// Bleve serializes its own batches and searches and refuses them once closed,
// so the handle needs no lock of its own: Close takes the index out first.
type Index struct {
	path string
	h    atomic.Pointer[bleve.Index]
}

// newMapping is the index mapping (legacy: bleveocr.NewMapping).
func newMapping() (*mapping.IndexMappingImpl, error) {
	m := bleve.NewIndexMapping()
	m.IndexDynamic, m.StoreDynamic, m.DocValuesDynamic = false, false, false
	if err := m.AddCustomTokenFilter(zhBigramName, map[string]any{"type": cjk.BigramName, "output_unigram": false}); err != nil {
		return nil, fmt.Errorf("register OCR CJK bigram filter: %w", err)
	}
	if err := m.AddCustomAnalyzer(zhAnalyzerName, map[string]any{
		"type": custom.Name, "tokenizer": unicode.Name,
		"token_filters": []string{cjk.WidthName, zhBigramName, lowercase.Name},
	}); err != nil {
		return nil, fmt.Errorf("register OCR Chinese analyzer: %w", err)
	}
	doc := bleve.NewDocumentStaticMapping()
	doc.AddFieldMappingsAt("asset_id", keywordField())
	doc.AddFieldMappingsAt("text_en", textField(en.AnalyzerName))
	doc.AddFieldMappingsAt("text_zh", textField(zhAnalyzerName))
	doc.AddFieldMappingsAt("owner_id", numericField())
	doc.AddFieldMappingsAt("repository_id", keywordField())
	doc.AddFieldMappingsAt("asset_type", keywordField())
	doc.AddFieldMappingsAt("lifecycle_state", keywordField())
	doc.AddFieldMappingsAt("revision", numericField())
	m.DefaultMapping = doc
	return m, nil
}

func textField(analyzer string) *mapping.FieldMapping {
	f := bleve.NewTextFieldMapping()
	f.Analyzer = analyzer
	f.Store, f.IncludeTermVectors, f.IncludeInAll, f.DocValues = false, false, false, false
	return f
}

func keywordField() *mapping.FieldMapping {
	f := bleve.NewKeywordFieldMapping()
	f.Store, f.IncludeTermVectors, f.IncludeInAll, f.DocValues = false, false, false, false
	return f
}

func numericField() *mapping.FieldMapping {
	f := bleve.NewNumericFieldMapping()
	f.Store, f.IncludeInAll, f.DocValues = false, false, false
	return f
}

// indexDoc is the stored form of a document (legacy: bleveocr.OCRDocument).
type indexDoc struct {
	AssetID        string `json:"asset_id"`
	TextEN         string `json:"text_en"`
	TextZH         string `json:"text_zh"`
	OwnerID        int32  `json:"owner_id"`
	RepositoryID   string `json:"repository_id"`
	AssetType      string `json:"asset_type"`
	LifecycleState string `json:"lifecycle_state"`
	Revision       int64  `json:"revision"`
}

func docOf(d search.OCRDocument) indexDoc {
	return indexDoc{
		AssetID: d.Asset.String(), TextEN: d.TextEN, TextZH: d.TextZH, OwnerID: int32(d.Owner), RepositoryID: d.Repository,
		AssetType: d.AssetType, LifecycleState: d.LifecycleState, Revision: d.Revision,
	}
}

// openHealthy opens the index at path and checks it is whole and of the
// mapping (legacy: bleveocr.openHealthy).
func openHealthy(path string) (bleve.Index, error) {
	raw, err := bleve.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open index: %w", err)
	}
	fail := func(cause error) (bleve.Index, error) {
		if cerr := raw.Close(); cerr != nil {
			return nil, fmt.Errorf("%w; close index: %w", cause, cerr)
		}
		return nil, cause
	}
	version, err := raw.GetInternal(mappingVersionKey)
	if err != nil {
		return fail(fmt.Errorf("read mapping version: %w", err))
	}
	if string(version) != MappingVersion {
		return fail(fmt.Errorf("mapping version = %q, want %q", string(version), MappingVersion))
	}
	if _, err := raw.DocCount(); err != nil {
		return fail(fmt.Errorf("read document count: %w", err))
	}
	if _, err := raw.Fields(); err != nil {
		return fail(fmt.Errorf("read fields: %w", err))
	}
	return raw, nil
}

// Builder is a new index being filled by a rebuild, in a directory of its own
// beside the live one.
type Builder struct {
	raw  bleve.Index
	tmp  string
	path string
}

// rebuildDir is the directory a rebuild fills before it replaces the index.
// TODO(port): the old rebuild made a fresh MkdirTemp name per run; one fixed
// name, removed first, leaves no directory of an interrupted rebuild behind.
func rebuildDir(path string) string {
	return filepath.Join(filepath.Dir(path), ".ocr-v1-rebuild")
}

// newBuilder starts a rebuild of the index at path (legacy:
// bleveocr.rebuild's first half).
func newBuilder(path string) (*Builder, error) {
	parent := filepath.Dir(path)
	if err := statefs.PrivateDir(parent); err != nil {
		return nil, fmt.Errorf("create OCR Bleve parent: %w", err)
	}
	tmp := rebuildDir(path)
	if err := statefs.RemoveTree(tmp); err != nil {
		return nil, fmt.Errorf("clear OCR Bleve rebuild directory: %w", err)
	}
	if err := statefs.PrivateDir(tmp); err != nil {
		return nil, fmt.Errorf("create OCR Bleve rebuild directory: %w", err)
	}
	m, err := newMapping()
	if err != nil {
		return nil, err
	}
	raw, err := bleve.New(filepath.Join(tmp, IndexDirectory), m)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("create OCR Bleve rebuild index: %w", err), statefs.RemoveTree(tmp))
	}
	return &Builder{raw: raw, tmp: tmp, path: path}, nil
}

// Add indexes the documents of a batch that have searchable text.
func (b *Builder) Add(sources []search.OCRSource) error {
	batch := b.raw.NewBatch()
	for _, s := range sources {
		d := search.BuildDocument(s)
		if !d.HasSearchableText() {
			continue
		}
		if err := batch.Index(d.Asset.String(), docOf(d)); err != nil {
			return fmt.Errorf("map OCR rebuild document %s: %w", d.Asset, err)
		}
	}
	if batch.Size() == 0 {
		return nil
	}
	if err := b.raw.Batch(batch); err != nil {
		return fmt.Errorf("write OCR rebuild batch: %w", err)
	}
	return nil
}

// Abort drops the rebuild.
func (b *Builder) Abort() error {
	return errors.Join(b.raw.Close(), statefs.RemoveTree(b.tmp))
}

// Install marks the rebuilt index with the mapping version, replaces the index
// at the path with it and opens it (legacy: bleveocr.rebuild's second half).
func (b *Builder) Install() (bleve.Index, error) {
	if err := b.raw.SetInternal(mappingVersionKey, []byte(MappingVersion)); err != nil {
		return nil, errors.Join(fmt.Errorf("write OCR mapping version: %w", err), b.Abort())
	}
	if err := b.raw.Close(); err != nil {
		return nil, errors.Join(fmt.Errorf("close rebuilt OCR Bleve index: %w", err), statefs.RemoveTree(b.tmp))
	}
	if filepath.Base(b.path) != IndexDirectory || filepath.Base(filepath.Dir(b.path)) != "bleve" {
		return nil, fmt.Errorf("refuse to remove unexpected OCR index path %q", b.path)
	}
	if err := statefs.RemoveTree(b.path); err != nil {
		return nil, fmt.Errorf("remove old OCR Bleve index: %w", err)
	}
	if err := statefs.Rename(filepath.Join(b.tmp, IndexDirectory), b.path); err != nil {
		return nil, fmt.Errorf("install rebuilt OCR Bleve index: %w", err)
	}
	if err := statefs.RemoveTree(b.tmp); err != nil {
		return nil, fmt.Errorf("remove OCR Bleve rebuild directory: %w", err)
	}
	raw, err := openHealthy(b.path)
	if err != nil {
		return nil, fmt.Errorf("verify rebuilt OCR Bleve index: %w", err)
	}
	return raw, nil
}

// set makes raw the open index of the handle; a handle that holds one already
// refuses.
func (x *Index) set(path string, raw bleve.Index) error {
	x.path = path
	if !x.h.CompareAndSwap(nil, &raw) {
		return errors.Join(errors.New("OCR Bleve index is already open"), raw.Close())
	}
	return nil
}

// Close closes the index; later calls are refused with ErrClosed. Closing a
// closed handle is nothing.
func (x *Index) Close() error {
	p := x.h.Swap(nil)
	if p == nil {
		return nil
	}
	if err := (*p).Close(); err != nil {
		return fmt.Errorf("close OCR Bleve index: %w", err)
	}
	return nil
}

func (x *Index) raw() (bleve.Index, error) {
	p := x.h.Load()
	if p == nil {
		return nil, ErrClosed
	}
	return *p, nil
}

// Mutation is one Asset's change of the index: its document, or nil to remove
// it (legacy: bleveocr.Mutation).
type Mutation struct {
	Asset    id.ID
	Document *search.OCRDocument
}

// Apply writes the mutations in one batch: a document without searchable
// text removes the Asset's (legacy: Index.Apply).
func (x *Index) Apply(ms []Mutation) error {
	if len(ms) == 0 {
		return nil
	}
	raw, err := x.raw()
	if err != nil {
		return err
	}
	batch := raw.NewBatch()
	for _, m := range ms {
		if m.Asset.IsZero() {
			continue
		}
		if m.Document == nil || !m.Document.HasSearchableText() {
			batch.Delete(m.Asset.String())
			continue
		}
		if err := batch.Index(m.Asset.String(), docOf(*m.Document)); err != nil {
			return fmt.Errorf("map OCR document %s: %w", m.Asset, err)
		}
	}
	if batch.Size() == 0 {
		return nil
	}
	if err := raw.Batch(batch); err != nil {
		if errors.Is(err, bleve.ErrorIndexClosed) {
			return ErrClosed
		}
		return fmt.Errorf("apply OCR Bleve batch: %w", err)
	}
	return nil
}

// QueryMode is strict (every token) or relaxed (any token).
type QueryMode uint8

const (
	QueryStrict QueryMode = iota
	QueryRelaxed
)

// Filters are the index's own filters (legacy: bleveocr.BasicFilters).
type Filters struct {
	Owner      *int32
	Repository *string
	AssetType  *string
	AssetTypes []string
	// Lifecycle is the lifecycle state; empty is active.
	Lifecycle string
}

// Hit is one matching Asset and its score.
type Hit struct {
	Asset id.ID
	Score float64
}

// Page is one page of a search and the total of matches.
type Page struct {
	Hits  []Hit
	Total uint64
}

// SearchPage reads one page of the matches of a query (legacy:
// Index.SearchPage). A query with no token either analyzer keeps matches
// nothing.
func (x *Index) SearchPage(raw string, f Filters, mode QueryMode, from, size int) (Page, error) {
	if from < 0 {
		from = 0
	}
	if size <= 0 {
		return Page{Hits: []Hit{}}, nil
	}
	ix, err := x.raw()
	if err != nil {
		return Page{}, err
	}
	q, ok := buildQuery(ix.Mapping(), raw, f, mode)
	if !ok {
		return Page{Hits: []Hit{}}, nil
	}
	res, err := ix.Search(bleve.NewSearchRequestOptions(q, size, from, false))
	if err != nil {
		if errors.Is(err, bleve.ErrorIndexClosed) {
			return Page{}, ErrClosed
		}
		return Page{}, fmt.Errorf("search OCR Bleve index: %w", err)
	}
	page := Page{Hits: make([]Hit, 0, len(res.Hits)), Total: res.Total}
	for _, h := range res.Hits {
		a, err := id.Parse(h.ID)
		if err != nil {
			return Page{}, fmt.Errorf("parse OCR Bleve asset id %q: %w", h.ID, err)
		}
		page.Hits = append(page.Hits, Hit{Asset: a, Score: h.Score})
	}
	return page, nil
}

// Admit is the relational post-filter of one page of hits: the Assets of the
// page it lets through.
type Admit func(assets []id.ID) (map[id.ID]bool, error)

// Matches is the matches of a query that admit lets through, the strict
// matches first and then the relaxed ones, each Asset once, at most limit of
// them: page after page of the index until limit pass (legacy:
// BleveOCRRetriever.Retrieve and filterCandidates, search/retrievers.go:281-341).
// A nil admit lets every match through.
func (x *Index) Matches(raw string, f Filters, limit int, admit Admit) ([]search.Candidate, error) {
	out := make([]search.Candidate, 0)
	if limit <= 0 || strings.TrimSpace(raw) == "" {
		return out, nil
	}
	seen := map[id.ID]bool{}
	for _, mode := range []QueryMode{QueryStrict, QueryRelaxed} {
		for from := 0; len(out) < limit; {
			page, err := x.SearchPage(raw, f, mode, from, ocrPage)
			if err != nil {
				return nil, err
			}
			if len(page.Hits) == 0 {
				break
			}
			fresh := make([]Hit, 0, len(page.Hits))
			for _, h := range page.Hits {
				if !seen[h.Asset] {
					seen[h.Asset] = true
					fresh = append(fresh, h)
				}
			}
			var allowed map[id.ID]bool
			if admit != nil && len(fresh) > 0 {
				ids := make([]id.ID, len(fresh))
				for i, h := range fresh {
					ids[i] = h.Asset
				}
				if allowed, err = admit(ids); err != nil {
					return nil, fmt.Errorf("post-filter OCR matches: %w", err)
				}
			}
			for _, h := range fresh {
				if len(out) >= limit {
					break
				}
				if admit != nil && !allowed[h.Asset] {
					continue
				}
				out = append(out, search.Candidate{Asset: h.Asset, Source: search.SourceOCR, Rank: len(out) + 1, RawScore: h.Score})
			}
			from += len(page.Hits)
			if uint64(from) >= page.Total {
				break
			}
		}
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// buildQuery is the old query (legacy: bleveocr.buildQuery): the text of each
// script that analyzes to a token, matched strictly or loosely, and the
// filters.
func buildQuery(m mapping.IndexMapping, raw string, f Filters, mode QueryMode) (query.Query, bool) {
	textEN, textZH := search.SplitQuery(raw)
	textEN = analyzed(m, "text_en", textEN)
	textZH = analyzed(m, "text_zh", textZH)
	must := make([]query.Query, 0, 7)
	if textZH != "" {
		must = append(must, languageQuery(textZH, "text_zh", mode))
	}
	if textEN != "" {
		must = append(must, languageQuery(textEN, "text_en", mode))
	}
	if len(must) == 0 {
		return bleve.NewMatchNoneQuery(), false
	}
	life := strings.TrimSpace(f.Lifecycle)
	if life == "" {
		life = search.LifecycleActive
	}
	must = append(must, termQuery("lifecycle_state", life))
	if f.Owner != nil {
		v := float64(*f.Owner)
		inclusive := true
		oq := bleve.NewNumericRangeInclusiveQuery(&v, &v, &inclusive, &inclusive)
		oq.SetField("owner_id")
		must = append(must, oq)
	}
	if f.Repository != nil {
		must = append(must, termQuery("repository_id", strings.TrimSpace(*f.Repository)))
	}
	if f.AssetType != nil {
		must = append(must, termQuery("asset_type", strings.TrimSpace(*f.AssetType)))
	}
	if len(f.AssetTypes) > 0 {
		types := make([]query.Query, 0, len(f.AssetTypes))
		for _, t := range f.AssetTypes {
			if t = strings.TrimSpace(t); t != "" {
				types = append(types, termQuery("asset_type", t))
			}
		}
		if len(types) > 0 {
			must = append(must, bleve.NewDisjunctionQuery(types...))
		}
	}
	return bleve.NewConjunctionQuery(must...), true
}

func analyzed(m mapping.IndexMapping, field, text string) string {
	if text == "" {
		return ""
	}
	a := m.AnalyzerNamed(m.AnalyzerNameForPath(field))
	if a == nil || len(a.Analyze([]byte(text))) == 0 {
		return ""
	}
	return text
}

func languageQuery(text, field string, mode QueryMode) query.Query {
	q := bleve.NewMatchQuery(text)
	q.SetField(field)
	if mode == QueryStrict {
		q.SetOperator(query.MatchQueryOperatorAnd)
	} else {
		q.SetOperator(query.MatchQueryOperatorOr)
	}
	return q
}

func termQuery(field, value string) query.Query {
	q := bleve.NewTermQuery(value)
	q.SetField(field)
	return q
}
