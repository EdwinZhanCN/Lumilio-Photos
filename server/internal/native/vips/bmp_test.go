package vips

import (
	"bytes"
	"encoding/binary"
	"image"
	"testing"

	"golang.org/x/image/bmp"
)

func bmpOf(t testing.TB, w, h int) []byte {
	t.Helper()
	start(t)
	var b bytes.Buffer
	if err := bmp.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestBMPNeedsNoImageMagick(t *testing.T) {
	src := bmpOf(t, 1600, 1000)
	if got := readable(src); !bytes.HasPrefix(got, []byte("\x89PNG")) {
		t.Fatalf("readable starts with %q", got[:4])
	}
	out, err := Medium(src)
	if err != nil {
		t.Fatal(err)
	}
	if w, h, err := Dimensions(out); err != nil || w != 800 || h != 500 {
		t.Fatalf("%dx%d, %v", w, h, err)
	}
	if w, h, err := Decode(src); err != nil || w != 1600 || h != 1000 {
		t.Fatalf("%dx%d, %v", w, h, err)
	}
}

func TestBMPLeftToLibvips(t *testing.T) {
	change := func(offset int, value uint32) []byte {
		src := bmpOf(t, 8, 8)
		binary.LittleEndian.PutUint32(src[offset:], value)
		return src
	}
	for name, src := range map[string][]byte{
		"another format":           pngOf(t, 8, 8),
		"run-length encoding":      change(30, 1),
		"a size the file is not":   change(18, 1<<30),
		"no height":                change(22, 0),
		"only the first two bytes": []byte("BM"),
	} {
		if !bytes.Equal(readable(src), src) {
			t.Errorf("%s was changed", name)
		}
	}
}
