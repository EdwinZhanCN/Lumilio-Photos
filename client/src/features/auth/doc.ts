/**
 * # Auth
 *
 * Auth owns who is signed in: the first-run setup, sign-in with a password, a
 * second factor or a passkey, the required password change, the Primary
 * Repository gate, and the two-factor page. Account settings that change these
 * facts live in Settings and call back into it.
 *
 * ## State
 *
 * {@link user} is the signed-in user; the session (tokens and CSRF) lives in
 * `lib/session`. A replacement session from a security change is adopted there.
 * {@link browserCapabilities} (an unencrypted connection, passkeys here) is
 * asked once.
 *
 * Every signed-out and account-security screen is an {@link EntryShell}: the
 * mark, the header (a step count on first-run screens), then the step.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   BootstrapScreen --> registerAdmin
 *   LoginScreen --> signIn
 *   LoginScreen --> RegisterScreen
 *   signIn --> verifyMFA
 *   signIn --> PrimaryRepositoryGate
 *   MFAPage --> Security["Security verify"]
 * ```
 *
 * ## Data
 *
 * {@link signIn}, {@link verifyMFA}, {@link signInWithPasskey} and
 * {@link completePasswordChange} adopt the Server's session; {@link signOut}
 * ends it. {@link registerAdmin}, {@link beginTotp} and {@link enableTotp} serve
 * the first run; {@link MFAPage} turns TOTP on and off and regenerates recovery
 * codes, each confirmed through `/auth/security/verify`.
 *
 * @module
 */
import type { LoginScreen } from "./LoginScreen";
import type { RegisterScreen } from "./register/RegisterScreen";
import type { BootstrapScreen } from "./bootstrap/BootstrapScreen";
import type { beginTotp, enableTotp, registerAdmin } from "./bootstrap/flow";
import type { MFAPage } from "./mfa/MFAPage";
import type { PrimaryRepositoryGate } from "./primary/PrimaryRepositoryGate";
import type { browserCapabilities, completePasswordChange, signIn, signInWithPasskey, signOut, user, verifyMFA } from "./state";
import type { EntryShell } from "./EntryShell";

export {};
