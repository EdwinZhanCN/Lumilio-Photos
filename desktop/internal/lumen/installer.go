package lumen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"desktop/internal/platform"
	"desktop/internal/platform/stateversion"
)

const InstallSchemaVersion = 1

// InstallJournal records an install in progress so that a crash between
// extraction and the current pointer can be completed or discarded.
type InstallJournal struct {
	SchemaVersion int    `json:"schemaVersion"`
	Phase         string `json:"phase"`
	Version       string `json:"version"`
	Platform      string `json:"platform"`
	TargetHash    string `json:"targetHash"`
	Target        string `json:"target,omitempty"`
	Staging       string `json:"staging,omitempty"`
}

// CurrentPointer names the installed Lumi release. Every path is relative to
// the installation root; nothing is found by directory scanning or PATH.
type CurrentPointer struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       string `json:"version"`
	Platform      string `json:"platform"`
	Lumi          string `json:"lumi"`
	Lumid         string `json:"lumid"`
	SHA256        string `json:"sha256"`
}

// Binaries resolves the installed lumi and lumid executables.
func (c CurrentPointer) Binaries(root string) (lumi, lumid string, err error) {
	if lumi, err = safeJoin(root, c.Lumi); err != nil {
		return "", "", err
	}
	if lumid, err = safeJoin(root, c.Lumid); err != nil {
		return "", "", err
	}
	return lumi, lumid, nil
}

func LoadCurrent(root string) (CurrentPointer, error) {
	data, err := os.ReadFile(filepath.Join(root, "current.json"))
	if err != nil {
		return CurrentPointer{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var current CurrentPointer
	if err := decoder.Decode(&current); err != nil {
		return CurrentPointer{}, err
	}
	if err := stateversion.Check("Lumi current pointer", current.SchemaVersion, InstallSchemaVersion); err != nil {
		return CurrentPointer{}, err
	}
	if strings.TrimSpace(current.Version) == "" || strings.TrimSpace(current.Platform) == "" {
		return CurrentPointer{}, errors.New("invalid Lumi current pointer")
	}
	lumi, lumid, err := current.Binaries(root)
	if err != nil {
		return CurrentPointer{}, err
	}
	for _, binary := range []string{lumi, lumid} {
		if err := verifyRegular(binary); err != nil {
			return CurrentPointer{}, fmt.Errorf("installed Lumi binary %s: %w", filepath.Base(binary), err)
		}
	}
	return current, nil
}

func writeCurrent(root string, current CurrentPointer) error {
	current.SchemaVersion = InstallSchemaVersion
	data, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return err
	}
	return platform.WriteAtomic(filepath.Join(root, "current.json"), append(data, '\n'), 0o600)
}

func writeJournal(root string, journal InstallJournal) error {
	journal.SchemaVersion = InstallSchemaVersion
	data, err := json.MarshalIndent(journal, "", "  ")
	if err != nil {
		return err
	}
	return platform.WriteAtomic(filepath.Join(root, "install.json"), append(data, '\n'), 0o600)
}

func verifyRegular(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return errors.New("path is not a regular file")
	}
	return nil
}

func validateRelativePath(value string) error {
	if strings.TrimSpace(value) == "" || filepath.IsAbs(value) {
		return fmt.Errorf("unsafe Lumi archive path %q", value)
	}
	clean := filepath.Clean(filepath.FromSlash(value))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("unsafe Lumi archive path %q", value)
	}
	return nil
}

func safeJoin(root, relative string) (string, error) {
	if err := validateRelativePath(relative); err != nil {
		return "", err
	}
	root = filepath.Clean(root)
	joined := filepath.Clean(filepath.Join(root, filepath.FromSlash(relative)))
	if joined != root && !strings.HasPrefix(joined, root+string(os.PathSeparator)) {
		return "", fmt.Errorf("path escapes Lumi root: %q", relative)
	}
	return joined, nil
}

func safeVersionName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "unknown"
	}
	var builder strings.Builder
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			builder.WriteRune(r)
		} else {
			builder.WriteByte('_')
		}
	}
	return builder.String()
}
