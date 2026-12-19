package search

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// BoxPoint is one vertex of the polygon around a recognized text region.
type BoxPoint struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Box is the polygon of a text region, usually four points: top left, top
// right, bottom right, bottom left (legacy: indexing/ocr_bounding_box.go).
type Box struct{ Points []BoxPoint }

// NewBox rounds a region's polygon to whole pixels.
func NewBox(polygon [][2]float32) Box {
	b := Box{Points: make([]BoxPoint, 0, len(polygon))}
	for _, p := range polygon {
		b.Points = append(b.Points, BoxPoint{X: int(math.Round(float64(p[0]))), Y: int(math.Round(float64(p[1])))})
	}
	return b
}

// Area is the polygon's signed area by the shoelace formula; a polygon of
// fewer than three points has none.
func (b Box) Area() float64 {
	n := len(b.Points)
	if n < 3 {
		return 0
	}
	area := 0.0
	for i := range n {
		j := (i + 1) % n
		area += float64(b.Points[i].X * b.Points[j].Y)
		area -= float64(b.Points[j].X * b.Points[i].Y)
	}
	return area / 2.0
}

// JSON is the stored form: the JSON array of the points.
func (b Box) JSON() (db.JSON, error) {
	raw, err := json.Marshal(b.Points)
	return db.JSON(raw), err
}

// Region is one recognized text region of an OCR result.
type Region struct {
	Text       string
	Confidence float32
	Polygon    [][2]float32
}

// OCRItem is a text region as stored: its text, confidence, box, byte length
// and area.
type OCRItem struct {
	Text       string
	Confidence float64
	Box        db.JSON
	Length     int64
	Area       float64
}

// ItemsOf turns the regions of an OCR result into the rows stored, in
// recognition order (legacy: ApplyOCRResultsTx). The length is the text's byte
// length, as the old code stored it.
func ItemsOf(regions []Region) ([]OCRItem, error) {
	items := make([]OCRItem, 0, len(regions))
	for i, r := range regions {
		box := NewBox(r.Polygon)
		raw, err := box.JSON()
		if err != nil {
			return nil, fmt.Errorf("failed to serialize bounding box for item %d: %w", i, err)
		}
		items = append(items, OCRItem{Text: r.Text, Confidence: float64(r.Confidence), Box: raw, Length: int64(len(r.Text)), Area: box.Area()})
	}
	return items, nil
}

// OCRDocument is what the OCR text index holds for one Asset: its text split
// by script, the facts the index filters by and the revision published.
type OCRDocument struct {
	Asset          id.ID
	TextEN         string
	TextZH         string
	Owner          int64
	Repository     string
	AssetType      string
	LifecycleState string
	Revision       int64
}

// OCRSource is the facts of an Asset's OCR the document is built from.
type OCRSource struct {
	Asset          id.ID
	Owner          int64
	Repository     string
	AssetType      string
	LifecycleState string
	Revision       int64
	TextItems      []string
}

// BuildDocument is the index document of an Asset (legacy: bleveocr.BuildDocument).
func BuildDocument(s OCRSource) OCRDocument {
	en, zh := SplitText(strings.Join(s.TextItems, " "))
	return OCRDocument{
		Asset: s.Asset, TextEN: en, TextZH: zh, Owner: s.Owner, Repository: s.Repository,
		AssetType: s.AssetType, LifecycleState: s.LifecycleState, Revision: s.Revision,
	}
}

// HasSearchableText says the document has text in either script; a document
// without any is not indexed by a rebuild.
func (d OCRDocument) HasSearchableText() bool {
	return strings.TrimSpace(d.TextEN) != "" || strings.TrimSpace(d.TextZH) != ""
}

// SplitText splits text into the Latin-and-digit tokens (TextEN) and the Han
// tokens (TextZH) of an OCR document: a Han run of one character is dropped,
// and a token with a digit is in both (legacy: bleveocr.SplitText).
func SplitText(text string) (textEN, textZH string) { return SplitQuery(text) }

// SplitQuery splits a query the same way.
func SplitQuery(text string) (textEN, textZH string) {
	var en, zh []string
	var run []rune
	class := scriptSeparator
	hasDigit := false
	flush := func() {
		if len(run) == 0 {
			return
		}
		token := string(run)
		switch class {
		case scriptHan:
			if len(run) > 1 {
				zh = append(zh, token)
			}
		case scriptLatinNumber:
			en = append(en, token)
			if hasDigit {
				zh = append(zh, token)
			}
		case scriptSeparator:
		}
		run = run[:0]
		hasDigit = false
	}
	for _, r := range text {
		next := classifyRune(r)
		if next == scriptSeparator {
			flush()
			class = scriptSeparator
			continue
		}
		if class != scriptSeparator && class != next {
			flush()
		}
		class = next
		run = append(run, r)
		if unicode.IsDigit(r) {
			hasDigit = true
		}
	}
	flush()
	return strings.Join(en, " "), strings.Join(zh, " ")
}

type scriptClass uint8

const (
	scriptSeparator scriptClass = iota
	scriptHan
	scriptLatinNumber
)

func classifyRune(r rune) scriptClass {
	switch {
	case unicode.Is(unicode.Han, r):
		return scriptHan
	case unicode.Is(unicode.Latin, r), unicode.IsDigit(r):
		return scriptLatinNumber
	}
	return scriptSeparator
}
