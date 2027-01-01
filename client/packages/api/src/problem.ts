// Problem Details from the Server (contract 2): normalization and reading,
// ported unchanged from web/src/lib/http-commons/problem.ts. Localization
// lives in the app (client/src/lib/problem.ts): this package carries no copy.
import type { components } from "./schema";

export type KnownProblem = components["schemas"]["ProblemResponse"];
export type KnownProblemType = KnownProblem["type"];
export type KnownProblemReference = components["schemas"]["ProblemReference"];

const INSTANCE_PATTERN = /^urn:lumilio:problem:[0-9a-f]{32}$/;

const KNOWN_TYPES = {
  "about:blank": true,
  "https://lumilio.org/problems/asset/missing": true,
  "https://lumilio.org/problems/asset/offline": true,
  "https://lumilio.org/problems/asset/trashed": true,
  "https://lumilio.org/problems/agent/operation-failed": true,
  "https://lumilio.org/problems/auth/authentication-required": true,
  "https://lumilio.org/problems/auth/invalid-credentials": true,
  "https://lumilio.org/problems/auth/mfa-invalid": true,
  "https://lumilio.org/problems/auth/passkey-unavailable": true,
  "https://lumilio.org/problems/auth/permission-denied": true,
  "https://lumilio.org/problems/auth/rate-limited": true,
  "https://lumilio.org/problems/auth/session-expired": true,
  "https://lumilio.org/problems/auth/untrusted-origin": true,
  "https://lumilio.org/problems/backup/restore-failed": true,
  "https://lumilio.org/problems/bootstrap/app-not-initialized": true,
  "https://lumilio.org/problems/cloud/import-failed": true,
  "https://lumilio.org/problems/lumen/image-semantic-analysis-unavailable": true,
  "https://lumilio.org/problems/media/image-embedding-missing": true,
  "https://lumilio.org/problems/media/invalid-request": true,
  "https://lumilio.org/problems/repository/busy": true,
  "https://lumilio.org/problems/repository/conflict": true,
  "https://lumilio.org/problems/repository/scan-failed": true,
  "https://lumilio.org/problems/repository/scan-incomplete": true,
  "https://lumilio.org/problems/repository/unavailable": true,
  "https://lumilio.org/problems/service/unavailable": true,
  "https://lumilio.org/problems/share/link-expired": true,
  "https://lumilio.org/problems/share/link-revoked": true,
  "https://lumilio.org/problems/share/password-incorrect": true,
  "https://lumilio.org/problems/share/password-required": true,
  "https://lumilio.org/problems/storage/action-unavailable": true,
  "https://lumilio.org/problems/storage/assessment-stale": true,
  "https://lumilio.org/problems/storage/busy": true,
  "https://lumilio.org/problems/storage/confirmation-required": true,
  "https://lumilio.org/problems/storage/host-action-expired": true,
  "https://lumilio.org/problems/storage/host-action-failed": true,
  "https://lumilio.org/problems/storage/identity-mismatch": true,
  "https://lumilio.org/problems/storage/layout-obstructed": true,
  "https://lumilio.org/problems/storage/materialization-required": true,
  "https://lumilio.org/problems/storage/name-collision": true,
  "https://lumilio.org/problems/storage/not-a-mounted-volume": true,
  "https://lumilio.org/problems/storage/observation-unknown": true,
  "https://lumilio.org/problems/storage/original-online": true,
  "https://lumilio.org/problems/storage/recovery-required": true,
  "https://lumilio.org/problems/storage/ownership-unavailable": true,
  "https://lumilio.org/problems/storage/permission-denied": true,
  "https://lumilio.org/problems/storage/unsupported-filesystem": true,
  "https://lumilio.org/problems/storage/volume-unqualified": true,
  "https://lumilio.org/problems/upload/processing-failed": true,
} as const satisfies Record<KnownProblemType, true>;

export type NormalizedProblem =
  | {
      kind: "problem";
      type: string;
      status: number;
      instance: string;
      retryAfterSeconds?: number;
      conflictType?: string;
      repositoryID?: string;
      actions?: readonly string[];
      risks?: readonly string[];
      assessmentToken?: string;
      action?: string;
      blockers?: readonly string[];
      alternatives?: readonly string[];
    }
  | { kind: "abort" }
  | { kind: "network" }
  | { kind: "malformed" };

export type NormalizedProblemReference = {
  type: string;
  instance: string;
  retryable?: boolean;
  retryAfterSeconds?: number;
  conflictType?: string;
  repositoryID?: string;
  actions?: readonly string[];
  risks?: readonly string[];
  assessmentToken?: string;
  action?: string;
  blockers?: readonly string[];
  alternatives?: readonly string[];
};

function record(value: unknown): Record<string, unknown> | undefined {
  if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
  return value as Record<string, unknown>;
}

function safeExtensions(source: Record<string, unknown>) {
  const retryAfterSeconds = Number.isInteger(source.retry_after_seconds) && Number(source.retry_after_seconds) > 0 ? Number(source.retry_after_seconds) : undefined;
  const conflictType = typeof source.conflict_type === "string" && source.conflict_type.length <= 128 ? source.conflict_type : undefined;
  const repositoryID = typeof source.repository_id === "string" && source.repository_id.length <= 128 ? source.repository_id : undefined;
  const actions = boundedCodes(source.actions);
  const risks = boundedCodes(source.risks);
  const assessmentToken = typeof source.assessment_token === "string" && source.assessment_token.length > 0 && source.assessment_token.length <= 256 ? source.assessment_token : undefined;
  const action = typeof source.action === "string" && source.action.length <= 64 ? source.action : undefined;
  const blockers = boundedCodes(source.blockers);
  const alternatives = boundedCodes(source.alternatives);
  return {
    retryAfterSeconds,
    conflictType,
    repositoryID,
    actions,
    risks,
    assessmentToken,
    action,
    blockers,
    alternatives,
  };
}

/** A short list of stable codes; anything longer or non-string is dropped whole. */
function boundedCodes(value: unknown): string[] | undefined {
  return Array.isArray(value) && value.length <= 16 && value.every((code) => typeof code === "string" && code.length <= 64) ? (value as string[]).slice() : undefined;
}

export function normalizeProblem(value: unknown): NormalizedProblem {
  if (isNormalizedProblem(value)) return value;
  if (value instanceof DOMException && value.name === "AbortError") return { kind: "abort" };
  if (value instanceof TypeError) return { kind: "network" };

  const source = record(value);
  if (!source) return { kind: "malformed" };
  if (
    typeof source.type !== "string" ||
    !Number.isInteger(source.status) ||
    Number(source.status) < 400 ||
    Number(source.status) > 599 ||
    typeof source.instance !== "string" ||
    !INSTANCE_PATTERN.test(source.instance)
  ) {
    return { kind: "malformed" };
  }

  return {
    kind: "problem",
    type: source.type,
    status: Number(source.status),
    instance: source.instance,
    ...safeExtensions(source),
  };
}

export function normalizeProblemReference(value: unknown): NormalizedProblemReference | undefined {
  const source = record(value);
  if (!source || typeof source.type !== "string" || typeof source.instance !== "string" || !INSTANCE_PATTERN.test(source.instance)) {
    return undefined;
  }
  const retryable = typeof source.retryable === "boolean" ? source.retryable : undefined;
  return { type: source.type, instance: source.instance, retryable, ...safeExtensions(source) };
}

export function getProblemType(value: unknown): string | undefined {
  const normalized = normalizeProblem(value);
  return normalized.kind === "problem" ? normalized.type : undefined;
}

export function getProblemInstance(value: unknown): string | undefined {
  const normalized = normalizeProblem(value);
  return normalized.kind === "problem" ? normalized.instance : undefined;
}

export function isAbortProblem(value: unknown): boolean {
  return normalizeProblem(value).kind === "abort";
}

export async function readProblemResponse(response: Response): Promise<NormalizedProblem> {
  if (response.ok) return { kind: "malformed" };
  const contentType = response.headers.get("Content-Type")?.split(";", 1)[0]?.trim();
  if (contentType !== "application/problem+json") return { kind: "malformed" };
  const payload: unknown = await response.json().catch(() => undefined);
  return normalizeProblem(payload);
}

export function isKnownType(value: string): value is KnownProblemType {
  return Object.hasOwn(KNOWN_TYPES, value);
}

function isNormalizedProblem(value: unknown): value is NormalizedProblem {
  const source = record(value);
  return Boolean(source && (source.kind === "problem" || source.kind === "abort" || source.kind === "network" || source.kind === "malformed"));
}
