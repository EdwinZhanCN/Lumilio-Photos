package httpapi

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"

	"lumilio.dev/server/internal/kernel/problem"
)

// serveSPA answers a request no route claims. A path under /api or HostPrefix
// never falls back to the single-page app: it is about/not-found, as is any method other
// than GET and HEAD. With no bundle a GET or HEAD is gin's plain-text 404;
// with one, a file of the bundle or its index.html is served so client-side
// routes resolve. A directory of the bundle is never listed: it answers
// index.html like any other client-side route.
func serveSPA(web fs.FS, w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if p == "/api" || strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, HostPrefix+"/") {
		WriteProblem(w, r, problem.Refuse(problem.AboutNotFound, os.ErrNotExist))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		WriteProblem(w, r, problem.Refuse(problem.AboutNotFound, os.ErrNotExist))
		return
	}
	if web == nil {
		// The status alone: gin's serveError then writes its plain-text
		// body (gin.go:764-776), which net/http drops from a HEAD answer.
		w.WriteHeader(http.StatusNotFound)
		return
	}
	// SharedArrayBuffer and the other cross-origin-isolated browser
	// primitives the client uses.
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("Cross-Origin-Embedder-Policy", "credentialless")
	if name, ok := staticFile(web, p); ok {
		if typ, known := bundleTypes[path.Ext(name)]; known {
			w.Header().Set("Content-Type", typ)
		}
		http.ServeFileFS(w, r, web, name)
		return
	}
	http.ServeFileFS(w, r, web, "index.html")
}

// bundleTypes are the media types of the bundle's files. net/http would ask
// the operating system first, and Windows answers from a registry any program
// may have changed; a browser runs no module script of another type.
var bundleTypes = map[string]string{
	".css":  "text/css; charset=utf-8",
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".json": "application/json",
	".mjs":  "text/javascript; charset=utf-8",
	".svg":  "image/svg+xml",
	".wasm": "application/wasm",
}

// staticFile maps a request path to the name of a regular file of the
// bundle. The name is cleaned from the root, so no path leaves the bundle,
// and fs.FS refuses any name that would.
func staticFile(web fs.FS, reqPath string) (string, bool) {
	name := strings.TrimPrefix(path.Clean("/"+reqPath), "/")
	if name == "" {
		return "", false
	}
	info, err := fs.Stat(web, name)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return name, true
}
