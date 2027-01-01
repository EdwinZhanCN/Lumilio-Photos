package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"

	"github.com/gin-gonic/gin"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/logging"
	"lumilio.dev/server/internal/repofs"
)

// Config is everything Bind needs: the registrations of the wired units and
// the facts of the running generation.
type Config struct {
	// Registrations register the operations of the wired units, each on the
	// generation's API (DESIGN 9.1).
	Registrations []Registration
	Deps          GateDeps
	Origin        OriginPolicy
	Reader        *catalog.Reader
	Reads         repofs.Reads
	Clock         clock.Clock
	// IDs mints the instance of every Problem; nil is random.
	IDs id.Source
	// Log receives the request log and the startup lines; nil logs nothing.
	Log *slog.Logger
	// Stop is the generation's stop context. Every event-stream operation's
	// request context ends with it (DESIGN 9.5); nil joins nothing.
	Stop context.Context
	// Web is the single-page-app bundle served for any GET or HEAD no route
	// claims, rooted at its index.html; nil serves none (API only).
	Web fs.FS
	// Host is the interface of the process that started the server; the zero
	// value has none.
	Host HostInterface
}

// edge is the HTTP edge of one generation: the old router's gin engine with
// its global middleware (legacy: server/internal/api/router.go:28-58) and the
// huma API over it.
type edge struct {
	cfg      Config
	deps     GateDeps
	origin   OriginPolicy
	engine   *gin.Engine
	problems []error
}

// Bind builds the generation's API over a gin engine, runs every
// registration of cfg on it, finishes its document and returns the handler
// of the whole HTTP edge (DESIGN 9.1). It refuses a contract operation that
// nothing claims (with the tag release; otherwise that operation answers
// 501), an operation that is not the contract's, two claims of one
// operation, every registration Register refused, and an origin policy with
// a nil function. Every refusal found is reported.
func Bind(cfg Config) (http.Handler, error) {
	if cfg.Clock == nil {
		return nil, errors.New("httpapi: Bind needs a clock")
	}
	if cfg.Origin.Resolve == nil || cfg.Origin.Trusted == nil || cfg.Origin.Normalize == nil || cfg.Origin.CORSAllowed == nil {
		return nil, errors.New("httpapi: Bind needs the origin policy")
	}
	if cfg.IDs == nil {
		cfg.IDs = id.Random()
	}
	if loadedOpsErr != nil {
		return nil, loadedOpsErr
	}
	e := newEdge(cfg)
	api := newAPI(&ginAdapter{e: e})
	for _, reg := range cfg.Registrations {
		if reg != nil {
			reg(api)
		}
	}
	problems := append([]error(nil), api.problems...)
	claimed := map[string]bool{}
	for key := range api.ops {
		claimed[key] = true
	}
	for _, op := range loadedOps {
		if claimed[op.Key()] {
			continue
		}
		if requireComplete {
			problems = append(problems, fmt.Errorf("contract operation %s has no operation", op.Key()))
			continue
		}
		e.mountNotImplemented(op)
	}
	e.mountHost(cfg.Host)
	problems = append(problems, e.problems...)
	if len(problems) > 0 {
		return nil, fmt.Errorf("httpapi: %w", errors.Join(problems...))
	}
	if err := Finish(api); err != nil {
		return nil, err
	}
	return e, nil
}

// newEdge is the old router's engine (legacy: server/internal/api/router.go:36-46):
// the request log and panic recovery, the origin policy, CORS, then the
// routes; a request no route claims goes to the single-page app (legacy:
// server/internal/api/spa.go:25). gin's own trailing-slash redirect answers
// before any of them, as it did.
func newEdge(cfg Config) *edge {
	e := &edge{cfg: cfg, deps: cfg.Deps, origin: cfg.Origin, engine: gin.New()}
	e.engine.Use(e.observe, e.resolveOrigin, e.corsHandler)
	e.engine.NoRoute(func(gc *gin.Context) { serveSPA(e.cfg.Web, gc.Writer, gc.Request) })
	return e
}

// ServeHTTP is the engine's.
func (e *edge) ServeHTTP(w http.ResponseWriter, r *http.Request) { e.engine.ServeHTTP(w, r) }

// mountNotImplemented mounts, for a contract operation nothing claims, a
// route on the engine itself, never in huma and so not in the document, that
// answers 501 bootstrap/not-implemented behind the operation's gate, and logs
// the operation once (DESIGN 9.1, amendment 148).
func (e *edge) mountNotImplemented(op contractOp) {
	if e.cfg.Log != nil {
		e.cfg.Log.Warn("operation has no route; it answers 501", slog.String("operation", op.Key()))
	}
	b := &binding{key: op.Key(), gate: op.Gate, access: Read, stream: op.Stream}
	chain := append(e.front(b), func(gc *gin.Context) {
		WriteProblem(gc.Writer, gc.Request, problem.Refuse(problem.BootstrapNotImplemented, errors.New("operation has no route")))
	})
	e.handle(op.Method, op.Path, chain...)
}

// observe is the request log and the panic recovery of the old router
// (legacy: server/internal/api/router.go:37-41): it keeps the request's
// state for the Problem encoder and logs the request once answered.
func (e *edge) observe(gc *gin.Context) {
	start := e.cfg.Clock.Now()
	st := &reqState{ids: e.cfg.IDs}
	gc.Request = gc.Request.WithContext(context.WithValue(gc.Request.Context(), stateKey{}, st))
	r := gc.Request
	defer func() {
		cause := error(nil)
		var p problemRecord
		if st.problem != nil {
			p = *st.problem
			cause = p.cause
		}
		size := gc.Writer.Size()
		if size < 0 {
			size = 0
		}
		logging.LogRequest(r.Context(), e.cfg.Log, logging.Request{
			Method:          r.Method,
			Path:            logPath(r.URL.Path),
			Status:          gc.Writer.Status(),
			Bytes:           int64(size),
			Duration:        e.cfg.Clock.Now().Sub(start),
			Cause:           cause,
			ProblemCode:     string(p.code),
			ProblemType:     p.typ,
			ProblemInstance: p.instance,
		})
	}()
	defer func() {
		p := recover()
		if p == nil {
			return
		}
		gc.Abort()
		if err, ok := p.(error); ok && errors.Is(err, http.ErrAbortHandler) {
			// TODO(port): net/http aborts the connection when a handler
			// re-panics ErrAbortHandler; the lint rules forbid the re-panic,
			// so the answer is simply abandoned. No handler of this server
			// raises it.
			st.problem = &problemRecord{cause: err}
			return
		}
		cause := fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		if gc.Writer.Written() {
			st.problem = &problemRecord{cause: cause}
			return
		}
		WriteProblem(gc.Writer, gc.Request, problem.Refuse(problem.AboutInternalServerError, cause))
	}()
	gc.Next()
}

// tokenPrefixes are the paths whose next segment is a share token: the
// public share routes and the web client's share page (legacy:
// web/src/app/router/routes.tsx:90-94).
var tokenPrefixes = []string{"/api/v1/public/shares/", "/s/"}

// logPath is the path the request log writes: the segment after a prefix of
// tokenPrefixes becomes {token}, and the rest is kept, so the log never holds
// a share token (DESIGN 9.1, amendment 566, B-566f).
func logPath(p string) string {
	for _, prefix := range tokenPrefixes {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok || rest == "" {
			continue
		}
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			return prefix + "{token}" + rest[i:]
		}
		return prefix + "{token}"
	}
	return p
}

// resolveOrigin is the origin policy middleware (legacy:
// server/internal/api/router.go:42): every origin refusal is a 400, whichever
// the cause.
func (e *edge) resolveOrigin(gc *gin.Context) {
	resolved, err := e.origin.Resolve(factsOf(gc.Request))
	if err != nil {
		WriteProblem(gc.Writer, gc.Request, problem.Refuse(problem.AboutBadRequest, err))
		gc.Abort()
		return
	}
	if st := stateOf(gc.Request.Context()); st != nil {
		st.origin, st.resolved = resolved, true
	}
}

// corsHandler is the CORS middleware (legacy: server/internal/api/router.go:46).
func (e *edge) corsHandler(gc *gin.Context) {
	if e.cors(gc.Writer, gc.Request) {
		gc.Abort()
	}
}

// cors sets the old router's CORS headers and answers OPTIONS; it reports
// whether it answered. Bearer and public requests stay open to browser
// origins; credentials go only to a configured origin, and a wildcard is
// never combined with cookies.
func (e *edge) cors(w http.ResponseWriter, r *http.Request) bool {
	h := w.Header()
	h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS, HEAD")
	h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Content-Hash, X-CSRF-Token, X-Upload-Fingerprint")
	h.Add("Vary", "Origin")
	h.Add("Vary", "Access-Control-Request-Method")
	h.Add("Vary", "Access-Control-Request-Headers")
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		normalized, err := e.origin.Normalize(origin)
		valid := err == nil
		switch {
		case valid && e.origin.CORSAllowed(normalized):
			h.Set("Access-Control-Allow-Origin", normalized)
			h.Set("Access-Control-Allow-Credentials", "true")
		case r.Method == http.MethodOptions || r.Header.Get("Cookie") == "":
			h.Set("Access-Control-Allow-Origin", "*")
		}
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}
