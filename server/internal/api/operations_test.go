package api

import (
	"strings"
	"testing"

	"server/internal/api/httpx"

	"github.com/danielgtaylor/huma/v2"
)

// Every Huma operation runs the guards its gin route ran, in the same
// order: the setup gate, optional or required authentication, and the
// administrator check. A missing or reordered guard changes which Problem
// a caller gets, or lets one through.
func TestOperationsKeepTheirGuards(t *testing.T) {
	const (
		I  = httpx.Initialized
		OA = httpx.OptionalAuth
		A  = httpx.Auth
		AD = httpx.Admin
		TO = httpx.TrustedOrigin
		AA = httpx.AgentAvailable
	)
	settings := []httpx.Guard{A, AD, I}
	// The storage group authenticates, then its administrator subgroup
	// checks the role, then each route but the two create commands (which
	// first-run setup uses) checks the setup gate.
	storage := []httpx.Guard{A, AD, I}
	// Credentials and runs are owner-scoped in the service; the Repository
	// cloud operations are on the administrator-only repositories group.
	cloud := []httpx.Guard{A, I}
	repositories := []httpx.Guard{A, AD, I}
	events := []httpx.Guard{A, I}
	// The people group's gate and optional authentication run before the
	// route's own authentication.
	person := []httpx.Guard{I, OA, A}
	admin := []httpx.Guard{A, AD, I}
	// The Agent's control plane stays usable without a provider; only the
	// runs pass the provider gate.
	agent := []httpx.Guard{I, A}
	agentRuntime := []httpx.Guard{I, A, AA}
	want := map[string][]httpx.Guard{
		"GET /api/v1/health":                        nil,
		"GET /api/v1/health/live":                   nil,
		"GET /api/v1/health/ready":                  nil,
		"GET /api/v1/setup/status":                  nil,
		"GET /api/v1/setup/primary-target":          {A, AD},
		"GET /api/v1/settings/runtime-info":         settings,
		"GET /api/v1/settings/system":               settings,
		"PATCH /api/v1/settings/system":             settings,
		"POST /api/v1/settings/system/validate-llm": settings,
		"GET /api/v1/capabilities":                  {OA},
		"GET /api/v1/admin/lumen/runtime":           {A, AD, I},
		"GET /api/v1/locations/clusters":            {I, OA},
		"GET /api/v1/locations/places":              {I, OA},
		"POST /api/v1/locations/rebuild":            {I, OA, A, AD},
		"GET /api/v1/species/reference":             {I, OA},

		"GET /api/v1/auth/browser-capabilities":           nil,
		"POST /api/v1/auth/register/start":                {TO},
		"POST /api/v1/auth/login/options":                 nil,
		"POST /api/v1/auth/login":                         {TO},
		"POST /api/v1/auth/password-change/complete":      {TO},
		"POST /api/v1/auth/passkeys/login/options":        nil,
		"POST /api/v1/auth/passkeys/login/verify":         {TO},
		"POST /api/v1/auth/mfa/verify":                    {TO},
		"POST /api/v1/auth/security/verify":               {A, TO},
		"GET /api/v1/auth/csrf":                           nil,
		"POST /api/v1/auth/refresh":                       {TO},
		"POST /api/v1/auth/logout":                        {TO},
		"GET /api/v1/auth/me":                             {A},
		"GET /api/v1/auth/media-token":                    {A},
		"GET /api/v1/auth/mfa":                            {A},
		"GET /api/v1/auth/mfa/passkeys":                   {A},
		"POST /api/v1/auth/mfa/passkeys/options":          {A},
		"POST /api/v1/auth/mfa/passkeys/verify":           {A},
		"DELETE /api/v1/auth/mfa/passkeys/{id}":           {A},
		"POST /api/v1/auth/mfa/totp/setup":                {A},
		"POST /api/v1/auth/mfa/totp/enable":               {A},
		"POST /api/v1/auth/mfa/totp/disable":              {A},
		"POST /api/v1/auth/mfa/recovery-codes/regenerate": {A},
		"PATCH /api/v1/users/me/profile":                  {A, I},
		"PATCH /api/v1/users/me/password":                 {A, I},
		"GET /api/v1/users":                               {A, I, AD},
		"PATCH /api/v1/users/{id}":                        {A, I, AD},
		"POST /api/v1/users/{id}/reset-access":            {A, I, AD},

		"GET /api/v1/music/tracks":                                     {A, I},
		"GET /api/v1/music/tracks/{id}":                                {A, I},
		"PATCH /api/v1/music/tracks/{id}":                              {A, I},
		"GET /api/v1/music/tracks/{id}/lyrics":                         {A, I},
		"PUT /api/v1/music/tracks/{id}/lyrics":                         {A, I},
		"POST /api/v1/music/tracks/{id}/reset-overrides":               {A, I},
		"PUT /api/v1/music/tracks/{id}/designation":                    {A, I},
		"PUT /api/v1/music/tracks/{id}/album":                          {A, I},
		"GET /api/v1/music/albums":                                     {A, I},
		"POST /api/v1/music/albums":                                    {A, I},
		"GET /api/v1/music/albums/{id}":                                {A, I},
		"PATCH /api/v1/music/albums/{id}":                              {A, I},
		"GET /api/v1/music/artists":                                    {A, I},
		"GET /api/v1/music/artists/{id}":                               {A, I},
		"PATCH /api/v1/music/artists/{id}":                             {A, I},
		"GET /api/v1/music/playlists":                                  {A, I},
		"POST /api/v1/music/playlists":                                 {A, I},
		"GET /api/v1/music/playlists/{id}":                             {A, I},
		"PATCH /api/v1/music/playlists/{id}":                           {A, I},
		"DELETE /api/v1/music/playlists/{id}":                          {A, I},
		"GET /api/v1/music/playlists/{id}/entries":                     {A, I},
		"POST /api/v1/music/playlists/{id}/entries":                    {A, I},
		"PUT /api/v1/music/playlists/{id}/entries/reorder":             {A, I},
		"DELETE /api/v1/music/playlists/{id}/entries/{entryId}":        {A, I},
		"POST /api/v1/music/playback-sessions":                         {A, I},
		"GET /api/v1/music/playback-sessions/{id}/entries":             {A, I},
		"DELETE /api/v1/music/playback-sessions/{id}":                  {A, I},
		"POST /api/v1/share-links":                                     {A, I},
		"GET /api/v1/share-links":                                      {A, I},
		"GET /api/v1/share-links/{id}":                                 {A, I},
		"PATCH /api/v1/share-links/{id}":                               {A, I},
		"POST /api/v1/share-links/{id}/revoke":                         {A, I},
		"DELETE /api/v1/share-links/{id}":                              {A, I},
		"GET /api/v1/public/shares/{token}":                            {I},
		"POST /api/v1/public/shares/{token}/assets/list":               {I},
		"GET /api/v1/public/shares/{token}/assets/{assetId}/thumbnail": {I},
		"GET /api/v1/public/shares/{token}/assets/{assetId}/web-video": {I},
		"GET /api/v1/public/shares/{token}/assets/{assetId}/web-audio": {I},
		"GET /api/v1/public/shares/{token}/assets/{assetId}/original":  {I},
		"POST /api/v1/public/shares/{token}/download":                  {I},

		"GET /api/v1/people":                             {I, OA},
		"POST /api/v1/people/rebuild":                    {I, OA, A},
		"GET /api/v1/people/{id}":                        {I, OA},
		"GET /api/v1/people/{id}/cover":                  {I, OA},
		"PATCH /api/v1/people/{id}":                      {I, OA, A},
		"POST /api/v1/people/{id}/assets/list":           {I, OA},
		"GET /api/v1/people/{id}/faces":                  {I, OA},
		"GET /api/v1/people/{id}/faces/{faceId}/crop":    {I, OA},
		"POST /api/v1/people/{id}/merge":                 {I, OA, A},
		"POST /api/v1/people/{id}/faces/{faceId}/move":   {I, OA, A},
		"POST /api/v1/people/{id}/faces/{faceId}/remove": {I, OA, A},
		"PUT /api/v1/people/{id}/cover":                  {I, OA, A},
		"PUT /api/v1/people/{id}/hidden":                 {I, OA, A},
		"GET /api/v1/assets/{id}/stack":                  {I, OA},
		"GET /api/v1/assets/{id}/media-item":             {I, OA},
		"DELETE /api/v1/assets/{id}/stack":               {I, OA, A},
		"POST /api/v1/assets/stacks":                     {I, OA, A},
		"POST /api/v1/repositories/{id}/stacks/detect":   {A, AD, I},

		"GET /api/v1/assets/{id}":                           {I, OA},
		"PUT /api/v1/assets/{id}":                           {I, OA},
		"DELETE /api/v1/assets/{id}":                        {I, OA},
		"POST /api/v1/assets/{id}/restore":                  {I, OA},
		"GET /api/v1/assets/{id}/exif":                      {I, OA},
		"GET /api/v1/assets/{id}/sidecar":                   {I, OA},
		"PUT /api/v1/assets/{id}/sidecar":                   {I, OA},
		"GET /api/v1/assets/{id}/availability":              {I, OA},
		"POST /api/v1/assets/delete-impact":                 {I, OA},
		"POST /api/v1/assets/trash":                         {I, OA},
		"POST /api/v1/assets/restore":                       {I, OA},
		"POST /api/v1/assets/delete-permanently":            {I, OA},
		"POST /api/v1/assets/remove-missing":                {I, OA},
		"POST /api/v1/assets/empty-trash":                   {I, OA},
		"GET /api/v1/assets/trash-holds":                    {I, OA},
		"POST /api/v1/assets/accept-retention":              {I, OA},
		"PUT /api/v1/assets/{id}/rating":                    {I, OA},
		"PUT /api/v1/assets/{id}/like":                      {I, OA},
		"PUT /api/v1/assets/{id}/rating-and-like":           {I, OA},
		"PUT /api/v1/assets/{id}/description":               {I, OA},
		"GET /api/v1/assets/tags":                           {I, OA},
		"GET /api/v1/assets/{id}/tags":                      {I, OA},
		"POST /api/v1/assets/{id}/tags":                     {I, OA},
		"DELETE /api/v1/assets/{id}/tags/{tagId}":           {I, OA},
		"POST /api/v1/assets/{id}/reprocess":                {I, OA},
		"POST /api/v1/assets/{id}/albums/{albumId}":         {I, OA},
		"GET /api/v1/assets/{id}/albums":                    {I, OA},
		"POST /api/v1/albums":                               {A, I},
		"GET /api/v1/albums":                                {A, I},
		"GET /api/v1/albums/{id}":                           {A, I},
		"PUT /api/v1/albums/{id}":                           {A, I},
		"DELETE /api/v1/albums/{id}":                        {A, I},
		"GET /api/v1/albums/{id}/assets":                    {A, I},
		"POST /api/v1/albums/{id}/bioclip/rebuild":          {A, I},
		"POST /api/v1/albums/{id}/assets/{assetId}":         {A, I},
		"DELETE /api/v1/albums/{id}/assets/{assetId}":       {A, I},
		"PUT /api/v1/albums/{id}/assets/{assetId}/position": {A, I},
		"GET /api/v1/stats/focal-length":                    {I, OA},
		"GET /api/v1/stats/camera-lens":                     {I, OA},
		"GET /api/v1/stats/time-distribution":               {I, OA},
		"GET /api/v1/stats/daily-activity":                  {I, OA},
		"GET /api/v1/stats/available-years":                 {I, OA},
		"GET /api/v1/duplicates/summary":                    {A, I},
		"GET /api/v1/duplicates/groups":                     {A, I},
		"GET /api/v1/duplicates/groups/{id}":                {A, I},
		"POST /api/v1/duplicates/detect":                    {A, I, AD},
		"POST /api/v1/duplicates/groups/{id}/merge":         {A, I},
		"POST /api/v1/duplicates/groups/{id}/dismiss":       {A, I},
		"GET /api/v1/assets/indexing/stats":                 {I, OA, A, AD},
		"POST /api/v1/assets/indexing/rebuild":              {I, OA, A, AD},
		"GET /api/v1/assets/indexing/rebuild/{receipt_id}":  {I, OA, A, AD},
		"POST /api/v1/classifiers/preview":                  {A, AD, I},

		"POST /api/v1/assets":                        {I, OA},
		"POST /api/v1/assets/batch":                  {I, OA},
		"POST /api/v1/assets/batch/sessions":         {I, OA},
		"GET /api/v1/assets/batch/config":            {I, OA},
		"GET /api/v1/assets/batch/progress":          {I, OA},
		"GET /api/v1/assets/batch/operations":        {I, OA},
		"GET /api/v1/assets/batch/operations/stream": {I, OA},
		"POST /api/v1/assets/precheck":               {I, OA},
		"POST /api/v1/assets/list":                   {I, OA},
		"POST /api/v1/assets/timeline":               {I, OA},
		"POST /api/v1/assets/search":                 {I, OA},
		"POST /api/v1/assets/search/by-image":        {I, OA},
		"GET /api/v1/assets/types":                   {I, OA},
		"GET /api/v1/assets/filter-options":          {I, OA},
		"GET /api/v1/assets/featured":                {I, OA},
		"GET /api/v1/assets/map-points":              {I, OA},
		"GET /api/v1/assets/rating/{rating}":         {I, OA},
		"GET /api/v1/assets/liked":                   {I, OA},
		"GET /api/v1/assets/tag-summaries":           {I, OA},
		"GET /api/v1/assets/folders":                 {I, OA},
		"GET /api/v1/assets/folders/summary":         {I, OA},
		"POST /api/v1/assets/download":               {I, OA},
		"GET /api/v1/assets/{id}/original":           {I, OA},
		"HEAD /api/v1/assets/{id}/original":          {I, OA},
		"GET /api/v1/assets/{id}/export":             {I, OA},
		"GET /api/v1/assets/{id}/video/web":          {I, OA},
		"HEAD /api/v1/assets/{id}/video/web":         {I, OA},
		"GET /api/v1/assets/{id}/audio/web":          {I, OA},
		"HEAD /api/v1/assets/{id}/audio/web":         {I, OA},
		"GET /api/v1/assets/{id}/thumbnail":          {I, OA},
		"HEAD /api/v1/assets/{id}/thumbnail":         {I, OA},

		"GET /api/v1/settings/backups":                                               settings,
		"POST /api/v1/settings/backups":                                              settings,
		"GET /api/v1/settings/backups/{name}/download":                               settings,
		"DELETE /api/v1/settings/backups/{name}":                                     settings,
		"POST /api/v1/settings/backups/{name}/restore":                               settings,
		"GET /api/v1/settings/backup-restores/latest":                                settings,
		"GET /api/v1/settings/backup-restores/{id}":                                  settings,
		"POST /api/v1/setup/primary-repository":                                      {A},
		"POST /api/v1/setup/primary-repository/adopt":                                {A, AD},
		"GET /api/v1/storage/targets":                                                {A, I},
		"POST /api/v1/storage/repositories":                                          {A, AD},
		"POST /api/v1/storage/assessments":                                           {A, AD},
		"GET /api/v1/storage/view":                                                   storage,
		"POST /api/v1/storage/repositories/{id}/rename":                              storage,
		"POST /api/v1/storage/repositories/{id}/detach-impact":                       storage,
		"POST /api/v1/storage/repositories/{id}/detach":                              storage,
		"POST /api/v1/storage/repositories/{id}/verifications":                       storage,
		"GET /api/v1/storage/repositories/{id}/verifications/latest":                 storage,
		"GET /api/v1/storage/repositories/{id}/verifications/{operation_id}":         storage,
		"POST /api/v1/storage/repositories/{id}/verifications/{operation_id}/cancel": storage,
		"GET /api/v1/storage/repositories/{id}/verifications":                        storage,
		"GET /api/v1/storage/repositories/{id}/recovery":                             storage,
		"GET /api/v1/storage/repositories/{id}/recovery/items/{item}/content":        storage,
		"DELETE /api/v1/storage/repositories/{id}/recovery/items/{item}":             storage,
		"POST /api/v1/storage/locations/{id}/detach-impact":                          storage,
		"POST /api/v1/storage/locations/{id}/detach":                                 storage,
		"GET /api/v1/storage/candidates":                                             storage,
		"POST /api/v1/storage/candidates/open":                                       storage,
		"POST /api/v1/storage/candidates/resolve":                                    storage,
		"GET /api/v1/storage/native-capability":                                      storage,
		"GET /api/v1/storage/native-tasks":                                           storage,
		"POST /api/v1/storage/native-tasks":                                          storage,
		"GET /api/v1/storage/native-tasks/{id}":                                      storage,
		"POST /api/v1/storage/native-tasks/{id}/resolve":                             storage,
		"POST /api/v1/storage/native-tasks/{id}/cancel":                              storage,
		"GET /api/v1/storage/diagnostics":                                            storage,
		"GET /api/v1/storage/support-bundle":                                         storage,
		"GET /api/v1/storage/audit":                                                  storage,

		"GET /api/v1/repositories/{id}/cloud":                repositories,
		"POST /api/v1/repositories/{id}/cloud/sources":       repositories,
		"POST /api/v1/repositories/{id}/cloud/import":        repositories,
		"GET /api/v1/cloud/providers":                        cloud,
		"GET /api/v1/cloud/credentials":                      cloud,
		"POST /api/v1/cloud/credentials":                     cloud,
		"POST /api/v1/cloud/credentials/{id}/auth-challenge": cloud,
		"POST /api/v1/cloud/credentials/{id}/disconnect":     cloud,
		"POST /api/v1/cloud/credentials/{id}/reconnect":      cloud,
		"DELETE /api/v1/cloud/credentials/{id}":              cloud,
		"GET /api/v1/cloud/import-runs/{id}":                 cloud,
		"POST /api/v1/cloud/import-runs/{id}/cancel":         cloud,
		"POST /api/v1/cloud/import-runs/{id}/resume":         cloud,
		"POST /api/v1/cloud/sync":                            cloud,
		"GET /api/v1/people/{id}/events":                     person,
		"GET /api/v1/people/{id}/relations":                  person,
		"GET /api/v1/events":                                 events,
		"GET /api/v1/events/rebuild/status":                  events,
		"POST /api/v1/events/rebuild":                        events,
		"PATCH /api/v1/events/rebuild/state":                 events,
		"POST /api/v1/events/merge":                          events,
		"GET /api/v1/events/{id}":                            events,
		"GET /api/v1/events/{id}/assets":                     events,
		"GET /api/v1/events/{id}/relations":                  events,
		"PATCH /api/v1/events/{id}":                          events,
		"POST /api/v1/events/{id}/share":                     events,
		"POST /api/v1/events/{id}/split":                     events,
		"POST /api/v1/events/{id}/members":                   events,
		"DELETE /api/v1/events/{id}/members/{mediaItemId}":   events,
		"GET /api/v1/admin/processing":                       admin,
		"GET /api/v1/admin/processing/diagnostics":           admin,
		"GET /api/v1/admin/processing/stages/{stage}/items":  admin,
		"POST /api/v1/admin/processing/stages/{stage}/retry": admin,
		"POST /api/v1/agent/chat":                            agentRuntime,
		"POST /api/v1/agent/chat/resume":                     agentRuntime,
		"POST /api/v1/agent/chat/cancel":                     agent,
		"GET /api/v1/agent/effects/{id}":                     agent,
		"GET /api/v1/agent/tools":                            agent,
		"GET /api/v1/agent/refs/{id}":                        agent,
		"GET /api/v1/agent/refs/{id}/assets":                 agent,
		"GET /api/v1/agent/refs/{id}/music":                  agent,
		"POST /api/v1/agent/pins":                            agent,
		"GET /api/v1/agent/pins":                             agent,
		"GET /api/v1/agent/pins/{id}":                        agent,
		"GET /api/v1/agent/pins/{id}/assets":                 agent,
		"POST /api/v1/agent/pins/{id}/assets/list":           agent,
		"POST /api/v1/agent/pins/{id}/assets/search":         agent,
		"PATCH /api/v1/agent/pins/layout":                    agent,
		"PATCH /api/v1/agent/pins/{id}":                      agent,
		"DELETE /api/v1/agent/pins/{id}":                     agent,
	}
	spec := httpx.NewSpecAPI()
	RegisterOperations(spec, Operations{})
	got := map[string][]httpx.Guard{}
	for path, item := range spec.OpenAPI().Paths {
		for method, operation := range map[string]*huma.Operation{
			"GET": item.Get, "POST": item.Post, "PUT": item.Put, "PATCH": item.Patch, "DELETE": item.Delete, "HEAD": item.Head,
		} {
			if operation != nil {
				got[method+" "+path] = httpx.Guards(operation)
			}
		}
	}
	for route, guards := range want {
		registered, ok := got[route]
		if !ok {
			t.Errorf("%s is not registered through Huma", route)
			continue
		}
		if names(registered) != names(guards) {
			t.Errorf("%s runs %s, want %s", route, names(registered), names(guards))
		}
		delete(got, route)
	}
	for route, guards := range got {
		t.Errorf("%s (guards %s) has no expectation here; add it", route, names(guards))
	}
}

func names(guards []httpx.Guard) string {
	parts := make([]string, 0, len(guards))
	for _, guard := range guards {
		parts = append(parts, guard.String())
	}
	return "[" + strings.Join(parts, " ") + "]"
}
