// Who is signed in (web/'s AuthProvider, reduced): the user record from
// /auth/me, signing in with an optional MFA step, and signing out.
import { signal } from "nsh";
import type { components } from "lumilio-api";
import { api, session } from "../../lib/session";
import { desktop } from "../../platform/desktop";
import { getAssertion } from "../../platform/webauthn";

export type User = components["schemas"]["UserDTO"];
export type MFAMethod = "totp" | "recovery_code";
export type SignInResult =
  | { status: "signedIn" }
  | { status: "mfa"; mfaToken: string; methods: string[]; user?: User }
  | { status: "passwordChange"; token: string }
  | { status: "failed"; problem: unknown };

export const user = signal<User | null>(null);

export async function loadUser(): Promise<User | null> {
  const { data } = await api.GET("/api/v1/auth/me");
  user.set((data as User | undefined) ?? null);
  return user();
}

export async function signIn(username: string, password: string): Promise<SignInResult> {
  const { data, error } = await api.POST("/api/v1/auth/login", { body: { username, password } });
  if (data?.requires_mfa && data.mfa_token) return { status: "mfa", mfaToken: data.mfa_token, methods: data.mfa_methods ?? ["totp"], user: data.user };
  if (data?.requires_password_change && data.password_change_token) return { status: "passwordChange", token: data.password_change_token };
  if (data && session.adopt(data)) {
    await loadUser().catch(() => null);
    return { status: "signedIn" };
  }
  return { status: "failed", problem: error };
}

export async function verifyMFA(mfaToken: string, code: string, method: MFAMethod): Promise<SignInResult> {
  const { data, error } = await api.POST("/api/v1/auth/mfa/verify", { body: { mfa_token: mfaToken, code, method } });
  if (data?.requires_password_change && data.password_change_token) return { status: "passwordChange", token: data.password_change_token };
  if (data && session.adopt(data)) {
    await loadUser().catch(() => null);
    return { status: "signedIn" };
  }
  return { status: "failed", problem: error };
}

export type BrowserCapabilities = components["schemas"]["BrowserCapabilitiesDTO"];
let capabilities: Promise<BrowserCapabilities | null> | null = null;

/**
 * What this connection allows (web/'s useBrowserCapabilities): whether it is
 * unencrypted, and whether passkeys work here and, if not, why. Asked once;
 * a failed answer is asked again next time.
 */
export function browserCapabilities(): Promise<BrowserCapabilities | null> {
  capabilities ??= api.GET("/api/v1/auth/browser-capabilities").then(
    ({ data }) => {
      if (!data) capabilities = null;
      return (data as BrowserCapabilities | undefined) ?? null;
    },
    () => {
      capabilities = null;
      return null;
    },
  );
  return capabilities;
}

/** What the account offers after the username step (web/'s handleIdentify). */
export async function loginOptions(username: string): Promise<{ passkey: boolean }> {
  const { data, error } = await api.POST("/api/v1/auth/login/options", { body: { username } });
  if (!data) throw error ?? new Error("login options failed");
  return { passkey: data.passkey };
}

/** Signs in with a passkey: options, the browser's assertion, then verify. */
export async function signInWithPasskey(username: string): Promise<SignInResult> {
  const options = await api.POST("/api/v1/auth/passkeys/login/options", { body: { username } });
  if (!options.data?.challenge_token) return { status: "failed", problem: options.error };
  const raw = options.data.options as { publicKey?: Record<string, unknown> } & Record<string, unknown>;
  const credential = await getAssertion(raw.publicKey ?? raw);
  const { data, error } = await api.POST("/api/v1/auth/passkeys/login/verify", {
    body: { challenge_token: options.data.challenge_token, credential } as never,
  });
  if (data && session.adopt(data)) {
    await loadUser().catch(() => null);
    return { status: "signedIn" };
  }
  return { status: "failed", problem: error };
}

/** Sets the new password a required change asks for, and signs in with it. */
export async function completePasswordChange(token: string, newPassword: string): Promise<SignInResult> {
  const { data, error } = await api.POST("/api/v1/auth/password-change/complete", {
    body: { password_change_token: token, new_password: newPassword },
  });
  if (data && session.adopt(data)) {
    await loadUser().catch(() => null);
    return { status: "signedIn" };
  }
  return { status: "failed", problem: error };
}

/** The system did not let the app remove the sign-in when the user signed out. */
export const leftBehind = signal(false);

/** Ends the session, then the caller opens /login (web/'s useSignOut order). */
export async function signOut(): Promise<void> {
  // They are this user's. Toasts come with them, which the sign-in screen does without.
  if (desktop) await (await import("../../lib/download")).endDownloads();
  leftBehind.set(!(await session.logout()).forgotten);
  user.set(null);
}
