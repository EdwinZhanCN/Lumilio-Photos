package api

import (
	"errors"

	"server/internal/api/problem"
	"server/internal/system"

	"github.com/gin-gonic/gin"
)

// RequireLLMAgentEnabled is the [httpx.AgentAvailable] guard: an operation
// that runs the Agent answers 404 while the Agent is disabled in the
// system settings.
func RequireLLMAgentEnabled(settingsService system.SettingsService) gin.HandlerFunc {
	return func(c *gin.Context) {
		settings, err := settingsService.GetSystemSettings(c.Request.Context())
		if err != nil {
			WriteProblem(c, Internal(err))
			c.Abort()
			return
		}

		if !settings.LLM.AgentEnabled {
			WriteProblem(c, NotFound(errors.New("llm agent is disabled")))
			c.Abort()
			return
		}

		c.Next()
	}
}

// RequireAppInitialized is the [httpx.Initialized] guard: it rejects business
// APIs until first-run setup is complete, reading the single bootstrap phase
// rather than re-probing the individual gates.
func RequireAppInitialized(bootstrap system.BootstrapService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if bootstrap == nil {
			WriteProblem(c, KnownProblem(problem.AppNotInitialized, errors.New("app_not_initialized")))
			c.Abort()
			return
		}

		ready, err := bootstrap.IsReady(c.Request.Context())
		if err != nil || !ready {
			WriteProblem(c, KnownProblem(problem.AppNotInitialized, errors.New("app_not_initialized")))
			c.Abort()
			return
		}

		c.Next()
	}
}
