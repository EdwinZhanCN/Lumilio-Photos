package problem

// The typed rows: the 47 Problem types of the contract (legacy: server/internal/api/problem/problem.go).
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
	ShareExpired                 Code = "share/link-expired"
	ShareRevoked                 Code = "share/link-revoked"
	SharePasswordRequired        Code = "share/password-required"
	SharePasswordIncorrect       Code = "share/password-incorrect"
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

// The untyped rows that name one refusal site each, so the request log tells
// them apart (problem_code); on the wire each is about:blank with its status
// and no member. catalog/busy and bootstrap/not-implemented are the
// transport's own; the others are client errors of one unit.
const (
	// CatalogBusy: a request could not get the catalog writer in time (15 U2,
	// INV-52). 503 with Retry-After 5.
	CatalogBusy Code = "catalog/busy"
	// BootstrapNotImplemented: a route the bootstrap router has no handler for
	// (DESIGN 9.1). 501.
	BootstrapNotImplemented Code = "bootstrap/not-implemented"
	// OutOfScope: a resource of another user the caller may not use (an
	// Asset, its media, an album). 404, as an unknown id answers, so the
	// answer does not say that the id exists.
	OutOfScope Code = "auth/out-of-scope"
	// CloudCredentialNotFound: a cloud operation naming a credential, an
	// import run or a Repository that does not exist. 404.
	CloudCredentialNotFound Code = "cloud/credential-not-found"
	// AuthPasskeyNotFound: DELETE /auth/mfa/passkeys/{id} on an account with
	// no passkey. 404.
	AuthPasskeyNotFound Code = "auth/passkey-not-found"
	// AuthRegistrationClosed: POST /auth/register/start while registration
	// is closed. 403.
	AuthRegistrationClosed Code = "auth/registration-closed"
	// UserAvatarInvalid: an administrator's PATCH /users/{id} whose avatar is
	// not one of the user's photos. 400.
	UserAvatarInvalid Code = "user/avatar-invalid"
	// StackOwnersDiffer: a manual stack whose media items do not share one
	// owner and one Repository, so fewer than two would remain stacked. 400.
	StackOwnersDiffer Code = "stack/owners-differ"
	// AlbumInvalid: an album with an empty type or a cover that names no
	// Asset. 400.
	AlbumInvalid Code = "album/invalid"
	// BackupNameUnknown: a restore or delete naming no backup in the backups
	// directory. 404.
	BackupNameUnknown Code = "backup/name-unknown"
	// BackupRestoreIDInvalid: GET /settings/backup-restores/{id} whose id is
	// not an identifier, so no operation has it. 404.
	BackupRestoreIDInvalid Code = "backup/restore-id-invalid"
	// EventAbsorbed: a merge that names an absorbed (redirected) event as its
	// survivor or a source; nothing is written. 409.
	EventAbsorbed Code = "event/absorbed"
	// EventOperationFailed: an event merge, split, add or remove that the
	// catalog's integrity triggers refuse, or a merge that would leave the
	// survivor with no member; nothing is written. 409.
	EventOperationFailed Code = "event/operation-failed"
	// ShareEventAllTrashed: sharing an event whose photos are all trashed, so
	// the link would hold no Asset. 400.
	ShareEventAllTrashed Code = "share/event-all-trashed"
	// SearchRepositoryIDInvalid: a search whose filter.repository_id is not an
	// identifier. 400.
	SearchRepositoryIDInvalid Code = "search/repository-id-invalid"
	// SettingsLLMProviderUnsupported: a settings patch naming an LLM provider
	// outside the eight the server supports. 400.
	SettingsLLMProviderUnsupported Code = "settings/llm-provider-unsupported"
	// SettingsLLMAgentIncomplete: enabling the Agent while its LLM provider,
	// model or key is missing. 400.
	SettingsLLMAgentIncomplete Code = "settings/llm-agent-incomplete"
	// BrowseEventFilterNoOwner: an administrator's list, timeline or search
	// filtered by event_id without naming an owner (an Event is one owner's).
	// 400.
	BrowseEventFilterNoOwner Code = "browse/event-filter-no-owner"
	// PersonMergeIntoSelf: POST /people/{id}/merge whose only source is the
	// target. 400.
	PersonMergeIntoSelf Code = "person/merge-into-self"
	// PersonMergeTargetUnknown: the same body with an unknown target. 400.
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

func none(actor RecoveryActor) RecoveryEntry {
	return RecoveryEntry{Actor: actor, Phase: PhaseAny, Kind: RecoveryNone}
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
		typed(AuthPermissionDenied, 403, none(ActorAdmin),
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
		withRecovery(typed(ShareExpired, 410, none(ActorUser),
			"Share link expired", "The link's owner set how long it is open, and that time has passed."),
			"Ask whoever shared the link to extend it."),
		withRecovery(typed(ShareRevoked, 410, none(ActorUser),
			"Share link revoked", "The link's owner has closed it."),
			"Ask whoever shared the link for a new one."),
		withRecovery(typed(SharePasswordRequired, s401, retry(ActorUser),
			"Share password required", "The share link asks for the password its owner set."),
			"Send the password to the link's unlock operation, then retry with the token it answers."),
		withRecovery(typed(SharePasswordIncorrect, s401, retry(ActorUser),
			"Share password incorrect", "The password is not the one the link's owner set."),
			"Check the password with whoever shared the link, then retry."),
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
		typed(MediaInvalidRequest, 422, none(ActorUser),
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
		untyped(OutOfScope, 404, RetryAfter{}),
		untyped(CloudCredentialNotFound, 404, RetryAfter{}),
		untyped(AuthPasskeyNotFound, 404, RetryAfter{}),
		untyped(AuthRegistrationClosed, 403, RetryAfter{}),
		untyped(UserAvatarInvalid, 400, RetryAfter{}),
		untyped(StackOwnersDiffer, 400, RetryAfter{}),
		untyped(AlbumInvalid, 400, RetryAfter{}),
		untyped(BackupNameUnknown, 404, RetryAfter{}),
		untyped(BackupRestoreIDInvalid, 404, RetryAfter{}),
		untyped(EventAbsorbed, s409, RetryAfter{}),
		untyped(EventOperationFailed, s409, RetryAfter{}),
		untyped(ShareEventAllTrashed, 400, RetryAfter{}),
		untyped(SearchRepositoryIDInvalid, 400, RetryAfter{}),
		untyped(SettingsLLMProviderUnsupported, 400, RetryAfter{}),
		untyped(SettingsLLMAgentIncomplete, 400, RetryAfter{}),
		untyped(BrowseEventFilterNoOwner, 400, RetryAfter{}),
		untyped(PersonMergeIntoSelf, 400, RetryAfter{}),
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
