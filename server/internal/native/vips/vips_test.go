package vips

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/quick"
)

func start(t testing.TB) {
	t.Helper()
	if err := Start(nil); err != nil {
		t.Fatal(err)
	}
}

func pngOf(t testing.TB, w, h int) []byte {
	t.Helper()
	start(t)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), uint8(x ^ y), 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func isWebP(b []byte) bool {
	return len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP"
}

func TestStartTwice(t *testing.T) {
	if err := Start(nil); err != nil {
		t.Fatalf("second Start: %v", err)
	}
}

func TestMediumTable(t *testing.T) {
	cases := []struct {
		name         string
		w, h         int
		wantW, wantH int
	}{
		{"landscape larger than box", 1600, 1000, 800, 500},
		{"portrait larger than box", 1000, 1600, 500, 800},
		{"square larger than box", 900, 900, 800, 800},
		{"smaller is never enlarged", 200, 100, 200, 100},
		{"exactly the box", 800, 800, 800, 800},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := Medium(pngOf(t, c.w, c.h))
			if err != nil {
				t.Fatal(err)
			}
			if !isWebP(out) {
				t.Fatalf("not WebP: % x", out[:min(12, len(out))])
			}
			w, h, err := Decode(out)
			if err != nil {
				t.Fatal(err)
			}
			if w != c.wantW || h != c.wantH {
				t.Fatalf("got %dx%d want %dx%d", w, h, c.wantW, c.wantH)
			}
		})
	}
}

// iccProfile is a small but structurally valid matrix/TRC RGB display profile.
func iccProfile() []byte {
	be32 := func(v uint32) []byte { return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)} }
	xyz := func(x, y, z uint32) []byte {
		return bytes.Join([][]byte{[]byte("XYZ \x00\x00\x00\x00"), be32(x), be32(y), be32(z)}, nil)
	}
	curve := bytes.Join([][]byte{[]byte("curv\x00\x00\x00\x00"), be32(0)}, nil) // identity
	desc := bytes.Join([][]byte{[]byte("desc\x00\x00\x00\x00"), be32(5), []byte("test\x00"), make([]byte, 79)}, nil)
	text := []byte("text\x00\x00\x00\x00none\x00")
	tags := []struct {
		sig  string
		data []byte
	}{
		{"desc", desc}, {"cprt", text}, {"wtpt", xyz(0xF6D6, 0x10000, 0xD32D)},
		{"rXYZ", xyz(0x6FA2, 0x38F5, 0x390)}, {"gXYZ", xyz(0x6299, 0xB785, 0x18DA)}, {"bXYZ", xyz(0x24A0, 0x0F84, 0xB6CF)},
		{"rTRC", curve}, {"gTRC", curve}, {"bTRC", curve},
	}
	table := be32(uint32(len(tags)))
	var body []byte
	off := 128 + 4 + 12*len(tags)
	for _, tg := range tags {
		pad := (4 - len(tg.data)%4) % 4
		table = append(table, []byte(tg.sig)...)
		table = append(table, be32(uint32(off+len(body)))...)
		table = append(table, be32(uint32(len(tg.data)))...)
		body = append(append(body, tg.data...), make([]byte, pad)...)
	}
	h := make([]byte, 128)
	copy(h[0:], be32(uint32(128+len(table)+len(body))))
	copy(h[8:], []byte{2, 0x10, 0, 0})
	copy(h[12:], "mntrRGB XYZ ")
	copy(h[36:], "acsp")
	copy(h[68:], be32(0xF6D6))
	copy(h[72:], be32(0x10000))
	copy(h[76:], be32(0xD32D))
	return bytes.Join([][]byte{h, table, body}, nil)
}

// jpegWithMetadata is a JPEG carrying an EXIF block and an ICC profile.
func jpegWithMetadata(t testing.TB, w, h int) []byte {
	t.Helper()
	start(t)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), uint8(x ^ y), 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	seg := func(marker byte, payload []byte) []byte {
		n := len(payload) + 2
		return append([]byte{0xFF, marker, byte(n >> 8), byte(n)}, payload...)
	}
	// TIFF, little endian, one IFD entry: Make (0x010F) = "Cam\0".
	exif := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x0f\x01\x02\x00\x04\x00\x00\x00Cam\x00\x00\x00\x00\x00")
	icc := append([]byte("ICC_PROFILE\x00\x01\x01"), iccProfile()...)
	out := []byte{0xFF, 0xD8}
	out = append(out, seg(0xE1, exif)...)
	out = append(out, seg(0xE2, icc)...)
	return append(out, b.Bytes()[2:]...)
}

// riffChunks lists the chunk FourCCs of a WebP and the VP8X flags byte (0
// when there is no VP8X chunk).
func riffChunks(t testing.TB, b []byte) (cc []string, flags byte) {
	t.Helper()
	if !isWebP(b) {
		t.Fatal("not a WebP")
	}
	for p := 12; p+8 <= len(b); {
		id := string(b[p : p+4])
		n := int(b[p+4]) | int(b[p+5])<<8 | int(b[p+6])<<16 | int(b[p+7])<<24
		if id == "VP8X" && p+9 <= len(b) {
			flags = b[p+8]
		}
		cc = append(cc, id)
		p += 8 + n + n%2
	}
	return cc, flags
}

func TestMediumStripsMetadataAndProfile(t *testing.T) {
	src := jpegWithMetadata(t, 1200, 900)
	// Controls keep metadata: they prove the source carries what Medium must
	// drop. This libvips writes EXIF into WebP but never the ICC profile, so
	// the profile is shown to be loaded through a PNG encode.
	kept, err := Process(src, Options{Width: 800, Height: 800, Format: WebP, Quality: MediumQuality})
	if err != nil {
		t.Fatal(err)
	}
	keptChunks, keptFlags := riffChunks(t, kept)
	if !strings.Contains(joinChunks(keptChunks), "EXIF") || keptFlags&0x08 == 0 {
		t.Fatalf("control lost the EXIF: %v %#x", keptChunks, keptFlags)
	}
	png, err := Process(src, Options{Width: 800, Height: 800, Format: PNG})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(png, []byte("iCCP")) {
		t.Fatal("control source has no ICC profile")
	}
	out, err := Medium(src)
	if err != nil {
		t.Fatal(err)
	}
	chunks, flags := riffChunks(t, out)
	for _, c := range chunks {
		if c == "EXIF" || c == "ICCP" || c == "XMP " {
			t.Fatalf("Medium kept a %s chunk: %v", c, chunks)
		}
	}
	// VP8X flags: 0x20 ICC, 0x08 EXIF, 0x04 XMP.
	if flags&(0x20|0x08|0x04) != 0 {
		t.Fatalf("VP8X flags %#x", flags)
	}
}

func joinChunks(cc []string) string {
	var s string
	for _, c := range cc {
		s += c + ","
	}
	return s
}

func TestMediumPinsQuality80(t *testing.T) {
	src := pngOf(t, 1600, 1000)
	opts := func(q int) Options {
		return Options{Width: 800, Height: 800, Format: WebP, Quality: q, StripMetadata: true, NoProfile: true}
	}
	got, err := Medium(src)
	if err != nil {
		t.Fatal(err)
	}
	want, err := Process(src, opts(80))
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("Medium is not the 800x800 WebP q80 stripped encode (%v)", err)
	}
	for _, q := range []int{79, 81} {
		other, err := Process(src, opts(q))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(got, other) {
			t.Fatalf("quality %d encodes the same bytes as Medium", q)
		}
	}
}

func TestMediumIsDeterministic(t *testing.T) {
	src := pngOf(t, 1200, 900)
	a, err := Medium(src)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Medium(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("two runs on one source differ")
	}
}

// Property: a thumbnail never exceeds its box and never enlarges.
func TestThumbnailFitsBox(t *testing.T) {
	f := func(sw, sh, bw, bh uint8) bool {
		w, h, boxW, boxH := int(sw)%90+10, int(sh)%90+10, int(bw)%90+10, int(bh)%90+10
		out, err := Thumbnail(pngOf(t, w, h), boxW, boxH)
		if err != nil {
			t.Log(err)
			return false
		}
		ow, oh, err := Decode(out)
		if err != nil {
			return false
		}
		return ow <= boxW && oh <= boxH && ow <= w && oh <= h
	}
	if err := quick.Check(f, &quick.Config{MaxCount: 40}); err != nil {
		t.Fatal(err)
	}
}

func TestProcessOptions(t *testing.T) {
	src := pngOf(t, 120, 60)
	t.Run("rotate 90 swaps", func(t *testing.T) {
		out, err := Process(src, Options{Rotate: 90, Format: PNG})
		if err != nil {
			t.Fatal(err)
		}
		w, h, _ := Dimensions(out)
		if w != 60 || h != 120 {
			t.Fatalf("%dx%d", w, h)
		}
	})
	t.Run("rotate 180 keeps", func(t *testing.T) {
		out, err := Process(src, Options{Rotate: 180, Format: PNG})
		if err != nil {
			t.Fatal(err)
		}
		if w, h, _ := Dimensions(out); w != 120 || h != 60 {
			t.Fatalf("%dx%d", w, h)
		}
	})
	t.Run("crop fills the box", func(t *testing.T) {
		out, err := Process(src, Options{Width: 40, Height: 40, Crop: true, Format: PNG})
		if err != nil {
			t.Fatal(err)
		}
		if w, h, _ := Dimensions(out); w != 40 || h != 40 {
			t.Fatalf("%dx%d", w, h)
		}
	})
	t.Run("enlarge", func(t *testing.T) {
		out, err := Process(src, Options{Width: 240, Height: 240, Enlarge: true, Format: PNG})
		if err != nil {
			t.Fatal(err)
		}
		if w, _, _ := Dimensions(out); w != 240 {
			t.Fatalf("w=%d", w)
		}
	})
	t.Run("pad", func(t *testing.T) {
		out, err := Process(src, Options{PadWidth: 200, PadHeight: 200, PadColor: [3]uint8{1, 2, 3}, Format: PNG})
		if err != nil {
			t.Fatal(err)
		}
		if w, h, _ := Dimensions(out); w != 200 || h != 200 {
			t.Fatalf("%dx%d", w, h)
		}
	})
	t.Run("jpeg and avif-less formats", func(t *testing.T) {
		out, err := Process(src, Options{Format: JPEG, Quality: 50})
		if err != nil {
			t.Fatal(err)
		}
		if len(out) < 3 || out[0] != 0xFF || out[1] != 0xD8 {
			t.Fatal("not JPEG")
		}
	})
}

func TestProcessRefusals(t *testing.T) {
	src := pngOf(t, 20, 20)
	cases := []struct {
		name string
		src  []byte
		o    Options
		want error
	}{
		{"empty", nil, Options{}, ErrEmpty},
		{"negative", src, Options{Width: -1}, ErrBadOptions},
		{"half pad", src, Options{PadWidth: 10}, ErrBadOptions},
		{"bad rotation", src, Options{Rotate: 45}, ErrBadOptions},
		{"bad format", src, Options{Format: "gif"}, ErrBadOptions},
		{"pad smaller than image", src, Options{PadWidth: 10, PadHeight: 10}, ErrBadOptions},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Process(c.src, c.o); !errors.Is(err, c.want) {
				t.Fatalf("got %v want %v", err, c.want)
			}
		})
	}
	if _, err := Process([]byte("not an image"), Options{Width: 10, Height: 10}); err == nil {
		t.Fatal("garbage decoded")
	}
	if _, err := Process([]byte("not an image"), Options{}); err == nil {
		t.Fatal("garbage decoded")
	}
	if _, err := Thumbnail(src, 0, 5); !errors.Is(err, ErrBadOptions) {
		t.Fatalf("zero box: %v", err)
	}
}

func TestExport(t *testing.T) {
	src := pngOf(t, 100, 50)
	for name, mime := range map[string]string{"jpg": "image/jpeg", "JPEG": "image/jpeg", " png ": "image/png", "webp": "image/webp"} {
		e, err := Export(src, name, 0, 50, 50)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if e.MIME != mime {
			t.Fatalf("%s: mime %s", name, e.MIME)
		}
		if w, _, _ := Dimensions(e.Data); w != 50 {
			t.Fatalf("%s: width %d", name, w)
		}
	}
	if _, err := Export(src, "gif", 0, 0, 0); !errors.Is(err, ErrBadOptions) {
		t.Fatalf("gif: %v", err)
	}
	if IsExportFormat("bmp") || !IsExportFormat(" AVIF") {
		t.Fatal("IsExportFormat")
	}
}

func TestDecodeForcesPixels(t *testing.T) {
	src := pngOf(t, 64, 64)
	if _, _, err := Decode(src); err != nil {
		t.Fatal(err)
	}
	// A PNG cut in the middle of its pixel data has a readable header.
	cut := src[:len(src)*2/3]
	if _, _, err := Dimensions(cut); err != nil {
		t.Fatalf("header should read: %v", err)
	}
	if _, _, err := Decode(cut); err == nil {
		t.Fatal("truncated stream accepted")
	}
	if _, _, err := Decode(nil); !errors.Is(err, ErrEmpty) {
		t.Fatal(err)
	}
}

// jpegOriented is a w x h JPEG whose EXIF orientation is o.
func jpegOriented(t testing.TB, w, h int, o byte) []byte {
	t.Helper()
	start(t)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 6), uint8(y * 12), 90, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00")
	exif = append(exif, o, 0, 0, 0, 0, 0, 0, 0)
	n := len(exif) + 2
	out := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, byte(n >> 8), byte(n)}, exif...)
	return append(out, b.Bytes()[2:]...)
}

func TestCropRegionOrientsBeforeBounds(t *testing.T) {
	src := jpegOriented(t, 40, 20, 6) // stored 40x20, upright 20x40
	var gw, gh int
	out, err := CropRegion(src, func(w, h int) (Region, error) {
		gw, gh = w, h
		return Region{Left: 2, Top: 5, Width: 10, Height: 30}, nil
	}, FaceCropQuality)
	if err != nil {
		t.Fatal(err)
	}
	if gw != 20 || gh != 40 {
		t.Fatalf("bounds saw %dx%d, want the upright 20x40", gw, gh)
	}
	if !isWebP(out) {
		t.Fatal("not a WebP")
	}
	w, h, err := Decode(out)
	if err != nil || w != 10 || h != 30 {
		t.Fatalf("crop %dx%d, %v", w, h, err)
	}
	if cc, _ := riffChunks(t, out); strings.Contains(joinChunks(cc), "EXIF") {
		t.Fatalf("metadata kept: %v", cc)
	}
	// The whole upright image is a legal region.
	if _, err := CropRegion(src, func(w, h int) (Region, error) { return Region{0, 0, w, h}, nil }, 1); err != nil {
		t.Fatalf("full region: %v", err)
	}
}

func TestCropRegionRefusals(t *testing.T) {
	src := jpegOriented(t, 40, 20, 1)
	ok := func(w, h int) (Region, error) { return Region{1, 1, 5, 5}, nil }
	boom := errors.New("boom")
	cases := []struct {
		name    string
		src     []byte
		bounds  func(w, h int) (Region, error)
		quality int
		want    error
	}{
		{"empty", nil, ok, 85, ErrEmpty},
		{"nil bounds", src, nil, 85, ErrBadOptions},
		{"quality 0", src, ok, 0, ErrBadOptions},
		{"quality 101", src, ok, 101, ErrBadOptions},
		{"zero width", src, func(int, int) (Region, error) { return Region{0, 0, 0, 5}, nil }, 85, ErrBadOptions},
		{"zero height", src, func(int, int) (Region, error) { return Region{0, 0, 5, 0}, nil }, 85, ErrBadOptions},
		{"negative left", src, func(int, int) (Region, error) { return Region{-1, 0, 5, 5}, nil }, 85, ErrBadOptions},
		{"negative top", src, func(int, int) (Region, error) { return Region{0, -1, 5, 5}, nil }, 85, ErrBadOptions},
		{"past the right", src, func(int, int) (Region, error) { return Region{36, 0, 5, 5}, nil }, 85, ErrBadOptions},
		{"past the bottom", src, func(int, int) (Region, error) { return Region{0, 16, 5, 5}, nil }, 85, ErrBadOptions},
		{"overflowing corner", src, func(int, int) (Region, error) { return Region{1 << 62, 0, 1 << 62, 5}, nil }, 85, ErrBadOptions},
		{"bounds error as it is", src, func(int, int) (Region, error) { return Region{}, boom }, 85, boom},
	}
	for _, c := range cases {
		out, err := CropRegion(c.src, c.bounds, c.quality)
		if !errors.Is(err, c.want) || out != nil {
			t.Errorf("%s: %v, %d bytes", c.name, err, len(out))
		}
	}
}

// The top and the bottom are those of the upright image, whether the file says
// how it is turned or the caller does, and nothing weighs where nothing is drawn.
func TestColors(t *testing.T) {
	start(t)
	red, blue := color.NRGBA{200, 0, 0, 255}, color.NRGBA{0, 0, 200, 255}
	// 60 high: the top third red, the rest blue.
	draw := func(w, h int, at func(x, y int) color.NRGBA) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				img.SetNRGBA(x, y, at(x, y))
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	near := func(got [3]uint8, want color.NRGBA, slack int) bool {
		for i, v := range []uint8{want.R, want.G, want.B} {
			if d := int(got[i]) - int(v); d > slack || d < -slack {
				return false
			}
		}
		return true
	}
	upright := draw(60, 60, func(_, y int) color.NRGBA {
		if y < 20 {
			return red
		}
		return blue
	})
	avg, top, bottom, err := ColorsOf(upright, 0)
	if err != nil || !near(top, red, 30) || !near(bottom, blue, 3) || !near(avg, color.NRGBA{67, 0, 133, 255}, 12) {
		t.Errorf("upright: average %v top %v bottom %v, %v", avg, top, bottom, err)
	}
	// Turned half round, what was the top is the bottom.
	if _, top, bottom, err := ColorsOf(upright, 180); err != nil || !near(top, blue, 3) || !near(bottom, red, 30) {
		t.Errorf("turned: top %v bottom %v, %v", top, bottom, err)
	}
	holes := draw(30, 30, func(x, _ int) color.NRGBA {
		if x < 15 {
			return color.NRGBA{}
		}
		return red
	})
	if avg, _, _, err := ColorsOf(holes, 0); err != nil || !near(avg, red, 12) {
		t.Errorf("half transparent: average %v, %v", avg, err)
	}
	// An empty third is the colour of the whole, and an empty image has none.
	floating := draw(30, 30, func(_, y int) color.NRGBA {
		if y < 15 {
			return color.NRGBA{}
		}
		return red
	})
	if _, top, _, err := ColorsOf(floating, 0); err != nil || !near(top, red, 12) {
		t.Errorf("an empty top third: %v, %v", top, err)
	}
	if _, _, _, err := ColorsOf(draw(8, 8, func(_, _ int) color.NRGBA { return color.NRGBA{} }), 0); !errors.Is(err, ErrTransparent) {
		t.Errorf("a transparent image: %v", err)
	}
	// The preview libraw hands over says in its own EXIF what the caller says
	// too: it is turned once. Its left is the top of the upright picture.
	var lying bytes.Buffer
	side, err := png.Decode(bytes.NewReader(draw(480, 320, func(x, _ int) color.NRGBA {
		if x < 160 {
			return red
		}
		return blue
	})))
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&lying, side, nil); err != nil {
		t.Fatal(err)
	}
	// APP1: a big-endian TIFF with one tag, Orientation (0x0112) = 6.
	app1 := "\xff\xe1\x00\x22Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"
	oriented := append([]byte("\xff\xd8"+app1), lying.Bytes()[2:]...)
	if _, top, bottom, err := ColorsOf(oriented, 90); err != nil || !near(top, red, 30) || !near(bottom, blue, 12) {
		t.Errorf("a preview with its own orientation: top %v bottom %v, %v", top, bottom, err)
	}
	onDisk := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(onDisk, oriented, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, top, bottom, err := Colors(onDisk); err != nil || !near(top, red, 30) || !near(bottom, blue, 12) {
		t.Errorf("a file with an orientation: top %v bottom %v, %v", top, bottom, err)
	}
	if avg, _, _, err := ColorsOf(draw(1, 1, func(_, _ int) color.NRGBA { return blue }), 0); err != nil || !near(avg, blue, 1) {
		t.Errorf("one pixel: %v, %v", avg, err)
	}
	// A file is read as its bytes are.
	path := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(path, upright, 0o600); err != nil {
		t.Fatal(err)
	}
	if fromFile, _, _, err := Colors(path); err != nil || fromFile != avg {
		t.Errorf("from the file %v, from memory %v, %v", fromFile, avg, err)
	}
	if _, _, _, err := ColorsOf([]byte("no image"), 0); err == nil {
		t.Error("bytes that are no image gave colours")
	}
	empty := filepath.Join(t.TempDir(), "empty.jpg")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := Colors(empty); !errors.Is(err, ErrEmpty) {
		t.Errorf("an empty file: %v", err)
	}
	if _, _, _, err := ColorsOf(nil, 0); !errors.Is(err, ErrEmpty) {
		t.Errorf("no bytes: %v", err)
	}
}

func TestSheetLaysPicturesOutAndLeavesTheUnreadableEmpty(t *testing.T) {
	start(t)
	solid := func(w, h int, c color.Color) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	red, blue := solid(40, 20, color.NRGBA{R: 255, A: 255}), solid(20, 400, color.NRGBA{B: 255, A: 255})
	sheet, drawn, err := Sheet([][]byte{red, nil, []byte("no picture"), blue}, 3, 16)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(drawn, []bool{true, false, false, true}) {
		t.Errorf("drawn %v", drawn)
	}
	img, err := load(sheet, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()
	pixels, err := img.ToGoImage()
	if err != nil || pixels.Bounds() != image.Rect(0, 0, 48, 32) {
		t.Fatalf("%v, %v", pixels.Bounds(), err)
	}
	for _, c := range []struct {
		x, y       int
		r, b, seen bool
	}{{8, 8, true, false, true}, {24, 8, false, false, false}, {40, 8, false, false, false}, {8, 24, false, true, true}} {
		r, _, b, a := pixels.At(c.x, c.y).RGBA()
		if (a > 0xf000) != c.seen || (a > 0 && r > 0x8000) != c.r || (a > 0 && b > 0x8000) != c.b {
			t.Errorf("at %d, %d: r %x b %x a %x", c.x, c.y, r, b, a)
		}
	}
	if _, _, err := Sheet(nil, 8, 64); !errors.Is(err, ErrBadOptions) {
		t.Errorf("no pictures: %v", err)
	}
}
