package assetfiles

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"server/internal/storage"
	"server/internal/storage/artifact"
	"server/internal/storage/locations"
	"server/internal/work/pipeline"

	"github.com/google/uuid"
)

// Resolver opens an asset's present original;
// [server/internal/storage/locations.Resolver] is the production one.
type Resolver interface {
	OpenAsset(context.Context, uuid.UUID) (*locations.OpenedMedia, error)
}

// VariantQuery is the query parameter that pins which representation a
// web-media URL serves.
//
// A web-media endpoint answers with the transcoded derivative once it is
// published and with the original before that. A media element fetches its
// source in byte ranges over its whole lifetime and never revalidates the
// entity between them, so a URL that changes representation mid-playback
// hands the decoder bytes (or a 416) from a different file: a track that
// started as its original FLAC/AAC hangs on its next range request once the
// MP3 lands. An unpinned request therefore redirects to a URL naming the
// representation it would serve now, and a pinned URL only ever serves that
// representation.
const VariantQuery = "variant"

// Variant is one representation of a web-media URL.
type Variant string

const (
	// Web is the published transcoded derivative.
	Web Variant = "web"
	// Original is the original file.
	Original Variant = "original"
)

// OpenVariant opens the requested representation of the asset assetID, whose
// content is contentID. An empty variant prefers the published derivative
// named by suffix (such as "_web.mp3") and falls back to the original; the
// returned variant names the one opened. A pinned web variant whose
// derivative does not exist reports [fs.ErrNotExist].
func OpenVariant(ctx context.Context, resolver Resolver, assetID, contentID uuid.UUID, suffix string, variant Variant) (*storage.RepositoryFS, *os.File, Variant, error) {
	if resolver == nil {
		return nil, nil, "", locations.ErrAssetUnavailable
	}
	opened, err := resolver.OpenAsset(ctx, assetID)
	if err != nil {
		return nil, nil, "", err
	}
	if variant != Original && contentID != uuid.Nil {
		privatePath, parseErr := (artifact.Identity{SourceFence: contentID.String(), Stage: "transcode", PipelineVersion: pipeline.AssetPipelineVersion, Name: strings.TrimPrefix(suffix, "_")}).Path()
		if parseErr != nil {
			_ = opened.Close()
			return nil, nil, "", parseErr
		}
		file, openErr := opened.Repository.OpenPrivate(privatePath)
		if openErr == nil {
			_ = opened.File.Close()
			opened.File = nil
			repositoryFS := opened.Repository
			opened.Repository = nil
			return repositoryFS, file, Web, nil
		}
		if !errors.Is(openErr, fs.ErrNotExist) {
			_ = opened.Close()
			return nil, nil, "", openErr
		}
	}
	if variant == Web {
		_ = opened.Close()
		return nil, nil, "", fs.ErrNotExist
	}
	repositoryFS := opened.Repository
	file := opened.File
	opened.Repository = nil
	opened.File = nil
	return repositoryFS, file, Original, nil
}

// AudioContentType is the Content-Type of an audio asset's original: its
// recorded MIME type, else the type its filename extension names, else
// application/octet-stream.
func AudioContentType(mimeType, filename string) string {
	if strings.TrimSpace(mimeType) != "" {
		return mimeType
	}
	if contentType := mime.TypeByExtension(filepath.Ext(filename)); contentType != "" {
		return contentType
	}
	return "application/octet-stream"
}

// WriteZipEntry streams the original of asset assetID into zipWriter under
// filename, made unique among the names already in archiveNames.
func WriteZipEntry(ctx context.Context, resolver Resolver, zipWriter *zip.Writer, archiveNames map[string]int, assetID uuid.UUID, filename string) error {
	if resolver == nil {
		return locations.ErrAssetUnavailable
	}
	opened, err := resolver.OpenAsset(ctx, assetID)
	if err != nil {
		return err
	}
	defer opened.Close()

	entry, err := zipWriter.Create(uniqueArchiveName(archiveNames, filename))
	if err != nil {
		return err
	}
	_, err = io.Copy(entry, opened.File)
	return err
}

// uniqueArchiveName returns a filesystem-safe, collision-free archive entry
// name for filename, tracking names already used in seen.
func uniqueArchiveName(seen map[string]int, filename string) string {
	name := filepath.Base(strings.TrimSpace(filename))
	if name == "." || name == ".." || name == string(filepath.Separator) || name == "" {
		name = "asset"
	}

	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" {
		stem = "asset"
	}

	candidate := name
	for index := 2; seen[candidate] > 0; index++ {
		candidate = fmt.Sprintf("%s (%d)%s", stem, index, ext)
	}
	seen[candidate] = 1
	return candidate
}
