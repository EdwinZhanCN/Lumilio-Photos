package http

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	nethttp "net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/media"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/ops"
	"lumilio.dev/server/internal/repofs"
)

// Streams opens a crop of a Repository: the request's repofs.Reads.
type Streams interface {
	WithStream(repo repofs.Repo, p repofs.Path, fn func(f io.ReadSeeker, size, mtimeNs int64) error) error
}

// mediaScope is the owner scope of an image request (DESIGN 9.5; legacy:
// people.go:628-652): a session's, else the media token's. No session and no
// token is 401 "authentication required"; a server with no token check and a
// token that does not check are 401 too.
func (h handlers) mediaScope(c *httpapi.Call, token string) (owner.Scope, error) {
	if c.Principal != nil {
		return c.Principal.Scope(), nil
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return owner.Scope{}, problem.Refuse(problem.AboutUnauthorized, errors.New("authentication required"))
	}
	if h.d.MediaToken == nil {
		return owner.Scope{}, media.InvalidToken(media.ErrNoTokenCheck)
	}
	claims, err := h.d.MediaToken(c.Read.Reader, c.Deadline(wait.ReadSnapshot), token)
	if err != nil {
		return owner.Scope{}, media.InvalidToken(errors.New("invalid or expired media token"))
	}
	return claims.Scope(), nil
}

// cover is GET /api/v1/people/{id}/cover (legacy: people.go:430-466): the
// repository filter, the caller, the person, its cover face, then the crop.
// A person without a cover, or whose cover has no crop, is 404 "person cover
// not found"; a crop whose file is gone is 404 and a crop whose path does not
// parse is 500 (notFoundFile, people.go:665-671, 696-701: only fs.ErrNotExist
// is not found), as on the crop route.
func (h handlers) cover(c *httpapi.Call, in *PersonCoverInput) (*huma.StreamResponse, error) {
	repo, err := in.repository()
	if err != nil {
		return nil, err
	}
	sc, err := h.mediaScope(c, in.MediaToken.MediaToken)
	if err != nil {
		return nil, err
	}
	loc, err := h.d.Reads.Cover(c.Read.Reader, c.Deadline(wait.ReadSnapshot), sc, people.ClusterID(in.ID), repo)
	switch {
	case errors.Is(err, ops.ErrNoCover):
		return nil, problem.Refuse(problem.AboutNotFound, errors.New("person cover not found"))
	case errors.Is(err, people.ErrNotFound):
		return nil, problem.Refuse(problem.AboutNotFound, err)
	case err != nil:
		return nil, notFoundFile(err)
	}
	return h.serve(c, in.ID, loc)
}

// crop is GET /api/v1/people/{id}/faces/{faceId}/crop (legacy:
// people.go:505-519).
func (h handlers) crop(c *httpapi.Call, in *FaceCropInput) (*huma.StreamResponse, error) {
	repo, err := in.repository()
	if err != nil {
		return nil, err
	}
	sc, err := h.mediaScope(c, in.MediaToken.MediaToken)
	if err != nil {
		return nil, err
	}
	loc, err := h.d.Reads.Crop(c.Read.Reader, c.Deadline(wait.ReadSnapshot), sc, people.ClusterID(in.ID), people.FaceID(in.FaceID), repo)
	if err != nil {
		return nil, notFoundFile(notFound(err))
	}
	return h.serve(c, in.ID, loc)
}

// notFoundFile answers a crop whose file is missing with 404 (legacy:
// people.go:696-701).
func notFoundFile(err error) error {
	var refusal problem.Refusal
	if !errors.As(err, &refusal) && errors.Is(err, fs.ErrNotExist) {
		return problem.Refuse(problem.AboutNotFound, err)
	}
	return err
}

// cropETag is the validator of a crop (legacy: people.go:679): the path's
// person, the face, and the file's modification time in seconds.
func cropETag(person int32, face people.FaceID, mtimeNs int64) string {
	return fmt.Sprintf(`"%d-%d-%d"`, person, int64(face), media.ModTime(mtimeNs).Unix())
}

// serve answers with the crop (legacy: serveFaceCrop, people.go:657-694),
// inside repofs.Reads.WithStream: its headers once the file is open, a 304
// when the request's If-None-Match is exactly the crop's ETag, and otherwise
// http.ServeContent. A Repository under a barrier is repository/busy, a crop
// that is not on disk 404, any other failure an internal error. The literal
// calls nothing of this package and no method of a captured value (rule
// no-wait-holding-handle): the headers are set by cropWriter when
// http.ServeContent first reads them.
func (h handlers) serve(c *httpapi.Call, person int32, loc ops.Located) (*huma.StreamResponse, error) {
	var seen media.Observed
	notModified := false
	ifNoneMatch := c.R.Header.Get("If-None-Match")
	w := &cropWriter{ResponseWriter: c.W, seen: &seen, person: person, face: loc.Face}
	req, name := c.R, loc.Name
	err := h.streams(c).WithStream(loc.Repo, loc.Path, func(f io.ReadSeeker, size, mtimeNs int64) error {
		media.Observe(&seen, size, mtimeNs)
		if ifNoneMatch == fmt.Sprintf(`"%d-%d-%d"`, person, int64(loc.Face), media.ModTime(mtimeNs).Unix()) {
			notModified = true
			return nil
		}
		nethttp.ServeContent(w, req, name, media.ModTime(mtimeNs), f)
		return nil
	})
	switch {
	case errors.Is(err, repofs.ErrBusy):
		return nil, problem.Refuse(problem.RepositoryBusy, err)
	case err != nil:
		return nil, notFoundFile(err)
	}
	if notModified {
		w.Header()
		c.W.Header().Del("Content-Type") // net/http drops it from a 304 on the wire too
		c.W.WriteHeader(nethttp.StatusNotModified)
	}
	return httpapi.Stream(func(nethttp.ResponseWriter, *nethttp.Request) {}), nil
}

// cropWriter sets a crop's headers the first time they are read after the
// file was observed: http.ServeContent reads the ETag before it writes
// anything, and the ETag is a function of the file. Its Cache-Control is
// media.ThumbnailCache, private to caches: a crop is behind an owner check
// (a session or a media token; DESIGN 9.5, amendment 571 (c); legacy
// people.go:685 answered public).
type cropWriter struct {
	nethttp.ResponseWriter
	seen    *media.Observed
	person  int32
	face    people.FaceID
	applied bool
}

func (w *cropWriter) Header() nethttp.Header {
	h := w.ResponseWriter.Header()
	if !w.applied && w.seen.Seen {
		w.applied = true
		h.Set("ETag", cropETag(w.person, w.face, w.seen.MtimeNs))
		h.Set("Cache-Control", media.ThumbnailCache)
		h.Set("Vary", "Accept-Encoding")
		h.Set("Content-Type", faceCropMediaType)
	}
	return h
}

// Unwrap lets http.ResponseController reach the connection.
func (w *cropWriter) Unwrap() nethttp.ResponseWriter { return w.ResponseWriter }
