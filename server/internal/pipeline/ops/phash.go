package ops

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg" // the decoders of the small thumbnail's possible formats
	_ "image/png"

	"github.com/corona10/goimagehash"
	_ "golang.org/x/image/webp"
)

// PHashModel is the model of the stored perceptual hash (legacy:
// media/phash ModelDCTPHashV1).
const PHashModel = "dct-phash-v1"

// PerceptualHash is the 64-float vector of the DCT perceptual hash of an
// encoded image: bit i of the hash as 1 or 0 at index i (legacy:
// media/phash/phash.go:17-43). It is computed from the small thumbnail and its
// vectors are the old ones.
func PerceptualHash(encoded []byte) ([]float32, error) {
	img, _, err := image.Decode(bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	h, err := goimagehash.PerceptionHash(img)
	if err != nil {
		return nil, fmt.Errorf("compute perceptual hash: %w", err)
	}
	bits := h.GetHash()
	vec := make([]float32, 64)
	for i := range vec {
		if (bits>>uint(i))&1 == 1 {
			vec[i] = 1
		}
	}
	return vec, nil
}
