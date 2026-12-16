// Who is signed in (web/'s AuthProvider, reduced): the user record from
// /auth/me, signing in with an optional MFA step, and signing out.
import { signal } from "nsh";
import type { components } from "lumilio-api";
import { api, session } from "../../lib/session";
import { getAssertion } from "../../platform/webauthn";

export type User = components["schemas"]["UserDTO"];
export type MFAMethod = "totp" | "recovery_code";
export type SignInResult =
  | { status: "signedIn" }
  | { status: "mfa"; mfaToken: string; methods: string[] }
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
  if (data?.requires_mfa && data.mfa_token) return { status: "mfa", mfaToken: data.mfa_token, methods: data.mfa_methods ?? ["totp"] };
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

/** Ends the session, then the caller opens /login (web/'s useSignOut order). */
export async function signOut(): Promise<void> {
  await session.logout();
  user.set(null);
}
