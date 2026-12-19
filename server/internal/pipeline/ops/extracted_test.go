package ops

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/native/exiftool"
	"lumilio.dev/server/internal/pipeline/compose"
)

// B23: a file without a capture time takes the second the metadata was read.
// exiftool always reports the modification time of its input, so the case is
// the pure function's.
func TestAFileWithoutACaptureTimeTakesTheSecondOfTheRead(t *testing.T) {
	now := time.Date(2026, 3, 4, 5, 6, 7, 800_000_000, time.UTC)
	src := compose.Located{Type: asset.Photo, OriginalFilename: "a.jpg", MimeType: "image/jpeg"}
	x, err := extractedOf(src, exiftool.Result{Kind: exiftool.KindPhoto, Photo: &exiftool.Photo{}}, probed{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if x.TakenTime == nil || !x.TakenTime.Equal(now.Truncate(time.Second)) {
		t.Errorf("taken_time %v, want the second of the read %v", x.TakenTime, now.Truncate(time.Second))
	}
}
