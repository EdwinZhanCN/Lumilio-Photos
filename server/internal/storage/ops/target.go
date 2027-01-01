package ops

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/policy"
)

const tokenVersion = "v1."

// token is "v1." plus the hex HMAC-SHA256 of the fingerprint under the
// generation's key, so it is opaque to a client, cannot be made for another
// target, and dies with its generation as the old one died with its process
// (DESIGN 11, "The token key").
func (s *Service) token(a policy.Assessment) (string, error) {
	if len(s.cfg.TokenKey) == 0 {
		return "", ErrNoTokenKey
	}
	mac := hmac.New(sha256.New, s.cfg.TokenKey)
	mac.Write([]byte(policy.Fingerprint(a)))
	return tokenVersion + hex.EncodeToString(mac.Sum(nil)), nil
}

func failureOf(err error) policy.Failure {
	switch {
	case err == nil:
		return policy.FailNone
	case errors.Is(err, fs.ErrPermission):
		return policy.FailPermission
	}
	return policy.FailOther
}

func accessOf(err error) policy.Access {
	switch {
	case err == nil:
		return policy.AccessPresent
	case errors.Is(err, fs.ErrPermission):
		return policy.AccessPermissionDenied
	case errors.Is(err, fs.ErrNotExist):
		return policy.AccessAbsent
	}
	return policy.AccessUnknown
}

func markerOf(state repofs.ReadState, markerID id.ID) policy.Marker {
	m := policy.Marker{State: string(state)}
	if state == repofs.MarkerValid {
		m.ID = markerID.String()
	}
	return m
}

// ObserveTarget is one observation of a create or open target (legacy:
// storage_observation.go ObserveStorageTarget; DESIGN 11, "The observation").
// It reads and changes nothing. The sample walks up through parents while the
// Stat answers "absent" and must end on a present directory.
//
// TODO(port): native/hostfs has no placeholder probe, so Placeholder is false
// and PlaceholderRead is FailNone, as the old Linux build; the platforms that
// had one (cloud placeholders) are not observed.
func (s *Service) ObserveTarget(path string) policy.TargetFacts {
	f := policy.TargetFacts{Path: filepath.Clean(path), Platform: runtime.GOOS}
	info, err := os.Stat(f.Path)
	f.Access = accessOf(err)
	if err == nil && info == nil {
		f.Access = policy.AccessUnknown
	}
	rd := s.cfg.Lifecycle.ReadRootMarker(f.Path)
	f.RootMarker = markerOf(rd.State, rootID(rd))
	rp := s.cfg.Lifecycle.ReadRepoMarker(f.Path)
	f.RepoMarker = markerOf(rp.State, repoID(rp))

	sample, access, serr := f.Path, f.Access, err
	for access == policy.AccessAbsent {
		parent := filepath.Dir(sample)
		if parent == sample {
			break
		}
		sample = parent
		var si os.FileInfo
		si, serr = os.Stat(sample)
		access = accessOf(serr)
		if serr == nil && !si.IsDir() {
			access = policy.AccessUnknown
		}
	}
	if access != policy.AccessPresent {
		f.Sample = failureOf(serr)
		if f.Sample == policy.FailNone {
			f.Sample = policy.FailOther
		}
		return f
	}
	if si, err := os.Stat(sample); err != nil || !si.IsDir() {
		f.Sample = failureOf(err)
		if f.Sample == policy.FailNone {
			f.Sample = policy.FailOther
		}
		return f
	}
	canon, err := filepath.EvalSymlinks(sample)
	if err != nil {
		f.Sample = failureOf(err)
		return f
	}
	canon = filepath.Clean(canon)
	pi := hostfs.InspectPathReadOnly(canon)
	if pi.MountPath == "" {
		f.Sample = policy.FailOther
		return f
	}
	f.SamplePath = canon
	f.Filesystem, f.MountID, f.MountSource, f.Device = pi.Filesystem, pi.MountID, pi.MountSource, pi.Device
	f.MountPath = filepath.Clean(pi.MountPath)
	f.Removable, f.CloudProvider = pi.RemovableLikely, pi.CloudSyncProvider
	if f.Access == policy.AccessPresent {
		entries, derr := os.ReadDir(f.Path)
		f.Directory = failureOf(derr)
		f.Empty = derr == nil && len(entries) == 0
	}
	return f
}

func rootID(r repofs.RootReading) id.ID {
	if r.State != repofs.MarkerValid {
		return id.ID{}
	}
	return r.Marker.ID()
}

func repoID(r repofs.RepoReading) id.ID {
	if r.State != repofs.MarkerValid {
		return id.ID{}
	}
	return r.Marker.ID()
}

// ValidateDirectory is ValidateRepositoryDirectoryName (legacy:
// repo_provisioning.go:414-428): a portable single segment of letters, digits,
// space, hyphen and underscore, never lowercased, trimmed or repaired.
func ValidateDirectory(name string) error {
	if err := ValidateName(name); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidDirectory, err)
	}
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '_' {
			continue
		}
		return fmt.Errorf("%w: character %q is not allowed", ErrInvalidDirectory, r)
	}
	return nil
}

// targetPath is the direct child of a Storage Location a command targets
// (legacy: resolveRepositoryCreatePath): the primary's is always "primary".
func targetPath(root, directory string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errors.New("storage location is not configured")
	}
	root = filepath.Clean(root)
	if c, err := filepath.EvalSymlinks(root); err == nil {
		root = c
	}
	abs, err := filepath.Abs(filepath.Join(root, directory))
	if err != nil {
		return "", fmt.Errorf("invalid repository path: %w", err)
	}
	if filepath.Dir(abs) != root || filepath.Base(abs) != directory {
		return "", errors.New("repository path must be a direct child of a Storage Location")
	}
	des, err := os.ReadDir(root)
	if err != nil {
		return "", fmt.Errorf("list storage location: %w", err)
	}
	for _, de := range des {
		if n := de.Name(); n != directory && strings.EqualFold(n, directory) {
			return "", fmt.Errorf("%w: %q already exists as %q", ErrDirectoryConflict, directory, n)
		}
	}
	return abs, nil
}

// Assessed is a target's review: the assessment with its token and the path it
// resolved, which never leaves the server.
type Assessed struct {
	policy.Assessment
	Path string
}

// ExistingID is the identity of a valid marker already at the target, or "".
func (a Assessed) ExistingID() string {
	if a.Facts.RepoMarker.State != string(repofs.MarkerValid) {
		return ""
	}
	return a.Facts.RepoMarker.ID
}

// assess resolves and observes a target in a Location and signs the result
// (legacy: assessResolvedCreateTarget, shared by the review and the command, so
// a token minted by one matches the other).
func (s *Service) assess(dl wait.Deadline, intent policy.Intent, location storage.Location, directory string) (Assessed, error) {
	path, err := targetPath(location.Path, directory)
	if err != nil {
		return Assessed{}, err
	}
	facts := s.ObserveTarget(path)
	current := ""
	if intent == policy.IntentOpenRepository && location.MountFingerprint != "" {
		current = hostfs.InspectPathReadOnly(path).MountFingerprint
	}
	a := policy.Assess(intent, location.ID, string(location.Kind), directory, facts, location.MountFingerprint, current)
	if a.Token, err = s.token(a); err != nil {
		return Assessed{}, err
	}
	return Assessed{Assessment: a, Path: path}, nil
}

// locationFor is the Storage Location a command names: the default one for the
// zero id. Its root marker must be there and name it (legacy:
// resolveStorageLocationForCreate, validateRegisteredStorageLocationMarker):
// nothing is created or assessed in a Location whose `.lumilioroot` is missing
// or names another id.
func (s *Service) locationFor(dl wait.Deadline, lid id.ID) (storage.Location, error) {
	loc, err := s.registeredLocation(dl, lid)
	if err != nil {
		return storage.Location{}, err
	}
	rd := s.cfg.Lifecycle.ReadRootMarker(loc.Path)
	if rd.State != repofs.MarkerValid || rd.Marker.ID() != loc.ID {
		return storage.Location{}, fmt.Errorf("%w: %s", ErrStorageLocationInvalid, loc.Path)
	}
	return loc, nil
}

func (s *Service) registeredLocation(dl wait.Deadline, lid id.ID) (storage.Location, error) {
	if lid.IsZero() {
		d, err := s.cfg.Catalog.DefaultLocation(nil, dl)
		if err != nil {
			return storage.Location{}, err
		}
		if !d.Found {
			return storage.Location{}, storage.ErrStorageLocationNotFound
		}
		return d.Location, nil
	}
	f, err := s.cfg.Catalog.Location(nil, dl, lid)
	if err != nil {
		return storage.Location{}, err
	}
	if !f.Found {
		return storage.Location{}, storage.ErrStorageLocationNotFound
	}
	return f.Location, nil
}

// Assess is POST /storage/assessments: the read-only review of a create or open
// target. It writes nothing. setup_primary and open_repository always use the
// default Location, and setup_primary's folder is "primary" (legacy:
// AssessCreateTarget).
func (s *Service) Assess(dl wait.Deadline, intent policy.Intent, lid id.ID, directory string) (Assessed, error) {
	switch intent {
	case policy.IntentSetupPrimary:
		directory, lid = "primary", id.ID{}
	case policy.IntentOpenRepository:
		lid = id.ID{}
		fallthrough
	case policy.IntentCreateRepository:
		if err := ValidateDirectory(directory); err != nil {
			return Assessed{}, err
		}
	default:
		return Assessed{}, fmt.Errorf("%w: unknown storage intent %q", storage.ErrPathNotAllowed, intent)
	}
	loc, err := s.locationFor(dl, lid)
	if err != nil {
		return Assessed{}, err
	}
	return s.assess(dl, intent, loc, directory)
}

// AssessPrimary is the setup_primary review of the default Location, for
// `setup` (built after this unit), which admits it through AdmitTarget.
func (s *Service) AssessPrimary(dl wait.Deadline) (Assessed, error) {
	return s.Assess(dl, policy.IntentSetupPrimary, id.ID{}, "")
}

// Consent is what a command's request carries of the risk gate.
type Consent struct {
	Token         string
	Acknowledged  []string
	TokenRequired bool
	// TargetID names the target in the refusal audit when the command has one
	// before it runs (a candidate's folder name); create has none yet.
	TargetID string
	// TargetName is what the refusal audit calls the target, which has no row.
	TargetName string
}

// AdmitTarget runs policy.DecideRisk on an assessed target and, for every
// refusal, writes the rejected audit row before the refusal is answered
// (DESIGN 11, "Where DecideRisk runs"; legacy: admitAssessedTarget). An audit
// that cannot be written still refuses with the decision, as the old gate did.
//
// A request id that already has a journal row is not refused: the row passed
// this gate when it was written, the target has changed since because the
// command ran, and the begin that follows only answers the row or a conflict.
func (s *Service) AdmitTarget(dl wait.Deadline, req Request, action string, c Consent, a Assessed) ([]policy.Risk, error) {
	risks, err := policy.DecideRisk(policy.Consent{Token: c.Token, Acknowledged: c.Acknowledged, TokenRequired: c.TokenRequired}, a.Assessment)
	var ref *policy.Refusal
	if !errors.As(err, &ref) {
		return risks, err
	}
	if key := strings.TrimSpace(req.RequestID); key != "" && ref.Stage != "storage_support" {
		prev, perr := s.cfg.Catalog.OperationByRequest(nil, dl, key)
		if perr != nil {
			return nil, perr
		}
		if prev.Found {
			return a.Risks, nil
		}
	}
	details := map[string]any{"problem": string(ref.Problem)}
	if ref.Stage != "storage_support" {
		codes := make([]string, 0, len(ref.Risks))
		for _, r := range ref.Risks {
			codes = append(codes, string(r))
		}
		details = map[string]any{
			"risk_warnings": codes, "acknowledged_risks": c.Acknowledged,
			"assessment_token_present": strings.TrimSpace(c.Token) != "",
		}
	}
	if werr := s.cfg.Catalog.RecordAudit(Foreground, dl, storage.AuditInput{
		Actor: req.Actor, ActorUserID: req.ActorUserID, HostInstanceID: s.host(req), RequestID: req.RequestID,
		Action: action, TargetType: "repository", TargetID: c.TargetID, TargetName: c.TargetName, ConfirmationType: "none", NewPath: a.Path,
		Result: storage.AuditResultRejected, FailureStage: ref.Stage, Details: details,
	}); werr != nil {
		s.log.Warn("persist rejected storage decision", "stage", ref.Stage, "error", werr)
	}
	return nil, err
}
