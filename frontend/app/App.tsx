// Lumilio Photos on nsh: the app root. Routing follows web/'s frozen URLs
// (contract 3); heavy screens load with import() and are warmed after the
// first screen (P8).
import { ErrorBoundary, mount, signal, Text, untracked, UrlScheme, View } from "nsh";
import { Window } from "nsh/desktop";
import { Head } from "nsh/web";
import { LoginScreen, loadUser, RegisterScreen } from "../src/features/auth";
import { effectiveLanguage, loadPreferences } from "../src/lib/preferences";
import { setupStatus, type SetupStatus } from "../src/features/auth/bootstrap/flow";
import { Alert, Button } from "lumilio-ui";
import { onSessionExpired, session } from "../src/lib/session";
import { readPreference, writePreference } from "../src/platform/storage";
import { t } from "nsh/i18n";
import { parse } from "./router/router";
// The signed-in shell loads with import(): the signed-out login stays at the
// runtime floor, and the shell's parts warm up while it shows (P8).
type ShellModule = typeof import("./Shell");
const shellModule = signal<ShellModule | null>(null);
let shellLoading: Promise<ShellModule> | undefined;
const loadShell = () => (shellLoading ??= import("./Shell").then((m) => { shellModule.set(m); return m; }));
// First-run setup, only on a fresh install (setup status says no admin yet).
type BootstrapModule = typeof import("../src/features/auth/bootstrap/BootstrapScreen");
const bootstrapModule = signal<BootstrapModule | null>(null);
const loadBootstrap = () => import("../src/features/auth/bootstrap/BootstrapScreen").then((m) => bootstrapModule.set(m));
// The Primary Repository gate, only when an initialized install lacks one.
type GateModule = typeof import("../src/features/auth/primary/PrimaryRepositoryGate");
const gateModule = signal<GateModule | null>(null);
const loadGate = () => import("../src/features/auth/primary/PrimaryRepositoryGate").then((m) => gateModule.set(m));

// The public share page a recipient opens: no session, no shell.
type PublicShareModule = typeof import("../src/features/share/PublicSharePage");
const publicShareModule = signal<PublicShareModule | null>(null);
const loadPublicShare = () => import("../src/features/share/PublicSharePage").then((m) => publicShareModule.set(m));
const publicShareToken = (path: string) => /^\/s\/([^/?#]+)/.exec(path)?.[1];

function App() {
  const location = () => {
    const url = new URL(UrlScheme.url() ?? "http://localhost/");
    return url.pathname + url.search + url.hash;
  };
  const path = signal(location());
  const status = signal<"restoring" | "signedIn" | "signedOut" | "bootstrap">("restoring");
  const notice = signal("");
  const setup = signal<SetupStatus | null>(null);
  const checkingSetup = signal(false);
  async function refreshSetup() {
    checkingSetup.set(true);
    const next = await setupStatus().catch(() => null);
    if (next) setup.set(next);
    checkingSetup.set(false);
    if (next && !next.primary_repository_initialized) await loadGate();
  }
  // Setup completion is durable: a degraded, established instance stays
  // usable with web/'s recovery banner and never reopens setup.
  const primaryMissing = () => setup() !== null && !setup()!.primary_repository_initialized;
  // A refused refresh ends the session: back to /login with web/'s notice.
  onSessionExpired(() => {
    if (status() !== "signedIn" && status() !== "restoring") return;
    notice.set(t("apiErrors.auth.sessionExpired"));
    if (status() === "restoring") return; // start-up below sees the ended session
    status.set("signedOut");
    toLogin();
  });
  UrlScheme.on("change", () => path.set(location()));

  // web/'s ProtectedRoute sends a signed-out visit to /login with the page in
  // history state and returns there after sign-in. nsh's setUrl carries no
  // state, so the page is kept in the device's storage until the next sign-in.
  function toLogin() {
    const from = path();
    if (from !== "/" && !from.startsWith("/login") && !from.startsWith("/bootstrap")) void writePreference("returnTo", from);
    navigate("/login", true);
  }
  async function afterSignIn() {
    const to = await readPreference<string | null>("returnTo", null).catch(() => null);
    if (to) await writePreference("returnTo", null).catch(() => null);
    navigate(typeof to === "string" && to.startsWith("/") && !to.startsWith("//") ? to : "/");
  }

  function navigate(to: string, replace = false) {
    UrlScheme.setUrl(new URL(to, session.origin).href, replace ? undefined : { history: "push" });
    path.set(to);
  }

  // A share link opens its public page whether or not anyone is signed in on
  // this device, and never with the session (web/'s /s/:token sits outside
  // ProtectedRoute).
  // untracked: a read in the body would make every navigation re-run App.
  if (untracked(() => publicShareToken(path()))) void Promise.all([loadPreferences().catch(() => null), loadPublicShare()]);
  // Apply the saved theme and language, and restore the cookie session as
  // web/ does, before the first screen; otherwise sign in.
  else Promise.all([loadPreferences().catch(() => null), session.refresh().catch(() => null), setupStatus().catch(() => null)]).then(async ([, token, initial]) => {
    setup.set(initial);
    if (initial && !initial.admin_initialized) {
      await loadBootstrap();
      status.set("bootstrap");
      if (!path().startsWith("/bootstrap")) navigate("/bootstrap", true);
      return;
    }
    if (token) await Promise.all([loadUser().catch(() => null), loadShell(), primaryMissing() ? loadGate() : null]);
    // The restored session may have ended while the user loaded.
    const signedIn = Boolean(token) && session.signedIn();
    status.set(signedIn ? "signedIn" : "signedOut");
    // web/'s /register sits outside ProtectedRoute: it stays where it is.
    if (!signedIn && !path().startsWith("/login") && !path().startsWith("/register")) toLogin();
    // Signed out: fetch the shell a second after the login screen shows.
    if (!signedIn) setTimeout(() => void loadShell(), 1000);
  });

  return (
    <ErrorBoundary fallback={(error) => <Text role="alert">{String(error)}</Text>}>
      <View class="flex-1 bg-bg">
        {/* <html lang> follows the language shown (frozen language-switch spec). */}
        <Head lang={effectiveLanguage()} />
        {publicShareToken(path()) ? (
          publicShareModule() ? (() => { const { PublicSharePage } = publicShareModule()!; return <PublicSharePage token={decodeURIComponent(publicShareToken(path())!)} />; })() : null
        ) : status() === "restoring" ? null : status() === "bootstrap" && bootstrapModule() ? (
          (() => {
            const { BootstrapScreen } = bootstrapModule()!;
            return <BootstrapScreen onFinished={() => void Promise.all([loadShell(), refreshSetup()]).then(() => { status.set("signedIn"); navigate("/", true); })} />;
          })()
        ) : status() === "signedIn" && !path().startsWith("/login") && primaryMissing() ? (
          gateModule() ? (() => { const { PrimaryRepositoryGate } = gateModule()!; return <PrimaryRepositoryGate onCompleted={() => void refreshSetup()} />; })() : null
        ) : status() === "signedIn" && !path().startsWith("/login") && shellModule() ? (
          (() => {
            const { Shell } = shellModule()!;
            return (
              <View class="flex-1">
                {setup()?.runtime_state === "degraded" ? (
                  <View class="m-4">
                    <Alert
                      tone="warning"
                      title={t("auth.storageRecovery.title")}
                      action={<Button size="sm" leadingIcon="lucide/refresh-cw" label={t("auth.storageRecovery.checkAgain")} disabled={checkingSetup()} onPress={() => void refreshSetup()} />}
                    >
                      {t("auth.storageRecovery.description")}
                    </Alert>
                  </View>
                ) : null}
                <Shell path={path()} route={parse(path())} navigate={navigate} />
              </View>
            );
          })()
        ) : (
          <View class="flex-1">
            {path().startsWith("/register") ? (
              <RegisterScreen
                onSignIn={() => navigate("/login")}
                onFinished={() => void Promise.all([loadShell(), primaryMissing() ? loadGate() : null]).then(() => { status.set("signedIn"); navigate("/", true); })}
              />
            ) : (
              <LoginScreen notice={notice() || undefined} onRegister={() => navigate("/register")} onSignedIn={() => void Promise.all([loadShell(), primaryMissing() ? loadGate() : null]).then(() => { notice.set(""); status.set("signedIn"); void afterSignIn(); })} />
            )}
            {shellModule() ? (() => { const { Warm } = shellModule()!; return <Warm />; })() : null}
          </View>
        )}
      </View>
    </ErrorBoundary>
  );
}

mount(() => <Window id="main">{App}</Window>);
