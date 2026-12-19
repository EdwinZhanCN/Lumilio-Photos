package problem

// The typed rows: the 43 Problem types of the contract (legacy: server/internal/api/problem/problem.go).
const (
	AssetMissing                 Code = "asset/missing"
	AssetOffline                 Code = "asset/offline"
	AssetTrashed                 Code = "asset/trashed"
	AuthInvalidCredentials       Code = "auth/invalid-credentials"
	AuthAuthenticationRequired   Code = "auth/authentication-required"
	AuthSessionExpired           Code = "auth/session-expired"
	AuthPasskeyUnavailable       Code = "auth/passkey-unavailable"
	AuthMFAInvalid               Code = "auth/mfa-invalid"
	AuthPermissionDenied         Code = "auth/permission-denied"
	AuthUntrustedOrigin          Code = "auth/untrusted-origin"
	AuthRateLimited              Code = "auth/rate-limited"
	BootstrapAppNotInitialized   Code = "bootstrap/app-not-initialized"
	RepositoryUnavailable        Code = "repository/unavailable"
	RepositoryBusy               Code = "repository/busy"
	RepositoryConflict           Code = "repository/conflict"
	RepositoryScanFailed         Code = "repository/scan-failed"
	RepositoryScanIncomplete     Code = "repository/scan-incomplete"
	StorageConfirmationRequired  Code = "storage/confirmation-required"
	StorageAssessmentStale       Code = "storage/assessment-stale"
	StorageUnsupportedFilesystem Code = "storage/unsupported-filesystem"
	StorageNotAMountedVolume     Code = "storage/not-a-mounted-volume"
	StorageObservationUnknown    Code = "storage/observation-unknown"
	StoragePermissionDenied      Code = "storage/permission-denied"
	StorageMaterializationNeeded Code = "storage/materialization-required"
	StorageActionUnavailable     Code = "storage/action-unavailable"
	StorageBusy                  Code = "storage/busy"
	StorageOwnershipUnavailable  Code = "storage/ownership-unavailable"
	StorageIdentityMismatch      Code = "storage/identity-mismatch"
	StorageOriginalOnline        Code = "storage/original-online"
	StorageVolumeUnqualified     Code = "storage/volume-unqualified"
	StorageNameCollision         Code = "storage/name-collision"
	StorageLayoutObstructed      Code = "storage/layout-obstructed"
	StorageRecoveryRequired      Code = "storage/recovery-required"
	StorageHostActionFailed      Code = "storage/host-action-failed"
	StorageHostActionExpired     Code = "storage/host-action-expired"
	ServiceUnavailable           Code = "service/unavailable"
	MediaInvalidRequest          Code = "media/invalid-request"
	MediaImageEmbeddingMissing   Code = "media/image-embedding-missing"
	LumenSemanticUnavailable     Code = "lumen/image-semantic-analysis-unavailable"
	AgentOperationFailed         Code = "agent/operation-failed"
	UploadProcessingFailed       Code = "upload/processing-failed"
	BackupRestoreFailed          Code = "backup/restore-failed"
	CloudImportFailed            Code = "cloud/import-failed"
)

// The untyped rows: answers the old server gave with problem.About(status, cause).
// Each encodes as about:blank with its recorded status and no member. The list
// is what DESIGN 9.4 names: catalog/busy, bootstrap/not-implemented, and one
// row per decided B7, B8 and B27 site (migration/inputs/questions.md B7, B8,
// B27; migration/QUESTIONS.md B7, B8, B27, E71, E103, E105, E195, E261). Every
// row marked BUG(port) reproduces a status the old server should not give; an
// approved difference later changes one row. A further site is a new row, asked
// for by amendment.
const (
	// CatalogBusy: a request could not get the catalog writer in time (15 U2,
	// INV-52). 503 with Retry-After 5.
	CatalogBusy Code = "catalog/busy"
	// BootstrapNotImplemented: a route the bootstrap router has no handler for
	// (DESIGN 9.1). 501.
	BootstrapNotImplemented Code = "bootstrap/not-implemented"
	// AssetForbidden: another user's asset answers 403 where an unknown id
	// answers 404 (B8). BUG(port): the id's existence is disclosed.
	AssetForbidden Code = "asset/forbidden"
	// CloudCredentialNotFound: a cloud operation on an unknown credential
	// answers 500 (B7, QUESTIONS E71). BUG(port).
	CloudCredentialNotFound Code = "cloud/credential-not-found"

	// The B7 sites (questions.md B7: unknown or foreign ids answer 500 instead
	// of 4xx). Each is BUG(port) with status 500.

	// AuthPasskeyNotFound: DELETE /auth/mfa/passkeys/{id} without passkeys.
	AuthPasskeyNotFound Code = "auth/passkey-not-found"
	// AuthRefreshUserInactive: refresh with a deactivated user's cookie
	// (QUESTIONS E192, E195, E298; recording users-admin-management).
	AuthRefreshUserInactive Code = "auth/refresh-user-inactive"
	// UserAvatarInvalid: admin PATCH /users/{id} with a bad avatar.
	UserAvatarInvalid Code = "user/avatar-invalid"
	// AssetDetachImpactIDInvalid: detach-impact with a non-UUID id.
	AssetDetachImpactIDInvalid Code = "asset/detach-impact-id-invalid"
	// StackOwnersDiffer: stacking assets of two owners.
	StackOwnersDiffer Code = "stack/owners-differ"
	// AlbumInvalid: an album with an empty type or an unknown cover.
	AlbumInvalid Code = "album/invalid"
	// ShareAgentPinUnknown: an unknown agent pin in a share.
	ShareAgentPinUnknown Code = "share/agent-pin-unknown"
	// AgentContextAssetForeign: a context chip naming a foreign asset.
	AgentContextAssetForeign Code = "agent/context-asset-foreign"
	// BackupNameUnknown: restore or delete of an unknown backup name.
	BackupNameUnknown Code = "backup/name-unknown"
	// BackupRestoreIDInvalid: GET /backup-restores/{id} with a non-UUID id.
	BackupRestoreIDInvalid Code = "backup/restore-id-invalid"
	// EventAbsorbed: merging an absorbed (non-active) event (QUESTIONS E103).
	// Other non-active cases take the default's 409 unless a recording holds
	// otherwise; that is not this row.
	EventAbsorbed Code = "event/absorbed"
	// EventOperationFailed: an unmapped SQL or trigger error from an event
	// merge, split, add or remove (QUESTIONS E105; legacy events.go:599-609).
	EventOperationFailed Code = "event/operation-failed"
	// MusicTrackReleasePrecisionInvalid: a track PATCH whose release_precision,
	// once trimmed, is an accepted spelling in any case but not stored as one of
	// unknown, year, month, day ("", whitespace, DAY): the CHECK refuses the
	// write and the unmapped error answers 500 (legacy:
	// server/internal/music/service.go:908-913; amendment 438). BUG(port).
	MusicTrackReleasePrecisionInvalid Code = "music/track-release-precision-invalid"
	// ShareEventAllTrashed: sharing an event whose photos are all trashed
	// (QUESTIONS E261).
	ShareEventAllTrashed Code = "share/event-all-trashed"
	// SearchRepositoryIDInvalid: filter.repository_id that is not a UUID on search.
	SearchRepositoryIDInvalid Code = "search/repository-id-invalid"
	// SettingsLLMProviderUnsupported: a settings patch naming an LLM provider
	// outside the known set (legacy: server/internal/system/settings.go:233-236;
	// the handler maps only ErrInvalidSettings; amendment 457). BUG(port).
	SettingsLLMProviderUnsupported Code = "settings/llm-provider-unsupported"
	// SettingsLLMAgentIncomplete: enabling the agent while its LLM provider,
	// model or key is missing (legacy: settings.go:344-353; amendment 457).
	// BUG(port).
	SettingsLLMAgentIncomplete Code = "settings/llm-agent-incomplete"
	// SettingsLLMProviderNotStored: a known provider the settings table's CHECK
	// does not store, refused at the write (legacy: settings.go:359, :450;
	// 000001_storage_baseline.up.sql:1300; amendment 457). BUG(port).
	SettingsLLMProviderNotStored Code = "settings/llm-provider-not-stored"
	// BrowseEventFilterNoOwner: a list or timeline filtered by event_id in
	// owner.Everyone() with no named owner is refused (DESIGN 6.3, 9.4;
	// amendment 465). BUG(port).
	BrowseEventFilterNoOwner Code = "browse/event-filter-no-owner"

	// The B27 sites (questions.md B27).

	// PersonMergeIntoSelf: POST /people/{id}/merge whose only source is the
	// target answers 500. BUG(port).
	PersonMergeIntoSelf Code = "person/merge-into-self"
	// PersonMergeTargetUnknown: the same body with an unknown target answers
	// 400 (questions.md B27). Recorded as is.
	PersonMergeTargetUnknown Code = "person/merge-target-unknown"
)

// The ordinary about:blank answers (DESIGN 9.4, amendment 418): one row per
// status the old server gave through problem.About(status, cause), with no
// Retry-After. The unit that wrote the old site writes the row of its status;
// internal/httpapi writes the transport's own answers.
const (
	// AboutBadRequest: about:blank with status 400.
	AboutBadRequest Code = "about/bad-request"
	// AboutUnauthorized: about:blank with status 401.
	AboutUnauthorized Code = "about/unauthorized"
	// AboutForbidden: about:blank with status 403.
	AboutForbidden Code = "about/forbidden"
	// AboutNotFound: about:blank with status 404.
	AboutNotFound Code = "about/not-found"
	// AboutRequestTimeout: about:blank with status 408.
	AboutRequestTimeout Code = "about/request-timeout"
	// AboutConflict: about:blank with status 409.
	AboutConflict Code = "about/conflict"
	// AboutGone: about:blank with status 410.
	AboutGone Code = "about/gone"
	// AboutRequestEntityTooLarge: about:blank with status 413.
	AboutRequestEntityTooLarge Code = "about/request-entity-too-large"
	// AboutUnsupportedMediaType: about:blank with status 415.
	AboutUnsupportedMediaType Code = "about/unsupported-media-type"
	// AboutUnprocessableEntity: about:blank with status 422.
	AboutUnprocessableEntity Code = "about/unprocessable-entity"
	// AboutInternalServerError: about:blank with status 500.
	AboutInternalServerError Code = "about/internal-server-error"
	// AboutServiceUnavailable: about:blank with status 503.
	AboutServiceUnavailable Code = "about/service-unavailable"
	// AboutInsufficientStorage: about:blank with status 507.
	AboutInsufficientStorage Code = "about/insufficient-storage"
)

const defaultRecovery = "Correct the documented condition, then retry the operation."

func retry(actor RecoveryActor) RecoveryEntry {
	return RecoveryEntry{Actor: actor, Phase: PhaseAny, Kind: RecoveryRetry}
}

func route(actor RecoveryActor, phase RecoveryPhase, route string) RecoveryEntry {
	return RecoveryEntry{Actor: actor, Phase: phase, Kind: RecoveryRoute, Route: route}
}

func signIn() RecoveryEntry {
	return RecoveryEntry{Actor: ActorUser, Phase: PhaseAny, Kind: RecoverySignIn, Route: RouteLogin}
}

func operator() RecoveryEntry {
	return RecoveryEntry{Actor: ActorOperator, Phase: PhaseAny, Kind: RecoveryOperator}
}

func hostAction(kind string) RecoveryEntry {
	return RecoveryEntry{Actor: ActorDesktopHost, Phase: PhaseRunning, Kind: RecoveryHostAction, Route: RouteStorage, HostAction: kind}
}

// typed is a typed row with the default recovery sentence.
func typed(code Code, status int, entry RecoveryEntry, title, definition string) Row {
	return Row{
		Code: code, Typed: true, Type: Namespace + string(code), Status: status,
		Title: title, Definition: definition, Recovery: defaultRecovery, Entry: entry,
	}
}

func untyped(code Code, status int, retry RetryAfter) Row {
	return Row{Code: code, Type: AboutBlank, Status: status, RetryAfter: retry}
}

func withRecovery(r Row, sentence string) Row {
	r.Recovery = sentence
	return r
}

func withMembers(r Row, members ...Member) Row {
	r.Members = members
	return r
}

func allRows() []Row {
	const (
		s409 = 409
		s503 = 503
		s500 = 500
		s401 = 401
	)
	return []Row{
		typed(AssetMissing, s409, route(ActorAdmin, PhaseRunning, RouteMissingFiles),
			"Asset missing", "The Asset has no present file. Reconnect its Repository or return the file and scan again."),
		typed(AssetOffline, s409, route(ActorAdmin, PhaseRunning, RouteStorage),
			"Asset offline", "All copies of the Asset are in unavailable Repositories."),
		typed(AssetTrashed, s409, route(ActorAdmin, PhaseRunning, RouteRepositoryTrash),
			"Asset trashed", "The Asset is in the Trash. Restore it to open the original."),
		typed(AuthInvalidCredentials, s401, signIn(),
			"Invalid credentials", "The supplied sign-in credentials were not accepted."),
		typed(AuthAuthenticationRequired, s401, signIn(),
			"Authentication required", "A valid authenticated session is required for this operation."),
		typed(AuthSessionExpired, s401, signIn(),
			"Session expired", "The browser session can no longer be refreshed."),
		typed(AuthPasskeyUnavailable, 400, signIn(),
			"Passkey unavailable", "Passkey authentication is unavailable for this request."),
		typed(AuthMFAInvalid, s401, retry(ActorUser),
			"Invalid multi-factor authentication", "The supplied multi-factor authentication proof was not accepted."),
		typed(AuthPermissionDenied, 403, RecoveryEntry{Actor: ActorAdmin, Phase: PhaseAny, Kind: RecoveryNone},
			"Permission denied", "The authenticated user cannot perform this operation."),
		typed(AuthUntrustedOrigin, 403, operator(),
			"Untrusted request origin", "The browser request origin is not trusted for a session-changing operation."),
		func() Row {
			r := withMembers(withRecovery(typed(AuthRateLimited, 429, retry(ActorUser),
				"Too many requests", "Authentication requests are temporarily rate limited."),
				"Wait for Retry-After, then retry the authentication request."),
				Member{Name: "retry_after_seconds", Schema: "integer", Description: "Whole seconds until the request may be retried.", Required: true})
			r.RetryAfter = RetryAfter{Kind: RetryMember, Member: "retry_after_seconds"}
			return r
		}(),
		typed(BootstrapAppNotInitialized, s409, route(ActorAdmin, PhaseSetup, RouteBootstrap),
			"Application not initialized", "First-run setup must finish before this operation is available."),
		typed(RepositoryUnavailable, s503, route(ActorAdmin, PhaseRunning, RouteStorage),
			"Repository unavailable", "The Repository required by the operation is unavailable."),
		func() Row {
			r := withRecovery(typed(RepositoryBusy, s503, retry(ActorUser),
				"Repository busy", "A storage command is reconnecting, copying, or removing the Repository, so the request did not open it. The Repository refuses new reads and writes until the command ends, which it does within its deadline."),
				"Retry the request shortly; nothing was read or changed.")
			r.RetryAfter = RetryAfter{Kind: RetryFixed, Seconds: 5}
			return r
		}(),
		withMembers(withRecovery(typed(RepositoryConflict, s409, route(ActorAdmin, PhaseRunning, RouteStorage),
			"Repository conflict", "Repository state requires an explicit recovery choice."),
			"Choose one of the response's allowed recovery actions, then retry."),
			Member{Name: "conflict_type", Schema: "string", Description: "Stable recovery classification.", Required: true},
			Member{Name: "repository_id", Schema: "string", Description: "Safe Repository identity, when known."},
			Member{Name: "actions", Schema: "array[string]", Description: "Stable recovery actions allowed for this conflict."}),
		typed(RepositoryScanFailed, s500, route(ActorAdmin, PhaseRunning, RouteStorage),
			"Repository scan failed", "An accepted Repository scan could not be completed."),
		typed(RepositoryScanIncomplete, s500, retry(ActorAdmin),
			"Repository scan incomplete", "A Repository scan completed with partial results."),
		withMembers(withRecovery(typed(StorageConfirmationRequired, s409, retry(ActorAdmin),
			"Storage confirmation required", "The storage target carries placement risks that the administrator has not acknowledged for this command."),
			"Review the listed risks, then retry the same command with the assessment token and every risk code acknowledged."),
			Member{Name: "risks", Schema: "array[string]", Description: "Stable risk codes the command requires acknowledged.", Required: true},
			Member{Name: "assessment_token", Schema: "string", Description: "Opaque token binding an acknowledgement to the assessed target facts.", Required: true}),
		typed(StorageAssessmentStale, s409, retry(ActorAdmin),
			"Storage assessment stale", "The facts of the storage target changed since it was assessed, so the supplied acknowledgement no longer applies."),
		typed(StorageUnsupportedFilesystem, s409, route(ActorAdmin, PhaseAny, RouteStorage),
			"Unsupported storage filesystem", "The storage target is on a network or remote filesystem that this release does not support for Storage Locations and Repositories."),
		typed(StorageNotAMountedVolume, s409, operator(),
			"Target is not a mounted volume", "The existing empty target lives in the ephemeral container layer rather than on a mounted host volume."),
		typed(StorageObservationUnknown, s409, retry(ActorAdmin),
			"Storage target could not be observed", "The filesystem facts of the storage target could not be read, so its support and risks are unknown."),
		typed(StoragePermissionDenied, s409, operator(),
			"Storage target access denied", "The Server was denied access to the storage target."),
		typed(StorageMaterializationNeeded, s409, retry(ActorAdmin),
			"Storage target must be downloaded first", "The storage target holds cloud placeholders whose content is not available locally."),
		withMembers(withRecovery(typed(StorageActionUnavailable, s409, route(ActorAdmin, PhaseRunning, RouteStorage),
			"Repository action unavailable", "The role-aware storage policy withholds this Repository action on the current facts, so the command was not run."),
			"Read the blockers and take one of the listed alternatives; the same action is not retried automatically."),
			Member{Name: "action", Schema: "string", Description: "The withheld action: verify, rename, detach, or reconnect.", Required: true},
			Member{Name: "blockers", Schema: "array[string]", Description: "Stable codes naming why the action is withheld.", Required: true},
			Member{Name: "alternatives", Schema: "array[string]", Description: "Stable codes naming legal entries to take instead."}),
		typed(StorageBusy, s409, retry(ActorAdmin),
			"Repository busy", "Another storage command holds the Repository barrier, so this command did not start."),
		typed(StorageOwnershipUnavailable, s409, retry(ActorAdmin),
			"Repository ownership unavailable", "Another process owns the Repository tree, so this Server cannot take the exclusive ownership the command needs."),
		typed(StorageIdentityMismatch, s409, hostAction(HostActionLocateRepository),
			"Repository identity mismatch", "The marker at the path carries a different Repository identity than the registration the command targets."),
		typed(StorageOriginalOnline, s409, route(ActorAdmin, PhaseRunning, RouteStorage),
			"Original Repository still online", "The registered Repository is still present at its original path, so there is nothing to reconnect."),
		withRecovery(typed(StorageVolumeUnqualified, s409, hostAction(HostActionLocateRepository),
			"Volume name rules unqualified", "The name comparison rule of the volume holding the target folder could not be measured, or directories of the tree follow different rules, so the Repository was not registered or reconnected there."),
			"Check that the folder is writable and that no per-directory case-folding flag differs inside the tree, then try again; a volume Lumilio cannot qualify is not used."),
		withMembers(withRecovery(typed(StorageNameCollision, s409, hostAction(HostActionLocateRepository),
			"Destination volume cannot tell indexed names apart", "Under the case or normalization rule of the destination volume, indexed paths of the Repository would share one name, so the reconnect was refused before any row or byte changed."),
			"Rename one of each named pair on the original volume, or reconnect to a volume that distinguishes them; the index was not changed."),
			Member{Name: "collision_count", Schema: "integer", Description: "How many live entries would share another entry's name on the destination.", Required: true},
			Member{Name: "collisions", Schema: "array[object]", Description: "At most ten of the colliding pairs, each with first and second repository-relative paths."}),
		withRecovery(typed(StorageLayoutObstructed, s409, route(ActorAdmin, PhaseSetup, RouteBootstrap),
			"Repository layout repair obstructed", "The Repository at the target is missing part of its layout, and a file or a denied directory sits where the missing directory belongs, so the bounded repair was not run."),
			"Move the obstructing file out of the Repository folder or fix its permissions, then review the setup target again; nothing in the folder was changed. Choosing a fresh Default Storage Location is the other way out."),
		withRecovery(typed(StorageRecoveryRequired, s409, route(ActorAdmin, PhaseRunning, RouteStorage),
			"Repository recovery required", "An interrupted storage operation left the journal of this Repository open; conflicting commands are refused until journal recovery completes."),
			"Let the Server finish journal recovery (it runs at startup and on the maintenance pass), review the recovery inventory of the Repository on the Storage page, then retry."),
		typed(StorageHostActionFailed, s500, route(ActorAdmin, PhaseRunning, RouteStorage),
			"Native host action failed", "An accepted native host action could not be completed."),
		withRecovery(typed(StorageHostActionExpired, s409, route(ActorAdmin, PhaseRunning, RouteStorage),
			"Native host action expired", "A native host action expired before Desktop approved it; nothing was changed."),
			"Send the request again from the Storage page when Desktop is ready to approve it; the request form is kept."),
		typed(ServiceUnavailable, s503, retry(ActorUser),
			"Service unavailable", "A required optional service is currently unavailable."),
		typed(MediaInvalidRequest, 422, RecoveryEntry{Actor: ActorUser, Phase: PhaseAny, Kind: RecoveryNone},
			"Invalid media request", "The requested media operation cannot process the supplied media."),
		typed(MediaImageEmbeddingMissing, s409, route(ActorAdmin, PhaseRunning, RouteSettings),
			"Image embedding missing", "The selected asset does not have an Image Semantic Analysis embedding."),
		typed(LumenSemanticUnavailable, s503, route(ActorAdmin, PhaseRunning, RouteSettings),
			"Image Semantic Analysis unavailable", "Image Semantic Analysis is not currently available."),
		typed(AgentOperationFailed, s500, retry(ActorUser),
			"Agent operation failed", "The Agent operation could not be completed."),
		typed(UploadProcessingFailed, s500, route(ActorAdmin, PhaseRunning, RouteStorage),
			"Upload processing failed", "An accepted upload could not be processed."),
		typed(BackupRestoreFailed, s500, route(ActorAdmin, PhaseRunning, RouteSettings),
			"Backup restore failed", "An accepted database restore could not be completed."),
		typed(CloudImportFailed, s500, retry(ActorUser),
			"Cloud import failed", "An accepted cloud import could not be completed."),

		untyped(CatalogBusy, s503, RetryAfter{Kind: RetryFixed, Seconds: 5}),
		untyped(BootstrapNotImplemented, 501, RetryAfter{}),
		untyped(AssetForbidden, 403, RetryAfter{}),
		untyped(CloudCredentialNotFound, s500, RetryAfter{}),

		// B7 (all BUG(port), 500) and B27 sites.
		untyped(AuthPasskeyNotFound, s500, RetryAfter{}),
		untyped(AuthRefreshUserInactive, s500, RetryAfter{}),
		untyped(UserAvatarInvalid, s500, RetryAfter{}),
		untyped(AssetDetachImpactIDInvalid, s500, RetryAfter{}),
		untyped(StackOwnersDiffer, s500, RetryAfter{}),
		untyped(AlbumInvalid, s500, RetryAfter{}),
		untyped(ShareAgentPinUnknown, s500, RetryAfter{}),
		untyped(AgentContextAssetForeign, s500, RetryAfter{}),
		untyped(BackupNameUnknown, s500, RetryAfter{}),
		untyped(BackupRestoreIDInvalid, s500, RetryAfter{}),
		untyped(EventAbsorbed, s500, RetryAfter{}),
		untyped(EventOperationFailed, s500, RetryAfter{}),
		untyped(MusicTrackReleasePrecisionInvalid, s500, RetryAfter{}),
		untyped(ShareEventAllTrashed, s500, RetryAfter{}),
		untyped(SearchRepositoryIDInvalid, s500, RetryAfter{}),
		untyped(SettingsLLMProviderUnsupported, s500, RetryAfter{}),
		untyped(SettingsLLMAgentIncomplete, s500, RetryAfter{}),
		untyped(SettingsLLMProviderNotStored, s500, RetryAfter{}),
		untyped(BrowseEventFilterNoOwner, s500, RetryAfter{}),
		untyped(PersonMergeIntoSelf, s500, RetryAfter{}),
		untyped(PersonMergeTargetUnknown, 400, RetryAfter{}),

		// The ordinary about:blank rows (DESIGN 9.4).
		untyped(AboutBadRequest, 400, RetryAfter{}),
		untyped(AboutUnauthorized, 401, RetryAfter{}),
		untyped(AboutForbidden, 403, RetryAfter{}),
		untyped(AboutNotFound, 404, RetryAfter{}),
		untyped(AboutRequestTimeout, 408, RetryAfter{}),
		untyped(AboutConflict, 409, RetryAfter{}),
		untyped(AboutGone, 410, RetryAfter{}),
		untyped(AboutRequestEntityTooLarge, 413, RetryAfter{}),
		untyped(AboutUnsupportedMediaType, 415, RetryAfter{}),
		untyped(AboutUnprocessableEntity, 422, RetryAfter{}),
		untyped(AboutInternalServerError, 500, RetryAfter{}),
		untyped(AboutServiceUnavailable, 503, RetryAfter{}),
		untyped(AboutInsufficientStorage, 507, RetryAfter{}),
	}
}
