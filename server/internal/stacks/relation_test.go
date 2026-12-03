package stacks

import (
	"testing"

	"server/internal/media/file"
)

// The relation values are stored in media_item_assets.relation and answered
// as a component's relation, so they never change.
func TestRelationStoredValues(t *testing.T) {
	want := map[Relation]string{
		RelationOriginal:       "original",
		RelationRawOriginal:    "raw_original",
		RelationJpegOriginal:   "jpeg_original",
		RelationEditedVersion:  "edited_version",
		RelationAlternative:    "alternative",
		RelationLivePhotoStill: "live_photo_still",
		RelationLivePhotoVideo: "live_photo_video",
	}
	for relation, stored := range want {
		if string(relation) != stored {
			t.Errorf("relation %q, want stored value %q", relation, stored)
		}
	}
}

func TestInitialRelation(t *testing.T) {
	cases := []struct {
		name       string
		validation *file.ValidationResult
		filename   string
		want       Relation
	}{
		{"raw by extension", nil, "IMG_0001.NEF", RelationRawOriginal},
		{"raw by validation", &file.ValidationResult{IsRAW: true}, "IMG_0001.bin", RelationRawOriginal},
		{"jpeg by extension", nil, "IMG_0001.JPG", RelationJpegOriginal},
		{"jpeg by mime type", &file.ValidationResult{MimeType: " image/JPEG "}, "IMG_0001", RelationJpegOriginal},
		{"other photo", &file.ValidationResult{MimeType: "image/heic"}, "IMG_0001.HEIC", RelationOriginal},
		{"video", &file.ValidationResult{MimeType: "video/mp4"}, "clip.mp4", RelationOriginal},
		{"audio", &file.ValidationResult{MimeType: "audio/mpeg"}, "song.mp3", RelationOriginal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := InitialRelation(tc.validation, tc.filename); got != tc.want {
				t.Fatalf("InitialRelation(%v, %q) = %q, want %q", tc.validation, tc.filename, got, tc.want)
			}
		})
	}
}
