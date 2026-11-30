/**
 * # Authentication
 *
 * Authentication owns the verified browser session, public sign-in and
 * registration flows, MFA and password challenges, first-run bootstrap, and
 * application access gates. Profile editing and ordinary user administration
 * remain in Users and Settings.
 *
 * ## State
 *
 * {@link AuthProvider} owns the session reducer and the verified user. Browser
 * JavaScript stores only the short-lived access token and session-bound CSRF
 * proof; the refresh credential remains a host-only `HttpOnly` cookie.
 * {@link refreshBrowserSession} rotates the cookie and access token under a
 * cross-tab Web Lock, and {@link logoutBrowserSession} uses the same lock.
 *
 * Password-change and MFA challenges are one-use, session-scoped values; they
 * are not written to URL history or browser persistence. Every session exit
 * converges on {@link resetSession}, which removes credentials, resets feature
 * and global runtime state, clears user-scoped preferences, cancels Query work,
 * and clears the Query cache before another user can authenticate.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart TD
 *     PUBLIC["Login / Register"] --> AUTH["AuthProvider"]
 *     AUTH --> MFA["MFA flow"]
 *     AUTH --> PASSWORD["Password-change flow"]
 *     SETUP["Bootstrap flow"] --> REGISTER["first admin"]
 *     REGISTER --> REPOSITORY["primary repository"]
 *     REPOSITORY --> SECURITY["optional two-factor"]
 *     SECURITY --> PHOTOS["first photographs"]
 *     AUTH --> GATES["ProtectedRoute / setup gates"]
 *     GATES --> APP["authenticated app"]
 * ```
 *
 * {@link useLoginFlow} coordinates identifier-first login, passkey selection,
 * password fallback, MFA challenge, and redirect recovery.
 * {@link useRegistrationFlow} handles registration plus optional TOTP,
 * passkey, and recovery-code onboarding. {@link useMFAFlow} owns authenticated
 * MFA management, with its `mfa` and `action` URL parameters authoritative.
 * {@link useBootstrapFlow} composes first-admin registration with the Primary
 * Repository setup step without copying either domain's server state. First-run
 * setup is four numbered steps shown as a caption above the title: the account,
 * storage (the administrator is signed in by then), optional two-factor
 * security that can be skipped, and the first photographs, which ends on the
 * Assets wall;
 * {@link usePrimarySetup} is that step, shared with the access gate: it reads
 * the Server's review of the fixed primary target (create, adopt the
 * Repository already there, or start fresh elsewhere through the host) and
 * binds the administrator's acknowledgement to that review. {@link useSignOut}
 * is the only sign-out path: it awaits `logout` before opening `/login`, so the
 * login form never mounts while the session is still authenticated.
 *
 * Every entry page is one centred 360 px column on the page background with
 * the colour-fan mark, a title, fields, and one ink button: no card, no shadow.
 * The column is {@link EntryShell}; a gate's loading or blocked fallback is
 * {@link EntryNotice}, one sentence and at most one action. Warnings and
 * failures use the `Alert` primitive, and a one-time code is one numeric input,
 * {@link OneTimeCodeInput}, that keeps only digits so a pasted code works.
 *
 * {@link ProtectedRoute}, {@link BootstrapGate}, and
 * {@link PrimaryRepositoryGate} are composition capabilities, not page
 * implementations. Route files only re-export their owning flows.
 *
 * ## Data
 *
 * {@link authMiddleware} attaches the access token and CSRF proof, then retries
 * one failed request from a clone captured before body consumption.
 * {@link registerSessionExpiredHandler} reports transport refresh exhaustion
 * back to React without coupling the HTTP client to routing.
 * Auth and bootstrap flows preserve generated Problem objects until their
 * presentation boundary calls {@link localizeAPIProblem} with the current
 * language and an operation-specific fallback. Session recovery branches on
 * HTTP status or exact Problem type, never on localized or server-authored copy.
 *
 * Reusable auth queries and mutations live in `api/`; browser WebAuthn
 * conversion stays in {@link getPasskeySupport}, and deterministic account
 * policy stays in the React-free model through
 * {@link normalizeUsernameInput}. {@link useBrowserCapabilities} reads the
 * server-resolved origin/security contract used by public flows and
 * {@link BrowserSecurityNotice}. The root `index.ts` is the only runtime
 * cross-feature entry.
 *
 * @module
 */
import type { useBrowserCapabilities } from "./api/useBrowserCapabilities.ts";
import type { EntryNotice, EntryShell } from "./components/EntryShell.tsx";
import type { OneTimeCodeInput } from "./components/OneTimeCodeInput.tsx";
import type { BrowserSecurityNotice } from "./components/BrowserSecurityNotice.tsx";
import type { useBootstrapFlow } from "./flows/bootstrap/useBootstrapFlow.ts";
import type { usePrimarySetup } from "./flows/primary-setup/usePrimarySetup.ts";
import type { useMFAFlow } from "./flows/mfa/useMFAFlow.ts";
import type { useRegistrationFlow } from "./flows/registration/useRegistrationFlow.ts";
import type { useLoginFlow } from "./flows/sign-in/useLoginFlow.ts";
import type { useSignOut } from "./flows/sign-out/useSignOut.ts";
import type { normalizeUsernameInput } from "./model/credentialPolicy.ts";
import type BootstrapGate from "./modules/access/BootstrapGate.tsx";
import type PrimaryRepositoryGate from "./modules/access/PrimaryRepositoryGate.tsx";
import type ProtectedRoute from "./modules/access/ProtectedRoute.tsx";
import type { getPasskeySupport } from "./modules/webauthn/webauthn.ts";
import type { AuthProvider } from "./state/AuthProvider.tsx";
import type { resetSession } from "./state/resetSession.ts";
import type {
  authMiddleware,
  logoutBrowserSession,
  refreshBrowserSession,
} from "../../lib/http-commons/client.ts";
import type { registerSessionExpiredHandler } from "../../lib/http-commons/sessionEvents.ts";
import type { localizeAPIProblem } from "../../lib/http-commons/problem.ts";
