package media

import (
	"fmt"
	"path"
	"strings"
	"time"
)

// ArchiveNames makes the entry names of one archive: filesystem-safe and not
// repeated (legacy: assetfiles.uniqueArchiveName).
type ArchiveNames map[string]int

// Unique is the entry name for filename: its last element, `asset` when
// nothing usable is left, and `stem (n)ext` from n = 2 while the name is taken.
func (seen ArchiveNames) Unique(filename string) string {
	name := path.Base(strings.TrimSpace(filename))
	if name == "." || name == ".." || name == "/" || name == "" {
		name = "asset"
	}
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" {
		stem = "asset"
	}
	candidate := name
	for n := 2; seen[candidate] > 0; n++ {
		candidate = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
	seen[candidate] = 1
	return candidate
}

// ArchiveFilename is the file name of a download, from the time it is made.
func ArchiveFilename(now time.Time) string {
	return fmt.Sprintf("lumilio-assets-%s.zip", now.Format("20060102-150405"))
}

// ArchiveDisposition is the Content-Disposition of a download.
func ArchiveDisposition(now time.Time) string {
	return fmt.Sprintf("attachment; filename=\"%s\"", ArchiveFilename(now))
}
