package agent

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"lumilio.dev/server/internal/kernel/id"
)

// OCR statuses of a document the agent reads (tools/read_ocr.go:24-28).
const (
	OCRAvailable       = "available"
	OCRNotAvailable    = "not_available"
	OCRUnsupportedType = "unsupported_type"
)

// OCRRow is one stored OCR text region of an Asset with the Asset's facts
// repeated on every region; an Asset without text has one row with an empty
// Text (library_types.go:267-290).
type OCRRow struct {
	Asset       id.ID
	Filename    string
	Type        string
	RegionCount int64
	HasResult   bool
	Text        string
}

// OCRDocument is the bounded, sanitized view of one member of a ref.
type OCRDocument struct {
	Position    int      `json:"position"`
	Filename    string   `json:"filename"`
	Status      string   `json:"status"`
	RegionCount int64    `json:"region_count"`
	Lines       []string `json:"lines"`
	Truncated   bool     `json:"truncated"`
}

// CheckOCRRef is the bound of read_ocr on the ref it reads: not empty, and at
// most MaxOCRRefAssets Assets (INV-64).
func CheckOCRRef(refID string, count int) *ToolError {
	if count == 0 {
		return EmptySet(refID)
	}
	if count > MaxOCRRefAssets {
		return InvalidArgument(fmt.Sprintf("read_ocr supports at most %d assets; this ref has %d — narrow it with top or sample first",
			MaxOCRRefAssets, count))
	}
	return nil
}

// OCRProjection is what the agent may read of stored OCR (INV-64): for each
// Asset of ids in order, a document with the filename sanitized, and for a
// PHOTO with a result its lines in provider order, each sanitized and cut to
// MaxOCRLineRunes runes, and in all at most MaxOCRTotalRunes runes across the
// documents; the first line that does not fit ends its document, truncated.
// Nothing else of the row (confidence, geometry, ids) is carried.
func OCRProjection(ids []id.ID, rows []OCRRow) []OCRDocument {
	byID := make(map[id.ID][]OCRRow, len(ids))
	for _, row := range rows {
		byID[row.Asset] = append(byID[row.Asset], row)
	}
	docs := make([]OCRDocument, 0, len(ids))
	remaining := MaxOCRTotalRunes
	for index, a := range ids {
		assetRows := byID[a]
		doc := OCRDocument{Position: index + 1, Status: OCRNotAvailable, Lines: []string{}}
		if len(assetRows) == 0 {
			docs = append(docs, doc)
			continue
		}
		first := assetRows[0]
		doc.Filename = SanitizeUserText(first.Filename, MaxPeekFieldLen)
		doc.RegionCount = first.RegionCount
		switch {
		case !strings.EqualFold(first.Type, "PHOTO"):
			doc.Status = OCRUnsupportedType
		case !first.HasResult:
			doc.Status = OCRNotAvailable
		default:
			doc.Status = OCRAvailable
			for _, row := range assetRows {
				line := sanitizeOCRLine(row.Text)
				if line == "" {
					continue
				}
				n := utf8.RuneCountInString(line)
				if n > remaining {
					doc.Truncated = true
					break
				}
				doc.Lines = append(doc.Lines, line)
				remaining -= n
			}
		}
		docs = append(docs, doc)
	}
	return docs
}

func sanitizeOCRLine(value string) string {
	value = SanitizeUserText(value, 0)
	runes := []rune(value)
	if len(runes) <= MaxOCRLineRunes {
		return value
	}
	return string(runes[:MaxOCRLineRunes-1]) + "…"
}
