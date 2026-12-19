package webui

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

// The repository commits dist/ with its placeholder only, so the build the
// tests run embeds no client.
func TestFSIsNilWithOnlyThePlaceholder(t *testing.T) {
	entries, err := fs.ReadDir(embedded, "dist")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != ".gitkeep" {
		t.Skipf("dist/ holds a client bundle: %v", entries)
	}
	if got := FS(); got != nil {
		t.Fatalf("FS() = %v, want nil", got)
	}
}

func TestBundleIsDistWhenItHoldsAnIndex(t *testing.T) {
	tree := fstest.MapFS{
		"dist/.gitkeep":       {},
		"dist/index.html":     {Data: []byte("<html>index</html>")},
		"dist/assets/app.js":  {Data: []byte("js")},
		"webui.go":            {Data: []byte("package webui")},
		"dist/assets/app.css": {Data: []byte("css")},
	}
	b := bundle(tree)
	if b == nil {
		t.Fatal("bundle is nil")
	}
	if data, err := fs.ReadFile(b, "assets/app.js"); err != nil || string(data) != "js" {
		t.Fatalf("%q %v", data, err)
	}
	if _, err := fs.Stat(b, "webui.go"); err == nil {
		t.Fatal("the bundle reaches outside dist/")
	}
	for name, tree := range map[string]fstest.MapFS{
		"placeholder only":     {"dist/.gitkeep": {}},
		"index is a directory": {"dist/index.html/x": {}},
		"no dist":              {"webui.go": {}},
	} {
		if b := bundle(tree); b != nil {
			t.Errorf("%s: bundle is not nil", name)
		}
	}
}
