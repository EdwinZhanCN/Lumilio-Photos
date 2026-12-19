package browse

import (
	"path"
	"strings"
)

// NormalizeFolderPath normalizes a repository-relative folder path filter:
// platform separators become '/', repeated ones collapse, and the leading and
// trailing slashes go, so a prefix match against the stored path is the same
// whatever the client sent (legacy: assetquery.NormalizeFolderPath).
func NormalizeFolderPath(folder string) string {
	cleaned := strings.ReplaceAll(folder, "\\", "/")
	cleaned = path.Clean(cleaned)
	cleaned = strings.Trim(cleaned, "/")
	if cleaned == "." {
		return ""
	}
	return cleaned
}

// FolderDepth is how many segments a folder path has; the root has none.
func FolderDepth(folder string) int {
	if folder == "" {
		return 0
	}
	return strings.Count(folder, "/") + 1
}

// FolderDisplayName is the last segment of a folder path.
func FolderDisplayName(folder string) string {
	if folder == "" {
		return ""
	}
	return folder[strings.LastIndex(folder, "/")+1:]
}

// JoinFolder is the path of a child folder of parent.
func JoinFolder(parent, child string) string {
	if parent == "" {
		return child
	}
	return parent + "/" + child
}
