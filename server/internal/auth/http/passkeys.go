package http

import (
	"encoding/json"
	"errors"
	nethttp "net/http"
	"strings"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

// Passkeys (legacy: server/internal/api/auth/passkeys.go).
func registerPasskeys(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/passkeys/login/options",
		Summary:     "Begin passkey login",
		Description: "Create WebAuthn login options for a username-first passkey login flow.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Passkey login options created successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusUnauthorized, "Invalid credentials"),
			documented(nethttp.StatusTooManyRequests, "Too many authentication attempts"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, beginPasskeyLogin))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/passkeys/login/verify",
		Summary:     "Verify passkey login",
		Description: "Verify a passkey login assertion and issue session tokens.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Passkey login verified successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusUnauthorized, "Invalid credentials"),
			documented(nethttp.StatusTooManyRequests, "Too many authentication attempts"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, verifyPasskeyLogin))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/auth/mfa/passkeys",
		Summary:     "List passkeys",
		Description: "List the authenticated user's enrolled passkeys.",
		Tags:        authTags,
		Access:      httpapi.Read,
		Success:     "Passkeys retrieved successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, read(reads, listPasskeys))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/mfa/passkeys/options",
		Summary:     "Begin passkey enrollment",
		Description: "Create WebAuthn registration options to add a new passkey to the authenticated account.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Passkey enrollment options created successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "TOTP is not enabled, or passkeys are unavailable for this browser origin"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, beginPasskeyEnrollment))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/mfa/passkeys/verify",
		Summary:     "Verify passkey enrollment",
		Description: "Verify a passkey enrollment response and attach the new passkey to the authenticated account.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Passkey enrolled successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid or expired challenge"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, verifyPasskeyEnrollment))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodDelete,
		Path:        "/api/v1/auth/mfa/passkeys/{id}",
		Summary:     "Delete passkey",
		Description: "Delete one enrolled passkey for the authenticated user.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Passkey deleted successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusNotFound, "Passkey not found"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, deletePasskey))
}

// passkeyOrigin is the browser origin a ceremony runs for: only an origin the
// policy offers passkeys for (https on a domain, http on localhost).
func passkeyOrigin(c *httpapi.Call) (string, error) {
	if !c.Origin.IsSecureForPasskey {
		return "", problem.Refuse(problem.AuthPasskeyUnavailable, errors.New("passkey is unavailable for this browser origin"))
	}
	return c.Origin.BrowserOrigin, nil
}

// credentialJSON is the credential of a ceremony as the library reads it,
// which the request must carry.
func credentialJSON(credential any) ([]byte, error) {
	if credential == nil {
		return nil, problem.Refuse(problem.AboutBadRequest, errors.New("credential is required"))
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		return nil, problem.Refuse(problem.AboutBadRequest, err)
	}
	return encoded, nil
}

func beginPasskeyLogin(writes Writes, c *httpapi.Call, in *BeginPasskeyLoginInput) (*PasskeyOptionsOutput, error) {
	origin, err := passkeyOrigin(c)
	if err != nil {
		return nil, err
	}
	if err := allowNetwork(writes, c, ops.ScopePasskeyOptions); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Body.Username) == "" {
		return nil, problem.Refuse(problem.AboutBadRequest, errors.New("username is required"))
	}
	if err := allowUsername(writes, ops.ScopePasskeyOptions, in.Body.Username); err != nil {
		return nil, err
	}
	r, err := writes.BeginPasskeyLogin(c.Deadline(wait.ReadSnapshot), in.Body.Username, origin)
	switch {
	case is(err, auth.ErrPasskeyNotConfigured, auth.ErrUserNotFound):
		return nil, problem.Refuse(problem.AuthInvalidCredentials, err)
	case err != nil:
		return nil, err
	}
	writes.Limiter().ResetUsername(ops.ScopePasskeyOptions, in.Body.Username)
	return &PasskeyOptionsOutput{Body: PasskeyOptionsResponseDTO{Options: r.Options, ChallengeToken: r.ChallengeToken}}, nil
}

func verifyPasskeyLogin(writes Writes, c *httpapi.Call, in *VerifyPasskeyLoginInput) (*AuthOutput, error) {
	origin, err := passkeyOrigin(c)
	if err != nil {
		return nil, err
	}
	if err := allowNetwork(writes, c, ops.ScopePasskeyVerify); err != nil {
		return nil, err
	}
	credential, err := credentialJSON(in.Body.Credential)
	if err != nil {
		return nil, err
	}
	if err := allowCredential(writes, ops.ScopePasskeyVerify, in.Body.ChallengeToken); err != nil {
		return nil, err
	}
	s, err := writes.VerifyPasskeyLogin(c.Deadline(wait.WriteForeground), in.Body.ChallengeToken, credential, origin)
	switch {
	case is(err, auth.ErrInvalidPasskeyChallenge, auth.ErrExpiredPasskeyChallenge, auth.ErrPasskeyNotConfigured, auth.ErrUserNotFound):
		return nil, problem.Refuse(problem.AuthInvalidCredentials, err)
	case err != nil:
		return nil, err
	}
	writes.Limiter().ResetCredential(ops.ScopePasskeyVerify, in.Body.ChallengeToken)
	return authResponse(writes, c, in.RefreshCookie, s)
}

func listPasskeys(reads Reads, c *httpapi.Call, _ *struct{}) (*PasskeyListOutput, error) {
	rows, err := reads.ListPasskeys(c.Deadline(wait.ReadSnapshot), c.Principal.User)
	if err != nil {
		return nil, err
	}
	out := PasskeyListResponseDTO{Credentials: make(httpapi.List[PasskeyCredentialSummaryDTO], 0, len(rows)), Total: len(rows)}
	for _, r := range rows {
		out.Credentials = append(out.Credentials, passkeySummaryDTO(r))
	}
	return &PasskeyListOutput{Body: out}, nil
}

func beginPasskeyEnrollment(writes Writes, c *httpapi.Call, _ *struct{}) (*PasskeyOptionsOutput, error) {
	origin, err := passkeyOrigin(c)
	if err != nil {
		return nil, err
	}
	r, err := writes.BeginPasskeyEnrollment(c.Deadline(wait.ReadSnapshot), c.Principal.User, origin)
	switch {
	case is(err, auth.ErrTOTPRequiredForPasskey):
		return nil, problem.Refuse(problem.AboutBadRequest, err)
	case err != nil:
		return nil, err
	}
	return &PasskeyOptionsOutput{Body: PasskeyOptionsResponseDTO{Options: r.Options, ChallengeToken: r.ChallengeToken}}, nil
}

func verifyPasskeyEnrollment(writes Writes, c *httpapi.Call, in *VerifyPasskeyEnrollmentInput) (*PasskeyEnrollmentOutput, error) {
	origin, err := passkeyOrigin(c)
	if err != nil {
		return nil, err
	}
	credential, err := credentialJSON(in.Body.Credential)
	if err != nil {
		return nil, err
	}
	r, err := writes.VerifyPasskeyEnrollment(c.Deadline(wait.WriteForeground), c.Principal.User, in.Body.ChallengeToken, credential, in.Body.SecurityToken, origin)
	switch {
	case is(err, auth.ErrInvalidPasskeyChallenge, auth.ErrExpiredPasskeyChallenge, auth.ErrTOTPRequiredForPasskey):
		return nil, problem.Refuse(problem.AboutBadRequest, err)
	case is(err, auth.ErrInvalidSecurityProof):
		return nil, problem.Refuse(problem.AboutUnauthorized, err)
	case err != nil:
		return nil, err
	}
	session, setCookie, err := nested(writes, c, in.RefreshCookie, r.Session)
	if err != nil {
		return nil, err
	}
	return &PasskeyEnrollmentOutput{SetCookie: setCookie, Body: PasskeyEnrollmentResponseDTO{Credential: passkeySummaryDTO(r.Credential), Session: session}}, nil
}

func deletePasskey(writes Writes, c *httpapi.Call, in *DeletePasskeyInput) (*PasskeyMutationOutput, error) {
	r, err := writes.DeletePasskey(c.Deadline(wait.WriteForeground), c.Principal.User, int64(in.ID), in.Body.SecurityToken)
	switch {
	case is(err, auth.ErrPasskeyCredentialNotFound):
		return nil, problem.Refuse(problem.AboutNotFound, err)
	case is(err, auth.ErrInvalidSecurityProof):
		return nil, problem.Refuse(problem.AboutUnauthorized, err)
	case is(err, auth.ErrPasskeyNotConfigured):
		// BUG(port): the old server answered a delete when the account has no
		// passkey with a 500 (B7; auth-passkeys-unavailable).
		return nil, problem.Refuse(problem.AuthPasskeyNotFound, err)
	case err != nil:
		return nil, err
	}
	session, setCookie, err := nested(writes, c, in.RefreshCookie, r.Session)
	if err != nil {
		return nil, err
	}
	return &PasskeyMutationOutput{SetCookie: setCookie, Body: PasskeyMutationResponseDTO{Status: mfaStatusDTO(r.Status), Session: session}}, nil
}
