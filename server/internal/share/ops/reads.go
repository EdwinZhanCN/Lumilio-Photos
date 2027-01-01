package ops

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"path"
	"strings"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/media"
	mediastore "lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/store"
	"lumilio.dev/server/internal/storage"
)

// ReadsConfig is what NewReads needs.
type ReadsConfig struct {
	Catalog ReadCatalog
	Clock   clock.Clock
	Keys    Keys
	// Stamper stamps the reads of an Asset's places with the cutover sequence a
	// handle on one of them carries (access.View, DESIGN 11, amendment 530).
	Stamper access.Stamper
	Log     *slog.Logger
}

// Reads is the unit's read operations; it holds no writer (DESIGN 9.3, INV-77).
type Reads struct {
	cfg ReadsConfig
	log *slog.Logger
}

// NewReads returns the read operations.
func NewReads(cfg ReadsConfig) *Reads {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Reads{cfg: cfg, log: log}
}

// Now is the clock's instant, for the name of an archive.
func (s *Reads) Now() time.Time { return s.cfg.Clock.Now() }

// Links is GET /share-links: the caller's own links, newest first.
func (s *Reads) Links(r *catalog.Reader, dl wait.Deadline, user owner.UserID) ([]share.Link, error) {
	all, err := s.cfg.Catalog.List(r, dl, owner.Of(user))
	for i := range all {
		all[i] = s.cfg.Keys.addressed(all[i], s.Now())
	}
	return all, refuse(err)
}

// Link is GET /share-links/{id}: one of the caller's links in any state.
func (s *Reads) Link(r *catalog.Reader, dl wait.Deadline, user owner.UserID, raw string) (share.Link, error) {
	link, err := linkID(raw)
	if err != nil {
		return share.Link{}, err
	}
	l, err := s.cfg.Catalog.Get(r, dl, owner.Of(user), link)
	return s.cfg.Keys.addressed(l, s.Now()), refuse(err)
}

// grant is the token read of every public route.
func (s *Reads) grant(r *catalog.Reader, dl wait.Deadline, token string) (store.Grant, error) {
	return resolveToken(s.cfg.Catalog, r, dl, s.cfg.Clock, s.cfg.Keys, token)
}

// inShare authorizes the Asset raw names against the snapshot before any media
// is touched: one outside the share is as missing as an unknown one (legacy:
// resolveAsset).
func inShare(g store.Grant, raw string) (id.ID, error) {
	aid, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, notFound(err)
	}
	if !g.Link().Has(aid) {
		return id.ID{}, notFound(errors.New("asset not in share"))
	}
	return aid, nil
}

// Page is one page of a public share's asset list.
type Page struct {
	Assets []assetstore.Asset
	Total  int64
	Limit  int
	Offset int
}

// Defaults and bounds of a page (legacy: public.go).
const (
	defaultLimit = 50
	maxLimit     = 200
)

// Page is POST /public/shares/{token}/assets/list: the snapshot's media items in
// date order, browse-only. A missing or out of range limit is 50 and a negative
// offset is 0; a body that gave none is the first page.
func (s *Reads) Page(r *catalog.Reader, dl wait.Deadline, token string, limit, offset int) (Page, error) {
	g, err := s.grant(r, dl, token)
	if err != nil {
		return Page{}, err
	}
	if limit <= 0 || limit > maxLimit {
		limit = defaultLimit
	}
	offset = max(offset, 0)
	page, err := s.cfg.Catalog.Page(r, dl, g, limit, offset)
	if err != nil {
		return Page{}, err
	}
	out := Page{Total: page.TotalVisible, Limit: limit, Offset: offset, Assets: make([]assetstore.Asset, 0, len(page.Items))}
	for _, it := range page.Items {
		if it.Media == nil {
			continue
		}
		out.Assets = append(out.Assets, it.Media.Primary)
	}
	return out, nil
}

// Thumbnail is GET /public/shares/{token}/assets/{assetId}/thumbnail.
func (s *Reads) Thumbnail(r *catalog.Reader, dl wait.Deadline, token, raw string, size pipeline.ThumbnailSize) (Stream, error) {
	g, err := s.grant(r, dl, token)
	if err != nil {
		return Stream{}, err
	}
	aid, err := inShare(g, raw)
	if err != nil {
		return Stream{}, err
	}
	t, err := s.cfg.Catalog.Thumbnail(r, s.cfg.Stamper, dl, g, aid, size)
	return thumbnail(t, err)
}

// thumbnail is the stream of a thumbnail read, or the answer of its failure. A
// row that names no Repository is the internal error, as the old handler
// answered a Repository it could not resolve; every other failure is not found
// (legacy: public.go:200-217). The row's reachability is decided by repofs
// when Serve opens the handle (amendment 529), and the handle carries the
// cutover of the access.View that read t (amendment 530).
func thumbnail(t access.Stamped[mediastore.ThumbnailPlace], err error) (Stream, error) {
	if errors.Is(err, storage.ErrRepositoryNotFound) {
		return Stream{}, err
	}
	if err != nil {
		return Stream{}, notFound(err)
	}
	p := t.Value
	path, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: p.Fence.String(), Stage: derivativesStage, PipelineVersion: p.Version, Name: p.Name})
	if err != nil {
		return Stream{}, notFound(err)
	}
	return Stream{at: []target{{repo: handle(p.Repository, t.Cutover), path: path}}, name: p.Name, kind: kindThumbnail,
		headers: []media.Field{{Name: "Cache-Control", Value: mediaCache}}}, nil
}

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
	return "video"
}

// Web is the answer of a web-media route: the redirect to the pinned URL when
// the request names no variant, else the file.
type Web struct {
	// Redirect is the variant the unpinned URL redirects to; Unpinned when
	// Stream is the answer.
	Redirect media.Variant
	Stream   Stream
}

// Web is GET /public/shares/{token}/assets/{assetId}/web-video and web-audio. The
// order is the old one: the token, the snapshot, the Asset, its kind (400),
// then the original is opened, then the representation is chosen or served
// (legacy: public.go webMedia, assetfiles.OpenVariant).
//
// The original variant is the original, served by Serve under one handle. The
// web variant and the unpinned URL open the original and then the derivative
// under one admitted handle per place, as the old OpenVariant held one
// RepositoryFS across both opens (amendment 528): the web variant when Serve
// serves it, the unpinned URL here, to observe the derivative. An Asset with
// no content has no derivative: its original is opened alone, and the web
// variant is not found and the unpinned URL redirects to the original
// (legacy: assetfiles.go:66-90). Every failure is answered as the old webMedia
// answered OpenVariant's (kindWeb).
func (s *Reads) Web(r *catalog.Reader, streams Streams, dl wait.Deadline, token, raw string, kind WebKind, variant media.Variant) (Web, error) {
	g, err := s.grant(r, dl, token)
	if err != nil {
		return Web{}, err
	}
	aid, err := inShare(g, raw)
	if err != nil {
		return Web{}, err
	}
	sl, err := s.cfg.Catalog.Locate(r, s.cfg.Stamper, dl, g, aid)
	if err != nil {
		return Web{}, notFound(err)
	}
	l := sl.Value
	if l.Type != kind.assetType() {
		return Web{}, problem.Refuse(problem.AboutBadRequest, fmt.Errorf("asset is not %s", kind.noun()))
	}
	// The pinned original obeys the link's flags as Original does, before
	// anything is opened; the contract lists no 403 on these routes (DESIGN
	// 9.5, amendment 566, B-566d). The old webMedia checked neither flag
	// (legacy: public.go:240-258).
	if variant == media.Original && !share.OriginalsAllowed(g.Link()) {
		return Web{}, notFound(errors.New("original downloads are not enabled for this share"))
	}
	at := targets(sl)
	if variant == media.Original {
		contentType := media.WebVideoType
		if kind == WebAudio {
			contentType = media.AudioContentType(l.MimeType, l.OriginalFilename, mime.TypeByExtension)
		}
		return Web{Stream: Stream{at: at, whole: true, name: l.OriginalFilename, kind: kindWeb, headers: webHeaders(contentType)}}, nil
	}
	transcoded := !l.Content.IsZero()
	var derivative repofs.Path
	if transcoded {
		if derivative, err = repofs.ArtifactPath(repofs.ArtifactID{SourceFence: l.Content.String(), Stage: transcodeStage, PipelineVersion: pipeline.Version, Name: kind.fileName()}); err != nil {
			return Web{}, err
		}
	}
	if variant == media.Web && transcoded {
		contentType := media.WebVideoType
		if kind == WebAudio {
			contentType = media.WebAudioType
		}
		return Web{Stream: Stream{at: at, whole: true, name: l.OriginalFilename, kind: kindWeb, derivative: derivative, web: true,
			headers: webHeaders(contentType)}}, nil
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
		return Web{}, refuseOpen(kindWeb, err)
	}
	switch {
	case !transcoded && variant == media.Web:
		return Web{}, notFound(fs.ErrNotExist)
	case !transcoded:
		return Web{Redirect: media.Original}, nil
	case failed == nil:
		return Web{Redirect: media.Choose(true)}, nil
	case errors.Is(failed, fs.ErrNotExist) && !seenWeb.Seen:
		return Web{Redirect: media.Choose(false)}, nil
	}
	return Web{}, refuseOpen(kindWeb, failed)
}

// Original is GET /public/shares/{token}/assets/{assetId}/original: only when
// the link allows downloads and originals, and before the Asset is looked at
// (legacy: public.go:302-326). The file is opened by Serve, once, at the first
// of its places that opens.
func (s *Reads) Original(r *catalog.Reader, dl wait.Deadline, token, raw string) (Stream, error) {
	g, err := s.grant(r, dl, token)
	if err != nil {
		return Stream{}, err
	}
	if !share.OriginalsAllowed(g.Link()) {
		return Stream{}, problem.Refuse(problem.AboutForbidden, share.ErrOriginalsDisabled)
	}
	aid, err := inShare(g, raw)
	if err != nil {
		return Stream{}, err
	}
	sl, err := s.cfg.Catalog.Locate(r, s.cfg.Stamper, dl, g, aid)
	if err != nil {
		return Stream{}, notFound(err)
	}
	l := sl.Value
	return Stream{at: targets(sl), whole: true, name: l.OriginalFilename, kind: kindOriginal, headers: []media.Field{
		{Name: "Cache-Control", Value: noStore},
		{Name: "Content-Type", Value: l.MimeType},
		{Name: "Content-Disposition", Value: fmt.Sprintf("attachment; filename=\"%s\"", l.OriginalFilename)},
	}}, nil
}

// WebVersion is GET /public/shares/{token}/assets/{assetId}/web-version: the
// Asset's web version as a download, on any link that allows downloads (403
// otherwise, before the Asset is looked at). A photo's is its large thumbnail
// (WebP), a video's and an audio's the web file the transcode made. An Asset
// whose web version has not been produced is not found: its original is
// never served in its place.
func (s *Reads) WebVersion(r *catalog.Reader, dl wait.Deadline, token, raw string) (Stream, error) {
	g, err := s.grant(r, dl, token)
	if err != nil {
		return Stream{}, err
	}
	if !g.Link().AllowDownload {
		return Stream{}, problem.Refuse(problem.AboutForbidden, share.ErrDownloadsDisabled)
	}
	aid, err := inShare(g, raw)
	if err != nil {
		return Stream{}, err
	}
	sl, err := s.cfg.Catalog.Locate(r, s.cfg.Stamper, dl, g, aid)
	if err != nil {
		return Stream{}, notFound(err)
	}
	return s.webVersion(r, dl, g, sl)
}

// errNoWebVersion is an Asset whose web version has not been produced.
var errNoWebVersion = errors.New("the asset has no web version")

// webVersion is the Stream of the web version of the Asset sl located: the
// large thumbnail of a photo, read under g, or the web file of a video or an
// audio, opened under the handle of its original as the web route opens it.
// It names the file as the original with the web version's extension.
func (s *Reads) webVersion(r *catalog.Reader, dl wait.Deadline, g store.Grant, sl access.Stamped[mediastore.Located]) (Stream, error) {
	l := sl.Value
	switch l.Type {
	case asset.Photo:
		t, err := s.cfg.Catalog.Thumbnail(r, s.cfg.Stamper, dl, g, l.Asset, pipeline.Large)
		st, err := thumbnail(t, err)
		if err != nil {
			return Stream{}, err
		}
		st.name = webName(l.OriginalFilename, ".webp")
		st.headers = attachment(st.name, pipeline.Large.MimeType())
		return st, nil
	case asset.Video, asset.Audio:
		kind := WebVideo
		if l.Type == asset.Audio {
			kind = WebAudio
		}
		if l.Content.IsZero() {
			return Stream{}, notFound(errNoWebVersion)
		}
		derivative, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: l.Content.String(), Stage: transcodeStage, PipelineVersion: pipeline.Version, Name: kind.fileName()})
		if err != nil {
			return Stream{}, err
		}
		name := webName(l.OriginalFilename, path.Ext(kind.fileName()))
		contentType := media.WebVideoType
		if kind == WebAudio {
			contentType = media.WebAudioType
		}
		return Stream{at: targets(sl), whole: true, name: name, kind: kindWeb, derivative: derivative, web: true,
			headers: attachment(name, contentType)}, nil
	}
	return Stream{}, notFound(errNoWebVersion)
}

// webName is the name of an original's web version: its base name with the
// web version's extension.
func webName(original, ext string) string {
	base := strings.TrimSuffix(original, path.Ext(original))
	if base == "" {
		base = "web"
	}
	return base + ext
}

// attachment are the headers of a download of a file named name.
func attachment(name, contentType string) []media.Field {
	return []media.Field{
		{Name: "Cache-Control", Value: noStore},
		{Name: "Content-Type", Value: contentType},
		{Name: "Content-Disposition", Value: mime.FormatMediaType("attachment", map[string]string{"filename": name})},
	}
}

// Download is a share download's grant, the version it holds and the Assets
// it names, in the order they will be written (DESIGN 9.5, amendment 531).
type Download struct {
	grant   store.Grant
	Version string
	Targets []id.ID
}

// ArchiveTargets is POST /public/shares/{token}/download up to its loop: the
// grant read by the token, the version the archive holds (share.DownloadVersion:
// a link without Allow download is refused 403, and so is a request for
// originals from a link without Include originals), and the Assets it names:
// without a subset the whole snapshot in its own order; with one, the ids of
// it that name an Asset of the share, in the order asked, each at most
// maxTargetRepeats times (Targets; a malformed id or an id outside the share
// is skipped) (amendment 569). dl bounds the grant's read only.
func (s *Reads) ArchiveTargets(r *catalog.Reader, dl wait.Deadline, token string, subset []string, version string) (Download, error) {
	g, err := s.grant(r, dl, token)
	if err != nil {
		return Download{}, err
	}
	v, err := share.DownloadVersion(g.Link(), version)
	switch {
	case errors.Is(err, share.ErrUnknownVersion):
		return Download{}, problem.Refuse(problem.AboutBadRequest, err)
	case err != nil:
		return Download{}, problem.Refuse(problem.AboutForbidden, err)
	}
	return Download{grant: g, Version: v, Targets: Targets(g.Link(), subset)}, nil
}

// ArchiveEntry is one target's pre-check: its Locate under the grant and the
// open of the file the archive will hold, which is let go at once, as the old
// loop opened and closed it (legacy: public.go:372-381). ok is false when
// either fails, and the target is left out, as the old loop's continue: in an
// archive of web versions, an Asset whose web version has not been produced
// is left out, never replaced by its original. dl bounds this target's reads
// only: the handler runs the loop, one ReadSnapshot per target (DESIGN 6.5,
// 9.5, amendment 531). The entry keeps the places its own reads found, and the
// archive opens the file again from them.
func (s *Reads) ArchiveEntry(r *catalog.Reader, streams Streams, dl wait.Deadline, d Download, aid id.ID) (Entry, bool) {
	sl, err := s.cfg.Catalog.Locate(r, s.cfg.Stamper, dl, d.grant, aid)
	if err != nil {
		return Entry{}, false
	}
	if d.Version == share.VersionWeb {
		st, err := s.webVersion(r, dl, d.grant, sl)
		if err != nil {
			return Entry{}, false
		}
		e := Entry{filename: st.name, located: sl, web: &st}
		if err := e.each(streams, func(io.Reader) error { return nil }); err != nil {
			return Entry{}, false
		}
		return e, true
	}
	if _, err := open(targets(sl), true, func(repo repofs.Repo, p repofs.Path, seen *media.Observed) error {
		return streams.WithStream(repo, p, func(_ io.ReadSeeker, size, mtimeNs int64) error {
			media.Observe(seen, size, mtimeNs)
			return nil
		})
	}); err != nil {
		return Entry{}, false
	}
	return Entry{filename: sl.Value.OriginalFilename, located: sl}, true
}

// ArchiveReady is nil when entries holds an entry, else 404 "no downloadable
// files in this share" (legacy: public.go:384-386).
func ArchiveReady(entries []Entry) error {
	if len(entries) == 0 {
		return notFound(errors.New("no downloadable files in this share"))
	}
	return nil
}

// maxTargetRepeats is the most times one download names the same Asset (DESIGN
// 9.5, amendment 569, B-569a).
//
// TODO(port): 2 is the most repeats a recording observes (share-public-read,
// "download with repeated id"); nothing else decides it.
const maxTargetRepeats = 2

// Targets are the Assets of a share a download names: the whole snapshot when
// no id is asked for, else the asked ids that parse, are in the snapshot, and
// have been kept fewer than maxTargetRepeats times, in the order asked.
//
// Deliberate departure from legacy (amendment 569, DESIGN 9.5): the old loop
// kept every repeat (legacy: server/internal/api/sharing/public.go:350-366),
// so one anonymous request could make an archive of unbounded size. A repeat
// past maxTargetRepeats is left out as an id outside the link is; no refusal,
// and the entries' names are unchanged.
func Targets(l share.Link, subset []string) []id.ID {
	if len(subset) == 0 {
		return l.AssetIDs
	}
	out := make([]id.ID, 0, min(len(subset), maxTargetRepeats*len(l.AssetIDs)))
	kept := make(map[id.ID]int)
	for _, raw := range subset {
		aid, err := id.Parse(raw)
		if err != nil {
			continue
		}
		if !l.Has(aid) || kept[aid] >= maxTargetRepeats {
			continue
		}
		kept[aid]++
		out = append(out, aid)
	}
	return out
}

// ArchiveName is the file name of a share's download, from the time it is made.
func ArchiveName(now time.Time) string {
	return fmt.Sprintf("lumilio-share-%s.zip", now.Format("20060102-150405"))
}

// webHeaders are the headers of a web-media representation (legacy: public.go).
func webHeaders(contentType string) []media.Field {
	return []media.Field{
		{Name: "Cache-Control", Value: mediaCache},
		{Name: "Content-Type", Value: contentType},
		{Name: "Accept-Ranges", Value: "bytes"},
	}
}
