package asset

import (
	"encoding/json"
	"strings"
)

// Status is the processing status an Asset shows: the document
// `{"state": ...}` of assets.status, decided from the stage states by the
// pipeline model and stored by asset/store.SetStatus.
type Status string

// The statuses.
const (
	StatusProcessing Status = "processing"
	StatusCompleted  Status = "completed"
	StatusFailed     Status = "failed"
)

// Valid reports whether s is one of the closed set.
func (s Status) Valid() bool {
	return s == StatusProcessing || s == StatusCompleted || s == StatusFailed
}

// Doc is the stored document of a status.
func (s Status) Doc() string { return `{"state":"` + string(s) + `"}` }

// PreserveDescription keeps a description the user edited, even an empty
// one, across a re-extraction: an extracted description follows the file, an
// edited one does not (legacy: assets/service.go preserveSpecificMetadataDescription).
func PreserveDescription(existing, incoming json.RawMessage) (json.RawMessage, error) {
	var old map[string]json.RawMessage
	if len(existing) == 0 || !decodes(existing, &old) {
		return incoming, nil
	}
	var edited bool
	if raw, ok := old["description_edited"]; !ok || !decodes(raw, &edited) || !edited {
		return incoming, nil
	}
	description, ok := old["description"]
	if !ok {
		return incoming, nil
	}
	var next map[string]json.RawMessage
	if err := json.Unmarshal(incoming, &next); err != nil {
		return nil, err
	}
	if next == nil {
		next = map[string]json.RawMessage{}
	}
	next["description"] = description
	next["description_edited"] = json.RawMessage("true")
	return json.Marshal(next)
}

// HasStoredExif reports whether an Asset's raw metadata was stored: the
// first extraction is the one that finds none (legacy: hasStoredExifRaw).
func HasStoredExif(raw string) bool {
	t := strings.TrimSpace(raw)
	return t != "" && t != "null" && t != "{}"
}

// Imported is what a metadata read may bring into the user's own facts, and
// only the first time (legacy: prepareImportedCommonMetadata): a rating of 1
// to 5 when the Asset has none, and the embedded keywords.
type Imported struct {
	Rating   *int64
	Keywords []string
}

// PrepareImported drops what a re-extraction must not import: the rating
// unless this is the first extraction, it is 1 to 5 and the Asset has none
// yet; the keywords unless this is the first extraction.
func PrepareImported(first bool, assetRating *int64, in Imported) Imported {
	if !first || in.Rating == nil || *in.Rating < 1 || *in.Rating > 5 || (assetRating != nil && *assetRating != 0) {
		in.Rating = nil
	}
	if !first {
		in.Keywords = nil
	}
	return in
}

func decodes(raw []byte, into any) bool { return json.Unmarshal(raw, into) == nil }
