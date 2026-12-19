package media

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// ExportFormat is one format an Asset can be exported to: the names that
// select it, its media type and its file extension (legacy: imaging
// exportFormats).
type ExportFormat struct {
	Names []string
	MIME  string
	Ext   string
}

// ExportFormats is the closed set, in the order of the contract's description.
var ExportFormats = []ExportFormat{
	{Names: []string{"jpeg", "jpg"}, MIME: "image/jpeg", Ext: "jpg"},
	{Names: []string{"png"}, MIME: "image/png", Ext: "png"},
	{Names: []string{"webp"}, MIME: "image/webp", Ext: "webp"},
	{Names: []string{"avif"}, MIME: "image/avif", Ext: "avif"},
}

// FormatOf is the export format a name selects, case-insensitively and
// ignoring surrounding space.
func FormatOf(name string) (ExportFormat, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, f := range ExportFormats {
		for _, n := range f.Names {
			if n == name {
				return f, true
			}
		}
	}
	return ExportFormat{}, false
}

// The bounds of the export parameters (legacy: registerExport).
const (
	MaxExportDimension = 60000
	MaxExportQuality   = 100
)

// ExportRequest is a checked export request.
type ExportRequest struct {
	Format ExportFormat
	// Quality is 0 for the encoder's default, else 1 to 100.
	Quality int
	// MaxWidth and MaxHeight are 0 for the source's own size, else 1 to 60000.
	MaxWidth, MaxHeight int
	// Filename is the base name of the download, "" for the original's.
	Filename string
}

// ErrExportFormat is a format outside the closed set.
var ErrExportFormat = errors.New("unsupported export format")

// ParseExport checks the request the router has read: the format is one of the
// set, a quality other than 0 is clamped to 1-100, a dimension to 0-60000.
func ParseExport(format string, quality, maxWidth, maxHeight int64, filename string) (ExportRequest, error) {
	f, ok := FormatOf(format)
	if !ok {
		return ExportRequest{}, fmt.Errorf("%w %q", ErrExportFormat, strings.ToLower(strings.TrimSpace(format)))
	}
	q := int(clamp(quality, 1, MaxExportQuality))
	if quality == 0 {
		q = 0
	}
	return ExportRequest{
		Format: f, Quality: q,
		MaxWidth: int(clamp(maxWidth, 0, MaxExportDimension)), MaxHeight: int(clamp(maxHeight, 0, MaxExportDimension)),
		Filename: filename,
	}, nil
}

func clamp(v, lo, hi int64) int64 { return min(max(v, lo), hi) }

// VerifyExport is INV-77's last check before the response is written: what is
// about to be sent is an image of one of the four export types.
func VerifyExport(mime string) error {
	for _, f := range ExportFormats {
		if f.MIME == mime {
			return nil
		}
	}
	return fmt.Errorf("export is %q, not an exportable image type", mime)
}

// ExportName is the file name of an export: the original's name without its
// extension, or the requested one when it is not blank, `export` when nothing
// is left, then the format's extension (legacy: registerExport).
func ExportName(original, requested, ext string) string {
	base := strings.TrimSuffix(original, path.Ext(original))
	if name := strings.TrimSpace(requested); name != "" {
		base = name
	}
	if strings.TrimSpace(base) == "" {
		base = "export"
	}
	return base + "." + ext
}

// ExportDisposition is the Content-Disposition of an export: attachment, the
// name quoted as Go quotes a string.
func ExportDisposition(name string) string { return fmt.Sprintf("attachment; filename=%q", name) }
