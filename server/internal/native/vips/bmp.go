package vips

import (
	"bytes"
	"image/png"

	"golang.org/x/image/bmp"
)

// readable returns src as something libvips reads. libvips leaves BMP to
// ImageMagick, which the macOS app does not carry, so a BMP becomes an
// uncompressed PNG here. What the decoder refuses (run-length encoding, 16
// bits a pixel, damage) stays for libvips to accept or explain.
func readable(src []byte) []byte {
	if !bytes.HasPrefix(src, []byte("BM")) {
		return src
	}
	// The decoder allocates the size the header claims: the file must hold at
	// least one bit for every pixel.
	size, err := bmp.DecodeConfig(bytes.NewReader(src))
	if err != nil || size.Width < 1 || size.Height < 1 || size.Width > 8*len(src)/size.Height {
		return src
	}
	img, err := bmp.Decode(bytes.NewReader(src))
	if err != nil {
		return src
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&out, img); err != nil {
		return src
	}
	return out.Bytes()
}
