package ops

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/statefs"
)

// ICloud is the iCloud Photos provider (legacy: iCloudCredentialProvider).
type ICloud struct {
	// StateDir is the cloud state directory (`storage.cloud_state_path`), under
	// which each credential's session directory lives.
	StateDir string
	// Clock bounds each request of the provider by what is left of its deadline;
	// nil leaves a request the bound of its own call.
	Clock clock.Clock
	// Endpoints, when set, answers the base URLs of a domain ("com" or "cn")
	// instead of Apple's: the seam a test points at a server of its own.
	Endpoints func(domain string) ICloudEndpoints
}

func (p ICloud) endpoints(domain string) ICloudEndpoints {
	if p.Endpoints != nil {
		return p.Endpoints(domain)
	}
	return appleEndpoints(domain)
}

var _ Provider = ICloud{}

// Descriptor is the provider's form, as the old server served it.
func (ICloud) Descriptor() Descriptor {
	return Descriptor{
		ID:          KindICloud,
		Title:       "cloudProvider.icloud.title",
		Description: "cloudProvider.icloud.description",
		Status:      ProviderEnabled,
		FormFields: []Field{
			{Name: "username", Label: "cloudProvider.icloud.field.username", Type: "email", Required: true, Placeholder: "you@icloud.com", Autocomplete: "username"},
			{Name: "password", Label: "cloudProvider.icloud.field.password", Type: "password", Required: true, Autocomplete: "current-password"},
			{Name: "domain", Label: "cloudProvider.icloud.field.domain", Type: "select", Required: true, Options: []Option{
				{Value: "com", Label: "cloudProvider.icloud.option.domain.com"},
				{Value: "cn", Label: "cloudProvider.icloud.option.domain.cn"},
			}},
		},
		ChallengeFields: icloudChallengeFields(),
		SecurityNote:    "cloudProvider.icloud.securityNote",
	}
}

func icloudChallengeFields() []Field {
	return []Field{{Name: "code", Label: "cloudProvider.icloud.challenge.field.code", Type: "text", Required: true, Placeholder: "123456", Autocomplete: "one-time-code"}}
}

// Identity needs a username and a password; the account is identified by the
// lower-cased username.
func (ICloud) Identity(inputs map[string]string) (Identity, error) {
	username := strings.TrimSpace(inputs["username"])
	password := strings.TrimSpace(inputs["password"])
	if username == "" || password == "" {
		return Identity{}, errors.New("username and password are required")
	}
	return Identity{
		Hash:        accountHash(username),
		Masked:      maskAccount(username),
		DefaultName: maskAccount(username),
		Public:      map[string]string{"domain": icloudDomain(inputs["domain"])},
	}, nil
}

// DefaultArtifactDir is the session directory of a credential.
func (p ICloud) DefaultArtifactDir(credential id.ID) string {
	root := filepath.Clean(strings.TrimSpace(p.StateDir))
	if root == "" || root == "." {
		root = filepath.Join("data", "app-state", "cloud")
	}
	return filepath.Join(root, string(KindICloud), credential.String())
}

// pendingICloud is a sign-in that waits for the code of an SMS: the client that
// asked for it, kept in memory only (legacy: pendingICloudAuth).
type pendingICloud struct {
	client  *icloudClient
	phoneID int
	mode    string
}

// Authenticate signs in with the SRP protocol; an account with two-factor
// authentication is sent an SMS code and answers pending_challenge (legacy:
// iCloudCredentialProvider.Authenticate).
func (p ICloud) Authenticate(dl wait.Deadline, in AuthInput) (AuthResult, error) {
	username := strings.TrimSpace(in.Inputs["username"])
	password := strings.TrimSpace(in.Inputs["password"])
	domain := icloudDomain(in.Inputs["domain"])
	if username == "" || password == "" {
		return AuthResult{}, errors.New("username and password are required")
	}
	if err := statefs.PrivateDir(in.ArtifactDir); err != nil {
		return AuthResult{}, err
	}
	client, err := newICloudClient(in.ArtifactDir, username, password, p.endpoints(domain), p.Clock)
	if err != nil {
		return AuthResult{}, fmt.Errorf("create icloud client: %w", err)
	}
	if err := client.signIn(dl, password); err != nil {
		return AuthResult{}, fmt.Errorf("icloud authentication failed: %w", err)
	}
	if !client.requires2FA() {
		if err := client.flush(); err != nil {
			return AuthResult{}, fmt.Errorf("persist icloud session: %w", err)
		}
		return AuthResult{
			Status: cloud.CredConnected, AuthStatus: AuthConnected, Public: in.Identity.Public, ArtifactDir: in.ArtifactDir,
		}, nil
	}
	phone := client.trustedPhones(dl)[0]
	mode := phone.PushMode
	if mode == "" {
		mode = "sms"
	}
	if err := client.requestSMSCode(dl, phone.ID, mode); err != nil {
		return AuthResult{}, fmt.Errorf("request SMS verification code: %w", err)
	}
	return AuthResult{
		Status: cloud.CredPendingChallenge, AuthStatus: AuthChallengeRequired, Public: in.Identity.Public, ArtifactDir: in.ArtifactDir,
		Challenge: icloudSMSChallenge(phone.NumberWithDialCode),
		Pending:   pendingICloud{client: client, phoneID: phone.ID, mode: mode},
	}, nil
}

// VerifyChallenge answers the SMS code of a pending sign-in and keeps the
// session it trusts.
func (ICloud) VerifyChallenge(dl wait.Deadline, in ChallengeInput) (AuthResult, error) {
	pending, ok := in.Pending.(pendingICloud)
	if !ok {
		return AuthResult{}, errors.New("pending iCloud authentication state is unavailable")
	}
	code := strings.TrimSpace(in.Inputs["code"])
	if code == "" {
		return AuthResult{}, errors.New("verification code is required")
	}
	if err := pending.client.verifySMSCode(dl, pending.phoneID, code, pending.mode); err != nil {
		return AuthResult{}, fmt.Errorf("icloud SMS verification failed: %w", err)
	}
	if err := pending.client.flush(); err != nil {
		return AuthResult{}, fmt.Errorf("persist icloud session: %w", err)
	}
	return AuthResult{
		Status: cloud.CredConnected, AuthStatus: AuthConnected, Public: in.Credential.PublicConfig, ArtifactDir: in.Credential.ArtifactDir,
	}, nil
}

func icloudSMSChallenge(maskedPhone string) *Challenge {
	return &Challenge{
		Type:        "verification_code",
		Title:       "cloudProvider.icloud.challenge.sms.title",
		Description: "cloudProvider.icloud.challenge.sms.description",
		Params:      map[string]string{"phone": maskedPhone},
		Fields:      icloudChallengeFields(),
	}
}

// NewImporter opens the stored session of a credential: nothing is read or
// sent until its first use (legacy: NewICloudProvider).
func (p ICloud) NewImporter(_ wait.Deadline, c cloud.Credential) (Importer, error) {
	if strings.TrimSpace(c.ArtifactDir) == "" {
		return nil, errors.New("cloud credential has no artifact directory")
	}
	return &icloudImporter{dir: c.ArtifactDir, ep: p.endpoints(icloudDomain(c.PublicConfig["domain"])), clock: p.Clock}, nil
}

func icloudDomain(domain string) string {
	if strings.ToLower(strings.TrimSpace(domain)) == "cn" {
		return "cn"
	}
	return "com"
}

func accountHash(username string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(username))))
	return hex.EncodeToString(sum[:])
}

// maskAccount keeps the first and last character of the name before the @.
func maskAccount(username string) string {
	username = strings.TrimSpace(username)
	if username == "" {
		return ""
	}
	if at := strings.Index(username, "@"); at >= 0 {
		return maskToken(username[:at]) + username[at:]
	}
	return maskToken(username)
}

func maskToken(s string) string {
	switch len(s) {
	case 0:
		return ""
	case 1:
		return "*"
	case 2:
		return s[:1] + "*"
	}
	return s[:1] + strings.Repeat("*", len(s)-2) + s[len(s)-1:]
}
