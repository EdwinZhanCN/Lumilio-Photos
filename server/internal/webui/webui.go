// Package webui embeds the web client the server serves. A build copies the
// client's static web bundle (`nsh package --target web`: index.html and its
// assets) into dist/ before `go build`; the repository holds dist/ with only
// a placeholder, so a build that skips the copy embeds no client.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embedded embed.FS

// FS is the embedded client bundle rooted at its index.html, or nil when the
// build embedded none (dist/ holds no index.html): such a server answers the
// API only.
func FS() fs.FS {
	return bundle(embedded)
}

// bundle is dist of tree when it holds an index.html, nil otherwise.
func bundle(tree fs.FS) fs.FS {
	dist, err := fs.Sub(tree, "dist")
	if err != nil {
		return nil
	}
	if info, err := fs.Stat(dist, "index.html"); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	return dist
}
