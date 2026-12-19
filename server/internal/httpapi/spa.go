package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"lumilio.dev/server/internal/kernel/problem"
)

// serveSPA answers a request no route claims. A path under /api never falls
// back to the single-page app: it is about/not-found, as is any method other
// than GET and HEAD. With no web root a GET or HEAD is gin's plain-text 404; with
// one, a file of the bundle or its index.html is served so client-side
// routes resolve (legacy: server/internal/api/spa.go).
func serveSPA(webRoot string, w http.ResponseWriter, r *http.Request) {
	webRoot = strings.TrimSpace(webRoot)
	p := r.URL.Path
	if p == "/api" || strings.HasPrefix(p, "/api/") {
		WriteProblem(w, r, problem.Refuse(problem.AboutNotFound, os.ErrNotExist))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		WriteProblem(w, r, problem.Refuse(problem.AboutNotFound, os.ErrNotExist))
		return
	}
	if webRoot == "" {
		// The status alone: gin's serveError then writes its plain-text
		// body (gin.go:764-776), which net/http drops from a HEAD answer.
		w.WriteHeader(http.StatusNotFound)
		return
	}
	// SharedArrayBuffer and other isolated browser primitives for the
	// desktop-hosted production bundle.
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("Cross-Origin-Embedder-Policy", "credentialless")
	if file, ok := resolveStaticFile(webRoot, p); ok {
		http.ServeFile(w, r, file)
		return
	}
	http.ServeFile(w, r, filepath.Join(webRoot, "index.html"))
}

// resolveStaticFile maps a request path to an existing regular file inside
// webRoot, refusing any path that would leave it.
func resolveStaticFile(webRoot, reqPath string) (string, bool) {
	clean := filepath.Clean("/" + strings.TrimPrefix(reqPath, "/"))
	full := filepath.Join(webRoot, clean)
	rel, err := filepath.Rel(webRoot, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		return "", false
	}
	return full, true
}
