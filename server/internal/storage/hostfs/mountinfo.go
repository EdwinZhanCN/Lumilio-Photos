package hostfs

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// IsLinuxMountPoint reports whether path is itself a mount point in
// /proc/self/mountinfo. It is always false off Linux.
func IsLinuxMountPoint(path string) (bool, error) {
	if runtime.GOOS != "linux" {
		return false, nil
	}
	file, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return false, fmt.Errorf("read Linux mount information: %w", err)
	}
	defer file.Close()
	return mountInfoContainsPath(file, path)
}

func mountInfoContainsPath(reader io.Reader, path string) (bool, error) {
	cleanPath, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return false, err
	}
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 6 {
			continue
		}
		mountPath := decodeMountInfoPath(fields[4])
		if filepath.Clean(mountPath) == cleanPath {
			return true, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return false, err
	}
	return false, nil
}

func decodeMountInfoPath(value string) string {
	result := strings.NewReplacer(
		`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`,
	).Replace(value)
	// Linux may encode other octal bytes. Preserve invalid encodings rather than
	// guessing, but decode valid three-digit sequences for exact comparisons.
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
		result = result[:index] + string(byte(decoded)) + result[index+4:]
		index++
	}
	return result
}
