package httpapi

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"

	"github.com/gin-gonic/gin"

	"lumilio.dev/server/internal/kernel/problem"
)

// HostPrefix is the path every route of the host interface is under.
const HostPrefix = "/internal/v1"

// maxHostBody limits the JSON body of a host route.
const maxHostBody = 1 << 20

// HostInterface is how the process that started the server drives it: routes
// beside the API that only a caller on this computer with that process's
// token reaches. They are not part of the contract: the two programs ship
// together. Without a token none of its routes exists.
type HostInterface struct {
	Token  string
	Routes []HostRoute
}

// HostRoute is one route of the host interface.
type HostRoute struct {
	Method string
	// Path follows HostPrefix; `{x}` is a parameter, read with
	// Call.R.PathValue.
	Path string
	// Waits marks a route that may hold its answer: its request ends when the
	// generation stops.
	Waits bool
	// Handle returns the value answered as JSON; nil answers 204. An error is
	// answered as a registered operation's is.
	Handle func(c *Call) (any, error)
}

// mountHost mounts the host interface's routes, each behind hostGate.
func (e *edge) mountHost(h HostInterface) {
	if h.Token == "" {
		return
	}
	for _, route := range h.Routes {
		path := HostPrefix + route.Path
		b := &binding{key: route.Method + " " + path, stream: route.Waits}
		e.handle(route.Method, path, hostGate(h.Token), func(gc *gin.Context) { e.beginCall(gc, b) }, func(gc *gin.Context) {
			c := callOf(gc.Request.Context())
			for _, p := range gc.Params {
				c.R.SetPathValue(p.Key, p.Value)
			}
			c.R.Body = http.MaxBytesReader(gc.Writer, c.R.Body, maxHostBody)
			out, err := route.Handle(c)
			writeHost(gc, c, out, err)
		})
	}
}

func writeHost(gc *gin.Context, c *Call, out any, err error) {
	if err != nil {
		var ref problem.Refusal
		if !errors.As(err, &ref) {
			ref = problem.Refuse(problem.AboutInternalServerError, err)
		}
		WriteProblem(gc.Writer, c.R, ref)
		return
	}
	if out == nil {
		gc.Status(http.StatusNoContent)
		return
	}
	body, err := json.Marshal(out)
	if err != nil {
		WriteProblem(gc.Writer, c.R, problem.Refuse(problem.AboutInternalServerError, err))
		return
	}
	gc.Writer.Header().Set("Cache-Control", "no-store")
	gc.Data(http.StatusOK, "application/json", body)
}

// hostGate admits a request from this computer that carries the token. One
// that a proxy on this computer forwarded is refused when its headers say so.
func hostGate(token string) gin.HandlerFunc {
	return func(gc *gin.Context) {
		r := gc.Request
		refuse := func(code problem.Code, cause string) {
			WriteProblem(gc.Writer, r, problem.Refuse(code, errors.New(cause)))
			gc.Abort()
		}
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !peer.Addr().Unmap().IsLoopback() {
			refuse(problem.AboutForbidden, "the host interface answers this computer only")
			return
		}
		if st := stateOf(r.Context()); st != nil && st.resolved &&
			(st.origin.ForwardedIgnored || (st.origin.ClientIP.IsValid() && !st.origin.ClientIP.Unmap().IsLoopback())) {
			refuse(problem.AboutForbidden, "the host interface answers this computer only, not one behind a proxy")
			return
		}
		given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(given), []byte(token)) != 1 {
			refuse(problem.AboutUnauthorized, "not the host's token")
		}
	}
}

// DecodeHost reads the JSON body of a host route into v: one value, with no
// field v does not know.
func DecodeHost(c *Call, v any) error {
	d := json.NewDecoder(c.R.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		if c.BodyStalled() {
			return problem.Refuse(problem.AboutRequestTimeout, err)
		}
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return problem.Refuse(problem.AboutRequestEntityTooLarge, err)
		}
		return BadRequest(fmt.Errorf("decode the body: %w", err))
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return BadRequest(errors.New("decode the body: more than one value"))
	}
	return nil
}
