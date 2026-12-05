package layout

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// Every private path is built here, one constructor per kind. An argument
// that is not a single valid path component is an error, so no caller can
// reach outside the kind it asked for.

const (
	studioDir        = "user/studio"
	studioSuffix     = ".lumilio-sidecar"
	assetSidecarDir  = "user/assets"
	assetSidecarExt  = ".json"
	trashFilesDir    = "trash/files"
	trashInfoDir     = "trash/info"
	artifactsDir     = "cache/artifacts"
	cacheDirTag      = "cache/CACHEDIR.TAG"
	uploadsDir       = "work/uploads"
	tempDir          = "work/tmp"
	quarantineUpload = "quarantine/uploads"
	recoveryDir      = "quarantine/recovery"
	uploadManifest   = "session.json"
	uploadChunk      = "chunk-"
)

func join(elements ...string) (Path, error) {
	value := path.Join(append([]string{PrivateRoot}, elements...)...)
	if _, err := parse(value); err != nil {
		return Path{}, err
	}
	return private(value)
}

func joinSegments(dir string, segments ...string) (Path, error) {
	for _, value := range segments {
		if !segment(value) {
			return Path{}, fmt.Errorf("%w: %q is not a single path component", ErrPathInvalid, value)
		}
	}
	return join(append([]string{dir}, segments...)...)
}

// Root is .lumilio/ itself.
func Root() Path { return Path{value: PrivateRoot, space: namespacePrivate} }

// ClassDir is the directory of one class.
func ClassDir(class Class) (Path, error) {
	if PolicyOf(class).Class == Unknown {
		return Path{}, fmt.Errorf("%w: %q is not a class", ErrPathNamespace, class)
	}
	return join(string(class))
}

// Studio is the Studio record of one Asset: user/studio/<assetID>.lumilio-sidecar.
func Studio(assetID uuid.UUID) (Path, error) {
	return joinSegments(studioDir, assetID.String()+studioSuffix)
}

// StudioDir holds every Studio record.
func StudioDir() Path { return mustJoin(studioDir) }

// StudioAssetID returns the Asset ID a Studio record path names.
func StudioAssetID(p Path) (uuid.UUID, bool) {
	if !p.IsPrivate() || path.Dir(p.value) != path.Join(PrivateRoot, studioDir) {
		return uuid.Nil, false
	}
	name, ok := strings.CutSuffix(path.Base(p.value), studioSuffix)
	if !ok || name == "" {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(name)
	return id, err == nil && id.String() == name
}

// IsStudioRecord reports whether p names a Studio record file.
func IsStudioRecord(p Path) bool {
	return p.IsPrivate() && path.Dir(p.value) == path.Join(PrivateRoot, studioDir) &&
		strings.HasSuffix(p.value, studioSuffix) && path.Base(p.value) != studioSuffix
}

// MaxNameBytes is the longest single name, in UTF-8 bytes, that every
// supported volume holds. ext4 and the other Linux filesystems count 255
// bytes. NTFS, exFAT, FAT32, and HFS+ count 255 UTF-16 code units, and a
// name of 255 bytes never has more units than bytes. APFS is no stricter.
const MaxNameBytes = 255

// ErrAssetSidecarUnrepresentable reports a media entry whose sidecar path
// cannot exist on every supported volume: a name in
// user/assets/<entry path>.json, usually the one the .json suffix lengthens,
// is longer than [MaxNameBytes]. The sidecar writer skips such an entry and
// records the reason. It never truncates the name, because a shortened name
// would mirror a different entry.
var ErrAssetSidecarUnrepresentable = fmt.Errorf("%w: asset sidecar path cannot exist on every supported volume", ErrPathInvalid)

// AssetSidecar is the portable sidecar of one media entry:
// user/assets/<entry path>.json. An entry whose sidecar path would hold a
// name longer than [MaxNameBytes] has none ([ErrAssetSidecarUnrepresentable]).
// Only names bind: Repository I/O opens one name at a time below the
// Repository root (os.Root), so no total path limit applies, including
// Windows' MAX_PATH.
func AssetSidecar(entry Path) (Path, error) {
	if !entry.IsMedia() {
		return Path{}, fmt.Errorf("%w: an asset sidecar names a media path, not %q", ErrPathNamespace, entry.value)
	}
	mirrored := entry.value + assetSidecarExt
	for _, name := range strings.Split(mirrored, "/") {
		if len(name) > MaxNameBytes {
			return Path{}, fmt.Errorf("%w: the sidecar of %q needs a %d-byte name, over the %d-byte limit",
				ErrAssetSidecarUnrepresentable, entry.value, len(name), MaxNameBytes)
		}
	}
	return join(assetSidecarDir, mirrored)
}

// AssetSidecarEntry inverts [AssetSidecar]: it returns the media entry whose
// sidecar p is. It reports false for any other path, including one below
// user/assets/ that AssetSidecar would never build: no .json suffix, an
// entry that is not media, or a name over [MaxNameBytes].
func AssetSidecarEntry(p Path) (Path, bool) {
	rest, ok := strings.CutPrefix(p.value, path.Join(PrivateRoot, assetSidecarDir)+"/")
	if !p.IsPrivate() || !ok {
		return Path{}, false
	}
	value, ok := strings.CutSuffix(rest, assetSidecarExt)
	if !ok {
		return Path{}, false
	}
	entry, err := ParseMedia(value)
	if err != nil {
		return Path{}, false
	}
	if mirrored, err := AssetSidecar(entry); err != nil || mirrored != p {
		return Path{}, false
	}
	return entry, true
}

// AssetSidecarDir holds every asset sidecar.
func AssetSidecarDir() Path { return mustJoin(assetSidecarDir) }

// TrashDir holds one trashed original: trash/files/<trashID>/.
func TrashDir(trashID uuid.UUID) (Path, error) {
	if trashID == uuid.Nil {
		return Path{}, fmt.Errorf("%w: zero trash ID", ErrPathInvalid)
	}
	return joinSegments(trashFilesDir, trashID.String())
}

// TrashFile is a trashed original under its own name:
// trash/files/<trashID>/<name>.
func TrashFile(trashID uuid.UUID, name string) (Path, error) {
	if trashID == uuid.Nil {
		return Path{}, fmt.Errorf("%w: zero trash ID", ErrPathInvalid)
	}
	return joinSegments(trashFilesDir, trashID.String(), name)
}

// TrashInfo describes one trashed original: trash/info/<trashID>.json.
func TrashInfo(trashID uuid.UUID) (Path, error) {
	if trashID == uuid.Nil {
		return Path{}, fmt.Errorf("%w: zero trash ID", ErrPathInvalid)
	}
	return joinSegments(trashInfoDir, trashID.String()+".json")
}

// TrashFilesDir and TrashInfoDir are the two halves of the trash.
func TrashFilesDir() Path { return mustJoin(trashFilesDir) }
func TrashInfoDir() Path  { return mustJoin(trashInfoDir) }

// ArtifactID identifies one immutable derivative: the content fence of its
// source, the pipeline stage, the pipeline version, and the file name. The
// catalog stores this identity, never the path.
type ArtifactID struct{ SourceFence, Stage, PipelineVersion, Name string }

// Artifact is cache/artifacts/<source fence>/<stage>/<pipeline version>/<name>.
func Artifact(id ArtifactID) (Path, error) {
	return joinSegments(artifactsDir, id.SourceFence, id.Stage, id.PipelineVersion, id.Name)
}

// ArtifactsDir holds every artifact.
func ArtifactsDir() Path { return mustJoin(artifactsDir) }

// UploadSession is the one directory of a chunked upload session:
// work/uploads/<sessionID>/. Ending the session removes it.
func UploadSession(sessionID uuid.UUID) (Path, error) {
	return joinSegments(uploadsDir, sessionID.String())
}

// UploadManifest is work/uploads/<sessionID>/session.json.
func UploadManifest(sessionID uuid.UUID) (Path, error) {
	return joinSegments(uploadsDir, sessionID.String(), uploadManifest)
}

// UploadChunk is work/uploads/<sessionID>/chunk-<index>.
func UploadChunk(sessionID uuid.UUID, index int) (Path, error) {
	if index < 0 {
		return Path{}, fmt.Errorf("%w: chunk index %d", ErrPathInvalid, index)
	}
	return joinSegments(uploadsDir, sessionID.String(), uploadChunk+strconv.Itoa(index))
}

// UploadFile is the one file an upload session stages for commit:
// work/uploads/<sessionID>/<name>. A single-part upload, a merged chunked
// upload, and a cloud import each stage one file in their own session. A
// name the session itself owns is staged as upload-<name>.
func UploadFile(sessionID uuid.UUID, name string) (Path, error) {
	if name == uploadManifest || isChunkName(name) {
		name = "upload-" + name
	}
	return joinSegments(uploadsDir, sessionID.String(), name)
}

func isChunkName(name string) bool {
	digits, ok := strings.CutPrefix(name, uploadChunk)
	if !ok || digits == "" {
		return false
	}
	_, err := strconv.Atoi(digits)
	return err == nil
}

// UploadsDir holds every upload session.
func UploadsDir() Path { return mustJoin(uploadsDir) }

// QuarantineUpload keeps a failed upload session whole for a human
// decision: quarantine/uploads/<sessionID>/.
func QuarantineUpload(sessionID uuid.UUID) (Path, error) {
	return joinSegments(quarantineUpload, sessionID.String())
}

// QuarantineUploadFile is one file of a quarantined upload session.
func QuarantineUploadFile(sessionID uuid.UUID, name string) (Path, error) {
	return joinSegments(quarantineUpload, sessionID.String(), name)
}

// QuarantineUploadsDir holds every quarantined upload session.
func QuarantineUploadsDir() Path { return mustJoin(quarantineUpload) }

// RecoveryReceipt is quarantine/recovery/<receiptID>.json.
func RecoveryReceipt(receiptID uuid.UUID) (Path, error) {
	return joinSegments(recoveryDir, receiptID.String()+".json")
}

// RecoveryReceiptDir holds the bytes one registration moved:
// quarantine/recovery/<receiptID>/.
func RecoveryReceiptDir(receiptID uuid.UUID) (Path, error) {
	return joinSegments(recoveryDir, receiptID.String())
}

// RecoveryDir holds every receipt.
func RecoveryDir() Path { return mustJoin(recoveryDir) }

// RecoveryMoved is where a registration moves one preserved file:
// quarantine/recovery/<receiptID>/<its path below .lumilio>.
func RecoveryMoved(receiptID uuid.UUID, original Path) (Path, error) {
	rest, ok := strings.CutPrefix(original.value, PrivateRoot+"/")
	if !original.IsPrivate() || !ok {
		return Path{}, fmt.Errorf("%w: %q is not below %s", ErrPathNamespace, original.value, PrivateRoot)
	}
	return join(recoveryDir, receiptID.String(), rest)
}

// Log is one file under logs/, such as operations.log or a rotated
// operations.log.1.
func Log(name string) (Path, error) { return joinSegments(string(Logs), name) }

// LogsDir holds the Repository's audit logs.
func LogsDir() Path { return mustJoin(string(Logs)) }

// Temp is a fresh name for an atomic-write temporary: work/tmp/<uuid>.
// Temporaries are created beside nothing they replace, so an interrupted
// write leaves its bytes in work/, which startup clears.
func Temp() Path { return mustJoin(tempDir, uuid.NewString()) }

// TempDir holds atomic-write temporaries.
func TempDir() Path { return mustJoin(tempDir) }

// RootTemp is a fresh temporary name for a Repository or Storage Location
// root: a probe or a marker temporary.
func RootTemp(purpose string) (string, error) {
	if !segment(purpose) {
		return "", fmt.Errorf("%w: temporary purpose %q", ErrPathInvalid, purpose)
	}
	return TempPrefix + purpose + "-" + uuid.NewString(), nil
}

// TempPattern is the os.CreateTemp pattern of a root temporary, such as
// .lumilio-tmp-volume-probe-*. It panics on a purpose that is not one path
// component, which is a programming error.
func TempPattern(purpose string) string {
	if !segment(purpose) {
		panic(fmt.Sprintf("layout: temporary purpose %q", purpose))
	}
	return TempPrefix + purpose + "-*"
}

// Child is the named entry of a private directory, for walking the tree.
func (p Path) Child(name string) (Path, error) {
	if !p.IsPrivate() || !segment(name) {
		return Path{}, fmt.Errorf("%w: %q below %q", ErrPathInvalid, name, p.value)
	}
	return private(p.value + "/" + name)
}

// ParseStaged validates a staged upload file that was stored as text, such
// as a staging commit row: work/uploads/<session>/<name>, or the same file
// in quarantine/uploads/ after a failure.
func ParseStaged(stored string) (Path, error) {
	p, err := Parse(stored)
	if err != nil {
		return Path{}, err
	}
	for _, dir := range []string{uploadsDir, quarantineUpload} {
		rest, ok := strings.CutPrefix(p.value, path.Join(PrivateRoot, dir)+"/")
		if !ok {
			continue
		}
		session, name, ok := strings.Cut(rest, "/")
		if _, err := uuid.Parse(session); ok && err == nil && segment(name) {
			return p, nil
		}
	}
	return Path{}, fmt.Errorf("%w: %q is not a staged upload file", ErrPathNamespace, stored)
}

// StagedSession returns the session a staged file belongs to.
func StagedSession(p Path) (uuid.UUID, bool) {
	for _, dir := range []string{uploadsDir, quarantineUpload} {
		if rest, ok := strings.CutPrefix(p.value, path.Join(PrivateRoot, dir)+"/"); ok && p.IsPrivate() {
			session, _, _ := strings.Cut(rest, "/")
			id, err := uuid.Parse(session)
			return id, err == nil
		}
	}
	return uuid.Nil, false
}

func mustJoin(elements ...string) Path {
	p, err := join(elements...)
	if err != nil {
		panic(err)
	}
	return p
}
