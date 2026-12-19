package raw

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"lumilio.dev/server/internal/native/vips"
)

func start(t testing.TB) {
	t.Helper()
	if err := vips.Start(nil); err != nil {
		t.Fatal(err)
	}
}

func jpegOf(t testing.TB, w, h int) []byte {
	t.Helper()
	start(t)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 7, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestFormatOfTable(t *testing.T) {
	cases := map[string]Format{
		"a.CR2": "CR2", "b.cr3": "CR3", "c.NEF": "NEF", "d.arw": "ARW", "e.dng": "DNG",
		"f.orf": "ORF", "g.rw2": "RW2", "h.pef": "PEF", "i.raf": "RAF", "j.mrw": "MRW",
		"k.srw": "SRW", "l.rwl": "RWL", "m.x3f": "X3F",
		"n.jpg": FormatUnknown, "o": FormatUnknown, "": FormatUnknown, "p.cr2.jpg": FormatUnknown,
		"/dir.cr2/file": FormatUnknown,
	}
	for name, want := range cases {
		if got := FormatOf(name); got != want {
			t.Errorf("FormatOf(%q) = %s, want %s", name, got, want)
		}
		if IsRAW(name) != (want != FormatUnknown) {
			t.Errorf("IsRAW(%q)", name)
		}
	}
}

func TestAngleOfTable(t *testing.T) {
	want := map[int]int{0: 0, 1: 0, 2: 0, 3: 180, 4: 0, 5: 270, 6: 90, 7: 0, 8: 0, -1: 0}
	for flip, deg := range want {
		if got := AngleOf(flip); got != deg {
			t.Errorf("AngleOf(%d) = %d, want %d", flip, got, deg)
		}
	}
}

type fake struct {
	emb       []byte
	embErr    error
	flip      int
	flipErr   error
	tiff      []byte
	tiffErr   error
	rendered  int
	embCalled int
}

func (f *fake) EmbeddedPreview(string) ([]byte, error) { f.embCalled++; return f.emb, f.embErr }
func (f *fake) Flip(string) (int, error)               { return f.flip, f.flipErr }
func (f *fake) RenderTIFF(string) ([]byte, error)      { f.rendered++; return f.tiff, f.tiffErr }

func TestMakePreviewTable(t *testing.T) {
	big := jpegOf(t, 1000, 700)
	small := jpegOf(t, 300, 200)
	render := jpegOf(t, 900, 650) // any decodable image stands for the TIFF
	boom := errors.New("boom")
	cases := []struct {
		name         string
		f            fake
		file         string
		wantErr      error
		wantEmbedded bool
		wantRender   int
		wantW, wantH int
	}{
		{"embedded accepted", fake{emb: big}, "x.cr2", nil, true, 0, 1000, 700},
		{"embedded rotated by flip 6", fake{emb: big, flip: 6}, "x.NEF", nil, true, 0, 700, 1000},
		{"embedded rotated by flip 3 keeps shape", fake{emb: big, flip: 3}, "x.arw", nil, true, 0, 1000, 700},
		{"flip unreadable leaves it unrotated", fake{emb: big, flip: 6, flipErr: boom}, "x.dng", nil, true, 0, 1000, 700},
		{"embedded too small renders", fake{emb: small, tiff: render}, "x.cr2", nil, false, 1, 900, 650},
		{"embedded missing renders", fake{embErr: boom, tiff: render}, "x.cr2", nil, false, 1, 900, 650},
		{"embedded not a jpeg renders", fake{emb: bytes.Repeat([]byte{1}, 50), tiff: render}, "x.cr2", nil, false, 1, 900, 650},
		{"embedded truncated renders", fake{emb: big[:len(big)/2], tiff: render}, "x.cr2", nil, false, 1, 900, 650},
		{"render is not rotated", fake{embErr: boom, flip: 6, tiff: render}, "x.cr2", nil, false, 1, 900, 650},
		{"render fails", fake{embErr: boom, tiffErr: boom}, "x.cr2", boom, false, 1, 0, 0},
		{"not raw", fake{emb: big}, "x.jpg", ErrNotRAW, false, 0, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.f
			p, err := MakePreview(&f, "/p", c.file, DefaultOptions())
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err = %v, want %v", err, c.wantErr)
			}
			if f.rendered != c.wantRender {
				t.Fatalf("renders = %d, want %d", f.rendered, c.wantRender)
			}
			if err != nil {
				return
			}
			if p.Embedded != c.wantEmbedded || p.Width != c.wantW || p.Height != c.wantH {
				t.Fatalf("got embedded=%v %dx%d", p.Embedded, p.Width, p.Height)
			}
			if len(p.JPEG) < 3 || p.JPEG[0] != 0xFF || p.JPEG[1] != 0xD8 {
				t.Fatal("result is not a JPEG")
			}
		})
	}
	// A render libvips cannot decode fails the preview.
	bad := fake{embErr: boom, tiff: []byte("junk")}
	if _, err := MakePreview(&bad, "/p", "x.cr2", DefaultOptions()); err == nil {
		t.Fatal("undecodable render accepted")
	}
	// A not-RAW name is refused before libraw is asked anything.
	f := fake{emb: big}
	_, _ = MakePreview(&f, "/p", "x.jpg", DefaultOptions())
	if f.embCalled != 0 {
		t.Fatal("libraw asked about a non-RAW name")
	}
}

func rawFile(t *testing.T, content []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.cr2")
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMakePreviewHeaderJPEG(t *testing.T) {
	big := jpegOf(t, 1000, 700)
	small := jpegOf(t, 300, 200)
	render := jpegOf(t, 900, 650)
	boom := errors.New("boom")
	pad := []byte("II*\x00\x08\x00\x00\x00 container header")
	withHeader := func(j []byte) []byte { return append(append([]byte{}, pad...), j...) }
	cases := []struct {
		name         string
		f            fake
		content      []byte
		wantEmbedded bool
		wantRender   int
		wantW, wantH int
	}{
		{"libraw preview fails, header jpeg used", fake{embErr: boom, tiff: render}, withHeader(big), true, 0, 1000, 700},
		{"libraw cannot open, header jpeg rotated", fake{embErr: boom, flip: 6, tiff: render}, withHeader(big), true, 0, 700, 1000},
		{"libraw preview too small, header jpeg used", fake{emb: small, tiff: render}, withHeader(big), true, 0, 1000, 700},
		{"libraw preview wins over header", fake{emb: big, tiff: render}, withHeader(jpegOf(t, 900, 800)), true, 0, 1000, 700},
		{"header jpeg too small renders", fake{embErr: boom, tiff: render}, withHeader(small), false, 1, 900, 650},
		{"header jpeg truncated renders", fake{embErr: boom, tiff: render}, withHeader(big[:len(big)/2]), false, 1, 900, 650},
		{"no jpeg in header renders", fake{embErr: boom, tiff: render}, append(bytes.Repeat([]byte{1}, 2000), big...), false, 1, 900, 650},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.f
			p, err := MakePreview(&f, rawFile(t, c.content), "x.cr2", DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}
			if f.rendered != c.wantRender || p.Embedded != c.wantEmbedded || p.Width != c.wantW || p.Height != c.wantH {
				t.Fatalf("renders=%d embedded=%v %dx%d", f.rendered, p.Embedded, p.Width, p.Height)
			}
		})
	}
}

func TestHeaderJPEGBounds(t *testing.T) {
	j := jpegOf(t, 64, 64)
	got, err := headerJPEGOf(rawFile(t, append([]byte("hdr"), append(append([]byte{}, j...), "trailing"...)...)))
	if err != nil || !bytes.Equal(got, j) {
		t.Fatalf("whole jpeg: %d bytes, %v", len(got), err)
	}
	if _, err := headerJPEGOf(rawFile(t, []byte("no marker here"))); err == nil {
		t.Fatal("jpeg from nothing")
	}
	if _, err := headerJPEGOf(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("jpeg from missing file")
	}
}

func TestLibrawRefusesNonRAW(t *testing.T) {
	start(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	p := filepath.Join(t.TempDir(), "not.cr2")
	if err := os.WriteFile(p, []byte("this is not a raw file"), 0o600); err != nil {
		t.Fatal(err)
	}
	var l Libraw
	if _, err := l.EmbeddedPreview(p); err == nil {
		t.Fatal("preview of garbage")
	}
	if _, err := l.Flip(p); err == nil {
		t.Fatal("flip of garbage")
	}
	if _, err := l.RenderTIFF(p); err == nil {
		t.Fatal("render of garbage")
	}
	if _, err := l.EmbeddedPreview(filepath.Join(t.TempDir(), "missing.cr2")); err == nil {
		t.Fatal("preview of missing file")
	}
	left, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("temp render file left behind: %v", left)
	}
	if _, err := MakePreview(l, p, "not.cr2", DefaultOptions()); err == nil {
		t.Fatal("MakePreview of garbage")
	}
}
