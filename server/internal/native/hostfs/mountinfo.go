package hostfs

import (
	"bufio"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

// Mount is one line of /proc/self/mountinfo reduced to what path inspection
// reads.
type Mount struct {
	ID         string
	Device     string // major:minor
	Path       string // mount point, decoded
	Filesystem string
	Source     string // decoded
}

// ParseMountInfo reads mountinfo lines. A line with fewer than five fields, no
// "-" separator, or nothing after it is skipped, as the old reader did.
func ParseMountInfo(r io.Reader) ([]Mount, error) {
	var mounts []Mount
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		sep := -1
		for i, f := range fields {
			if f == "-" {
				sep = i
				break
			}
		}
		if sep < 0 || sep+1 >= len(fields) || len(fields) < 5 {
			continue
		}
		m := Mount{
			ID:         fields[0],
			Device:     fields[2],
			Path:       filepath.Clean(decodeMountInfoPath(fields[4])),
			Filesystem: fields[sep+1],
		}
		if sep+2 < len(fields) {
			m.Source = decodeMountInfoPath(fields[sep+2])
		}
		mounts = append(mounts, m)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan Linux mount information: %w", err)
	}
	return mounts, nil
}

// MountFor selects the mount with the longest mount point containing path,
// so a child mount wins over its parent. The first of two equal lengths wins.
// ok is false when no mount contains path or path is not absolute.
func MountFor(mounts []Mount, path string) (Mount, bool) {
	target := filepath.Clean(path)
	if !filepath.IsAbs(target) {
		return Mount{}, false
	}
	var best Mount
	found := false
	for _, m := range mounts {
		inside := m.Path == string(filepath.Separator) || strings.HasPrefix(target, m.Path+string(filepath.Separator))
		if target != m.Path && !inside {
			continue
		}
		if !found || len(m.Path) > len(best.Path) {
			best, found = m, true
		}
	}
	return best, found
}

// MountPointIn reports whether path is itself a mount point of mounts.
func MountPointIn(mounts []Mount, path string) bool {
	target := filepath.Clean(path)
	for _, m := range mounts {
		if m.Path == target {
			return true
		}
	}
	return false
}

// decodeMountInfoPath decodes the octal escapes the kernel writes, in the
// legacy two steps (hostfs/mountinfo.go): the four common escapes first, then
// any other valid three-digit octal sequence. The second step sees the output
// of the first, so `\134040` decodes to a space. An invalid escape is kept as
// written.
func decodeMountInfoPath(value string) string {
	result := strings.NewReplacer(
		`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`,
	).Replace(value)
	for index := 0; index+3 < len(result); {
		if result[index] != '\\' {
			index++
			continue
		}
		decoded, err := strconv.ParseUint(result[index+1:index+4], 8, 8)
		if err != nil {
			index++
			continue
		}
		result = result[:index] + string(rune(byte(decoded))) + result[index+4:]
		index++
	}
	return result
}
