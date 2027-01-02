// First-run setup (web/'s useBootstrapFlow + useRegistrationFlow +
// usePrimarySetup): create the first admin, the Primary Repository, then the
// optional TOTP, passkey and recovery-code steps. Engine-neutral.
import { api, session } from "../../../lib/session";
import { createCredential, passkeysAvailable } from "../../../platform/webauthn";
import { browserCapabilities, loadUser } from "../state";

export interface TotpSetup {
  secret: string;
  otpauth_uri: string;
  setup_token: string;
}

import type { components } from "lumilio-api";

export type PrimaryReview = components["schemas"]["SetupPrimaryReviewDTO"];
export type PrimaryTarget = components["schemas"]["SetupPrimaryTargetDTO"];
export type SetupStatus = components["schemas"]["SetupStatusDTO"];

const fail = (problem: unknown): never => {
  throw problem ?? new Error("request failed");
};

const TAKEN = "username taken";
/** Whether {@link registerAdmin} failed because the username belongs to another account. */
export const isUsernameTaken = (failure: unknown): boolean => failure instanceof Error && failure.message === TAKEN;

/** Creates the account and signs in. */
export async function registerAdmin(username: string, password: string): Promise<void> {
  const { data, error, response } = await api.POST("/api/v1/auth/register/start", { body: { username, password } });
  if (response.status === 409) throw new Error(TAKEN);
  if (!data || !session.adopt(data)) fail(error);
  await loadUser().catch(() => null);
}

export async function beginTotp(password: string): Promise<TotpSetup> {
  const verify = await api.POST("/api/v1/auth/security/verify", { body: { current_password: password, purpose: "totp_setup" } });
  if (!verify.data?.security_token) fail(verify.error);
  const setup = await api.POST("/api/v1/auth/mfa/totp/setup", { body: { security_token: verify.data!.security_token } });
  if (!setup.data?.setup_token) fail(setup.error);
  return setup.data as TotpSetup;
}

/** The Server's review of the fixed Primary Repository target (web/'s useSetupPrimaryTarget). */
export async function loadPrimaryTarget(): Promise<PrimaryTarget> {
  const { data, error } = await api.GET("/api/v1/setup/primary-target");
  if (!data) fail(error);
  return data as PrimaryTarget;
}

/** Problem types that mean the review is out of date: reload it (web/'s REVIEW_CHANGED_TYPES). */
const REVIEW_CHANGED = new Set([
  "https://lumilio.org/problems/storage/confirmation-required",
  "https://lumilio.org/problems/storage/assessment-stale",
  "https://lumilio.org/problems/storage/layout-obstructed",
  "https://lumilio.org/problems/repository/conflict",
]);
export const reviewChanged = (problem: unknown) => REVIEW_CHANGED.has((problem as { type?: string } | null)?.type ?? "");

export async function createPrimary(review: PrimaryReview | null, name: string, storageStrategy: string): Promise<void> {
  const risks = review?.assessment.risks ?? [];
  const { error, response } = await api.POST("/api/v1/setup/primary-repository", {
    body: {
      name,
      storage_strategy: storageStrategy,
      assessment_token: review?.assessment.token,
      acknowledged_risks: risks.length ? risks : undefined,
    },
  });
  if (!response.ok) fail(error);
}

export async function adoptPrimary(review: PrimaryReview): Promise<void> {
  const risks = review.assessment.risks;
  const { error, response } = await api.POST("/api/v1/setup/primary-repository/adopt", {
    body: {
      expected_repository_id: review.existing!.repository_id,
      assessment_token: review.assessment.token ?? "",
      acknowledged_risks: risks.length ? risks : undefined,
    },
  });
  if (!response.ok) fail(error);
}

/** Enables TOTP; the answer carries the new session and the recovery codes. */
export async function enableTotp(setup: TotpSetup, code: string): Promise<string[]> {
  const { data, error } = await api.POST("/api/v1/auth/mfa/totp/enable", { body: { setup_token: setup.setup_token, code } });
  const payload = data as { status?: { totp_enabled?: boolean }; session?: { token?: string; csrfToken?: string }; recovery_codes?: string[] } | undefined;
  if (payload?.status?.totp_enabled !== true || !payload.session || !payload.recovery_codes?.length) fail(error);
  session.adopt(payload!.session!);
  return payload!.recovery_codes!;
}

/** Whether this browser and the Server offer passkeys (web/'s check). */
export async function passkeySupported(): Promise<boolean> {
  if (!passkeysAvailable()) return false;
  return (await browserCapabilities())?.passkey_available === true;
}

export async function createAdminPasskey(password: string, code: string): Promise<void> {
  const verify = await api.POST("/api/v1/auth/security/verify", {
    body: { current_password: password, code, method: "totp", purpose: "passkey_mutation" },
  });
  if (!verify.data?.security_token) fail(verify.error);
  const options = await api.POST("/api/v1/auth/mfa/passkeys/options", {});
  if (!options.data?.challenge_token) fail(options.error);
  const raw = options.data!.options as { publicKey?: Record<string, unknown> } & Record<string, unknown>;
  const credential = await createCredential(raw.publicKey ?? raw);
  const result = await api.POST("/api/v1/auth/mfa/passkeys/verify", {
    body: { challenge_token: options.data!.challenge_token, credential, security_token: verify.data!.security_token } as never,
  });
  const next = (result.data as { session?: { token?: string; csrfToken?: string } } | undefined)?.session;
  if (!next) fail(result.error);
  session.adopt(next!);
}

export async function setupStatus(): Promise<SetupStatus | null> {
  const { data } = await api.GET("/api/v1/setup/status");
  return (data as SetupStatus | undefined) ?? null;
}
