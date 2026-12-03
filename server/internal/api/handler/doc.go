// Package handler implements the gin HTTP controllers that
// [server/internal/api.NewRouter] still mounts: one handler type per domain
// ([AgentHandler], [CloudHandler], [EventHandler], and [QueueHandler]).
// Each leaves for a Huma transport package under server/internal/api in its
// server-structure B11 session; the package is deleted at B11h.
//
// Handlers authenticate and authorize the request, bind and validate DTOs,
// call one service, and translate errors into Problems; long work is
// accepted and tracked, never performed inline.
package handler
