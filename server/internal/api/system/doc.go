// Package system is the HTTP transport of [server/internal/system] and
// [server/internal/lumen]: health probes, first-run setup status and the
// Primary Repository target review, system settings and the runtime-info
// snapshot, the SQLite backups and their restores, the public capabilities
// and administrator Lumen diagnostics, and the administrator Processing
// stages, their items and retry, and River's delivery diagnostics
// ([Register]). The setup
// commands that create or adopt the Primary Repository are in
// [server/internal/api/storage].
//
// A restore is answered with its accepted operation, flushed to the client,
// before the runtime restarts into it ([httpx.JSONStream]); the client then
// polls the operation across the restart. Its request and response types are the OpenAPI
// contract of these operations.
package system
