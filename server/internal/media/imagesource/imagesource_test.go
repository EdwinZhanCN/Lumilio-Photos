package imagesource

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"server/internal/media/imaging"
)

func TestNewMLImageSniffsEncodedImages(t *testing.T) {
	image, err := ReadMLImage(bytes.NewReader(synthJPEG(t, 120, 80)))
	if err != nil {
		t.Fatalf("ReadMLImage: %v", err)
	}
	if image.ContentType != "image/jpeg" || len(image.EncodedSource) == 0 {
		t.Fatalf("ml image = %q with %d bytes", image.ContentType, len(image.EncodedSource))
	}
	for name, source := range map[string][]byte{"empty": nil, "text": []byte("not an image")} {
		if _, err := NewMLImage(source); err == nil {
			t.Errorf("%s source was accepted", name)
		}
	}
}

func TestPrepareSemanticThumbnailReturnsMediumWebP(t *testing.T) {
	imaging.StartVips()

	jpeg := synthJPEG(t, 1200, 800)
	thumb, err := PrepareSemanticThumbnailBytes(context.Background(), jpeg, "query.jpg")
	if err != nil {
		t.Fatalf("PrepareSemanticThumbnailBytes: %v", err)
	}
	if len(thumb) < 12 || string(thumb[:4]) != "RIFF" || string(thumb[8:12]) != "WEBP" {
		t.Fatalf("thumbnail is not WebP")
	}

	path := filepath.Join(t.TempDir(), "query.jpg")
	if err := os.WriteFile(path, jpeg, 0o600); err != nil {
		t.Fatal(err)
	}
	fromPath, err := PrepareSemanticThumbnail(context.Background(), path, "query.jpg")
	if err != nil {
		t.Fatalf("PrepareSemanticThumbnail: %v", err)
	}
	if len(fromPath) < 12 || string(fromPath[:4]) != "RIFF" {
		t.Fatalf("path thumbnail is not WebP")
	}

	if _, err := PrepareSemanticThumbnailBytes(context.Background(), []byte("not-an-image"), "query.jpg"); err == nil {
		t.Fatal("expected invalid image to fail")
	}
}

func synthJPEG(t *testing.T, w, h int) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8(x % 256),
				G: uint8(y % 256),
				B: uint8((x + y) % 256),
				A: 255,
			})
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}
