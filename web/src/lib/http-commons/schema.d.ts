export interface paths {
    "/api/v1/admin/lumen/runtime": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get Lumen runtime diagnostics
         * @description Return bounded per-backend and per-node Lumen runtime diagnostics for administrators.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Lumen runtime diagnostics retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.LumenRuntimeDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/admin/processing": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get processing stages
         * @description One card per processing stage in a declared unit, plus overall totals. Catalog facts, with River supplying only running and retryable deliveries; not an atomic cross-database snapshot.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["processing.Summary"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/admin/processing/diagnostics": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get processing delivery diagnostics
         * @description Disposable River delivery totals and per-queue summaries with recent error samples. Delivery records are not file progress.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Recent error samples per queue (default: 5, max: 20) */
                    error_limit?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["handler.DeliveryStatsDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/admin/processing/stages/{stage}/items": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List a processing stage's items
         * @description One bounded page of a stage's failed (newest first) or queued (oldest first) subjects. Failures carry reason codes, never raw errors.
         */
        get: {
            parameters: {
                query: {
                    /** @description Item state */
                    state: "failed" | "queued";
                    /** @description Page size (max 50) */
                    limit?: number;
                    /** @description Cursor from the previous page */
                    cursor?: string;
                };
                header?: never;
                path: {
                    /** @description Stage ID */
                    stage: "import" | "scan" | "metadata" | "thumbnails" | "video" | "analysis" | "events" | "places" | "text_search" | "backup";
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["processing.ItemsPage"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/admin/processing/stages/{stage}/retry": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Retry a processing stage's failures
         * @description Re-requests at most 500 failed subjects of a stage through the Catalog. Import, Scan, and Backup are not retryable here.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Stage ID */
                    stage: "metadata" | "thumbnails" | "video" | "analysis" | "events" | "places" | "text_search";
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["processing.RetryResult"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/chat": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Chat with Agent
         * @description Send a query to agent and receive streaming responses via SSE. Manages conversation threads.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Chat request */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["handler.AgentChatRequest"];
                };
            };
            responses: {
                /** @description SSE stream */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "text/event-stream": string;
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/chat/cancel": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Cancel Agent Chat */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Cancel request */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["handler.AgentCancelRequest"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["handler.AgentCancelResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/chat/resume": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Resume Agent Chat
         * @description Resume a conversation from an interrupt point (e.g., user confirmation for a tool call)
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Resume request */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["handler.AgentResumeRequest"];
                };
            };
            responses: {
                /** @description SSE stream */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "text/event-stream": string;
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Missing or stale confirmation */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/effects/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get Agent Effect Status */
        get: {
            parameters: {
                query: {
                    /** @description Thread that owns the effect */
                    thread_id: string;
                };
                header?: never;
                path: {
                    /** @description Effect ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["handler.AgentEffectStatusResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/pins": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List Agent Pins
         * @description List all pinned widgets for the current user, in creation order.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AgentPinDTO"][];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        /**
         * Pin an Agent Ref
         * @description Copy a session ref into a durable board widget. Live mode replays the producing plan on hydration when replayable; otherwise the pin freezes the snapshot.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Pin request */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.CreateAgentPinRequest"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AgentPinDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Ref not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/pins/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get Agent Pin Metadata
         * @description Get metadata and facet summary for a pinned widget. Frozen pins serve the stored snapshot; live pins replay their plan before facets are computed.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Pin ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AgentPinDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        /**
         * Delete Agent Pin
         * @description Remove a pinned widget from the board.
         */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Pin ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        /**
         * Update Agent Pin
         * @description Patch one pinned widget. Send title to rename it, widget to switch which view it renders through; both are optional.
         */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Pin ID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Pin update */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateAgentPinRequest"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/agent/pins/{id}/assets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get Agent Pin Assets
         * @description Get a page of assets for a pinned widget. Frozen pins serve the stored snapshot; live pins replay their plan.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Page size (default 50, max 200) */
                    limit?: number;
                    /** @description Page offset (default 0) */
                    offset?: number;
                };
                header?: never;
                path: {
                    /** @description Pin ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AgentRefAssetsDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/pins/{id}/assets/list": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Query Agent Pin Assets
         * @description Query a pinned widget with the same list/filter/sort semantics as the assets gallery. Snapshot-order hydration remains available through GET /agent/pins/{id}/assets.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Pin ID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Query parameters */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AssetQueryRequestDTO"];
                };
            };
            responses: {
                /** @description Pin assets queried successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.QueryAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Image Semantic Analysis unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/pins/{id}/assets/search": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Search Agent Pin Assets
         * @description Search a pinned widget with optional top results enhancement and filename fallback, constrained to the pin's asset set.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Pin ID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Search parameters */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.SearchAssetsRequestDTO"];
                };
            };
            responses: {
                /** @description Pin assets searched successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.SearchAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/pins/layout": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        /**
         * Update Agent Pin Layout
         * @description Persist the board grid placement for one or more pins.
         */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Layout updates */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateAgentPinLayoutRequest"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/agent/refs/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get Agent Ref Metadata
         * @description Get metadata and facet summary for an agent ref. Refs are scoped to the requesting user and thread.
         */
        get: {
            parameters: {
                query: {
                    /** @description Thread (conversation) the ref belongs to */
                    thread_id: string;
                };
                header?: never;
                path: {
                    /** @description Ref ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AgentRefDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Ref not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/refs/{id}/assets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get Agent Ref Assets
         * @description Get a page of assets for an agent ref, in snapshot order.
         */
        get: {
            parameters: {
                query: {
                    /** @description Thread (conversation) the ref belongs to */
                    thread_id: string;
                    /** @description Page size (default 50, max 200) */
                    limit?: number;
                    /** @description Page offset (default 0) */
                    offset?: number;
                };
                header?: never;
                path: {
                    /** @description Ref ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AgentRefAssetsDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Ref not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/refs/{id}/music": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Hydrate music selection */
        get: {
            parameters: {
                query: {
                    /** @description Thread ID */
                    thread_id: string;
                };
                header?: never;
                path: {
                    /** @description Ref ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AgentMusicRefDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent/tools": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get Available Tools
         * @description Get the agent tools visible in the given quick-action mode. An empty or unknown mode returns the full toolset.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Quick-action mode */
                    mode?: "review" | "organize" | "analyze" | "curate";
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["handler.ToolInfoResponse"][];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/albums": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List albums
         * @description Retrieve a paginated list of albums for the authenticated user
         */
        get: {
            parameters: {
                query?: {
                    /** @description Maximum number of results (max 100) */
                    limit?: number;
                    /** @description Number of results to skip for pagination */
                    offset?: number;
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Albums retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ListAlbumsResponseDTO"];
                    };
                };
                /** @description Invalid parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Failed to retrieve albums */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        /**
         * Create a new album
         * @description Create a new album for the authenticated user
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Album creation data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.CreateAlbumRequestDTO"];
                };
            };
            responses: {
                /** @description Album created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.GetAlbumResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Failed to create album */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/albums/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get album by ID
         * @description Retrieve a specific album by its ID
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path: {
                    /** @description Album ID */
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Album retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.GetAlbumResponseDTO"];
                    };
                };
                /** @description Invalid album ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        /**
         * Update album
         * @description Update an existing album's information
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Album ID */
                    id: number;
                };
                cookie?: never;
            };
            /** @description Album update data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateAlbumRequestDTO"];
                };
            };
            responses: {
                /** @description Album updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.GetAlbumResponseDTO"];
                    };
                };
                /** @description Invalid album ID or request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Failed to update album */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        post?: never;
        /**
         * Delete album
         * @description Delete an album by its ID
         */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Album ID */
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Album deleted successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Invalid album ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Failed to delete album */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/albums/{id}/assets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get assets in album
         * @description Retrieve all assets in a specific album
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path: {
                    /** @description Album ID */
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Assets retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AlbumAssetsResponseDTO"];
                    };
                };
                /** @description Invalid album ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Failed to retrieve album assets */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/albums/{id}/assets/{assetId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Add asset to album
         * @description Add an asset to a specific album
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Album ID */
                    id: number;
                    /** @description Asset ID (UUID format) */
                    assetId: string;
                };
                cookie?: never;
            };
            /** @description Asset position in album */
            requestBody?: {
                content: {
                    "application/json": Record<string, never> | components["schemas"]["dto.AddAssetToAlbumRequestDTO"];
                };
            };
            responses: {
                /** @description Asset added to album successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Invalid album ID or asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Failed to add asset to album */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        /**
         * Remove asset from album
         * @description Remove an asset from a specific album
         */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Album ID */
                    id: number;
                    /** @description Asset ID (UUID format) */
                    assetId: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Asset removed from album successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Invalid album ID or asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Failed to remove asset from album */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/albums/{id}/assets/{assetId}/position": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /**
         * Update asset position in album
         * @description Update the position of an asset within a specific album
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Album ID */
                    id: number;
                    /** @description Asset ID (UUID format) */
                    assetId: string;
                };
                cookie?: never;
            };
            /** @description New position data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateAssetPositionRequestDTO"];
                };
            };
            responses: {
                /** @description Asset position updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Invalid album ID or asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Failed to update asset position */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/albums/{id}/bioclip/rebuild": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Queue BioCLIP for a bio album
         * @description Queue BioCLIP processing for photo assets in a bio album that do not yet have species predictions.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Album ID */
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description BioCLIP jobs queued successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RebuildAlbumBioClipResponseDTO"];
                    };
                };
                /** @description Invalid album or album type */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description BioCLIP unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Upload a single asset
         * @description Upload a single photo, video, audio file, or document to the system. The file is staged in a repository and queued for processing.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Asset file to upload | Repository UUID (uses default repository if not provided) */
            requestBody?: {
                content: {
                    "application/x-www-form-urlencoded": Record<string, never> | string;
                    "multipart/form-data": Record<string, never>;
                };
            };
            responses: {
                /** @description Upload successful */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.UploadResponseDTO"];
                    };
                };
                /** @description Bad request - no file provided or parse error */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get asset by ID
         * @description Retrieve detailed information about a specific asset. Optionally include thumbnails, tags, albums, BioCLIP Species Recognition predictions, OCR Text Recognition results, Person Recognition results, and captions.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Include thumbnails */
                    include_thumbnails?: boolean;
                    /** @description Include tags */
                    include_tags?: boolean;
                    /** @description Include albums */
                    include_albums?: boolean;
                    /** @description Include species predictions */
                    include_species?: boolean;
                    /** @description Include OCR Text Recognition results */
                    include_ocr?: boolean;
                    /** @description Include Person Recognition results */
                    include_faces?: boolean;
                };
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Asset details with optional relationships */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetDetailDTO"];
                    };
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        /**
         * Update asset metadata
         * @description Update the specific metadata of an asset (e.g., photo EXIF data, video metadata).
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Asset metadata */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateAssetRequestDTO"];
                };
            };
            responses: {
                /** @description Asset updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MessageResponseDTO"];
                    };
                };
                /** @description Invalid asset ID or request body */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        post?: never;
        /**
         * Delete asset
         * @description Move every file of the asset into its Repository's trash (.lumilio/trash). The asset is hidden from browsing with its metadata kept and can be restored until the trash retention expires. Nothing moves when a Repository is offline or a file changed since the last scan.
         */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Asset deleted successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MessageResponseDTO"];
                    };
                };
                /** @description Invalid asset ID format */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description asset_offline, asset_missing, or repository/conflict; no files moved */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/albums": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get albums containing asset
         * @description Retrieve all albums that contain a specific asset
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Albums retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetAlbumsResponseDTO"];
                    };
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Failed to retrieve asset albums */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/albums/{albumId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Add asset to album
         * @description Associate an asset with a specific album by asset ID and album ID.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                    /**
                     * @description Album ID
                     * @example 123
                     */
                    albumId: number;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Asset added to album successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MessageResponseDTO"];
                    };
                };
                /** @description Invalid asset ID or album ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/audio/web": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get web-optimized audio
         * @description Serve the web-optimized MP3 audio version for an asset by asset ID.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Pinned representation; omitted, the request redirects to the currently available one */
                    variant?: "web" | "original";
                };
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Web-optimized audio file */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "audio/mpeg": Record<string, never>;
                    };
                };
                /** @description Temporary Redirect */
                307: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset not found or not audio */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/availability": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Check asset availability */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MessageResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/description": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /**
         * Update asset description
         * @description Update the description metadata of an asset
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Description data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateDescriptionRequestDTO"];
                };
            };
            responses: {
                /** @description Description updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MessageResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/exif": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get raw asset EXIF
         * @description Retrieve the full exiftool JSON object stored for an asset during metadata processing.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Raw EXIF JSON */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetExifResponseDTO"];
                    };
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset or EXIF not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/export": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Export asset
         * @description Re-encode an asset's original file to JPEG, PNG, WebP, or AVIF with optional max dimensions and quality, and stream it back as a download.
         */
        get: {
            parameters: {
                query: {
                    /** @description Output format (jpeg, png, webp, avif) */
                    format: string;
                    /** @description Quality 1-100 for lossy formats */
                    quality?: number;
                    /** @description Maximum output width in pixels */
                    max_width?: number;
                    /** @description Maximum output height in pixels */
                    max_height?: number;
                    /** @description Base download filename (without extension) */
                    filename?: string;
                };
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Encoded image */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "image/avif": Record<string, never>;
                        "image/jpeg": Record<string, never>;
                        "image/png": Record<string, never>;
                        "image/webp": Record<string, never>;
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset or original file not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Source image could not be encoded */
                422: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/like": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /**
         * Update asset like status
         * @description Update the like/favorite status of a specific asset
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Like data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateLikeRequestDTO"];
                };
            };
            responses: {
                /** @description Like status updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MessageResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/media-item": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get logical media item
         * @description Returns the logical media item and its RAW/JPEG, Live Photo, or edited components
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MediaItemByAssetResponseDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/original": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get original file
         * @description Serve the original file content for an asset by asset ID. Returns the file as an octet-stream.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Original file content */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/octet-stream": Record<string, never>;
                    };
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/rating": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /**
         * Update asset rating
         * @description Update the rating (0-5) of a specific asset
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Rating data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateRatingRequestDTO"];
                };
            };
            responses: {
                /** @description Rating updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MessageResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/rating-and-like": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /**
         * Update asset rating and like status
         * @description Update both the rating (0-5) and like/favorite status of a specific asset
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Rating and like data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateRatingAndLikeRequestDTO"];
                };
            };
            responses: {
                /** @description Rating and like status updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MessageResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/reprocess": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Reprocess asset
         * @description Request catalog-owned analysis, derivative, transcode, and enrichment stages for an asset. Progress is reported from the receipt and desired/applied catalog state.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Reprocessing tasks (optional) */
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["dto.ReprocessAssetRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ReprocessAssetResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/restore": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Restore asset
         * @description Move the asset's trashed files back to their original paths and show it again with its metadata. A taken path is never overwritten; the file is restored under a free sibling name.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Asset restored; renamed destination paths are reported */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetLifecycleResultDTO"];
                    };
                };
                /** @description Invalid asset ID format */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description asset_offline, asset_missing, or repository/conflict; no files moved */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/sidecar": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get asset edit sidecar
         * @description Retrieve the non-destructive Studio edit sidecar stored under the asset repository .lumilio directory.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Asset sidecar */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetSidecarResponseDTO"];
                    };
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        /**
         * Update asset edit sidecar
         * @description Store non-destructive Studio edit data under the asset repository .lumilio directory.
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Sidecar payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.LumilioSidecarV1DTO"];
                };
            };
            responses: {
                /** @description Asset sidecar saved */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetSidecarResponseDTO"];
                    };
                };
                /** @description Invalid asset ID or request body */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/stack": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get asset stack
         * @description Returns the stack (group) that contains the specified asset
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.StackByAssetResponseDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        /**
         * Remove asset from stack
         * @description Removes an asset from its stack, making it standalone
         */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/tags": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get asset tags
         * @description Get all tags (manual and AI-generated) attached to an asset
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Tags retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetTagsResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        /**
         * Add a manual tag to an asset
         * @description Resolve (creating if needed) a tag by name and link it to the asset with the manual source
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Tag to add */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AddAssetTagRequestDTO"];
                };
            };
            responses: {
                /** @description Tag added successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetTagDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/tags/{tagId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /**
         * Remove a tag from an asset
         * @description Unlink a tag from an asset by tag ID
         */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Asset ID */
                    id: string;
                    /** @description Tag ID */
                    tagId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Tag removed successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MessageResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/thumbnail": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get asset thumbnail
         * @description Retrieve a specific thumbnail image for an asset by asset ID and size parameter. Returns the image file directly.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Thumbnail size */
                    size?: "small" | "medium" | "large" | "waveform";
                };
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Thumbnail image file */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "image/jpeg": Record<string, never>;
                    };
                };
                /** @description Invalid asset ID or size parameter */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset or thumbnail not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/{id}/video/web": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get web-optimized video
         * @description Serve the web-optimized MP4 video version for an asset by asset ID.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Pinned representation; omitted, the request redirects to the currently available one */
                    variant?: "web" | "original";
                };
                header?: never;
                path: {
                    /**
                     * @description Asset ID (UUID format)
                     * @example "550e8400-e29b-41d4-a716-446655440000"
                     */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Web-optimized video file */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "video/mp4": Record<string, never>;
                    };
                };
                /** @description Temporary Redirect */
                307: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset not found or not a video */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/accept-retention": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Accept retention for held trashed Assets
         * @description Lift the hold on the selected Assets' trashed files, or on every held file of one Repository in the caller's scope. The files then follow the configured retention counted from this acceptance; nothing is deleted now. Requires explicit confirmation.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Selection or Repository, confirmed */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AssetPurgeRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetRetentionAcceptedDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/batch": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Batch upload assets with chunk support
         * @description Unified batch upload endpoint that supports both small files and chunked large files. Field names should follow format: single_{session_id} for single files or chunk_{session_id}_{index}_{total} for chunks.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Repository UUID (uses default repository if not provided) | Single file upload - use format: single_{session_id} | Chunked file upload - use format: chunk_{session_id}_{index}_{total} */
            requestBody?: {
                content: {
                    "application/x-www-form-urlencoded": string | Record<string, never> | Record<string, never>;
                    "multipart/form-data": Record<string, never>;
                };
            };
            responses: {
                /** @description Batch upload completed */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.BatchUploadResponseDTO"];
                    };
                };
                /** @description Bad request - no files provided or parse error */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/batch/config": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get upload configuration
         * @description Get current upload configuration including chunk size and concurrency limits based on system memory
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Upload configuration */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.UploadConfigResponseDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/batch/operations": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get upload materialization status
         * @description Get ingest receipt state owned by the current caller
         */
        get: {
            parameters: {
                query: {
                    /** @description Comma-separated catalog receipt IDs */
                    receipt_ids: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Upload materialization status */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.UploadOperationStatusResponseDTO"];
                    };
                };
                /** @description Invalid receipt IDs */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/batch/operations/stream": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Stream upload materialization status */
        get: {
            parameters: {
                query: {
                    /** @description Comma-separated catalog receipt IDs */
                    receipt_ids: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description SSE stream */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "text/event-stream": string;
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/batch/progress": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get upload progress
         * @description Get detailed progress information for upload sessions
         */
        get: {
            parameters: {
                query?: {
                    /** @description Comma-separated session IDs (optional) */
                    session_ids?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Upload progress details */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.UploadProgressResponseDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/batch/sessions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Create or resume an upload session */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Upload metadata */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.CreateUploadSessionRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.UploadSessionResponseDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/delete-impact": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Preview asset deletion */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Selected Assets */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AssetSelectionDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetDeleteImpactDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/delete-permanently": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * DeleteAssetsPermanently
         * @description Permanently unlink selected trashed files and purge their entries. Requires explicit confirmation.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Lifecycle request */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AssetPurgeRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetLifecycleResultDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/download": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Download assets
         * @description Serve original files for the requested asset IDs as a zip archive.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Asset IDs to download */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.DownloadAssetsRequestDTO"];
                };
            };
            responses: {
                /** @description Zip archive */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/zip": Record<string, never>;
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Asset or original file not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/empty-trash": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * EmptyAssetTrash
         * @description Empty the authenticated owner scope or one administrator-selected Repository. Preserves copies outside the scope.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Lifecycle request */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AssetPurgeRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetLifecycleResultDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/featured": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get featured photos
         * @description Select a small set of featured photos using deterministic weighted sampling (A-ES) with diversity constraints.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Number of featured photos to return */
                    count?: number;
                    /** @description Max candidate photos considered before selection */
                    candidate_limit?: number;
                    /** @description Only consider photos from the last N days (0 disables date cutoff) */
                    days?: number;
                    /** @description Deterministic seed (default: current UTC date YYYY-MM-DD) */
                    seed?: string;
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Featured photos selected successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.FeaturedAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/filter-options": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get filter options
         * @description Get available camera models and lenses for filter dropdowns
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Filter options retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.OptionsResponseDTO"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/folders": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List folder summaries
         * @description List immediate child folders of a repository-relative path, with recursive asset counts and covers, for the Folders collection view
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                    /** @description Repository-relative parent folder path (empty for root) */
                    path?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Folder summaries retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.FolderListResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/folders/summary": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get one folder summary
         * @description Get recursive asset counts, date range, and cover for one repository-relative folder path, for the Folder detail header
         */
        get: {
            parameters: {
                query: {
                    /** @description Repository UUID */
                    repository_id: string;
                    /** @description Repository-relative folder path (empty for root) */
                    path?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Folder summary retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.FolderSummaryDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/indexing/rebuild": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Queue asset index rebuild
         * @description Queue a background batch that backfills AI indexing for existing photos.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Reindex request */
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["dto.RebuildAssetIndexesRequestDTO"];
                };
            };
            responses: {
                /** @description Reindex job queued successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RebuildAssetIndexesResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/indexing/rebuild/{receipt_id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get asset index rebuild status
         * @description Report whether a rebuild receipt is pending, completed, or failed. A receipt completes only after every page was requested and every enrichment stage it requested was applied.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Rebuild receipt ID */
                    receipt_id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetIndexingRebuildStatusDTO"];
                    };
                };
                /** @description Invalid receipt ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Rebuild receipt not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/indexing/stats": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get asset indexing stats
         * @description Return indexing coverage and queued job counts for photo AI tasks.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Indexing stats retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetIndexingStatsResponseDTO"];
                    };
                };
                /** @description Invalid repository ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/liked": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get liked assets
         * @description Get all assets that have been liked/favorited
         */
        get: {
            parameters: {
                query?: {
                    /** @description Number of assets to return */
                    limit?: number;
                    /** @description Number of assets to skip */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Liked assets retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetListResponseDTO"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/list": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Query assets (unified endpoint)
         * @description Unified endpoint for listing, filtering, and searching assets. Replaces separate /filter and /search endpoints.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Query parameters */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AssetQueryRequestDTO"];
                };
            };
            responses: {
                /** @description Assets queried successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.QueryAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Image Semantic Analysis unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/map-points": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get photo map points
         * @description Return lightweight paginated photo records containing only map-related fields (asset ID, filename, times, GPS lat/lon).
         */
        get: {
            parameters: {
                query?: {
                    /** @description Page size (1-5000) */
                    limit?: number;
                    /** @description Page offset */
                    offset?: number;
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                    /** @description Viewport south latitude (-90 to 90) */
                    south?: number;
                    /** @description Viewport north latitude (-90 to 90) */
                    north?: number;
                    /** @description Viewport west longitude (-180 to 180) */
                    west?: number;
                    /** @description Viewport east longitude (-180 to 180) */
                    east?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Map points retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetMapPointListResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/precheck": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Precheck uploads against existing content fingerprints
         * @description Given client-computed BLAKE3 fingerprints, reports advisory candidates. Candidates must still be uploaded for server-side full-file verification.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Candidate files */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UploadPrecheckRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.UploadPrecheckResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/rating/{rating}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get assets by rating
         * @description Get assets with a specific rating (0-5)
         */
        get: {
            parameters: {
                query?: {
                    /** @description Number of assets to return */
                    limit?: number;
                    /** @description Number of assets to skip */
                    offset?: number;
                };
                header?: never;
                path: {
                    /** @description Rating (0-5) */
                    rating: number;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Assets retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetListResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/remove-missing": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * RemoveMissingAssets
         * @description Remove missing entries of a selection or one Repository. No files are touched; metadata is lost if no entry remains.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Lifecycle request */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AssetPurgeRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetLifecycleResultDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/restore": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * RestoreAssets
         * @description Restore selected trashed files without overwriting. Reports each renamed destination.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Lifecycle request */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AssetSelectionDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetLifecycleResultDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/search": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Search assets
         * @description Search assets with optional top results enhancement, filename fallback, or visual similarity to a catalog asset.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Search parameters */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.SearchAssetsRequestDTO"];
                };
            };
            responses: {
                /** @description Assets searched successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.SearchAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Query asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Query asset has no Image Semantic Analysis embedding */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Image Semantic Analysis unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/search/by-image": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Search assets by image
         * @description Embed an uploaded image with Image Semantic Analysis and return visually similar catalog media. The original is reduced to an in-memory medium thumbnail, then discarded; it is not stored. RAW uses the same OpenPhoto path as ingest. Maximum upload size is 256 MiB.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Query image | JSON AssetFilterDTO | Page size | Page offset | KNN cap, maximum 200 | Viewer timezone */
            requestBody?: {
                content: {
                    "application/x-www-form-urlencoded": Record<string, never> | string | number;
                    "multipart/form-data": Record<string, never>;
                };
            };
            responses: {
                /** @description Assets searched successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.SearchAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Image Semantic Analysis unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/stacks": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Create manual stack
         * @description Manually groups the specified assets into a new stack
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Asset IDs to stack */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.CreateManualStackRequestDTO"];
                };
            };
            responses: {
                /** @description Created */
                201: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.StackDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/tag-summaries": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List tag summaries
         * @description List manual and AI/system tags with usage counts and covers, for the Tags collection view
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                    /** @description Optional tag source filter (e.g. manual, zeroshot) */
                    source?: string;
                    /** @description Search query (substring match on tag name) */
                    q?: string;
                    /** @description Max results */
                    limit?: number;
                    /** @description Result offset */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Tag summaries retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.TagSummaryListResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/tags": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List/search tags
         * @description List all tags or search by name for autocomplete suggestions
         */
        get: {
            parameters: {
                query?: {
                    /** @description Search query (substring match) */
                    q?: string;
                    /** @description Max results */
                    limit?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Tags retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.TagListResponseDTO"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/trash": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * TrashAssets
         * @description Move all present files of the selection into their Repository trash. Preflight applies to the whole selection.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Lifecycle request */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AssetSelectionDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetLifecycleResultDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/trash-holds": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List held trashed Assets
         * @description List the Assets whose trashed files are held out of automatic expiry because the Trash inherited them from a Repository opened, copied, or restored into this catalog. Scoped to the caller's own Assets unless the caller is an administrator.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Limit to one Repository */
                    repository_id?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetTrashHoldsDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/assets/types": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get supported asset types
         * @description Retrieve a list of all supported asset types in the system.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Asset types retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AssetTypesResponseDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/browser-capabilities": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get browser authentication capabilities
         * @description Report whether this request origin can use passkeys for the configured canonical origin.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Browser capabilities */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.BrowserCapabilitiesDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/csrf": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get refresh-session CSRF token
         * @description Return a CSRF token bound to the current HttpOnly refresh cookie
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description CSRF token issued */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.CSRFTokenDTO"];
                    };
                };
                /** @description No refresh-cookie session */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/login": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Login user
         * @description Authenticate user with username and password. Returns an MFA challenge instead of session tokens when TOTP is enabled.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Login credentials */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.LoginRequestDTO"];
                };
            };
            responses: {
                /** @description Login successful */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AuthResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Invalid credentials */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/login/options": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Probe login options
         * @description Identifier-first capability probe. Always returns password:true for valid usernames; passkey:true only when the active account has at least one passkey. Does not reveal TOTP enrollment. Unknown and inactive usernames match the password-only shape.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Username to probe */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.LoginOptionsRequestDTO"];
                };
            };
            responses: {
                /** @description Login options for the username */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.LoginOptionsResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/logout": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Logout user
         * @description Revoke and clear the current HttpOnly refresh-cookie session
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Logout successful */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Invalid CSRF token */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/me": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get current user
         * @description Get information about the currently authenticated user
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description User information retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.UserDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/media-token": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get media access token
         * @description Generate a short-lived media token for image/video/audio URL authorization in browser media elements.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Media token issued successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MediaTokenDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/mfa": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get MFA status
         * @description Get the authenticated user's MFA status, including TOTP enablement and remaining recovery codes.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description MFA status retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MFAStatusDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/mfa/passkeys": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List passkeys
         * @description List the authenticated user's enrolled passkeys.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Passkeys retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PasskeyListResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/mfa/passkeys/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /**
         * Delete passkey
         * @description Delete one enrolled passkey for the authenticated user.
         */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Passkey ID */
                    id: number;
                };
                cookie?: never;
            };
            /** @description Recent security verification token */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.PasskeyDeleteRequestDTO"];
                };
            };
            responses: {
                /** @description Passkey deleted successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PasskeyMutationResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Passkey not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/mfa/passkeys/options": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Begin passkey enrollment
         * @description Create WebAuthn registration options to add a new passkey to the authenticated account.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Passkey enrollment options created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PasskeyOptionsResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/mfa/passkeys/verify": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Verify passkey enrollment
         * @description Verify a passkey enrollment response and attach the new passkey to the authenticated account.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Passkey enrollment verification payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.PasskeyEnrollmentVerifyRequestDTO"];
                };
            };
            responses: {
                /** @description Passkey enrolled successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PasskeyEnrollmentResponseDTO"];
                    };
                };
                /** @description Invalid or expired challenge */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/mfa/recovery-codes/regenerate": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Regenerate recovery codes
         * @description Generate a fresh set of recovery codes for the authenticated user.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Recovery code regeneration payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.RegenerateRecoveryCodesRequestDTO"];
                };
            };
            responses: {
                /** @description Recovery codes regenerated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RecoveryCodesResponseDTO"];
                    };
                };
                /** @description MFA is not enabled */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized or incorrect password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/mfa/totp/disable": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Disable TOTP
         * @description Disable TOTP MFA and invalidate recovery codes for the authenticated user.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Disable TOTP payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.DisableTOTPRequestDTO"];
                };
            };
            responses: {
                /** @description TOTP disabled successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MFAStatusDTO"];
                    };
                };
                /** @description MFA is not enabled */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized or incorrect password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/mfa/totp/enable": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Enable TOTP
         * @description Verify a TOTP setup code and enable TOTP MFA for the authenticated user.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description TOTP enable payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.EnableTOTPRequestDTO"];
                };
            };
            responses: {
                /** @description TOTP enabled successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RecoveryCodesResponseDTO"];
                    };
                };
                /** @description Invalid setup token or verification code */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/mfa/totp/setup": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Begin TOTP setup
         * @description Generate a new TOTP secret and setup token for the authenticated user.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Security verification payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.TOTPSetupRequestDTO"];
                };
            };
            responses: {
                /** @description TOTP setup created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.TOTPSetupResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/mfa/verify": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Verify MFA challenge
         * @description Verify a pending MFA login challenge with a TOTP code or recovery code.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description MFA verification payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.VerifyMFARequestDTO"];
                };
            };
            responses: {
                /** @description MFA verification successful */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AuthResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Invalid or expired MFA challenge */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/passkeys/login/options": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Begin passkey login
         * @description Create WebAuthn login options for a username-first passkey login flow.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Username for passkey login */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.PasskeyOptionsRequestDTO"];
                };
            };
            responses: {
                /** @description Passkey login options created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PasskeyOptionsResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Invalid credentials */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/passkeys/login/verify": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Verify passkey login
         * @description Verify a passkey login assertion and issue session tokens.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Passkey login verification payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.PasskeyVerifyRequestDTO"];
                };
            };
            responses: {
                /** @description Passkey login verified successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AuthResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Invalid credentials */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/password-change/complete": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Complete required password change
         * @description Replace a temporary reset password using the short-lived token returned by login.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Password change payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.CompleteRequiredPasswordChangeRequestDTO"];
                };
            };
            responses: {
                /** @description Password changed and session issued */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AuthResponseDTO"];
                    };
                };
                /** @description Invalid password */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Invalid or expired password change token */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/refresh": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Refresh access token
         * @description Rotate the HttpOnly refresh cookie and issue a new access token. Requires X-CSRF-Token bound to the current cookie session.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Token refreshed successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AuthResponseDTO"];
                    };
                };
                /** @description Invalid or expired refresh token */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Invalid CSRF token */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/register/start": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Register a new account
         * @description Create a new account from a username and password and issue session tokens. MFA (TOTP/passkey) is optional and added afterwards.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Registration data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.RegistrationStartRequestDTO"];
                };
            };
            responses: {
                /** @description Account created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AuthResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description User already exists */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/security/verify": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Verify recent account security
         * @description Create a one-time security proof for a TOTP, recovery-code, or passkey mutation.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Security verification payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.SecurityVerificationRequestDTO"];
                };
            };
            responses: {
                /** @description Security proof created */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.SecurityVerificationResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Invalid security verification */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/capabilities": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get public runtime capabilities
         * @description Return a de-sensitized view of backend ML and LLM runtime capabilities without exposing secrets.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Capabilities retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.CapabilitiesResponseDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/classifiers/preview": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Preview a zero-shot classifier
         * @description Embed positive/negative prompts with Image Semantic Analysis and return catalog assets whose contrastive score exceeds the threshold. Used to tune prompts and thresholds before persisting a smart album. Requires the semantic embedding pipeline and a reachable semantic text-embed task.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Prompts and threshold */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.ClassifierPreviewRequestDTO"];
                };
            };
            responses: {
                /** @description Preview matches retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ClassifierPreviewResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Classification unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/cloud/credentials": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List cloud credentials
         * @description List the current user's cloud credentials without exposing secrets. Administrators receive all credentials.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Credential list */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ListCloudCredentialsResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        /**
         * Create cloud credential
         * @description Authenticate with a cloud provider and save a user-owned, repo-reusable credential. Provider-specific challenges return auth_status=challenge_required.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Cloud credential */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.CreateCloudCredentialRequest"];
                };
            };
            responses: {
                /** @description Credential creation result */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.CreateCloudCredentialResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Credential belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/cloud/credentials/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /**
         * Remove cloud credential
         * @description Permanently delete a cloud credential, its session data, and unbind associated repositories.
         */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Credential UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Credential removed */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Credential belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/cloud/credentials/{id}/auth-challenge": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Verify cloud credential challenge
         * @description Submit challenge inputs to complete cloud credential creation.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Credential UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Challenge inputs */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.VerifyCloudAuthChallengeRequest"];
                };
            };
            responses: {
                /** @description Challenge verified successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.VerifyCloudAuthChallengeResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Credential belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/cloud/credentials/{id}/disconnect": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Disconnect cloud credential
         * @description Pause a cloud credential so it cannot start new imports. Can be reconnected later.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Credential UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Credential disconnected */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Credential belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/cloud/credentials/{id}/reconnect": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Reconnect cloud credential
         * @description Re-authenticate a disconnected or errored credential. If no password is provided, attempts to reuse the existing session.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Credential UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Reconnect inputs */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.ReconnectCloudCredentialRequest"];
                };
            };
            responses: {
                /** @description Reconnect result */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.CreateCloudCredentialResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Credential belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/cloud/import-runs/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get cloud import run
         * @description Return a cloud import run by ID.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Import run UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Import run */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.CloudImportRunDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Import run belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/cloud/import-runs/{id}/cancel": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Cancel cloud import run */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Import run UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Cancelled run */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.CloudImportRunDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/cloud/import-runs/{id}/resume": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Resume cloud import run */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Import run UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Resumed import */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.StartCloudImportResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/cloud/providers": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List cloud providers
         * @description List cloud provider descriptors for credential creation.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Provider list */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ListCloudProvidersResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/cloud/sync": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Deprecated cloud sync endpoint
         * @description Deprecated. Use repo-scoped cloud import endpoints instead.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Deprecated endpoint */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/duplicates/detect": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Detect duplicates for a repository
         * @description Rebuilds the pending duplicate graph for a repository by combining exact-hash and pHash edges.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Repository to scan */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.DetectDuplicatesRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.DetectDuplicatesResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/duplicates/groups": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List duplicate groups
         * @description Paginated list of duplicate groups, scoped by repository and status (default pending).
         */
        get: {
            parameters: {
                query?: {
                    /** @description Repository UUID */
                    repository_id?: string;
                    /** @description pending | merged | dismissed (defaults to pending) */
                    status?: string;
                    /** @description Page size */
                    limit?: number;
                    /** @description Page offset */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ListDuplicateGroupsResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/duplicates/groups/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get a duplicate group
         * @description Returns one duplicate group with all assets and evidence edges.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Duplicate group UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.DuplicateGroupDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/duplicates/groups/{id}/dismiss": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Dismiss a duplicate group
         * @description Marks a duplicate group as dismissed without merging any assets.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Duplicate group UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MessageResponseDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/duplicates/groups/{id}/merge": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Merge a duplicate group
         * @description Keeps the chosen asset, unions metadata from duplicates, and soft-deletes the remaining members.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Duplicate group UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Merge configuration */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MergeDuplicateGroupRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MergeDuplicateGroupResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/duplicates/summary": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get duplicate detection summary
         * @description Returns counts and recoverable space for pending duplicate groups, scoped by optional repository_id.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Repository UUID to scope the summary */
                    repository_id?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.DuplicateSummaryDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/events": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List Events
         * @description List owner-scoped Events, optionally projecting membership counts and covers to one repository.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                    /** @description Include Events hidden from the default grid */
                    include_hidden?: boolean;
                    /** @description Page size */
                    limit?: number;
                    /** @description Opaque cursor */
                    cursor?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventListPageDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/events/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get Event */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository Browse Scope */
                    repository_id?: string;
                };
                header?: never;
                path: {
                    /** @description Event UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventDetailDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        /** Update Event */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Event UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Event changes */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.EventPatchRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventMutationResponseDTO"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/events/{id}/assets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get Event assets */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository Browse Scope */
                    repository_id?: string;
                    /** @description Page size */
                    limit?: number;
                };
                header?: never;
                path: {
                    /** @description Event UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventAssetsPageDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/events/{id}/members": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Add Event members */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Event UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Assets to add */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.EventAddMembersRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventMutationResponseDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/events/{id}/members/{mediaItemId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /** Remove Event member */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Event UUID */
                    id: string;
                    /** @description Media item UUID */
                    mediaItemId: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventMutationResponseDTO"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/events/{id}/relations": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get Event relations */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Event UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventRelationsResponseDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/events/{id}/share": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Share Event */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Event UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Share options */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.EventShareRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.CreateShareLinkResponseDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/events/{id}/split": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Split Event */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Event UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Split request */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.EventSplitRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventMutationResponseDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/events/merge": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Merge Events */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Merge request */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.EventMergeRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventMutationResponseDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/events/rebuild": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Rebuild Events */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Rebuild options */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.EventRebuildRequestDTO"];
                };
            };
            responses: {
                /** @description Accepted */
                202: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventRebuildAcceptedDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/events/rebuild/state": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        /** Set Event rebuild state */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Rebuild state */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.EventRebuildStateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventRebuildStatusDTO"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/events/rebuild/status": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get Event rebuild status */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventRebuildStatusDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/health": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Health check
         * @description Check if the server is healthy
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Server is healthy */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["handler.HealthResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/locations/clusters": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get location clusters
         * @description Return paginated persisted photo location clusters with cached labels when available.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Page size (1-1000) */
                    limit?: number;
                    /** @description Page offset */
                    offset?: number;
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                    /** @description Optional geohash filter */
                    geohash?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Location clusters retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.LocationClusterListResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/locations/rebuild": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Queue location cluster rebuild
         * @description Queue a location cluster rebuild for all photos or one repository.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Rebuild request */
            requestBody?: {
                content: {
                    "application/json": Record<string, never> | components["schemas"]["dto.RebuildLocationClustersRequestDTO"];
                };
            };
            responses: {
                /** @description Location cluster rebuild queued successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RebuildLocationClustersResponseDTO"];
                    };
                };
                /** @description Invalid request body */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/albums": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** List music albums */
        get: {
            parameters: {
                query?: {
                    /** @description Search album title */
                    query?: string;
                    /** @description Only favorite albums */
                    favorites_only?: boolean;
                    /** @description Maximum number of results */
                    limit?: number;
                    /** @description Number of results to skip */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicAlbumPageDTO"];
                    };
                };
            };
        };
        put?: never;
        /** Create music album */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Album data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicAlbumCreateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicAlbumDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/albums/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get music album */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Album UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicAlbumDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        /** Update music album */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Album UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Album changes */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicAlbumPatchRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicAlbumDTO"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/music/artists": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** List music artists */
        get: {
            parameters: {
                query?: {
                    /** @description Only favorite artists */
                    favorites_only?: boolean;
                    /** @description Search artist name */
                    query?: string;
                    /** @description Maximum number of results */
                    limit?: number;
                    /** @description Number of results to skip */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicArtistPageDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/artists/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get music artist */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Artist UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicArtistDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        /** Update music artist */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Artist UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Artist changes */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicArtistPatchRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicArtistDTO"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/music/playback-sessions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Create music playback session */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Playback source */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicPlaybackSourceRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicPlaybackSessionDTO"];
                    };
                };
                /** @description Request Entity Too Large */
                413: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/playback-sessions/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /** Expire playback session */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Session UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description No Content */
                204: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/playback-sessions/{id}/entries": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** List playback entries */
        get: {
            parameters: {
                query?: {
                    /** @description Maximum number of results */
                    limit?: number;
                    /** @description Number of results to skip */
                    offset?: number;
                };
                header?: never;
                path: {
                    /** @description Session UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicPlaybackPageDTO"];
                    };
                };
                /** @description Gone */
                410: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/playlists": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** List music playlists */
        get: {
            parameters: {
                query?: {
                    /** @description Maximum number of results */
                    limit?: number;
                    /** @description Number of results to skip */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicPlaylistPageDTO"];
                    };
                };
            };
        };
        put?: never;
        /** Create music playlist */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Playlist data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicPlaylistCreateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicPlaylistDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/playlists/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get music playlist */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Playlist UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicPlaylistDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        /** Delete music playlist */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Playlist UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description No Content */
                204: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
            };
        };
        options?: never;
        head?: never;
        /** Update music playlist */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Playlist UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Playlist changes */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicPlaylistPatchRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicPlaylistDTO"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/music/playlists/{id}/entries": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** List music playlist entries */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Playlist UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicPlaylistEntriesResponseDTO"];
                    };
                };
            };
        };
        put?: never;
        /** Add music playlist entry */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Playlist UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Entry data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicPlaylistEntryCreateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicPlaylistEntryDTO"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/playlists/{id}/entries/{entryId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /** Remove music playlist entry */
        delete: {
            parameters: {
                query?: {
                    /** @description Expected playlist revision */
                    revision?: number;
                };
                header?: never;
                path: {
                    /** @description Playlist UUID */
                    id: string;
                    /** @description Entry UUID */
                    entryId: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description No Content */
                204: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/playlists/{id}/entries/reorder": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** Reorder music playlist */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Playlist UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Entry positions */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicPlaylistReorderRequestDTO"];
                };
            };
            responses: {
                /** @description No Content */
                204: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/tracks": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** List music tracks */
        get: {
            parameters: {
                query?: {
                    /** @description Search title, artist, album, or filename */
                    query?: string;
                    /** @description Sort by title, artist, album, or track */
                    sort?: string;
                    /** @description Only liked tracks */
                    liked_only?: boolean;
                    /** @description Filter by artist identity */
                    artist_id?: string;
                    /** @description Maximum number of results */
                    limit?: number;
                    /** @description Number of results to skip */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicTrackPageDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/tracks/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get music track */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Track UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicTrackDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        /** Update music track */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Track UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Track changes */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicTrackPatchRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicTrackDTO"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/music/tracks/{id}/album": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** Assign music album to track */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Track UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Album assignment */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicAlbumAssignmentRequestDTO"];
                };
            };
            responses: {
                /** @description No Content */
                204: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/tracks/{id}/designation": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** Set music track designation */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Track UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Designation change */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicDesignationRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicTrackDTO"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/tracks/{id}/lyrics": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get local track lyrics */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Track UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicLyricsDTO"];
                    };
                };
            };
        };
        /** Save local track lyrics */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Track UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Local lyrics and expected revision */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MusicLyricsDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicLyricsDTO"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/music/tracks/{id}/reset-overrides": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Reset music track overrides */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Track UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.MusicTrackDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List people
         * @description List recognized people for the current repository scope.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                    /** @description Include people hidden from the default grid */
                    include_hidden?: boolean;
                    /** @description Maximum number of results (max 100) */
                    limit?: number;
                    /** @description Number of results to skip */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description People listed successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ListPeopleResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get person
         * @description Get a single recognized person by cluster ID.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path: {
                    /** @description Person ID */
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Person fetched successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PersonDetailDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        /**
         * Update person
         * @description Rename a recognized person. Successful updates mark the person as confirmed.
         */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Person ID */
                    id: number;
                };
                cookie?: never;
            };
            /** @description Person update payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdatePersonRequestDTO"];
                };
            };
            responses: {
                /** @description Person updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PersonDetailDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/people/{id}/assets/list": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * List person assets
         * @description List assets scoped to a specific person while reusing the unified asset query filters.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Person ID */
                    id: number;
                };
                cookie?: never;
            };
            /** @description Asset query parameters */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AssetQueryRequestDTO"];
                };
            };
            responses: {
                /** @description Assets listed successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.QueryAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Image Semantic Analysis unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people/{id}/cover": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get person cover
         * @description Serve the representative face crop image for a recognized person.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path: {
                    /** @description Person ID */
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Face crop */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "image/webp": Record<string, never>;
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Person cover not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        /**
         * Set person cover
         * @description Set the representative cover face for a person. The face must belong to the person.
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Person ID */
                    id: number;
                };
                cookie?: never;
            };
            /** @description Cover payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.SetPersonCoverRequestDTO"];
                };
            };
            responses: {
                /** @description Cover updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PersonCorrectionResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Person or face not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people/{id}/events": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get a Person's Events */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Person ID */
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventRelationsResponseDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people/{id}/faces": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List person faces
         * @description List the individual face crops assigned to a person for correction workflows.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                    /** @description Maximum number of results (max 200) */
                    limit?: number;
                    /** @description Number of results to skip */
                    offset?: number;
                };
                header?: never;
                path: {
                    /** @description Person ID */
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Faces listed successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ListPersonFacesResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people/{id}/faces/{faceId}/crop": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get person face crop
         * @description Serve the face crop image for a single face belonging to a person.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path: {
                    /** @description Person ID */
                    id: number;
                    /** @description Face ID */
                    faceId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Face crop */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "image/webp": Record<string, never>;
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Face crop not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people/{id}/faces/{faceId}/move": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Move face to another person
         * @description Reassign a single face from this person to another person as a manual correction.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Source person ID */
                    id: number;
                    /** @description Face ID */
                    faceId: number;
                };
                cookie?: never;
            };
            /** @description Move payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MoveFaceRequestDTO"];
                };
            };
            responses: {
                /** @description Face moved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PersonCorrectionResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Person or face not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people/{id}/faces/{faceId}/remove": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Remove face from person
         * @description Detach a face from this person, leaving the original asset unchanged.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Person ID */
                    id: number;
                    /** @description Face ID */
                    faceId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Face removed successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PersonCorrectionResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Person or face not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people/{id}/hidden": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /**
         * Set person hidden
         * @description Hide or unhide a person from the default people grid. Faces, assets and names are preserved.
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Person ID */
                    id: number;
                };
                cookie?: never;
            };
            /** @description Hidden payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.SetPersonHiddenRequestDTO"];
                };
            };
            responses: {
                /** @description Hidden state updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PersonCorrectionResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people/{id}/merge": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Merge people
         * @description Merge one or more source people into the target person. Assets remain in the Lumilio catalog and corrections become manual.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Target person ID */
                    id: number;
                };
                cookie?: never;
            };
            /** @description Merge payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.MergePeopleRequestDTO"];
                };
            };
            responses: {
                /** @description People merged successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PersonCorrectionResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people/{id}/relations": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get Person relations */
        get: {
            parameters: {
                query: {
                    /** @description Relation type */
                    relation: "co_occurs_with";
                };
                header?: never;
                path: {
                    /** @description Person ID */
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.EventRelationsResponseDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/people/rebuild": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Rebuild people clusters
         * @description Rebuild recognized people for the selected repository scope using HDBSCAN over face embeddings.
         */
        post: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description People clusters rebuilt successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.FaceClusterRebuildResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/public/shares/{token}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get public share metadata
         * @description Get a public share's de-sensitized metadata (title, asset count, expiry, download policy). Records one view.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Share token */
                    token: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PublicShareMetadataDTO"];
                    };
                };
                /** @description Share not found or no longer available */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/public/shares/{token}/assets/{assetId}/original": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get public share original file
         * @description Serve the original file for an asset that belongs to this share. Requires allow_download and include_originals to both be enabled.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Share token */
                    token: string;
                    /** @description Asset ID */
                    assetId: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Original file content */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/octet-stream": Record<string, never>;
                    };
                };
                /** @description Original downloads are not enabled for this share */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/public/shares/{token}/assets/{assetId}/thumbnail": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get public share asset thumbnail
         * @description Serve a thumbnail for an asset that belongs to this share.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Thumbnail size */
                    size?: "small" | "medium" | "large";
                };
                header?: never;
                path: {
                    /** @description Share token */
                    token: string;
                    /** @description Asset ID */
                    assetId: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Thumbnail image file */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "image/jpeg": Record<string, never>;
                    };
                };
                /** @description Not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/public/shares/{token}/assets/{assetId}/web-audio": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get public share asset web audio
         * @description Serve the web-optimized audio for an asset that belongs to this share.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Pinned representation; omitted, the request redirects to the currently available one */
                    variant?: "web" | "original";
                };
                header?: never;
                path: {
                    /** @description Share token */
                    token: string;
                    /** @description Asset ID */
                    assetId: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Web-optimized audio file */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "audio/mpeg": Record<string, never>;
                    };
                };
                /** @description Temporary Redirect */
                307: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/public/shares/{token}/assets/{assetId}/web-video": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get public share asset web video
         * @description Serve the web-optimized video for an asset that belongs to this share.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Pinned representation; omitted, the request redirects to the currently available one */
                    variant?: "web" | "original";
                };
                header?: never;
                path: {
                    /** @description Share token */
                    token: string;
                    /** @description Asset ID */
                    assetId: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Web-optimized video file */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "video/mp4": Record<string, never>;
                    };
                };
                /** @description Temporary Redirect */
                307: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/public/shares/{token}/assets/list": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * List public share assets
         * @description Browse a public share's assets in date order. v1 is browse-only: no filter/search/sort.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Share token */
                    token: string;
                };
                cookie?: never;
            };
            /** @description Pagination */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.PublicShareAssetListRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.PublicShareAssetListResponseDTO"];
                    };
                };
                /** @description Share not found or no longer available */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/public/shares/{token}/download": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Download public share
         * @description Serve the share's original files (optionally scoped to a subset via asset_ids) as a zip archive. Requires allow_download to be enabled.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Share token */
                    token: string;
                };
                cookie?: never;
            };
            /** @description Optional asset ID subset */
            requestBody?: {
                content: {
                    "application/json": Record<string, never> | components["schemas"]["dto.PublicShareDownloadRequestDTO"];
                };
            };
            responses: {
                /** @description Zip archive */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/zip": Record<string, never>;
                    };
                };
                /** @description Downloads are not enabled for this share */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/repositories/{id}/cloud": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get repository cloud status
         * @description Return cloud credential binding and latest import run for a repository.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Repository cloud status */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RepositoryCloudStatusDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/repositories/{id}/cloud/import": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Start repository cloud import
         * @description Start an import run for the repository's configured cloud credential.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Cloud source selection */
            requestBody?: {
                content: {
                    "application/json": Record<string, never> | components["schemas"]["dto.StartRepositoryCloudImportRequest"];
                };
            };
            responses: {
                /** @description Import started */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.StartCloudImportResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/repositories/{id}/cloud/sources": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Bind a cloud source to a repository
         * @description Bind one user-owned credential plus remote scope to an existing repository and start an independent import run.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Cloud source */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.BindRepositoryCloudSourceRequest"];
                };
            };
            responses: {
                /** @description Source bound and import started */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.StartCloudImportResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/repositories/{id}/stacks/detect": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Auto-detect stacks
         * @description Merges RAW/JPEG and Live Photo components into logical media items, then detects burst presentation stacks
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AutoDetectStacksResponseDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/settings/backup-restores/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get database restore operation
         * @description Return the latest durable phase for an accepted restore operation, including completion or successful rollback after a runtime restart.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Restore operation ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Restore operation */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RestoreOperationDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Restore operation not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Restore operation could not be read */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/settings/backup-restores/latest": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get latest database restore operation
         * @description Return the latest durable restore receipt, if one exists.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Latest restore operation */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RestoreOperationDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description No restore operation exists */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Restore operation could not be read */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/settings/backups": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List database backups
         * @description List SQLite snapshots (routine backups and restore points), newest first.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Backups listed successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.BackupListDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        /**
         * Create a database backup now
         * @description Enqueue an immediate SQLite snapshot; it appears in the list when the job finishes.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Backup enqueued */
                202: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/settings/backups/{name}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /**
         * Delete a database backup
         * @description Delete one SQLite snapshot and its manifest from the backups directory.
         */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Backup file name */
                    name: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Backup deleted */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Invalid backup name */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/settings/backups/{name}/download": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Download a database backup
         * @description Download one standalone SQLite snapshot.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Backup file name */
                    name: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Backup file */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/octet-stream": Record<string, never>;
                    };
                };
                /** @description Invalid backup name */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Backup not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/settings/backups/{name}/restore": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Restore a database backup
         * @description Validate and stage the named SQLite snapshot. The accepted operation continues across a runtime restart; poll the returned operation ID for completion or rollback.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Backup file name */
                    name: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Restore accepted */
                202: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RestoreOperationDTO"];
                    };
                };
                /** @description Invalid backup name */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Another restore is already in progress */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Restore could not be staged */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/settings/runtime-info": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get runtime info
         * @description Read-only effective runtime-immutable configuration (changed only via TOML + restart).
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Runtime info retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RuntimeInfoDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/settings/system": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get system settings
         * @description Return persisted system settings without exposing secret values.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description System settings retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.SystemSettingsDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        /**
         * Update system settings
         * @description Update persisted system settings. API keys are write-only and never returned.
         */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description System settings patch */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateSystemSettingsDTO"];
                };
            };
            responses: {
                /** @description System settings updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.SystemSettingsDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/settings/system/validate-llm": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Validate an LLM settings draft
         * @description Validate the supplied provider/model draft without saving it or returning secret material.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description LLM settings draft */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.ValidateLLMSettingsRequestDTO"];
                };
            };
            responses: {
                /** @description LLM settings draft validated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ValidateLLMSettingsResponseDTO"];
                    };
                };
                /** @description LLM validation failed */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/setup/primary-repository": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Create primary repository during setup
         * @description Create the single primary repository when first-run setup has not completed. Returns 409 once setup is complete.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Primary repository */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.SetupPrimaryRepositoryRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.CreateRepositoryResponseDTO"];
                    };
                };
                /** @description Setup already completed, Repository conflict, or typed storage refusal */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RepositoryCreateProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/setup/primary-repository/adopt": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Adopt the existing Primary Repository during setup
         * @description Explicitly register the compatible, unregistered Repository found at the Default Storage Location's primary/ folder as this catalog's Primary Repository, keeping its identity and originals. The command binds to the setup primary target review: the expected Repository identity, the assessment token, and every reported risk acknowledged. Private state (Trash, Studio records, asset sidecars, unfinished uploads, interrupted writes, unknown files) is preserved by class under a recovery receipt; the initial scan restores each Asset's rating, liked flag, and user tags from its asset sidecar on proven content, while Albums, People, Events, and share links return only from a catalog backup. A missing layout is completed with empty directories only. Returns 409 once setup is complete, when the target is not adoptable, or with a typed storage refusal.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Adoption bound to the setup review */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AdoptPrimaryRepositoryRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.AdoptPrimaryRepositoryResponseDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Setup already completed, target not adoptable, layout obstructed, Repository conflict, or typed storage refusal */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/setup/primary-target": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Review the Primary Repository setup target
         * @description Read-only review for the authenticated administrator while first-run setup has not completed: the configured Default Storage Location and its root marker, and the state of its primary/ folder with the actions setup may take (create, adopt the compatible Repository already there, or start fresh elsewhere), the risks to acknowledge, the token those acknowledgements bind to, and the private state an adoption would preserve. Nothing is written. Once setup is complete only setup_complete is reported.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.SetupPrimaryTargetDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/setup/status": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get system setup status
         * @description Report whether the first owner and primary repository have been created. Public and phase-only: it never carries a host path, a marker reading, or a review token; those are the authenticated setup primary target.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Setup status retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.SetupStatusDTO"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/share-links": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List share links
         * @description List all share links owned by the current user, newest first.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ListShareLinksResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        /**
         * Create a share link
         * @description Resolve a source into an asset snapshot and create a revocable, time-limited public share link. The raw token is returned only in this response.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Share link creation data */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.CreateShareLinkRequestDTO"];
                };
            };
            responses: {
                /** @description Share link created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.CreateShareLinkResponseDTO"];
                    };
                };
                /** @description Invalid request or source */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Failed to create share link */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/share-links/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get a share link
         * @description Get one share link's metadata (never the token).
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Share ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ShareLinkDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Share link not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        /**
         * Delete a share link
         * @description Permanently remove a share link record. Only expired or revoked links may be deleted.
         */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Share ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Share link must be expired or revoked first */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Share link not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        /**
         * Update a share link
         * @description Patch a share link's title/description/download settings, and/or extend its expiry by extend_days.
         */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Share ID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Share link update */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateShareLinkRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ShareLinkDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Share link not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/share-links/{id}/revoke": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Revoke a share link
         * @description Immediately disable public access for a share link.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Share ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ShareLinkDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Share link not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/species/reference": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get species reference
         * @description Fetch a species wiki summary and reference image from iNaturalist by scientific name, with optional common name fallback.
         */
        get: {
            parameters: {
                query?: {
                    /**
                     * @description Scientific name
                     * @example "Rucervus duvaucelii"
                     */
                    scientific_name?: string;
                    /**
                     * @description Common name fallback
                     * @example "Barasingha"
                     */
                    common_name?: string;
                    /**
                     * @description iNaturalist locale for localized common names and wiki summaries
                     * @example "zh"
                     */
                    locale?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Species reference retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.SpeciesReferenceResponseDTO"];
                    };
                };
                /** @description Invalid query */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Species reference not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/stats/available-years": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get available years
         * @description Get list of years that have photo data
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["handler.AvailableYearsResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/stats/camera-lens": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get camera lens combination stats
         * @description Get top N camera+lens combinations
         */
        get: {
            parameters: {
                query?: {
                    /** @description Number of results to return */
                    limit?: number;
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["handler.CameraLensStatsResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/stats/daily-activity": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get daily activity heatmap
         * @description Get daily shooting activity heatmap data for a calendar year or custom date range.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Calendar year (e.g. 2024) */
                    year?: number;
                    /** @description Start date in YYYY-MM-DD (must be used with end_date) */
                    start_date?: string;
                    /** @description End date in YYYY-MM-DD, inclusive (must be used with start_date) */
                    end_date?: string;
                    /** @description Deprecated fallback: number of days to look back (used only when year/start_date/end_date are absent) */
                    days?: number;
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["handler.HeatmapResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/stats/focal-length": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get focal length distribution
         * @description Get distribution of commonly used focal lengths
         */
        get: {
            parameters: {
                query?: {
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["handler.FocalLengthDistributionResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/stats/time-distribution": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get time distribution
         * @description Get shooting time distribution by hour or month
         */
        get: {
            parameters: {
                query?: {
                    /** @description Distribution type: hourly or monthly */
                    type?: "hourly" | "monthly";
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["handler.TimeDistributionResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/assessments": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Assess a Repository create target
         * @description Read-only review of the direct-child folder a create command would use below a registered Storage Location: support, typed refusal, the risks the administrator must acknowledge, and the token those acknowledgements are bound to. Capacity changes keep the token valid; a changed mount, marker, or risk set invalidates it. No path is accepted or returned.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Create target */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.StorageAssessmentRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.StorageAssessmentDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Storage Location or storage folder conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RepositoryConflictProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/audit": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** List repository lifecycle audit events */
        get: {
            parameters: {
                query?: {
                    /** @description Maximum events (1-200) */
                    limit?: number;
                    /** @description Pagination offset */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ListLifecycleAuditEventsResponseDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/candidates": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List repository candidates
         * @description Returns bounded direct-child facts for standalone and Docker workflows without accepting arbitrary filesystem paths.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ListRepositoryCandidatesResponseDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/candidates/open": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Open repository candidate
         * @description Opens a valid .lumiliorepo by portable directory name. Prior repository-private state is preserved by class under a recovery receipt (Trash held, Studio records reassociated on proven content, staging and interrupted writes kept for export) before an authoritative initial scan, which restores each Asset's rating, liked flag, and user tags from its asset sidecar on proven content. Albums, People, Events, and share links return only from a catalog backup.
         */
        post: {
            parameters: {
                query?: never;
                header?: {
                    /** @description Stable request identifier */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            /** @description Repository candidate */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.OpenRepositoryCandidateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RepositoryDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Confirmation required, stale assessment, typed storage refusal, Repository conflict, or a Repository command refusal */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RepositoryCandidateProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/candidates/resolve": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Resolve repository candidate identity
         * @description Resolves a same-identity direct child using user-facing decisions; no arbitrary filesystem path is accepted.
         */
        post: {
            parameters: {
                query?: never;
                header?: {
                    /** @description Stable request identifier */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            /** @description Repository candidate decision */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.ResolveRepositoryCandidateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RepositoryDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Confirmation required, stale assessment, typed storage refusal, Repository conflict, or a Repository command refusal */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RepositoryCandidateProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/diagnostics": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get Storage Location and repository diagnostics */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.StorageDiagnosticsResponseDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/locations/{id}/detach": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Detach Storage Location registration
         * @description Remove an empty, idle external Storage Location from Lumilio. Original files are preserved.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Storage Location UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/locations/{id}/detach-impact": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Preview Storage Location detach impact */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Storage Location UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.StorageLocationRemovalImpactDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/native-capability": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get native host capability */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.NativeHostCapabilityDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/native-tasks": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** List unfinished native host actions */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.HostActionDTO"][];
                    };
                };
            };
        };
        put?: never;
        /**
         * Request a native host storage action
         * @description Creates a persistent, expiring task. Filesystem paths and approval nonces never enter this HTTP request or response.
         */
        post: {
            parameters: {
                query?: never;
                header?: {
                    /** @description Stable request identifier */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            /** @description Native host action */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.CreateHostActionRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.HostActionDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/native-tasks/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get native host action */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Host action ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.HostActionDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/native-tasks/{id}/cancel": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Cancel native host action */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Host action ID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.HostActionDTO"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/native-tasks/{id}/resolve": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Resolve native host action conflict */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Host action ID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Recovery decision */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.ResolveHostActionRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.HostActionDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/repositories": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Create repository
         * @description Create a repository in an explicit direct-child storage folder below a registered Storage Location. Empty storage_location_id selects the configured default. Existing .lumiliorepo targets are returned as structured recovery facts and are never opened implicitly.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Repository name */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.CreateRepositoryRequestDTO"];
                };
            };
            responses: {
                /** @description Repository created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.CreateRepositoryResponseDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository conflict or typed storage refusal (confirmation required, stale assessment, unsupported filesystem, not a mounted volume, observation unknown, permission denied, materialization required) */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RepositoryCreateProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/repositories/{id}/detach": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Detach repository registration
         * @description Remove a non-primary repository registration after an exact repository-name confirmation. Original media remains on disk.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description Exact repository-name confirmation */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.RemoveRepositoryRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.DetachRepositoryResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Action withheld by the role-aware policy (the Primary is protected), Repository busy, or a reused Idempotency-Key with another payload */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RepositoryCommandProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/repositories/{id}/detach-impact": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Preview repository detach impact */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RepositoryRemovalImpactDTO"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/repositories/{id}/recovery": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get repository recovery inventory
         * @description Return the recovery receipts of a Repository, every preserved private file that awaits or had a decision, and the inherited Trash still held out of automatic expiry. Paths are relative to the Repository's private workspace.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RepositoryRecoveryDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository unavailable; or Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/repositories/{id}/recovery/items/{item}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /**
         * Delete a recovery item
         * @description Remove one preserved private file from disk and record the decision in the Repository's recovery receipt. Reassociated Studio records are live state and cannot be deleted here.
         */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                    /** @description Recovery item UUID */
                    item: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RepositoryRecoveryItemDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description The item is not deletable from the inventory */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository unavailable; or Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/repositories/{id}/recovery/items/{item}/content": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Export a recovery item
         * @description Download the bytes of one preserved private file (uncommitted staging, an unknown file, or an unproven Studio record) as an attachment. The item is unchanged.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                    /** @description Recovery item UUID */
                    item: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/octet-stream": Record<string, never>;
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Repository unavailable; or Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/repositories/{id}/rename": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Rename repository
         * @description Change the display name without changing identity, path, storage strategy, duplicate handling, owner, role, or root.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            /** @description New display name */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.RenameRepositoryRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RenameRepositoryResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Action withheld by the role-aware policy, Repository busy, ownership held elsewhere, identity mismatch, or a reused Idempotency-Key with another payload */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.RepositoryCommandProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/repositories/{id}/verifications": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List repository scans
         * @description List recent scan runs for a repository.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Limit */
                    limit?: number;
                    /** @description Offset */
                    offset?: number;
                };
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Repository scan runs retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RepositoryScanRunListDTO"];
                    };
                };
            };
        };
        put?: never;
        /**
         * Queue repository scan
         * @description Queue a full scan of a repository. A request joins a scan that is already queued.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Repository scan queued successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RepositoryScanQueuedDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/repositories/{id}/verifications/{operation_id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get repository scan operation
         * @description Return one durable Repository scan operation by immutable operation ID.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                    /** @description Scan operation UUID */
                    operation_id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Repository scan operation retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RepositoryScanRunDTO"];
                    };
                };
                /** @description Scan operation not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/repositories/{id}/verifications/{operation_id}/cancel": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Cancel repository scan operation
         * @description Request cancellation of one exact Repository scan. A queued scan ends at once; a running scan stops at its next turn and marks nothing further missing.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                    /** @description Scan operation UUID */
                    operation_id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Repository scan cancellation requested */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RepositoryScanRunDTO"];
                    };
                };
                /** @description Scan operation not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/repositories/{id}/verifications/latest": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get latest repository scan
         * @description Return the latest scan run for a repository.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Latest repository scan retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.RepositoryScanRunDTO"];
                    };
                };
                /** @description No scan run found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/support-bundle": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Download a path-redacted storage support bundle */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.StorageSupportBundleDTO"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/targets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List storage targets
         * @description Return repository selectors with read and upload admission. Omits paths, Storage Locations, capacity, and verification.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.StorageTargetsResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/storage/view": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get admin storage view
         * @description Return Storage Locations, repositories, and capacity groups for administration.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.StorageViewResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/users": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List users
         * @description List users with ownership statistics for administrator management views.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Maximum number of results */
                    limit?: number;
                    /** @description Number of results to skip */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description Users retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ListUsersResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/users/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        /**
         * Update user
         * @description Update user identity, role, status, and avatar fields as an administrator.
         */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description User ID */
                    id: number;
                };
                cookie?: never;
            };
            /** @description User update payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.AdminUpdateUserRequestDTO"];
                };
            };
            responses: {
                /** @description User updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.UserDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description User not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description User already exists */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/users/{id}/reset-access": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Reset user access
         * @description Generate a temporary password, require a password change on next login, invalidate existing sessions, and clear passkeys, TOTP, and recovery codes for a user.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    /** @description User ID */
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description User access reset successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.ResetAccessResponseDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description User not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/users/me/password": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        /**
         * Change my password
         * @description Verify the current password, set a new password, and revoke all refresh tokens for the current user.
         */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Password change payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.ChangePasswordRequestDTO"];
                };
            };
            responses: {
                /** @description Password updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["api.SuccessResponse"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Current password is incorrect */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/users/me/profile": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        /**
         * Update my profile
         * @description Update the current user's profile fields such as display name and avatar photo.
         */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            /** @description Profile update payload */
            requestBody: {
                content: {
                    "application/json": components["schemas"]["dto.UpdateOwnProfileRequestDTO"];
                };
            };
            responses: {
                /** @description Profile updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["dto.UserDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["api.ProblemResponse"];
                    };
                };
            };
        };
        trace?: never;
    };
}
export type webhooks = Record<string, never>;
export interface components {
    schemas: {
        "api.ProblemResponse": components["schemas"]["api.AboutBlankProblem"] | components["schemas"]["api.AgentOperationFailedProblem"] | components["schemas"]["api.AssetMissingProblem"] | components["schemas"]["api.AssetOfflineProblem"] | components["schemas"]["api.AssetTrashedProblem"] | components["schemas"]["api.AuthAuthenticationRequiredProblem"] | components["schemas"]["api.AuthInvalidCredentialsProblem"] | components["schemas"]["api.AuthMfaInvalidProblem"] | components["schemas"]["api.AuthPasskeyUnavailableProblem"] | components["schemas"]["api.AuthPermissionDeniedProblem"] | components["schemas"]["api.AuthRateLimitedProblem"] | components["schemas"]["api.AuthSessionExpiredProblem"] | components["schemas"]["api.AuthUntrustedOriginProblem"] | components["schemas"]["api.BackupRestoreFailedProblem"] | components["schemas"]["api.BootstrapAppNotInitializedProblem"] | components["schemas"]["api.CloudImportFailedProblem"] | components["schemas"]["api.LumenImageSemanticAnalysisUnavailableProblem"] | components["schemas"]["api.MediaImageEmbeddingMissingProblem"] | components["schemas"]["api.MediaInvalidRequestProblem"] | components["schemas"]["api.RepositoryBusyProblem"] | components["schemas"]["api.RepositoryConflictProblem"] | components["schemas"]["api.RepositoryScanFailedProblem"] | components["schemas"]["api.RepositoryScanIncompleteProblem"] | components["schemas"]["api.RepositoryUnavailableProblem"] | components["schemas"]["api.ServiceUnavailableProblem"] | components["schemas"]["api.StorageActionUnavailableProblem"] | components["schemas"]["api.StorageAssessmentStaleProblem"] | components["schemas"]["api.StorageBusyProblem"] | components["schemas"]["api.StorageConfirmationRequiredProblem"] | components["schemas"]["api.StorageHostActionExpiredProblem"] | components["schemas"]["api.StorageHostActionFailedProblem"] | components["schemas"]["api.StorageIdentityMismatchProblem"] | components["schemas"]["api.StorageLayoutObstructedProblem"] | components["schemas"]["api.StorageMaterializationRequiredProblem"] | components["schemas"]["api.StorageNameCollisionProblem"] | components["schemas"]["api.StorageNotAMountedVolumeProblem"] | components["schemas"]["api.StorageObservationUnknownProblem"] | components["schemas"]["api.StorageOriginalOnlineProblem"] | components["schemas"]["api.StorageOwnershipUnavailableProblem"] | components["schemas"]["api.StoragePermissionDeniedProblem"] | components["schemas"]["api.StorageRecoveryRequiredProblem"] | components["schemas"]["api.StorageUnsupportedFilesystemProblem"] | components["schemas"]["api.StorageVolumeUnqualifiedProblem"] | components["schemas"]["api.UploadProcessingFailedProblem"];
        "api.RepositoryCandidateProblemResponse": components["schemas"]["api.RepositoryConflictProblem"] | components["schemas"]["api.StorageConfirmationRequiredProblem"] | components["schemas"]["api.StorageAssessmentStaleProblem"] | components["schemas"]["api.StorageUnsupportedFilesystemProblem"] | components["schemas"]["api.StorageNotAMountedVolumeProblem"] | components["schemas"]["api.StorageObservationUnknownProblem"] | components["schemas"]["api.StoragePermissionDeniedProblem"] | components["schemas"]["api.StorageMaterializationRequiredProblem"] | components["schemas"]["api.StorageActionUnavailableProblem"] | components["schemas"]["api.StorageBusyProblem"] | components["schemas"]["api.StorageOwnershipUnavailableProblem"] | components["schemas"]["api.StorageIdentityMismatchProblem"] | components["schemas"]["api.StorageOriginalOnlineProblem"] | components["schemas"]["api.StorageVolumeUnqualifiedProblem"] | components["schemas"]["api.StorageNameCollisionProblem"];
        "api.RepositoryCommandProblemResponse": components["schemas"]["api.StorageActionUnavailableProblem"] | components["schemas"]["api.StorageBusyProblem"] | components["schemas"]["api.StorageOwnershipUnavailableProblem"] | components["schemas"]["api.StorageIdentityMismatchProblem"] | components["schemas"]["api.StorageOriginalOnlineProblem"] | components["schemas"]["api.StorageVolumeUnqualifiedProblem"] | components["schemas"]["api.StorageNameCollisionProblem"];
        "api.RepositoryConflictProblemResponse": {
            actions?: string[];
            conflict_type: string;
            /** Format: uri */
            instance: string;
            repository_id?: string;
            /** @constant */
            status: 409;
            /**
             * Format: uri
             * @constant
             */
            type: "https://lumilio.org/problems/repository/conflict";
        };
        "api.RepositoryCreateProblemResponse": components["schemas"]["api.RepositoryConflictProblem"] | components["schemas"]["api.StorageConfirmationRequiredProblem"] | components["schemas"]["api.StorageAssessmentStaleProblem"] | components["schemas"]["api.StorageUnsupportedFilesystemProblem"] | components["schemas"]["api.StorageNotAMountedVolumeProblem"] | components["schemas"]["api.StorageObservationUnknownProblem"] | components["schemas"]["api.StoragePermissionDeniedProblem"] | components["schemas"]["api.StorageMaterializationRequiredProblem"];
        "api.SuccessResponse": {
            /** @example Operation completed successfully */
            message?: string;
        };
        "core.EffectReceipt": {
            album_id?: number;
            already_committed?: boolean;
            count?: number;
            effect_id?: string;
            message?: string;
            playlist_id?: string;
            status?: string;
            tool_name?: string;
        };
        /** @enum {string} */
        "dbtypes.AssetType": "PHOTO" | "VIDEO" | "AUDIO";
        "dbtypes.AudioSpecificMetadata": {
            /** @example Album Title */
            album?: string;
            /** @example John Doe */
            album_artist?: string;
            album_artist_ids?: string[];
            album_artists?: string[];
            /** @example John Doe */
            artist?: string;
            artist_ids?: string[];
            /**
             * @description Ordered credits and identifiers are kept as extracted evidence. They are
             *     deliberately not inferred by splitting punctuation in a display name.
             */
            artists?: string[];
            /** @example 128000 */
            bitrate?: number;
            /** @example 2 */
            channels?: number;
            /** @example AAC */
            codec?: string;
            compilation?: boolean;
            /** @example Song Description */
            description?: string;
            disc_number?: number;
            disc_total?: number;
            edition?: string;
            /** @example Pop */
            genre?: string;
            release_date?: string;
            release_id?: string;
            release_precision?: string;
            /** @example 44100 */
            sample_rate?: number;
            /** @example Song Title */
            title?: string;
            track_number?: number;
            track_total?: number;
            /** @example 2023 */
            year?: number;
        };
        "dbtypes.PhotoSpecificMetadata": {
            camera_make?: string;
            camera_model?: string;
            content_identifier?: string;
            description?: string;
            exposure_compensation?: number;
            exposure_time?: string;
            f_number?: number;
            focal_length?: number;
            is_raw?: boolean;
            iso_speed?: number;
            lens_model?: string;
        };
        "dbtypes.SpeciesPredictionMeta": {
            /** @description 物种标签 */
            label?: string;
            /** @description 置信度分数 */
            score?: number;
        };
        "dbtypes.VideoSpecificMetadata": {
            /** @example 1000000 */
            bitrate?: number;
            /** @example Canon */
            camera_make?: string;
            /** @example Canon EOS 5D Mark IV */
            camera_model?: string;
            /** @example H.264 */
            codec?: string;
            content_identifier?: string;
            /** @example A beautiful sunset over the ocean */
            description?: string;
            /** @example 30 */
            frame_rate?: number;
        };
        "dto.AddAssetTagRequestDTO": {
            /** @example vacation */
            tag_name: string;
        };
        "dto.AddAssetToAlbumRequestDTO": {
            position?: number;
        };
        "dto.AdminUpdateUserRequestDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            avatar_asset_id?: string;
            /** @example Alex Chen */
            display_name?: string;
            /** @example true */
            is_active?: boolean;
            /**
             * @example admin
             * @enum {string}
             */
            role?: "admin" | "user";
            /** @example alex */
            username?: string;
        };
        "dto.AdmissionDecisionDTO": {
            /** @example true */
            allowed?: boolean;
            /**
             * @example [
             *       "offline",
             *       "paused"
             *     ]
             */
            reasons?: string[];
        };
        "dto.AdoptPrimaryRepositoryRequestDTO": {
            /**
             * @example [
             *       "removable_storage"
             *     ]
             */
            acknowledged_risks?: string[];
            /** @example v1.0123456789abcdef */
            assessment_token: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            expected_repository_id: string;
        };
        "dto.AdoptPrimaryRepositoryResponseDTO": {
            acknowledged_risks?: string[];
            /**
             * @example [
             *       ".lumilio"
             *     ]
             */
            layout_repaired?: string[];
            recovery?: components["schemas"]["dto.SetupPrimaryRecoveryDTO"];
            /**
             * @description RecoveryReceiptID names the adopt receipt; empty when the tree carried
             *     no private state.
             * @example 550e8400-e29b-41d4-a716-446655440000
             */
            recovery_receipt_id?: string;
            replayed?: boolean;
            repository?: components["schemas"]["dto.RepositoryDTO"];
        };
        "dto.AgentDateRangeDTO": {
            from?: string;
            to?: string;
        };
        "dto.AgentFacetBucket": {
            /** @example 2025-04 */
            bucket?: string;
            /** @example 12 */
            count?: number;
        };
        "dto.AgentMusicRefDTO": {
            total?: number;
            tracks?: components["schemas"]["dto.MusicTrackDTO"][];
            truncated?: boolean;
        };
        "dto.AgentNameCountDTO": {
            /** @example 42 */
            count?: number;
            /** @example Kyoto */
            name?: string;
        };
        "dto.AgentPinDTO": {
            /** @example 24 */
            count?: number;
            created_at?: string;
            facets?: components["schemas"]["dto.AgentRefFacetsDTO"];
            fallback_reason?: string;
            /** @enum {string} */
            hydration_source?: "live_replay" | "frozen_snapshot" | "frozen_fallback";
            last_successful_refresh_at?: string;
            layout?: components["schemas"]["dto.AgentPinLayoutDTO"];
            /**
             * @example frozen
             * @enum {string}
             */
            mode?: "frozen" | "live";
            /** @example 7d4df41e-9aa2-4d44-9a3d-111111111111 */
            pin_id?: string;
            summary?: string;
            /** @example Kyoto 2025 */
            title?: string;
            truncated?: boolean;
            /** @example cover_card */
            widget?: string;
        };
        "dto.AgentPinLayoutDTO": {
            /** @example 4 */
            h?: number;
            /** @example 4 */
            w?: number;
            /** @example 0 */
            x?: number;
            /** @example 0 */
            y?: number;
        };
        "dto.AgentPinLayoutItemDTO": {
            h?: number;
            pin_id: string;
            w?: number;
            x?: number;
            y?: number;
        };
        "dto.AgentQualityStatsDTO": {
            /** @example 5.1 */
            p25?: number;
            /** @example 5.7 */
            p50?: number;
            /** @example 6.3 */
            p75?: number;
            /** @example 7 */
            p90?: number;
            /** @example 318 */
            scored?: number;
            /** @example 2 */
            unscored?: number;
        };
        "dto.AgentRefAssetsDTO": {
            assets?: components["schemas"]["dto.AssetDTO"][];
            pagination?: components["schemas"]["dto.PaginationDTO"];
            /** @example 97 */
            total?: number;
        };
        "dto.AgentRefDTO": {
            /** @example 97 */
            count?: number;
            created_at?: string;
            facets?: components["schemas"]["dto.AgentRefFacetsDTO"];
            /** @example combine */
            op?: string;
            /** @example r3_kyoto */
            ref_id?: string;
            truncated?: boolean;
        };
        "dto.AgentRefFacetsDTO": {
            cameras?: components["schemas"]["dto.AgentNameCountDTO"][];
            count?: number;
            date_range?: components["schemas"]["dto.AgentDateRangeDTO"];
            focal_lengths?: components["schemas"]["dto.AgentNameCountDTO"][];
            histogram?: components["schemas"]["dto.AgentFacetBucket"][];
            /**
             * @example day
             * @enum {string}
             */
            histogram_granularity?: "hour" | "day" | "month" | "year";
            lenses?: components["schemas"]["dto.AgentNameCountDTO"][];
            liked_count?: number;
            quality?: components["schemas"]["dto.AgentQualityStatsDTO"];
            rating_dist?: number[];
            top_people?: components["schemas"]["dto.AgentNameCountDTO"][];
            top_places?: components["schemas"]["dto.AgentNameCountDTO"][];
            types?: {
                [key: string]: number;
            };
        };
        "dto.AlbumAssetDTO": {
            added_time?: string;
            asset_id?: string;
            capture_offset_minutes?: number;
            content_id?: string;
            duration?: number;
            file_size?: number;
            gps_latitude?: number;
            gps_longitude?: number;
            hash?: string;
            height?: number;
            /**
             * @description LifecycleState is derived from the Asset's files: active while any is
             *     present, missing while any is missing, trashed when all are in the
             *     repository trash.
             * @enum {string}
             */
            lifecycle_state?: "active" | "missing" | "trashed";
            liked?: boolean;
            mime_type?: string;
            original_filename?: string;
            owner_id?: number;
            position?: number;
            rating?: number;
            species_predictions?: components["schemas"]["dbtypes.SpeciesPredictionMeta"][];
            specific_metadata?: components["schemas"]["dbtypes.PhotoSpecificMetadata"] | components["schemas"]["dbtypes.VideoSpecificMetadata"] | components["schemas"]["dbtypes.AudioSpecificMetadata"];
            stack?: components["schemas"]["dto.StackPreviewDTO"];
            status?: components["schemas"]["dto.AssetStatusDTO"];
            taken_time?: string;
            type?: string;
            upload_time?: string;
            width?: number;
        };
        "dto.AlbumAssetsResponseDTO": {
            album_id?: number;
            assets?: components["schemas"]["dto.AlbumAssetDTO"][];
            count?: number;
        };
        "dto.AssetAlbumDTO": {
            added_time?: string;
            album_id?: number;
            album_name?: string;
            album_type?: string;
            asset_count?: number;
            cover_asset_id?: string;
            created_at?: string;
            description?: string;
            display_cover_asset_id?: string;
            position?: number;
            updated_at?: string;
            user_id?: number;
        };
        "dto.AssetAlbumRefDTO": {
            added_time?: string;
            album_id?: number;
            album_name?: string;
            position?: number;
        };
        "dto.AssetAlbumsResponseDTO": {
            albums?: components["schemas"]["dto.AssetAlbumDTO"][];
            asset_id?: string;
            count?: number;
        };
        "dto.AssetDTO": {
            asset_id?: string;
            capture_offset_minutes?: number;
            content_id?: string;
            duration?: number;
            file_size?: number;
            gps_latitude?: number;
            gps_longitude?: number;
            hash?: string;
            height?: number;
            /**
             * @description LifecycleState is derived from the Asset's files: active while any is
             *     present, missing while any is missing, trashed when all are in the
             *     repository trash.
             * @enum {string}
             */
            lifecycle_state?: "active" | "missing" | "trashed";
            liked?: boolean;
            mime_type?: string;
            original_filename?: string;
            owner_id?: number;
            rating?: number;
            species_predictions?: components["schemas"]["dbtypes.SpeciesPredictionMeta"][];
            specific_metadata?: components["schemas"]["dbtypes.PhotoSpecificMetadata"] | components["schemas"]["dbtypes.VideoSpecificMetadata"] | components["schemas"]["dbtypes.AudioSpecificMetadata"];
            stack?: components["schemas"]["dto.StackPreviewDTO"];
            status?: components["schemas"]["dto.AssetStatusDTO"];
            taken_time?: string;
            type?: string;
            upload_time?: string;
            width?: number;
        };
        "dto.AssetDeleteImpactDTO": {
            assets?: number;
            bytes?: number;
            files?: number;
            repositories?: components["schemas"]["dto.AssetImpactRepositoryDTO"][];
            retention_days?: number;
        };
        "dto.AssetDetailDTO": {
            albums?: components["schemas"]["dto.AssetAlbumRefDTO"][];
            asset_id?: string;
            capture_offset_minutes?: number;
            content_id?: string;
            duration?: number;
            face_result?: components["schemas"]["dto.AssetFaceResultDTO"];
            file_size?: number;
            gps_latitude?: number;
            gps_longitude?: number;
            hash?: string;
            height?: number;
            /**
             * @description LifecycleState is derived from the Asset's files: active while any is
             *     present, missing while any is missing, trashed when all are in the
             *     repository trash.
             * @enum {string}
             */
            lifecycle_state?: "active" | "missing" | "trashed";
            liked?: boolean;
            mime_type?: string;
            ocr_result?: components["schemas"]["dto.AssetOCRResultDTO"];
            original_filename?: string;
            owner_id?: number;
            rating?: number;
            species_predictions?: components["schemas"]["dbtypes.SpeciesPredictionMeta"][];
            specific_metadata?: components["schemas"]["dbtypes.PhotoSpecificMetadata"] | components["schemas"]["dbtypes.VideoSpecificMetadata"] | components["schemas"]["dbtypes.AudioSpecificMetadata"];
            stack?: components["schemas"]["dto.StackPreviewDTO"];
            status?: components["schemas"]["dto.AssetStatusDTO"];
            tags?: components["schemas"]["dto.AssetTagDTO"][];
            taken_time?: string;
            thumbnails?: components["schemas"]["dto.AssetThumbnailDTO"][];
            type?: string;
            upload_time?: string;
            width?: number;
        };
        "dto.AssetExifResponseDTO": {
            asset_id?: string;
            exif_raw?: Record<string, never>;
        };
        "dto.AssetFaceItemDTO": {
            age_group?: string;
            bounding_box?: Record<string, never>;
            cluster_id?: number;
            cluster_name?: string;
            confidence?: number;
            ethnicity?: string;
            expression?: string;
            face_id?: string;
            gender?: string;
            id?: number;
            is_primary?: boolean;
        };
        "dto.AssetFaceResultDTO": {
            created_at?: string;
            faces?: components["schemas"]["dto.AssetFaceItemDTO"][];
            model_id?: string;
            processing_time_ms?: number;
            total_faces?: number;
            updated_at?: string;
        };
        /** @description Unified filter options */
        "dto.AssetFilterDTO": {
            /** @example 123 */
            album_id?: number;
            /** @example Canon EOS R5 */
            camera_model?: string;
            date?: components["schemas"]["dto.DateRangeDTO"];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            event_id?: string;
            filename?: components["schemas"]["dto.FilenameFilterDTO"];
            /** @example inbox/2026/05 */
            folder_path?: string;
            /**
             * @description FolderRecursive controls whether FolderPath matches descendants (default true) or direct contents only.
             * @example true
             */
            folder_recursive?: boolean;
            /** @example EF 50mm f/1.8 */
            lens?: string;
            /**
             * @description LifecycleState selects Assets in one lifecycle state; omitted means
             *     active. The Trash lists "trashed" and the Missing view "missing".
             * @example active
             * @enum {string}
             */
            lifecycle_state?: "active" | "missing" | "trashed";
            /** @example true */
            liked?: boolean;
            location?: components["schemas"]["dto.LocationBBoxDTO"];
            media_item?: components["schemas"]["dto.MediaItemFilterDTO"];
            /** @example 123 */
            owner_id?: number;
            /** @example 42 */
            person_id?: number;
            /** @example 5 */
            rating?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            stack?: components["schemas"]["dto.StackFilterDTO"];
            /** @example document */
            tag_name?: string;
            tag_names?: string[];
            /** @example zeroshot */
            tag_source?: string;
            /**
             * @example PHOTO
             * @enum {string}
             */
            type?: "PHOTO" | "VIDEO" | "AUDIO";
            /**
             * @description Multiple asset types
             * @example [
             *       "PHOTO",
             *       "VIDEO"
             *     ]
             */
            types?: string[];
        };
        "dto.AssetImpactRepositoryDTO": {
            id?: string;
            name?: string;
        };
        "dto.AssetIndexingRebuildStatusDTO": {
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id?: string;
            /**
             * @example pending
             * @enum {string}
             */
            state?: "pending" | "completed" | "failed";
            /** @example attempts_exhausted */
            terminal_error?: string;
        };
        "dto.AssetIndexingStatsResponseDTO": {
            /** @example 2400 */
            photo_total?: number;
            /** @example 1 */
            reindex_jobs?: number;
            tasks?: components["schemas"]["dto.AssetIndexingTaskSetStatsDTO"];
            /** @example 120 */
            video_total?: number;
        };
        "dto.AssetIndexingTaskSetStatsDTO": {
            bioclip?: components["schemas"]["dto.AssetIndexingTaskStatsDTO"];
            face?: components["schemas"]["dto.AssetIndexingTaskStatsDTO"];
            ocr?: components["schemas"]["dto.AssetIndexingTaskStatsDTO"];
            semantic?: components["schemas"]["dto.AssetIndexingTaskStatsDTO"];
            video_semantic?: components["schemas"]["dto.AssetIndexingTaskStatsDTO"];
        };
        "dto.AssetIndexingTaskStatsDTO": {
            /** @example 1200 */
            indexed_count?: number;
            /** @example 12 */
            queued_jobs?: number;
            /** @example 2400 */
            total_count?: number;
        };
        "dto.AssetLifecycleResultDTO": {
            assets?: number;
            bytes?: number;
            entries?: number;
            files?: number;
            renamed?: components["schemas"]["dto.AssetRestoredPathDTO"][];
        };
        "dto.AssetListResponseDTO": {
            assets?: components["schemas"]["dto.AssetDTO"][];
            /** @example 20 */
            limit?: number;
            /** @example 0 */
            offset?: number;
            /** @example 150 */
            total?: number;
        };
        "dto.AssetMapPointDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id?: string;
            /** @example 37.7749 */
            gps_latitude?: number;
            /** @example -122.4194 */
            gps_longitude?: number;
            /** @example IMG_1234.HEIC */
            original_filename?: string;
            /** @example 2026-02-09T08:30:00Z */
            taken_time?: string;
            /** @example 2026-02-10T12:00:00Z */
            upload_time?: string;
        };
        "dto.AssetMapPointListResponseDTO": {
            /** @example 1000 */
            limit?: number;
            /** @example 0 */
            offset?: number;
            points?: components["schemas"]["dto.AssetMapPointDTO"][];
            /** @example 1500 */
            total?: number;
        };
        "dto.AssetOCRResultDTO": {
            created_at?: string;
            model_id?: string;
            processing_time_ms?: number;
            text_items?: components["schemas"]["dto.AssetOCRTextItemDTO"][];
            total_count?: number;
            updated_at?: string;
        };
        "dto.AssetOCRTextItemDTO": {
            area_pixels?: number;
            bounding_box?: Record<string, never>;
            confidence?: number;
            id?: number;
            text_content?: string;
            text_length?: number;
        };
        "dto.AssetPurgeRequestDTO": {
            asset_ids?: string[];
            confirm: boolean;
            repository_id?: string;
        };
        "dto.AssetQueryRequestDTO": {
            filter?: components["schemas"]["dto.AssetFilterDTO"];
            pagination?: components["schemas"]["dto.PaginationDTO"];
            /**
             * @description Search keyword (optional)
             * @example sunset photo
             */
            query?: string;
            /**
             * @description "filename" (default) | "semantic"
             * @example filename
             * @enum {string}
             */
            search_type?: "filename" | "semantic";
            /**
             * @example date_captured
             * @enum {string}
             */
            sort_by?: "recently_added" | "date_captured";
            /**
             * @example collapsed
             * @enum {string}
             */
            stack_mode?: "collapsed" | "expanded";
            /** @example America/New_York */
            viewer_timezone?: string;
        };
        "dto.AssetRestoredPathDTO": {
            asset_id?: string;
            original_path?: string;
            restored_path?: string;
        };
        "dto.AssetRetentionAcceptedDTO": {
            /** @example 3 */
            entries?: number;
        };
        "dto.AssetSelectionDTO": {
            asset_ids: string[];
        };
        "dto.AssetSidecarResponseDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id?: string;
            /** @example true */
            exists?: boolean;
            sidecar?: components["schemas"]["dto.LumilioSidecarV1DTO"];
        };
        "dto.AssetStatusDTO": {
            /**
             * @example processing
             * @enum {string}
             */
            state?: "processing" | "completed" | "failed";
        };
        "dto.AssetTagDTO": {
            confidence?: number;
            /**
             * @description Source identifies who created the tag link, e.g. "manual" for
             *     user-added tags or "zeroshot" for AI-generated ones. Manual tags are
             *     the only ones the UI lets the user remove.
             */
            source?: string;
            tag_id?: number;
            tag_name?: string;
        };
        "dto.AssetTagsResponseDTO": {
            tags?: components["schemas"]["dto.AssetTagDTO"][];
        };
        "dto.AssetThumbnailDTO": {
            mime_type?: string;
            size?: string;
            thumbnail_id?: number;
        };
        "dto.AssetTrashHoldsDTO": {
            asset_ids?: string[];
            /** @example 3 */
            count?: number;
        };
        "dto.AssetTypesResponseDTO": {
            types?: components["schemas"]["dbtypes.AssetType"][];
        };
        "dto.AuthResponseDTO": {
            bootstrap_admin?: boolean;
            csrfToken?: string;
            expiresAt?: string;
            mfa_methods?: string[];
            mfa_token?: string;
            password_change_token?: string;
            requires_mfa?: boolean;
            requires_password_change?: boolean;
            token?: string;
            user?: components["schemas"]["dto.UserDTO"];
        };
        "dto.AutoDetectStacksResponseDTO": {
            repository_id?: string;
            stacks_created?: number;
        };
        "dto.BackupEntryDTO": {
            /** @example 1.2.3 */
            app_version?: string;
            created_at?: string;
            /** @example 20260711T020000.000000Z-library.sqlite3 */
            name?: string;
            restore_point?: boolean;
            /** @example 1048576 */
            size_bytes?: number;
            /** @example 3.50.4 */
            sqlite_version?: string;
        };
        "dto.BackupListDTO": {
            backups?: components["schemas"]["dto.BackupEntryDTO"][];
        };
        "dto.BackupSettingsDTO": {
            enabled?: boolean;
            /** @example 24 */
            interval_hours?: number;
            /** @example 14 */
            keep_last?: number;
        };
        "dto.BatchUploadResponseDTO": {
            results?: components["schemas"]["dto.BatchUploadResultDTO"][];
        };
        "dto.BatchUploadResultDTO": {
            content_hash?: string;
            file_name?: string;
            message?: string;
            problem?: components["schemas"]["api.ProblemReference"];
            receipt_id?: string;
            session_id?: string;
            size?: number;
            status?: string;
            success?: boolean;
        };
        "dto.BindRepositoryCloudSourceRequest": {
            credential_id: string;
            remote_scope?: {
                [key: string]: string;
            };
        };
        "dto.BrowseItemDTO": {
            /** @example 12500 */
            best_ts_ms?: number;
            /** @example media:550e8400-e29b-41d4-a716-446655440000 */
            id?: string;
            media_item?: components["schemas"]["dto.BrowseMediaItemDTO"];
            stack?: components["schemas"]["dto.BrowseStackDTO"];
            /**
             * @example media_item
             * @enum {string}
             */
            type?: "media_item" | "stack";
        };
        "dto.BrowseMediaItemDTO": {
            composition?: components["schemas"]["dto.MediaCompositionDTO"];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            media_item_id?: string;
            /**
             * @example photo
             * @enum {string}
             */
            media_kind?: "photo" | "video" | "audio";
            primary_asset?: components["schemas"]["dto.AssetDTO"];
            stack?: components["schemas"]["dto.StackPreviewDTO"];
        };
        "dto.BrowseStackDTO": {
            cover?: components["schemas"]["dto.BrowseMediaItemDTO"];
            matched_members?: components["schemas"]["dto.BrowseStackMemberDTO"][];
            members?: components["schemas"]["dto.BrowseStackMemberDTO"][];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            stack_id?: string;
            /**
             * @example burst
             * @enum {string}
             */
            stack_kind?: "burst" | "manual";
        };
        "dto.BrowseStackMemberDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            media_item_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440001 */
            primary_asset_id?: string;
        };
        "dto.BrowserCapabilitiesDTO": {
            /** @example http://192.168.1.20:6680 */
            current_origin?: string;
            /** @example true */
            insecure_transport?: boolean;
            /** @example false */
            passkey_available?: boolean;
            /** @enum {string} */
            passkey_unavailable_reason?: "disabled" | "secure_origin_required" | "domain_required" | "invalid_request_origin";
        };
        "dto.CSRFTokenDTO": {
            csrfToken?: string;
        };
        "dto.CapabilitiesResponseDTO": {
            llm?: components["schemas"]["dto.LLMCapabilitiesDTO"];
            ml?: components["schemas"]["dto.MLCapabilitiesDTO"];
        };
        "dto.ChangePasswordRequestDTO": {
            current_password: string;
            new_password: string;
        };
        "dto.ClassifierPreviewMatchDTO": {
            asset_id?: string;
            score?: number;
        };
        "dto.ClassifierPreviewRequestDTO": {
            limit?: number;
            negative_prompts?: string[];
            positive_prompts: string[];
            threshold?: number;
        };
        "dto.ClassifierPreviewResponseDTO": {
            count?: number;
            matches?: components["schemas"]["dto.ClassifierPreviewMatchDTO"][];
        };
        "dto.CloudAuthChallengeDTO": {
            /** @example cloudProvider.icloud.challenge.sms.description */
            description?: string;
            fields?: components["schemas"]["dto.CloudProviderFieldDTO"][];
            params?: {
                [key: string]: string;
            };
            /** @example cloudProvider.icloud.challenge.sms.title */
            title?: string;
            /** @example verification_code */
            type?: string;
        };
        "dto.CloudCredentialDTO": {
            created_at?: string;
            /** @example Personal cloud account */
            display_name?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id?: string;
            /** @example u***r@example.com */
            masked_identity?: string;
            /** @example 123 */
            owner_id?: number;
            /** @example icloud */
            provider?: string;
            /** @example cloudProvider.icloud.title */
            provider_title?: string;
            public_config?: {
                [key: string]: string;
            };
            /** @example connected */
            status?: string;
            updated_at?: string;
        };
        "dto.CloudImportRunDTO": {
            created_at?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            credential_id?: string;
            /** @example 80 */
            downloaded_count?: number;
            /** @example 5 */
            failed_count?: number;
            finished_at?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id?: string;
            /** @example 75 */
            imported_count?: number;
            /** @example 123 */
            owner_id?: number;
            problem?: components["schemas"]["api.ProblemReference"];
            /** @example icloud */
            provider?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example 40 */
            skipped_count?: number;
            started_at?: string;
            /** @example running */
            status?: string;
            /** @example 120 */
            total_seen?: number;
            updated_at?: string;
        };
        "dto.CloudProviderDTO": {
            challenge_fields?: components["schemas"]["dto.CloudProviderFieldDTO"][];
            /** @example cloudProvider.icloud.description */
            description?: string;
            form_fields?: components["schemas"]["dto.CloudProviderFieldDTO"][];
            /** @example icloud */
            id?: string;
            security_note?: string;
            /** @example enabled */
            status?: string;
            /** @example cloudProvider.icloud.title */
            title?: string;
        };
        "dto.CloudProviderFieldDTO": {
            /** @example username */
            autocomplete?: string;
            help_text?: string;
            /** @example cloudProvider.icloud.field.username */
            label?: string;
            /** @example username */
            name?: string;
            options?: components["schemas"]["dto.Option"][];
            /** @example you@example.com */
            placeholder?: string;
            /** @example true */
            required?: boolean;
            /** @example email */
            type?: string;
        };
        "dto.CompleteRequiredPasswordChangeRequestDTO": {
            new_password: string;
            password_change_token: string;
        };
        "dto.CreateAgentPinRequest": {
            layout?: components["schemas"]["dto.AgentPinLayoutDTO"];
            /** @enum {string} */
            mode?: "frozen" | "live";
            ref_id: string;
            thread_id: string;
            title?: string;
            /** @example cover_card */
            widget?: string;
        };
        "dto.CreateAlbumRequestDTO": {
            album_name: string;
            /** @enum {string} */
            album_type?: "default" | "bio";
            cover_asset_id?: string;
            description?: string;
        };
        "dto.CreateCloudCredentialRequest": {
            /** @example Personal cloud account */
            display_name?: string;
            inputs: {
                [key: string]: string;
            };
            /** @example icloud */
            provider: string;
        };
        "dto.CreateCloudCredentialResponse": {
            /** @example connected */
            auth_status?: string;
            challenge?: components["schemas"]["dto.CloudAuthChallengeDTO"];
            credential?: components["schemas"]["dto.CloudCredentialDTO"];
        };
        "dto.CreateHostActionRequestDTO": {
            /** @example 0 */
            expected_version?: number;
            /** @example 600 */
            expires_in_seconds?: number;
            /**
             * @example open_repository
             * @enum {string}
             */
            kind: "authorize_storage_location" | "open_repository" | "locate_storage_location" | "locate_repository";
            /** @example External Archive */
            name?: string;
            /** @example Open an existing photo repository */
            purpose?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example web-session-4d4d */
            session_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
        };
        "dto.CreateManualStackRequestDTO": {
            /**
             * @example [
             *       "550e8400-e29b-41d4-a716-446655440000",
             *       "550e8400-e29b-41d4-a716-446655440001"
             *     ]
             */
            asset_ids?: string[];
        };
        "dto.CreateRepositoryRequestDTO": {
            /**
             * @description AcknowledgedRisks lists every risk code the administrator acknowledged
             *     against AssessmentToken. All risks the assessment reported must appear.
             * @example [
             *       "removable_storage",
             *       "non_default_location"
             *     ]
             */
            acknowledged_risks?: string[];
            /**
             * @description AssessmentToken is the token returned by the create assessment (or by a
             *     storage/confirmation-required Problem) for this exact target. It is
             *     required whenever the target carries risks.
             * @example v1.0123456789abcdef
             */
            assessment_token?: string;
            /**
             * @description DirectoryName is the single direct-child folder segment below the selected
             *     Storage Location. It is required for regular repositories and omitted for
             *     the primary repository, whose folder is always "primary".
             * @example family-photos
             */
            directory_name?: string;
            /**
             * @description Name is the mutable repository display name and is independent of its
             *     stable on-disk folder.
             * @example Family Photos
             */
            name: string;
            /**
             * @example regular
             * @enum {string}
             */
            role?: "primary" | "regular";
            /**
             * @description StorageLocationID identifies a registered Storage Location. Empty selects the
             *     configured default location. Clients never submit an arbitrary root path.
             * @example 550e8400-e29b-41d4-a716-446655440000
             */
            storage_location_id?: string;
            /**
             * @example date
             * @enum {string}
             */
            storage_strategy?: "date" | "flat" | "cas";
        };
        "dto.CreateRepositoryResponseDTO": {
            /**
             * @description AcknowledgedRisks are the risk codes the administrator acknowledged for
             *     this placement; empty when the target carried none.
             * @example [
             *       "removable_storage"
             *     ]
             */
            acknowledged_risks?: string[];
            repository?: components["schemas"]["dto.RepositoryDTO"];
        };
        "dto.CreateShareLinkRequestDTO": {
            allow_download?: boolean;
            asset_ids?: string[];
            description?: string;
            /** @example 30 */
            expires_in_days?: number;
            include_originals?: boolean;
            /** @enum {string} */
            source_kind: "asset_snapshot" | "album" | "person" | "utility_query" | "pin";
            source_ref?: string;
            title: string;
        };
        "dto.CreateShareLinkResponseDTO": {
            allow_download?: boolean;
            asset_count?: number;
            created_at?: string;
            description?: string;
            expires_at?: string;
            include_originals?: boolean;
            last_viewed_at?: string;
            revoked_at?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            share_id?: string;
            /** @enum {string} */
            source_kind?: "asset_snapshot" | "album" | "person" | "utility_query" | "pin";
            source_ref?: string;
            /** @enum {string} */
            status?: "active" | "revoked";
            title?: string;
            /** @example 7yQhF3z9k2mN8pXeR5tVwL1sJ4bC6dA0 */
            token?: string;
            updated_at?: string;
            view_count?: number;
        };
        "dto.CreateUploadSessionRequestDTO": {
            client_fingerprint?: string;
            content_type?: string;
            filename: string;
            repository_id?: string;
            session_id?: string;
            total_chunks: number;
            total_size: number;
        };
        "dto.DateRangeDTO": {
            from?: string;
            to?: string;
        };
        "dto.DetachRepositoryResponseDTO": {
            /** @example true */
            files_preserved?: boolean;
            operation?: components["schemas"]["dto.LifecycleReceiptDTO"];
        };
        "dto.DetectDuplicatesRequestDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id: string;
        };
        "dto.DetectDuplicatesResponseDTO": {
            /** @example 18 */
            assets_affected?: number;
            /** @example 4 */
            exact_groups?: number;
            /** @example 2026-05-12T08:23:45Z */
            generated_at?: string;
            /** @example 7 */
            groups?: number;
            /** @example 1 */
            mixed_groups?: number;
            /** @example 2 */
            phash_groups?: number;
        };
        "dto.DisableTOTPRequestDTO": {
            security_token: string;
        };
        "dto.DownloadAssetsRequestDTO": {
            /**
             * @example [
             *       "550e8400-e29b-41d4-a716-446655440000",
             *       "550e8400-e29b-41d4-a716-446655440001"
             *     ]
             */
            asset_ids: string[];
        };
        "dto.DuplicateAssetDTO": {
            asset?: components["schemas"]["dto.AssetDTO"];
            /** @example 6291456 */
            file_size?: number;
            /**
             * @example keeper
             * @enum {string}
             */
            role?: "keeper" | "duplicate" | "candidate";
        };
        "dto.DuplicateEdgeDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id_a?: string;
            /** @example 660e8400-e29b-41d4-a716-446655440001 */
            asset_id_b?: string;
            /** @example 1 */
            confidence?: number;
            /** @example 0 */
            distance?: number;
            /**
             * @example exact
             * @enum {string}
             */
            method?: "exact" | "phash";
        };
        "dto.DuplicateGroupDTO": {
            /** @example 3 */
            asset_count?: number;
            assets?: components["schemas"]["dto.DuplicateAssetDTO"][];
            /** @example 2026-05-12T08:23:45Z */
            detected_at?: string;
            /** @example duplicates-v2 */
            detection_version?: string;
            edges?: components["schemas"]["dto.DuplicateEdgeDTO"][];
            /** @example 7c0a4220-1f15-4eb5-94e1-1f4b1d3e4f12 */
            group_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            keeper_asset_id?: string;
            /**
             * @example mixed
             * @enum {string}
             */
            method?: "exact" | "phash" | "mixed";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            recommended_keeper_asset_id?: string;
            /** @example 10485760 */
            recoverable_bytes?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example 2026-05-12T08:25:00Z */
            resolved_at?: string;
            /**
             * @example pending
             * @enum {string}
             */
            status?: "pending" | "merged" | "dismissed";
            /** @example 15728640 */
            total_size?: number;
        };
        "dto.DuplicateSummaryDTO": {
            /** @example 0 */
            dismissed_groups?: number;
            /** @example 2026-05-12T08:23:45Z */
            last_detected_at?: string;
            /** @example 2 */
            merged_groups?: number;
            /** @example 18 */
            pending_assets?: number;
            /** @example 7 */
            pending_groups?: number;
            /** @example 11 */
            recoverable_assets?: number;
            /** @example 68157440 */
            recoverable_bytes?: number;
        };
        "dto.EnableTOTPRequestDTO": {
            code: string;
            setup_token: string;
        };
        "dto.EventAddMembersRequestDTO": {
            asset_ids: string[];
        };
        "dto.EventAssetDTO": {
            asset_id?: string;
            media_item_id?: string;
            position?: number;
        };
        "dto.EventAssetsPageDTO": {
            assets?: components["schemas"]["dto.EventAssetDTO"][];
            next_cursor?: string;
            omitted_members?: number;
        };
        "dto.EventDetailDTO": {
            algorithm_version?: string;
            canonical_media_count?: number;
            cover_asset_id?: string;
            cover_media_item_id?: string;
            displayable_count?: number;
            end_at?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            event_id?: string;
            is_hidden?: boolean;
            media_count?: number;
            pending_rebuild?: boolean;
            projected_media_count?: number;
            redirected_from?: string;
            start_at?: number;
            timezone?: string;
            title_override?: string;
        };
        "dto.EventListPageDTO": {
            events?: components["schemas"]["dto.EventSummaryDTO"][];
            next_cursor?: string;
        };
        "dto.EventMergeRequestDTO": {
            event_ids: string[];
            survivor_event_id: string;
        };
        "dto.EventMutationResponseDTO": {
            event?: components["schemas"]["dto.EventSummaryDTO"];
            pending_rebuild?: boolean;
        };
        "dto.EventPatchRequestDTO": {
            clear_cover_override?: boolean;
            clear_title_override?: boolean;
            cover_media_item_id?: string;
            is_hidden?: boolean;
            title_override?: string;
        };
        "dto.EventRebuildAcceptedDTO": {
            owner_id?: number;
            requested_revision?: number;
            run_id?: string;
        };
        "dto.EventRebuildRequestDTO": {
            owner_id?: number;
        };
        "dto.EventRebuildStateRequestDTO": {
            owner_id?: number;
            paused?: boolean;
        };
        "dto.EventRebuildStatusDTO": {
            algorithm_version?: string;
            initialized?: boolean;
            last_error_code?: string;
            last_failure_run_id?: string;
            last_success_run_id?: string;
            paused?: boolean;
            pending?: boolean;
            pending_ranges?: number;
            published_revision?: number;
            queued_run_id?: string;
            revision?: number;
            running_run_id?: string;
            source_revision?: number;
        };
        "dto.EventRelationsResponseDTO": {
            complete?: boolean;
            relations?: components["schemas"]["event.ResourceRelation"][];
            source_version?: string;
        };
        "dto.EventShareRequestDTO": {
            allow_download?: boolean;
            description?: string;
            expires_in_days?: number;
            include_originals?: boolean;
            title: string;
        };
        "dto.EventSplitRequestDTO": {
            before_media_item_id: string;
        };
        "dto.EventSummaryDTO": {
            canonical_media_count?: number;
            cover_asset_id?: string;
            cover_media_item_id?: string;
            displayable_count?: number;
            end_at?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            event_id?: string;
            is_hidden?: boolean;
            media_count?: number;
            projected_media_count?: number;
            redirected_from?: string;
            start_at?: number;
            timezone?: string;
            title_override?: string;
        };
        "dto.FaceClusterRebuildResponseDTO": {
            algorithm?: string;
            candidate_faces?: number;
            clustered_faces?: number;
            clusters_created?: number;
            clusters_reused?: number;
            clusters_total?: number;
            duration_ms?: number;
            noise_faces?: number;
            repository_id?: string;
        };
        "dto.FeaturedAssetsResponseDTO": {
            assets?: components["schemas"]["dto.AssetDTO"][];
            /** @example 240 */
            candidate_count?: number;
            /** @example 8 */
            count?: number;
            /** @example 2026-02-10T12:00:00Z */
            generated_at_time?: string;
            /** @example 2026-02-10 */
            seed?: string;
            /** @example weighted_aes_v1 */
            strategy?: string;
        };
        "dto.FilenameFilterDTO": {
            /**
             * @example starts_with
             * @enum {string}
             */
            operator?: "contains" | "matches" | "starts_with" | "ends_with";
            /** @example IMG_ */
            value?: string;
        };
        "dto.FolderListResponseDTO": {
            folders?: components["schemas"]["dto.FolderSummaryDTO"][];
            parent_path?: string;
        };
        "dto.FolderSummaryDTO": {
            /** @example 128 */
            asset_count?: number;
            /** @example 0 */
            audio_count?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            cover_asset_id?: string;
            date_end?: string;
            date_start?: string;
            /** @example 3 */
            depth?: number;
            /** @example 05 */
            display_name?: string;
            /** @example inbox/2026/05 */
            folder_path?: string;
            /** @example 110 */
            photo_count?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example Primary Repository */
            repository_name?: string;
            /** @example 18 */
            video_count?: number;
        };
        "dto.GeocodingSettingsDTO": {
            /** @example en */
            language?: string;
            /** @example https://nominatim.openstreetmap.org/reverse */
            nominatim_endpoint?: string;
            /**
             * @example disabled
             * @enum {string}
             */
            provider?: "disabled" | "nominatim";
            /** @example Lumilio-Photos/1.0 */
            user_agent?: string;
        };
        "dto.GetAlbumResponseDTO": {
            album_id?: number;
            album_name?: string;
            album_type?: string;
            asset_count?: number;
            cover_asset_id?: string;
            created_at?: string;
            description?: string;
            display_cover_asset_id?: string;
            updated_at?: string;
            user_id?: number;
        };
        "dto.HostActionConflictDTO": {
            /**
             * @example [
             *       "add_separate"
             *     ]
             */
            allowed_resolutions?: string[];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /**
             * @example [
             *       "removable_storage"
             *     ]
             */
            risk_warnings?: string[];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
            /**
             * @example repository_identity
             * @enum {string}
             */
            type?: "repository_identity" | "storage_location_identity" | "storage_risk";
        };
        "dto.HostActionDTO": {
            /** @example web:user:1 */
            actor?: string;
            completed_at?: string;
            created_at?: string;
            expected_version?: number;
            expires_at?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id?: string;
            /** @example open_repository */
            kind?: string;
            /** @example External Archive */
            name?: string;
            problem?: components["schemas"]["api.ProblemReference"];
            /** @example Open an existing photo repository */
            purpose?: string;
            refusal?: components["schemas"]["dto.HostActionRefusalDTO"];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example web-host-action-4d4d */
            request_id?: string;
            result?: components["schemas"]["dto.HostActionResultDTO"];
            /**
             * @example pending
             * @enum {string}
             */
            status?: "pending" | "running" | "needs_decision" | "succeeded" | "failed" | "cancelled" | "expired";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
            updated_at?: string;
        };
        "dto.HostActionRefusalDTO": {
            /**
             * @example reconnect
             * @enum {string}
             */
            action?: "verify" | "rename" | "detach" | "reconnect";
            /**
             * @example [
             *       "default_configuration"
             *     ]
             */
            alternatives?: string[];
            /**
             * @example [
             *       "primary_protected"
             *     ]
             */
            blockers?: string[];
        };
        "dto.HostActionResultDTO": {
            conflict?: components["schemas"]["dto.HostActionConflictDTO"];
            /** @example External Archive */
            name?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
        };
        "dto.LLMCapabilitiesDTO": {
            agent_enabled?: boolean;
            /**
             * @example ready
             * @enum {string}
             */
            availability?: "disabled" | "not_configured" | "ready";
            configured?: boolean;
            /** @example gpt-4.1-mini */
            model_name?: string;
            /** @example openai */
            provider?: string;
        };
        "dto.LLMProviderDescriptorDTO": {
            api_key_required?: boolean;
            base_url_required?: boolean;
            /** @example openai */
            id?: string;
        };
        "dto.LLMSettingsDTO": {
            agent_enabled?: boolean;
            api_key_configured?: boolean;
            /** @example https://api.openai.com/v1 */
            base_url?: string;
            /** @example gpt-4.1-mini */
            model_name?: string;
            /** @example openai */
            provider?: string;
            supported_providers?: components["schemas"]["dto.LLMProviderDescriptorDTO"][];
        };
        "dto.LifecycleAuditEventDTO": {
            action?: string;
            actor?: string;
            actor_user_id?: number;
            confirmation_type?: string;
            details?: Record<string, never>;
            event_id?: string;
            failure_stage?: string;
            host_instance_id?: string;
            new_path?: string;
            occurred_at?: string;
            old_path?: string;
            operation_id?: string;
            request_id?: string;
            result?: string;
            source?: string;
            target_id?: string;
            target_type?: string;
        };
        "dto.LifecycleReceiptDTO": {
            /**
             * @example rename_repository
             * @enum {string}
             */
            kind?: "rename_repository" | "detach_repository";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            operation_id?: string;
            /** @example false */
            replayed?: boolean;
            /** @example 3f0c2d2e-8d6d-4e4e-9b3a-8d2c7b1d9f10 */
            request_id?: string;
            /**
             * @example completed
             * @enum {string}
             */
            status?: "completed";
        };
        "dto.ListAlbumsResponseDTO": {
            albums?: components["schemas"]["dto.GetAlbumResponseDTO"][];
            limit?: number;
            offset?: number;
            total?: number;
        };
        "dto.ListCloudCredentialsResponse": {
            credentials?: components["schemas"]["dto.CloudCredentialDTO"][];
        };
        "dto.ListCloudProvidersResponse": {
            providers?: components["schemas"]["dto.CloudProviderDTO"][];
        };
        "dto.ListDuplicateGroupsResponseDTO": {
            groups?: components["schemas"]["dto.DuplicateGroupDTO"][];
            /** @example 20 */
            limit?: number;
            /** @example 0 */
            offset?: number;
            /** @example 7 */
            total?: number;
        };
        "dto.ListLifecycleAuditEventsResponseDTO": {
            events?: components["schemas"]["dto.LifecycleAuditEventDTO"][];
        };
        "dto.ListPeopleResponseDTO": {
            limit?: number;
            offset?: number;
            people?: components["schemas"]["dto.PersonSummaryDTO"][];
            total?: number;
        };
        "dto.ListPersonFacesResponseDTO": {
            faces?: components["schemas"]["dto.PersonFaceDTO"][];
            limit?: number;
            offset?: number;
            total?: number;
        };
        "dto.ListRepositoryCandidatesResponseDTO": {
            candidates?: components["schemas"]["dto.RepositoryCandidateDTO"][];
        };
        "dto.ListShareLinksResponseDTO": {
            items?: components["schemas"]["dto.ShareLinkDTO"][];
        };
        "dto.ListUsersResponseDTO": {
            limit?: number;
            offset?: number;
            total?: number;
            users?: components["schemas"]["dto.ManagedUserDTO"][];
        };
        "dto.LocationBBoxDTO": {
            /** @example -122.3 */
            east?: number;
            /** @example 37.9 */
            north?: number;
            /** @example 37.7 */
            south?: number;
            /** @example -122.5 */
            west?: number;
        };
        "dto.LocationClusterDTO": {
            /** @example 37.7749 */
            centroid_latitude?: number;
            /** @example -122.4194 */
            centroid_longitude?: number;
            /** @example San Francisco */
            city?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            cluster_id?: string;
            /** @example United States */
            country?: string;
            /** @example resolved */
            geocode_status?: string;
            /** @example 2026-02-10T12:00:00Z */
            geocoded_at?: string;
            /** @example 9q8yyk8 */
            geohash?: string;
            /** @example San Francisco, California, United States */
            label?: string;
            /** @example 42 */
            photo_count?: number;
            /** @example 7 */
            precision?: number;
            /** @example nominatim */
            provider?: string;
            /** @example California */
            region?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
        };
        "dto.LocationClusterListResponseDTO": {
            clusters?: components["schemas"]["dto.LocationClusterDTO"][];
            /** @example 100 */
            limit?: number;
            /** @example 0 */
            offset?: number;
            /** @example 150 */
            total?: number;
        };
        "dto.LoginOptionsRequestDTO": {
            username: string;
        };
        "dto.LoginOptionsResponseDTO": {
            /** @example false */
            passkey?: boolean;
            /** @example true */
            password?: boolean;
        };
        "dto.LoginRequestDTO": {
            password: string;
            username: string;
        };
        "dto.LumenBackendStatusDTO": {
            consecutive_failures?: number;
            last_error_code?: string;
            /** @enum {string} */
            last_outcome?: "success" | "failed" | "timed_out" | "cancelled";
            last_scan_completed_at?: string;
            last_scan_started_at?: string;
            last_scan_succeeded_at?: string;
            matched_count?: number;
            next_scan_at?: string;
            rejected_count?: number;
            source?: string;
            /** @enum {string} */
            state?: "disabled" | "starting" | "healthy" | "degraded";
        };
        "dto.LumenNodeRuntimeDTO": {
            /** @enum {string} */
            compatibility?: "pending" | "compatible" | "incompatible";
            endpoint?: string;
            error_code?: string;
            id?: string;
            last_observed_at?: string;
            sources?: string[];
            tasks?: components["schemas"]["dto.LumenNodeTaskDTO"][];
            /** @enum {string} */
            transport?: "connecting" | "ready" | "unavailable";
            /** @description Version is the software the node reports about itself. */
            version?: string;
        };
        "dto.LumenNodeTaskDTO": {
            model?: string;
            /** @enum {string} */
            task?: "semantic_image_embed" | "semantic_text_embed" | "bioclip_classify" | "ocr" | "face_recognition";
        };
        "dto.LumenRuntimeCountsDTO": {
            active?: number;
            connecting?: number;
            discovered?: number;
            incompatible?: number;
            pending?: number;
            unavailable?: number;
        };
        "dto.LumenRuntimeDTO": {
            backends?: components["schemas"]["dto.LumenBackendStatusDTO"][];
            captured_at?: string;
            counts?: components["schemas"]["dto.LumenRuntimeCountsDTO"];
            /** @enum {string} */
            discovery_state?: "disabled" | "starting" | "healthy" | "degraded";
            nodes?: components["schemas"]["dto.LumenNodeRuntimeDTO"][];
        };
        "dto.LumilioSidecarSourceDTO": {
            /** @example 1048576 */
            file_size?: number;
            /** @example abcd1234567890 */
            hash?: string;
            /** @example 4000 */
            height?: number;
            /** @example image/jpeg */
            mime_type?: string;
            /** @example IMG_0001.jpg */
            original_filename?: string;
            /** @example inbox/2026/05/IMG_0001.jpg */
            storage_path?: string;
            /** @example 6000 */
            width?: number;
        };
        "dto.LumilioSidecarV1DTO": {
            adjustments?: components["schemas"]["dto.StudioEditAdjustmentsDTO"];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id?: string;
            canvas?: components["schemas"]["dto.StudioCanvasDTO"];
            layers?: components["schemas"]["dto.StudioLayerDTO"][];
            source?: components["schemas"]["dto.LumilioSidecarSourceDTO"];
            /** @example 2026-05-26T10:00:00Z */
            updated_at?: string;
            /** @example 1 */
            version?: number;
        };
        "dto.MFAStatusDTO": {
            available_methods?: string[];
            passkey_count?: number;
            recovery_codes_generated_at?: string;
            recovery_codes_remaining?: number;
            session?: components["schemas"]["dto.AuthResponseDTO"];
            totp_enabled?: boolean;
        };
        "dto.MLCapabilitiesDTO": {
            /** @example 1 */
            active_node_count?: number;
            /** @example 0 */
            connecting_node_count?: number;
            /** @example 2 */
            discovered_node_count?: number;
            /**
             * @example healthy
             * @enum {string}
             */
            discovery_state?: "disabled" | "starting" | "healthy" | "degraded";
            /** @example 0 */
            incompatible_node_count?: number;
            /** @example 1 */
            pending_node_count?: number;
            tasks?: components["schemas"]["dto.MLTaskSetDTO"];
            /** @example 0 */
            unavailable_node_count?: number;
        };
        "dto.MLSettingsDTO": {
            bioclip_enabled?: boolean;
            face_enabled?: boolean;
            ocr_enabled?: boolean;
            semantic_enabled?: boolean;
            /** @example 300 */
            video_long_threshold_seconds?: number;
            /** @example 8 */
            video_max_frames?: number;
            /** @example 0.4 */
            video_scene_threshold?: number;
            video_semantic_enabled?: boolean;
        };
        "dto.MLTaskCapabilityDTO": {
            available?: boolean;
            enabled?: boolean;
        };
        "dto.MLTaskSetDTO": {
            bioclip_classify?: components["schemas"]["dto.MLTaskCapabilityDTO"];
            face_recognition?: components["schemas"]["dto.MLTaskCapabilityDTO"];
            ocr?: components["schemas"]["dto.MLTaskCapabilityDTO"];
            semantic_image_embed?: components["schemas"]["dto.MLTaskCapabilityDTO"];
            semantic_text_embed?: components["schemas"]["dto.MLTaskCapabilityDTO"];
        };
        "dto.ManagedUserDTO": {
            album_count?: number;
            asset_count?: number;
            avatar_asset_id?: string;
            created_at?: string;
            display_name?: string;
            is_active?: boolean;
            last_login?: string;
            permissions?: string[];
            role?: string;
            updated_at?: string;
            user_id?: number;
            username?: string;
        };
        /**
         * @example jpeg_raw
         * @enum {string}
         */
        "dto.MediaComposition": "contains_raw" | "jpeg_raw" | "raw_unpaired" | "no_raw" | "live_photo" | "contains_raw" | "jpeg_raw" | "raw_unpaired" | "no_raw" | "live_photo";
        "dto.MediaCompositionDTO": {
            /** @example 2 */
            component_count?: number;
            /** @example false */
            has_edited?: boolean;
            /** @example true */
            has_jpeg?: boolean;
            /** @example false */
            has_live_motion?: boolean;
            /** @example true */
            has_raw?: boolean;
        };
        "dto.MediaItemByAssetResponseDTO": {
            asset_id?: string;
            media_item?: components["schemas"]["dto.MediaItemDTO"];
        };
        "dto.MediaItemComponentDTO": {
            asset_id?: string;
            position?: number;
            /** @enum {string} */
            relation?: "raw_original" | "jpeg_original" | "edited_version" | "alternative" | "live_photo_still" | "live_photo_video";
        };
        "dto.MediaItemDTO": {
            components?: components["schemas"]["dto.MediaItemComponentDTO"][];
            media_item_id?: string;
            /** @enum {string} */
            media_kind?: "photo" | "video" | "audio" | "live_photo";
            primary_asset_id?: string;
        };
        "dto.MediaItemFilterDTO": {
            composition?: components["schemas"]["dto.MediaComposition"];
        };
        "dto.MediaTokenDTO": {
            expires_at?: string;
            token?: string;
        };
        "dto.MergeDuplicateGroupRequestDTO": {
            /**
             * @example [
             *       "660e8400-e29b-41d4-a716-446655440001"
             *     ]
             */
            duplicate_asset_ids?: string[];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            keeper_asset_id: string;
            policy?: components["schemas"]["dto.MergeDuplicatePolicyDTO"];
        };
        "dto.MergeDuplicateGroupResponseDTO": {
            /** @example 7c0a4220-1f15-4eb5-94e1-1f4b1d3e4f12 */
            group_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            keeper_asset_id?: string;
            /**
             * @example [
             *       "660e8400-e29b-41d4-a716-446655440001"
             *     ]
             */
            merged_duplicates?: string[];
            /** @example 10485760 */
            recovered_bytes?: number;
        };
        "dto.MergeDuplicatePolicyDTO": {
            /** @example true */
            albums?: boolean;
            /** @example true */
            description?: boolean;
            /**
             * @description Faces re-parents face_items onto the keeper. Only applied for exact
             *     duplicate groups (the service enforces this constraint).
             * @example false
             */
            faces?: boolean;
            /** @example true */
            liked?: boolean;
            /** @example true */
            rating?: boolean;
            /** @example true */
            tags?: boolean;
        };
        "dto.MergePeopleRequestDTO": {
            source_person_ids: number[];
        };
        "dto.MessageResponseDTO": {
            /** @example Operation completed successfully */
            message?: string;
        };
        "dto.MoveFaceRequestDTO": {
            target_person_id: number;
        };
        "dto.MusicAlbumAssignmentRequestDTO": {
            /** Format: uuid */
            album_id?: string;
            revision?: number;
        };
        "dto.MusicAlbumCreateRequestDTO": {
            artist_names?: string[];
            /** Format: uuid */
            cover_asset_id?: string;
            edition?: string;
            release_date?: string;
            release_precision?: string;
            title: string;
        };
        "dto.MusicAlbumDTO": {
            /** Format: uuid */
            album_id?: string;
            artists?: components["schemas"]["dto.MusicCreditDTO"][];
            /** Format: uuid */
            cover_asset_id?: string;
            edition?: string;
            favorite?: boolean;
            owner_id?: number;
            release_date?: string;
            release_identifier?: string;
            /** @enum {string} */
            release_precision?: "unknown" | "year" | "month" | "day";
            revision?: number;
            title?: string;
            track_count?: number;
            tracks?: components["schemas"]["dto.MusicTrackDTO"][];
        };
        "dto.MusicAlbumPageDTO": {
            items?: components["schemas"]["dto.MusicAlbumDTO"][];
            limit?: number;
            offset?: number;
            total?: number;
        };
        "dto.MusicAlbumPatchRequestDTO": {
            artist_names?: string[];
            /** Format: uuid */
            cover_asset_id?: string;
            edition?: string;
            favorite?: boolean;
            release_date?: string;
            release_precision?: string;
            revision?: number;
            title?: string;
        };
        "dto.MusicArtistDTO": {
            album_count?: number;
            /** Format: uuid */
            artist_id?: string;
            display_name?: string;
            favorite?: boolean;
            owner_id?: number;
            revision?: number;
            track_count?: number;
        };
        "dto.MusicArtistPageDTO": {
            items?: components["schemas"]["dto.MusicArtistDTO"][];
            limit?: number;
            offset?: number;
            total?: number;
        };
        "dto.MusicArtistPatchRequestDTO": {
            display_name?: string;
            favorite?: boolean;
            revision?: number;
        };
        "dto.MusicCreditDTO": {
            /** Format: uuid */
            artist_id?: string;
            display_name?: string;
            position?: number;
            role?: string;
        };
        "dto.MusicDesignationRequestDTO": {
            /** @enum {string} */
            designation: "music" | "other";
            revision?: number;
        };
        "dto.MusicLyricsDTO": {
            content?: string;
            revision?: number;
        };
        "dto.MusicOverrideDTO": {
            field?: string;
            present?: boolean;
            value?: string;
        };
        "dto.MusicPlaybackEntryDTO": {
            available?: boolean;
            duration?: number;
            /** Format: uuid */
            entry_id?: string;
            mime_type?: string;
            saved_title?: string;
            sequence?: number;
            /** Format: uuid */
            source_entry_id?: string;
            track_album?: string;
            track_artist?: string;
            /** Format: uuid */
            track_id?: string;
            track_title?: string;
        };
        "dto.MusicPlaybackPageDTO": {
            items?: components["schemas"]["dto.MusicPlaybackEntryDTO"][];
            limit?: number;
            offset?: number;
            total?: number;
        };
        "dto.MusicPlaybackSessionDTO": {
            expires_at?: string;
            owner_id?: number;
            /** Format: uuid */
            session_id?: string;
            source_id?: string;
            source_kind?: string;
            source_revision?: number;
            status?: string;
            total_entries?: number;
        };
        "dto.MusicPlaybackSourceRequestDTO": {
            artist_id?: string;
            /** Format: uuid */
            id?: string;
            /** @enum {string} */
            kind: "query" | "album" | "playlist" | "liked";
            liked_only?: boolean;
            query?: string;
            /** @enum {string} */
            sort?: "title" | "artist" | "album" | "track";
        };
        "dto.MusicPlaylistCreateRequestDTO": {
            description?: string;
            title: string;
        };
        "dto.MusicPlaylistDTO": {
            cover_asset_id?: string;
            description?: string;
            entry_count?: number;
            owner_id?: number;
            /** Format: uuid */
            playlist_id?: string;
            revision?: number;
            title?: string;
        };
        "dto.MusicPlaylistEntriesResponseDTO": {
            items?: components["schemas"]["dto.MusicPlaylistEntryDTO"][];
            revision?: number;
        };
        "dto.MusicPlaylistEntryCreateRequestDTO": {
            idempotency_key?: string;
            revision?: number;
            saved_title?: string;
            /** Format: uuid */
            track_id: string;
        };
        "dto.MusicPlaylistEntryDTO": {
            available?: boolean;
            /** Format: uuid */
            entry_id?: string;
            idempotency_key?: string;
            /** Format: uuid */
            playlist_id?: string;
            position?: number;
            saved_title?: string;
            track?: components["schemas"]["dto.MusicTrackDTO"];
            /** Format: uuid */
            track_id?: string;
        };
        "dto.MusicPlaylistEntryPositionDTO": {
            /** Format: uuid */
            entry_id: string;
            position?: number;
        };
        "dto.MusicPlaylistPageDTO": {
            items?: components["schemas"]["dto.MusicPlaylistDTO"][];
            limit?: number;
            offset?: number;
            total?: number;
        };
        "dto.MusicPlaylistPatchRequestDTO": {
            description?: string;
            revision?: number;
            title: string;
        };
        "dto.MusicPlaylistReorderRequestDTO": {
            entries: components["schemas"]["dto.MusicPlaylistEntryPositionDTO"][];
            revision?: number;
        };
        "dto.MusicTrackDTO": {
            album_artist_name?: string;
            /** Format: uuid */
            album_id?: string;
            album_title?: string;
            artist_name?: string;
            artists?: components["schemas"]["dto.MusicCreditDTO"][];
            compilation?: boolean;
            /** @enum {string} */
            designation?: "music" | "other";
            disc_number?: number;
            disc_total?: number;
            duration?: number;
            edition?: string;
            extracted_source_revision?: number;
            genre?: string;
            /** @enum {string} */
            lifecycle_state?: "active" | "missing" | "trashed";
            liked?: boolean;
            mime_type?: string;
            original_filename?: string;
            overrides?: components["schemas"]["dto.MusicOverrideDTO"][];
            owner_id?: number;
            rating?: number;
            release_date?: string;
            release_identifier?: string;
            /** @enum {string} */
            release_precision?: "unknown" | "year" | "month" | "day";
            revision?: number;
            taken_at?: string;
            title?: string;
            /** Format: uuid */
            track_id?: string;
            track_number?: number;
            track_total?: number;
        };
        "dto.MusicTrackPageDTO": {
            items?: components["schemas"]["dto.MusicTrackDTO"][];
            limit?: number;
            offset?: number;
            total?: number;
        };
        "dto.MusicTrackPatchRequestDTO": {
            album_artist_name?: string;
            album_artist_names?: string[];
            /** Format: uuid */
            album_id?: string;
            album_title?: string;
            artist_name?: string;
            artist_names?: string[];
            compilation?: boolean;
            designation?: string;
            disc_number?: number;
            disc_total?: number;
            edition?: string;
            genre?: string;
            release_date?: string;
            release_precision?: string;
            revision?: number;
            title?: string;
            track_number?: number;
            track_total?: number;
        };
        "dto.NativeHostCapabilityDTO": {
            available?: boolean;
        };
        "dto.OpenRepositoryCandidateRequestDTO": {
            /**
             * @example [
             *       "mount_fingerprint_changed"
             *     ]
             */
            acknowledged_risks?: string[];
            /**
             * @description AssessmentToken and AcknowledgedRisks bind the administrator's risk
             *     acknowledgement to the open_repository assessment of this exact
             *     folder; without them a risky folder answers storage/confirmation-required.
             * @example v1.0123456789abcdef
             */
            assessment_token?: string;
            /**
             * @description DirectoryName is a portable direct-child folder segment below the
             *     configured default Storage Location, never an arbitrary host path.
             * @example family-archive
             */
            directory_name: string;
        };
        "dto.Option": {
            /** @example Global */
            label?: string;
            /** @example com */
            value?: string;
        };
        "dto.OptionsResponseDTO": {
            camera_models?: string[];
            lenses?: string[];
        };
        /** @description limit, offset */
        "dto.PaginationDTO": {
            /** @example 20 */
            limit?: number;
            /** @example 0 */
            offset?: number;
        };
        "dto.PasskeyCredentialSummaryDTO": {
            created_at?: string;
            label?: string;
            last_used_at?: string;
            passkey_id?: number;
            transports?: string[];
        };
        "dto.PasskeyDeleteRequestDTO": {
            security_token: string;
        };
        "dto.PasskeyEnrollmentResponseDTO": {
            credential?: components["schemas"]["dto.PasskeyCredentialSummaryDTO"];
            session?: components["schemas"]["dto.AuthResponseDTO"];
        };
        "dto.PasskeyEnrollmentVerifyRequestDTO": {
            challenge_token: string;
            credential: unknown;
            security_token: string;
        };
        "dto.PasskeyListResponseDTO": {
            credentials?: components["schemas"]["dto.PasskeyCredentialSummaryDTO"][];
            total?: number;
        };
        "dto.PasskeyMutationResponseDTO": {
            session?: components["schemas"]["dto.AuthResponseDTO"];
            status?: components["schemas"]["dto.MFAStatusDTO"];
        };
        "dto.PasskeyOptionsRequestDTO": {
            username?: string;
        };
        "dto.PasskeyOptionsResponseDTO": {
            challenge_token?: string;
            options?: unknown;
        };
        "dto.PasskeyVerifyRequestDTO": {
            challenge_token: string;
            credential: unknown;
        };
        "dto.PersonCorrectionResponseDTO": {
            person?: components["schemas"]["dto.PersonDetailDTO"];
        };
        "dto.PersonDetailDTO": {
            asset_count?: number;
            created_at?: string;
            /** @description HasCover reports whether GET /people/{id}/cover serves a face crop. */
            has_cover?: boolean;
            hidden_at?: string;
            is_confirmed?: boolean;
            is_hidden?: boolean;
            member_count?: number;
            name?: string;
            person_id?: number;
            representative_asset_id?: string;
            updated_at?: string;
        };
        "dto.PersonFaceDTO": {
            asset_id?: string;
            confidence?: number;
            face_id?: number;
            filename?: string;
            has_crop?: boolean;
            is_manual?: boolean;
            is_representative?: boolean;
            taken_time?: string;
            upload_time?: string;
        };
        "dto.PersonSummaryDTO": {
            asset_count?: number;
            created_at?: string;
            /** @description HasCover reports whether GET /people/{id}/cover serves a face crop. */
            has_cover?: boolean;
            hidden_at?: string;
            is_confirmed?: boolean;
            is_hidden?: boolean;
            member_count?: number;
            name?: string;
            person_id?: number;
            representative_asset_id?: string;
            updated_at?: string;
        };
        "dto.ProgressSummaryDTO": {
            active_sessions?: number;
            completed_files?: number;
            failed_sessions?: number;
            overall_progress?: number;
            total_sessions?: number;
        };
        "dto.PublicAssetDTO": {
            asset_id?: string;
            duration?: number;
            height?: number;
            taken_time?: string;
            /** @enum {string} */
            type?: "PHOTO" | "VIDEO" | "AUDIO";
            width?: number;
        };
        "dto.PublicShareAssetListRequestDTO": {
            /** @example 50 */
            limit?: number;
            /** @example 0 */
            offset?: number;
        };
        "dto.PublicShareAssetListResponseDTO": {
            items?: components["schemas"]["dto.PublicAssetDTO"][];
            limit?: number;
            offset?: number;
            total?: number;
        };
        "dto.PublicShareDownloadRequestDTO": {
            asset_ids?: string[];
        };
        "dto.PublicShareMetadataDTO": {
            allow_download?: boolean;
            asset_count?: number;
            created_at?: string;
            description?: string;
            expires_at?: string;
            /**
             * @description IncludeOriginals tells the viewer whether per-asset original downloads
             *     are available (GetPublicShareOriginal requires both this and
             *     AllowDownload); it is a policy flag, not sensitive.
             */
            include_originals?: boolean;
            title?: string;
        };
        "dto.QueryAssetsResponseDTO": {
            items?: components["schemas"]["dto.BrowseItemDTO"][];
            /** @example 20 */
            limit?: number;
            /** @example 0 */
            offset?: number;
            /**
             * @example collapsed
             * @enum {string}
             */
            stack_mode?: "collapsed" | "expanded";
            /** @example 213 */
            total_files?: number;
            /** @example 150 */
            total_media_items?: number;
            /** @example 120 */
            total_visible?: number;
        };
        "dto.RebuildAlbumBioClipResponseDTO": {
            /** @example BioCLIP processing queued successfully */
            message?: string;
            /** @example 12 */
            queued_assets?: number;
            /** @example queued */
            status?: string;
        };
        "dto.RebuildAssetIndexesRequestDTO": {
            /** @example 200 */
            limit?: number;
            /** @example true */
            missing_only?: boolean;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /**
             * @description ResetSemantic globally wipes all photo and video semantic vectors and
             *     rebuilds both lanes from scratch. Use after switching the embedding model
             *     (drop+refill) so no two models' vectors are mixed. Repository-scoped resets
             *     are rejected; the semantic task must be included.
             * @example false
             */
            reset_semantic?: boolean;
            /**
             * @example [
             *       "semantic",
             *       "ocr"
             *     ]
             */
            tasks?: string[];
        };
        "dto.RebuildAssetIndexesResponseDTO": {
            disabled_tasks?: string[];
            /** @example 200 */
            limit?: number;
            /** @example Index rebuild job queued successfully */
            message?: string;
            /** @example true */
            missing_only?: boolean;
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            requested_tasks?: string[];
            /** @example queued */
            status?: string;
        };
        "dto.RebuildLocationClustersRequestDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
        };
        "dto.RebuildLocationClustersResponseDTO": {
            /** @example Location cluster rebuild queued successfully */
            message?: string;
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example queued */
            status?: string;
        };
        "dto.ReconnectCloudCredentialRequest": {
            inputs?: {
                [key: string]: string;
            };
        };
        "dto.RecoveryCodesResponseDTO": {
            generated_at?: string;
            recovery_codes?: string[];
            session?: components["schemas"]["dto.AuthResponseDTO"];
            status?: components["schemas"]["dto.MFAStatusDTO"];
        };
        "dto.RegenerateRecoveryCodesRequestDTO": {
            security_token: string;
        };
        "dto.RegistrationStartRequestDTO": {
            password: string;
            username: string;
        };
        "dto.RemoveRepositoryRequestDTO": {
            /**
             * @description ConfirmationName must exactly match the current repository display name.
             * @example Family Photos
             */
            confirmation_name: string;
        };
        "dto.RenameRepositoryRequestDTO": {
            /** @example Family Archive */
            name: string;
        };
        "dto.RenameRepositoryResponseDTO": {
            operation?: components["schemas"]["dto.LifecycleReceiptDTO"];
            repository?: components["schemas"]["dto.RepositoryDTO"];
        };
        "dto.RepositoryActionBlockDTO": {
            /**
             * @example rename
             * @enum {string}
             */
            action?: "verify" | "rename" | "detach" | "reconnect";
            /**
             * @example [
             *       "default_configuration"
             *     ]
             */
            alternatives?: string[];
            /**
             * @example [
             *       "primary_protected"
             *     ]
             */
            blockers?: string[];
        };
        "dto.RepositoryCandidateDTO": {
            /**
             * @example [
             *       "update_location",
             *       "add_separate"
             *     ]
             */
            allowed_resolutions?: string[];
            available_bytes?: number;
            can_create?: boolean;
            can_open?: boolean;
            capacity_known?: boolean;
            /** @example existing_repository */
            classification?: string;
            /** @example family-archive */
            directory_name?: string;
            filesystem?: string;
            mount_point?: boolean;
            /** @example Family Archive */
            name?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            total_bytes?: number;
            writable?: boolean;
        };
        "dto.RepositoryCloudSourceDTO": {
            credential?: components["schemas"]["dto.CloudCredentialDTO"];
            enabled?: boolean;
            last_import_run_id?: string;
            latest_run?: components["schemas"]["dto.CloudImportRunDTO"];
            owner_id?: number;
            provider?: string;
            remote_scope?: {
                [key: string]: string;
            };
        };
        "dto.RepositoryCloudStatusDTO": {
            credential?: components["schemas"]["dto.CloudCredentialDTO"];
            /** @example true */
            enabled?: boolean;
            last_import_run_id?: string;
            latest_run?: components["schemas"]["dto.CloudImportRunDTO"];
            /** @example 123 */
            owner_id?: number;
            /** @example icloud */
            provider?: string;
            sources?: components["schemas"]["dto.RepositoryCloudSourceDTO"][];
        };
        "dto.RepositoryDTO": {
            /** @example idle */
            activity?: string;
            default_owner_id?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id?: string;
            /** @example false */
            is_primary?: boolean;
            local_settings?: components["schemas"]["dto.RepositoryLocalSettings"];
            /** @example Family Photos */
            name?: string;
            /** @example /data/storage/Family Photos */
            path?: string;
            /** @example active */
            reachability?: string;
            /** @example regular */
            role?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
            /** @example date */
            storage_strategy?: string;
        };
        "dto.RepositoryDefaultsDTO": {
            /** @example rename */
            duplicate_handling?: string;
            /** @example /data/storage */
            storage_location?: string;
            /** @example date */
            strategy?: string;
        };
        "dto.RepositoryLocalSettings": {
            /** @example uuid */
            handle_duplicate_filenames?: string;
        };
        "dto.RepositoryRecoveryDTO": {
            items?: components["schemas"]["dto.RepositoryRecoveryItemDTO"][];
            receipts?: components["schemas"]["dto.RepositoryRecoveryReceiptDTO"][];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            trash?: components["schemas"]["dto.RepositoryRecoveryTrashDTO"];
            unreadable_receipts?: string[];
        };
        "dto.RepositoryRecoveryItemDTO": {
            /** @description Actions are the explicit decisions available for this item. */
            actions?: ("export" | "delete")[];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id?: string;
            /**
             * @example staging
             * @enum {string}
             */
            class?: "trash" | "studio" | "asset_sidecars" | "staging" | "temp" | "logs" | "derived" | "unknown";
            /** @example no present file in the Repository has the record's content */
            detail?: string;
            /**
             * @description Disposition is what became of the item: preserved or moved bytes await
             *     a decision; reassociated is a Studio record attached to its proven
             *     Asset; ambiguous and unreadable records stay for review or export;
             *     deleted was removed explicitly.
             * @example moved
             * @enum {string}
             */
            disposition?: "preserved" | "moved" | "reassociated" | "ambiguous" | "unreadable" | "deleted";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id?: string;
            /** @example .lumilio/work/uploads/550e8400-e29b-41d4-a716-446655440000/upload.part */
            path?: string;
            /** @example true */
            present?: boolean;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            receipt_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            resolved_asset_id?: string;
            resolved_at?: string;
            /** @example 1048576 */
            size?: number;
        };
        "dto.RepositoryRecoveryReceiptDTO": {
            /** @example web:user:1 */
            actor?: string;
            /** @example 340 */
            asset_sidecar_files?: number;
            /** @example 12 */
            derived_files?: number;
            /**
             * @example open
             * @enum {string}
             */
            event?: "open" | "register_copy" | "adopt" | "startup";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id?: string;
            /** @example 0 */
            items_truncated?: number;
            /** @example 2 */
            log_files?: number;
            recorded_at?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            source_repository_id?: string;
            /** @example 4096 */
            trash_bytes?: number;
            /** @example 2 */
            trash_files?: number;
        };
        "dto.RepositoryRecoveryTrashDTO": {
            /** @example 6291456 */
            held_bytes?: number;
            /** @example 3 */
            held_count?: number;
        };
        "dto.RepositoryRemovalImpactDTO": {
            /** @example 0 */
            active_task_count?: number;
            /** @example 12 */
            album_count?: number;
            /** @example 1240 */
            asset_count?: number;
            /** @example 4294967296 */
            catalog_media_bytes?: number;
            /** @example 2 */
            cloud_import_count?: number;
            /** @example true */
            files_preserved?: boolean;
            /** @example 1048576 */
            private_state_bytes?: number;
            /** @example true */
            private_state_found?: boolean;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example Family Photos */
            repository_name?: string;
        };
        "dto.RepositoryScanQueuedDTO": {
            /** @example false */
            coalesced?: boolean;
            /** @example true */
            inserted?: boolean;
            /**
             * @description Mode is the scan trigger: manual, periodic, watcher, startup, or settle.
             * @example manual
             * @enum {string}
             */
            mode?: "manual" | "periodic" | "watcher" | "startup" | "settle";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            operation_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example queued */
            status?: string;
        };
        "dto.RepositoryScanRunDTO": {
            /** @example 524288 */
            bytes_hashed?: number;
            /** @example false */
            cancellation_requested?: boolean;
            /** @example 3 */
            changed?: number;
            created_at?: string;
            /** @example 0 */
            deferred?: number;
            /** @example 0 */
            errors?: number;
            finished_at?: string;
            /** @example 15 */
            hashed?: number;
            /** @example 1 */
            missing?: number;
            /**
             * @description Mode is the scan trigger: manual, periodic, watcher, startup, or settle.
             * @example manual
             * @enum {string}
             */
            mode?: "manual" | "periodic" | "watcher" | "startup" | "settle";
            /** @example 2 */
            moved?: number;
            /** @example 12 */
            new_entries?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            operation_id?: string;
            problem?: components["schemas"]["api.ProblemReference"];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example edwin */
            requested_by?: string;
            /** @example 0 */
            restored?: number;
            /**
             * @description ScopePath is the scanned subtree; empty means the whole repository.
             * @example
             */
            scope_path?: string;
            /** @example 1200 */
            seen?: number;
            started_at?: string;
            /**
             * @example completed
             * @enum {string}
             */
            status?: "queued" | "walking" | "sweeping" | "completed" | "offline" | "failed" | "cancelled";
        };
        "dto.RepositoryScanRunListDTO": {
            scans?: components["schemas"]["dto.RepositoryScanRunDTO"][];
        };
        "dto.ReprocessAssetRequestDTO": {
            /** @example false */
            force_full_retry?: boolean;
            /**
             * @example [
             *       "analyze",
             *       "derivatives",
             *       "enrich"
             *     ]
             */
            tasks?: string[];
        };
        "dto.ReprocessAssetResponseDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id?: string;
            /** @example Reprocessing request accepted */
            message?: string;
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id?: string;
            /** @example queued */
            status?: string;
        };
        "dto.ResetAccessResponseDTO": {
            cleared_passkeys?: boolean;
            cleared_totp?: boolean;
            temporary_password?: string;
        };
        "dto.ResolveHostActionRequestDTO": {
            /**
             * @example [
             *       "removable_storage"
             *     ]
             */
            acknowledged_risks?: string[];
            /**
             * @example add_separate
             * @enum {string}
             */
            resolution: "update_location" | "add_separate" | "confirm_risk";
        };
        "dto.ResolveRepositoryCandidateRequestDTO": {
            /**
             * @example [
             *       "mount_fingerprint_changed"
             *     ]
             */
            acknowledged_risks?: string[];
            /** @example v1.0123456789abcdef */
            assessment_token?: string;
            /** @example family-archive */
            directory_name: string;
            /**
             * @example update_location
             * @enum {string}
             */
            resolution: "update_location" | "add_separate";
        };
        "dto.RestoreOperationDTO": {
            /** @example 20260711T020000.000000Z-library.sqlite3 */
            backup_name?: string;
            completed_at?: string;
            /** @example d62cbbf3-f564-458b-86ca-0f6d10fcd8d4 */
            id?: string;
            problem?: components["schemas"]["api.ProblemReference"];
            requested_at?: string;
            restore_point?: string;
            /** @enum {string} */
            status?: "staged" | "restart_requested" | "installing" | "verifying" | "completed" | "rolling_back" | "rolled_back" | "failed";
            updated_at?: string;
        };
        "dto.RuntimeInfoDTO": {
            acme_certificate_expires_at?: string;
            /** @example photos.example.com */
            acme_certificate_hostname?: string;
            /** @example active */
            acme_certificate_status?: string;
            acme_last_managed_at?: string;
            /** @example production */
            environment?: string;
            /** @example none */
            hardware_accel?: string;
            /** @example info */
            log_level?: string;
            /** @example true */
            lumen_discovery_enabled?: boolean;
            /** @example true */
            passkey_enabled?: boolean;
            /** @example 300 */
            repository_scan_interval_seconds?: number;
            /** @example 0.0.0.0:6680 */
            server_listen?: string;
            /** @example /data/storage */
            storage_location?: string;
            /** @example off */
            tls_mode?: string;
        };
        "dto.SearchAssetsRequestDTO": {
            debug?: boolean;
            /**
             * @example auto
             * @enum {string}
             */
            enhancement_mode?: "auto" | "off" | "only";
            filter?: components["schemas"]["dto.AssetFilterDTO"];
            pagination?: components["schemas"]["dto.PaginationDTO"];
            /** @example red bird on branch */
            query?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            similar_to_asset_id?: string;
            /**
             * @example date_captured
             * @enum {string}
             */
            sort_by?: "recently_added" | "date_captured";
            /** @example 200 */
            top_results_limit?: number;
            /** @example America/New_York */
            viewer_timezone?: string;
        };
        "dto.SearchAssetsResponseDTO": {
            /** @example 20 */
            limit?: number;
            /** @example 0 */
            offset?: number;
            result_items?: components["schemas"]["dto.BrowseItemDTO"][];
            /** @example 150 */
            results_total_media_items?: number;
            /** @example 120 */
            results_total_visible?: number;
            top_items?: components["schemas"]["dto.BrowseItemDTO"][];
            top_results_meta?: components["schemas"]["dto.SearchTopResultsMetaDTO"];
        };
        "dto.SearchDebugContributionDTO": {
            rank?: number;
            raw_score?: number;
            rrf_score?: number;
            weight?: number;
        };
        "dto.SearchDebugItemDTO": {
            asset_id?: string;
            contributions?: {
                [key: string]: components["schemas"]["dto.SearchDebugContributionDTO"];
            };
            score?: number;
        };
        "dto.SearchSourceMetaDTO": {
            candidate_count?: number;
            duration_ms?: number;
            error?: string;
            type?: string;
            weight?: number;
        };
        "dto.SearchTopResultsMetaDTO": {
            candidate_count?: number;
            candidate_pool_size?: number;
            debug?: components["schemas"]["dto.SearchDebugItemDTO"][];
            degraded?: boolean;
            enabled?: boolean;
            /** @example runtime_unavailable */
            reason?: string;
            /**
             * @example [
             *       "embedding",
             *       "ocr",
             *       "place"
             *     ]
             */
            source_types?: string[];
            sources?: components["schemas"]["dto.SearchSourceMetaDTO"][];
        };
        "dto.SecurityVerificationRequestDTO": {
            code?: string;
            current_password: string;
            /** @enum {string} */
            method?: "totp" | "recovery_code";
            /** @enum {string} */
            purpose: "totp_setup" | "totp_disable" | "recovery_regenerate" | "passkey_mutation";
        };
        "dto.SecurityVerificationResponseDTO": {
            expires_at?: string;
            security_token?: string;
        };
        "dto.SessionProgressDTO": {
            bytes_done?: number;
            bytes_total?: number;
            completed_chunks?: number[];
            filename?: string;
            last_activity?: string;
            progress?: number;
            received_chunks?: number;
            session_id?: string;
            status?: string;
            total_chunks?: number;
        };
        "dto.SetPersonCoverRequestDTO": {
            face_id: number;
        };
        "dto.SetPersonHiddenRequestDTO": {
            hidden?: boolean;
        };
        "dto.SetupDefaultStorageDTO": {
            /** @example parse storage location marker: yaml: line 1 */
            detail?: string;
            /**
             * @example valid
             * @enum {string}
             */
            marker_state?: "valid" | "absent" | "permission_denied" | "unknown" | "corrupt" | "unsupported_version";
            /** @example /data/storage */
            path?: string;
            registered?: boolean;
            /**
             * @description State names the one condition that decides what setup can do here.
             * @example ready
             * @enum {string}
             */
            state?: "ready" | "offline" | "path_changed" | "marker_missing" | "marker_invalid" | "marker_unsupported" | "identity_mismatch" | "repository_marker" | "unregistered" | "unavailable";
        };
        "dto.SetupPrimaryExistingDTO": {
            created_at?: string;
            /** @example 1.0 */
            marker_version?: string;
            /** @example Primary Storage */
            name?: string;
            /**
             * @description RegisteredRole is set when the identity is already registered in this
             *     catalog; setup cannot adopt it then.
             * @example regular
             * @enum {string}
             */
            registered_role?: "primary" | "regular";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
        };
        "dto.SetupPrimaryRecoveryDTO": {
            /** @example 340 */
            asset_sidecar_files?: number;
            /** @example 12 */
            derived_files?: number;
            /** @example 2 */
            log_files?: number;
            /** @example 0 */
            receipts?: number;
            /** @example 2 */
            staging_files?: number;
            /** @example 1 */
            studio_records?: number;
            /** @example 4096 */
            trash_bytes?: number;
            /** @example 2 */
            trash_files?: number;
            /** @example 1 */
            unknown_files?: number;
        };
        "dto.SetupPrimaryRepositoryRequestDTO": {
            /**
             * @example [
             *       "removable_storage"
             *     ]
             */
            acknowledged_risks?: string[];
            /**
             * @description AssessmentToken and AcknowledgedRisks mirror CreateRepositoryRequestDTO;
             *     the token comes from the setup status assessment or a
             *     storage/confirmation-required Problem.
             * @example v1.0123456789abcdef
             */
            assessment_token?: string;
            /** @example Primary Repository */
            name: string;
            /**
             * @example date
             * @enum {string}
             */
            storage_strategy?: "date" | "flat" | "cas";
        };
        "dto.SetupPrimaryReviewDTO": {
            /**
             * @description Actions are the legal transitions; fresh_elsewhere is always listed
             *     before the Primary Repository exists.
             */
            actions?: ("create" | "adopt" | "fresh_elsewhere")[];
            assessment?: components["schemas"]["dto.StorageAssessmentDTO"];
            existing?: components["schemas"]["dto.SetupPrimaryExistingDTO"];
            /**
             * @description LayoutMissing lists the layout directories an adoption would add.
             * @example [
             *       ".lumilio"
             *     ]
             */
            layout_missing?: string[];
            recovery?: components["schemas"]["dto.SetupPrimaryRecoveryDTO"];
            /**
             * @example adoptable
             * @enum {string}
             */
            state?: "creatable" | "adoptable" | "layout_repairable" | "registered" | "nonempty_unmarked" | "marker_invalid" | "marker_unsupported" | "unavailable";
        };
        "dto.SetupPrimaryTargetDTO": {
            default_storage?: components["schemas"]["dto.SetupDefaultStorageDTO"];
            /**
             * @description NativeHost reports a Desktop host: a fresh Default Storage Location is
             *     chosen in Desktop Settings and applied; without it the operator edits
             *     storage.path in the manifest and restarts.
             */
            native_host?: boolean;
            repository_defaults?: components["schemas"]["dto.RepositoryDefaultsDTO"];
            setup_complete?: boolean;
            target?: components["schemas"]["dto.SetupPrimaryReviewDTO"];
        };
        "dto.SetupStatusDTO": {
            admin_initialized?: boolean;
            initialized?: boolean;
            /**
             * @description NextRegistrationRole is the role the next /auth/register will assign
             *     ("admin" while no admin exists yet, "user" afterwards). Folds the former
             *     /auth/bootstrap-status semantics into the unified setup status.
             */
            next_registration_role?: string;
            primary_repository_initialized?: boolean;
            /** @example storage_recovery_required */
            runtime_reason?: string;
            /**
             * @description RuntimeState is independent of bootstrap completion. An initialized
             *     instance can be degraded while its default Storage Location is offline.
             * @example active
             */
            runtime_state?: string;
        };
        "dto.ShareLinkDTO": {
            allow_download?: boolean;
            asset_count?: number;
            created_at?: string;
            description?: string;
            expires_at?: string;
            include_originals?: boolean;
            last_viewed_at?: string;
            revoked_at?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            share_id?: string;
            /** @enum {string} */
            source_kind?: "asset_snapshot" | "album" | "person" | "utility_query" | "pin";
            source_ref?: string;
            /** @enum {string} */
            status?: "active" | "revoked";
            title?: string;
            updated_at?: string;
            view_count?: number;
        };
        "dto.SpeciesReferenceResponseDTO": {
            /** @example Barasingha */
            common_name?: string;
            /** @example (c) Ramesh Shenai Jr., some rights reserved (CC BY), uploaded by Ramesh Shenai Jr. */
            image_attribution?: string;
            /** @example cc-by */
            image_license?: string;
            /** @example https://www.inaturalist.org/photos/231650420 */
            image_source_url?: string;
            /** @example https://inaturalist-open-data.s3.amazonaws.com/photos/231650420/large.jpeg */
            image_url?: string;
            /** @example inaturalist */
            provider?: string;
            /** @example Rucervus duvaucelii */
            query?: string;
            /** @example https://www.inaturalist.org/taxa/75046 */
            reference_url?: string;
            /** @example Rucervus duvaucelii */
            scientific_name?: string;
            /** @example 75046 */
            taxon_id?: number;
            /** @example The barasingha, also called swamp deer, is a deer species distributed in the Indian subcontinent. */
            wikipedia_summary?: string;
            /** @example https://en.wikipedia.org/wiki/Rucervus_duvaucelii */
            wikipedia_url?: string;
        };
        "dto.StackByAssetResponseDTO": {
            asset_id?: string;
            stack?: components["schemas"]["dto.StackDTO"];
        };
        "dto.StackDTO": {
            /** @example 3 */
            member_count?: number;
            members?: components["schemas"]["dto.StackMemberDTO"][];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            stack_id?: string;
            /**
             * @example burst
             * @enum {string}
             */
            stack_kind?: "burst" | "manual";
        };
        "dto.StackFilterDTO": {
            kinds?: ("burst" | "manual")[];
            membership?: components["schemas"]["dto.StackMembership"];
        };
        "dto.StackMemberDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440001 */
            media_item_id?: string;
            /** @example 0 */
            position?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440002 */
            primary_asset_id?: string;
        };
        /**
         * @example stacked
         * @enum {string}
         */
        "dto.StackMembership": "stacked" | "unstacked" | "stacked" | "unstacked";
        /** @description Stack fields (populated when stack mode is enabled) */
        "dto.StackPreviewDTO": {
            /**
             * @description Whether this asset is the cover of its stack
             * @example true
             */
            stack_cover?: boolean;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            stack_id?: string;
            /**
             * @example burst
             * @enum {string}
             */
            stack_kind?: "burst" | "manual";
            /**
             * @description Number of members in the stack
             * @example 3
             */
            stack_size?: number;
        };
        "dto.StartCloudImportResponse": {
            run?: components["schemas"]["dto.CloudImportRunDTO"];
        };
        "dto.StartRepositoryCloudImportRequest": {
            credential_id?: string;
        };
        "dto.StorageAssessmentDTO": {
            /**
             * @description CanCreate reports whether the target is reviewable for creation: an
             *     absent or empty target with no Repository marker on supported storage.
             */
            can_create?: boolean;
            /** @example family-photos */
            directory_name?: string;
            /**
             * @description ExistingRepositoryID is the identity of a valid .lumiliorepo already at the target, if any.
             * @example 550e8400-e29b-41d4-a716-446655440000
             */
            existing_repository_id?: string;
            /**
             * @example create_repository
             * @enum {string}
             */
            intent?: "create_repository" | "setup_primary" | "open_repository";
            /**
             * @description MarkerState is the typed reading of the target's Repository marker.
             * @example absent
             * @enum {string}
             */
            marker_state?: "valid" | "absent" | "permission_denied" | "unknown" | "corrupt" | "unsupported_version";
            /** @example storage/unsupported-filesystem */
            problem?: string;
            /**
             * @description Risks are the acknowledgements the create command will require.
             * @example [
             *       "removable_storage",
             *       "non_default_location"
             *     ]
             */
            risks?: string[];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
            /**
             * @example external
             * @enum {string}
             */
            storage_location_kind?: "default" | "external";
            /**
             * @description Support is supported, unsupported, or unknown; Problem names the typed
             *     refusal when Support is not supported or the target needs materialization.
             * @example supported
             * @enum {string}
             */
            support?: "supported" | "unsupported" | "unknown";
            /** @example v1.0123456789abcdef */
            token?: string;
        };
        "dto.StorageAssessmentRequestDTO": {
            /**
             * @description DirectoryName is the direct-child folder for create_repository and open_repository; ignored for setup_primary.
             * @example family-photos
             */
            directory_name?: string;
            /**
             * @description Intent is the command the review is for: create_repository and
             *     setup_primary review a create target, open_repository an existing
             *     direct child of the Default Storage Location (the candidate journeys).
             * @example create_repository
             * @enum {string}
             */
            intent: "create_repository" | "setup_primary" | "open_repository";
            /**
             * @description StorageLocationID identifies a registered Storage Location. Empty selects
             *     the configured default; setup_primary and open_repository always use the default.
             * @example 550e8400-e29b-41d4-a716-446655440000
             */
            storage_location_id?: string;
        };
        "dto.StorageCapacityGroupDTO": {
            /** @example 500000000000 */
            available_bytes?: number;
            /** @example true */
            capacity_known?: boolean;
            /** @example true */
            grouping_known?: boolean;
            /** @example 0 */
            id?: string;
            /** @example 1000000000000 */
            total_bytes?: number;
        };
        "dto.StorageDiagnosticDTO": {
            available_bytes?: number;
            canonical_path?: string;
            capacity_known?: boolean;
            case_behavior_known?: boolean;
            case_sensitive?: boolean;
            cloud_sync_provider?: string;
            device?: string;
            effective_gid?: string;
            effective_uid?: string;
            filesystem?: string;
            inode?: number;
            /**
             * @example default
             * @enum {string}
             */
            kind?: "default" | "external";
            last_coordination?: string;
            lock_holder?: string;
            marker_uuid?: string;
            mount_fingerprint?: string;
            mount_fingerprint_changed?: boolean;
            mount_id?: string;
            mount_source?: string;
            name?: string;
            network_filesystem?: boolean;
            parent_target_id?: string;
            path?: string;
            reachability?: string;
            registered_mount_fingerprint?: string;
            removable_likely?: boolean;
            /**
             * @example primary
             * @enum {string}
             */
            role?: "primary" | "regular";
            safety_margin_bytes?: number;
            target_id?: string;
            target_type?: string;
            total_bytes?: number;
            writable?: boolean;
            writable_budget_bytes?: number;
        };
        "dto.StorageDiagnosticsResponseDTO": {
            generated_at?: string;
            items?: components["schemas"]["dto.StorageDiagnosticDTO"][];
        };
        "dto.StorageLocationRemovalImpactDTO": {
            /** @example 0 */
            active_operation_count?: number;
            /** @example registered_repositories */
            blocking_reason?: string;
            can_remove?: boolean;
            /** @example true */
            files_preserved?: boolean;
            /**
             * @example external
             * @enum {string}
             */
            kind?: "default" | "external";
            /** @example 0 */
            repository_count?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
            /** @example External Archive */
            storage_location_name?: string;
        };
        "dto.StorageLocationViewDTO": {
            /**
             * @description Actions are the Location commands the policy admits on the current
             *     facts (reconnect needs a positively unavailable original; detach needs
             *     an empty external Location); UnavailableActions explain the withheld
             *     ones with the shared blocker vocabulary. Menus render from these and
             *     never invent a protected action.
             * @example [
             *       "reconnect"
             *     ]
             */
            actions?: ("reconnect" | "detach")[];
            /** @example registered_repositories */
            blocking_reason?: string;
            can_remove?: boolean;
            /** @example true */
            files_preserved?: boolean;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id?: string;
            /**
             * @example default
             * @enum {string}
             */
            kind?: "default" | "external";
            /** @example Default Storage */
            name?: string;
            /** @example 2 */
            repository_count?: number;
            unavailable_actions?: components["schemas"]["dto.RepositoryActionBlockDTO"][];
        };
        "dto.StorageRepositoryVerificationSummaryDTO": {
            /** @example manual */
            mode?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            operation_id?: string;
            /** @example completed */
            status?: string;
        };
        "dto.StorageRepositoryViewDTO": {
            /**
             * @description Actions are the row commands the role-aware policy admits on the
             *     current facts; UnavailableActions explain the withheld ones. Menus
             *     render from these and never invent a protected action.
             * @example [
             *       "verify",
             *       "rename",
             *       "detach"
             *     ]
             */
            actions?: ("verify" | "rename" | "detach" | "reconnect")[];
            /** @example idle */
            activity?: string;
            /** @example 1240 */
            asset_count?: number;
            /** @example 0 */
            capacity_group_id?: string;
            /** @example ext4 */
            filesystem?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id?: string;
            missing_count?: number;
            /**
             * @description MountPath is the directory where the backing filesystem is mounted on
             *     the host running the Server: "/", "/Volumes/Backup", "/volume1", or a
             *     Windows drive root such as "C:". It names the storage an operator
             *     recognizes. It is raw host data and is never localized by the Server.
             *     Empty when the mount could not be resolved.
             * @example /data/storage
             */
            mount_path?: string;
            /** @example Family Photos */
            name?: string;
            /** @example active */
            reachability?: string;
            recovery_item_count?: number;
            /**
             * @example regular
             * @enum {string}
             */
            role?: "primary" | "regular";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
            trash_bytes?: number;
            trash_count?: number;
            /**
             * @description TrashHeldCount is how many trashed files are inherited and held out of
             *     automatic expiry; RecoveryItemCount is how many preserved private files
             *     still await a decision in the Repository's recovery inventory.
             */
            trash_held_count?: number;
            unavailable_actions?: components["schemas"]["dto.RepositoryActionBlockDTO"][];
            verification?: components["schemas"]["dto.StorageRepositoryVerificationSummaryDTO"];
            write_policy?: components["schemas"]["dto.StorageRepositoryWritePolicyDTO"];
        };
        "dto.StorageRepositoryWritePolicyDTO": {
            /** @example idle */
            activity?: string;
            /** @example manual */
            pause_reason?: string;
        };
        "dto.StorageSupportBundleDTO": {
            audit_events?: components["schemas"]["dto.LifecycleAuditEventDTO"][];
            diagnostics?: components["schemas"]["dto.StorageDiagnosticDTO"][];
            generated_at?: string;
            paths_redacted?: boolean;
        };
        "dto.StorageTargetDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id?: string;
            /** @example Family Photos */
            name?: string;
            read?: components["schemas"]["dto.AdmissionDecisionDTO"];
            /**
             * @example regular
             * @enum {string}
             */
            role?: "primary" | "regular";
            upload?: components["schemas"]["dto.AdmissionDecisionDTO"];
        };
        "dto.StorageTargetsResponseDTO": {
            targets?: components["schemas"]["dto.StorageTargetDTO"][];
        };
        "dto.StorageViewResponseDTO": {
            capacity_groups?: components["schemas"]["dto.StorageCapacityGroupDTO"][];
            observed_at?: string;
            repositories?: components["schemas"]["dto.StorageRepositoryViewDTO"][];
            storage_locations?: components["schemas"]["dto.StorageLocationViewDTO"][];
        };
        "dto.StudioCanvasBackgroundDTO": {
            /** @example 180 */
            angle?: number;
            /** @example 0.06 */
            blur?: number;
            /** @example -0.16 */
            brightness?: number;
            /** @example #ffffff */
            color?: string;
            /** @example #ffffff */
            from?: string;
            /** @example solid */
            kind?: string;
            /** @example 1.12 */
            overscan?: number;
            /** @example #d4d4d4 */
            to?: string;
        };
        "dto.StudioCanvasDTO": {
            background?: components["schemas"]["dto.StudioCanvasBackgroundDTO"];
            /** @example 0 */
            innerRadius?: number;
            /** @example 0 */
            outerRadius?: number;
            pad?: components["schemas"]["dto.StudioCanvasPadDTO"];
            scrim?: components["schemas"]["dto.StudioCanvasScrimDTO"];
            /** @example 0 */
            vignette?: number;
        };
        "dto.StudioCanvasPadDTO": {
            /** @example 0.18 */
            bottom?: number;
            /** @example 0 */
            left?: number;
            /** @example 0 */
            right?: number;
            /** @example 0 */
            top?: number;
        };
        "dto.StudioCanvasScrimDTO": {
            /** @example bottom */
            edge?: string;
            /** @example rgba(0,0,0,0) */
            from?: string;
            /** @example 0.32 */
            height?: number;
            /** @example rgba(0,0,0,0.5) */
            to?: string;
        };
        "dto.StudioEditAdjustmentsDTO": {
            /** @example 0 */
            blacks?: number;
            /** @example 0 */
            clarity?: number;
            /** @example 0 */
            contrast?: number;
            crop?: components["schemas"]["dto.StudioEditCropDTO"];
            /** @example 0 */
            exposure?: number;
            /** @example false */
            flipHorizontal?: boolean;
            /** @example false */
            flipVertical?: boolean;
            /** @example 0 */
            highlights?: number;
            /** @example 0 */
            noiseReduction?: number;
            /** @example 0 */
            rotation?: number;
            /** @example 0 */
            saturation?: number;
            /** @example 0 */
            shadows?: number;
            /** @example 0 */
            sharpness?: number;
            /** @example 0 */
            temperature?: number;
            /** @example 0 */
            tint?: number;
            /** @example 0 */
            vibrance?: number;
            /** @example 0 */
            whites?: number;
        };
        "dto.StudioEditCropDTO": {
            /** @example 800 */
            height?: number;
            /** @example 1000 */
            width?: number;
            /** @example 0 */
            x?: number;
            /** @example 0 */
            y?: number;
        };
        "dto.StudioLayerDTO": {
            /** @example center */
            align?: string;
            background?: components["schemas"]["dto.StudioTextBackgroundDTO"];
            /**
             * @description Logo layers.
             * @example fujifilm
             */
            brand?: string;
            /** @example #1a1a1a */
            color?: string;
            fill?: components["schemas"]["dto.StudioLayerFillDTO"];
            font?: components["schemas"]["dto.StudioTextFontDTO"];
            /** @example true */
            fromTemplate?: boolean;
            /** @example text-lz4k2p-1 */
            id?: string;
            /** @example 1 */
            opacity?: number;
            /** @example 0 */
            rotation?: number;
            shadow?: components["schemas"]["dto.StudioLayerShadowDTO"];
            /** @example 0.12 */
            size?: number;
            /** @example false */
            strikethrough?: boolean;
            stroke?: components["schemas"]["dto.StudioTextStrokeDTO"];
            /**
             * @description Text layers.
             * @example X-T5
             */
            text?: string;
            /** @example none */
            textCase?: string;
            /** @example text */
            type?: string;
            /** @example false */
            underline?: boolean;
            /** @example wordmark */
            variant?: string;
            /** @example 0.5 */
            x?: number;
            /** @example 0.9 */
            y?: number;
        };
        "dto.StudioLayerFillDTO": {
            /** @example 90 */
            angle?: number;
            /** @example #ffffff */
            color?: string;
            /** @example #ffffff */
            from?: string;
            /** @example 1 */
            fromOpacity?: number;
            /** @example solid */
            kind?: string;
            /** @example 1 */
            opacity?: number;
            /** @example #d2a05a */
            to?: string;
            /** @example 1 */
            toOpacity?: number;
        };
        "dto.StudioLayerShadowDTO": {
            /** @example 0.006 */
            blur?: number;
            /** @example #000000 */
            color?: string;
            /** @example 0 */
            offsetX?: number;
            /** @example 0.003 */
            offsetY?: number;
            /** @example 0.6 */
            opacity?: number;
        };
        "dto.StudioTextBackgroundDTO": {
            fill?: components["schemas"]["dto.StudioLayerFillDTO"];
            padding?: components["schemas"]["dto.StudioTextBackgroundPaddingDTO"];
        };
        "dto.StudioTextBackgroundPaddingDTO": {
            /** @example 0.15 */
            bottom?: number;
            /** @example 0.25 */
            left?: number;
            /** @example 0.25 */
            right?: number;
            /** @example 0.15 */
            top?: number;
        };
        "dto.StudioTextFontDTO": {
            /** @example Plus Jakarta Sans */
            family?: string;
            /** @example false */
            italic?: boolean;
            /** @example 1.2 */
            lineHeight?: number;
            /** @example 0.06 */
            size?: number;
            /** @example 0 */
            tracking?: number;
            /** @example 400 */
            weight?: number;
        };
        "dto.StudioTextStrokeDTO": {
            /** @example #000000 */
            color?: string;
            /** @example 0.002 */
            width?: number;
        };
        "dto.SystemSettingsDTO": {
            backup?: components["schemas"]["dto.BackupSettingsDTO"];
            geocoding?: components["schemas"]["dto.GeocodingSettingsDTO"];
            llm?: components["schemas"]["dto.LLMSettingsDTO"];
            ml?: components["schemas"]["dto.MLSettingsDTO"];
            updated_at?: string;
            updated_by?: number;
        };
        "dto.TOTPSetupRequestDTO": {
            security_token: string;
        };
        "dto.TOTPSetupResponseDTO": {
            account_name?: string;
            expires_at?: string;
            issuer?: string;
            otpauth_uri?: string;
            secret?: string;
            setup_token?: string;
        };
        "dto.TagDTO": {
            category?: string;
            tag_id?: number;
            tag_name?: string;
        };
        "dto.TagListResponseDTO": {
            tags?: components["schemas"]["dto.TagDTO"][];
        };
        "dto.TagSummaryDTO": {
            /** @example 37 */
            asset_count?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            cover_asset_id?: string;
            last_used_at?: string;
            /** @example manual */
            source?: string;
            /** @example 42 */
            tag_id?: number;
            /** @example document */
            tag_name?: string;
        };
        "dto.TagSummaryListResponseDTO": {
            tags?: components["schemas"]["dto.TagSummaryDTO"][];
        };
        "dto.UpdateAgentPinLayoutRequest": {
            layouts: components["schemas"]["dto.AgentPinLayoutItemDTO"][];
        };
        "dto.UpdateAgentPinRequest": {
            /** @example Kyoto 2025 */
            title?: string;
            /** @example number_card */
            widget?: string;
        };
        "dto.UpdateAlbumRequestDTO": {
            album_name?: string;
            /** @enum {string} */
            album_type?: "default" | "bio";
            cover_asset_id?: string;
            description?: string;
        };
        "dto.UpdateAssetPositionRequestDTO": {
            position: number;
        };
        "dto.UpdateAssetRequestDTO": {
            specific_metadata?: components["schemas"]["dbtypes.PhotoSpecificMetadata"] | components["schemas"]["dbtypes.VideoSpecificMetadata"] | components["schemas"]["dbtypes.AudioSpecificMetadata"];
        };
        "dto.UpdateBackupSettingsDTO": {
            enabled?: boolean;
            interval_hours?: number;
            keep_last?: number;
        };
        "dto.UpdateDescriptionRequestDTO": {
            /** @example A beautiful sunset photo */
            description?: string;
        };
        "dto.UpdateGeocodingSettingsDTO": {
            language?: string;
            nominatim_endpoint?: string;
            /** @enum {string} */
            provider?: "disabled" | "nominatim";
            user_agent?: string;
        };
        "dto.UpdateLLMSettingsDTO": {
            agent_enabled?: boolean;
            api_key?: string;
            base_url?: string;
            model_name?: string;
            provider?: string;
        };
        "dto.UpdateLikeRequestDTO": {
            /** @example true */
            liked?: boolean;
        };
        "dto.UpdateMLSettingsDTO": {
            bioclip_enabled?: boolean;
            face_enabled?: boolean;
            ocr_enabled?: boolean;
            semantic_enabled?: boolean;
            video_long_threshold_seconds?: number;
            video_max_frames?: number;
            video_scene_threshold?: number;
            video_semantic_enabled?: boolean;
        };
        "dto.UpdateOwnProfileRequestDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            avatar_asset_id?: string;
            /** @example Alex Chen */
            display_name?: string;
        };
        "dto.UpdatePersonRequestDTO": {
            name: string;
        };
        "dto.UpdateRatingAndLikeRequestDTO": {
            /** @example true */
            liked?: boolean;
            /** @example 5 */
            rating?: number;
        };
        "dto.UpdateRatingRequestDTO": {
            /** @example 5 */
            rating?: number;
        };
        "dto.UpdateShareLinkRequestDTO": {
            allow_download?: boolean;
            description?: string;
            /** @example 30 */
            extend_days?: number;
            include_originals?: boolean;
            title?: string;
        };
        "dto.UpdateSystemSettingsDTO": {
            backup?: components["schemas"]["dto.UpdateBackupSettingsDTO"];
            geocoding?: components["schemas"]["dto.UpdateGeocodingSettingsDTO"];
            llm?: components["schemas"]["dto.UpdateLLMSettingsDTO"];
            ml?: components["schemas"]["dto.UpdateMLSettingsDTO"];
        };
        "dto.UploadConfigResponseDTO": {
            chunk_size?: number;
            max_concurrent?: number;
            max_in_flight_requests?: number;
            memory_buffer?: number;
            merge_concurrency?: number;
        };
        "dto.UploadOperationStatusDTO": {
            /** @example photo.jpg */
            file_name?: string;
            problem?: components["schemas"]["api.ProblemReference"];
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id?: string;
            /** @example completed */
            status?: string;
            /** @example true */
            success?: boolean;
            /** @example true */
            terminal?: boolean;
        };
        "dto.UploadOperationStatusResponseDTO": {
            operations?: components["schemas"]["dto.UploadOperationStatusDTO"][];
        };
        "dto.UploadPrecheckFileDTO": {
            /** @example blake3-size-first-last-1m-v1 */
            fingerprint_version?: string;
            /** @example abcd1234567890 */
            hash: string;
            /** @example true */
            is_quick?: boolean;
            /** @example 1048576 */
            size: number;
        };
        "dto.UploadPrecheckRequestDTO": {
            files: components["schemas"]["dto.UploadPrecheckFileDTO"][];
            /**
             * @description RepositoryID is optional; the primary repository is used when it is empty,
             *     mirroring the upload endpoints.
             * @example 550e8400-e29b-41d4-a716-446655440000
             */
            repository_id?: string;
        };
        "dto.UploadPrecheckResponseDTO": {
            /** @example 3 */
            duplicate_count?: number;
            results?: components["schemas"]["dto.UploadPrecheckResultDTO"][];
        };
        "dto.UploadPrecheckResultDTO": {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id?: string;
            /** @example true */
            candidate?: boolean;
            /** @example true */
            duplicate?: boolean;
            /** @example photo.jpg */
            file_name?: string;
            /** @example abcd1234567890 */
            hash?: string;
        };
        "dto.UploadProgressResponseDTO": {
            sessions?: components["schemas"]["dto.SessionProgressDTO"][];
            summary?: components["schemas"]["dto.ProgressSummaryDTO"];
        };
        "dto.UploadResponseDTO": {
            /** @example abcd1234567890 */
            content_hash?: string;
            /** @example photo.jpg */
            file_name?: string;
            /** @example File received and queued for processing */
            message?: string;
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id?: string;
            /** @example 1048576 */
            size?: number;
            /** @example processing */
            status?: string;
        };
        "dto.UploadSessionResponseDTO": {
            bytes_received?: number;
            receipt_id?: string;
            received_chunks?: number[];
            session_id?: string;
            status?: string;
            total_chunks?: number;
        };
        "dto.UserDTO": {
            avatar_asset_id?: string;
            created_at?: string;
            display_name?: string;
            is_active?: boolean;
            last_login?: string;
            permissions?: string[];
            role?: string;
            updated_at?: string;
            user_id?: number;
            username?: string;
        };
        "dto.ValidateLLMSettingsRequestDTO": {
            api_key?: string;
            /** @example https://api.openai.com/v1 */
            base_url?: string;
            /** @example gpt-4.1-mini */
            model_name: string;
            /** @example openai */
            provider: string;
            use_stored_api_key?: boolean;
        };
        "dto.ValidateLLMSettingsResponseDTO": {
            valid?: boolean;
        };
        "dto.VerifyCloudAuthChallengeRequest": {
            inputs: {
                [key: string]: string;
            };
        };
        "dto.VerifyCloudAuthChallengeResponse": {
            /** @example connected */
            auth_status?: string;
            credential?: components["schemas"]["dto.CloudCredentialDTO"];
        };
        "dto.VerifyMFARequestDTO": {
            code: string;
            /** @enum {string} */
            method: "totp" | "recovery_code";
            mfa_token: string;
        };
        "event.ResourceRef": {
            id?: string;
            kind?: string;
        };
        "event.ResourceRelation": {
            confidence?: number;
            facts?: {
                [key: string]: unknown;
            };
            from?: components["schemas"]["event.ResourceRef"];
            origin?: string;
            relation?: string;
            to?: components["schemas"]["event.ResourceRef"];
        };
        "handler.AgentCancelRequest": {
            run_id: string;
            thread_id: string;
        };
        "handler.AgentCancelResponse": {
            run_id?: string;
            /** @enum {string} */
            status?: "cancel_requested" | "cancelled" | "completed" | "failed";
            thread_id?: string;
        };
        "handler.AgentChatRequest": {
            context?: components["schemas"]["inject.ContextItem"][];
            mentions?: components["schemas"]["inject.MentionItem"][];
            /** @enum {string} */
            mode: "free" | "review" | "organize" | "analyze" | "curate";
            query: string;
            thread_id?: string;
        };
        "handler.AgentEffectStatusResponse": {
            effect_id?: string;
            receipt?: components["schemas"]["core.EffectReceipt"];
            /** @enum {string} */
            status?: "pending" | "committed" | "rejected" | "cancelled" | "failed";
        };
        "handler.AgentResumeRequest": {
            targets: {
                [key: string]: unknown;
            };
            thread_id: string;
        };
        "handler.AvailableYearsResponse": {
            years?: number[];
        };
        "handler.CameraLensCombination": {
            camera_model?: string;
            count?: number;
            lens_model?: string;
        };
        "handler.CameraLensStatsResponse": {
            data?: components["schemas"]["handler.CameraLensCombination"][];
            total?: number;
        };
        "handler.DeliveryStatsDTO": {
            available?: number;
            cancelled?: number;
            completed?: number;
            discarded?: number;
            queues?: components["schemas"]["handler.QueueSummaryDTO"][];
            retryable?: number;
            running?: number;
            scheduled?: number;
        };
        "handler.FocalLengthBucket": {
            count?: number;
            focal_length?: number;
        };
        "handler.FocalLengthDistributionResponse": {
            data?: components["schemas"]["handler.FocalLengthBucket"][];
            total?: number;
        };
        "handler.HealthResponse": {
            /** @example ok */
            status?: string;
        };
        "handler.HeatmapResponse": {
            data?: components["schemas"]["handler.HeatmapValue"][];
        };
        "handler.HeatmapValue": {
            count?: number;
            date?: string;
        };
        "handler.QueueErrorSampleDTO": {
            attempt?: number;
            attempted_at?: string;
            created_at?: string;
            finalized_at?: string;
            job_id?: number;
            kind?: string;
            last_error?: string;
            max_attempts?: number;
            scheduled_at?: string;
            state?: string;
        };
        "handler.QueueSummaryDTO": {
            attention_jobs?: number;
            average_latency_ms?: number;
            average_runtime_ms?: number;
            error_samples?: components["schemas"]["handler.QueueErrorSampleDTO"][];
            latest_activity_at?: string;
            name?: string;
            oldest_remaining_at?: string;
            processed_jobs?: number;
            remaining_jobs?: number;
            running_jobs?: number;
            total_jobs?: number;
        };
        "handler.TimeBucket": {
            count?: number;
            label?: string;
            value?: number;
        };
        "handler.TimeDistributionResponse": {
            data?: components["schemas"]["handler.TimeBucket"][];
            type?: string;
        };
        "handler.ToolInfoResponse": {
            desc?: string;
            extra?: {
                [key: string]: unknown;
            };
            name?: string;
        };
        "inject.ContextItem": {
            asset_ids?: string[];
            label?: string;
            type?: string;
        };
        "inject.MentionItem": {
            id?: string;
            label?: string;
            type?: string;
        };
        /** @enum {string} */
        "processing.Group": "media" | "catalog";
        "processing.Item": {
            asset_id?: string;
            attempts?: number;
            label?: string;
            /** @enum {string} */
            reason_code?: "unsupported_media" | "processing_retry_exhausted" | "processing_failed";
            subject_id?: string;
            updated_at?: string;
        };
        "processing.ItemsPage": {
            items?: components["schemas"]["processing.Item"][];
            next_cursor?: string;
        };
        "processing.Overview": {
            catalog_pending?: number;
            failed_media?: number;
            last_activity_at?: string;
            media_in_progress?: number;
            media_total?: number;
            running?: number;
        };
        "processing.RetryResult": {
            accepted?: number;
            receipt_id?: string;
            remaining?: number;
        };
        /** @enum {string} */
        "processing.StageID": "import" | "scan" | "metadata" | "thumbnails" | "video" | "analysis" | "events" | "places" | "text_search" | "backup";
        "processing.StageSummary": {
            done?: number;
            failed?: number;
            group?: components["schemas"]["processing.Group"];
            id?: components["schemas"]["processing.StageID"];
            last_activity_at?: string;
            oldest_queued_at?: string;
            queued?: number;
            remaining?: number;
            retryable?: boolean;
            retrying?: number;
            running?: number;
            sources?: {
                [key: string]: number;
            };
            status?: components["schemas"]["processing.Status"];
            unit?: components["schemas"]["processing.Unit"];
        };
        /** @enum {string} */
        "processing.Status": "attention" | "working" | "retrying" | "waiting" | "idle";
        "processing.Summary": {
            generated_at?: string;
            overview?: components["schemas"]["processing.Overview"];
            stages?: components["schemas"]["processing.StageSummary"][];
        };
        /** @enum {string} */
        "processing.Unit": "files" | "repositories" | "updates" | "runs";
        "api.AboutBlankProblem": {
            /** Format: uri */
            instance: string;
            status: number;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "about:blank";
        };
        "api.AgentOperationFailedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 500;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/agent/operation-failed";
        };
        "api.AgentOperationFailedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/agent/operation-failed";
        };
        "api.AssetMissingProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/asset/missing";
        };
        "api.AssetMissingProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/asset/missing";
        };
        "api.AssetOfflineProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/asset/offline";
        };
        "api.AssetOfflineProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/asset/offline";
        };
        "api.AssetTrashedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/asset/trashed";
        };
        "api.AssetTrashedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/asset/trashed";
        };
        "api.AuthAuthenticationRequiredProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 401;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/authentication-required";
        };
        "api.AuthAuthenticationRequiredProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/authentication-required";
        };
        "api.AuthInvalidCredentialsProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 401;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/invalid-credentials";
        };
        "api.AuthInvalidCredentialsProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/invalid-credentials";
        };
        "api.AuthMfaInvalidProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 401;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/mfa-invalid";
        };
        "api.AuthMfaInvalidProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/mfa-invalid";
        };
        "api.AuthPasskeyUnavailableProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 400;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/passkey-unavailable";
        };
        "api.AuthPasskeyUnavailableProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/passkey-unavailable";
        };
        "api.AuthPermissionDeniedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 403;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/permission-denied";
        };
        "api.AuthPermissionDeniedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/permission-denied";
        };
        "api.AuthRateLimitedProblem": {
            /** Format: uri */
            instance: string;
            retry_after_seconds: number;
            /** @constant */
            status: 429;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/rate-limited";
        };
        "api.AuthRateLimitedProblemReference": {
            /** Format: uri */
            instance: string;
            retry_after_seconds: number;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/rate-limited";
        };
        "api.AuthSessionExpiredProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 401;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/session-expired";
        };
        "api.AuthSessionExpiredProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/session-expired";
        };
        "api.AuthUntrustedOriginProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 403;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/untrusted-origin";
        };
        "api.AuthUntrustedOriginProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/untrusted-origin";
        };
        "api.BackupRestoreFailedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 500;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/backup/restore-failed";
        };
        "api.BackupRestoreFailedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/backup/restore-failed";
        };
        "api.BootstrapAppNotInitializedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/bootstrap/app-not-initialized";
        };
        "api.BootstrapAppNotInitializedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/bootstrap/app-not-initialized";
        };
        "api.CloudImportFailedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 500;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/cloud/import-failed";
        };
        "api.CloudImportFailedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/cloud/import-failed";
        };
        "api.LumenImageSemanticAnalysisUnavailableProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 503;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/lumen/image-semantic-analysis-unavailable";
        };
        "api.LumenImageSemanticAnalysisUnavailableProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/lumen/image-semantic-analysis-unavailable";
        };
        "api.MediaImageEmbeddingMissingProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/media/image-embedding-missing";
        };
        "api.MediaImageEmbeddingMissingProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/media/image-embedding-missing";
        };
        "api.MediaInvalidRequestProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 422;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/media/invalid-request";
        };
        "api.MediaInvalidRequestProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/media/invalid-request";
        };
        "api.RepositoryBusyProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 503;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/busy";
        };
        "api.RepositoryBusyProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/busy";
        };
        "api.RepositoryConflictProblem": {
            actions?: string[];
            conflict_type: string;
            /** Format: uri */
            instance: string;
            repository_id?: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/conflict";
        };
        "api.RepositoryConflictProblemReference": {
            actions?: string[];
            conflict_type: string;
            /** Format: uri */
            instance: string;
            repository_id?: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/conflict";
        };
        "api.RepositoryScanFailedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 500;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/scan-failed";
        };
        "api.RepositoryScanFailedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/scan-failed";
        };
        "api.RepositoryScanIncompleteProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 500;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/scan-incomplete";
        };
        "api.RepositoryScanIncompleteProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/scan-incomplete";
        };
        "api.RepositoryUnavailableProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 503;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/unavailable";
        };
        "api.RepositoryUnavailableProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/unavailable";
        };
        "api.ServiceUnavailableProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 503;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/service/unavailable";
        };
        "api.ServiceUnavailableProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/service/unavailable";
        };
        "api.StorageActionUnavailableProblem": {
            action: string;
            alternatives?: string[];
            blockers: string[];
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/action-unavailable";
        };
        "api.StorageActionUnavailableProblemReference": {
            action: string;
            alternatives?: string[];
            blockers: string[];
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/action-unavailable";
        };
        "api.StorageAssessmentStaleProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/assessment-stale";
        };
        "api.StorageAssessmentStaleProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/assessment-stale";
        };
        "api.StorageBusyProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/busy";
        };
        "api.StorageBusyProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/busy";
        };
        "api.StorageConfirmationRequiredProblem": {
            assessment_token: string;
            /** Format: uri */
            instance: string;
            risks: string[];
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/confirmation-required";
        };
        "api.StorageConfirmationRequiredProblemReference": {
            assessment_token: string;
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            risks: string[];
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/confirmation-required";
        };
        "api.StorageHostActionExpiredProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/host-action-expired";
        };
        "api.StorageHostActionExpiredProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/host-action-expired";
        };
        "api.StorageHostActionFailedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 500;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/host-action-failed";
        };
        "api.StorageHostActionFailedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/host-action-failed";
        };
        "api.StorageIdentityMismatchProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/identity-mismatch";
        };
        "api.StorageIdentityMismatchProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/identity-mismatch";
        };
        "api.StorageLayoutObstructedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/layout-obstructed";
        };
        "api.StorageLayoutObstructedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/layout-obstructed";
        };
        "api.StorageMaterializationRequiredProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/materialization-required";
        };
        "api.StorageMaterializationRequiredProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/materialization-required";
        };
        "api.StorageNameCollisionProblem": {
            collision_count: number;
            collisions?: string;
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/name-collision";
        };
        "api.StorageNameCollisionProblemReference": {
            collision_count: number;
            collisions?: string;
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/name-collision";
        };
        "api.StorageNotAMountedVolumeProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/not-a-mounted-volume";
        };
        "api.StorageNotAMountedVolumeProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/not-a-mounted-volume";
        };
        "api.StorageObservationUnknownProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/observation-unknown";
        };
        "api.StorageObservationUnknownProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/observation-unknown";
        };
        "api.StorageOriginalOnlineProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/original-online";
        };
        "api.StorageOriginalOnlineProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/original-online";
        };
        "api.StorageOwnershipUnavailableProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/ownership-unavailable";
        };
        "api.StorageOwnershipUnavailableProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/ownership-unavailable";
        };
        "api.StoragePermissionDeniedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/permission-denied";
        };
        "api.StoragePermissionDeniedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/permission-denied";
        };
        "api.StorageRecoveryRequiredProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/recovery-required";
        };
        "api.StorageRecoveryRequiredProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/recovery-required";
        };
        "api.StorageUnsupportedFilesystemProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/unsupported-filesystem";
        };
        "api.StorageUnsupportedFilesystemProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/unsupported-filesystem";
        };
        "api.StorageVolumeUnqualifiedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 409;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/volume-unqualified";
        };
        "api.StorageVolumeUnqualifiedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/volume-unqualified";
        };
        "api.UploadProcessingFailedProblem": {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 500;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/upload/processing-failed";
        };
        "api.UploadProcessingFailedProblemReference": {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/upload/processing-failed";
        };
        "api.ProblemReference": components["schemas"]["api.AgentOperationFailedProblemReference"] | components["schemas"]["api.AssetMissingProblemReference"] | components["schemas"]["api.AssetOfflineProblemReference"] | components["schemas"]["api.AssetTrashedProblemReference"] | components["schemas"]["api.AuthAuthenticationRequiredProblemReference"] | components["schemas"]["api.AuthInvalidCredentialsProblemReference"] | components["schemas"]["api.AuthMfaInvalidProblemReference"] | components["schemas"]["api.AuthPasskeyUnavailableProblemReference"] | components["schemas"]["api.AuthPermissionDeniedProblemReference"] | components["schemas"]["api.AuthRateLimitedProblemReference"] | components["schemas"]["api.AuthSessionExpiredProblemReference"] | components["schemas"]["api.AuthUntrustedOriginProblemReference"] | components["schemas"]["api.BackupRestoreFailedProblemReference"] | components["schemas"]["api.BootstrapAppNotInitializedProblemReference"] | components["schemas"]["api.CloudImportFailedProblemReference"] | components["schemas"]["api.LumenImageSemanticAnalysisUnavailableProblemReference"] | components["schemas"]["api.MediaImageEmbeddingMissingProblemReference"] | components["schemas"]["api.MediaInvalidRequestProblemReference"] | components["schemas"]["api.RepositoryBusyProblemReference"] | components["schemas"]["api.RepositoryConflictProblemReference"] | components["schemas"]["api.RepositoryScanFailedProblemReference"] | components["schemas"]["api.RepositoryScanIncompleteProblemReference"] | components["schemas"]["api.RepositoryUnavailableProblemReference"] | components["schemas"]["api.ServiceUnavailableProblemReference"] | components["schemas"]["api.StorageActionUnavailableProblemReference"] | components["schemas"]["api.StorageAssessmentStaleProblemReference"] | components["schemas"]["api.StorageBusyProblemReference"] | components["schemas"]["api.StorageConfirmationRequiredProblemReference"] | components["schemas"]["api.StorageHostActionExpiredProblemReference"] | components["schemas"]["api.StorageHostActionFailedProblemReference"] | components["schemas"]["api.StorageIdentityMismatchProblemReference"] | components["schemas"]["api.StorageLayoutObstructedProblemReference"] | components["schemas"]["api.StorageMaterializationRequiredProblemReference"] | components["schemas"]["api.StorageNameCollisionProblemReference"] | components["schemas"]["api.StorageNotAMountedVolumeProblemReference"] | components["schemas"]["api.StorageObservationUnknownProblemReference"] | components["schemas"]["api.StorageOriginalOnlineProblemReference"] | components["schemas"]["api.StorageOwnershipUnavailableProblemReference"] | components["schemas"]["api.StoragePermissionDeniedProblemReference"] | components["schemas"]["api.StorageRecoveryRequiredProblemReference"] | components["schemas"]["api.StorageUnsupportedFilesystemProblemReference"] | components["schemas"]["api.StorageVolumeUnqualifiedProblemReference"] | components["schemas"]["api.UploadProcessingFailedProblemReference"];
        "api.RateLimitedProblemResponse": {
            /** Format: uri */
            instance: string;
            retry_after_seconds: number;
            /** @constant */
            status: 429;
            /**
             * Format: uri
             * @constant
             */
            type: "https://lumilio.org/problems/auth/rate-limited";
        };
        "api.StorageConfirmationRequiredProblemResponse": {
            assessment_token: string;
            /** Format: uri */
            instance: string;
            risks: string[];
            /** @constant */
            status: 409;
            /**
             * Format: uri
             * @constant
             */
            type: "https://lumilio.org/problems/storage/confirmation-required";
        };
    };
    responses: never;
    parameters: never;
    requestBodies: never;
    headers: never;
    pathItems: never;
}
export type $defs = Record<string, never>;
export type operations = Record<string, never>;
