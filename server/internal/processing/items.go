package processing

import (
	"strconv"
	"strings"
	"time"
)

// ItemState selects which items of a stage to list.
type ItemState string

// The two lists of a stage.
const (
	ItemsFailed ItemState = "failed"
	ItemsQueued ItemState = "queued"
)

// Valid says whether s is one of the two lists.
func (s ItemState) Valid() bool { return s == ItemsFailed || s == ItemsQueued }

// MaxItemsLimit bounds one items page.
const MaxItemsLimit = 50

// ClampLimit is the page size of a requested one: a value outside 1 to 50 is
// 50 (legacy: items.go Items).
func ClampLimit(requested int) int {
	if requested <= 0 || requested > MaxItemsLimit {
		return MaxItemsLimit
	}
	return requested
}

// Reason codes are the only failure detail in the public payload. A terminal
// error that is not already one of these codes stays private.
const (
	ReasonUnsupportedMedia = "unsupported_media"
	ReasonRetriesExhausted = "processing_retry_exhausted"
	ReasonProcessingFailed = "processing_failed"
)

// ReasonOf is the public reason of a stored terminal error, nil for none.
func ReasonOf(terminal *string) *string {
	if terminal == nil {
		return nil
	}
	code := ReasonProcessingFailed
	switch *terminal {
	case ReasonUnsupportedMedia, ReasonRetriesExhausted:
		code = *terminal
	}
	return &code
}

// Item is one subject of a stage: a file, a Repository, or a catalog update.
type Item struct {
	SubjectID  string
	AssetID    *string
	Label      string
	ReasonCode *string
	Attempts   *int64
	UpdatedAt  time.Time
}

// ItemsPage is one bounded page. NextCursor is empty on the last page.
type ItemsPage struct {
	Items      []Item
	NextCursor string
}

// Cursor is a position in a list: the update time in microseconds and the
// subject id. Failed lists run newest first, queued lists oldest first.
type Cursor struct {
	Micros  int64
	Subject string
}

// FormatCursor is the cursor after item.
func FormatCursor(item Item) string {
	return strconv.FormatInt(item.UpdatedAt.UnixMicro(), 10) + ":" + item.SubjectID
}

// ParseCursor reads a cursor; a text that is not one is no cursor, and the
// list starts at its beginning (legacy: items.go parseCursor).
func ParseCursor(raw string) (Cursor, bool) {
	at, subject, ok := strings.Cut(raw, ":")
	if !ok {
		return Cursor{}, false
	}
	micros, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return Cursor{}, false
	}
	return Cursor{Micros: micros, Subject: subject}, true
}

// PageOf cuts what a list read returned (at most limit+1 rows) into a page:
// the row beyond the limit only says that there is a next page, whose cursor
// is the last row kept.
func PageOf(rows []Item, limit int) ItemsPage {
	page := ItemsPage{Items: make([]Item, 0, min(len(rows), limit))}
	for _, it := range rows {
		if len(page.Items) == limit {
			page.NextCursor = FormatCursor(page.Items[len(page.Items)-1])
			break
		}
		page.Items = append(page.Items, it)
	}
	return page
}

// MaxRetryBatch bounds how many failed subjects one retry call re-requests.
const MaxRetryBatch = 500

// RetryResult reports what one retry call re-requested and what is left.
type RetryResult struct {
	Accepted  int64
	Remaining int64
	// ReceiptID names the retry receipt of a per-file stage; empty for none.
	ReceiptID string
}
