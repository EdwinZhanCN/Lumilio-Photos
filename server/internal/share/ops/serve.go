package ops

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"

	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/media"
	mediastore "lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// Streams is what a request opens a Repository with: its repofs.Reads. The unit
// has no other capability and no way to change a file (INV-77).
type Streams interface {
	WithHandle(repo repofs.Repo, fn func(h repofs.Handle) error) error
	WithStream(repo repofs.Repo, p repofs.Path, fn func(f io.ReadSeeker, size, mtimeNs int64) error) error
}

var _ Streams = repofs.Reads{}

// Cache-Control of a public share's answers (legacy: public.go).
const (
	// noStore keeps a token-gated response out of every cache.
	noStore = "private, max-age=0, no-store"
	// mediaCache allows short private caching only: a share's media is
	// token-gated, never a permanently public URL.
	mediaCache = "private, max-age=300"
)

// The artifact stages of the asset pipeline: the thumbnails' and the web
// files'.
const (
	derivativesStage = "derivatives"
	transcodeStage   = "transcode"
)

// handle is the Repository as repofs opens it: its row, with the row's
// reachability, which repofs decides after the barrier admitted the handle
// (DESIGN 11, amendment 529), and the cutover of the access.View that read the
// row (amendment 530).
func handle(r storagestore.Repo, cutover repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path,
		Rules:        repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)},
		Cutover:      cutover,
		Reachability: string(r.Reachability)}
}

// isBusy is a handle refused busy: the barrier's admission (a barrier entered,
// a cutover committed after the row was read) or the row's reachability in
// maintenance, which repofs decides after the admission (amendment 529;
// legacy: storage/repository_fs.go:124-139, :176-185).
func isBusy(err error) bool { return errors.Is(err, repofs.ErrBusy) }

// isOffline is the old ErrRepositoryOffline: a row that admits no handle for
// any reason but maintenance, decided by repofs after the admission
// (amendment 529), and a root or marker that cannot be read.
func isOffline(err error) bool { return errors.Is(err, repofs.ErrOffline) }

// errNoFile is an Asset none of whose present files opens (legacy:
// locations.ErrAssetUnavailable): every failure is joined under it.
var errNoFile = errors.New("asset has no available present file")

// kind says which old handler a failure belongs to, so that it is answered as
// that handler answered it (legacy: public.go).
type kind uint8

const (
	// kindOriginal: the original route. A missing file is not found; anything
	// else is the error as it is, an offline Repository and an Asset with no
	// present file among them (legacy: public.go:316-321, which maps only
	// fs.ErrNotExist).
	kindOriginal kind = iota + 1
	// kindWeb: the web media of a video or an audio, its original variant
	// included. Offline is asset/offline, no present file is asset/missing, a
	// missing file is not found (legacy: public.go:247-260, DESIGN 11's table
	// of repofs.ErrOffline's callers).
	kindWeb
	// kindThumbnail: a thumbnail. Any failure of the open, an offline
	// Repository among them, is not found (legacy: public.go:208-217: only an
	// unresolved Repository is not, and that is decided before the open).
	kindThumbnail
)

// refuseOpen is the answer of a failed open. A Repository under a barrier is
// repository/busy whatever the handler would have mapped it to (legacy:
// httpx.Normalize).
func refuseOpen(k kind, err error) error {
	if isBusy(err) {
		return problem.Refuse(problem.RepositoryBusy, err)
	}
	switch k {
	case kindOriginal:
		if errors.Is(err, fs.ErrNotExist) {
			return notFound(err)
		}
	case kindWeb:
		switch {
		case isOffline(err):
			return problem.Refuse(problem.AssetOffline, err)
		case errors.Is(err, errNoFile):
			return problem.Refuse(problem.AssetMissing, err)
		case errors.Is(err, fs.ErrNotExist):
			return notFound(err)
		}
	case kindThumbnail:
		return notFound(err)
	}
	return err
}

// target is one place a file may be opened at: a Repository handle and a path,
// or the reason no handle is opened there (a path that is not a media path, a
// Repository row that cannot be read).
type target struct {
	repo repofs.Repo
	path repofs.Path
	err  error
}

// targets are the places of an Asset's original, in the order media I/O
// prefers, each decided as the old OpenAsset decided it before it opened the
// file (legacy: storage/locations/resolver.go:86-100): the path, then the
// Repository row. The row's reachability is not decided here: repofs decides
// it after the barrier admitted the handle (amendment 529). cutover is that
// of the access.View that read the places (amendment 530).
func targets(l access.Stamped[mediastore.Located]) []target {
	out := make([]target, 0, len(l.Value.Places))
	for _, p := range l.Value.Places {
		path, err := repofs.ParseMedia(p.Path)
		switch {
		case err != nil:
			out = append(out, target{err: err})
		case !p.Found:
			out = append(out, target{err: fmt.Errorf("%w: %s", storage.ErrRepositoryNotFound, p.RepositoryID)})
		default:
			out = append(out, target{repo: handle(p.Repository, l.Cutover), path: path})
		}
	}
	return out
}

// open runs try on the targets in order until one opens: try opens the file
// with one scoped call of repofs.Reads (one admitted handle), observes it with
// media.Observe and does its work under that handle. A target that is refused,
// or whose open fails before the file is observed, is skipped and its failure
// kept; a failure after the file was observed ends the open with that error.
// With whole, the targets are an Asset's present files and every failure is
// joined under errNoFile (legacy: locations.Resolver.OpenAsset); otherwise
// there is one target and its failure is the answer.
func open(ts []target, whole bool, try func(repo repofs.Repo, p repofs.Path, seen *media.Observed) error) (media.Observed, error) {
	var failed []error
	for _, t := range ts {
		if t.err != nil {
			failed = append(failed, t.err)
			continue
		}
		var seen media.Observed
		err := try(t.repo, t.path, &seen)
		if err == nil || seen.Seen {
			return seen, err
		}
		failed = append(failed, err)
	}
	switch {
	case !whole && len(failed) == 1:
		return media.Observed{}, failed[0]
	case len(failed) == 0:
		return media.Observed{}, errNoFile
	}
	return media.Observed{}, fmt.Errorf("%w: %w", errNoFile, errors.Join(failed...))
}

// Stream is one file ready to be served: where it may be opened, what the
// response says of it, and how a failed open is answered. Nothing has been
// opened yet: the handle is admitted once, by Serve, and held until the copy
// ends (DESIGN 9.5).
type Stream struct {
	at      []target
	whole   bool
	name    string
	kind    kind
	headers []media.Field
	// derivative, with web, is the file served in place of the original that
	// at names: the web derivative, opened under the handle that opened the
	// original (DESIGN 9.5, 11, amendment 528).
	derivative repofs.Path
	web        bool
}

// Serve answers the request with the file, as http.ServeContent answers it:
// `Range`, `If-Range`, `HEAD` and the conditional headers, with the file's
// modification time as `Last-Modified`. Each place is opened at most once,
// inside repofs.Reads.WithStream, and the first that opens is served under that
// one handle, which is released when the copy ends. The response's own headers
// are set when the file has been opened, and not before: an open that fails
// answers a Problem with none of them.
func Serve(streams Streams, w http.ResponseWriter, req *http.Request, st Stream) error {
	if st.web {
		return serveWeb(streams, w, req, st)
	}
	name := st.name
	_, err := open(st.at, st.whole, func(repo repofs.Repo, p repofs.Path, seen *media.Observed) error {
		late := &lateWriter{ResponseWriter: w, seen: seen, headers: st.headers}
		return streams.WithStream(repo, p, func(f io.ReadSeeker, size, mtimeNs int64) error {
			media.Observe(seen, size, mtimeNs)
			http.ServeContent(late, req, name, media.ModTime(mtimeNs), f)
			return nil
		})
	})
	if err != nil {
		return refuseOpen(st.kind, err)
	}
	return nil
}

// serveWeb serves the web derivative of variant=web under one admitted handle
// per place of the original, as the old OpenVariant held one RepositoryFS
// across both opens (DESIGN 9.5, 11, amendment 528; legacy:
// api/assetfiles/assetfiles.go:63-90). Each place, in the order open tries
// them, is one WithHandle. Its literal opens the original with h.Stream and
// observes it; an original that does not open there sends the route to the
// next place, and none that opens is the original's refusal. Under the same h
// it then serves the derivative. The derivative's failure is recorded and
// mapped once WithHandle returned: fs.ErrNotExist is not found, any other
// failure an internal error (legacy: assetfiles.go:79-87, public.go:247-260).
// The literal calls nothing of this package and no method of a captured value
// (rule no-wait-holding-handle).
func serveWeb(streams Streams, w http.ResponseWriter, req *http.Request, st Stream) error {
	name, derivative := st.name, st.derivative
	var served media.Observed
	var failed error
	late := &lateWriter{ResponseWriter: w, seen: &served, headers: st.headers}
	if _, err := open(st.at, true, func(repo repofs.Repo, p repofs.Path, seen *media.Observed) error {
		return streams.WithHandle(repo, func(h repofs.Handle) error {
			if err := h.Stream(p, func(_ io.ReadSeeker, size, mtimeNs int64) error {
				media.Observe(seen, size, mtimeNs)
				return nil
			}); err != nil {
				return err
			}
			failed = h.Stream(derivative, func(f io.ReadSeeker, size, mtimeNs int64) error {
				media.Observe(&served, size, mtimeNs)
				http.ServeContent(late, req, name, media.ModTime(mtimeNs), f)
				return nil
			})
			return nil
		})
	}); err != nil {
		return refuseOpen(kindWeb, err)
	}
	if failed != nil {
		return refuseOpen(kindWeb, failed)
	}
	return nil
}

// lateWriter adds a response's own headers the first time they are read after
// the file was opened: http.ServeContent reads the headers before it writes
// anything. A value that is empty leaves the header unset, so ServeContent
// derives the Content-Type from the name (legacy: serveFile).
type lateWriter struct {
	http.ResponseWriter
	seen    *media.Observed
	headers []media.Field
	applied bool
}

func (w *lateWriter) Header() http.Header {
	h := w.ResponseWriter.Header()
	if !w.applied && w.seen.Seen {
		w.applied = true
		for _, f := range w.headers {
			if f.Value != "" {
				h.Set(f.Name, f.Value)
			}
		}
	}
	return h
}

// Unwrap lets http.ResponseController reach the connection.
func (w *lateWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Entry is one file of a share's zip: its file name and the places its own
// Locate read, with that read's cutover; web, for an archive of web versions,
// is the web version's Stream, whose file is written in place of the
// original.
type Entry struct {
	filename string
	located  access.Stamped[mediastore.Located]
	web      *Stream
}

// each opens the web version of e once, at the first of its places that
// opens, and hands its content to fn under the handle it was opened with: a
// photo's thumbnail at its one place, a video's or an audio's web file under
// the handle of the first place of the original that opens, as serveWeb opens
// it. The derivative's failure is the answer; the original is never read in
// its place.
func (e Entry) each(streams Streams, fn func(io.Reader) error) error {
	st := *e.web
	if !st.web {
		_, err := open(st.at, st.whole, func(repo repofs.Repo, p repofs.Path, seen *media.Observed) error {
			return streams.WithStream(repo, p, func(f io.ReadSeeker, size, mtimeNs int64) error {
				media.Observe(seen, size, mtimeNs)
				return fn(f)
			})
		})
		return err
	}
	derivative := st.derivative
	var failed error
	if _, err := open(st.at, true, func(repo repofs.Repo, p repofs.Path, seen *media.Observed) error {
		return streams.WithHandle(repo, func(h repofs.Handle) error {
			if err := h.Stream(p, func(_ io.ReadSeeker, size, mtimeNs int64) error {
				media.Observe(seen, size, mtimeNs)
				return nil
			}); err != nil {
				return err
			}
			failed = h.Stream(derivative, func(f io.ReadSeeker, _, _ int64) error { return fn(f) })
			return nil
		})
	}); err != nil {
		return err
	}
	return failed
}

// WriteArchive writes the files of entries to w as a zip archive, each under
// a name unique in the archive: the originals, or the web versions of an
// archive of web versions. Each file is opened once, at the first of its
// places that opens, and its handle is held while it is copied (legacy:
// assetfiles.WriteZipEntry). The response has begun, so a failure ends the
// archive where it is and is logged (legacy: the stream's goroutine).
func (s *Reads) WriteArchive(streams Streams, w io.Writer, entries []Entry) {
	zw := zip.NewWriter(w)
	names := media.ArchiveNames{}
	for _, e := range entries {
		if err := writeEntry(streams, zw, names, e); err != nil {
			s.log.Warn("share download: a file was not written to the archive", slog.String("asset", e.located.Value.Asset.String()), slog.Any("err", err))
			_ = zw.Close()
			return
		}
	}
	if err := zw.Close(); err != nil {
		s.log.Warn("share download: the archive was not finished", slog.Any("err", err))
	}
}

func writeEntry(streams Streams, zw *zip.Writer, names media.ArchiveNames, e Entry) error {
	entry := &zipEntry{zw: zw, filename: e.filename, names: names}
	if e.web != nil {
		if err := e.each(streams, func(f io.Reader) error {
			_, err := io.Copy(entry, f)
			return err
		}); err != nil {
			return err
		}
		_, err := entry.Write(nil)
		return err
	}
	if _, err := open(targets(e.located), true, func(repo repofs.Repo, p repofs.Path, seen *media.Observed) error {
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
