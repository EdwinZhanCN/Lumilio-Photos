package httpapi

import (
	"errors"
	"strings"

	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

// GateDeps is what the guards ask of the rest of the server. A nil function
// refuses: no Ready function means the server is not initialized, no
// Authenticate function means no session is valid.
type GateDeps struct {
	// Ready is the bootstrap phase: first-run setup is complete.
	Ready func(dl wait.Deadline) (bool, error)
	// Authenticate verifies a Bearer access token.
	Authenticate func(dl wait.Deadline, token string) (Principal, error)
	// AgentEnabled reads the LLM agent setting.
	AgentEnabled func(dl wait.Deadline) (bool, error)
}

func refusal(code problem.Code, cause error) *problem.Refusal {
	r := problem.Refuse(code, cause)
	return &r
}

func (e *edge) guard(c *Call, g Guard) *problem.Refusal {
	dl := c.Deadline(wait.ReadSnapshot)
	switch g {
	case Open:
		return nil
	case Initialized:
		// An error and a missing check answer as not-ready, as the old guard.
		if e.deps.Ready == nil {
			return refusal(problem.BootstrapAppNotInitialized, errors.New("app_not_initialized"))
		}
		if ready, err := e.deps.Ready(dl); err != nil || !ready {
			return refusal(problem.BootstrapAppNotInitialized, errors.New("app_not_initialized"))
		}
	case User:
		p, err := e.authenticate(c, dl)
		if err != nil {
			return refusal(problem.AuthSessionExpired, err)
		}
		c.Principal = &p
	case OptionalUser:
		if c.R.Header.Get("Authorization") == "" {
			return nil
		}
		if p, err := e.authenticate(c, dl); err == nil {
			c.Principal = &p
		}
	case Admin:
		if c.Principal == nil {
			return refusal(problem.AuthAuthenticationRequired, errors.New("user not found in context"))
		}
		if !c.Principal.IsAdmin() {
			return refusal(problem.AuthPermissionDenied, errors.New("admin access required"))
		}
	case AgentEnabled:
		if e.deps.AgentEnabled == nil {
			return refusal(problem.AboutInternalServerError, errors.New("no agent setting reader"))
		}
		enabled, err := e.deps.AgentEnabled(dl)
		if err != nil {
			return refusal(problem.AboutInternalServerError, err)
		}
		if !enabled {
			return refusal(problem.AboutNotFound, errors.New("llm agent is disabled"))
		}
	case TrustedOrigin:
		var resolved *Origin
		if st := stateOf(c.R.Context()); st != nil && st.resolved {
			o := st.origin
			resolved = &o
		}
		if err := e.origin.Trusted(factsOf(c.R), resolved); err != nil {
			return refusal(problem.AuthUntrustedOrigin, err)
		}
	}
	return nil
}

// authenticate reads the Authorization header as the old guard did: exactly
// "Bearer <token>" split on single spaces.
func (e *edge) authenticate(c *Call, dl wait.Deadline) (Principal, error) {
	header := c.R.Header.Get("Authorization")
	if header == "" {
		return Principal{}, errors.New("authorization header is required")
	}
	parts := strings.Split(header, " ")
	if len(parts) != 2 || parts[0] != "Bearer" {
		return Principal{}, errors.New("invalid authorization header format")
	}
	if e.deps.Authenticate == nil {
		return Principal{}, errors.New("no session verifier")
	}
	return e.deps.Authenticate(dl, parts[1])
}
