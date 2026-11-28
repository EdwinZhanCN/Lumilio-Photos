package imagesource

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"server/internal/media/imaging"
	"server/internal/media/raw"
)

type Purpose string

const (
	PurposeSemantic Purpose = "semantic"
	PurposeBioClip  Purpose = "bioclip"
	PurposeOCR      Purpose = "ocr"
	PurposeFace     Purpose = "face"
)

// MLImage is an encoded image sent to Home Native inference. Coordinates in a
// response, such as face boxes, are pixels of this image, so face crops are
// cut from the same EncodedSource.
type MLImage struct {
	EncodedSource []byte
	ContentType   string
}

// NewMLImage wraps encoded image bytes and sniffs their media type. The node
// decodes and preprocesses the image itself.
func NewMLImage(source []byte) (*MLImage, error) {
	if len(source) == 0 {
		return nil, fmt.Errorf("ml image source is empty")
	}
	contentType := http.DetectContentType(source)
	if !strings.HasPrefix(contentType, "image/") {
		return nil, fmt.Errorf("ml image source is %s, not an image", contentType)
	}
	return &MLImage{EncodedSource: source, ContentType: contentType}, nil
}

// ReadMLImage reads a whole encoded image for inference.
func ReadMLImage(reader io.Reader) (*MLImage, error) {
	source, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("read ml image source: %w", err)
	}
	return NewMLImage(source)
}

func openRAWPhoto(ctx context.Context, fullPath string, originalFilename string) (io.ReadCloser, error) {
	opts := raw.DefaultProcessingOptions()
	opts.FullRenderTimeout = 30 * time.Second
	opts.PreferEmbedded = true
	opts.Quality = 90

	result, err := raw.NewProcessor(opts).ProcessRAWFromPath(ctx, fullPath, originalFilename)
	if err != nil {
		return nil, fmt.Errorf("process RAW: %w", err)
	}
	if !result.IsRAW {
		return nil, fmt.Errorf("file not detected as RAW")
	}
	if len(result.PreviewData) == 0 {
		return nil, fmt.Errorf("no preview data generated")
	}

	return io.NopCloser(bytes.NewReader(result.PreviewData)), nil
}

// OpenPhoto returns a decodable image source for a photo. RAW files are resolved
// to their embedded preview first, falling back to the RAW processor's full render.
func OpenPhoto(ctx context.Context, fullPath string, originalFilename string) (io.ReadCloser, error) {
	if raw.IsRAWFile(originalFilename) {
		return openRAWPhoto(ctx, fullPath, originalFilename)
	}

	f, err := os.Open(fullPath)
	if err != nil {
		return nil, fmt.Errorf("open photo: %w", err)
	}
	return f, nil
}

// semanticThumbnailBounds is the catalog medium derivative (800px) that
// DBMLImageLoader feeds to semantic_image_embed. Live image search must use
// the same size so query and index vectors share a preprocess.
var semanticThumbnailBounds = [2]int{800, 800}

// PrepareSemanticThumbnail opens a photo the same way ingest does (RAW via
// OpenPhoto) and returns an in-memory medium WebP. Nothing is written to the
// repository thumbnail store.
func PrepareSemanticThumbnail(ctx context.Context, fullPath, originalFilename string) ([]byte, error) {
	reader, err := OpenPhoto(ctx, fullPath, originalFilename)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return encodeSemanticThumbnail(reader)
}

// PrepareSemanticThumbnailBytes builds the same medium WebP from in-memory
// bytes. RAW payloads are staged to a temp file so LibRaw can use a path.
func PrepareSemanticThumbnailBytes(ctx context.Context, source []byte, originalFilename string) ([]byte, error) {
	if len(source) == 0 {
		return nil, fmt.Errorf("empty image source")
	}
	if raw.IsRAWFile(originalFilename) {
		ext := filepath.Ext(originalFilename)
		if ext == "" {
			ext = ".raw"
		}
		tmp, err := os.CreateTemp("", "search-query-*"+ext)
		if err != nil {
			return nil, fmt.Errorf("stage RAW query image: %w", err)
		}
		tmpName := tmp.Name()
		defer os.Remove(tmpName)
		if _, err := tmp.Write(source); err != nil {
			tmp.Close()
			return nil, fmt.Errorf("stage RAW query image: %w", err)
		}
		if err := tmp.Close(); err != nil {
			return nil, fmt.Errorf("stage RAW query image: %w", err)
		}
		return PrepareSemanticThumbnail(ctx, tmpName, originalFilename)
	}
	return encodeSemanticThumbnail(bytes.NewReader(source))
}

func encodeSemanticThumbnail(reader io.Reader) ([]byte, error) {
	var buf bytes.Buffer
	err := imaging.StreamThumbnails(
		reader,
		map[string][2]int{"medium": semanticThumbnailBounds},
		map[string]io.Writer{"medium": &buf},
	)
	if err != nil {
		return nil, err
	}
	if buf.Len() == 0 {
		return nil, fmt.Errorf("empty semantic thumbnail")
	}
	return buf.Bytes(), nil
}
