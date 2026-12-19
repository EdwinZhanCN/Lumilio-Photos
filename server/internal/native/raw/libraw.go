package raw

/*
#cgo pkg-config: libraw_r

#include <libraw/libraw.h>
#include <stdlib.h>
#include <string.h>

// extract_embedded_preview copies libraw's embedded preview of filename.
static int extract_embedded_preview(const char* filename, unsigned char** out_data, size_t* out_size) {
    libraw_data_t* iprc = libraw_init(0);
    if (!iprc) return 1;
    int ret = libraw_open_file(iprc, filename);
    if (ret != LIBRAW_SUCCESS) { libraw_close(iprc); return 2; }
    ret = libraw_unpack_thumb(iprc);
    if (ret != LIBRAW_SUCCESS) { libraw_close(iprc); return 3; }
    libraw_processed_image_t* image = libraw_dcraw_make_mem_thumb(iprc, &ret);
    if (!image) { libraw_close(iprc); return 4; }
    *out_size = image->data_size;
    *out_data = (unsigned char*)malloc(image->data_size ? image->data_size : 1);
    if (!*out_data) { libraw_dcraw_clear_mem(image); libraw_close(iprc); return 5; }
    memcpy(*out_data, image->data, image->data_size);
    libraw_dcraw_clear_mem(image);
    libraw_close(iprc);
    return 0;
}

// get_raw_flip reads the dcraw-style flip code from the header only.
static int get_raw_flip(const char* filename, int* out_flip) {
    libraw_data_t* iprc = libraw_init(0);
    if (!iprc) return 1;
    int ret = libraw_open_file(iprc, filename);
    if (ret != LIBRAW_SUCCESS) { libraw_close(iprc); return 2; }
    *out_flip = iprc->sizes.flip;
    libraw_close(iprc);
    return 0;
}

// render_raw_to_tiff demosaics to 8-bit sRGB with the camera white balance and
// has libraw write a baseline TIFF (libvips decodes TIFF on every platform).
static int render_raw_to_tiff(const char* in_filename, const char* out_filename) {
    libraw_data_t* iprc = libraw_init(0);
    if (!iprc) return 1;
    iprc->params.output_bps = 8;
    iprc->params.output_color = 1;
    iprc->params.use_camera_wb = 1;
    iprc->params.output_tiff = 1;
    int ret = libraw_open_file(iprc, in_filename);
    if (ret != LIBRAW_SUCCESS) { libraw_close(iprc); return 2; }
    ret = libraw_unpack(iprc);
    if (ret != LIBRAW_SUCCESS) { libraw_close(iprc); return 3; }
    ret = libraw_dcraw_process(iprc);
    if (ret != LIBRAW_SUCCESS) { libraw_close(iprc); return 4; }
    ret = libraw_dcraw_ppm_tiff_writer(iprc, out_filename);
    libraw_close(iprc);
    if (ret != LIBRAW_SUCCESS) return 5;
    return 0;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"unsafe"
)

// Libraw is the Reader backed by libraw.
type Libraw struct{}

var _ Reader = Libraw{}

// ErrNoPreview: libraw produced no preview.
var ErrNoPreview = errors.New("raw: libraw produced no preview")

// EmbeddedPreview extracts the embedded preview of the RAW file at path.
func (Libraw) EmbeddedPreview(path string) ([]byte, error) {
	c := C.CString(path)
	defer C.free(unsafe.Pointer(c))
	var data *C.uchar
	var size C.size_t
	if ret := C.extract_embedded_preview(c, &data, &size); ret != 0 {
		return nil, fmt.Errorf("raw: libraw extract preview failed with code %d", int(ret))
	}
	defer C.free(unsafe.Pointer(data))
	if size == 0 {
		return nil, ErrNoPreview
	}
	return C.GoBytes(unsafe.Pointer(data), C.int(size)), nil
}

// Flip is the camera orientation as libraw's flip code (0, 3, 5 or 6).
func (Libraw) Flip(path string) (int, error) {
	c := C.CString(path)
	defer C.free(unsafe.Pointer(c))
	var flip C.int
	if ret := C.get_raw_flip(c, &flip); ret != 0 {
		return 0, fmt.Errorf("raw: libraw read flip failed with code %d", int(ret))
	}
	return int(flip), nil
}

// RenderTIFF fully decodes the RAW file at path and returns a baseline TIFF.
// libraw writes it to a file, which gets a unique name in TMPDIR (B28) and is
// removed before return.
func (Libraw) RenderTIFF(path string) (data []byte, err error) {
	f, err := os.CreateTemp("", "libraw-render-*.tiff")
	if err != nil {
		return nil, fmt.Errorf("raw: temp render file: %w", err)
	}
	out := f.Name()
	if err := f.Close(); err != nil {
		return nil, errors.Join(fmt.Errorf("raw: close temp render file: %w", err), os.Remove(out))
	}
	defer func() {
		if rerr := os.Remove(out); rerr != nil && err == nil && !errors.Is(rerr, os.ErrNotExist) {
			data, err = nil, fmt.Errorf("raw: remove temp render file: %w", rerr)
		}
	}()
	cin := C.CString(path)
	defer C.free(unsafe.Pointer(cin))
	cout := C.CString(out)
	defer C.free(unsafe.Pointer(cout))
	if ret := C.render_raw_to_tiff(cin, cout); ret != 0 {
		return nil, fmt.Errorf("raw: libraw full render failed with code %d", int(ret))
	}
	b, err := os.ReadFile(out)
	if err != nil {
		return nil, fmt.Errorf("raw: read render output: %w", err)
	}
	if len(b) == 0 {
		return nil, errors.New("raw: libraw full render produced no output")
	}
	return b, nil
}
