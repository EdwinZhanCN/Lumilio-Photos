package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"server/config"
	"server/internal/api/httporigin"
	"server/internal/api/httpx"
	"server/internal/api/problem"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// AuthGuardsInterface supplies the authentication guards every route runs.
type AuthGuardsInterface interface {
	AuthMiddleware() gin.HandlerFunc
	OptionalAuthMiddleware() gin.HandlerFunc
	RequireAdmin() gin.HandlerFunc
}

func NewRouter(
	authController AuthGuardsInterface,
	agentAvailabilityMiddleware gin.HandlerFunc,
	appInitializedMiddleware gin.HandlerFunc,
	originPolicy *httporigin.Policy,
	logger *zap.Logger,
	operations Operations,
) *gin.Engine {
	r := gin.New()
	r.Use(requestErrorLogger(logger))
	r.Use(gin.CustomRecovery(func(c *gin.Context, recovered any) {
		WriteProblem(c, Internal(fmt.Errorf("panic: %v\n%s", recovered, debug.Stack())))
		c.Abort()
	}))
	r.Use(originPolicyMiddleware(originPolicy))
	trustedSessionOrigin := trustedSessionOriginMiddleware(originPolicy)

	// Add CORS middleware
	r.Use(corsMiddleware(originPolicy))

	// Every API operation is a Huma operation, mounted with its guards.
	RegisterOperations(httpx.NewAPI(r, httpx.Middleware{
		httpx.Initialized:    appInitializedMiddleware,
		httpx.OptionalAuth:   authController.OptionalAuthMiddleware(),
		httpx.Auth:           authController.AuthMiddleware(),
		httpx.Admin:          authController.RequireAdmin(),
		httpx.TrustedOrigin:  trustedSessionOrigin,
		httpx.AgentAvailable: agentAvailabilityMiddleware,
	}), operations)

	return r
}

func requestErrorLogger(logger *zap.Logger) gin.HandlerFunc {
	if logger == nil {
		logger = zap.NewNop()
	}
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		status := c.Writer.Status()
		if status < http.StatusBadRequest {
			return
		}

		clientIP := c.ClientIP()
		if resolved, ok := RequestOriginContext(c); ok && resolved.ClientIP.IsValid() {
			clientIP = resolved.ClientIP.String()
		}
		fields := []zap.Field{
			zap.String("operation", "http.request"),
			zap.Int("status", status),
			zap.String("method", c.Request.Method),
			zap.String("path", c.FullPath()),
			zap.String("raw_path", c.Request.URL.Path),
			zap.Duration("latency", time.Since(start)),
			zap.String("client_ip", clientIP),
		}
		if len(c.Errors) > 0 {
			fields = append(fields, zap.String("gin_errors", c.Errors.String()))
		}
		if instance, ok := c.Get(httpx.ProblemInstanceKey); ok {
			fields = append(fields, zap.String("problem_instance", instance.(string)))
		}
		if problemType, ok := c.Get(httpx.ProblemTypeKey); ok {
			fields = append(fields, zap.String("problem_type", problemType.(string)))
		}
		if cause, ok := c.Get(httpx.ProblemCauseKey); ok {
			if problemCause, valid := cause.(error); valid {
				fields = append(fields, zap.Error(problemCause))
			}
		}

		if status >= http.StatusInternalServerError {
			logger.Error("http request failed", fields...)
			return
		}
		logger.Warn("http request rejected", fields...)
	}
}

// corsMiddleware keeps bearer/public API requests open to browser origins while
// reserving credentialed cross-origin cookie sessions for explicitly trusted
// origins. A wildcard is never combined with cookies or credentials.
func corsMiddleware(policy *httporigin.Policy) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS, HEAD")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Content-Hash, X-CSRF-Token, X-Upload-Fingerprint")
		c.Writer.Header().Add("Vary", "Origin")
		c.Writer.Header().Add("Vary", "Access-Control-Request-Method")
		c.Writer.Header().Add("Vary", "Access-Control-Request-Headers")

		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin != "" {
			normalized, _, err := config.NormalizeOrigin(origin)
			valid := err == nil
			trusted := valid && policy.IsCORSAllowed(normalized)
			switch {
			case valid && trusted:
				c.Header("Access-Control-Allow-Origin", normalized)
				c.Header("Access-Control-Allow-Credentials", "true")
			case c.Request.Method == http.MethodOptions || c.GetHeader("Cookie") == "":
				c.Header("Access-Control-Allow-Origin", "*")
			}
		}

		if c.Request.Method == http.MethodOptions {
			c.Status(http.StatusNoContent)
			c.Abort()
			return
		}

		c.Next()
	}
}

// trustedSessionOriginMiddleware protects endpoints that create, rotate, or
// destroy browser cookie sessions. Non-browser clients commonly omit Origin
// and Referer; browser requests that provide either must match the dynamic
// target origin or the explicit credentialed-CORS allowlist.
func trustedSessionOriginMiddleware(policy *httporigin.Policy) gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin == "" {
			referer := strings.TrimSpace(c.GetHeader("Referer"))
			if referer != "" {
				parsed, err := url.Parse(referer)
				if err != nil || parsed.Scheme == "" || parsed.Host == "" {
					WriteProblem(c, KnownProblem(problem.UntrustedOrigin, errors.New("invalid request referer")))
					c.Abort()
					return
				}
				origin = (&url.URL{Scheme: parsed.Scheme, Host: parsed.Host}).String()
			}
		}

		if origin == "" {
			if strings.EqualFold(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site")), "cross-site") {
				WriteProblem(c, KnownProblem(problem.UntrustedOrigin, errors.New("cross-site request has no verifiable origin")))
				c.Abort()
				return
			}
			c.Next()
			return
		}

		normalized, _, err := config.NormalizeOrigin(origin)
		resolved, resolvedOK := RequestOriginContext(c)
		configured := err == nil && policy.IsCORSAllowed(normalized)
		if err != nil || !resolvedOK || (normalized != resolved.TargetOrigin && !configured) {
			WriteProblem(c, KnownProblem(problem.UntrustedOrigin, errors.New("request origin is not trusted")))
			c.Abort()
			return
		}

		c.Next()
	}
}
