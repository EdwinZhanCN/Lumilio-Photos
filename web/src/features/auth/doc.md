# Authentication

Authentication owns the verified browser session, public sign-in and
registration flows, MFA and password challenges, first-run bootstrap, and
application access gates. Profile editing and ordinary user administration
remain in Users and Settings.

## State

[AuthProvider](./state/AuthProvider.tsx) owns the session reducer and the verified user. Browser
JavaScript stores only the short-lived access token and session-bound CSRF
proof; the refresh credential remains a host-only `HttpOnly` cookie.
[refreshBrowserSession](../../lib/http-commons/client.ts) rotates the cookie and access token under a
cross-tab Web Lock, and [logoutBrowserSession](../../lib/http-commons/client.ts) uses the same lock.

Password-change and MFA challenges are one-use, session-scoped values; they
are not written to URL history or browser persistence. Every session exit
converges on [resetSession](./state/resetSession.ts), which removes credentials, resets feature
and global runtime state, clears user-scoped preferences, cancels Query work,
and clears the Query cache before another user can authenticate.

## Flows

```mermaid
flowchart TD
    PUBLIC["Login / Register"] --> AUTH["AuthProvider"]
    AUTH --> MFA["MFA flow"]
    AUTH --> PASSWORD["Password-change flow"]
    SETUP["Bootstrap flow"] --> REGISTER["first admin"]
    REGISTER --> REPOSITORY["primary repository"]
    REPOSITORY --> SECURITY["optional two-factor"]
    SECURITY --> PHOTOS["first photographs"]
    AUTH --> GATES["ProtectedRoute / setup gates"]
    GATES --> APP["authenticated app"]
```

[useLoginFlow](./flows/sign-in/useLoginFlow.ts) coordinates identifier-first login, passkey selection,
password fallback, MFA challenge, and redirect recovery.
[useRegistrationFlow](./flows/registration/useRegistrationFlow.ts) handles registration plus optional TOTP,
passkey, and recovery-code onboarding. [useMFAFlow](./flows/mfa/useMFAFlow.ts) owns authenticated
MFA management, with its `mfa` and `action` URL parameters authoritative.
[useBootstrapFlow](./flows/bootstrap/useBootstrapFlow.ts) composes first-admin registration with the Primary
Repository setup step without copying either domain's server state. First-run
setup is four numbered steps shown as a caption above the title: the account,
storage (the administrator is signed in by then), optional two-factor
security that can be skipped, and the first photographs, which ends on the
Assets wall;
[usePrimarySetup](./flows/primary-setup/usePrimarySetup.ts) is that step, shared with the access gate: it reads
the Server's review of the fixed primary target (create, adopt the
Repository already there, or start fresh elsewhere through the host) and
binds the administrator's acknowledgement to that review. [useSignOut](./flows/sign-out/useSignOut.ts)
is the only sign-out path: it awaits `logout` before opening `/login`, so the
login form never mounts while the session is still authenticated.

Every entry page is one centred 360 px column on the page background with
the colour-fan mark, a title, fields, and one ink button: no card, no shadow.
The column is [EntryShell](./components/EntryShell.tsx); a gate's loading or blocked fallback is
[EntryNotice](./components/EntryShell.tsx), one sentence and at most one action. Warnings and
failures use the `Alert` primitive, and a one-time code is one numeric input,
[OneTimeCodeInput](./components/OneTimeCodeInput.tsx), that keeps only digits so a pasted code works.

[ProtectedRoute](./modules/access/ProtectedRoute.tsx), [BootstrapGate](./modules/access/BootstrapGate.tsx), and
[PrimaryRepositoryGate](./modules/access/PrimaryRepositoryGate.tsx) are composition capabilities, not page
implementations. Route files only re-export their owning flows.

## Data

[authMiddleware](../../lib/http-commons/client.ts) attaches the access token and CSRF proof, then retries
one failed request from a clone captured before body consumption.
[registerSessionExpiredHandler](../../lib/http-commons/sessionEvents.ts) reports transport refresh exhaustion
back to React without coupling the HTTP client to routing.
Auth and bootstrap flows preserve generated Problem objects until their
presentation boundary calls [localizeAPIProblem](../../lib/http-commons/problem.ts) with the current
language and an operation-specific fallback. Session recovery branches on
HTTP status or exact Problem type, never on localized or server-authored copy.

Reusable auth queries and mutations live in `api/`; browser WebAuthn
conversion stays in [getPasskeySupport](./modules/webauthn/webauthn.ts), and deterministic account
policy stays in the React-free model through
[normalizeUsernameInput](./model/credentialPolicy.ts). [useBrowserCapabilities](./api/useBrowserCapabilities.ts) reads the
server-resolved origin/security contract used by public flows and
[BrowserSecurityNotice](./components/BrowserSecurityNotice.tsx). The root `index.ts` is the only runtime
cross-feature entry.
