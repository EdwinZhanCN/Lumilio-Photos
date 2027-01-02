export interface paths {
    "/api/server": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Identify the server
         * @description Report the product, its version and the API contract versions the server can serve. A client calls it before signing in to decide whether it can work with this server. The path is the same in every contract version.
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
                /** @description Server identity */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ServerIdentity"];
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
            requestBody?: never;
            responses: {
                /** @description Lumen runtime diagnostics retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["LumenRuntimeDTO"];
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
                        "application/json": components["schemas"]["Summary"];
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
                    /** @description Recent error samples per queue; a negative value is 5 and one above 20 is 20 */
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
                        "application/json": components["schemas"]["DeliveryStatsDTO"];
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
                    /** @description Page size; a value outside 1–50 is 50 */
                    limit?: number;
                    /** @description Cursor from the previous page */
                    cursor?: string;
                };
                header?: never;
                path: {
                    /** @description Stage ID: import, scan, metadata, thumbnails, video, analysis, events, places, text_search, or backup; any other is not found */
                    stage: string;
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
                        "application/json": components["schemas"]["ItemsPage"];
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
                    /** @description Stage ID: metadata, thumbnails, video, analysis, events, places, or text_search; import, scan, and backup are not retryable, and any other is not found */
                    stage: string;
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
                        "application/json": components["schemas"]["RetryResult"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AgentChatRequest"];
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
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description An attached Asset is not the caller's */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
        /**
         * Cancel Agent Chat
         * @description Terminate exactly one run of the signed-in user. Missing, stale, and cross-user runs are all not found.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AgentCancelRequest"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AgentCancelResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AgentResumeRequest"];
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
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Missing or stale confirmation */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
        /**
         * Get Agent Effect Status
         * @description Reconcile one confirmation-gated mutation after a stream failure. Missing, expired, and cross-scope effects are all not found.
         */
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
                        "application/json": components["schemas"]["AgentEffectStatusResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["AgentPinDTO"][];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["CreateAgentPinRequest"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AgentPinDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Ref not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
         * @description Persist the board grid placement for one or more pins. An entry whose pin_id is not a UUID is skipped.
         */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateAgentPinLayoutRequest"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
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
                        "application/json": components["schemas"]["AgentPinDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateAgentPinRequest"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["AgentRefAssetsDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
         * @description Query a pinned widget with the same list/filter/sort semantics as the assets gallery. Snapshot-order hydration remains available through GET /agent/pins/{id}/assets. A limit outside 1–100 is 20 and a negative offset 0.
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AssetQueryRequestDTO"];
                };
            };
            responses: {
                /** @description Pin assets queried successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["QueryAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Image Semantic Analysis unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
         * @description Search a pinned widget with optional top results enhancement and filename fallback, constrained to the pin's asset set. A limit outside 1–100 is 20 and a negative offset 0.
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["SearchAssetsRequestDTO"];
                };
            };
            responses: {
                /** @description Pin assets searched successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SearchAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                query?: {
                    /** @description Thread (conversation) the ref belongs to */
                    thread_id?: string;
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
                        "application/json": components["schemas"]["AgentRefDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Ref not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                query?: {
                    /** @description Thread (conversation) the ref belongs to */
                    thread_id?: string;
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
                        "application/json": components["schemas"]["AgentRefAssetsDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Ref not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                query?: {
                    /** @description Thread ID */
                    thread_id?: string;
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
                        "application/json": components["schemas"]["AgentMusicRefDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Quick-action mode: review, organize, analyze, or curate; an empty or unknown mode returns the full toolset */
                    mode?: string;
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
                        "application/json": components["schemas"]["ToolInfoResponse"][];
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
            requestBody?: never;
            responses: {
                /** @description Albums retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ListAlbumsResponseDTO"];
                    };
                };
                /** @description Invalid parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Failed to retrieve albums */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["CreateAlbumRequestDTO"];
                };
            };
            responses: {
                /** @description Album created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["GetAlbumResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Failed to create album */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Album retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["GetAlbumResponseDTO"];
                    };
                };
                /** @description Invalid album ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateAlbumRequestDTO"];
                };
            };
            responses: {
                /** @description Album updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["GetAlbumResponseDTO"];
                    };
                };
                /** @description Invalid album ID or request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Failed to update album */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Album deleted successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Invalid album ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Failed to delete album */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Assets retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AlbumAssetsResponseDTO"];
                    };
                };
                /** @description Invalid album ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Failed to retrieve album assets */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["AddAssetToAlbumRequestDTO"];
                };
            };
            responses: {
                /** @description Asset added to album successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Invalid album ID or asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Failed to add asset to album */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Asset removed from album successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Invalid album ID or asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Failed to remove asset from album */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateAssetPositionRequestDTO"];
                };
            };
            responses: {
                /** @description Asset position updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Invalid album ID or asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Failed to update asset position */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description BioCLIP jobs queued successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RebuildAlbumBioClipResponseDTO"];
                    };
                };
                /** @description Invalid album or album type */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Album not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description BioCLIP unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "multipart/form-data": {
                        /**
                         * Format: binary
                         * @description Asset file to upload
                         */
                        file: string;
                        /**
                         * @description Repository UUID (uses default repository if not provided)
                         * @example 550e8400-e29b-41d4-a716-446655440000
                         */
                        repository_id?: string;
                    };
                };
            };
            responses: {
                /** @description Upload successful */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["UploadResponseDTO"];
                    };
                };
                /** @description Invalid repository ID, no repository available, or invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description No signed-in user owns the upload */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository offline, read-only, paused, or refusing uploads */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository volume has insufficient space */
                507: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Journal request ID of the action */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AssetPurgeRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetRetentionAcceptedDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                query?: {
                    /** @description Repository UUID (uses default repository if not provided) */
                    repository_id?: string;
                };
                header?: {
                    /** @description Client-computed content hash of the file */
                    "X-Upload-Fingerprint"?: string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "multipart/form-data": {
                        /**
                         * @description Repository UUID (uses default repository if not provided)
                         * @example 550e8400-e29b-41d4-a716-446655440000
                         */
                        repository_id?: string;
                    } & {
                        [key: string]: string;
                    };
                };
            };
            responses: {
                /** @description Batch upload completed */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["BatchUploadResponseDTO"];
                    };
                };
                /** @description Invalid repository ID, no repository available, or invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository offline, read-only, paused, or refusing uploads */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Upload configuration */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["UploadConfigResponseDTO"];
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
                    /** @description Comma-separated catalog receipt IDs, 1 to 100 */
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
                        "application/json": components["schemas"]["UploadOperationStatusResponseDTO"];
                    };
                };
                /** @description Invalid receipt IDs, or no signed-in user */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
        /**
         * Stream upload materialization status
         * @description Server-sent events: an operations event with an UploadOperationStatusResponseDTO every 500 ms, a done event with the last one once every requested receipt is terminal, a heartbeat event every 15 s, and an error event with a Problem Reference when the receipts cannot be read.
         */
        get: {
            parameters: {
                query: {
                    /** @description Comma-separated catalog receipt IDs, 1 to 100 */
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
                /** @description Invalid receipt IDs */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Upload progress details */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["UploadProgressResponseDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["CreateUploadSessionRequestDTO"];
                };
            };
            responses: {
                /** @description Upload session state */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["UploadSessionResponseDTO"];
                    };
                };
                /** @description Invalid repository ID, no repository available, or invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository offline, read-only, paused, or refusing uploads */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository volume has insufficient space */
                507: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AssetSelectionDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetDeleteImpactDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Journal request ID of the action */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AssetPurgeRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetLifecycleResultDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                query?: {
                    /** @description Media token, for a request without a session */
                    mt?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["DownloadAssetsRequestDTO"];
                };
            };
            responses: {
                /** @description Zip archive */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/zip": string;
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset or original file not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
    "/api/v1/assets/edited": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List assets edited in Studio
         * @description Page of the caller's active assets whose Studio record holds an edit, the last edited first. Edits that came with a repository are listed once a scan of it has completed.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Only assets with a present file in this repository */
                    repository_id?: string;
                    /** @description Page size (1-100) */
                    limit?: number;
                    /** @description Page offset */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Edited assets */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["EditedAssetsResponseDTO"];
                    };
                };
                /** @description Invalid repository ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Journal request ID of the action */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AssetPurgeRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetLifecycleResultDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Featured photos selected successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["FeaturedAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Filter options retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["OptionsResponseDTO"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["FolderListResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["FolderSummaryDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["RebuildAssetIndexesRequestDTO"];
                };
            };
            responses: {
                /** @description Reindex job queued successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RebuildAssetIndexesResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["AssetIndexingRebuildStatusDTO"];
                    };
                };
                /** @description Invalid receipt ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Rebuild receipt not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Indexing stats retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetIndexingStatsResponseDTO"];
                    };
                };
                /** @description Invalid repository ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Number of assets to return; not above zero is 20 */
                    limit?: number;
                    /** @description Number of assets to skip; negative is 0 */
                    offset?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Liked assets retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetListResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
         * @description Unified endpoint for listing, filtering, and searching assets. Replaces separate /filter and /search endpoints. A limit outside 1–100 is 20 and a negative offset 0.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AssetQueryRequestDTO"];
                };
            };
            responses: {
                /** @description Assets queried successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["QueryAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Image Semantic Analysis unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
         * @description Return the located active photos, newest first, one page at a time, optionally inside a viewport.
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
                    /** @description Viewport south latitude (-90 to 90); the four bounds are given together or not at all */
                    south?: number;
                    /** @description Viewport north latitude (-90 to 90) */
                    north?: number;
                    /** @description Viewport west longitude (-180 to 180) */
                    west?: number;
                    /** @description Viewport east longitude (-180 to 180); west greater than east crosses the antimeridian */
                    east?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Map points retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetMapPointListResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UploadPrecheckRequestDTO"];
                };
            };
            responses: {
                /** @description Advisory candidates, in request order */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["UploadPrecheckResponseDTO"];
                    };
                };
                /** @description Invalid repository ID, no repository available, or invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository offline, read-only, paused, or refusing uploads */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Number of assets to return; not above zero is 20 */
                    limit?: number;
                    /** @description Number of assets to skip; negative is 0 */
                    offset?: number;
                };
                header?: never;
                path: {
                    /** @description Rating (0-5) */
                    rating: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Assets retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetListResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Journal request ID of the action */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AssetPurgeRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetLifecycleResultDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Journal request ID of the action */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AssetSelectionDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetLifecycleResultDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
         * @description Search assets with optional top results enhancement, filename fallback, or visual similarity to a catalog asset. A limit outside 1–100 is 20 and a negative offset 0.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["SearchAssetsRequestDTO"];
                };
            };
            responses: {
                /** @description Assets searched successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SearchAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Query asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Query asset has no Image Semantic Analysis embedding */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Image Semantic Analysis unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "multipart/form-data": {
                        /**
                         * Format: binary
                         * @description Query image
                         */
                        file: string;
                        /** @description JSON AssetFilterDTO */
                        filter?: string;
                        /** @description Page size */
                        limit?: number;
                        /** @description Page offset */
                        offset?: number;
                        /** @description KNN cap, maximum 200 */
                        top_results_limit?: number;
                        /** @description Viewer timezone */
                        viewer_timezone?: string;
                    };
                };
            };
            responses: {
                /** @description Assets searched successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SearchAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters, or an image over 256 MiB */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Image Semantic Analysis unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["CreateManualStackRequestDTO"];
                };
            };
            responses: {
                /** @description Created */
                201: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["StackDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["TagSummaryListResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["TagListResponseDTO"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
    "/api/v1/assets/thumbnail-sheet": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get many small thumbnails as one image
         * @description The thumbnails of up to 64 of the signed-in user's assets on one image, for a view that draws thousands of them: squares of 64 pixels, cropped to the middle, eight in a row in the order asked. The square of an asset that is not the user's, is not there or has no thumbnail is transparent.
         */
        get: {
            parameters: {
                query: {
                    /** @description The ids of 1 to 64 assets, each as its 16 bytes, after one another in unpadded base64url */
                    assets: string;
                    /** @description Media token, for a request without a session */
                    mt?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description The image */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "image/webp": string;
                    };
                };
                /** @description Invalid asset IDs */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
    "/api/v1/assets/timeline": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Query asset timeline buckets
         * @description Returns monthly asset counts and browse-list offsets for the active filter, sort order, stack mode, and viewer timezone.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AssetTimelineRequestDTO"];
                };
            };
            responses: {
                /** @description Timeline buckets retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetTimelineResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Journal request ID of the action */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AssetSelectionDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetLifecycleResultDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["AssetTrashHoldsDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Asset types retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetTypesResponseDTO"];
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Asset details with optional relationships */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetDetailDTO"];
                    };
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateAssetRequestDTO"];
                };
            };
            responses: {
                /** @description Asset updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MessageResponseDTO"];
                    };
                };
                /** @description Invalid asset ID or request body */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Journal request ID of the action */
                    "Idempotency-Key"?: string;
                };
                path: {
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Asset deleted successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MessageResponseDTO"];
                    };
                };
                /** @description Invalid asset ID format */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description asset_offline, asset_missing, or repository/conflict; no files moved */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Albums retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetAlbumsResponseDTO"];
                    };
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Failed to retrieve asset albums */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                    /** @description Album ID */
                    albumId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Asset added to album successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MessageResponseDTO"];
                    };
                };
                /** @description Invalid asset ID or album ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Media token, for a request without a session */
                    mt?: string;
                    /** @description Pinned representation; omitted, the request redirects to the currently available one */
                    variant?: "web" | "original";
                };
                header?: never;
                path: {
                    /** @description Asset ID (UUID format) */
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
                        "audio/mpeg": string;
                    };
                };
                /** @description Redirect to the pinned representation */
                307: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Invalid asset ID, variant, or not audio */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset or representation not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        /**
         * Get web-optimized audio
         * @description Serve the web-optimized MP3 audio version for an asset by asset ID.
         */
        head: {
            parameters: {
                query?: {
                    /** @description Media token, for a request without a session */
                    mt?: string;
                    /** @description Pinned representation; omitted, the request redirects to the currently available one */
                    variant?: "web" | "original";
                };
                header?: never;
                path: {
                    /** @description Asset ID (UUID format) */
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
                        "audio/mpeg": string;
                    };
                };
                /** @description Redirect to the pinned representation */
                307: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Invalid asset ID, variant, or not audio */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset or representation not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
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
                    /** @description Asset ID (UUID format) */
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
                        "application/json": components["schemas"]["MessageResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateDescriptionRequestDTO"];
                };
            };
            responses: {
                /** @description Description updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MessageResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Raw EXIF JSON */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetExifResponseDTO"];
                    };
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset or EXIF not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Media token, for a request without a session */
                    mt?: string;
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
                    /** @description Asset ID (UUID format) */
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
                        "image/avif": string;
                        "image/jpeg": string;
                        "image/png": string;
                        "image/webp": string;
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset or original file not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository offline */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Source image could not be encoded */
                422: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateLikeRequestDTO"];
                };
            };
            responses: {
                /** @description Like status updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MessageResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["MediaItemByAssetResponseDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                query?: {
                    /** @description Media token, for a request without a session */
                    mt?: string;
                };
                header?: never;
                path: {
                    /** @description Asset ID (UUID format) */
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
                        "application/octet-stream": string;
                    };
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        /**
         * Get original file
         * @description Serve the original file content for an asset by asset ID. Returns the file as an octet-stream.
         */
        head: {
            parameters: {
                query?: {
                    /** @description Media token, for a request without a session */
                    mt?: string;
                };
                header?: never;
                path: {
                    /** @description Asset ID (UUID format) */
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
                        "application/octet-stream": string;
                    };
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateRatingRequestDTO"];
                };
            };
            responses: {
                /** @description Rating updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MessageResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateRatingAndLikeRequestDTO"];
                };
            };
            responses: {
                /** @description Rating and like status updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MessageResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["ReprocessAssetRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ReprocessAssetResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Journal request ID of the action */
                    "Idempotency-Key"?: string;
                };
                path: {
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Asset restored; renamed destination paths are reported */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetLifecycleResultDTO"];
                    };
                };
                /** @description Invalid asset ID format */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description asset_offline, asset_missing, or repository/conflict; no files moved */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Asset sidecar */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetSidecarResponseDTO"];
                    };
                };
                /** @description Invalid asset ID */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["LumilioSidecarV1DTO"];
                };
            };
            responses: {
                /** @description Asset sidecar saved */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetSidecarResponseDTO"];
                    };
                };
                /** @description Invalid asset ID or request body */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["StackByAssetResponseDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["SuccessResponse"];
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
                    /** @description Asset ID (UUID format) */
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
                        "application/json": components["schemas"]["AssetTagsResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Asset ID (UUID format) */
                    id: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AddAssetTagRequestDTO"];
                };
            };
            responses: {
                /** @description Tag added successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AssetTagDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Asset ID (UUID format) */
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
                        "application/json": components["schemas"]["MessageResponseDTO"];
                    };
                };
                /** @description Bad request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Media token, for a request without a session */
                    mt?: string;
                    /** @description Thumbnail size */
                    size?: "small" | "medium" | "large" | "waveform";
                };
                header?: {
                    /** @description ETag of a cached thumbnail */
                    "If-None-Match"?: string;
                };
                path: {
                    /** @description Asset ID (UUID format) */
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
                        "image/jpeg": string;
                    };
                };
                /** @description Cached thumbnail is current */
                304: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Invalid asset ID or size parameter */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset or thumbnail not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository offline */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        /**
         * Get asset thumbnail
         * @description Retrieve a specific thumbnail image for an asset by asset ID and size parameter. Returns the image file directly.
         */
        head: {
            parameters: {
                query?: {
                    /** @description Media token, for a request without a session */
                    mt?: string;
                    /** @description Thumbnail size */
                    size?: "small" | "medium" | "large" | "waveform";
                };
                header?: {
                    /** @description ETag of a cached thumbnail */
                    "If-None-Match"?: string;
                };
                path: {
                    /** @description Asset ID (UUID format) */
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
                        "image/jpeg": string;
                    };
                };
                /** @description Cached thumbnail is current */
                304: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Invalid asset ID or size parameter */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset or thumbnail not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository offline */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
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
                    /** @description Media token, for a request without a session */
                    mt?: string;
                    /** @description Pinned representation; omitted, the request redirects to the currently available one */
                    variant?: "web" | "original";
                };
                header?: never;
                path: {
                    /** @description Asset ID (UUID format) */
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
                        "video/mp4": string;
                    };
                };
                /** @description Redirect to the pinned representation */
                307: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Invalid asset ID, variant, or not a video */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset or representation not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        /**
         * Get web-optimized video
         * @description Serve the web-optimized MP4 video version for an asset by asset ID.
         */
        head: {
            parameters: {
                query?: {
                    /** @description Media token, for a request without a session */
                    mt?: string;
                    /** @description Pinned representation; omitted, the request redirects to the currently available one */
                    variant?: "web" | "original";
                };
                header?: never;
                path: {
                    /** @description Asset ID (UUID format) */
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
                        "video/mp4": string;
                    };
                };
                /** @description Redirect to the pinned representation */
                307: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Invalid asset ID, variant, or not a video */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Authentication required */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Asset or representation not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description asset_missing, asset_offline, or asset_trashed */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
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
                        "application/json": components["schemas"]["BrowserCapabilitiesDTO"];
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
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody?: never;
            responses: {
                /** @description CSRF token issued */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["CSRFTokenDTO"];
                    };
                };
                /** @description No refresh-cookie session */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["LoginRequestDTO"];
                };
            };
            responses: {
                /** @description Login successful */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AuthResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Invalid credentials */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["LoginOptionsRequestDTO"];
                };
            };
            responses: {
                /** @description Login options for the username */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["LoginOptionsResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description CSRF proof bound to the refresh cookie */
                    "X-CSRF-Token"?: string;
                };
                path?: never;
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody?: never;
            responses: {
                /** @description Logout successful */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Invalid CSRF token */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description User information retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["UserDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Media token issued successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MediaTokenDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description MFA status retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MFAStatusDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Passkeys retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PasskeyListResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Passkey enrollment options created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PasskeyOptionsResponseDTO"];
                    };
                };
                /** @description TOTP is not enabled, or passkeys are unavailable for this browser origin */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["PasskeyEnrollmentVerifyRequestDTO"];
                };
            };
            responses: {
                /** @description Passkey enrolled successfully */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PasskeyEnrollmentResponseDTO"];
                    };
                };
                /** @description Invalid or expired challenge */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["PasskeyDeleteRequestDTO"];
                };
            };
            responses: {
                /** @description Passkey deleted successfully */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PasskeyMutationResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Passkey not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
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
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["RegenerateRecoveryCodesRequestDTO"];
                };
            };
            responses: {
                /** @description Recovery codes regenerated successfully */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RecoveryCodesResponseDTO"];
                    };
                };
                /** @description MFA is not enabled */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized or incorrect password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["DisableTOTPRequestDTO"];
                };
            };
            responses: {
                /** @description TOTP disabled successfully */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MFAStatusDTO"];
                    };
                };
                /** @description MFA is not enabled */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized or incorrect password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["EnableTOTPRequestDTO"];
                };
            };
            responses: {
                /** @description TOTP enabled successfully */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RecoveryCodesResponseDTO"];
                    };
                };
                /** @description Invalid setup token or verification code */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["TOTPSetupRequestDTO"];
                };
            };
            responses: {
                /** @description TOTP setup created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["TOTPSetupResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["VerifyMFARequestDTO"];
                };
            };
            responses: {
                /** @description MFA verification successful */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AuthResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Invalid or expired MFA challenge */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["PasskeyOptionsRequestDTO"];
                };
            };
            responses: {
                /** @description Passkey login options created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PasskeyOptionsResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Invalid credentials */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["PasskeyVerifyRequestDTO"];
                };
            };
            responses: {
                /** @description Passkey login verified successfully */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AuthResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Invalid credentials */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["CompleteRequiredPasswordChangeRequestDTO"];
                };
            };
            responses: {
                /** @description Password changed and session issued */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AuthResponseDTO"];
                    };
                };
                /** @description Invalid password */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Invalid or expired password change token */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description CSRF proof bound to the refresh cookie */
                    "X-CSRF-Token"?: string;
                };
                path?: never;
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody?: never;
            responses: {
                /** @description Token refreshed successfully */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AuthResponseDTO"];
                    };
                };
                /** @description Invalid or expired refresh token */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Invalid CSRF token */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The catalog is busy and the cookie was not rotated, so it can be presented again */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
         * @description Create a new account from a username and password and issue session tokens. The first account is the administrator; afterwards registration is closed unless the administrator opens it in the system settings. MFA (TOTP/passkey) is optional and added afterwards.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: {
                    /** @description HttpOnly refresh credential of the current browser session */
                    lumilio_refresh?: string;
                };
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["RegistrationStartRequestDTO"];
                };
            };
            responses: {
                /** @description Account created successfully */
                200: {
                    headers: {
                        "Set-Cookie"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AuthResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Registration is closed */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description User already exists */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Too many authentication attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RateLimitedProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["SecurityVerificationRequestDTO"];
                };
            };
            responses: {
                /** @description Security proof created */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SecurityVerificationResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Invalid security verification */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Capabilities retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["CapabilitiesResponseDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["ClassifierPreviewRequestDTO"];
                };
            };
            responses: {
                /** @description Preview matches retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ClassifierPreviewResponseDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Classification unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["ListCloudCredentialsResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["CreateCloudCredentialRequest"];
                };
            };
            responses: {
                /** @description Credential creation result */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["CreateCloudCredentialResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Credential belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Credential belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Credential not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["VerifyCloudAuthChallengeRequest"];
                };
            };
            responses: {
                /** @description Challenge verified successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["VerifyCloudAuthChallengeResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Credential belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Credential not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Credential belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Credential not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["ReconnectCloudCredentialRequest"];
                };
            };
            responses: {
                /** @description Reconnect result */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["CreateCloudCredentialResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Credential belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Credential not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["CloudImportRunDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Import run belongs to another user */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Import run not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["CloudImportRunDTO"];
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
                        "application/json": components["schemas"]["StartCloudImportResponse"];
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
                        "application/json": components["schemas"]["ListCloudProvidersResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["DetectDuplicatesRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["DetectDuplicatesResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Group status; defaults to pending */
                    status?: "pending" | "merged" | "dismissed";
                    /** @description Page size (1-100) */
                    limit?: number;
                    /** @description Page offset */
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
                        "application/json": components["schemas"]["ListDuplicateGroupsResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["DuplicateGroupDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MessageResponseDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Optional key that makes a retried merge one trash request */
                    "Idempotency-Key"?: string;
                };
                path: {
                    /** @description Duplicate group UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MergeDuplicateGroupRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MergeDuplicateGroupResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
    "/api/v1/duplicates/groups/{id}/undo": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Undo the merge of a duplicate group
         * @description Restores the assets the merge moved to the trash, takes from the kept asset what the merge gave it and nobody changed since, and makes the group pending again.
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
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MessageResponseDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["DuplicateSummaryDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["EventListPageDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["EventMergeRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["EventMutationResponseDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["EventRebuildRequestDTO"];
                };
            };
            responses: {
                /** @description Accepted */
                202: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["EventRebuildAcceptedDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["EventRebuildStateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["EventRebuildStatusDTO"];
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
                        "application/json": components["schemas"]["EventRebuildStatusDTO"];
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
                        "application/json": components["schemas"]["EventDetailDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["EventPatchRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["EventMutationResponseDTO"];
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
                        "application/json": components["schemas"]["EventAssetsPageDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["EventAddMembersRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["EventMutationResponseDTO"];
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
                        "application/json": components["schemas"]["EventMutationResponseDTO"];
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
                        "application/json": components["schemas"]["EventRelationsResponseDTO"];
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
    "/api/v1/events/{id}/route": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get Event route */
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
                        "application/json": components["schemas"]["EventRouteDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["EventShareRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["CreateShareLinkResponseDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["EventSplitRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["EventMutationResponseDTO"];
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
    "/api/v1/health": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Health check
         * @description Report that the server is serving, with its product version.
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
                /** @description Server is healthy */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["HealthResponse"];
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
    "/api/v1/health/live": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Liveness probe
         * @description Report that the process is serving HTTP. The origin policy does not apply, so a probe may use any Host.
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
                /** @description Server is live */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ProbeResponse"];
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
    "/api/v1/health/ready": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Readiness probe
         * @description Report that the server accepts requests. The origin policy does not apply, so a probe may use any Host.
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
                /** @description Server is ready */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ProbeResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Location clusters retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["LocationClusterListResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
    "/api/v1/locations/places": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * List named places
         * @description Return paginated named places grouped from reverse-geocoded location clusters, each with a cover asset and count.
         */
        get: {
            parameters: {
                query?: {
                    /** @description Page size (1-500) */
                    limit?: number;
                    /** @description Page offset */
                    offset?: number;
                    /** @description Optional repository UUID filter */
                    repository_id?: string;
                    /** @description Optional place name search query */
                    q?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Named places retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PlaceListResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["RebuildLocationClustersRequestDTO"];
                };
            };
            responses: {
                /** @description Location cluster rebuild queued successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RebuildLocationClustersResponseDTO"];
                    };
                };
                /** @description Invalid request body */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
    "/api/v1/lumen/map": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get the map of meaning
         * @description The signed-in user's assets that Image Semantic Analysis has read, placed so that assets with similar meaning sit together, and the regions they form. The places hold still: a new revision is computed only when the collection has changed enough, and assets read in between join the current one (see arrivals).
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
                        "application/json": components["schemas"]["LumenMapDTO"];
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
    "/api/v1/lumen/map/arrivals": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get the assets that joined the map
         * @description The assets that joined the given revision after the given cursor, in the order they were read. An asset that came back, as from the trash, or was read again is told again, with the place it has; one that left the gallery is not told, and is gone from the whole map. When the revision in the answer is another one, the map was computed again: read it anew.
         */
        get: {
            parameters: {
                query: {
                    revision: number;
                    /** @description The cursor of the map or of the last arrivals */
                    after: number;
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
                        "application/json": components["schemas"]["LumenArrivalsDTO"];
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
    "/api/v1/lumen/map/assets/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get what was found in an asset
         * @description What Lumi found in one of the signed-in user's assets, and the assets it sits beside in meaning.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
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
                        "application/json": components["schemas"]["LumenAssetDetailDTO"];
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
    "/api/v1/lumen/map/assets/{id}/regions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get the regions an asset is in
         * @description The regions of the map that hold one of the signed-in user's assets, the outermost first; none while it is not on the map, or when it is like none of them.
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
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
                        "application/json": components["schemas"]["LumenAssetRegionsDTO"];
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
    "/api/v1/lumen/map/regions/{id}": {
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
         * Correct a region's name
         * @description Give a region of the map a name, or hide its name. The correction stays with the region when the map is computed again, for as long as a region much like it is there.
         */
        patch: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateLumenRegionRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["LumenRegionNameDTO"];
                    };
                };
            };
        };
        trace?: never;
    };
    "/api/v1/lumen/map/waiting": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get the assets not read yet
         * @description The signed-in user's photos and videos that Image Semantic Analysis has not read, in the order they came in, and how many there are.
         */
        get: {
            parameters: {
                query?: {
                    limit?: number;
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
                        "application/json": components["schemas"]["LumenWaitingDTO"];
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
                        "application/json": components["schemas"]["MusicAlbumPageDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicAlbumCreateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MusicAlbumDTO"];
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
                        "application/json": components["schemas"]["MusicAlbumDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicAlbumPatchRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MusicAlbumDTO"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["MusicArtistPageDTO"];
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
                        "application/json": components["schemas"]["MusicArtistDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicArtistPatchRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MusicArtistDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicPlaybackSourceRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MusicPlaybackSessionDTO"];
                    };
                };
                /** @description Request Entity Too Large */
                413: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["MusicPlaybackPageDTO"];
                    };
                };
                /** @description Gone */
                410: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["MusicPlaylistPageDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicPlaylistCreateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MusicPlaylistDTO"];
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
                        "application/json": components["schemas"]["MusicPlaylistDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicPlaylistPatchRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MusicPlaylistDTO"];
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
                        "application/json": components["schemas"]["MusicPlaylistEntriesResponseDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicPlaylistEntryCreateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MusicPlaylistEntryDTO"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicPlaylistReorderRequestDTO"];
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
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["MusicTrackPageDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["MusicTrackDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicTrackPatchRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MusicTrackDTO"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicAlbumAssignmentRequestDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicDesignationRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MusicTrackDTO"];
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
                        "application/json": components["schemas"]["MusicLyricsDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MusicLyricsDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MusicLyricsDTO"];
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
                        "application/json": components["schemas"]["MusicTrackDTO"];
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
                        "application/json": components["schemas"]["ListPeopleResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["FaceClusterRebuildResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["PersonDetailDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdatePersonRequestDTO"];
                };
            };
            responses: {
                /** @description Person updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PersonDetailDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AssetQueryRequestDTO"];
                };
            };
            responses: {
                /** @description Assets listed successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["QueryAssetsResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Image Semantic Analysis unavailable */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Media token, for a request without a session */
                    mt?: string;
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
                        "image/webp": string;
                    };
                };
                /** @description The crop matches If-None-Match */
                304: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Person cover not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["SetPersonCoverRequestDTO"];
                };
            };
            responses: {
                /** @description Cover updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PersonCorrectionResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Person or face not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["EventRelationsResponseDTO"];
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
                        "application/json": components["schemas"]["ListPersonFacesResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Media token, for a request without a session */
                    mt?: string;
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
                        "image/webp": string;
                    };
                };
                /** @description The crop matches If-None-Match */
                304: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Face crop not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MoveFaceRequestDTO"];
                };
            };
            responses: {
                /** @description Face moved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PersonCorrectionResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Person or face not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["PersonCorrectionResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Person or face not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["SetPersonHiddenRequestDTO"];
                };
            };
            responses: {
                /** @description Hidden state updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PersonCorrectionResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MergePeopleRequestDTO"];
                };
            };
            responses: {
                /** @description People merged successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PersonCorrectionResponseDTO"];
                    };
                };
                /** @description Invalid request parameters */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Person not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["EventRelationsResponseDTO"];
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
    "/api/v1/processing": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get how your own files are processing
         * @description How many of the signed-in person's own assets are still being processed and how many failed. An administrator gets the same: the whole Server's work is the admin operations'.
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
                        "application/json": components["schemas"]["ProcessingStateDTO"];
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
    "/api/v1/public/shares/{token}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get public share metadata
         * @description Get a public share's de-sensitized metadata (title, who shared it, asset count, expiry, download policy). Records one view. A share with a password answers only the token its unlock operation gave, here and in every other public operation.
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
                        "Cache-Control"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PublicShareMetadataDTO"];
                    };
                };
                /** @description The share asks for its password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Share not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The share has expired or was revoked */
                410: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["PublicShareAssetListRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        "Cache-Control"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["PublicShareAssetListResponseDTO"];
                    };
                };
                /** @description The share asks for its password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Share not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The share has expired or was revoked */
                410: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/octet-stream": string;
                    };
                };
                /** @description The share asks for its password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Original downloads are not enabled for this share */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The share has expired or was revoked */
                410: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "image/jpeg": string;
                    };
                };
                /** @description The share asks for its password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The share has expired or was revoked */
                410: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "audio/mpeg": string;
                    };
                };
                /** @description Temporary Redirect */
                307: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description The share asks for its password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The share has expired or was revoked */
                410: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
    "/api/v1/public/shares/{token}/assets/{assetId}/web-version": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Download public share asset web version
         * @description Serve the web version of an asset that belongs to this share as a download: a photo's large WebP, a video's web MP4, an audio's web MP3. Requires allow_download; include_originals is not needed. An asset whose web version has not been produced answers 404: the original is never served in its place.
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
                /** @description Web version file */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "audio/mpeg": string;
                        "image/webp": string;
                        "video/mp4": string;
                    };
                };
                /** @description The share asks for its password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Downloads are not enabled for this share */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not found, or the asset has no web version yet */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The share has expired or was revoked */
                410: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "video/mp4": string;
                    };
                };
                /** @description Temporary Redirect */
                307: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content?: never;
                };
                /** @description The share asks for its password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The share has expired or was revoked */
                410: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
         * @description Serve the share's files (optionally scoped to a subset via asset_ids) as a zip archive. version picks what it holds: original (requires allow_download and include_originals) or web (requires allow_download): each asset's web version, as the web-version operation serves it. An asset whose web version has not been produced is left out of the archive, never replaced by its original. Without version the archive holds the originals when the share includes them and the web versions otherwise. No file to hold answers 404.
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
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["PublicShareDownloadRequestDTO"];
                };
            };
            responses: {
                /** @description Zip archive */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/zip": string;
                    };
                };
                /** @description Unknown version */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The share asks for its password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Downloads, or original downloads, are not enabled for this share */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The share has expired or was revoked */
                410: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
    "/api/v1/public/shares/{token}/unlock": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Unlock a public share
         * @description Exchange a share's password for a token that opens it in place of its own, for at most a day.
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UnlockPublicShareRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        "Cache-Control"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["UnlockPublicShareResponseDTO"];
                    };
                };
                /** @description Incorrect password */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Share not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The share has expired or was revoked */
                410: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Too many attempts */
                429: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RateLimitedProblemResponse"];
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
                        "application/json": components["schemas"]["RepositoryCloudStatusDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository or credential not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["StartRepositoryCloudImportRequest"];
                };
            };
            responses: {
                /** @description Import started */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["StartCloudImportResponse"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository or credential not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["BindRepositoryCloudSourceRequest"];
                };
            };
            responses: {
                /** @description Source bound and import started */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["StartCloudImportResponse"];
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
                        "application/json": components["schemas"]["AutoDetectStacksResponseDTO"];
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
                        "application/json": components["schemas"]["RestoreOperationDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description No restore operation exists */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Restore operation could not be read */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["RestoreOperationDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Restore operation not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Restore operation could not be read */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["BackupListDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Invalid backup name */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Backup not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/octet-stream": string;
                    };
                };
                /** @description Invalid backup name */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Backup not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["RestoreOperationDTO"];
                    };
                };
                /** @description Invalid backup name */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Backup not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Another restore is already in progress */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Restore could not be staged */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["RuntimeInfoDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description System settings retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SystemSettingsDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateSystemSettingsDTO"];
                };
            };
            responses: {
                /** @description System settings updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SystemSettingsDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["ValidateLLMSettingsRequestDTO"];
                };
            };
            responses: {
                /** @description LLM settings draft validated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ValidateLLMSettingsResponseDTO"];
                    };
                };
                /** @description LLM validation failed */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
    "/api/v1/settings/tailscale": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * Get Tailscale status
         * @description Return where the server's own Tailscale node stands. PATCH /api/v1/settings/system turns it on and off.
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
                /** @description Tailscale status retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["TailscaleStatusDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Stable request identifier */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["SetupPrimaryRepositoryRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        "Idempotency-Key"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["CreateRepositoryResponseDTO"];
                    };
                };
                /** @description Setup already completed, Repository conflict, or typed storage refusal */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RepositoryCreateProblemResponse"];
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
                header?: {
                    /** @description Stable request identifier */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AdoptPrimaryRepositoryRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        "Idempotency-Key"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AdoptPrimaryRepositoryResponseDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Setup already completed, target not adoptable, layout obstructed, Repository conflict, or typed storage refusal */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["SetupPrimaryTargetDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["SetupStatusDTO"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
         * @description List all share links owned by the current user, newest first. An active link carries its token, so its address can be given again.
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
                        "application/json": components["schemas"]["ListShareLinksResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
        put?: never;
        /**
         * Create a share link
         * @description Resolve a source into an asset snapshot and create a revocable, time-limited public share link, optionally behind a password.
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["CreateShareLinkRequestDTO"];
                };
            };
            responses: {
                /** @description Share link created successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["CreateShareLinkResponseDTO"];
                    };
                };
                /** @description Invalid request or source */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Source pin not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Failed to create share link */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
         * @description Get one share link's metadata, with its token while it is active.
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
                        "application/json": components["schemas"]["ShareLinkDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Share link not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Share link must be expired or revoked first */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Share link not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateShareLinkRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ShareLinkDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Share link not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["ShareLinkDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Share link not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Scientific name */
                    scientific_name?: string;
                    /** @description Common name fallback */
                    common_name?: string;
                    /** @description iNaturalist locale for localized common names and wiki summaries */
                    locale?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description Species reference retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SpeciesReferenceResponseDTO"];
                    };
                };
                /** @description Invalid query */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Species reference not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["AvailableYearsResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["CameraLensStatsResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["HeatmapResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["FocalLengthDistributionResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["TimeDistributionResponse"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal Server Error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["StorageAssessmentRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["StorageAssessmentDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Storage Location or storage folder conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RepositoryConflictProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                    /** @description Only events about this target type */
                    target_type?: string;
                    /** @description Only events about this target */
                    target_id?: string;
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
                        "application/json": components["schemas"]["ListLifecycleAuditEventsResponseDTO"];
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
                        "application/json": components["schemas"]["ListRepositoryCandidatesResponseDTO"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["OpenRepositoryCandidateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        "Idempotency-Key"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RepositoryDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Confirmation required, stale assessment, typed storage refusal, Repository conflict, or a Repository command refusal */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RepositoryCandidateProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["ResolveRepositoryCandidateRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        "Idempotency-Key"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RepositoryDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Confirmation required, stale assessment, typed storage refusal, Repository conflict, or a Repository command refusal */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RepositoryCandidateProblemResponse"];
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
                        "application/json": components["schemas"]["StorageDiagnosticsResponseDTO"];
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
                header?: {
                    /** @description Stable request identifier */
                    "Idempotency-Key"?: string;
                };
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
                        "Idempotency-Key"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["StorageLocationRemovalImpactDTO"];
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
                        "application/json": components["schemas"]["NativeHostCapabilityDTO"];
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
                        "application/json": components["schemas"]["HostActionDTO"][];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["CreateHostActionRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        "Idempotency-Key"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["HostActionDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["HostActionDTO"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["HostActionDTO"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
        /**
         * Resolve native host action conflict
         * @description Applies an explicit recovery decision after a native selection exposed an identity conflict.
         */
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["ResolveHostActionRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["HostActionDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Conflict */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Stable request identifier */
                    "Idempotency-Key"?: string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["CreateRepositoryRequestDTO"];
                };
            };
            responses: {
                /** @description Repository created successfully */
                200: {
                    headers: {
                        "Idempotency-Key"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["CreateRepositoryResponseDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository conflict or typed storage refusal (confirmation required, stale assessment, unsupported filesystem, not a mounted volume, observation unknown, permission denied, materialization required) */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RepositoryCreateProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Stable request identifier */
                    "Idempotency-Key"?: string;
                };
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["RemoveRepositoryRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        "Idempotency-Key"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["DetachRepositoryResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Action withheld by the role-aware policy (the Primary is protected), Repository busy, or a reused Idempotency-Key with another payload */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RepositoryCommandProblemResponse"];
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
                        "application/json": components["schemas"]["RepositoryRemovalImpactDTO"];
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
                        "application/json": components["schemas"]["RepositoryRecoveryDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository unavailable; or Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Stable request identifier */
                    "Idempotency-Key"?: string;
                };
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
                        "application/json": components["schemas"]["RepositoryRecoveryItemDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description The item is not deletable from the inventory */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository unavailable; or Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/octet-stream": string;
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Repository unavailable; or Repository busy: a storage command holds the Repository; retry after Retry-After */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                header?: {
                    /** @description Stable request identifier */
                    "Idempotency-Key"?: string;
                };
                path: {
                    /** @description Repository UUID */
                    id: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["RenameRepositoryRequestDTO"];
                };
            };
            responses: {
                /** @description OK */
                200: {
                    headers: {
                        "Idempotency-Key"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RenameRepositoryResponseDTO"];
                    };
                };
                /** @description Bad Request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Not Found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Action withheld by the role-aware policy, Repository busy, ownership held elsewhere, identity mismatch, or a reused Idempotency-Key with another payload */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["RepositoryCommandProblemResponse"];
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
                        "application/json": components["schemas"]["RepositoryScanRunListDTO"];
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
            requestBody?: never;
            responses: {
                /** @description Repository scan queued successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RepositoryScanQueuedDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["RepositoryScanRunDTO"];
                    };
                };
                /** @description No scan run found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["RepositoryScanRunDTO"];
                    };
                };
                /** @description Scan operation not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["RepositoryScanRunDTO"];
                    };
                };
                /** @description Scan operation not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "Content-Disposition"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["StorageSupportBundleDTO"];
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
                        "application/json": components["schemas"]["StorageTargetsResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
                        "application/json": components["schemas"]["StorageViewResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description Users retrieved successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ListUsersResponseDTO"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["ChangePasswordRequestDTO"];
                };
            };
            responses: {
                /** @description Password updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SuccessResponse"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Current password is incorrect */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["UpdateOwnProfileRequestDTO"];
                };
            };
            responses: {
                /** @description Profile updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["UserDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
            };
        };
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
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AdminUpdateUserRequestDTO"];
                };
            };
            responses: {
                /** @description User updated successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["UserDTO"];
                    };
                };
                /** @description Invalid request data */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description User not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description User already exists */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
            requestBody?: never;
            responses: {
                /** @description User access reset successfully */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ResetAccessResponseDTO"];
                    };
                };
                /** @description Invalid request */
                400: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Unauthorized */
                401: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Forbidden */
                403: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description User not found */
                404: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
                    };
                };
                /** @description Internal server error */
                500: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/problem+json": components["schemas"]["ProblemResponse"];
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
}
export type webhooks = Record<string, never>;
export interface components {
    schemas: {
        AboutBlankProblem: {
            /** Format: uri */
            instance: string;
            status: number;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "about:blank";
        };
        AddAssetTagRequestDTO: {
            /** @example vacation */
            tag_name: string;
        };
        AddAssetToAlbumRequestDTO: {
            /** Format: int32 */
            position?: number | null;
        };
        AdminUpdateUserRequestDTO: {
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
        AdmissionDecisionDTO: {
            /** @example true */
            allowed: boolean;
            /**
             * @example [
             *       "offline",
             *       "paused"
             *     ]
             */
            reasons: string[];
        };
        AdoptPrimaryRepositoryRequestDTO: {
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
        AdoptPrimaryRepositoryResponseDTO: {
            acknowledged_risks: string[];
            /**
             * @example [
             *       ".lumilio"
             *     ]
             */
            layout_repaired?: string[];
            recovery?: components["schemas"]["SetupPrimaryRecoveryDTO"];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            recovery_receipt_id?: string;
            replayed: boolean;
            repository: components["schemas"]["RepositoryDTO"];
        };
        AgentCancelRequest: {
            /** Format: uuid */
            run_id: string;
            thread_id: string;
        };
        AgentCancelResponse: {
            run_id: string;
            /** @enum {string} */
            status: "cancel_requested" | "cancelled" | "completed" | "failed";
            thread_id: string;
        };
        AgentChatRequest: {
            context?: components["schemas"]["ContextItem"][];
            mentions?: components["schemas"]["MentionItem"][];
            /** @enum {string} */
            mode: "free" | "review" | "organize" | "analyze" | "curate";
            query: string;
            thread_id?: string;
        };
        AgentDateRangeDTO: {
            /** Format: date-time */
            from: string;
            /** Format: date-time */
            to: string;
        };
        AgentEffectStatusResponse: {
            effect_id: string;
            receipt?: components["schemas"]["EffectReceipt"];
            /** @enum {string} */
            status: "pending" | "committed" | "rejected" | "cancelled" | "failed";
        };
        AgentFacetBucket: {
            /** @example 2025-04 */
            bucket: string;
            /**
             * Format: int64
             * @example 12
             */
            count: number;
        };
        AgentMusicRefDTO: {
            /** Format: int64 */
            total: number;
            tracks: components["schemas"]["MusicTrackDTO"][];
            truncated: boolean;
        };
        AgentNameCountDTO: {
            /**
             * Format: int64
             * @example 42
             */
            count: number;
            /** @example Kyoto */
            name: string;
        };
        AgentOperationFailedProblem: {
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
        AgentOperationFailedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/agent/operation-failed";
        };
        AgentPinDTO: {
            /**
             * Format: int64
             * @example 24
             */
            count: number;
            /** Format: date-time */
            created_at: string;
            facets?: components["schemas"]["AgentRefFacetsDTO"];
            fallback_reason?: string;
            /** @enum {string} */
            hydration_source?: "live_replay" | "frozen_snapshot" | "frozen_fallback";
            /** Format: date-time */
            last_successful_refresh_at?: string;
            layout: components["schemas"]["AgentPinLayoutDTO"];
            /**
             * @example frozen
             * @enum {string}
             */
            mode: "frozen" | "live";
            /** @example 7d4df41e-9aa2-4d44-9a3d-111111111111 */
            pin_id: string;
            summary?: string;
            /** @example Kyoto 2025 */
            title: string;
            truncated?: boolean;
            /** @example cover_card */
            widget: string;
        };
        AgentPinLayoutDTO: {
            /**
             * Format: int64
             * @example 4
             */
            h?: number;
            /**
             * Format: int64
             * @example 4
             */
            w?: number;
            /**
             * Format: int64
             * @example 0
             */
            x?: number;
            /**
             * Format: int64
             * @example 0
             */
            y?: number;
        };
        AgentPinLayoutItemDTO: {
            /** Format: int64 */
            h?: number;
            pin_id: string;
            /** Format: int64 */
            w?: number;
            /** Format: int64 */
            x?: number;
            /** Format: int64 */
            y?: number;
        };
        AgentQualityStatsDTO: {
            /**
             * Format: double
             * @example 5.1
             */
            p25: number;
            /**
             * Format: double
             * @example 5.7
             */
            p50: number;
            /**
             * Format: double
             * @example 6.3
             */
            p75: number;
            /**
             * Format: double
             * @example 7
             */
            p90: number;
            /**
             * Format: int64
             * @example 318
             */
            scored: number;
            /**
             * Format: int64
             * @example 2
             */
            unscored: number;
        };
        AgentRefAssetsDTO: {
            assets: components["schemas"]["AssetDTO"][];
            pagination: components["schemas"]["PaginationDTO"];
            /**
             * Format: int64
             * @example 97
             */
            total: number;
        };
        AgentRefDTO: {
            /**
             * Format: int64
             * @example 97
             */
            count: number;
            /** Format: date-time */
            created_at: string;
            facets?: components["schemas"]["AgentRefFacetsDTO"];
            /** @example combine */
            op?: string;
            /** @example r3_kyoto */
            ref_id: string;
            truncated?: boolean;
        };
        AgentRefFacetsDTO: {
            cameras?: components["schemas"]["AgentNameCountDTO"][];
            /** Format: int64 */
            count: number;
            date_range?: components["schemas"]["AgentDateRangeDTO"];
            focal_lengths?: components["schemas"]["AgentNameCountDTO"][];
            histogram?: components["schemas"]["AgentFacetBucket"][];
            /**
             * @example day
             * @enum {string}
             */
            histogram_granularity?: "hour" | "day" | "month" | "year";
            lenses?: components["schemas"]["AgentNameCountDTO"][];
            /** Format: int64 */
            liked_count?: number;
            quality?: components["schemas"]["AgentQualityStatsDTO"];
            rating_dist?: number[];
            top_people?: components["schemas"]["AgentNameCountDTO"][];
            top_places?: components["schemas"]["AgentNameCountDTO"][];
            types?: {
                [key: string]: number;
            };
        };
        AgentResumeRequest: {
            targets: {
                [key: string]: unknown;
            };
            thread_id: string;
        };
        AlbumAssetDTO: {
            /** Format: date-time */
            added_time?: string;
            asset_id: string;
            /** Format: int32 */
            capture_offset_minutes?: number;
            colors?: components["schemas"]["AssetColorsDTO"];
            content_id: string;
            /** Format: double */
            duration: number | null;
            /** Format: int64 */
            file_size?: number;
            /** Format: double */
            gps_latitude?: number;
            /** Format: double */
            gps_longitude?: number;
            hash?: string;
            /** Format: int32 */
            height: number | null;
            /** @enum {string} */
            lifecycle_state: "active" | "missing" | "trashed";
            liked?: boolean;
            mime_type: string;
            original_filename: string;
            /** Format: int32 */
            owner_id: number | null;
            /** Format: int32 */
            position?: number;
            /** Format: int32 */
            rating?: number;
            species_predictions?: components["schemas"]["SpeciesPredictionMeta"][];
            specific_metadata: components["schemas"]["PhotoSpecificMetadata"] | components["schemas"]["VideoSpecificMetadata"] | components["schemas"]["AudioSpecificMetadata"];
            stack?: components["schemas"]["StackPreviewDTO"];
            status: components["schemas"]["AssetStatusDTO"];
            /** Format: date-time */
            taken_time?: string;
            type: string;
            /** Format: date-time */
            upload_time: string;
            /** Format: int32 */
            width: number | null;
        };
        AlbumAssetsResponseDTO: {
            /** Format: int64 */
            album_id: number;
            assets: components["schemas"]["AlbumAssetDTO"][];
            /** Format: int64 */
            count: number;
        };
        AssetAlbumDTO: {
            /** Format: date-time */
            added_time?: string;
            /** Format: int32 */
            album_id: number;
            album_name: string;
            album_type: string;
            /** Format: int64 */
            asset_count: number;
            cover_asset_id: string | null;
            /** Format: date-time */
            created_at: string;
            description: string | null;
            display_cover_asset_id?: string;
            /** Format: int32 */
            position?: number;
            /** Format: date-time */
            updated_at: string;
            /** Format: int32 */
            user_id: number;
        };
        AssetAlbumRefDTO: {
            /** Format: date-time */
            added_time?: string;
            /** Format: int32 */
            album_id: number;
            album_name: string;
            /** Format: int32 */
            position?: number;
        };
        AssetAlbumsResponseDTO: {
            albums: components["schemas"]["AssetAlbumDTO"][];
            asset_id: string;
            /** Format: int64 */
            count: number;
        };
        AssetColorsDTO: {
            /** @example #8a7f6b */
            average: string;
            /** @example #4c4a33 */
            bottom: string;
            /** @example #9db4c8 */
            top: string;
        };
        AssetDTO: {
            asset_id: string;
            /** Format: int32 */
            capture_offset_minutes?: number;
            colors?: components["schemas"]["AssetColorsDTO"];
            content_id: string;
            /** Format: double */
            duration: number | null;
            /** Format: int64 */
            file_size?: number;
            /** Format: double */
            gps_latitude?: number;
            /** Format: double */
            gps_longitude?: number;
            hash?: string;
            /** Format: int32 */
            height: number | null;
            /** @enum {string} */
            lifecycle_state: "active" | "missing" | "trashed";
            liked?: boolean;
            mime_type: string;
            original_filename: string;
            /** Format: int32 */
            owner_id: number | null;
            /** Format: int32 */
            rating?: number;
            species_predictions?: components["schemas"]["SpeciesPredictionMeta"][];
            specific_metadata: components["schemas"]["PhotoSpecificMetadata"] | components["schemas"]["VideoSpecificMetadata"] | components["schemas"]["AudioSpecificMetadata"];
            stack?: components["schemas"]["StackPreviewDTO"];
            status: components["schemas"]["AssetStatusDTO"];
            /** Format: date-time */
            taken_time?: string;
            type: string;
            /** Format: date-time */
            upload_time: string;
            /** Format: int32 */
            width: number | null;
        };
        AssetDeleteImpactDTO: {
            /** Format: int64 */
            assets: number;
            /** Format: int64 */
            bytes: number;
            /** Format: int64 */
            files: number;
            repositories: components["schemas"]["AssetImpactRepositoryDTO"][];
            /** Format: int64 */
            retention_days: number;
        };
        AssetDetailDTO: {
            albums?: components["schemas"]["AssetAlbumRefDTO"][];
            asset_id: string;
            /** Format: int32 */
            capture_offset_minutes?: number;
            colors?: components["schemas"]["AssetColorsDTO"];
            content_id: string;
            /** Format: double */
            duration: number | null;
            face_result?: components["schemas"]["AssetFaceResultDTO"];
            /** Format: int64 */
            file_size?: number;
            /** Format: double */
            gps_latitude?: number;
            /** Format: double */
            gps_longitude?: number;
            hash?: string;
            /** Format: int32 */
            height: number | null;
            /** @enum {string} */
            lifecycle_state: "active" | "missing" | "trashed";
            liked?: boolean;
            mime_type: string;
            ocr_result?: components["schemas"]["AssetOCRResultDTO"];
            original_filename: string;
            /** Format: int32 */
            owner_id: number | null;
            placement?: components["schemas"]["AssetPlacementDTO"];
            /** Format: int32 */
            rating?: number;
            species_predictions?: components["schemas"]["SpeciesPredictionMeta"][];
            specific_metadata: components["schemas"]["PhotoSpecificMetadata"] | components["schemas"]["VideoSpecificMetadata"] | components["schemas"]["AudioSpecificMetadata"];
            stack?: components["schemas"]["StackPreviewDTO"];
            status: components["schemas"]["AssetStatusDTO"];
            tags?: components["schemas"]["AssetTagDTO"][];
            /** Format: date-time */
            taken_time?: string;
            thumbnails?: components["schemas"]["AssetThumbnailDTO"][];
            type: string;
            /** Format: date-time */
            upload_time: string;
            /** Format: int32 */
            width: number | null;
        };
        AssetExifResponseDTO: {
            asset_id: string;
            exif_raw: {
                [key: string]: unknown;
            };
        };
        AssetFaceItemDTO: {
            age_group?: string;
            bounding_box?: Record<string, never>;
            /** Format: int32 */
            cluster_id?: number;
            cluster_name?: string;
            /** Format: double */
            confidence?: number;
            ethnicity?: string;
            expression?: string;
            face_id?: string;
            gender?: string;
            /** Format: int64 */
            id: number;
            is_primary?: boolean;
        };
        AssetFaceResultDTO: {
            /** Format: date-time */
            created_at?: string;
            faces: components["schemas"]["AssetFaceItemDTO"][];
            model_id: string;
            /** Format: int32 */
            processing_time_ms?: number;
            /** Format: int32 */
            total_faces?: number;
            /** Format: date-time */
            updated_at?: string;
        };
        AssetFilterDTO: {
            /**
             * Format: int64
             * @example 123
             */
            album_id?: number;
            /** @example Canon EOS R5 */
            camera_model?: string;
            date?: components["schemas"]["DateRangeDTO"];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            event_id?: string;
            filename?: components["schemas"]["FilenameFilterDTO"];
            /** @example inbox/2026/05 */
            folder_path?: string;
            /** @example true */
            folder_recursive?: boolean;
            /** @example EF 50mm f/1.8 */
            lens?: string;
            /**
             * @example active
             * @enum {string}
             */
            lifecycle_state?: "active" | "missing" | "trashed";
            /** @example true */
            liked?: boolean;
            location?: components["schemas"]["LocationBBoxDTO"];
            media_item?: components["schemas"]["MediaItemFilterDTO"];
            /**
             * Format: int32
             * @example 123
             */
            owner_id?: number;
            /**
             * Format: int32
             * @example 42
             */
            person_id?: number;
            /** @example eyJuIjoia3lvdG8iLCJyIjoia3lvdG8iLCJjIjoiamFwYW4ifQ */
            place_key?: string;
            /**
             * Format: int64
             * @example 5
             */
            rating?: number;
            /**
             * @description A region of the map of meaning (/lumen/map), those inside it included
             * @example 550e8400-e29b-41d4-a716-446655440000
             */
            region_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            stack?: components["schemas"]["StackFilterDTO"];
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
             * @example [
             *       "PHOTO",
             *       "VIDEO"
             *     ]
             */
            types?: string[];
        };
        AssetImpactRepositoryDTO: {
            id: string;
            name: string;
        };
        AssetIndexingRebuildStatusDTO: {
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id: string;
            /**
             * @example pending
             * @enum {string}
             */
            state: "pending" | "completed" | "failed";
            /** @example attempts_exhausted */
            terminal_error?: string;
        };
        AssetIndexingStatsResponseDTO: {
            /**
             * Format: int64
             * @example 2400
             */
            photo_total: number;
            /**
             * Format: int64
             * @example 1
             */
            reindex_jobs: number;
            tasks: components["schemas"]["AssetIndexingTaskSetStatsDTO"];
            /**
             * Format: int64
             * @example 120
             */
            video_total: number;
        };
        AssetIndexingTaskSetStatsDTO: {
            bioclip: components["schemas"]["AssetIndexingTaskStatsDTO"];
            face: components["schemas"]["AssetIndexingTaskStatsDTO"];
            ocr: components["schemas"]["AssetIndexingTaskStatsDTO"];
            semantic: components["schemas"]["AssetIndexingTaskStatsDTO"];
            video_semantic: components["schemas"]["AssetIndexingTaskStatsDTO"];
        };
        AssetIndexingTaskStatsDTO: {
            /**
             * Format: int64
             * @example 1200
             */
            indexed_count: number;
            /**
             * Format: int64
             * @example 12
             */
            queued_jobs: number;
            /**
             * Format: int64
             * @example 2400
             */
            total_count: number;
        };
        AssetLifecycleResultDTO: {
            /** Format: int64 */
            assets: number;
            /** Format: int64 */
            bytes: number;
            /** Format: int64 */
            entries: number;
            /** Format: int64 */
            files: number;
            renamed: components["schemas"]["AssetRestoredPathDTO"][];
        };
        AssetListResponseDTO: {
            assets: components["schemas"]["AssetDTO"][];
            /**
             * Format: int64
             * @example 20
             */
            limit: number;
            /**
             * Format: int64
             * @example 0
             */
            offset: number;
            /**
             * Format: int64
             * @example 150
             */
            total?: number;
        };
        AssetMapPointDTO: {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id: string;
            /**
             * Format: double
             * @example 37.7749
             */
            gps_latitude: number;
            /**
             * Format: double
             * @example -122.4194
             */
            gps_longitude: number;
            /** @example IMG_1234.HEIC */
            original_filename: string;
            /** @example San Francisco */
            place_name?: string;
            /**
             * Format: date-time
             * @example 2026-02-09T08:30:00Z
             */
            taken_time?: string;
            /**
             * Format: date-time
             * @example 2026-02-10T12:00:00Z
             */
            upload_time: string;
        };
        AssetMapPointListResponseDTO: {
            /**
             * Format: int64
             * @example 1000
             */
            limit: number;
            /**
             * Format: int64
             * @example 0
             */
            offset: number;
            points: components["schemas"]["AssetMapPointDTO"][];
            /**
             * Format: int64
             * @example 1500
             */
            total?: number;
        };
        AssetMissingProblem: {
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
        AssetMissingProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/asset/missing";
        };
        AssetOCRResultDTO: {
            /** Format: date-time */
            created_at?: string;
            model_id: string;
            /** Format: int32 */
            processing_time_ms?: number;
            text_items: components["schemas"]["AssetOCRTextItemDTO"][];
            /** Format: int32 */
            total_count?: number;
            /** Format: date-time */
            updated_at?: string;
        };
        AssetOCRTextItemDTO: {
            /** Format: double */
            area_pixels?: number;
            bounding_box?: Record<string, never>;
            /** Format: double */
            confidence?: number;
            /** Format: int64 */
            id: number;
            text_content: string;
            /** Format: int32 */
            text_length?: number;
        };
        AssetOfflineProblem: {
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
        AssetOfflineProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/asset/offline";
        };
        AssetPlacementDTO: {
            is_primary: boolean;
            /** @example 2025/03/IMG_0001.jpg */
            path: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id: string;
            /** @example Family */
            repository_name: string;
        };
        AssetPurgeRequestDTO: {
            asset_ids?: string[];
            /** @description Must be true */
            confirm: boolean;
            repository_id?: string;
        };
        AssetQueryRequestDTO: {
            filter?: components["schemas"]["AssetFilterDTO"];
            pagination?: components["schemas"]["PaginationDTO"];
            /** @example sunset photo */
            query?: string;
            /**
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
        AssetRestoredPathDTO: {
            asset_id: string;
            original_path: string;
            restored_path: string;
        };
        AssetRetentionAcceptedDTO: {
            /**
             * Format: int64
             * @example 3
             */
            entries: number;
        };
        AssetSelectionDTO: {
            asset_ids: string[];
        };
        AssetSidecarResponseDTO: {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id: string;
            /** @example true */
            exists: boolean;
            sidecar: components["schemas"]["LumilioSidecarV1DTO"];
        };
        AssetStatusDTO: {
            /**
             * @example processing
             * @enum {string}
             */
            state: "processing" | "completed" | "failed";
        };
        AssetTagDTO: {
            /** Format: double */
            confidence?: number;
            source?: string;
            /** Format: int32 */
            tag_id: number;
            tag_name: string;
        };
        AssetTagsResponseDTO: {
            tags: components["schemas"]["AssetTagDTO"][];
        };
        AssetThumbnailDTO: {
            mime_type: string;
            size: string;
            /** Format: int64 */
            thumbnail_id: number;
        };
        AssetTimelineBucketDTO: {
            /**
             * Format: int64
             * @example 142
             */
            count: number;
            /** @example 2025-11 */
            month: string;
            /**
             * Format: int64
             * @example 0
             */
            offset: number;
        };
        AssetTimelineRequestDTO: {
            filter?: components["schemas"]["AssetFilterDTO"];
            /** @example sunset photo */
            query?: string;
            /**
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
        AssetTimelineResponseDTO: {
            buckets: components["schemas"]["AssetTimelineBucketDTO"][];
            /**
             * Format: int64
             * @example 1240
             */
            total_visible: number;
        };
        AssetTrashHoldsDTO: {
            asset_ids: string[];
            /**
             * Format: int64
             * @example 3
             */
            count: number;
            /**
             * Format: int64
             * @example 30
             */
            retention_days: number;
        };
        AssetTrashedProblem: {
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
        AssetTrashedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/asset/trashed";
        };
        AssetTypesResponseDTO: {
            types: ("PHOTO" | "VIDEO" | "AUDIO")[];
        };
        AudioSpecificMetadata: {
            /** @example Album Title */
            album?: string;
            /** @example John Doe */
            album_artist?: string;
            album_artist_ids?: string[];
            album_artists?: string[];
            /** @example John Doe */
            artist?: string;
            artist_ids?: string[];
            artists?: string[];
            /**
             * Format: int64
             * @example 128000
             */
            bitrate?: number;
            /**
             * Format: int64
             * @example 2
             */
            channels?: number;
            /** @example AAC */
            codec?: string;
            compilation?: boolean;
            /** @example Song Description */
            description?: string;
            /** Format: int64 */
            disc_number?: number;
            /** Format: int64 */
            disc_total?: number;
            edition?: string;
            /** @example Pop */
            genre?: string;
            release_date?: string;
            release_id?: string;
            release_precision?: string;
            /**
             * Format: int64
             * @example 44100
             */
            sample_rate?: number;
            /** @example Song Title */
            title?: string;
            /** Format: int64 */
            track_number?: number;
            /** Format: int64 */
            track_total?: number;
            /**
             * Format: int64
             * @example 2023
             */
            year?: number;
        };
        AuthAuthenticationRequiredProblem: {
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
        AuthAuthenticationRequiredProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/authentication-required";
        };
        AuthInvalidCredentialsProblem: {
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
        AuthInvalidCredentialsProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/invalid-credentials";
        };
        AuthMfaInvalidProblem: {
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
        AuthMfaInvalidProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/mfa-invalid";
        };
        AuthPasskeyUnavailableProblem: {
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
        AuthPasskeyUnavailableProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/passkey-unavailable";
        };
        AuthPermissionDeniedProblem: {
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
        AuthPermissionDeniedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/permission-denied";
        };
        AuthRateLimitedProblem: {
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
        AuthRateLimitedProblemReference: {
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
        AuthResponseDTO: {
            bootstrap_admin?: boolean;
            csrfToken?: string;
            /** Format: date-time */
            expiresAt?: string;
            mfa_methods?: string[];
            mfa_token?: string;
            password_change_token?: string;
            requires_mfa: boolean;
            requires_password_change: boolean;
            token?: string;
            user?: components["schemas"]["UserDTO"];
        };
        AuthSessionExpiredProblem: {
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
        AuthSessionExpiredProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/session-expired";
        };
        AuthUntrustedOriginProblem: {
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
        AuthUntrustedOriginProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/auth/untrusted-origin";
        };
        AutoDetectStacksResponseDTO: {
            repository_id: string;
            /** Format: int64 */
            stacks_created: number;
        };
        AvailableYearsResponse: {
            counts: components["schemas"]["YearCountDTO"][];
            years: number[];
        };
        BackupEntryDTO: {
            /** @example 1.2.3 */
            app_version: string;
            /** Format: date-time */
            created_at: string;
            /** @example 20260711T020000.000000Z-library.sqlite3 */
            name: string;
            restore_point: boolean;
            /**
             * Format: int64
             * @example 1048576
             */
            size_bytes: number;
            /** @example 3.50.4 */
            sqlite_version: string;
        };
        BackupListDTO: {
            backups: components["schemas"]["BackupEntryDTO"][];
        };
        BackupRestoreFailedProblem: {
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
        BackupRestoreFailedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/backup/restore-failed";
        };
        BackupSettingsDTO: {
            enabled: boolean;
            /**
             * Format: int32
             * @example 24
             */
            interval_hours: number;
            /**
             * Format: int32
             * @example 14
             */
            keep_last: number;
        };
        BatchUploadResponseDTO: {
            results: components["schemas"]["BatchUploadResultDTO"][];
        };
        BatchUploadResultDTO: {
            content_hash: string;
            file_name?: string;
            message?: string;
            problem?: components["schemas"]["ProblemReference"];
            receipt_id?: string;
            session_id?: string;
            /** Format: int64 */
            size?: number;
            status?: string;
            success: boolean;
        };
        BindRepositoryCloudSourceRequest: {
            /** Format: uuid */
            credential_id: string;
            remote_scope?: {
                [key: string]: string;
            };
        };
        BootstrapAppNotInitializedProblem: {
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
        BootstrapAppNotInitializedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/bootstrap/app-not-initialized";
        };
        BrowseItemDTO: {
            /**
             * Format: int32
             * @example 12500
             */
            best_ts_ms?: number;
            /** @example media:550e8400-e29b-41d4-a716-446655440000 */
            id: string;
            media_item?: components["schemas"]["BrowseMediaItemDTO"];
            stack?: components["schemas"]["BrowseStackDTO"];
            /**
             * @example media_item
             * @enum {string}
             */
            type: "media_item" | "stack";
        };
        BrowseMediaItemDTO: {
            composition: components["schemas"]["MediaCompositionDTO"];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            media_item_id: string;
            /**
             * @example photo
             * @enum {string}
             */
            media_kind: "photo" | "video" | "audio";
            primary_asset: components["schemas"]["AssetDTO"];
            stack?: components["schemas"]["StackPreviewDTO"];
        };
        BrowseStackDTO: {
            cover: components["schemas"]["BrowseMediaItemDTO"];
            matched_members?: components["schemas"]["BrowseStackMemberDTO"][];
            members: components["schemas"]["BrowseStackMemberDTO"][];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            stack_id: string;
            /**
             * @example burst
             * @enum {string}
             */
            stack_kind: "burst" | "manual";
        };
        BrowseStackMemberDTO: {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            media_item_id: string;
            /** @example 550e8400-e29b-41d4-a716-446655440001 */
            primary_asset_id: string;
        };
        BrowserCapabilitiesDTO: {
            /** @example http://192.168.1.20:6680 */
            current_origin: string;
            /** @example true */
            insecure_transport: boolean;
            /** @example false */
            passkey_available: boolean;
            /** @enum {string} */
            passkey_unavailable_reason?: "disabled" | "secure_origin_required" | "domain_required" | "invalid_request_origin";
        };
        CSRFTokenDTO: {
            csrfToken: string;
        };
        CameraLensCombination: {
            camera_model: string;
            /** Format: int64 */
            count: number;
            lens_model: string;
        };
        CameraLensStatsResponse: {
            data: components["schemas"]["CameraLensCombination"][];
            /** Format: int64 */
            total: number;
        };
        CapabilitiesResponseDTO: {
            llm: components["schemas"]["LLMCapabilitiesDTO"];
            ml: components["schemas"]["MLCapabilitiesDTO"];
            tailscale: components["schemas"]["TailscaleCapabilitiesDTO"];
        };
        ChangePasswordRequestDTO: {
            current_password: string;
            new_password: string;
        };
        ClassifierPreviewMatchDTO: {
            asset_id: string;
            /** Format: double */
            score: number;
        };
        ClassifierPreviewRequestDTO: {
            /** Format: int64 */
            limit?: number;
            negative_prompts?: string[];
            /** @description At least one prompt; none may be empty */
            positive_prompts: string[];
            /** Format: double */
            threshold?: number;
        };
        ClassifierPreviewResponseDTO: {
            /** Format: int64 */
            count: number;
            matches: components["schemas"]["ClassifierPreviewMatchDTO"][];
        };
        CloudAuthChallengeDTO: {
            /** @example cloudProvider.icloud.challenge.sms.description */
            description: string;
            fields: components["schemas"]["CloudProviderFieldDTO"][];
            params?: {
                [key: string]: string;
            };
            /** @example cloudProvider.icloud.challenge.sms.title */
            title: string;
            /** @example verification_code */
            type: string;
        };
        CloudCredentialDTO: {
            /** Format: date-time */
            created_at: string;
            /** @example Personal cloud account */
            display_name: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id: string;
            /** @example u***r@example.com */
            masked_identity: string;
            /**
             * Format: int32
             * @example 123
             */
            owner_id: number;
            /** @example icloud */
            provider: string;
            /** @example cloudProvider.icloud.title */
            provider_title: string;
            public_config?: {
                [key: string]: string;
            };
            /** @example connected */
            status: string;
            /** Format: date-time */
            updated_at: string;
        };
        CloudImportFailedProblem: {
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
        CloudImportFailedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/cloud/import-failed";
        };
        CloudImportRunDTO: {
            /** Format: date-time */
            created_at: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            credential_id: string;
            /**
             * Format: int64
             * @example 80
             */
            downloaded_count: number;
            /**
             * Format: int64
             * @example 5
             */
            failed_count: number;
            /** Format: date-time */
            finished_at?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id: string;
            /**
             * Format: int64
             * @example 75
             */
            imported_count: number;
            /**
             * Format: int32
             * @example 123
             */
            owner_id: number;
            problem?: components["schemas"]["ProblemReference"];
            /** @example icloud */
            provider: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id: string;
            /**
             * Format: int64
             * @example 40
             */
            skipped_count: number;
            /** Format: date-time */
            started_at?: string;
            /** @example running */
            status: string;
            /**
             * Format: int64
             * @example 120
             */
            total_seen: number;
            /** Format: date-time */
            updated_at: string;
        };
        CloudProviderDTO: {
            challenge_fields?: components["schemas"]["CloudProviderFieldDTO"][];
            /** @example cloudProvider.icloud.description */
            description: string;
            form_fields: components["schemas"]["CloudProviderFieldDTO"][];
            /** @example icloud */
            id: string;
            security_note?: string;
            /** @example enabled */
            status: string;
            /** @example cloudProvider.icloud.title */
            title: string;
        };
        CloudProviderFieldDTO: {
            /** @example username */
            autocomplete?: string;
            help_text?: string;
            /** @example cloudProvider.icloud.field.username */
            label: string;
            /** @example username */
            name: string;
            options?: components["schemas"]["Option"][];
            /** @example you@example.com */
            placeholder?: string;
            /** @example true */
            required: boolean;
            /** @example email */
            type: string;
        };
        CompleteRequiredPasswordChangeRequestDTO: {
            new_password: string;
            password_change_token: string;
        };
        ContextItem: {
            asset_ids?: string[];
            label?: string;
            type?: string;
        };
        CreateAgentPinRequest: {
            layout?: components["schemas"]["AgentPinLayoutDTO"];
            /** @enum {string} */
            mode?: "frozen" | "live";
            ref_id: string;
            thread_id: string;
            title?: string;
            /** @example cover_card */
            widget?: string;
        };
        CreateAlbumRequestDTO: {
            album_name: string;
            /** @description default or bio */
            album_type?: string;
            cover_asset_id?: string | null;
            description?: string | null;
        };
        CreateCloudCredentialRequest: {
            /** @example Personal cloud account */
            display_name?: string;
            inputs: {
                [key: string]: string;
            };
            /** @example icloud */
            provider: string;
        };
        CreateCloudCredentialResponse: {
            /** @example connected */
            auth_status: string;
            challenge?: components["schemas"]["CloudAuthChallengeDTO"];
            credential: components["schemas"]["CloudCredentialDTO"];
        };
        CreateHostActionRequestDTO: {
            /**
             * Format: int64
             * @example 0
             */
            expected_version?: number;
            /**
             * Format: int64
             * @example 600
             */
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
        CreateManualStackRequestDTO: {
            /**
             * @example [
             *       "550e8400-e29b-41d4-a716-446655440000",
             *       "550e8400-e29b-41d4-a716-446655440001"
             *     ]
             */
            asset_ids: string[];
        };
        CreateRepositoryRequestDTO: {
            /**
             * @example [
             *       "removable_storage",
             *       "non_default_location"
             *     ]
             */
            acknowledged_risks?: string[];
            /** @example v1.0123456789abcdef */
            assessment_token?: string;
            /** @example family-photos */
            directory_name?: string;
            /** @example Family Photos */
            name: string;
            /** @example regular */
            role?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
            /** @example date */
            storage_strategy?: string;
        };
        CreateRepositoryResponseDTO: {
            /**
             * @example [
             *       "removable_storage"
             *     ]
             */
            acknowledged_risks?: string[];
            repository: components["schemas"]["RepositoryDTO"];
        };
        CreateShareLinkRequestDTO: {
            allow_download?: boolean;
            asset_ids?: string[];
            description?: string;
            /**
             * Format: int64
             * @example 30
             */
            expires_in_days?: number;
            include_originals?: boolean;
            /** @description Asked of whoever opens the link; omitted for none */
            password?: string;
            /** @enum {string} */
            source_kind: "asset_snapshot" | "album" | "person" | "utility_query" | "pin";
            source_ref?: string;
            title: string;
        };
        CreateShareLinkResponseDTO: {
            allow_download: boolean;
            /** Format: int64 */
            asset_count: number;
            /** Format: date-time */
            created_at: string;
            description?: string;
            /** Format: date-time */
            expires_at: string;
            include_originals: boolean;
            /** Format: date-time */
            last_viewed_at?: string;
            /** @description Whether the link asks for a password */
            password_set: boolean;
            /** Format: date-time */
            revoked_at?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            share_id: string;
            /** @enum {string} */
            source_kind: "asset_snapshot" | "album" | "person" | "utility_query" | "pin";
            source_ref?: string;
            /** @enum {string} */
            status: "active" | "revoked";
            title: string;
            /** @example 7yQhF3z9k2mN8pXeR5tVwL1sJ4bC6dA0 */
            token: string;
            /** Format: date-time */
            updated_at: string;
            /** Format: int64 */
            view_count: number;
        };
        CreateUploadSessionRequestDTO: {
            client_fingerprint?: string;
            content_type?: string;
            filename: string;
            repository_id?: string;
            session_id?: string;
            /** Format: int64 */
            total_chunks: number;
            /** Format: int64 */
            total_size: number;
        };
        DateRangeDTO: {
            /** Format: date-time */
            from?: string;
            /** Format: date-time */
            to?: string;
        };
        DeliveryStatsDTO: {
            /** Format: int64 */
            available: number;
            /** Format: int64 */
            cancelled: number;
            /** Format: int64 */
            completed: number;
            /** Format: int64 */
            discarded: number;
            queues: components["schemas"]["QueueSummaryDTO"][];
            /** Format: int64 */
            retryable: number;
            /** Format: int64 */
            running: number;
            /** Format: int64 */
            scheduled: number;
        };
        DetachRepositoryResponseDTO: {
            /** @example true */
            files_preserved: boolean;
            operation: components["schemas"]["LifecycleReceiptDTO"];
        };
        DetectDuplicatesRequestDTO: {
            /**
             * Format: uuid
             * @example 550e8400-e29b-41d4-a716-446655440000
             */
            repository_id: string;
        };
        DetectDuplicatesResponseDTO: {
            /**
             * Format: int64
             * @example 18
             */
            assets_affected: number;
            /**
             * Format: int64
             * @example 4
             */
            exact_groups: number;
            /**
             * Format: date-time
             * @example 2026-05-12T08:23:45Z
             */
            generated_at: string;
            /**
             * Format: int64
             * @example 7
             */
            groups: number;
            /**
             * Format: int64
             * @example 1
             */
            mixed_groups: number;
            /**
             * Format: int64
             * @example 2
             */
            phash_groups: number;
        };
        DisableTOTPRequestDTO: {
            security_token: string;
        };
        DownloadAssetsRequestDTO: {
            asset_ids: string[];
        };
        DuplicateAssetDTO: {
            asset: components["schemas"]["AssetDTO"];
            /**
             * Format: int64
             * @example 6291456
             */
            file_size: number;
            /** @example 2025/03/IMG_0001.jpg */
            path?: string;
            /**
             * @example keeper
             * @enum {string}
             */
            role: "keeper" | "duplicate" | "candidate";
        };
        DuplicateEdgeDTO: {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id_a: string;
            /** @example 660e8400-e29b-41d4-a716-446655440001 */
            asset_id_b: string;
            /**
             * Format: double
             * @example 1
             */
            confidence: number;
            /**
             * Format: double
             * @example 0
             */
            distance: number;
            /**
             * @example exact
             * @enum {string}
             */
            method: "exact" | "phash";
        };
        DuplicateGroupDTO: {
            /**
             * Format: int32
             * @example 3
             */
            asset_count: number;
            assets: components["schemas"]["DuplicateAssetDTO"][];
            /** @example false */
            can_undo: boolean;
            /**
             * Format: date-time
             * @example 2026-05-12T08:23:45Z
             */
            detected_at: string;
            /** @example duplicates-v2 */
            detection_version: string;
            edges?: components["schemas"]["DuplicateEdgeDTO"][];
            /** @example 7c0a4220-1f15-4eb5-94e1-1f4b1d3e4f12 */
            group_id: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            keeper_asset_id?: string;
            /**
             * @example mixed
             * @enum {string}
             */
            method: "exact" | "phash" | "mixed";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            recommended_keeper_asset_id?: string;
            /**
             * Format: int64
             * @example 10485760
             */
            recoverable_bytes: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id: string;
            /**
             * Format: date-time
             * @example 2026-05-12T08:25:00Z
             */
            resolved_at?: string;
            /**
             * @example pending
             * @enum {string}
             */
            status: "pending" | "merged" | "dismissed";
            /**
             * Format: int64
             * @example 15728640
             */
            total_size: number;
        };
        DuplicateSummaryDTO: {
            /**
             * Format: int64
             * @example 0
             */
            dismissed_groups: number;
            /**
             * Format: date-time
             * @example 2026-05-12T08:23:45Z
             */
            last_detected_at?: string;
            /**
             * Format: int64
             * @example 2
             */
            merged_groups: number;
            /**
             * Format: int64
             * @example 18
             */
            pending_assets: number;
            /**
             * Format: int64
             * @example 7
             */
            pending_groups: number;
            /**
             * Format: int64
             * @example 11
             */
            recoverable_assets: number;
            /**
             * Format: int64
             * @example 68157440
             */
            recoverable_bytes: number;
        };
        EditedAssetDTO: {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id: string;
            /**
             * Format: date-time
             * @example 2026-05-26T10:00:00Z
             */
            edited_at: string;
            /** @example IMG_0001.jpg */
            original_filename: string;
        };
        EditedAssetsResponseDTO: {
            assets: components["schemas"]["EditedAssetDTO"][];
            /**
             * Format: int64
             * @example 20
             */
            limit: number;
            /**
             * Format: int64
             * @example 0
             */
            offset: number;
            /**
             * Format: int64
             * @example 7
             */
            total: number;
        };
        EffectReceipt: {
            /** Format: int64 */
            album_id?: number;
            already_committed?: boolean;
            /** Format: int64 */
            count: number;
            effect_id: string;
            message: string;
            playlist_id?: string;
            status: string;
            tool_name: string;
        };
        EnableTOTPRequestDTO: {
            code: string;
            setup_token: string;
        };
        EventAddMembersRequestDTO: {
            asset_ids: string[];
        };
        EventAssetDTO: {
            asset_id: string;
            media_item_id: string;
            /** Format: int64 */
            position: number;
        };
        EventAssetsPageDTO: {
            assets: components["schemas"]["EventAssetDTO"][];
            next_cursor?: string;
            /** Format: int64 */
            omitted_members: number;
        };
        EventDetailDTO: {
            algorithm_version: string;
            /** Format: int64 */
            canonical_media_count: number;
            cover_asset_id?: string;
            cover_media_item_id?: string;
            /** Format: int64 */
            displayable_count: number;
            /** Format: int64 */
            end_at: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            event_id: string;
            frame_asset_ids: string[];
            is_hidden: boolean;
            /** Format: int64 */
            media_count: number;
            pending_rebuild: boolean;
            place_names: string[];
            /** Format: int64 */
            projected_media_count: number;
            redirected_from?: string;
            /** Format: int64 */
            start_at: number;
            timezone?: string;
            title_override?: string;
        };
        EventListPageDTO: {
            events: components["schemas"]["EventSummaryDTO"][];
            next_cursor?: string;
            /**
             * Format: int64
             * @example 84
             */
            total: number;
        };
        EventMergeRequestDTO: {
            event_ids: string[];
            survivor_event_id: string;
        };
        EventMutationResponseDTO: {
            event: components["schemas"]["EventSummaryDTO"];
            pending_rebuild: boolean;
        };
        EventPatchRequestDTO: {
            clear_cover_override?: boolean;
            clear_title_override?: boolean;
            cover_media_item_id?: string | null;
            is_hidden?: boolean | null;
            title_override?: string | null;
        };
        EventRebuildAcceptedDTO: {
            /** Format: int32 */
            owner_id: number;
            /** Format: int64 */
            requested_revision: number;
            run_id: string;
        };
        EventRebuildRequestDTO: {
            /** Format: int32 */
            owner_id?: number | null;
        };
        EventRebuildStateRequestDTO: {
            /** Format: int32 */
            owner_id?: number | null;
            paused?: boolean;
        };
        EventRebuildStatusDTO: {
            algorithm_version: string;
            initialized: boolean;
            last_error_code?: string;
            last_failure_run_id?: string;
            last_success_run_id?: string;
            paused: boolean;
            pending: boolean;
            /** Format: int64 */
            pending_ranges: number;
            /** Format: int64 */
            published_revision: number;
            queued_run_id?: string;
            /** Format: int64 */
            revision: number;
            running_run_id?: string;
            /** Format: int64 */
            source_revision: number;
        };
        EventRelationsResponseDTO: {
            complete: boolean;
            relations: components["schemas"]["ResourceRelation"][];
            source_version: string;
        };
        EventRouteDTO: {
            points: components["schemas"]["EventRoutePointDTO"][];
        };
        EventRoutePointDTO: {
            /**
             * Format: double
             * @example 46.6242
             */
            latitude: number;
            /**
             * Format: double
             * @example 8.0414
             */
            longitude: number;
        };
        EventShareRequestDTO: {
            allow_download?: boolean;
            description?: string;
            /** Format: int64 */
            expires_in_days?: number;
            include_originals?: boolean;
            /** @description Asked of whoever opens the link; omitted for none */
            password?: string;
            title: string;
        };
        EventSplitRequestDTO: {
            before_media_item_id: string;
        };
        EventSummaryDTO: {
            /** Format: int64 */
            canonical_media_count: number;
            cover_asset_id?: string;
            cover_media_item_id?: string;
            /** Format: int64 */
            displayable_count: number;
            /** Format: int64 */
            end_at: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            event_id: string;
            frame_asset_ids: string[];
            is_hidden: boolean;
            /** Format: int64 */
            media_count: number;
            place_names: string[];
            /** Format: int64 */
            projected_media_count: number;
            redirected_from?: string;
            /** Format: int64 */
            start_at: number;
            timezone?: string;
            title_override?: string;
        };
        FaceClusterRebuildResponseDTO: {
            algorithm: string;
            /** Format: int64 */
            candidate_faces: number;
            /** Format: int64 */
            clustered_faces: number;
            /** Format: int64 */
            clusters_created: number;
            /** Format: int64 */
            clusters_reused: number;
            /** Format: int64 */
            clusters_total: number;
            /** Format: int64 */
            duration_ms: number;
            /** Format: int64 */
            noise_faces: number;
            repository_id?: string;
        };
        FeaturedAssetsResponseDTO: {
            assets: components["schemas"]["AssetDTO"][];
            /**
             * Format: int64
             * @example 240
             */
            candidate_count: number;
            /**
             * Format: int64
             * @example 8
             */
            count: number;
            /**
             * Format: date-time
             * @example 2026-02-10T12:00:00Z
             */
            generated_at_time: string;
            /** @example 2026-02-10 */
            seed: string;
            /** @example weighted_aes_v1 */
            strategy: string;
        };
        FilenameFilterDTO: {
            /**
             * @example starts_with
             * @enum {string}
             */
            operator?: "contains" | "matches" | "starts_with" | "ends_with";
            /** @example IMG_ */
            value?: string;
        };
        FocalLengthBucket: {
            /** Format: int64 */
            count: number;
            /** Format: double */
            focal_length: number;
        };
        FocalLengthDistributionResponse: {
            data: components["schemas"]["FocalLengthBucket"][];
            /** Format: int64 */
            total: number;
        };
        FolderListResponseDTO: {
            folders: components["schemas"]["FolderSummaryDTO"][];
            parent_path: string;
        };
        FolderSummaryDTO: {
            /**
             * Format: int64
             * @example 128
             */
            asset_count: number;
            /**
             * Format: int64
             * @example 0
             */
            audio_count: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            cover_asset_id?: string;
            /** Format: date-time */
            date_end?: string;
            /** Format: date-time */
            date_start?: string;
            /**
             * Format: int64
             * @example 3
             */
            depth: number;
            /** @example 05 */
            display_name: string;
            /** @example inbox/2026/05 */
            folder_path: string;
            /**
             * Format: int64
             * @example 110
             */
            photo_count: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id: string;
            /** @example Primary Repository */
            repository_name: string;
            /**
             * Format: int64
             * @example 18
             */
            video_count: number;
        };
        GeocodingSettingsDTO: {
            /** @example en */
            language: string;
            /** @example https://nominatim.openstreetmap.org/reverse */
            nominatim_endpoint: string;
            /**
             * @example disabled
             * @enum {string}
             */
            provider: "disabled" | "nominatim";
            /** @example Lumilio-Photos/1.0 */
            user_agent: string;
        };
        GetAlbumResponseDTO: {
            /** Format: int32 */
            album_id: number;
            album_name: string;
            album_type: string;
            /** Format: int64 */
            asset_count: number;
            cover_asset_id: string | null;
            /** Format: date-time */
            created_at: string;
            description: string | null;
            display_cover_asset_id?: string;
            /** Format: date-time */
            updated_at: string;
            /** Format: int32 */
            user_id: number;
        };
        HealthResponse: {
            /** @example ok */
            status: string;
            /** @example 26.1.0 */
            version: string;
        };
        HeatmapResponse: {
            data: components["schemas"]["HeatmapValue"][];
        };
        HeatmapValue: {
            /** Format: int64 */
            count: number;
            date: string;
        };
        HostActionConflictDTO: {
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
            type: "repository_identity" | "storage_location_identity" | "storage_risk";
        };
        HostActionDTO: {
            /** @example web:user:1 */
            actor: string;
            /** Format: date-time */
            completed_at?: string;
            /** Format: date-time */
            created_at: string;
            /** Format: int64 */
            expected_version?: number;
            /** Format: date-time */
            expires_at: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id: string;
            /** @example open_repository */
            kind: string;
            /** @example External Archive */
            name?: string;
            problem?: components["schemas"]["ProblemReference"];
            /** @example Open an existing photo repository */
            purpose?: string;
            refusal?: components["schemas"]["HostActionRefusalDTO"];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example web-host-action-4d4d */
            request_id: string;
            result?: components["schemas"]["HostActionResultDTO"];
            /**
             * @example pending
             * @enum {string}
             */
            status: "pending" | "running" | "needs_decision" | "succeeded" | "failed" | "cancelled" | "expired";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
            /** Format: date-time */
            updated_at: string;
        };
        HostActionRefusalDTO: {
            /**
             * @example reconnect
             * @enum {string}
             */
            action: "verify" | "rename" | "detach" | "reconnect";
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
        HostActionResultDTO: {
            conflict?: components["schemas"]["HostActionConflictDTO"];
            /** @example External Archive */
            name?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
        };
        Item: {
            asset_id?: string;
            /** Format: int64 */
            attempts?: number;
            label: string;
            /** @enum {string} */
            reason_code?: "unsupported_media" | "processing_retry_exhausted" | "processing_failed";
            subject_id: string;
            /** Format: date-time */
            updated_at: string;
        };
        ItemsPage: {
            items: components["schemas"]["Item"][];
            next_cursor?: string;
        };
        LLMCapabilitiesDTO: {
            agent_enabled: boolean;
            /**
             * @example ready
             * @enum {string}
             */
            availability: "disabled" | "not_configured" | "ready";
            configured: boolean;
            /** @example gpt-4.1-mini */
            model_name?: string;
            /** @example openai */
            provider?: string;
        };
        LLMProviderDescriptorDTO: {
            api_key_required: boolean;
            base_url_required: boolean;
            /** @example openai */
            id: string;
        };
        LLMSettingsDTO: {
            agent_enabled: boolean;
            api_key_configured: boolean;
            /** @example https://api.openai.com/v1 */
            base_url?: string;
            /** @example gpt-4.1-mini */
            model_name: string;
            /** @example openai */
            provider: string;
            supported_providers: components["schemas"]["LLMProviderDescriptorDTO"][];
        };
        LifecycleAuditEventDTO: {
            action: string;
            actor: string;
            actor_name?: string;
            /** Format: int32 */
            actor_user_id?: number;
            confirmation_type: string;
            details?: Record<string, never>;
            event_id: string;
            failure_stage?: string;
            host_instance_id?: string;
            new_path?: string;
            /** Format: date-time */
            occurred_at: string;
            old_path?: string;
            operation_id?: string;
            request_id?: string;
            result: string;
            source: string;
            target_id?: string;
            target_name?: string;
            target_type: string;
        };
        LifecycleReceiptDTO: {
            /**
             * @example rename_repository
             * @enum {string}
             */
            kind: "rename_repository" | "detach_repository";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            operation_id: string;
            /** @example false */
            replayed: boolean;
            /** @example 3f0c2d2e-8d6d-4e4e-9b3a-8d2c7b1d9f10 */
            request_id: string;
            /**
             * @example completed
             * @enum {string}
             */
            status: "completed";
        };
        ListAlbumsResponseDTO: {
            albums: components["schemas"]["GetAlbumResponseDTO"][];
            /** Format: int64 */
            limit: number;
            /** Format: int64 */
            offset: number;
            /** Format: int64 */
            total: number;
        };
        ListCloudCredentialsResponse: {
            credentials: components["schemas"]["CloudCredentialDTO"][];
        };
        ListCloudProvidersResponse: {
            providers: components["schemas"]["CloudProviderDTO"][];
        };
        ListDuplicateGroupsResponseDTO: {
            groups: components["schemas"]["DuplicateGroupDTO"][];
            /**
             * Format: int64
             * @example 20
             */
            limit: number;
            /**
             * Format: int64
             * @example 0
             */
            offset: number;
            /**
             * Format: int64
             * @example 7
             */
            total: number;
        };
        ListLifecycleAuditEventsResponseDTO: {
            events: components["schemas"]["LifecycleAuditEventDTO"][];
        };
        ListPeopleResponseDTO: {
            /** Format: int64 */
            limit: number;
            /** Format: int64 */
            offset: number;
            people: components["schemas"]["PersonSummaryDTO"][];
            /** Format: int64 */
            total: number;
        };
        ListPersonFacesResponseDTO: {
            faces: components["schemas"]["PersonFaceDTO"][];
            /** Format: int64 */
            limit: number;
            /** Format: int64 */
            offset: number;
            /** Format: int64 */
            total: number;
        };
        ListRepositoryCandidatesResponseDTO: {
            candidates: components["schemas"]["RepositoryCandidateDTO"][];
        };
        ListShareLinksResponseDTO: {
            items: components["schemas"]["ShareLinkDTO"][];
        };
        ListUsersResponseDTO: {
            /** Format: int64 */
            limit: number;
            /** Format: int64 */
            offset: number;
            /** Format: int64 */
            total: number;
            users: components["schemas"]["ManagedUserDTO"][];
        };
        LocationBBoxDTO: {
            /**
             * Format: double
             * @example -122.3
             */
            east: number;
            /**
             * Format: double
             * @example 37.9
             */
            north: number;
            /**
             * Format: double
             * @example 37.7
             */
            south: number;
            /**
             * Format: double
             * @example -122.5
             */
            west: number;
        };
        LocationClusterDTO: {
            /**
             * Format: double
             * @example 37.7749
             */
            centroid_latitude: number;
            /**
             * Format: double
             * @example -122.4194
             */
            centroid_longitude: number;
            /** @example San Francisco */
            city?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            cluster_id: string;
            /** @example United States */
            country?: string;
            /** @example resolved */
            geocode_status: string;
            /**
             * Format: date-time
             * @example 2026-02-10T12:00:00Z
             */
            geocoded_at?: string;
            /** @example 9q8yyk8 */
            geohash: string;
            /** @example San Francisco, California, United States */
            label?: string;
            /**
             * Format: int32
             * @example 42
             */
            photo_count: number;
            /**
             * Format: int32
             * @example 7
             */
            precision: number;
            /** @example nominatim */
            provider?: string;
            /** @example California */
            region?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id: string;
        };
        LocationClusterListResponseDTO: {
            clusters: components["schemas"]["LocationClusterDTO"][];
            /**
             * Format: int64
             * @example 100
             */
            limit: number;
            /**
             * Format: int64
             * @example 0
             */
            offset: number;
            /**
             * Format: int64
             * @example 150
             */
            total?: number;
        };
        LoginOptionsRequestDTO: {
            username: string;
        };
        LoginOptionsResponseDTO: {
            /** @example false */
            passkey: boolean;
            /** @example true */
            password: boolean;
        };
        LoginRequestDTO: {
            password: string;
            username: string;
        };
        LumenArrivalDTO: {
            /** Format: uuid */
            asset_id: string;
            /**
             * Format: int64
             * @description The average colour as 0xRRGGBB, -1 while it is not known
             */
            color: number;
            /** Format: uuid */
            region_id?: string;
            /** Format: int64 */
            x: number;
            /** Format: int64 */
            y: number;
        };
        LumenArrivalsDTO: {
            assets: components["schemas"]["LumenArrivalDTO"][];
            /** Format: int64 */
            cursor: number;
            /** Format: int64 */
            revision: number;
        };
        LumenAssetDetailDTO: {
            /** Format: uuid */
            asset_id: string;
            /** Format: int64 */
            faces: number;
            name: string;
            /** @description Up to five assets of the map, the nearest in meaning first */
            neighbours: components["schemas"]["LumenNeighbourDTO"][];
            /**
             * Format: uuid
             * @description The deepest region it is in
             */
            region_id?: string;
            species: string[];
            /** @description The start of the text read in it */
            text?: string;
        };
        LumenAssetRegionDTO: {
            /** @description The name the user gave it */
            custom_name?: string;
            /** @description The user hid its name */
            hidden: boolean;
            /** Format: uuid */
            id: string;
            name?: components["schemas"]["LumenRegionTitleDTO"];
        };
        LumenAssetRegionsDTO: {
            regions: components["schemas"]["LumenAssetRegionDTO"][];
        };
        LumenBackendStatusDTO: {
            /** Format: int64 */
            consecutive_failures: number;
            last_error_code?: string;
            /** @enum {string} */
            last_outcome?: "success" | "failed" | "timed_out" | "cancelled";
            /** Format: date-time */
            last_scan_completed_at?: string;
            /** Format: date-time */
            last_scan_started_at?: string;
            /** Format: date-time */
            last_scan_succeeded_at?: string;
            /** Format: int64 */
            matched_count: number;
            /** Format: date-time */
            next_scan_at?: string;
            /** Format: int64 */
            rejected_count: number;
            source: string;
            /** @enum {string} */
            state: "disabled" | "starting" | "healthy" | "degraded";
        };
        LumenImageSemanticAnalysisUnavailableProblem: {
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
        LumenImageSemanticAnalysisUnavailableProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/lumen/image-semantic-analysis-unavailable";
        };
        LumenMapAssetsDTO: {
            /** @description The average colour as 0xRRGGBB, -1 while it is not known */
            colors: number[];
            ids: string[];
            /** @description The index in regions of the deepest region the asset is in, -1 for none */
            regions: number[];
            /** @description Millionths of the map's width, from the left */
            x: number[];
            /** @description Millionths of the map's height, from the top */
            y: number[];
        };
        LumenMapDTO: {
            assets: components["schemas"]["LumenMapAssetsDTO"];
            /** Format: date-time */
            computed_at?: string;
            /**
             * Format: int64
             * @description Where arrivals continue
             */
            cursor: number;
            /** @description Parents before their children */
            regions: components["schemas"]["LumenRegionDTO"][];
            /**
             * Format: int64
             * @description 0 while there is no map
             */
            revision: number;
        };
        LumenNeighbourDTO: {
            /** Format: uuid */
            asset_id: string;
            name: string;
        };
        LumenNodeRuntimeDTO: {
            /** @enum {string} */
            compatibility: "pending" | "compatible" | "incompatible";
            endpoint: string;
            error_code?: string;
            id: string;
            /** Format: date-time */
            last_observed_at?: string;
            /**
             * Format: double
             * @description Pictures finished a minute over the last five minutes, by the node's busiest task, a video counting for each frame read of it; absent when several nodes could have done the work
             */
            rate_per_minute?: number;
            sources: string[];
            tasks: components["schemas"]["LumenNodeTaskDTO"][];
            /** @enum {string} */
            transport: "connecting" | "ready" | "unavailable";
            version?: string;
        };
        LumenNodeTaskDTO: {
            model: string;
            /** @enum {string} */
            task: "semantic_image_embed" | "semantic_text_embed" | "bioclip_classify" | "ocr" | "face_recognition";
        };
        LumenRegionDTO: {
            /**
             * Format: int64
             * @description Its assets, those of its children included
             */
            count: number;
            /** @description The name the user gave it */
            custom_name?: string;
            /** @description The user hid its name */
            hidden: boolean;
            /** Format: uuid */
            id: string;
            /** Format: int64 */
            level: number;
            /** Format: int64 */
            max_x: number;
            /** Format: int64 */
            max_y: number;
            /**
             * Format: int64
             * @description The box around it, its outliers left out, in millionths
             */
            min_x: number;
            /** Format: int64 */
            min_y: number;
            /** @description What its assets have in common and the others do not; absent when nothing says it well enough */
            name?: components["schemas"]["LumenRegionTitleDTO"];
            /**
             * Format: uuid
             * @description The region around it; absent for a top-level one
             */
            parent_id?: string;
            /**
             * Format: int64
             * @description Where its name goes, in millionths
             */
            x: number;
            /** Format: int64 */
            y: number;
        };
        LumenRegionNameDTO: {
            custom_name?: string;
            hidden: boolean;
            /** Format: uuid */
            id: string;
        };
        LumenRegionTitleDTO: {
            en: string;
            zh: string;
        };
        LumenRuntimeCountsDTO: {
            /** Format: int64 */
            active: number;
            /** Format: int64 */
            connecting: number;
            /** Format: int64 */
            discovered: number;
            /** Format: int64 */
            incompatible: number;
            /** Format: int64 */
            pending: number;
            /** Format: int64 */
            unavailable: number;
        };
        LumenRuntimeDTO: {
            backends: components["schemas"]["LumenBackendStatusDTO"][];
            /** Format: date-time */
            captured_at: string;
            counts: components["schemas"]["LumenRuntimeCountsDTO"];
            /** @enum {string} */
            discovery_state: "disabled" | "starting" | "healthy" | "degraded";
            nodes: components["schemas"]["LumenNodeRuntimeDTO"][];
        };
        LumenWaitingAssetDTO: {
            /** Format: uuid */
            asset_id: string;
            /**
             * Format: int64
             * @description The average colour as 0xRRGGBB, -1 while it is not known
             */
            color: number;
        };
        LumenWaitingDTO: {
            assets: components["schemas"]["LumenWaitingAssetDTO"][];
            /** Format: int64 */
            total: number;
        };
        LumilioSidecarSourceDTO: {
            /**
             * Format: int64
             * @example 1048576
             */
            file_size: number;
            /** @example abcd1234567890 */
            hash?: string;
            /**
             * Format: int32
             * @example 4000
             */
            height?: number;
            /** @example image/jpeg */
            mime_type: string;
            /** @example IMG_0001.jpg */
            original_filename: string;
            /** @example inbox/2026/05/IMG_0001.jpg */
            storage_path: string;
            /**
             * Format: int32
             * @example 6000
             */
            width?: number;
        };
        LumilioSidecarV1DTO: {
            adjustments: components["schemas"]["StudioEditAdjustmentsDTO"];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id: string;
            canvas?: components["schemas"]["StudioCanvasDTO"];
            layers?: components["schemas"]["StudioLayerDTO"][];
            source: components["schemas"]["LumilioSidecarSourceDTO"];
            /**
             * Format: date-time
             * @example 2026-05-26T10:00:00Z
             */
            updated_at: string;
            /**
             * Format: int64
             * @example 1
             */
            version: number;
        };
        MFAStatusDTO: {
            available_methods?: string[];
            /** Format: int64 */
            passkey_count: number;
            /** Format: date-time */
            recovery_codes_generated_at?: string;
            /** Format: int64 */
            recovery_codes_remaining: number;
            session?: components["schemas"]["AuthResponseDTO"];
            totp_enabled: boolean;
        };
        MLCapabilitiesDTO: {
            /**
             * Format: int64
             * @example 1
             */
            active_node_count: number;
            /**
             * Format: int64
             * @example 0
             */
            connecting_node_count: number;
            /**
             * Format: int64
             * @example 2
             */
            discovered_node_count: number;
            /**
             * @example healthy
             * @enum {string}
             */
            discovery_state: "disabled" | "starting" | "healthy" | "degraded";
            /**
             * Format: int64
             * @example 0
             */
            incompatible_node_count: number;
            /**
             * Format: int64
             * @example 1
             */
            pending_node_count: number;
            tasks: components["schemas"]["MLTaskSetDTO"];
            /**
             * Format: int64
             * @example 0
             */
            unavailable_node_count: number;
        };
        MLSettingsDTO: {
            bioclip_enabled: boolean;
            face_enabled: boolean;
            ocr_enabled: boolean;
            semantic_enabled: boolean;
            /**
             * Format: int32
             * @example 300
             */
            video_long_threshold_seconds: number;
            /**
             * Format: int32
             * @example 8
             */
            video_max_frames: number;
            /**
             * Format: double
             * @example 0.4
             */
            video_scene_threshold: number;
            video_semantic_enabled: boolean;
        };
        MLTaskCapabilityDTO: {
            available: boolean;
            enabled: boolean;
        };
        MLTaskSetDTO: {
            bioclip_classify: components["schemas"]["MLTaskCapabilityDTO"];
            face_recognition: components["schemas"]["MLTaskCapabilityDTO"];
            ocr: components["schemas"]["MLTaskCapabilityDTO"];
            semantic_image_embed: components["schemas"]["MLTaskCapabilityDTO"];
            semantic_text_embed: components["schemas"]["MLTaskCapabilityDTO"];
        };
        ManagedUserDTO: {
            /** Format: int64 */
            album_count: number;
            /** Format: int64 */
            asset_count: number;
            avatar_asset_id?: string;
            /** Format: date-time */
            created_at: string;
            display_name: string;
            is_active: boolean;
            /** Format: date-time */
            last_login?: string;
            permissions: string[];
            role: string;
            /** Format: date-time */
            updated_at: string;
            /** Format: int64 */
            user_id: number;
            username: string;
        };
        MediaCompositionDTO: {
            /**
             * Format: int64
             * @example 2
             */
            component_count: number;
            /** @example false */
            has_edited: boolean;
            /** @example true */
            has_jpeg: boolean;
            /** @example false */
            has_live_motion: boolean;
            /** @example true */
            has_raw: boolean;
        };
        MediaImageEmbeddingMissingProblem: {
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
        MediaImageEmbeddingMissingProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/media/image-embedding-missing";
        };
        MediaInvalidRequestProblem: {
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
        MediaInvalidRequestProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/media/invalid-request";
        };
        MediaItemByAssetResponseDTO: {
            asset_id: string;
            media_item: components["schemas"]["MediaItemDTO"];
        };
        MediaItemComponentDTO: {
            asset_id: string;
            /** Format: int32 */
            position: number;
            /** @enum {string} */
            relation: "raw_original" | "jpeg_original" | "edited_version" | "alternative" | "live_photo_still" | "live_photo_video";
        };
        MediaItemDTO: {
            components: components["schemas"]["MediaItemComponentDTO"][];
            media_item_id: string;
            /** @enum {string} */
            media_kind: "photo" | "video" | "audio" | "live_photo";
            primary_asset_id: string;
        };
        MediaItemFilterDTO: {
            /**
             * @example jpeg_raw
             * @enum {string}
             */
            composition?: "contains_raw" | "jpeg_raw" | "raw_unpaired" | "no_raw" | "live_photo";
        };
        MediaTokenDTO: {
            /** Format: date-time */
            expires_at: string;
            token: string;
        };
        MentionItem: {
            id?: string;
            label?: string;
            type?: string;
        };
        MergeDuplicateGroupRequestDTO: {
            /**
             * @example [
             *       "660e8400-e29b-41d4-a716-446655440001"
             *     ]
             */
            duplicate_asset_ids?: string[];
            /**
             * Format: uuid
             * @example 550e8400-e29b-41d4-a716-446655440000
             */
            keeper_asset_id: string;
            policy?: components["schemas"]["MergeDuplicatePolicyDTO"];
        };
        MergeDuplicateGroupResponseDTO: {
            /** @example 7c0a4220-1f15-4eb5-94e1-1f4b1d3e4f12 */
            group_id: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            keeper_asset_id: string;
            /**
             * @example [
             *       "660e8400-e29b-41d4-a716-446655440001"
             *     ]
             */
            merged_duplicates: string[];
            /**
             * Format: int64
             * @example 10485760
             */
            recovered_bytes: number;
        };
        MergeDuplicatePolicyDTO: {
            /** @example true */
            albums?: boolean;
            /** @example true */
            description?: boolean;
            /** @example false */
            faces?: boolean;
            /** @example true */
            liked?: boolean;
            /** @example true */
            rating?: boolean;
            /** @example true */
            tags?: boolean;
        };
        MergePeopleRequestDTO: {
            source_person_ids: number[];
        };
        MessageResponseDTO: {
            /** @example Operation completed successfully */
            message: string;
        };
        MoveFaceRequestDTO: {
            /**
             * Format: int32
             * @description Person to move the face to; never 0 or the source person
             */
            target_person_id: number;
        };
        MusicAlbumAssignmentRequestDTO: {
            /** @description Album UUID; absent or an empty string clears the album */
            album_id?: string;
            /** Format: int64 */
            revision?: number;
        };
        MusicAlbumCreateRequestDTO: {
            artist_names?: string[];
            /** @description Cover asset UUID; an empty string sets none */
            cover_asset_id?: string;
            edition?: string;
            release_date?: string;
            release_precision?: string;
            title: string;
        };
        MusicAlbumDTO: {
            /** Format: uuid */
            album_id: string;
            artists?: components["schemas"]["MusicCreditDTO"][];
            /** Format: uuid */
            cover_asset_id?: string;
            edition: string;
            favorite: boolean;
            /** Format: int32 */
            owner_id: number;
            release_date?: string;
            release_identifier: string;
            /** @enum {string} */
            release_precision: "unknown" | "year" | "month" | "day";
            /** Format: int64 */
            revision: number;
            title: string;
            /** Format: int64 */
            track_count: number;
            tracks?: components["schemas"]["MusicTrackDTO"][];
        };
        MusicAlbumPageDTO: {
            items: components["schemas"]["MusicAlbumDTO"][];
            /** Format: int64 */
            limit: number;
            /** Format: int64 */
            offset: number;
            /** Format: int64 */
            total: number;
        };
        MusicAlbumPatchRequestDTO: {
            artist_names?: string[];
            /** @description Cover asset UUID; an empty string clears the cover */
            cover_asset_id?: string;
            edition?: string;
            favorite?: boolean;
            release_date?: string;
            release_precision?: string;
            /** Format: int64 */
            revision?: number;
            title?: string;
        };
        MusicArtistDTO: {
            /** Format: int64 */
            album_count: number;
            /** Format: uuid */
            artist_id: string;
            display_name: string;
            favorite: boolean;
            /** Format: int32 */
            owner_id: number;
            /** Format: int64 */
            revision: number;
            /** Format: int64 */
            track_count: number;
        };
        MusicArtistPageDTO: {
            items: components["schemas"]["MusicArtistDTO"][];
            /** Format: int64 */
            limit: number;
            /** Format: int64 */
            offset: number;
            /** Format: int64 */
            total: number;
        };
        MusicArtistPatchRequestDTO: {
            display_name?: string;
            favorite?: boolean;
            /** Format: int64 */
            revision?: number;
        };
        MusicCreditDTO: {
            /** Format: uuid */
            artist_id: string;
            display_name: string;
            /** Format: int64 */
            position: number;
            role: string;
        };
        MusicDesignationRequestDTO: {
            /** @enum {string} */
            designation: "music" | "other";
            /** Format: int64 */
            revision?: number;
        };
        MusicLyricsDTO: {
            content?: string;
            /** Format: int64 */
            revision?: number;
        };
        MusicOverrideDTO: {
            field: string;
            present: boolean;
            value?: string;
        };
        MusicPlaybackEntryDTO: {
            available: boolean;
            /** Format: double */
            duration?: number;
            /** Format: uuid */
            entry_id: string;
            mime_type?: string;
            saved_title: string;
            /** Format: int64 */
            sequence: number;
            /** Format: uuid */
            source_entry_id?: string;
            track_album?: string;
            track_artist?: string;
            /** Format: uuid */
            track_id?: string;
            track_title?: string;
        };
        MusicPlaybackPageDTO: {
            items: components["schemas"]["MusicPlaybackEntryDTO"][];
            /** Format: int64 */
            limit: number;
            /** Format: int64 */
            offset: number;
            /** Format: int64 */
            total: number;
        };
        MusicPlaybackSessionDTO: {
            /** Format: date-time */
            expires_at: string;
            /** Format: int32 */
            owner_id: number;
            /** Format: uuid */
            session_id: string;
            source_id?: string;
            source_kind: string;
            /** Format: int64 */
            source_revision: number;
            status: string;
            /** Format: int64 */
            total_entries: number;
        };
        MusicPlaybackSourceRequestDTO: {
            artist_id?: string;
            id?: string;
            /** @enum {string} */
            kind: "query" | "album" | "playlist" | "liked";
            liked_only?: boolean;
            query?: string;
            sort?: string;
        };
        MusicPlaylistCreateRequestDTO: {
            description?: string;
            title: string;
        };
        MusicPlaylistDTO: {
            cover_asset_id?: string;
            description: string;
            /**
             * Format: double
             * @example 5400.5
             */
            duration_seconds?: number;
            /** Format: int64 */
            entry_count: number;
            /** Format: int32 */
            owner_id: number;
            /** Format: uuid */
            playlist_id: string;
            /** Format: int64 */
            revision: number;
            title: string;
            /** Format: date-time */
            updated_at: string;
        };
        MusicPlaylistEntriesResponseDTO: {
            items: components["schemas"]["MusicPlaylistEntryDTO"][];
            /** Format: int64 */
            revision: number;
        };
        MusicPlaylistEntryCreateRequestDTO: {
            idempotency_key?: string;
            /** Format: int64 */
            revision?: number;
            saved_title?: string;
            /** Format: uuid */
            track_id: string;
        };
        MusicPlaylistEntryDTO: {
            available: boolean;
            /** Format: uuid */
            entry_id: string;
            idempotency_key?: string;
            /** Format: uuid */
            playlist_id: string;
            /** Format: int64 */
            position: number;
            saved_title: string;
            track?: components["schemas"]["MusicTrackDTO"];
            /** Format: uuid */
            track_id?: string;
        };
        MusicPlaylistEntryPositionDTO: {
            /** Format: uuid */
            entry_id: string;
            /** Format: int64 */
            position?: number;
        };
        MusicPlaylistPageDTO: {
            items: components["schemas"]["MusicPlaylistDTO"][];
            /** Format: int64 */
            limit: number;
            /** Format: int64 */
            offset: number;
            /** Format: int64 */
            total: number;
        };
        MusicPlaylistPatchRequestDTO: {
            description?: string;
            /** Format: int64 */
            revision?: number;
            title: string;
        };
        MusicPlaylistReorderRequestDTO: {
            entries: components["schemas"]["MusicPlaylistEntryPositionDTO"][];
            /** Format: int64 */
            revision?: number;
        };
        MusicTrackDTO: {
            album_artist_name: string;
            /** Format: uuid */
            album_id?: string;
            album_title: string;
            artist_name: string;
            artists?: components["schemas"]["MusicCreditDTO"][];
            compilation: boolean;
            /** @enum {string} */
            designation: "music" | "other";
            /** Format: int64 */
            disc_number?: number;
            /** Format: int64 */
            disc_total?: number;
            /** Format: double */
            duration?: number;
            edition: string;
            /** Format: int64 */
            extracted_source_revision: number;
            genre: string;
            /** @enum {string} */
            lifecycle_state: "active" | "missing" | "trashed";
            liked: boolean;
            mime_type: string;
            original_filename: string;
            overrides?: components["schemas"]["MusicOverrideDTO"][];
            /** Format: int32 */
            owner_id: number;
            /** Format: int64 */
            rating?: number;
            release_date?: string;
            release_identifier: string;
            /** @enum {string} */
            release_precision: "unknown" | "year" | "month" | "day";
            /** Format: int64 */
            revision: number;
            /** Format: date-time */
            taken_at?: string;
            title: string;
            /** Format: uuid */
            track_id: string;
            /** Format: int64 */
            track_number?: number;
            /** Format: int64 */
            track_total?: number;
        };
        MusicTrackPageDTO: {
            items: components["schemas"]["MusicTrackDTO"][];
            /** Format: int64 */
            limit: number;
            /** Format: int64 */
            offset: number;
            /** Format: int64 */
            total: number;
        };
        MusicTrackPatchRequestDTO: {
            album_artist_name?: string;
            album_artist_names?: string[];
            /** @description Album UUID; an empty string clears the album */
            album_id?: string;
            album_title?: string;
            artist_name?: string;
            artist_names?: string[];
            compilation?: boolean;
            designation?: string;
            /** Format: int64 */
            disc_number?: number;
            /** Format: int64 */
            disc_total?: number;
            edition?: string;
            genre?: string;
            release_date?: string;
            release_precision?: string;
            /** Format: int64 */
            revision?: number;
            title?: string;
            /** Format: int64 */
            track_number?: number;
            /** Format: int64 */
            track_total?: number;
        };
        NativeHostCapabilityDTO: {
            available: boolean;
        };
        OpenRepositoryCandidateRequestDTO: {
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
        };
        Option: {
            /** @example Global */
            label: string;
            /** @example com */
            value: string;
        };
        OptionsResponseDTO: {
            camera_models: string[];
            lenses: string[];
        };
        Overview: {
            /**
             * Format: int64
             * @description Of media_in_progress, the assets that only wait for Lumi: no connected node offers a capability that is turned on for them
             */
            awaiting_node: number;
            /** Format: int64 */
            catalog_pending: number;
            /** Format: int64 */
            failed_media: number;
            /** Format: date-time */
            last_activity_at?: string;
            /** Format: int64 */
            media_in_progress: number;
            /** Format: int64 */
            media_total: number;
            /** Format: int64 */
            running: number;
        };
        PaginationDTO: {
            /**
             * Format: int64
             * @example 20
             */
            limit?: number;
            /**
             * Format: int64
             * @example 0
             */
            offset?: number;
        };
        PasskeyCredentialSummaryDTO: {
            /** Format: date-time */
            created_at: string;
            label: string;
            /** Format: date-time */
            last_used_at?: string;
            /** Format: int64 */
            passkey_id: number;
            transports?: string[];
        };
        PasskeyDeleteRequestDTO: {
            security_token: string;
        };
        PasskeyEnrollmentResponseDTO: {
            credential: components["schemas"]["PasskeyCredentialSummaryDTO"];
            session?: components["schemas"]["AuthResponseDTO"];
        };
        PasskeyEnrollmentVerifyRequestDTO: {
            challenge_token: string;
            credential: unknown;
            security_token: string;
        };
        PasskeyListResponseDTO: {
            credentials: components["schemas"]["PasskeyCredentialSummaryDTO"][];
            /** Format: int64 */
            total: number;
        };
        PasskeyMutationResponseDTO: {
            session?: components["schemas"]["AuthResponseDTO"];
            status: components["schemas"]["MFAStatusDTO"];
        };
        PasskeyOptionsRequestDTO: {
            username?: string;
        };
        PasskeyOptionsResponseDTO: {
            challenge_token: string;
            options: unknown;
        };
        PasskeyVerifyRequestDTO: {
            challenge_token: string;
            credential: unknown;
        };
        PersonCorrectionResponseDTO: {
            person?: components["schemas"]["PersonDetailDTO"];
        };
        PersonDetailDTO: {
            /** Format: int64 */
            asset_count: number;
            /** Format: date-time */
            created_at: string;
            has_cover: boolean;
            /** Format: date-time */
            hidden_at?: string;
            is_confirmed: boolean;
            is_hidden: boolean;
            /** Format: int64 */
            member_count: number;
            name?: string;
            /** Format: int32 */
            person_id: number;
            representative_asset_id?: string;
            /** Format: date-time */
            updated_at: string;
        };
        PersonFaceDTO: {
            asset_id: string;
            /** Format: float */
            confidence: number;
            /** Format: int32 */
            face_id: number;
            filename?: string;
            has_crop: boolean;
            is_manual: boolean;
            is_representative: boolean;
            /** Format: date-time */
            taken_time?: string;
            /** Format: date-time */
            upload_time?: string;
        };
        PersonSummaryDTO: {
            /** Format: int64 */
            asset_count: number;
            /** Format: date-time */
            created_at: string;
            has_cover: boolean;
            /** Format: date-time */
            hidden_at?: string;
            is_confirmed: boolean;
            is_hidden: boolean;
            /** Format: int64 */
            member_count: number;
            name?: string;
            /** Format: int32 */
            person_id: number;
            representative_asset_id?: string;
            /** Format: date-time */
            updated_at: string;
        };
        PhotoSpecificMetadata: {
            camera_make?: string;
            camera_model?: string;
            content_identifier?: string;
            description?: string;
            /** Format: float */
            exposure_compensation?: number;
            exposure_time?: string;
            /** Format: float */
            f_number?: number;
            /** Format: float */
            focal_length?: number;
            is_raw?: boolean;
            /** Format: int64 */
            iso_speed?: number;
            lens_model?: string;
        };
        PlaceListResponseDTO: {
            /** @example true */
            geocoding_enabled: boolean;
            /**
             * Format: int64
             * @example 100
             */
            limit: number;
            /**
             * Format: int64
             * @example 0
             */
            offset: number;
            places: components["schemas"]["PlaceSummaryDTO"][];
            /**
             * Format: int64
             * @example 12
             */
            total: number;
        };
        PlaceSummaryDTO: {
            /**
             * Format: int64
             * @example 42
             */
            asset_count: number;
            /**
             * Format: double
             * @example 35.0116
             */
            centroid_latitude: number;
            /**
             * Format: double
             * @example 135.7681
             */
            centroid_longitude: number;
            /** @example Japan */
            country?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            cover_asset_id?: string;
            /**
             * Format: date-time
             * @example 2026-11-18T10:00:00Z
             */
            latest_taken_at?: string;
            /** @example Kyoto */
            name: string;
            /** @example eyJuIjoia3lvdG8iLCJyIjoia3lvdG8iLCJjIjoiamFwYW4ifQ */
            place_key: string;
            /** @example Kyoto Prefecture */
            region?: string;
        };
        ProbeResponse: {
            /** @example ok */
            status: string;
        };
        ProblemReference: components["schemas"]["AgentOperationFailedProblemReference"] | components["schemas"]["AssetMissingProblemReference"] | components["schemas"]["AssetOfflineProblemReference"] | components["schemas"]["AssetTrashedProblemReference"] | components["schemas"]["AuthAuthenticationRequiredProblemReference"] | components["schemas"]["AuthInvalidCredentialsProblemReference"] | components["schemas"]["AuthMfaInvalidProblemReference"] | components["schemas"]["AuthPasskeyUnavailableProblemReference"] | components["schemas"]["AuthPermissionDeniedProblemReference"] | components["schemas"]["AuthRateLimitedProblemReference"] | components["schemas"]["AuthSessionExpiredProblemReference"] | components["schemas"]["AuthUntrustedOriginProblemReference"] | components["schemas"]["BackupRestoreFailedProblemReference"] | components["schemas"]["BootstrapAppNotInitializedProblemReference"] | components["schemas"]["CloudImportFailedProblemReference"] | components["schemas"]["LumenImageSemanticAnalysisUnavailableProblemReference"] | components["schemas"]["MediaImageEmbeddingMissingProblemReference"] | components["schemas"]["MediaInvalidRequestProblemReference"] | components["schemas"]["RepositoryBusyProblemReference"] | components["schemas"]["RepositoryConflictProblemReference"] | components["schemas"]["RepositoryScanFailedProblemReference"] | components["schemas"]["RepositoryScanIncompleteProblemReference"] | components["schemas"]["RepositoryUnavailableProblemReference"] | components["schemas"]["ServiceUnavailableProblemReference"] | components["schemas"]["ShareLinkExpiredProblemReference"] | components["schemas"]["ShareLinkRevokedProblemReference"] | components["schemas"]["SharePasswordIncorrectProblemReference"] | components["schemas"]["SharePasswordRequiredProblemReference"] | components["schemas"]["StorageActionUnavailableProblemReference"] | components["schemas"]["StorageAssessmentStaleProblemReference"] | components["schemas"]["StorageBusyProblemReference"] | components["schemas"]["StorageConfirmationRequiredProblemReference"] | components["schemas"]["StorageHostActionExpiredProblemReference"] | components["schemas"]["StorageHostActionFailedProblemReference"] | components["schemas"]["StorageIdentityMismatchProblemReference"] | components["schemas"]["StorageLayoutObstructedProblemReference"] | components["schemas"]["StorageMaterializationRequiredProblemReference"] | components["schemas"]["StorageNameCollisionProblemReference"] | components["schemas"]["StorageNotAMountedVolumeProblemReference"] | components["schemas"]["StorageObservationUnknownProblemReference"] | components["schemas"]["StorageOriginalOnlineProblemReference"] | components["schemas"]["StorageOwnershipUnavailableProblemReference"] | components["schemas"]["StoragePermissionDeniedProblemReference"] | components["schemas"]["StorageRecoveryRequiredProblemReference"] | components["schemas"]["StorageUnsupportedFilesystemProblemReference"] | components["schemas"]["StorageVolumeUnqualifiedProblemReference"] | components["schemas"]["UploadProcessingFailedProblemReference"];
        ProblemResponse: components["schemas"]["AboutBlankProblem"] | components["schemas"]["AgentOperationFailedProblem"] | components["schemas"]["AssetMissingProblem"] | components["schemas"]["AssetOfflineProblem"] | components["schemas"]["AssetTrashedProblem"] | components["schemas"]["AuthAuthenticationRequiredProblem"] | components["schemas"]["AuthInvalidCredentialsProblem"] | components["schemas"]["AuthMfaInvalidProblem"] | components["schemas"]["AuthPasskeyUnavailableProblem"] | components["schemas"]["AuthPermissionDeniedProblem"] | components["schemas"]["AuthRateLimitedProblem"] | components["schemas"]["AuthSessionExpiredProblem"] | components["schemas"]["AuthUntrustedOriginProblem"] | components["schemas"]["BackupRestoreFailedProblem"] | components["schemas"]["BootstrapAppNotInitializedProblem"] | components["schemas"]["CloudImportFailedProblem"] | components["schemas"]["LumenImageSemanticAnalysisUnavailableProblem"] | components["schemas"]["MediaImageEmbeddingMissingProblem"] | components["schemas"]["MediaInvalidRequestProblem"] | components["schemas"]["RepositoryBusyProblem"] | components["schemas"]["RepositoryConflictProblem"] | components["schemas"]["RepositoryScanFailedProblem"] | components["schemas"]["RepositoryScanIncompleteProblem"] | components["schemas"]["RepositoryUnavailableProblem"] | components["schemas"]["ServiceUnavailableProblem"] | components["schemas"]["ShareLinkExpiredProblem"] | components["schemas"]["ShareLinkRevokedProblem"] | components["schemas"]["SharePasswordIncorrectProblem"] | components["schemas"]["SharePasswordRequiredProblem"] | components["schemas"]["StorageActionUnavailableProblem"] | components["schemas"]["StorageAssessmentStaleProblem"] | components["schemas"]["StorageBusyProblem"] | components["schemas"]["StorageConfirmationRequiredProblem"] | components["schemas"]["StorageHostActionExpiredProblem"] | components["schemas"]["StorageHostActionFailedProblem"] | components["schemas"]["StorageIdentityMismatchProblem"] | components["schemas"]["StorageLayoutObstructedProblem"] | components["schemas"]["StorageMaterializationRequiredProblem"] | components["schemas"]["StorageNameCollisionProblem"] | components["schemas"]["StorageNotAMountedVolumeProblem"] | components["schemas"]["StorageObservationUnknownProblem"] | components["schemas"]["StorageOriginalOnlineProblem"] | components["schemas"]["StorageOwnershipUnavailableProblem"] | components["schemas"]["StoragePermissionDeniedProblem"] | components["schemas"]["StorageRecoveryRequiredProblem"] | components["schemas"]["StorageUnsupportedFilesystemProblem"] | components["schemas"]["StorageVolumeUnqualifiedProblem"] | components["schemas"]["UploadProcessingFailedProblem"];
        ProcessingStateDTO: {
            /**
             * Format: int64
             * @example 0
             */
            failed: number;
            /** @enum {string} */
            state: "idle" | "busy" | "attention";
            /**
             * Format: int64
             * @example 12
             */
            waiting: number;
        };
        ProgressSummaryDTO: {
            /** Format: int64 */
            active_sessions: number;
            /** Format: int64 */
            completed_files: number;
            /** Format: int64 */
            failed_sessions: number;
            /** Format: double */
            overall_progress: number;
            /** Format: int64 */
            total_sessions: number;
        };
        PublicAssetDTO: {
            asset_id: string;
            /** Format: double */
            duration?: number;
            /** Format: int32 */
            height?: number;
            /** Format: date-time */
            taken_time?: string;
            /** @enum {string} */
            type: "PHOTO" | "VIDEO" | "AUDIO";
            /** Format: int32 */
            width?: number;
        };
        PublicShareAssetListRequestDTO: {
            /**
             * Format: int64
             * @example 50
             */
            limit?: number;
            /**
             * Format: int64
             * @example 0
             */
            offset?: number;
        };
        PublicShareAssetListResponseDTO: {
            items: components["schemas"]["PublicAssetDTO"][];
            /** Format: int64 */
            limit: number;
            /** Format: int64 */
            offset: number;
            /** Format: int64 */
            total: number;
        };
        PublicShareDownloadRequestDTO: {
            asset_ids?: string[];
            /**
             * @description What the archive holds: the originals or the web versions. Omitted: the originals when the share includes them, else the web versions.
             * @enum {string}
             */
            version?: "original" | "web";
        };
        PublicShareMetadataDTO: {
            allow_download: boolean;
            /** Format: int64 */
            asset_count: number;
            /** Format: date-time */
            created_at: string;
            description?: string;
            /** Format: date-time */
            expires_at: string;
            /** @description Whether original downloads are available; the original operation and a download of originals require both this and allow_download. With allow_download alone, downloads hold web versions. A policy flag, not sensitive. */
            include_originals: boolean;
            /** @description The display name of whoever shared it; omitted when they set none */
            owner_name?: string;
            title: string;
        };
        QueryAssetsResponseDTO: {
            items?: components["schemas"]["BrowseItemDTO"][];
            /**
             * Format: int64
             * @example 20
             */
            limit: number;
            /**
             * Format: int64
             * @example 0
             */
            offset: number;
            /**
             * @example collapsed
             * @enum {string}
             */
            stack_mode?: "collapsed" | "expanded";
            /**
             * Format: int64
             * @example 213
             */
            total_files?: number;
            /**
             * Format: int64
             * @example 150
             */
            total_media_items?: number;
            /**
             * Format: int64
             * @example 120
             */
            total_visible?: number;
        };
        QueueErrorSampleDTO: {
            /** Format: int64 */
            attempt: number;
            /** Format: date-time */
            attempted_at?: string;
            /** Format: date-time */
            created_at: string;
            /** Format: date-time */
            finalized_at?: string;
            /** Format: int64 */
            job_id: number;
            kind: string;
            last_error: string;
            /** Format: int64 */
            max_attempts: number;
            /** Format: date-time */
            scheduled_at: string;
            state: string;
        };
        QueueSummaryDTO: {
            /** Format: int64 */
            attention_jobs: number;
            /** Format: int64 */
            average_latency_ms?: number;
            /** Format: int64 */
            average_runtime_ms?: number;
            error_samples?: components["schemas"]["QueueErrorSampleDTO"][];
            /** Format: date-time */
            latest_activity_at?: string;
            name: string;
            /** Format: date-time */
            oldest_remaining_at?: string;
            /** Format: int64 */
            processed_jobs: number;
            /** Format: int64 */
            remaining_jobs: number;
            /** Format: int64 */
            running_jobs: number;
            /** Format: int64 */
            total_jobs: number;
        };
        RateLimitedProblemResponse: {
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
        RebuildAlbumBioClipResponseDTO: {
            /** @example BioCLIP processing queued successfully */
            message: string;
            /**
             * Format: int64
             * @example 12
             */
            queued_assets: number;
            /** @example queued */
            status: string;
        };
        RebuildAssetIndexesRequestDTO: {
            /**
             * Format: int64
             * @example 200
             */
            limit?: number;
            /** @example true */
            missing_only?: boolean;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example false */
            reset_semantic?: boolean;
            /**
             * @example [
             *       "semantic",
             *       "ocr"
             *     ]
             */
            tasks?: string[];
        };
        RebuildAssetIndexesResponseDTO: {
            disabled_tasks?: string[];
            /**
             * Format: int64
             * @example 200
             */
            limit: number;
            /** @example Index rebuild job queued successfully */
            message: string;
            /** @example true */
            missing_only: boolean;
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            requested_tasks: string[];
            /** @example queued */
            status: string;
        };
        RebuildLocationClustersRequestDTO: {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
        };
        RebuildLocationClustersResponseDTO: {
            /** @example Location cluster rebuild queued successfully */
            message: string;
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** @example queued */
            status: string;
        };
        ReconnectCloudCredentialRequest: {
            inputs?: {
                [key: string]: string;
            };
        };
        RecoveryCodesResponseDTO: {
            /** Format: date-time */
            generated_at: string;
            recovery_codes: string[];
            session?: components["schemas"]["AuthResponseDTO"];
            status: components["schemas"]["MFAStatusDTO"];
        };
        RegenerateRecoveryCodesRequestDTO: {
            security_token: string;
        };
        RegistrationSettingsDTO: {
            /** @description Whether anyone who reaches the server may register an account. */
            open: boolean;
        };
        RegistrationStartRequestDTO: {
            password: string;
            username: string;
        };
        RemoveRepositoryRequestDTO: {
            /** @example Family Photos */
            confirmation_name: string;
        };
        RenameRepositoryRequestDTO: {
            /** @example Family Archive */
            name: string;
        };
        RenameRepositoryResponseDTO: {
            operation: components["schemas"]["LifecycleReceiptDTO"];
            repository: components["schemas"]["RepositoryDTO"];
        };
        RepositoryActionBlockDTO: {
            /**
             * @example rename
             * @enum {string}
             */
            action: "verify" | "rename" | "detach" | "reconnect";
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
            blockers: string[];
        };
        RepositoryBusyProblem: {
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
        RepositoryBusyProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/busy";
        };
        RepositoryCandidateDTO: {
            /**
             * @example [
             *       "update_location",
             *       "add_separate"
             *     ]
             */
            allowed_resolutions?: string[];
            /** Format: int64 */
            available_bytes?: number;
            can_create: boolean;
            can_open: boolean;
            capacity_known: boolean;
            /** @example existing_repository */
            classification: string;
            /** @example family-archive */
            directory_name: string;
            filesystem?: string;
            mount_point: boolean;
            /** @example Family Archive */
            name?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id?: string;
            /** Format: int64 */
            total_bytes?: number;
            writable: boolean;
        };
        RepositoryCandidateProblemResponse: components["schemas"]["RepositoryConflictProblem"] | components["schemas"]["StorageConfirmationRequiredProblem"] | components["schemas"]["StorageAssessmentStaleProblem"] | components["schemas"]["StorageUnsupportedFilesystemProblem"] | components["schemas"]["StorageNotAMountedVolumeProblem"] | components["schemas"]["StorageObservationUnknownProblem"] | components["schemas"]["StoragePermissionDeniedProblem"] | components["schemas"]["StorageMaterializationRequiredProblem"] | components["schemas"]["StorageActionUnavailableProblem"] | components["schemas"]["StorageBusyProblem"] | components["schemas"]["StorageOwnershipUnavailableProblem"] | components["schemas"]["StorageIdentityMismatchProblem"] | components["schemas"]["StorageOriginalOnlineProblem"] | components["schemas"]["StorageVolumeUnqualifiedProblem"] | components["schemas"]["StorageNameCollisionProblem"];
        RepositoryCloudSourceDTO: {
            credential: components["schemas"]["CloudCredentialDTO"];
            enabled: boolean;
            last_import_run_id?: string;
            latest_run?: components["schemas"]["CloudImportRunDTO"];
            /** Format: int32 */
            owner_id: number;
            provider: string;
            remote_scope?: {
                [key: string]: string;
            };
        };
        RepositoryCloudStatusDTO: {
            credential?: components["schemas"]["CloudCredentialDTO"];
            /** @example true */
            enabled: boolean;
            last_import_run_id?: string;
            latest_run?: components["schemas"]["CloudImportRunDTO"];
            /**
             * Format: int32
             * @example 123
             */
            owner_id?: number;
            /** @example icloud */
            provider?: string;
            sources: components["schemas"]["RepositoryCloudSourceDTO"][];
        };
        RepositoryCommandProblemResponse: components["schemas"]["StorageActionUnavailableProblem"] | components["schemas"]["StorageBusyProblem"] | components["schemas"]["StorageOwnershipUnavailableProblem"] | components["schemas"]["StorageIdentityMismatchProblem"] | components["schemas"]["StorageOriginalOnlineProblem"] | components["schemas"]["StorageVolumeUnqualifiedProblem"] | components["schemas"]["StorageNameCollisionProblem"];
        RepositoryConflictProblem: {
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
        RepositoryConflictProblemReference: {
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
        RepositoryConflictProblemResponse: {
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
        RepositoryCreateProblemResponse: components["schemas"]["RepositoryConflictProblem"] | components["schemas"]["StorageConfirmationRequiredProblem"] | components["schemas"]["StorageAssessmentStaleProblem"] | components["schemas"]["StorageUnsupportedFilesystemProblem"] | components["schemas"]["StorageNotAMountedVolumeProblem"] | components["schemas"]["StorageObservationUnknownProblem"] | components["schemas"]["StoragePermissionDeniedProblem"] | components["schemas"]["StorageMaterializationRequiredProblem"];
        RepositoryDTO: {
            /** @example idle */
            activity: string;
            /** Format: int32 */
            default_owner_id?: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id: string;
            /** @example false */
            is_primary: boolean;
            local_settings: components["schemas"]["RepositoryLocalSettings"];
            /** @example Family Photos */
            name: string;
            /** @example /data/storage/Family Photos */
            path: string;
            /** @example active */
            reachability: string;
            /** @example regular */
            role: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id: string;
            /** @example date */
            storage_strategy: string;
        };
        RepositoryDefaultsDTO: {
            /** @example rename */
            duplicate_handling: string;
            /** @example /data/storage */
            storage_location: string;
            /** @example date */
            strategy: string;
        };
        RepositoryLocalSettings: {
            /** @example uuid */
            handle_duplicate_filenames: string;
        };
        RepositoryRecoveryDTO: {
            items: components["schemas"]["RepositoryRecoveryItemDTO"][];
            receipts: components["schemas"]["RepositoryRecoveryReceiptDTO"][];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id: string;
            trash: components["schemas"]["RepositoryRecoveryTrashDTO"];
            unreadable_receipts: string[];
        };
        RepositoryRecoveryItemDTO: {
            actions: ("export" | "delete")[];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id?: string;
            /**
             * @example staging
             * @enum {string}
             */
            class: "trash" | "studio" | "asset_sidecars" | "staging" | "temp" | "logs" | "derived" | "unknown";
            /** @example no present file in the Repository has the record's content */
            detail?: string;
            /**
             * @example moved
             * @enum {string}
             */
            disposition: "preserved" | "moved" | "reassociated" | "ambiguous" | "unreadable" | "deleted";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id: string;
            /** @example .lumilio/work/uploads/550e8400-e29b-41d4-a716-446655440000/upload.part */
            path: string;
            /** @example true */
            present: boolean;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            receipt_id: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            resolved_asset_id?: string;
            /** Format: date-time */
            resolved_at?: string;
            /**
             * Format: int64
             * @example 1048576
             */
            size: number;
        };
        RepositoryRecoveryReceiptDTO: {
            /** @example web:user:1 */
            actor?: string;
            /**
             * Format: int64
             * @example 340
             */
            asset_sidecar_files: number;
            /**
             * Format: int64
             * @example 12
             */
            derived_files: number;
            /**
             * @example open
             * @enum {string}
             */
            event: "open" | "register_copy" | "adopt" | "startup";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id: string;
            /**
             * Format: int64
             * @example 0
             */
            items_truncated?: number;
            /**
             * Format: int64
             * @example 2
             */
            log_files: number;
            /** Format: date-time */
            recorded_at: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            source_repository_id?: string;
            /**
             * Format: int64
             * @example 4096
             */
            trash_bytes: number;
            /**
             * Format: int64
             * @example 2
             */
            trash_files: number;
        };
        RepositoryRecoveryTrashDTO: {
            /**
             * Format: int64
             * @example 6291456
             */
            held_bytes: number;
            /**
             * Format: int64
             * @example 3
             */
            held_count: number;
        };
        RepositoryRemovalImpactDTO: {
            /**
             * Format: int64
             * @example 0
             */
            active_task_count: number;
            /**
             * Format: int64
             * @example 12
             */
            album_count: number;
            /**
             * Format: int64
             * @example 1240
             */
            asset_count: number;
            /**
             * Format: int64
             * @example 4294967296
             */
            catalog_media_bytes: number;
            /**
             * Format: int64
             * @example 2
             */
            cloud_import_count: number;
            /** @example true */
            files_preserved: boolean;
            /**
             * Format: int64
             * @example 1048576
             */
            private_state_bytes: number;
            /** @example true */
            private_state_found: boolean;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id: string;
            /** @example Family Photos */
            repository_name: string;
        };
        RepositoryScanFailedProblem: {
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
        RepositoryScanFailedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/scan-failed";
        };
        RepositoryScanIncompleteProblem: {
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
        RepositoryScanIncompleteProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/scan-incomplete";
        };
        RepositoryScanQueuedDTO: {
            /** @example false */
            coalesced: boolean;
            /** @example true */
            inserted: boolean;
            /**
             * @example manual
             * @enum {string}
             */
            mode: "manual" | "periodic" | "watcher" | "startup" | "settle";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            operation_id: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id: string;
            /** @example queued */
            status: string;
        };
        RepositoryScanRunDTO: {
            /**
             * Format: int64
             * @example 524288
             */
            bytes_hashed: number;
            /** @example false */
            cancellation_requested: boolean;
            /**
             * Format: int64
             * @example 3
             */
            changed: number;
            /** Format: date-time */
            created_at: string;
            /**
             * Format: int64
             * @example 0
             */
            deferred: number;
            /**
             * Format: int64
             * @example 0
             */
            errors: number;
            /** Format: date-time */
            finished_at?: string;
            /**
             * Format: int64
             * @example 15
             */
            hashed: number;
            /**
             * Format: int64
             * @example 1
             */
            missing: number;
            /**
             * @example manual
             * @enum {string}
             */
            mode: "manual" | "periodic" | "watcher" | "startup" | "settle";
            /**
             * Format: int64
             * @example 2
             */
            moved: number;
            /**
             * Format: int64
             * @example 12
             */
            new_entries: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            operation_id: string;
            problem?: components["schemas"]["ProblemReference"];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id: string;
            /** @example edwin */
            requested_by?: string;
            /**
             * Format: int64
             * @example 0
             */
            restored: number;
            /** @example  */
            scope_path: string;
            /**
             * Format: int64
             * @example 1200
             */
            seen: number;
            /** Format: date-time */
            started_at?: string;
            /**
             * @example completed
             * @enum {string}
             */
            status: "queued" | "walking" | "sweeping" | "completed" | "offline" | "failed" | "cancelled";
        };
        RepositoryScanRunListDTO: {
            scans: components["schemas"]["RepositoryScanRunDTO"][];
        };
        RepositoryUnavailableProblem: {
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
        RepositoryUnavailableProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/repository/unavailable";
        };
        ReprocessAssetRequestDTO: {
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
        ReprocessAssetResponseDTO: {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id: string;
            /** @example Reprocessing request accepted */
            message: string;
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id: string;
            /** @example queued */
            status: string;
        };
        ResetAccessResponseDTO: {
            cleared_passkeys: boolean;
            cleared_totp: boolean;
            temporary_password: string;
        };
        ResolveHostActionRequestDTO: {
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
        ResolveRepositoryCandidateRequestDTO: {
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
        ResourceRef: {
            id: string;
            kind: string;
        };
        ResourceRelation: {
            /** Format: float */
            confidence?: number;
            facts: {
                [key: string]: unknown;
            };
            from: components["schemas"]["ResourceRef"];
            origin: string;
            relation: string;
            to: components["schemas"]["ResourceRef"];
        };
        RestoreOperationDTO: {
            /** @example 20260711T020000.000000Z-library.sqlite3 */
            backup_name: string;
            /** Format: date-time */
            completed_at?: string;
            /** @example d62cbbf3-f564-458b-86ca-0f6d10fcd8d4 */
            id: string;
            problem?: components["schemas"]["ProblemReference"];
            /** Format: date-time */
            requested_at: string;
            restore_point?: string;
            /** @enum {string} */
            status: "staged" | "restart_requested" | "installing" | "verifying" | "completed" | "rolling_back" | "rolled_back" | "failed";
            /** Format: date-time */
            updated_at: string;
        };
        RetryResult: {
            /** Format: int64 */
            accepted: number;
            receipt_id?: string;
            /** Format: int64 */
            remaining: number;
        };
        RuntimeInfoDTO: {
            /** @example production */
            environment: string;
            /** @example none */
            hardware_accel: string;
            /** @example info */
            log_level: string;
            /** @example true */
            lumen_discovery_enabled: boolean;
            /** @example true */
            passkey_enabled: boolean;
            /**
             * Format: int64
             * @example 300
             */
            repository_scan_interval_seconds: number;
            /** @example 0.0.0.0:6680 */
            server_listen: string;
            /** @example /data/storage */
            storage_location: string;
        };
        SearchAssetsRequestDTO: {
            debug?: boolean;
            /**
             * @example auto
             * @enum {string}
             */
            enhancement_mode?: "auto" | "off" | "only";
            filter?: components["schemas"]["AssetFilterDTO"];
            pagination: components["schemas"]["PaginationDTO"];
            /** @example red bird on branch */
            query?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            similar_to_asset_id?: string;
            /**
             * @example date_captured
             * @enum {string}
             */
            sort_by?: "recently_added" | "date_captured";
            /**
             * Format: int64
             * @example 200
             */
            top_results_limit?: number;
            /** @example America/New_York */
            viewer_timezone?: string;
        };
        SearchAssetsResponseDTO: {
            /**
             * Format: int64
             * @example 20
             */
            limit: number;
            /**
             * Format: int64
             * @example 0
             */
            offset: number;
            result_items?: components["schemas"]["BrowseItemDTO"][];
            /**
             * Format: int64
             * @example 150
             */
            results_total_media_items?: number;
            /**
             * Format: int64
             * @example 120
             */
            results_total_visible?: number;
            top_items?: components["schemas"]["BrowseItemDTO"][];
            top_results_meta: components["schemas"]["SearchTopResultsMetaDTO"];
        };
        SearchDebugContributionDTO: {
            /** Format: int64 */
            rank: number;
            /** Format: double */
            raw_score: number;
            /** Format: double */
            rrf_score: number;
            /** Format: double */
            weight: number;
        };
        SearchDebugItemDTO: {
            asset_id: string;
            contributions: {
                [key: string]: components["schemas"]["SearchDebugContributionDTO"];
            };
            /** Format: double */
            score: number;
        };
        SearchSourceMetaDTO: {
            /** Format: int64 */
            candidate_count: number;
            /** Format: int64 */
            duration_ms: number;
            error?: string;
            type: string;
            /** Format: double */
            weight: number;
        };
        SearchTopResultsMetaDTO: {
            /** Format: int64 */
            candidate_count?: number;
            /** Format: int64 */
            candidate_pool_size?: number;
            debug?: components["schemas"]["SearchDebugItemDTO"][];
            degraded: boolean;
            enabled: boolean;
            /** @example runtime_unavailable */
            reason?: string;
            /**
             * @example [
             *       "embedding",
             *       "ocr",
             *       "place"
             *     ]
             */
            source_types: string[];
            sources?: components["schemas"]["SearchSourceMetaDTO"][];
        };
        SecurityVerificationRequestDTO: {
            code?: string;
            current_password: string;
            /** @enum {string} */
            method?: "totp" | "recovery_code";
            /** @enum {string} */
            purpose: "totp_setup" | "totp_disable" | "recovery_regenerate" | "passkey_mutation";
        };
        SecurityVerificationResponseDTO: {
            /** Format: date-time */
            expires_at: string;
            security_token: string;
        };
        ServerIdentity: {
            /**
             * @description Version of this API as major.minor, the info.version of the OpenAPI document.
             * @example 1.0
             */
            contract_version: string;
            /**
             * @description Oldest contract version whose clients this server still serves.
             * @example 1.0
             */
            oldest_compatible_contract_version: string;
            /**
             * @description Always lumilio-photos. A server that answers another name or none is not a Lumilio Photos server.
             * @enum {string}
             */
            product: "lumilio-photos";
            /**
             * @description Release of the server, for display. Compatibility is decided by the contract versions only.
             * @example 26.1.0
             */
            product_version: string;
        };
        ServiceUnavailableProblem: {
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
        ServiceUnavailableProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/service/unavailable";
        };
        SessionProgressDTO: {
            /** Format: int64 */
            bytes_done: number;
            /** Format: int64 */
            bytes_total: number;
            completed_chunks: number[];
            filename: string;
            /** Format: date-time */
            last_activity: string;
            /** Format: double */
            progress: number;
            /** Format: int64 */
            received_chunks: number;
            session_id: string;
            status: string;
            /** Format: int64 */
            total_chunks: number;
        };
        SetPersonCoverRequestDTO: {
            /**
             * Format: int32
             * @description Face of the person; never 0
             */
            face_id: number;
        };
        SetPersonHiddenRequestDTO: {
            /** @description Absent means false */
            hidden?: boolean;
        };
        SetupDefaultStorageDTO: {
            /** @example parse storage location marker: yaml: line 1 */
            detail?: string;
            /**
             * @example valid
             * @enum {string}
             */
            marker_state?: "valid" | "absent" | "permission_denied" | "unknown" | "corrupt" | "unsupported_version";
            /** @example /data/storage */
            path: string;
            registered: boolean;
            /**
             * @example ready
             * @enum {string}
             */
            state: "ready" | "offline" | "path_changed" | "marker_missing" | "marker_invalid" | "marker_unsupported" | "identity_mismatch" | "repository_marker" | "unregistered" | "unavailable";
        };
        SetupPrimaryExistingDTO: {
            /** Format: date-time */
            created_at?: string;
            /** @example 1.0 */
            marker_version?: string;
            /** @example Primary Storage */
            name?: string;
            /**
             * @example regular
             * @enum {string}
             */
            registered_role?: "primary" | "regular";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            repository_id: string;
        };
        SetupPrimaryRecoveryDTO: {
            /**
             * Format: int64
             * @example 340
             */
            asset_sidecar_files: number;
            /**
             * Format: int64
             * @example 12
             */
            derived_files: number;
            /**
             * Format: int64
             * @example 2
             */
            log_files: number;
            /**
             * Format: int64
             * @example 0
             */
            receipts: number;
            /**
             * Format: int64
             * @example 2
             */
            staging_files: number;
            /**
             * Format: int64
             * @example 1
             */
            studio_records: number;
            /**
             * Format: int64
             * @example 4096
             */
            trash_bytes: number;
            /**
             * Format: int64
             * @example 2
             */
            trash_files: number;
            /**
             * Format: int64
             * @example 1
             */
            unknown_files: number;
        };
        SetupPrimaryRepositoryRequestDTO: {
            /**
             * @example [
             *       "removable_storage"
             *     ]
             */
            acknowledged_risks?: string[];
            /** @example v1.0123456789abcdef */
            assessment_token?: string;
            /** @example Primary Repository */
            name: string;
            /** @example date */
            storage_strategy?: string;
        };
        SetupPrimaryReviewDTO: {
            actions: ("create" | "adopt" | "fresh_elsewhere")[];
            assessment: components["schemas"]["StorageAssessmentDTO"];
            existing?: components["schemas"]["SetupPrimaryExistingDTO"];
            /**
             * @example [
             *       ".lumilio"
             *     ]
             */
            layout_missing?: string[];
            recovery?: components["schemas"]["SetupPrimaryRecoveryDTO"];
            /**
             * @example adoptable
             * @enum {string}
             */
            state: "creatable" | "adoptable" | "layout_repairable" | "registered" | "nonempty_unmarked" | "marker_invalid" | "marker_unsupported" | "unavailable";
        };
        SetupPrimaryTargetDTO: {
            default_storage: components["schemas"]["SetupDefaultStorageDTO"];
            native_host: boolean;
            repository_defaults: components["schemas"]["RepositoryDefaultsDTO"];
            setup_complete: boolean;
            target?: components["schemas"]["SetupPrimaryReviewDTO"];
        };
        SetupStatusDTO: {
            admin_initialized: boolean;
            initialized: boolean;
            next_registration_role: string;
            primary_repository_initialized: boolean;
            /** @description Whether a new account can be registered: always while there is none, afterwards as the administrator set. */
            registration_open: boolean;
            /** @example storage_recovery_required */
            runtime_reason?: string;
            /** @example active */
            runtime_state: string;
        };
        ShareLinkDTO: {
            allow_download: boolean;
            /** Format: int64 */
            asset_count: number;
            /** Format: date-time */
            created_at: string;
            description?: string;
            /** Format: date-time */
            expires_at: string;
            include_originals: boolean;
            /** Format: date-time */
            last_viewed_at?: string;
            /** @description Whether the link asks for a password */
            password_set: boolean;
            /** Format: date-time */
            revoked_at?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            share_id: string;
            /** @enum {string} */
            source_kind: "asset_snapshot" | "album" | "person" | "utility_query" | "pin";
            source_ref?: string;
            /** @enum {string} */
            status: "active" | "revoked";
            title: string;
            /**
             * @description The token of the link's address, while the link is active
             * @example 7yQhF3z9k2mN8pXeR5tVwL1sJ4bC6dA0
             */
            token?: string;
            /** Format: date-time */
            updated_at: string;
            /** Format: int64 */
            view_count: number;
        };
        ShareLinkExpiredProblem: {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 410;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/share/link-expired";
        };
        ShareLinkExpiredProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/share/link-expired";
        };
        ShareLinkRevokedProblem: {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 410;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/share/link-revoked";
        };
        ShareLinkRevokedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/share/link-revoked";
        };
        SharePasswordIncorrectProblem: {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 401;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/share/password-incorrect";
        };
        SharePasswordIncorrectProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/share/password-incorrect";
        };
        SharePasswordRequiredProblem: {
            /** Format: uri */
            instance: string;
            /** @constant */
            status: 401;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/share/password-required";
        };
        SharePasswordRequiredProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/share/password-required";
        };
        SpeciesPredictionMeta: {
            label: string;
            /** Format: float */
            score: number;
        };
        SpeciesReferenceResponseDTO: {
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
            provider: string;
            /** @example Rucervus duvaucelii */
            query: string;
            /** @example https://www.inaturalist.org/taxa/75046 */
            reference_url?: string;
            /** @example Rucervus duvaucelii */
            scientific_name?: string;
            /**
             * Format: int64
             * @example 75046
             */
            taxon_id: number;
            /** @example The barasingha, also called swamp deer, is a deer species distributed in the Indian subcontinent. */
            wikipedia_summary?: string;
            /** @example https://en.wikipedia.org/wiki/Rucervus_duvaucelii */
            wikipedia_url?: string;
        };
        StackByAssetResponseDTO: {
            asset_id: string;
            stack: components["schemas"]["StackDTO"];
        };
        StackDTO: {
            /**
             * Format: int64
             * @example 3
             */
            member_count: number;
            members: components["schemas"]["StackMemberDTO"][];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            stack_id: string;
            /**
             * @example burst
             * @enum {string}
             */
            stack_kind?: "burst" | "manual";
        };
        StackFilterDTO: {
            kinds?: ("burst" | "manual")[];
            /**
             * @example stacked
             * @enum {string}
             */
            membership?: "stacked" | "unstacked";
        };
        StackMemberDTO: {
            /** @example 550e8400-e29b-41d4-a716-446655440001 */
            media_item_id: string;
            /**
             * Format: int32
             * @example 0
             */
            position: number;
            /** @example 550e8400-e29b-41d4-a716-446655440002 */
            primary_asset_id: string;
        };
        StackPreviewDTO: {
            /** @example true */
            stack_cover?: boolean;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            stack_id?: string;
            /**
             * @example burst
             * @enum {string}
             */
            stack_kind?: "burst" | "manual";
            /**
             * Format: int64
             * @example 3
             */
            stack_size?: number;
        };
        StageSummary: {
            /** Format: int64 */
            done?: number;
            /** Format: int64 */
            failed: number;
            /** @enum {string} */
            group: "media" | "catalog";
            /** @enum {string} */
            id: "import" | "scan" | "metadata" | "thumbnails" | "video" | "analysis" | "events" | "places" | "text_search" | "backup";
            /** Format: date-time */
            last_activity_at?: string;
            /** Format: date-time */
            oldest_queued_at?: string;
            /** Format: int64 */
            queued: number;
            /** Format: int64 */
            remaining: number;
            retryable: boolean;
            /** Format: int64 */
            retrying: number;
            /** Format: int64 */
            running: number;
            sources?: {
                [key: string]: number;
            };
            /** @enum {string} */
            status: "attention" | "working" | "retrying" | "waiting" | "idle";
            /** @enum {string} */
            unit: "files" | "repositories" | "updates" | "runs";
        };
        StartCloudImportResponse: {
            run: components["schemas"]["CloudImportRunDTO"];
        };
        StartRepositoryCloudImportRequest: {
            credential_id?: string;
        };
        StorageActionUnavailableProblem: {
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
        StorageActionUnavailableProblemReference: {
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
        StorageAssessmentDTO: {
            can_create: boolean;
            /** @example family-photos */
            directory_name: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            existing_repository_id?: string;
            /**
             * @example create_repository
             * @enum {string}
             */
            intent: "create_repository" | "setup_primary" | "open_repository";
            /**
             * @example absent
             * @enum {string}
             */
            marker_state: "valid" | "absent" | "permission_denied" | "unknown" | "corrupt" | "unsupported_version";
            /** @example storage/unsupported-filesystem */
            problem?: string;
            /**
             * @example [
             *       "removable_storage",
             *       "non_default_location"
             *     ]
             */
            risks: string[];
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id: string;
            /**
             * @example external
             * @enum {string}
             */
            storage_location_kind: "default" | "external";
            /**
             * @example supported
             * @enum {string}
             */
            support: "supported" | "unsupported" | "unknown";
            /** @example v1.0123456789abcdef */
            token: string;
        };
        StorageAssessmentRequestDTO: {
            /** @example family-photos */
            directory_name?: string;
            /**
             * @example create_repository
             * @enum {string}
             */
            intent: "create_repository" | "setup_primary" | "open_repository";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
        };
        StorageAssessmentStaleProblem: {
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
        StorageAssessmentStaleProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/assessment-stale";
        };
        StorageBusyProblem: {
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
        StorageBusyProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/busy";
        };
        StorageCapacityGroupDTO: {
            /**
             * Format: int64
             * @example 500000000000
             */
            available_bytes?: number;
            /** @example true */
            capacity_known: boolean;
            /** @example true */
            grouping_known: boolean;
            /** @example 0 */
            id: string;
            /**
             * Format: int64
             * @example 1000000000000
             */
            total_bytes?: number;
        };
        StorageConfirmationRequiredProblem: {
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
        StorageConfirmationRequiredProblemReference: {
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
        StorageDiagnosticDTO: {
            /** Format: int64 */
            available_bytes?: number;
            canonical_path: string;
            capacity_known: boolean;
            case_behavior_known: boolean;
            case_sensitive: boolean;
            cloud_sync_provider?: string;
            device?: string;
            effective_gid?: string;
            effective_uid?: string;
            filesystem?: string;
            /** Format: int64 */
            inode?: number;
            /**
             * @example default
             * @enum {string}
             */
            kind?: "default" | "external";
            /** Format: date-time */
            last_coordination?: string;
            lock_holder?: string;
            marker_uuid?: string;
            mount_fingerprint?: string;
            mount_fingerprint_changed: boolean;
            mount_id?: string;
            mount_source?: string;
            name: string;
            network_filesystem: boolean;
            parent_target_id?: string;
            path: string;
            reachability: string;
            registered_mount_fingerprint?: string;
            removable_likely: boolean;
            /**
             * @example primary
             * @enum {string}
             */
            role?: "primary" | "regular";
            /** Format: int64 */
            safety_margin_bytes?: number;
            target_id: string;
            target_type: string;
            /** Format: int64 */
            total_bytes?: number;
            writable: boolean;
            /** Format: int64 */
            writable_budget_bytes?: number;
        };
        StorageDiagnosticsResponseDTO: {
            /** Format: date-time */
            generated_at: string;
            items: components["schemas"]["StorageDiagnosticDTO"][];
        };
        StorageHostActionExpiredProblem: {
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
        StorageHostActionExpiredProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/host-action-expired";
        };
        StorageHostActionFailedProblem: {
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
        StorageHostActionFailedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/host-action-failed";
        };
        StorageIdentityMismatchProblem: {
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
        StorageIdentityMismatchProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/identity-mismatch";
        };
        StorageLayoutObstructedProblem: {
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
        StorageLayoutObstructedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/layout-obstructed";
        };
        StorageLocationRemovalImpactDTO: {
            /**
             * Format: int64
             * @example 0
             */
            active_operation_count: number;
            /** @example registered_repositories */
            blocking_reason?: string;
            can_remove: boolean;
            /** @example true */
            files_preserved: boolean;
            /**
             * @example external
             * @enum {string}
             */
            kind: "default" | "external";
            /**
             * Format: int64
             * @example 0
             */
            repository_count: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id: string;
            /** @example External Archive */
            storage_location_name: string;
        };
        StorageLocationViewDTO: {
            /**
             * @example [
             *       "reconnect"
             *     ]
             */
            actions: ("reconnect" | "detach")[];
            /** @example registered_repositories */
            blocking_reason?: string;
            can_remove: boolean;
            /** @example 0 */
            capacity_group_id?: string;
            /** @example true */
            files_preserved: boolean;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id: string;
            /**
             * @example default
             * @enum {string}
             */
            kind: "default" | "external";
            /** @example Default Storage */
            name: string;
            /** @example /data/storage */
            path: string;
            /**
             * @example active
             * @enum {string}
             */
            reachability: "active" | "offline" | "error" | "maintenance";
            /**
             * Format: int64
             * @example 2
             */
            repository_count: number;
            unavailable_actions: components["schemas"]["RepositoryActionBlockDTO"][];
        };
        StorageMaterializationRequiredProblem: {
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
        StorageMaterializationRequiredProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/materialization-required";
        };
        StorageNameCollisionProblem: {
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
        StorageNameCollisionProblemReference: {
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
        StorageNotAMountedVolumeProblem: {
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
        StorageNotAMountedVolumeProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/not-a-mounted-volume";
        };
        StorageObservationUnknownProblem: {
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
        StorageObservationUnknownProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/observation-unknown";
        };
        StorageOriginalOnlineProblem: {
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
        StorageOriginalOnlineProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/original-online";
        };
        StorageOwnershipUnavailableProblem: {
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
        StorageOwnershipUnavailableProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/ownership-unavailable";
        };
        StoragePermissionDeniedProblem: {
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
        StoragePermissionDeniedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/permission-denied";
        };
        StorageRecoveryRequiredProblem: {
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
        StorageRecoveryRequiredProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/recovery-required";
        };
        StorageRepositoryVerificationSummaryDTO: {
            /** @example manual */
            mode?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            operation_id?: string;
            /** @example completed */
            status?: string;
        };
        StorageRepositoryViewDTO: {
            /**
             * @example [
             *       "verify",
             *       "rename",
             *       "detach"
             *     ]
             */
            actions: ("verify" | "rename" | "detach" | "reconnect")[];
            /** @example idle */
            activity: string;
            /**
             * Format: int64
             * @example 1240
             */
            asset_count?: number;
            /** @example 0 */
            capacity_group_id?: string;
            /** @example ext4 */
            filesystem?: string;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id: string;
            /** Format: date-time */
            last_scan_at?: string;
            /** Format: int64 */
            missing_count: number;
            /** @example /data/storage */
            mount_path?: string;
            /** @example Family Photos */
            name: string;
            /** @example active */
            reachability: string;
            /** Format: int64 */
            recovery_item_count: number;
            /**
             * @example regular
             * @enum {string}
             */
            role: "primary" | "regular";
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            storage_location_id?: string;
            /** Format: int64 */
            trash_bytes: number;
            /** Format: int64 */
            trash_count: number;
            /** Format: int64 */
            trash_held_count: number;
            unavailable_actions: components["schemas"]["RepositoryActionBlockDTO"][];
            verification?: components["schemas"]["StorageRepositoryVerificationSummaryDTO"];
            write_policy: components["schemas"]["StorageRepositoryWritePolicyDTO"];
        };
        StorageRepositoryWritePolicyDTO: {
            /** @example idle */
            activity: string;
            /** @example manual */
            pause_reason?: string;
        };
        StorageSupportBundleDTO: {
            audit_events: components["schemas"]["LifecycleAuditEventDTO"][];
            diagnostics: components["schemas"]["StorageDiagnosticDTO"][];
            /** Format: date-time */
            generated_at: string;
            paths_redacted: boolean;
        };
        StorageTargetDTO: {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            id: string;
            /** @example Family Photos */
            name: string;
            read: components["schemas"]["AdmissionDecisionDTO"];
            /**
             * @example regular
             * @enum {string}
             */
            role: "primary" | "regular";
            upload: components["schemas"]["AdmissionDecisionDTO"];
        };
        StorageTargetsResponseDTO: {
            targets: components["schemas"]["StorageTargetDTO"][];
        };
        StorageUnsupportedFilesystemProblem: {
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
        StorageUnsupportedFilesystemProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/unsupported-filesystem";
        };
        StorageViewResponseDTO: {
            capacity_groups: components["schemas"]["StorageCapacityGroupDTO"][];
            /** Format: date-time */
            observed_at: string;
            repositories: components["schemas"]["StorageRepositoryViewDTO"][];
            storage_locations: components["schemas"]["StorageLocationViewDTO"][];
        };
        StorageVolumeUnqualifiedProblem: {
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
        StorageVolumeUnqualifiedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/storage/volume-unqualified";
        };
        StudioCanvasBackgroundDTO: {
            /**
             * Format: double
             * @example 180
             */
            angle?: number;
            /**
             * Format: double
             * @example 0.06
             */
            blur?: number;
            /**
             * Format: double
             * @example -0.16
             */
            brightness?: number;
            /** @example #ffffff */
            color?: string;
            /** @example #ffffff */
            from?: string;
            /** @example solid */
            kind: string;
            /**
             * Format: double
             * @example 1.12
             */
            overscan?: number;
            /** @example #d4d4d4 */
            to?: string;
        };
        StudioCanvasDTO: {
            background: components["schemas"]["StudioCanvasBackgroundDTO"];
            /**
             * Format: double
             * @example 0
             */
            innerRadius: number;
            /**
             * Format: double
             * @example 0
             */
            outerRadius: number;
            pad: components["schemas"]["StudioCanvasPadDTO"];
            scrim?: components["schemas"]["StudioCanvasScrimDTO"];
            /**
             * Format: double
             * @example 0
             */
            vignette: number;
        };
        StudioCanvasPadDTO: {
            /**
             * Format: double
             * @example 0.18
             */
            bottom: number;
            /**
             * Format: double
             * @example 0
             */
            left: number;
            /**
             * Format: double
             * @example 0
             */
            right: number;
            /**
             * Format: double
             * @example 0
             */
            top: number;
        };
        StudioCanvasScrimDTO: {
            /** @example bottom */
            edge: string;
            /** @example rgba(0,0,0,0) */
            from: string;
            /**
             * Format: double
             * @example 0.32
             */
            height: number;
            /** @example rgba(0,0,0,0.5) */
            to: string;
        };
        StudioEditAdjustmentsDTO: {
            /**
             * Format: double
             * @example 0
             */
            blacks: number;
            /**
             * Format: double
             * @example 0
             */
            clarity: number;
            /**
             * Format: double
             * @example 0
             */
            contrast: number;
            crop?: components["schemas"]["StudioEditCropDTO"];
            /**
             * Format: double
             * @example 0
             */
            exposure: number;
            /** @example false */
            flipHorizontal: boolean;
            /** @example false */
            flipVertical: boolean;
            /**
             * Format: double
             * @example 0
             */
            highlights: number;
            /**
             * Format: double
             * @example 0
             */
            noiseReduction: number;
            /**
             * Format: double
             * @example 0
             */
            rotation: number;
            /**
             * Format: double
             * @example 0
             */
            saturation: number;
            /**
             * Format: double
             * @example 0
             */
            shadows: number;
            /**
             * Format: double
             * @example 0
             */
            sharpness: number;
            /**
             * Format: double
             * @example 0
             */
            temperature: number;
            /**
             * Format: double
             * @example 0
             */
            tint: number;
            /**
             * Format: double
             * @example 0
             */
            vibrance: number;
            /**
             * Format: double
             * @example 0
             */
            whites: number;
        };
        StudioEditCropDTO: {
            /**
             * Format: double
             * @example 800
             */
            height: number;
            /**
             * Format: double
             * @example 1000
             */
            width: number;
            /**
             * Format: double
             * @example 0
             */
            x: number;
            /**
             * Format: double
             * @example 0
             */
            y: number;
        };
        StudioLayerDTO: {
            /** @example center */
            align?: string;
            background?: components["schemas"]["StudioTextBackgroundDTO"];
            /** @example fujifilm */
            brand?: string;
            /** @example #1a1a1a */
            color?: string;
            fill?: components["schemas"]["StudioLayerFillDTO"];
            font?: components["schemas"]["StudioTextFontDTO"];
            /** @example true */
            fromTemplate: boolean;
            /** @example text-lz4k2p-1 */
            id: string;
            /**
             * Format: double
             * @example 1
             */
            opacity: number;
            /**
             * Format: double
             * @example 0
             */
            rotation: number;
            shadow?: components["schemas"]["StudioLayerShadowDTO"];
            /**
             * Format: double
             * @example 0.12
             */
            size?: number;
            /** @example false */
            strikethrough?: boolean;
            stroke?: components["schemas"]["StudioTextStrokeDTO"];
            /** @example X-T5 */
            text?: string;
            /** @example none */
            textCase?: string;
            /** @example text */
            type: string;
            /** @example false */
            underline?: boolean;
            /** @example wordmark */
            variant?: string;
            /**
             * Format: double
             * @example 0.5
             */
            x: number;
            /**
             * Format: double
             * @example 0.9
             */
            y: number;
        };
        StudioLayerFillDTO: {
            /**
             * Format: double
             * @example 90
             */
            angle?: number;
            /** @example #ffffff */
            color?: string;
            /** @example #ffffff */
            from?: string;
            /**
             * Format: double
             * @example 1
             */
            fromOpacity?: number;
            /** @example solid */
            kind: string;
            /**
             * Format: double
             * @example 1
             */
            opacity?: number;
            /** @example #d2a05a */
            to?: string;
            /**
             * Format: double
             * @example 1
             */
            toOpacity?: number;
        };
        StudioLayerShadowDTO: {
            /**
             * Format: double
             * @example 0.006
             */
            blur: number;
            /** @example #000000 */
            color: string;
            /**
             * Format: double
             * @example 0
             */
            offsetX: number;
            /**
             * Format: double
             * @example 0.003
             */
            offsetY: number;
            /**
             * Format: double
             * @example 0.6
             */
            opacity: number;
        };
        StudioTextBackgroundDTO: {
            fill: components["schemas"]["StudioLayerFillDTO"];
            padding: components["schemas"]["StudioTextBackgroundPaddingDTO"];
        };
        StudioTextBackgroundPaddingDTO: {
            /**
             * Format: double
             * @example 0.15
             */
            bottom: number;
            /**
             * Format: double
             * @example 0.25
             */
            left: number;
            /**
             * Format: double
             * @example 0.25
             */
            right: number;
            /**
             * Format: double
             * @example 0.15
             */
            top: number;
        };
        StudioTextFontDTO: {
            /** @example Plus Jakarta Sans */
            family: string;
            /** @example false */
            italic: boolean;
            /**
             * Format: double
             * @example 1.2
             */
            lineHeight: number;
            /**
             * Format: double
             * @example 0.06
             */
            size: number;
            /**
             * Format: double
             * @example 0
             */
            tracking: number;
            /**
             * Format: int64
             * @example 400
             */
            weight: number;
        };
        StudioTextStrokeDTO: {
            /** @example #000000 */
            color: string;
            /**
             * Format: double
             * @example 0.002
             */
            width: number;
        };
        SuccessResponse: {
            /** @example Operation completed successfully */
            message: string;
        };
        Summary: {
            /** Format: date-time */
            generated_at: string;
            overview: components["schemas"]["Overview"];
            stages: components["schemas"]["StageSummary"][];
        };
        SystemSettingsDTO: {
            backup: components["schemas"]["BackupSettingsDTO"];
            geocoding: components["schemas"]["GeocodingSettingsDTO"];
            llm: components["schemas"]["LLMSettingsDTO"];
            ml: components["schemas"]["MLSettingsDTO"];
            registration: components["schemas"]["RegistrationSettingsDTO"];
            tailscale: components["schemas"]["TailscaleSettingsDTO"];
            /** Format: date-time */
            updated_at: string;
            /** Format: int32 */
            updated_by?: number;
        };
        TOTPSetupRequestDTO: {
            security_token: string;
        };
        TOTPSetupResponseDTO: {
            account_name: string;
            /** Format: date-time */
            expires_at: string;
            issuer: string;
            otpauth_uri: string;
            secret: string;
            setup_token: string;
        };
        TagDTO: {
            category?: string;
            /** Format: int32 */
            tag_id: number;
            tag_name: string;
        };
        TagListResponseDTO: {
            tags: components["schemas"]["TagDTO"][];
        };
        TagSummaryDTO: {
            /**
             * Format: int64
             * @example 37
             */
            asset_count: number;
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            cover_asset_id?: string;
            /** Format: date-time */
            last_used_at?: string;
            /** @example manual */
            source?: string;
            /**
             * Format: int32
             * @example 42
             */
            tag_id: number;
            /** @example document */
            tag_name: string;
        };
        TagSummaryListResponseDTO: {
            tags: components["schemas"]["TagSummaryDTO"][];
        };
        TailscaleCapabilitiesDTO: {
            available: boolean;
        };
        TailscaleSettingsDTO: {
            /** @description Whether the server joins a tailnet and serves there over HTTPS too. */
            enabled: boolean;
        };
        TailscaleStatusDTO: {
            /** @description Where to add the server to a tailnet, with needs_sign_in. */
            sign_in_url?: string;
            /**
             * @description What is left before the server answers at its tailnet address.
             * @example on
             * @enum {string}
             */
            state: "off" | "starting" | "needs_sign_in" | "needs_approval" | "needs_https" | "on" | "failed";
            /**
             * @description The server's tailnet address, with on.
             * @example https://lumilio.example.ts.net
             */
            url?: string;
        };
        TimeBucket: {
            /** Format: int64 */
            count: number;
            label: string;
            /** Format: int64 */
            value: number;
        };
        TimeDistributionResponse: {
            data: components["schemas"]["TimeBucket"][];
            type: string;
        };
        ToolInfoResponse: {
            desc: string;
            extra?: {
                [key: string]: unknown;
            };
            name: string;
        };
        UnlockPublicShareRequestDTO: {
            password: string;
        };
        UnlockPublicShareResponseDTO: {
            /** Format: date-time */
            expires_at: string;
            token: string;
        };
        UpdateAgentPinLayoutRequest: {
            layouts: components["schemas"]["AgentPinLayoutItemDTO"][];
        };
        UpdateAgentPinRequest: {
            /** @example Kyoto 2025 */
            title?: string;
            /** @example number_card */
            widget?: string;
        };
        UpdateAlbumRequestDTO: {
            album_name?: string | null;
            /** @description default or bio */
            album_type?: string;
            cover_asset_id?: string | null;
            description?: string | null;
        };
        UpdateAssetPositionRequestDTO: {
            /** Format: int32 */
            position: number;
        };
        UpdateAssetRequestDTO: {
            specific_metadata?: components["schemas"]["PhotoSpecificMetadata"] | components["schemas"]["VideoSpecificMetadata"] | components["schemas"]["AudioSpecificMetadata"];
        };
        UpdateBackupSettingsDTO: {
            enabled?: boolean;
            /** Format: int32 */
            interval_hours?: number;
            /** Format: int32 */
            keep_last?: number;
        };
        UpdateDescriptionRequestDTO: {
            /** @example A beautiful sunset photo */
            description?: string;
        };
        UpdateGeocodingSettingsDTO: {
            language?: string;
            nominatim_endpoint?: string;
            /** @enum {string} */
            provider?: "disabled" | "nominatim";
            user_agent?: string;
        };
        UpdateLLMSettingsDTO: {
            agent_enabled?: boolean;
            api_key?: string;
            base_url?: string;
            model_name?: string;
            provider?: string;
        };
        UpdateLikeRequestDTO: {
            /** @example true */
            liked?: boolean;
        };
        UpdateLumenRegionRequestDTO: {
            hidden?: boolean;
            /** @description The user's name for the region; empty takes it away again */
            name?: string;
        };
        UpdateMLSettingsDTO: {
            bioclip_enabled?: boolean;
            face_enabled?: boolean;
            ocr_enabled?: boolean;
            semantic_enabled?: boolean;
            /** Format: int32 */
            video_long_threshold_seconds?: number;
            /** Format: int32 */
            video_max_frames?: number;
            /** Format: double */
            video_scene_threshold?: number;
            video_semantic_enabled?: boolean;
        };
        UpdateOwnProfileRequestDTO: {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            avatar_asset_id?: string;
            /** @example Alex Chen */
            display_name?: string;
        };
        UpdatePersonRequestDTO: {
            name: string;
        };
        UpdateRatingAndLikeRequestDTO: {
            /** @example true */
            liked?: boolean;
            /**
             * Format: int64
             * @example 5
             */
            rating?: number;
        };
        UpdateRatingRequestDTO: {
            /**
             * Format: int64
             * @example 5
             */
            rating?: number;
        };
        UpdateRegistrationSettingsDTO: {
            open?: boolean;
        };
        UpdateShareLinkRequestDTO: {
            allow_download?: boolean;
            description?: string;
            /**
             * Format: int64
             * @example 30
             */
            extend_days?: number;
            include_originals?: boolean;
            title?: string;
        };
        UpdateSystemSettingsDTO: {
            backup?: components["schemas"]["UpdateBackupSettingsDTO"];
            geocoding?: components["schemas"]["UpdateGeocodingSettingsDTO"];
            llm?: components["schemas"]["UpdateLLMSettingsDTO"];
            ml?: components["schemas"]["UpdateMLSettingsDTO"];
            registration?: components["schemas"]["UpdateRegistrationSettingsDTO"];
            tailscale?: components["schemas"]["UpdateTailscaleSettingsDTO"];
        };
        UpdateTailscaleSettingsDTO: {
            enabled?: boolean;
        };
        UploadConfigResponseDTO: {
            /** Format: int64 */
            chunk_size: number;
            /** Format: int64 */
            max_concurrent: number;
            /** Format: int64 */
            max_in_flight_requests: number;
            /** Format: int64 */
            memory_buffer: number;
            /** Format: int64 */
            merge_concurrency: number;
        };
        UploadOperationStatusDTO: {
            /** @example photo.jpg */
            file_name: string;
            problem?: components["schemas"]["ProblemReference"];
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id: string;
            /** @example completed */
            status: string;
            /** @example true */
            success: boolean;
            /** @example true */
            terminal: boolean;
        };
        UploadOperationStatusResponseDTO: {
            operations: components["schemas"]["UploadOperationStatusDTO"][];
        };
        UploadPrecheckFileDTO: {
            /** @example blake3-size-first-last-1m-v1 */
            fingerprint_version?: string;
            /** @example abcd1234567890 */
            hash: string;
            /** @example true */
            is_quick?: boolean;
            /**
             * Format: int64
             * @example 1048576
             */
            size: number;
        };
        UploadPrecheckRequestDTO: {
            files: components["schemas"]["UploadPrecheckFileDTO"][];
            /**
             * @description Target Repository ID; the primary Repository when empty
             * @example 550e8400-e29b-41d4-a716-446655440000
             */
            repository_id?: string;
        };
        UploadPrecheckResponseDTO: {
            /**
             * Format: int64
             * @example 3
             */
            duplicate_count: number;
            results: components["schemas"]["UploadPrecheckResultDTO"][];
        };
        UploadPrecheckResultDTO: {
            /** @example 550e8400-e29b-41d4-a716-446655440000 */
            asset_id?: string;
            /** @example true */
            candidate: boolean;
            /** @example true */
            duplicate: boolean;
            /** @example photo.jpg */
            file_name?: string;
            /** @example abcd1234567890 */
            hash: string;
        };
        UploadProcessingFailedProblem: {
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
        UploadProcessingFailedProblemReference: {
            /** Format: uri */
            instance: string;
            retryable?: boolean;
            /**
             * @description discriminator enum property added by openapi-typescript
             * @enum {string}
             */
            type: "https://lumilio.org/problems/upload/processing-failed";
        };
        UploadProgressResponseDTO: {
            sessions: components["schemas"]["SessionProgressDTO"][];
            summary: components["schemas"]["ProgressSummaryDTO"];
        };
        UploadResponseDTO: {
            /** @example abcd1234567890 */
            content_hash: string;
            /** @example photo.jpg */
            file_name: string;
            /** @example File received and queued for processing */
            message: string;
            /** @example 21a0a629-7329-4623-9f0c-a53b99878edc */
            receipt_id: string;
            /**
             * Format: int64
             * @example 1048576
             */
            size: number;
            /** @example processing */
            status: string;
        };
        UploadSessionResponseDTO: {
            /** Format: int64 */
            bytes_received: number;
            receipt_id?: string;
            received_chunks: number[];
            session_id: string;
            status: string;
            /** Format: int64 */
            total_chunks: number;
        };
        UserDTO: {
            avatar_asset_id?: string;
            /** Format: date-time */
            created_at: string;
            display_name: string;
            is_active: boolean;
            /** Format: date-time */
            last_login?: string;
            permissions: string[];
            role: string;
            /** Format: date-time */
            updated_at: string;
            /** Format: int64 */
            user_id: number;
            username: string;
        };
        ValidateLLMSettingsRequestDTO: {
            api_key?: string;
            /** @example https://api.openai.com/v1 */
            base_url?: string;
            /** @example gpt-4.1-mini */
            model_name: string;
            /** @example openai */
            provider: string;
            use_stored_api_key?: boolean;
        };
        ValidateLLMSettingsResponseDTO: {
            valid: boolean;
        };
        VerifyCloudAuthChallengeRequest: {
            inputs: {
                [key: string]: string;
            };
        };
        VerifyCloudAuthChallengeResponse: {
            /** @example connected */
            auth_status: string;
            credential: components["schemas"]["CloudCredentialDTO"];
        };
        VerifyMFARequestDTO: {
            code: string;
            /** @enum {string} */
            method: "totp" | "recovery_code";
            mfa_token: string;
        };
        VideoSpecificMetadata: {
            /**
             * Format: int64
             * @example 1000000
             */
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
            /**
             * Format: double
             * @example 30
             */
            frame_rate?: number;
        };
        YearCountDTO: {
            /**
             * Format: int64
             * @example 1240
             */
            count: number;
            /**
             * Format: int64
             * @example 2025
             */
            year: number;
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
