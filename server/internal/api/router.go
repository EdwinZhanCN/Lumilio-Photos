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

// AuthControllerInterface defines the interface for authentication controllers
// AuthGuardsInterface supplies the authentication guards every route runs.
type AuthGuardsInterface interface {
	AuthMiddleware() gin.HandlerFunc
	OptionalAuthMiddleware() gin.HandlerFunc
	RequireAdmin() gin.HandlerFunc
}

// QueueControllerInterface defines the interface for queue monitoring controllers
type QueueControllerInterface interface {
	GetProcessing(c *gin.Context)            // GET /admin/processing - Stage cards and overview
	GetProcessingStageItems(c *gin.Context)  // GET /admin/processing/stages/:stage/items - Failed or queued subjects
	RetryProcessingStage(c *gin.Context)     // POST /admin/processing/stages/:stage/retry - Re-request failures
	GetProcessingDiagnostics(c *gin.Context) // GET /admin/processing/diagnostics - River delivery diagnostics
}

// AgentControllerInterface defines the interface for agent controllers
type AgentControllerInterface interface {
	Chat(c *gin.Context)            // POST /agent/chat - Chat with agent via SSE
	ResumeChat(c *gin.Context)      // POST /agent/chat/resume - Resume an interrupted agent execution
	CancelChat(c *gin.Context)      // POST /agent/chat/cancel - Cancel one exact run
	GetEffectStatus(c *gin.Context) // GET /agent/effects/:id - Reconcile one durable effect receipt
	GetTools(c *gin.Context)        // GET /agent/tools - Get available tools
	GetRef(c *gin.Context)          // GET /agent/refs/:id - Get ref metadata with facets
	GetRefMusic(c *gin.Context)
	GetRefAssets(c *gin.Context)    // GET /agent/refs/:id/assets - Hydrate a ref page in snapshot order
	CreatePin(c *gin.Context)       // POST /agent/pins - Pin a ref as a durable board widget
	ListPins(c *gin.Context)        // GET /agent/pins - List board widgets
	GetPin(c *gin.Context)          // GET /agent/pins/:id - Get pinned widget metadata with facets
	GetPinAssets(c *gin.Context)    // GET /agent/pins/:id/assets - Hydrate a pinned widget
	QueryPinAssets(c *gin.Context)  // POST /agent/pins/:id/assets/list - Query a pinned widget
	SearchPinAssets(c *gin.Context) // POST /agent/pins/:id/assets/search - Search a pinned widget
	UpdatePinLayout(c *gin.Context) // PATCH /agent/pins/layout - Persist board layout
	UpdatePin(c *gin.Context)       // PATCH /agent/pins/:id - Rename a board widget or switch its view
	DeletePin(c *gin.Context)       // DELETE /agent/pins/:id - Remove a board widget
}

type EventControllerInterface interface {
	ListEvents(c *gin.Context)
	GetEvent(c *gin.Context)
	GetEventAssets(c *gin.Context)
	PatchEvent(c *gin.Context)
	RebuildEvents(c *gin.Context)
	GetRebuildStatus(c *gin.Context)
	SetRebuildState(c *gin.Context)
	ShareEvent(c *gin.Context)
	GetEventRelations(c *gin.Context)
	GetPersonEvents(c *gin.Context)
	GetPersonRelations(c *gin.Context)
	MergeEvents(c *gin.Context)
	SplitEvent(c *gin.Context)
	RemoveEventMember(c *gin.Context)
	AddEventMembers(c *gin.Context)
}

// CloudControllerInterface defines the cloud sync endpoints.
type CloudControllerInterface interface {
	ListProviders(c *gin.Context)                 // GET    /cloud/providers
	ListCredentials(c *gin.Context)               // GET    /cloud/credentials
	CreateCredential(c *gin.Context)              // POST   /cloud/credentials
	VerifyCredentialAuthChallenge(c *gin.Context) // POST   /cloud/credentials/:id/auth-challenge
	DisconnectCredential(c *gin.Context)          // POST   /cloud/credentials/:id/disconnect
	ReconnectCredential(c *gin.Context)           // POST   /cloud/credentials/:id/reconnect
	RemoveCredential(c *gin.Context)              // DELETE /cloud/credentials/:id
	StartRepositoryImport(c *gin.Context)         // POST   /repositories/:id/cloud/import
	BindRepositoryCloudSource(c *gin.Context)     // POST   /repositories/:id/cloud/sources
	GetRepositoryCloudStatus(c *gin.Context)      // GET   /repositories/:id/cloud
	GetImportRun(c *gin.Context)                  // GET    /cloud/import-runs/:id
	CancelImportRun(c *gin.Context)               // POST   /cloud/import-runs/:id/cancel
	ResumeImportRun(c *gin.Context)               // POST   /cloud/import-runs/:id/resume
	TriggerSync(c *gin.Context)                   // POST   /cloud/sync (deprecated)
}

func NewRouter(
	authController AuthGuardsInterface,
	queueController QueueControllerInterface,
	agentController AgentControllerInterface,
	eventController EventControllerInterface,
	cloudController CloudControllerInterface,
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

	// Operations migrated to Huma are mounted with their guards; the gin
	// routes below are the ones still waiting for their transport package.
	RegisterOperations(httpx.NewAPI(r, httpx.Middleware{
		httpx.Initialized:    appInitializedMiddleware,
		httpx.OptionalAuth:   authController.OptionalAuthMiddleware(),
		httpx.Auth:           authController.AuthMiddleware(),
		httpx.Admin:          authController.RequireAdmin(),
		httpx.TrustedOrigin:  trustedSessionOrigin,
		httpx.AgentAvailable: agentAvailabilityMiddleware,
	}), operations)

	// API routes
	api := r.Group("/api")

	// V1 API routes
	v1 := api.Group("/v1")
	{
		repositories := v1.Group("/repositories")
		repositories.Use(authController.AuthMiddleware(), authController.RequireAdmin(), appInitializedMiddleware)
		{
			repositories.GET("/:id/cloud", cloudController.GetRepositoryCloudStatus)
			repositories.POST("/:id/cloud/sources", cloudController.BindRepositoryCloudSource)
			repositories.POST("/:id/cloud/import", cloudController.StartRepositoryImport)
		}

		// Album routes - with authentication required
		people := v1.Group("/people")
		people.Use(appInitializedMiddleware, authController.OptionalAuthMiddleware())
		{
			people.GET("/:id/events", authController.AuthMiddleware(), eventController.GetPersonEvents)
			people.GET("/:id/relations", authController.AuthMiddleware(), eventController.GetPersonRelations)
		}

		events := v1.Group("/events")
		events.Use(authController.AuthMiddleware(), appInitializedMiddleware)
		{
			events.GET("", eventController.ListEvents)
			events.GET("/rebuild/status", eventController.GetRebuildStatus)
			events.POST("/rebuild", eventController.RebuildEvents)
			events.PATCH("/rebuild/state", eventController.SetRebuildState)
			events.POST("/merge", eventController.MergeEvents)
			events.GET("/:id", eventController.GetEvent)
			events.GET("/:id/assets", eventController.GetEventAssets)
			events.GET("/:id/relations", eventController.GetEventRelations)
			events.PATCH("/:id", eventController.PatchEvent)
			events.POST("/:id/share", eventController.ShareEvent)
			events.POST("/:id/split", eventController.SplitEvent)
			events.POST("/:id/members", eventController.AddEventMembers)
			events.DELETE("/:id/members/:mediaItemId", eventController.RemoveEventMember)
		}

		// Cloud account routes are owner-scoped in the handler/service; admins
		// receive global access. Repository cloud operations remain on the
		// administrator-only repositories group above.
		cloud := v1.Group("/cloud")
		cloud.Use(authController.AuthMiddleware(), appInitializedMiddleware)
		{
			cloud.GET("/providers", cloudController.ListProviders)
			cloud.GET("/credentials", cloudController.ListCredentials)
			cloud.POST("/credentials", cloudController.CreateCredential)
			cloud.POST("/credentials/:id/auth-challenge", cloudController.VerifyCredentialAuthChallenge)
			cloud.POST("/credentials/:id/disconnect", cloudController.DisconnectCredential)
			cloud.POST("/credentials/:id/reconnect", cloudController.ReconnectCredential)
			cloud.DELETE("/credentials/:id", cloudController.RemoveCredential)
			cloud.GET("/import-runs/:id", cloudController.GetImportRun)
			cloud.POST("/import-runs/:id/cancel", cloudController.CancelImportRun)
			cloud.POST("/import-runs/:id/resume", cloudController.ResumeImportRun)
			cloud.POST("/sync", cloudController.TriggerSync)
		}

		// Admin routes for queue monitoring (read-only)
		admin := v1.Group("/admin")
		admin.Use(authController.AuthMiddleware(), authController.RequireAdmin(), appInitializedMiddleware)
		{
			admin.GET("/processing", queueController.GetProcessing)
			admin.GET("/processing/diagnostics", queueController.GetProcessingDiagnostics)
			admin.GET("/processing/stages/:stage/items", queueController.GetProcessingStageItems)
			admin.POST("/processing/stages/:stage/retry", queueController.RetryProcessingStage)
		}

		// Lumilio Agent execution requires a configured provider, but its durable
		// control plane must remain usable when inference is disabled or degraded.
		// Users can still cancel a run, reconcile an effect receipt, and open pins
		// or refs without the availability middleware blocking recovery.
		agent := v1.Group("/agent")
		agent.Use(appInitializedMiddleware, authController.AuthMiddleware())
		{
			agent.POST("/chat/cancel", agentController.CancelChat)
			agent.GET("/effects/:id", agentController.GetEffectStatus)
			agent.GET("/tools", agentController.GetTools)
			agent.GET("/refs/:id", agentController.GetRef)
			agent.GET("/refs/:id/assets", agentController.GetRefAssets)
			agent.GET("/refs/:id/music", agentController.GetRefMusic)
			agent.POST("/pins", agentController.CreatePin)
			agent.GET("/pins", agentController.ListPins)
			agent.GET("/pins/:id", agentController.GetPin)
			agent.GET("/pins/:id/assets", agentController.GetPinAssets)
			agent.POST("/pins/:id/assets/list", agentController.QueryPinAssets)
			agent.POST("/pins/:id/assets/search", agentController.SearchPinAssets)
			agent.PATCH("/pins/layout", agentController.UpdatePinLayout)
			agent.PATCH("/pins/:id", agentController.UpdatePin)
			agent.DELETE("/pins/:id", agentController.DeletePin)
		}

		agentRuntime := v1.Group("/agent")
		agentRuntime.Use(appInitializedMiddleware, authController.AuthMiddleware(), agentAvailabilityMiddleware)
		{
			agentRuntime.POST("/chat", agentController.Chat)
			agentRuntime.POST("/chat/resume", agentController.ResumeChat)
		}
	}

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
