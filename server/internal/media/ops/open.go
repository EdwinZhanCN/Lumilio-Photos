package ops

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"lumilio.dev/server/internal/media"
	"lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
)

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
// it after the barrier admitted the handle, as the old OpenContext did (DESIGN
// 11, amendment 529). cutover is that of the access.View that read the places
// (amendment 530).
func targets(places []store.Place, cutover repofs.Cutover) []target {
	out := make([]target, 0, len(places))
	for _, p := range places {
		path, err := repofs.ParseMedia(p.Path)
		switch {
		case err != nil:
			out = append(out, target{err: err})
		case !p.Found:
			out = append(out, target{err: fmt.Errorf("%w: %s", storage.ErrRepositoryNotFound, p.RepositoryID)})
		default:
			out = append(out, target{repo: handle(p.Repository, cutover), path: path})
		}
	}
	return out
}

// open runs try on the targets in order until one opens: try opens the file
// with one scoped call of repofs.Reads (one admitted handle), observes it with
// media.Observe and does its work under that handle. A target that is refused,
// or whose open fails before the file is observed, is skipped and its failure
// kept; a failure after the file was observed ends the open with that error,
// and the Observed says so. With whole, the targets are an Asset's present
// files and every failure is joined under errAssetUnavailable (legacy:
// locations.Resolver.OpenAsset); otherwise there is one target and its failure
// is the answer.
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
		return media.Observed{}, errAssetUnavailable
	}
	return media.Observed{}, fmt.Errorf("%w: %w", errAssetUnavailable, errors.Join(failed...))
}

// Stream is one file ready to be served: where it may be opened, what the
// response says of it, and how a failed open is answered. Nothing has been
// opened yet: the handle is admitted once, by Serve, and held until the copy
// ends (DESIGN 9.5).
type Stream struct {
	at        []target
	whole     bool
	name      string
	kind      kind
	validator media.Validator
	headers   func(media.Observed) []media.Field
	// derivative, with web, is the file served in place of the original that
	// at names: the web derivative, opened under the handle that opened the
	// original (DESIGN 9.5, 11, amendment 528).
	derivative repofs.Path
	web        bool
}

// Serve answers the request with the file, as http.ServeContent answers it:
// `Range`, `If-Range`, `HEAD` and the conditional headers, with the file's
// modification time as `Last-Modified` (DESIGN 9.5). Each place is opened at
// most once, inside repofs.Reads.WithStream, and the first that opens is served
// under that one handle, which is released when the copy ends. The headers that
// depend on the file are set when the file has been opened, and not before: an
// open that fails answers a Problem with none of them. A thumbnail whose
// validator is the request's If-None-Match is answered 304 once the handle is
// released, with its headers and no body (legacy: assetmedia.go:262-271).
func Serve(streams Streams, w http.ResponseWriter, req *http.Request, st Stream) error {
	if st.web {
		return serveWeb(streams, w, req, st)
	}
	name, v := st.name, st.validator
	seen, err := open(st.at, st.whole, func(repo repofs.Repo, p repofs.Path, seen *media.Observed) error {
		late := &lateWriter{ResponseWriter: w, seen: seen, headers: st.headers}
		return streams.WithStream(repo, p, func(f io.ReadSeeker, size, mtimeNs int64) error {
			media.ObserveFor(seen, size, mtimeNs, v)
			if seen.NotModified {
				return nil
			}
			http.ServeContent(late, req, name, media.ModTime(mtimeNs), f)
			return nil
		})
	})
	if err != nil {
		return refuse(st.kind, err)
	}
	if seen.NotModified {
		h := w.Header()
		for _, f := range st.headers(seen) {
			h.Set(f.Name, f.Value)
		}
		h.Del("Content-Type") // net/http drops it from a 304 on the wire too
		w.WriteHeader(http.StatusNotModified)
	}
	return nil
}

// serveWeb serves the web derivative of variant=web under one admitted handle
// per place of the original, as the old OpenVariant held one RepositoryFS
// across both opens (DESIGN 9.5, 11, amendment 528; legacy:
// api/assetfiles/assetfiles.go:63-90, api/assetmedia/assetmedia.go:369-410).
// Each place, in the order open tries them, is one WithHandle. Its literal
// opens the original with h.Stream and observes it; an original that does not
// open there sends the route to the next place, and none that opens is the
// original's refusal. Under the same h it then serves the derivative as Serve
// serves a file. The derivative's failure is recorded and mapped once
// WithHandle returned: fs.ErrNotExist is not found, any other failure an
// internal error (legacy: assetfiles.go:79-87). The literal calls nothing of
// this package and no method of a captured value (rule
// no-wait-holding-handle).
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
		return refuse(kindOriginal, err)
	}
	if failed != nil {
		return refuse(kindWeb, failed)
	}
	return nil
}

// lateWriter adds a response's own headers the first time they are read after
// the file was observed: http.ServeContent reads the ETag before it writes
// anything, and the ETag of a thumbnail is a function of the file.
type lateWriter struct {
	http.ResponseWriter
	seen    *media.Observed
	headers func(media.Observed) []media.Field
	applied bool
}

func (w *lateWriter) Header() http.Header {
	h := w.ResponseWriter.Header()
	if !w.applied && w.seen.Seen {
		w.applied = true
		for _, f := range w.headers(*w.seen) {
			h.Set(f.Name, f.Value)
		}
	}
	return h
}

// Unwrap lets http.ResponseController reach the connection.
func (w *lateWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
