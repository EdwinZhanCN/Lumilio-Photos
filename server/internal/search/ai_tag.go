package search

import "strings"

// The asset_tags.source values a generated tag may carry (legacy:
// indexing/ai_tag.go). A source outside the closed list is "ai".
const (
	TagSourceSystem   = "system"
	TagSourceUser     = "user"
	TagSourceAI       = "ai"
	TagSourceBioCLIP  = "bioclip_classify"
	TagSourceZeroshot = "zeroshot"
)

// AITag is a tag a model generated for an Asset.
type AITag struct {
	Name       string
	Confidence float32
	Source     string
	Category   string
}

// NormalizeTagSource is the source a tag is stored with: empty stays empty, a
// known one stays, any other is "ai".
func NormalizeTagSource(source string) string {
	switch s := strings.TrimSpace(source); s {
	case "":
		return ""
	case TagSourceSystem, TagSourceUser, TagSourceAI, TagSourceBioCLIP, TagSourceZeroshot:
		return s
	}
	return TagSourceAI
}

// NormalizeTagSources is the sources a replace removes: normalized, without
// empties or repeats, in order.
func NormalizeTagSources(sources []string) []string {
	out := make([]string, 0, len(sources))
	seen := map[string]bool{}
	for _, s := range sources {
		v := NormalizeTagSource(s)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// DedupeAITags trims the tags, drops those with no name or no source, and keeps
// the more confident of two with one name (compared without case); the first
// keeps its place.
func DedupeAITags(tags []AITag) []AITag {
	out := make([]AITag, 0, len(tags))
	index := map[string]int{}
	for _, t := range tags {
		t.Name = strings.TrimSpace(t.Name)
		t.Source = strings.TrimSpace(t.Source)
		t.Category = strings.TrimSpace(t.Category)
		if t.Name == "" || t.Source == "" {
			continue
		}
		key := strings.ToLower(t.Name)
		if i, ok := index[key]; ok {
			if t.Confidence > out[i].Confidence {
				out[i] = t
			}
			continue
		}
		index[key] = len(out)
		out = append(out, t)
	}
	return out
}
