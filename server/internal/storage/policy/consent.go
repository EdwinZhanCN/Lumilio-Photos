package policy

import (
	"crypto/subtle"
	"fmt"
	"slices"
	"sort"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
)

// Intent names the command an assessment was made for; consent is bound to it.
type Intent string

// The intents.
const (
	IntentCreateRepository Intent = "create_repository"
	IntentSetupPrimary     Intent = "setup_primary"
	IntentOpenRepository   Intent = "open_repository"
)

// Assessment is the review of one target (legacy: CreateTargetAssessment).
type Assessment struct {
	Intent       Intent
	Location     id.ID
	LocationKind string // storage_locations.kind
	Directory    string // the direct-child folder name ("primary" for setup_primary)
	Facts        TargetFacts
	Class        Classification // ClassifyTarget(Facts, LocationKind != "default")
	Risks        []Risk         // Class.Risks, then mount_fingerprint_changed
	Token        string         // set by storage/ops
}

// Assess builds the assessment without its token. mount_fingerprint_changed is
// appended when the intent is open_repository, the Location's registered mount
// is not "", the classification has no problem, and the current mount is not ""
// and differs from it (legacy: assessResolvedCreateTarget).
func Assess(intent Intent, location id.ID, kind, directory string, f TargetFacts, registeredMount, currentMount string) Assessment {
	class := ClassifyTarget(f, kind != "default")
	a := Assessment{
		Intent: intent, Location: location, LocationKind: kind, Directory: directory,
		Facts: f, Class: class, Risks: slices.Clone(class.Risks),
	}
	if intent == IntentOpenRepository && registeredMount != "" && class.Problem == "" &&
		currentMount != "" && currentMount != registeredMount {
		a.Risks = append(a.Risks, RiskMountChanged)
	}
	return a
}

// Fingerprint is the fact set a token binds (legacy: createTargetFingerprint):
// intent, target identity, classification, the sorted risks and the marker and
// mount facts. Capacity is not in it, so free-space changes never stale a review.
func Fingerprint(a Assessment) string {
	risks := make([]string, 0, len(a.Risks))
	for _, r := range a.Risks {
		risks = append(risks, string(r))
	}
	sort.Strings(risks)
	f := a.Facts
	return strings.Join([]string{
		"lumilio.storage.consent.v1",
		string(a.Intent),
		a.Location.String(),
		a.LocationKind,
		a.Directory,
		f.Path,
		string(a.Class.Support),
		string(a.Class.Problem),
		strings.Join(risks, ","),
		string(f.Access),
		fmt.Sprintf("empty=%t", f.Empty),
		fmt.Sprintf("placeholder=%t", f.Placeholder),
		f.Filesystem,
		f.Platform,
		f.MountID,
		f.MountSource,
		f.MountPath,
		f.Device,
		fmt.Sprintf("remote=%t", f.Remote),
		fmt.Sprintf("removable=%t", f.Removable),
		f.CloudProvider,
		f.RootMarker.State,
		f.RootMarker.ID,
		f.RepoMarker.State,
		f.RepoMarker.ID,
	}, "\x00")
}

// Consent is the request's side of the risk gate.
type Consent struct {
	Token         string   // the request's assessment_token
	Acknowledged  []string // the request's acknowledged_risks
	TokenRequired bool     // true only for setup_primary's adoption
}

// Refusal is every refusal of DecideRisk.
type Refusal struct {
	Stage   string       // the audit's failure_stage
	Problem problem.Code // the code answered
	Risks   []Risk       // the confirmation's members
	Token   string       // set only for StorageConfirmationRequired
}

func (r *Refusal) Error() string {
	codes := make([]string, 0, len(r.Risks))
	for _, k := range r.Risks {
		codes = append(codes, string(k))
	}
	return fmt.Sprintf("storage %s: %s (%s)", r.Stage, r.Problem, strings.Join(codes, ", "))
}

// DecideRisk is admitAssessedTarget (legacy: repo_provisioning.go:262-345), in
// this order; tokens are compared trimmed, in constant time:
//
//  1. a classification problem: Refusal storage_support.
//  2. no risk and no TokenRequired: admitted with no risk. BUG(port): this is
//     B9; a plain target accepts no token, a forged one and another target's
//     alike, as the old gate did (QUESTIONS.md B9).
//  3. no token: Refusal risk_confirmation with the token to retry with.
//  4. a token that is not the assessment's: Refusal assessment_stale.
//  5. a risk not among the trimmed acknowledgements: as 3.
//  6. admitted with the assessment's risks; unknown or extra acknowledgements
//     are ignored.
func DecideRisk(c Consent, a Assessment) ([]Risk, error) {
	if a.Class.Problem != "" {
		return nil, &Refusal{Stage: "storage_support", Problem: a.Class.Problem}
	}
	// BUG(port): B9, rule 2: admitted before the token is read.
	if len(a.Risks) == 0 && !c.TokenRequired {
		return nil, nil
	}
	token := strings.TrimSpace(c.Token)
	confirm := &Refusal{Stage: "risk_confirmation", Problem: problem.StorageConfirmationRequired, Risks: a.Risks, Token: a.Token}
	switch {
	case token == "":
		return nil, confirm
	case subtle.ConstantTimeCompare([]byte(token), []byte(a.Token)) != 1:
		return nil, &Refusal{Stage: "assessment_stale", Problem: problem.StorageAssessmentStale, Risks: a.Risks}
	}
	seen := make(map[string]bool, len(c.Acknowledged))
	for _, code := range c.Acknowledged {
		seen[strings.TrimSpace(code)] = true
	}
	for _, r := range a.Risks {
		if !seen[string(r)] {
			return nil, confirm
		}
	}
	return a.Risks, nil
}
