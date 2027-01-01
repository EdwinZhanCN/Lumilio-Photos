// Localized Problem messages, ported from web/src/lib/http-commons/problem.ts
// with i18next replaced by nsh/i18n: every key is checked against
// client/locales by nsh check. Normalization lives in lumilio-api.
import { t } from "nsh/i18n";
import { isKnownType, normalizeProblem, normalizeProblemReference, type KnownProblemType } from "lumilio-api";
import { CredentialError } from "../platform/auth";
import { tn } from "./i18n";

export function localizeProblem(value: unknown, operationFallback: string): string {
  const normalized = normalizeProblem(value);
  if (normalized.kind !== "problem" || !isKnownType(normalized.type)) return operationFallback;

  return localizeKnownProblem(normalized.type, normalized, operationFallback);
}

export function localizeProblemReference(value: unknown, operationFallback: string): string {
  const normalized = normalizeProblemReference(value);
  if (!normalized || !isKnownType(normalized.type)) return operationFallback;
  return localizeKnownProblem(normalized.type, normalized, operationFallback);
}

export function localizeAPIProblem(value: unknown, operationFallback: string): string {
  if (value instanceof CredentialError) return t("apiErrors.auth.notKept");
  const normalized = normalizeProblem(value);
  if (normalized.kind === "problem") return localizeProblem(normalized, operationFallback);
  return localizeProblemReference(value, operationFallback);
}

/**
 * Localize a Problem type the Server reported outside a response, such as the
 * `problem` code of a storage assessment. Unknown types use the fallback.
 */
export function localizeProblemType(problemType: string, operationFallback: string): string {
  if (!isKnownType(problemType)) return operationFallback;
  return localizeKnownProblem(problemType, {}, operationFallback);
}

function localizeKnownProblem(
  problemType: KnownProblemType,
  facts: {
    retryAfterSeconds?: number;
    conflictType?: string;
    blockers?: readonly string[];
  },
  operationFallback: string,
): string {
  switch (problemType) {
    case "about:blank":
      return operationFallback;
    case "https://lumilio.org/problems/auth/invalid-credentials":
      return t("apiErrors.auth.invalidCredentials");
    case "https://lumilio.org/problems/auth/authentication-required":
      return t("apiErrors.auth.authenticationRequired");
    case "https://lumilio.org/problems/auth/session-expired":
      return t("apiErrors.auth.sessionExpired");
    case "https://lumilio.org/problems/auth/passkey-unavailable":
      return t("apiErrors.auth.passkeyUnavailable");
    case "https://lumilio.org/problems/auth/mfa-invalid":
      return t("apiErrors.auth.mfaInvalid");
    case "https://lumilio.org/problems/auth/permission-denied":
      return t("apiErrors.auth.permissionDenied");
    case "https://lumilio.org/problems/auth/untrusted-origin":
      return t("apiErrors.auth.untrustedOrigin");
    case "https://lumilio.org/problems/auth/rate-limited":
      return facts.retryAfterSeconds ? tn("apiErrors.auth.rateLimitedWithDelay", facts.retryAfterSeconds) : t("apiErrors.auth.rateLimited");
    case "https://lumilio.org/problems/bootstrap/app-not-initialized":
      return t("apiErrors.bootstrap.appNotInitialized");
    case "https://lumilio.org/problems/backup/restore-failed":
      return t("apiErrors.backup.restoreFailed");
    case "https://lumilio.org/problems/cloud/import-failed":
      return t("apiErrors.cloud.importFailed");
    case "https://lumilio.org/problems/repository/unavailable":
      return t("apiErrors.repository.unavailable");
    case "https://lumilio.org/problems/repository/busy":
      return t("apiErrors.repository.busy");
    case "https://lumilio.org/problems/repository/conflict":
      return localizeRepositoryConflict(facts.conflictType);
    case "https://lumilio.org/problems/repository/scan-failed":
      return t("apiErrors.repository.scanFailed");
    case "https://lumilio.org/problems/repository/scan-incomplete":
      return t("apiErrors.repository.scanIncomplete");
    case "https://lumilio.org/problems/share/link-expired":
      return t("apiErrors.share.linkExpired");
    case "https://lumilio.org/problems/share/link-revoked":
      return t("apiErrors.share.linkRevoked");
    case "https://lumilio.org/problems/share/password-required":
      return t("apiErrors.share.passwordRequired");
    case "https://lumilio.org/problems/share/password-incorrect":
      return t("apiErrors.share.passwordIncorrect");
    case "https://lumilio.org/problems/storage/confirmation-required":
      return t("apiErrors.storage.confirmationRequired");
    case "https://lumilio.org/problems/storage/assessment-stale":
      return t("apiErrors.storage.assessmentStale");
    case "https://lumilio.org/problems/storage/action-unavailable":
      return localizeStorageActionUnavailable(facts.blockers);
    case "https://lumilio.org/problems/storage/busy":
      return t("apiErrors.storage.busy");
    case "https://lumilio.org/problems/storage/ownership-unavailable":
      return t("apiErrors.storage.ownershipUnavailable");
    case "https://lumilio.org/problems/storage/identity-mismatch":
      return t("apiErrors.storage.identityMismatch");
    case "https://lumilio.org/problems/storage/original-online":
      return t("apiErrors.storage.originalOnline");
    case "https://lumilio.org/problems/storage/volume-unqualified":
      return t("apiErrors.storage.volumeUnqualified");
    case "https://lumilio.org/problems/storage/name-collision":
      return t("apiErrors.storage.nameCollision");
    case "https://lumilio.org/problems/storage/unsupported-filesystem":
      return t("apiErrors.storage.unsupportedFilesystem");
    case "https://lumilio.org/problems/storage/not-a-mounted-volume":
      return t("apiErrors.storage.notMountedVolume");
    case "https://lumilio.org/problems/storage/observation-unknown":
      return t("apiErrors.storage.observationUnknown");
    case "https://lumilio.org/problems/storage/permission-denied":
      return t("apiErrors.storage.permissionDenied");
    case "https://lumilio.org/problems/storage/materialization-required":
      return t("apiErrors.storage.materializationRequired");
    case "https://lumilio.org/problems/storage/layout-obstructed":
      return t("apiErrors.storage.layoutObstructed");
    case "https://lumilio.org/problems/storage/recovery-required":
      return t("apiErrors.storage.recoveryRequired");
    case "https://lumilio.org/problems/storage/host-action-expired":
      return t("apiErrors.storage.hostActionExpired");
    case "https://lumilio.org/problems/storage/host-action-failed":
      return t("apiErrors.storage.hostActionFailed");
    case "https://lumilio.org/problems/service/unavailable":
      return t("apiErrors.service.unavailable");
    case "https://lumilio.org/problems/asset/missing":
      return t("apiErrors.asset.missing");
    case "https://lumilio.org/problems/asset/offline":
      return t("apiErrors.asset.offline");
    case "https://lumilio.org/problems/asset/trashed":
      return t("apiErrors.asset.trashed");
    case "https://lumilio.org/problems/media/invalid-request":
      return t("apiErrors.media.invalidRequest");
    case "https://lumilio.org/problems/media/image-embedding-missing":
      return t("apiErrors.media.imageEmbeddingMissing");
    case "https://lumilio.org/problems/lumen/image-semantic-analysis-unavailable":
      return t("apiErrors.lumen.imageSemanticAnalysisUnavailable");
    case "https://lumilio.org/problems/agent/operation-failed":
      return t("apiErrors.agent.operationFailed");
    case "https://lumilio.org/problems/upload/processing-failed":
      return t("apiErrors.upload.processingFailed");
    default:
      return assertNever(problemType);
  }
}

/**
 * The first blocker names the reason an action is withheld; the Server lists
 * them most specific first. Unknown codes fall back to the generic refusal
 * rather than rendering a raw identifier. Exported so menus can explain a
 * withheld entry with the same copy the refused command would show.
 */
export function localizeStorageActionBlockers(blockers: readonly string[] | undefined): string {
  return localizeStorageActionUnavailable(blockers);
}

/**
 * Localized sentence for the legal entries the Server lists instead of a
 * withheld action (`alternatives` of storage/action-unavailable and of the
 * storage view's withheld entries). Every alternative code the policy emits
 * has a literal case here; an empty list reads as nothing.
 */
export function localizeStorageActionAlternatives(alternatives: readonly string[] | undefined): string {
  return (alternatives ?? [])
    .map((alternative) => localizeStorageActionAlternative(alternative))
    .filter(Boolean)
    .join(" ");
}

function localizeStorageActionAlternative(alternative: string): string {
  switch (alternative) {
    case "default_configuration":
      return t("apiErrors.storage.alternatives.defaultConfiguration");
    case "recover_operation":
      return t("apiErrors.storage.alternatives.recoverOperation");
    case "wait_for_idle":
      return t("apiErrors.storage.alternatives.waitForIdle");
    case "check_access":
      return t("apiErrors.storage.alternatives.checkAccess");
    default:
      return "";
  }
}

function localizeStorageActionUnavailable(blockers: readonly string[] | undefined): string {
  switch (blockers?.[0]) {
    case "primary_protected":
      return t("apiErrors.storage.actionUnavailable.primaryProtected");
    case "repository_offline":
      return t("apiErrors.storage.actionUnavailable.repositoryOffline");
    case "identity_problem":
      return t("apiErrors.storage.actionUnavailable.identityProblem");
    case "recovery_required":
      return t("apiErrors.storage.actionUnavailable.recoveryRequired");
    case "maintenance":
      return t("apiErrors.storage.actionUnavailable.maintenance");
    case "repository_busy":
      return t("apiErrors.storage.actionUnavailable.repositoryBusy");
    case "pending_operation":
      return t("apiErrors.storage.actionUnavailable.pendingOperation");
    case "original_available":
      return t("apiErrors.storage.actionUnavailable.originalAvailable");
    case "original_inaccessible":
      return t("apiErrors.storage.actionUnavailable.originalInaccessible");
    case "default_protected":
      return t("apiErrors.storage.actionUnavailable.defaultProtected");
    case "registered_repositories":
      return t("apiErrors.storage.actionUnavailable.registeredRepositories");
    default:
      return t("apiErrors.storage.actionUnavailable.generic");
  }
}

function localizeRepositoryConflict(conflictType: string | undefined): string {
  switch (conflictType) {
    case "file_changed":
      return t("apiErrors.asset.fileChanged");
    case "not_trashed":
      return t("apiErrors.asset.notTrashed");
    case "move_failed":
      return t("apiErrors.asset.moveFailed");
    case "repository_identity":
      return t("apiErrors.repository.conflicts.identity");
    case "existing_repository_found":
      return t("apiErrors.repository.conflicts.existingFound");
    case "repository_marker_invalid":
      return t("apiErrors.repository.conflicts.invalidMarker");
    case "storage_location_offline":
      return t("apiErrors.repository.conflicts.storageLocationOffline");
    default:
      return t("apiErrors.repository.conflicts.generic");
  }
}

function assertNever(value: never): never {
  throw new Error(`Unhandled generated Problem type: ${String(value)}`);
}
