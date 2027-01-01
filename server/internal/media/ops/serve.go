package ops

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"slices"
	"strings"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/media"
	"lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/native/raw"
	"lumilio.dev/server/internal/native/vips"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
)

// Original answers GET and HEAD /api/v1/assets/{id}/original: the file as the
// catalog recorded it, inline, with its recorded media type. The Asset may be in
// any lifecycle state; one whose original cannot be opened now is refused by
// media.Availability before any file is touched (INV-16). The file is opened by
// Serve, once, at the first of its places that opens.
func (s *Reads) Original(r *catalog.Reader, dl wait.Deadline, req Request, aid id.ID) (Stream, error) {
	sl, err := s.located(r, dl, req, aid)
	if err != nil {
		return Stream{}, err
	}
	l := sl.Value
	if err := available(l); err != nil {
		return Stream{}, err
	}
	return Stream{at: targets(l.Places, sl.Cutover), whole: true, name: l.OriginalFilename, kind: kindOriginal,
		headers: func(media.Observed) []media.Field { return media.OriginalHeaders(l.MimeType, l.OriginalFilename) }}, nil
}

// Thumbnail answers GET and HEAD /api/v1/assets/{id}/thumbnail: the artifact of
// the size, which the Asset keeps in the Repository the row names. It asks no
// availability: a thumbnail of a trashed Asset is served while its file is
// there (legacy: registerThumbnail). A Repository that cannot be read is the
// old unresolved answer; the row's reachability is decided by repofs after
// the barrier admitted the handle (amendment 529), and an absent file is not
// found, when Serve opens it.
func (s *Reads) Thumbnail(r *catalog.Reader, dl wait.Deadline, req Request, aid id.ID, size pipeline.ThumbnailSize, ifNoneMatch string) (Stream, error) {
	sc, err := s.access(r, dl, req, aid)
	if err != nil {
		return Stream{}, err
	}
	st, err := s.cfg.Catalog.Thumbnail(r, s.cfg.Stamper, dl, sc, aid, size)
	t := st.Value
	switch {
	case errors.Is(err, store.ErrNoAsset), errors.Is(err, store.ErrNoThumbnail):
		return Stream{}, problem.Refuse(problem.AboutNotFound, err)
	case errors.Is(err, storage.ErrRepositoryNotFound):
		return Stream{}, unresolved(fmt.Errorf("%w: %w", errUnresolved, err))
	case err != nil:
		return Stream{}, err
	}
	path, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: t.Fence.String(), Stage: derivativesStage, PipelineVersion: t.Version, Name: t.Name})
	if err != nil {
		return Stream{}, err
	}
	return Stream{at: []target{{repo: handle(t.Repository, st.Cutover), path: path}}, name: t.Name, kind: kindThumbnail,
		validator: media.Validator{On: true, Asset: aid, Size: t.Size, IfNoneMatch: ifNoneMatch},
		headers:   func(o media.Observed) []media.Field { return media.ThumbnailHeaders(aid, t.Size, t.MimeType, o) }}, nil
}

// maxSmall bounds a small thumbnail that is read whole.
const maxSmall = 8 << 20

// Sheet answers GET /api/v1/assets/thumbnail-sheet: the small thumbnails of
// Assets of the one who asks, an administrator's own too, on one picture
// (vips.Sheet). An Asset that is someone else's, is not there, or has no
// thumbnail that can be read now leaves its square empty, and whole is false:
// the answer can be another one later. Each read has a deadline of its own.
func (s *Reads) Sheet(r *catalog.Reader, streams Streams, deadline func() wait.Deadline, req Request, assets []id.ID) (sheet []byte, whole bool, err error) {
	subject, err := s.subject(r, deadline(), req)
	if err != nil {
		return nil, false, err
	}
	pictures := make([][]byte, len(assets))
	for i, aid := range assets {
		if pictures[i], err = s.small(r, streams, deadline(), owner.Of(subject.User), aid); err != nil {
			return nil, false, err
		}
	}
	// Nobody waits for the answer to a request that was given up.
	if err := deadline().Err(); err != nil {
		return nil, false, err
	}
	sheet, drawn, err := vips.Sheet(pictures, media.SheetAcross, media.SheetEdge)
	return sheet, !slices.Contains(drawn, false), err
}

// small reads the small thumbnail of an Asset, nil for none that can be read.
func (s *Reads) small(r *catalog.Reader, streams Streams, dl wait.Deadline, sc owner.Scope, aid id.ID) ([]byte, error) {
	st, err := s.cfg.Catalog.Thumbnail(r, s.cfg.Stamper, dl, sc, aid, pipeline.Small)
	switch {
	case errors.Is(err, store.ErrNoAsset), errors.Is(err, store.ErrNoThumbnail), errors.Is(err, storage.ErrRepositoryNotFound):
		return nil, nil
	case err != nil:
		return nil, err
	}
	t := st.Value
	path, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: t.Fence.String(), Stage: derivativesStage, PipelineVersion: t.Version, Name: t.Name})
	if err != nil {
		return nil, err
	}
	data, err := streams.ReadAll(handle(t.Repository, st.Cutover), path, maxSmall)
	if err != nil {
		s.log.Debug("thumbnail left out of a sheet", "asset", aid, "err", err)
		return nil, nil
	}
	return data, nil
}

// The artifact stages of the asset pipeline (legacy: storage/artifact StageDerivatives and
// the transcode stage), and the names of the web files.
const (
	derivativesStage = "derivatives"
	transcodeStage   = "transcode"
)

// WebKind is the kind of Asset a web-media route serves.
type WebKind uint8

// The two kinds.
const (
	WebVideo WebKind = iota + 1
	WebAudio
)

func (k WebKind) assetType() asset.Type {
	if k == WebAudio {
		return asset.Audio
	}
	return asset.Video
}

func (k WebKind) fileName() string {
	if k == WebAudio {
		return "web.mp3"
	}
	return "web.mp4"
}

func (k WebKind) noun() string {
	if k == WebAudio {
		return "audio"
	}
	return "a video"
}

// Web is the answer of a web-media route: the redirect to the pinned URL when
// the request names no variant, else the file.
type Web struct {
	// Redirect is the variant the unpinned URL redirects to, empty when Stream
	// is the answer.
	Redirect media.Variant
	Stream   Stream
}

// Web answers GET and HEAD /api/v1/assets/{id}/video/web and .../audio/web (I-3,
// DESIGN 9.5). Without a variant it names the representation the URL would
// serve now (media.Choose) and redirects to it; with one it serves that
// representation or refuses, and never the other. The Asset must be of the
// route's kind (400, after the owner and before the availability) and have an
// original that can be opened (INV-16); the derivative is the one in the
// Repository the original opens in (legacy: assetfiles.OpenVariant).
//
// The original variant is the original, served by Serve under one handle.
// The web variant and the unpinned URL open the original and then the
// derivative under one admitted handle per place, as the old OpenVariant held
// one RepositoryFS across both opens (amendment 528): the web variant when
// Serve serves it, the unpinned URL here, to observe the derivative. An Asset
// with no content has no derivative: its original is opened alone, and the
// web variant is not found and the unpinned URL redirects to the original
// (legacy: assetfiles.go:66-90).
func (s *Reads) Web(r *catalog.Reader, streams Streams, dl wait.Deadline, req Request, aid id.ID, kind WebKind, variant media.Variant) (Web, error) {
	sl, err := s.located(r, dl, req, aid)
	if err != nil {
		return Web{}, err
	}
	l := sl.Value
	if l.Type != kind.assetType() {
		return Web{}, problem.Refuse(problem.AboutBadRequest, errors.New("asset is not "+kind.noun()))
	}
	if err := available(l); err != nil {
		return Web{}, err
	}
	at := targets(l.Places, sl.Cutover)
	if variant == media.Original {
		typ := media.WebVideoType
		if kind == WebAudio {
			typ = media.AudioContentType(l.MimeType, l.OriginalFilename, mime.TypeByExtension)
		}
		return Web{Stream: Stream{at: at, whole: true, name: l.OriginalFilename, kind: kindOriginal,
			headers: func(media.Observed) []media.Field { return media.WebHeaders(typ) }}}, nil
	}
	transcoded := !l.Content.IsZero()
	var derivative repofs.Path
	if transcoded {
		if derivative, err = repofs.ArtifactPath(repofs.ArtifactID{SourceFence: l.Content.String(), Stage: transcodeStage, PipelineVersion: pipeline.Version, Name: kind.fileName()}); err != nil {
			return Web{}, err
		}
	}
	if variant == media.Web && transcoded {
		typ := media.WebVideoType
		if kind == WebAudio {
			typ = media.WebAudioType
		}
		return Web{Stream: Stream{at: at, whole: true, name: l.OriginalFilename, kind: kindWeb, derivative: derivative, web: true,
			headers: func(media.Observed) []media.Field { return media.WebHeaders(typ) }}}, nil
	}
	// The literal records what it saw in locals, mapped once WithHandle returned
	// (rule no-wait-holding-handle).
	var seenWeb media.Observed
	var failed error
	if _, err := open(at, true, func(repo repofs.Repo, p repofs.Path, seen *media.Observed) error {
		return streams.WithHandle(repo, func(h repofs.Handle) error {
			if err := h.Stream(p, func(_ io.ReadSeeker, size, mtimeNs int64) error {
				media.Observe(seen, size, mtimeNs)
				return nil
			}); err != nil || !transcoded {
				return err
			}
			failed = h.Stream(derivative, func(_ io.ReadSeeker, size, mtimeNs int64) error {
				media.Observe(&seenWeb, size, mtimeNs)
				return nil
			})
			return nil
		})
	}); err != nil {
		return Web{}, refuse(kindOriginal, err)
	}
	switch {
	case !transcoded && variant == media.Web:
		return Web{}, problem.Refuse(problem.AboutNotFound, fs.ErrNotExist)
	case !transcoded:
		return Web{Redirect: media.Original}, nil
	case failed == nil:
		return Web{Redirect: media.Choose(true)}, nil
	case errors.Is(failed, fs.ErrNotExist) && !seenWeb.Seen:
		return Web{Redirect: media.Choose(false)}, nil
	}
	return Web{}, refuse(kindWeb, failed)
}

// Exported is a re-encoded photo, ready to be written.
type Exported struct {
	Data []byte
	MIME string
	// Name is the file name of the download.
	Name string
}

// Export answers GET /api/v1/assets/{id}/export: the photo re-encoded to the
// requested format, bounded in size, with its orientation applied (legacy:
// registerExport). The format was checked before the Asset was looked up (the
// http package). It asks no availability and reads no more than the original
// (INV-77): the first present file that opens is read under its one handle,
// whole, or for a RAW file its preview is made from it under WithPinned. A
// file that opens and is no image (a clip or a track included), and a preview
// that cannot be made, is 422; a file that opens and cannot be read is 500; an
// Asset none of whose files opens is the old unresolved answer.
func (s *Reads) Export(r *catalog.Reader, streams Streams, dl wait.Deadline, req Request, aid id.ID, x media.ExportRequest) (Exported, error) {
	sl, err := s.located(r, dl, req, aid)
	if err != nil {
		return Exported{}, err
	}
	l := sl.Value
	filename, isRAW := l.OriginalFilename, raw.IsRAW(l.OriginalFilename)
	var source []byte
	seen, err := open(targets(l.Places, sl.Cutover), true, func(repo repofs.Repo, p repofs.Path, seen *media.Observed) error {
		if isRAW {
			return streams.WithPinned(repo, p, func(abs string) error {
				media.Observe(seen, 0, 0)
				preview, err := raw.MakePreview(raw.Libraw{}, abs, filename, raw.DefaultOptions())
				if err != nil {
					return err
				}
				source = preview.JPEG
				return nil
			})
		}
		return streams.WithStream(repo, p, func(f io.ReadSeeker, size, mtimeNs int64) error {
			media.Observe(seen, size, mtimeNs)
			data, err := io.ReadAll(f)
			source = data
			return err
		})
	})
	switch {
	case err != nil && seen.Seen && isRAW:
		return Exported{}, problem.Refuse(problem.AboutUnprocessableEntity, err) // legacy: OpenPhoto failed
	case err != nil && seen.Seen:
		return Exported{}, err // legacy: the source's io.ReadAll failed
	case err != nil:
		return Exported{}, refuse(kindExport, err)
	}
	out, err := vips.Export(source, x.Format.Names[0], x.Quality, x.MaxWidth, x.MaxHeight)
	if err != nil {
		return Exported{}, problem.Refuse(problem.AboutUnprocessableEntity, err)
	}
	if err := media.VerifyExport(out.MIME); err != nil {
		return Exported{}, err
	}
	return Exported{Data: out.Data, MIME: out.MIME, Name: media.ExportName(l.OriginalFilename, x.Filename, out.Ext)}, nil
}

// Entry is one original of an archive.
type Entry struct {
	filename string
	located  access.Stamped[store.Located]
}

// ArchiveEntry is one asset_id's pre-check of POST /api/v1/assets/download
// (legacy: assetmedia.go:543-551): the trimmed id parses (400), the Asset is
// found (404) and the request may read it (401, 403, the media token or the
// session), and its original is available (409, INV-16), before the first
// byte of the archive is written, so a refusal is a Problem and not a broken
// archive. dl bounds this id's reads only: the handler runs the loop, one
// ReadSnapshot per id (DESIGN 6.5, 9.5, amendment 531). The entry keeps the
// Stamped places its own Locate read.
func (s *Reads) ArchiveEntry(r *catalog.Reader, dl wait.Deadline, req Request, raw string) (Entry, error) {
	aid, err := id.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Entry{}, problem.Refuse(problem.AboutBadRequest, err)
	}
	l, err := s.located(r, dl, req, aid)
	if err != nil {
		return Entry{}, err
	}
	if err := available(l.Value); err != nil {
		return Entry{}, err
	}
	return Entry{filename: l.Value.OriginalFilename, located: l}, nil
}

// WriteArchive writes the originals of entries to w as a zip archive, each
// under a name unique in the archive. Each original is opened once, at the
// first of its places that opens, and its handle is held while it is copied
// (legacy: assetfiles.WriteZipEntry). The response has begun, so a failure ends
// the archive where it is and is logged (legacy: the stream's goroutine).
func (s *Reads) WriteArchive(streams Streams, w io.Writer, entries []Entry) {
	zw := zip.NewWriter(w)
	names := media.ArchiveNames{}
	for _, e := range entries {
		if err := s.writeEntry(streams, zw, names, e); err != nil {
			s.log.Warn("asset download: an original was not written to the archive", "asset", e.located.Value.Asset.String(), "err", err)
			_ = zw.Close()
			return
		}
	}
	if err := zw.Close(); err != nil {
		s.log.Warn("asset download: the archive was not finished", "err", err)
	}
}

func (s *Reads) writeEntry(streams Streams, zw *zip.Writer, names media.ArchiveNames, e Entry) error {
	entry := &zipEntry{zw: zw, filename: e.filename, names: names}
	if _, err := open(targets(e.located.Value.Places, e.located.Cutover), true, func(repo repofs.Repo, p repofs.Path, seen *media.Observed) error {
		return streams.WithStream(repo, p, func(f io.ReadSeeker, size, mtimeNs int64) error {
			media.Observe(seen, size, mtimeNs)
			_, err := io.Copy(entry, f)
			return err
		})
	}); err != nil {
		return err
	}
	_, err := entry.Write(nil) // an empty original wrote nothing: its entry is made now
	return err
}

// zipEntry is the archive entry of one original, made at its first write: after
// the original opened, as the old WriteZipEntry made it, so an original that
// does not open leaves no entry behind.
type zipEntry struct {
	zw       *zip.Writer
	filename string
	names    media.ArchiveNames
	w        io.Writer
}

func (e *zipEntry) Write(p []byte) (int, error) {
	if e.w == nil {
		w, err := e.zw.Create(e.names.Unique(e.filename))
		if err != nil {
			return 0, err
		}
		e.w = w
	}
	if len(p) == 0 {
		return 0, nil
	}
	return e.w.Write(p)
}
