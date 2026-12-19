package stack

import (
	"path"
	"regexp"
	"strings"

	"lumilio.dev/server/internal/asset"
)

// rawExtensions are the RAW camera formats of the old validator (legacy:
// media/file/validator.go:36-50). internal/native/raw names the same list for
// the previews; a model cannot import it (it links libraw), so a test of
// that package's list stays with the owner of the preview.
var rawExtensions = map[string]bool{
	".cr2": true, ".cr3": true, ".nef": true, ".arw": true, ".dng": true, ".orf": true, ".rw2": true,
	".pef": true, ".raf": true, ".mrw": true, ".srw": true, ".rwl": true, ".x3f": true,
}

func ext(filename string) string { return strings.ToLower(path.Ext(filename)) }

// InitialRelation is the relation a component of a media item gets from its
// file alone (legacy: stacks.InitialRelation): a RAW file is raw_original, a
// JPEG (by extension or mime type) jpeg_original, anything else original. A
// mime type is optional.
func InitialRelation(filename, mimeType string) asset.Relation {
	if rawExtensions[ext(filename)] {
		return asset.RelRawOriginal
	}
	e := ext(filename)
	if e == ".jpg" || e == ".jpeg" || strings.EqualFold(strings.TrimSpace(mimeType), "image/jpeg") {
		return asset.RelJPEGOriginal
	}
	return asset.RelOriginal
}

// MergeRelation is the relation a component takes in a structural merge
// (legacy: classifyRelation): the initial one for RAW and JPEG, edited_version
// for a numbered iteration ("name-2.jpg"), alternative otherwise.
func MergeRelation(filename string) asset.Relation {
	switch r := InitialRelation(filename, ""); r {
	case asset.RelRawOriginal, asset.RelJPEGOriginal:
		return r
	case asset.RelOriginal, asset.RelAlternative, asset.RelComponent, asset.RelPreview,
		asset.RelEditedVersion, asset.RelLivePhotoStill, asset.RelLivePhotoVideo:
	}
	if _, ok := iterationBase(filename); ok {
		return asset.RelEditedVersion
	}
	return asset.RelAlternative
}

var (
	iterationPattern = regexp.MustCompile(`^(.+?)-(\d+)$`)
	sequencePattern  = regexp.MustCompile(`^(.*?)(\d+)$`)
)

func withoutExt(filename string) string { return strings.TrimSuffix(filename, path.Ext(filename)) }

// stem is the lower-cased file name without its extension.
func stem(filename string) string { return strings.ToLower(withoutExt(filename)) }

// iterationBase is the stem an edited iteration "base-N.ext" is an edit of.
func iterationBase(filename string) (string, bool) {
	m := iterationPattern.FindStringSubmatch(withoutExt(filename))
	if m == nil {
		return "", false
	}
	return strings.ToLower(m[1]), true
}
