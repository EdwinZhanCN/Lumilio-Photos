package repofs

import (
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"lumilio.dev/server/internal/kernel/id"
)

// Names of the Repository root (contract/repository-format.md 2.6, 4).
const (
	PrivateRoot = ".lumilio"
	TempPrefix  = ".lumilio-tmp-"
	Inbox       = "inbox"

	RepoMarkerName = ".lumiliorepo"
	RepoLockName   = ".lumiliorepo.lock"
	RootMarkerName = ".lumilioroot"
	RootLockName   = ".lumilioroot.lock"

	// MaxNameBytes bounds the name of an asset sidecar (8.2).
	MaxNameBytes = 255
)

const (
	studioDir       = "user/studio"
	studioSuffix    = ".lumilio-sidecar"
	assetSidecarDir = "user/assets"
	assetSidecarExt = ".json"
	trashFilesDir   = "trash/files"
	trashInfoDir    = "trash/info"
	artifactsDir    = "cache/artifacts"
	cacheDirTag     = "cache/CACHEDIR.TAG"
	uploadsDir      = "work/uploads"
	tempDir         = "work/tmp"
	quarantineUp    = "quarantine/uploads"
	recoveryDirName = "quarantine/recovery"
	uploadManifest  = "session.json"
	uploadChunk     = "chunk-"
)

var rootNames = map[string]bool{
	RepoMarkerName: true, RepoLockName: true, RootMarkerName: true, RootLockName: true,
}

// IsReserved reports whether the first segment of a root-relative path is one
// of the reserved names of 2.6 (never user media).
func IsReserved(rootRelative string) bool {
	first, _, _ := strings.Cut(rootRelative, "/")
	return first == PrivateRoot || rootNames[first] || strings.HasPrefix(first, TempPrefix)
}

type namespace uint8

const (
	nsMedia namespace = iota + 1
	nsPrivate
)

// Path is a repository-relative slash path in one namespace: a media path
// (anywhere but under a reserved name) or a private path (under `.lumilio/`).
// Packages outside repofs hold paths as Path values, never as strings (DESIGN 11).
type Path struct {
	value string
	space namespace
}

// String is the slash path.
func (p Path) String() string { return p.value }

// IsZero reports the zero Path.
func (p Path) IsZero() bool { return p.value == "" }

// IsMedia reports a media path.
func (p Path) IsMedia() bool { return p.space == nsMedia }

// IsPrivate reports a path under `.lumilio/`.
func (p Path) IsPrivate() bool { return p.space == nsPrivate }

// Base is the last element.
func (p Path) Base() string { return path.Base(p.value) }

// Local is the name the Repository's os.Root takes: the slash path, which Root
// accepts on every system and package path can split, once the host could hold
// a file of that name.
func (p Path) Local() (string, error) {
	if p.IsZero() {
		return "", fmt.Errorf("%w: zero path", ErrPathInvalid)
	}
	if _, err := filepath.Localize(p.value); err != nil {
		return "", fmt.Errorf("%w: %q: %w", ErrPathInvalid, p.value, err)
	}
	return p.value, nil
}

// Dir is the parent of a private path below the private root.
func (p Path) Dir() (Path, error) {
	if !p.IsPrivate() || p.value == PrivateRoot {
		return Path{}, fmt.Errorf("%w: %q has no private parent", ErrPathNamespace, p.value)
	}
	return private(path.Dir(p.value))
}

// Child appends one portable segment to a private path.
func (p Path) Child(name string) (Path, error) {
	if !p.IsPrivate() || !segment(name) {
		return Path{}, fmt.Errorf("%w: %q below %q", ErrPathInvalid, name, p.value)
	}
	return private(p.value + "/" + name)
}

// ParseMedia reads a media path: valid (3.4) and not under a reserved name.
func ParseMedia(value string) (Path, error) {
	v, err := parse(value)
	if err != nil {
		return Path{}, err
	}
	if IsReserved(v) {
		return Path{}, fmt.Errorf("%w: %q is application-owned", ErrPathNamespace, value)
	}
	return Path{value: v, space: nsMedia}, nil
}

// ParsePrivate reads a path that must be `.lumilio` or below it.
func ParsePrivate(value string) (Path, error) {
	v, err := parse(value)
	if err != nil {
		return Path{}, err
	}
	return private(v)
}

func private(v string) (Path, error) {
	if v != PrivateRoot && !strings.HasPrefix(v, PrivateRoot+"/") {
		return Path{}, fmt.Errorf("%w: %q is not under %s", ErrPathNamespace, v, PrivateRoot)
	}
	return Path{value: v, space: nsPrivate}, nil
}

func parse(v string) (string, error) {
	if v == "" || !utf8.ValidString(v) || strings.IndexByte(v, 0) >= 0 {
		return "", fmt.Errorf("%w: empty, invalid UTF-8, or NUL-containing path", ErrPathInvalid)
	}
	if strings.ContainsRune(v, '\\') || isRooted(v) {
		return "", fmt.Errorf("%w: rooted or non-canonical path %q", ErrPathInvalid, v)
	}
	if !fs.ValidPath(v) || path.Clean(v) != v || v == "." {
		return "", fmt.Errorf("%w: %q", ErrPathInvalid, v)
	}
	for _, c := range strings.Split(v, "/") {
		if nonPortable(c) {
			return "", fmt.Errorf("%w: non-portable component %q", ErrPathInvalid, c)
		}
	}
	return v, nil
}

func segment(v string) bool {
	return v != "" && v != "." && v != ".." && !strings.ContainsAny(v, `/\`) && !nonPortable(v)
}

// nonPortable applies the Windows rules on every OS (3.4).
func nonPortable(c string) bool {
	if c == "" || strings.HasSuffix(c, " ") || strings.HasSuffix(c, ".") {
		return true
	}
	for _, r := range c {
		if r < 0x20 || strings.ContainsRune(`<>:"|?*`, r) {
			return true
		}
	}
	base := c
	if before, _, ok := strings.Cut(c, "."); ok {
		base = before
	}
	base = strings.ToUpper(base)
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9'
}

func isRooted(p string) bool {
	if p == "" {
		return false
	}
	if filepath.IsAbs(p) || p[0] == '/' || p[0] == '\\' {
		return true
	}
	return len(p) >= 2 && p[1] == ':' && (('a' <= p[0] && p[0] <= 'z') || ('A' <= p[0] && p[0] <= 'Z'))
}

func join(elements ...string) (Path, error) {
	v := path.Join(append([]string{PrivateRoot}, elements...)...)
	if _, err := parse(v); err != nil {
		return Path{}, err
	}
	return private(v)
}

func joinSegments(dir string, segs ...string) (Path, error) {
	for _, s := range segs {
		if !segment(s) {
			return Path{}, fmt.Errorf("%w: %q is not a single path component", ErrPathInvalid, s)
		}
	}
	return join(append([]string{dir}, segs...)...)
}

func mustJoin(elements ...string) Path {
	// The elements are constants of this package, valid by construction.
	p, _ := join(elements...)
	return p
}

// PrivateRootPath is `.lumilio` itself.
func PrivateRootPath() Path { return Path{value: PrivateRoot, space: nsPrivate} }

// Class is a directory class of the private tree (4.1).
type Class string

// The classes of 4.1; Unknown is anything else under `.lumilio/`.
const (
	ClassUser       Class = "user"
	ClassTrash      Class = "trash"
	ClassCache      Class = "cache"
	ClassWork       Class = "work"
	ClassQuarantine Class = "quarantine"
	ClassLogs       Class = "logs"
	ClassUnknown    Class = "unknown"
)

// Classify names the class of a private path.
func Classify(p Path) Class {
	rest, ok := strings.CutPrefix(p.value, PrivateRoot+"/")
	if !p.IsPrivate() || !ok {
		return ClassUnknown
	}
	first, _, _ := strings.Cut(rest, "/")
	if c := Class(first); policyOf(c).Class != ClassUnknown {
		return c
	}
	return ClassUnknown
}

// StudioPath is `user/studio/<asset>.lumilio-sidecar`.
func StudioPath(asset id.ID) (Path, error) {
	if asset.IsZero() {
		return Path{}, fmt.Errorf("%w: zero asset id", ErrPathInvalid)
	}
	return joinSegments(studioDir, asset.String()+studioSuffix)
}

// StudioDir is `user/studio`, where the Studio records are.
func StudioDir() Path { return mustJoin(studioDir) }

// StudioAsset reads the Asset of a Studio record path.
func StudioAsset(p Path) (id.ID, bool) {
	if !p.IsPrivate() || path.Dir(p.value) != path.Join(PrivateRoot, studioDir) {
		return id.ID{}, false
	}
	name, ok := strings.CutSuffix(path.Base(p.value), studioSuffix)
	if !ok || name == "" {
		return id.ID{}, false
	}
	a, err := id.Parse(name)
	return a, err == nil && a.String() == name
}

// IsStudioRecord reports a name in `user/studio/` ending `.lumilio-sidecar`.
func IsStudioRecord(p Path) bool {
	return p.IsPrivate() && path.Dir(p.value) == path.Join(PrivateRoot, studioDir) &&
		strings.HasSuffix(p.value, studioSuffix) && path.Base(p.value) != studioSuffix
}

// ErrSidecarUnrepresentable: the sidecar of an entry would need a name over 255 bytes.
var ErrSidecarUnrepresentable = fmt.Errorf("%w: asset sidecar path cannot exist on every supported volume", ErrPathInvalid)

// AssetSidecarPath is `user/assets/<entry>.json` (8.1).
func AssetSidecarPath(entry Path) (Path, error) {
	if !entry.IsMedia() {
		return Path{}, fmt.Errorf("%w: an asset sidecar names a media path, not %q", ErrPathNamespace, entry.value)
	}
	mirrored := entry.value + assetSidecarExt
	for _, name := range strings.Split(mirrored, "/") {
		if len(name) > MaxNameBytes {
			return Path{}, fmt.Errorf("%w: the sidecar of %q needs a %d-byte name", ErrSidecarUnrepresentable, entry.value, len(name))
		}
	}
	return join(assetSidecarDir, mirrored)
}

// AssetSidecarEntry is the exact inverse of AssetSidecarPath.
func AssetSidecarEntry(p Path) (Path, bool) {
	rest, ok := strings.CutPrefix(p.value, path.Join(PrivateRoot, assetSidecarDir)+"/")
	if !p.IsPrivate() || !ok {
		return Path{}, false
	}
	v, ok := strings.CutSuffix(rest, assetSidecarExt)
	if !ok {
		return Path{}, false
	}
	entry, err := ParseMedia(v)
	if err != nil {
		return Path{}, false
	}
	if m, err := AssetSidecarPath(entry); err != nil || m != p {
		return Path{}, false
	}
	return entry, true
}

// AssetSidecarDir is `user/assets`.
func AssetSidecarDir() Path { return mustJoin(assetSidecarDir) }

// TrashDirPath is `trash/files/<trashID>`.
func TrashDirPath(trash id.ID) (Path, error) {
	if trash.IsZero() {
		return Path{}, fmt.Errorf("%w: zero trash id", ErrPathInvalid)
	}
	return joinSegments(trashFilesDir, trash.String())
}

// TrashFilePath is `trash/files/<trashID>/<name>`.
func TrashFilePath(trash id.ID, name string) (Path, error) {
	if trash.IsZero() {
		return Path{}, fmt.Errorf("%w: zero trash id", ErrPathInvalid)
	}
	return joinSegments(trashFilesDir, trash.String(), name)
}

// TrashInfoPath is `trash/info/<trashID>.json`.
func TrashInfoPath(trash id.ID) (Path, error) {
	if trash.IsZero() {
		return Path{}, fmt.Errorf("%w: zero trash id", ErrPathInvalid)
	}
	return joinSegments(trashInfoDir, trash.String()+".json")
}

// TrashFilesDir and TrashInfoDir are the two trash directories.
func TrashFilesDir() Path { return mustJoin(trashFilesDir) }

// TrashInfoDir is `trash/info`.
func TrashInfoDir() Path { return mustJoin(trashInfoDir) }

// ArtifactID names a derivative: `cache/artifacts/<fence>/<stage>/<version>/<name>` (4.4).
type ArtifactID struct{ SourceFence, Stage, PipelineVersion, Name string }

// ArtifactPath is the path of an artifact.
func ArtifactPath(a ArtifactID) (Path, error) {
	return joinSegments(artifactsDir, a.SourceFence, a.Stage, a.PipelineVersion, a.Name)
}

// ArtifactsDir is `cache/artifacts`.
func ArtifactsDir() Path { return mustJoin(artifactsDir) }

// UploadSessionPath is `work/uploads/<session>`.
func UploadSessionPath(session id.ID) (Path, error) {
	return joinSegments(uploadsDir, session.String())
}

// UploadManifestPath is `work/uploads/<session>/session.json`.
func UploadManifestPath(session id.ID) (Path, error) {
	return joinSegments(uploadsDir, session.String(), uploadManifest)
}

// UploadChunkPath is `work/uploads/<session>/chunk-<n>`.
func UploadChunkPath(session id.ID, index int) (Path, error) {
	if index < 0 {
		return Path{}, fmt.Errorf("%w: chunk index %d", ErrPathInvalid, index)
	}
	return joinSegments(uploadsDir, session.String(), uploadChunk+strconv.Itoa(index))
}

// UploadFilePath is a staged file; a name equal to `session.json` or matching
// `chunk-<int>` is staged as `upload-<name>` (4.3).
func UploadFilePath(session id.ID, name string) (Path, error) {
	if name == uploadManifest || isChunkName(name) {
		name = "upload-" + name
	}
	return joinSegments(uploadsDir, session.String(), name)
}

func isChunkName(name string) bool {
	digits, ok := strings.CutPrefix(name, uploadChunk)
	if !ok || digits == "" {
		return false
	}
	_, err := strconv.Atoi(digits)
	return err == nil
}

// UploadsDir is `work/uploads`.
func UploadsDir() Path { return mustJoin(uploadsDir) }

// QuarantineUploadPath is `quarantine/uploads/<session>`.
func QuarantineUploadPath(session id.ID) (Path, error) {
	return joinSegments(quarantineUp, session.String())
}

// QuarantineUploadsDir is `quarantine/uploads`.
func QuarantineUploadsDir() Path { return mustJoin(quarantineUp) }

// RecoveryReceiptPath is `quarantine/recovery/<receipt>.json`.
func RecoveryReceiptPath(receipt id.ID) (Path, error) {
	return joinSegments(recoveryDirName, receipt.String()+".json")
}

// RecoveryReceiptDir is `quarantine/recovery/<receipt>`.
func RecoveryReceiptDir(receipt id.ID) (Path, error) {
	return joinSegments(recoveryDirName, receipt.String())
}

// RecoveryDir is `quarantine/recovery`.
func RecoveryDir() Path { return mustJoin(recoveryDirName) }

// RecoveryMovedPath is where a `work/` file lands: `quarantine/recovery/<receipt>/<path below .lumilio>`.
func RecoveryMovedPath(receipt id.ID, original Path) (Path, error) {
	rest, ok := strings.CutPrefix(original.value, PrivateRoot+"/")
	if !original.IsPrivate() || !ok {
		return Path{}, fmt.Errorf("%w: %q is not below %s", ErrPathNamespace, original.value, PrivateRoot)
	}
	return join(recoveryDirName, receipt.String(), rest)
}

// TempDirPath is `work/tmp`.
func TempDirPath() Path { return mustJoin(tempDir) }

// LogsDir is `logs`.
func LogsDir() Path { return mustJoin(string(ClassLogs)) }

// StagedSession reads the session of a path under `work/uploads/` or `quarantine/uploads/`.
func StagedSession(p Path) (id.ID, bool) {
	for _, dir := range []string{uploadsDir, quarantineUp} {
		if rest, ok := strings.CutPrefix(p.value, path.Join(PrivateRoot, dir)+"/"); ok && p.IsPrivate() {
			s, _, _ := strings.Cut(rest, "/")
			v, err := id.Parse(s)
			return v, err == nil
		}
	}
	return id.ID{}, false
}

// ParseStaged accepts a stored staging path: `<uploads|quarantine uploads>/<session uuid>/<name>`.
func ParseStaged(stored string) (Path, error) {
	p, err := ParsePrivate(stored)
	if err != nil {
		return Path{}, err
	}
	for _, dir := range []string{uploadsDir, quarantineUp} {
		rest, ok := strings.CutPrefix(p.value, path.Join(PrivateRoot, dir)+"/")
		if !ok {
			continue
		}
		sess, name, ok := strings.Cut(rest, "/")
		if _, err := id.Parse(sess); ok && err == nil && segment(name) {
			return p, nil
		}
	}
	return Path{}, fmt.Errorf("%w: %q is not a staged upload file", ErrPathNamespace, stored)
}
