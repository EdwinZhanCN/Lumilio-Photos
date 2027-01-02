// Lumilio Photos on nsh: the app root. Routing follows web/'s frozen URLs
// (contract 3); heavy screens load with import() and are warmed after the
// first screen (P8).
import { computed, effect, ErrorBoundary, mount, signal, Text, untracked, UrlScheme, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Window } from "nsh/desktop";
import { Head } from "nsh/web";
import "./fonts";
// Not the barrel: it would bring the registration, two-step and password pages
// to the first screen.
import { LoginScreen } from "../src/features/auth/LoginScreen";
import { loadUser } from "../src/features/auth/state";
import { effectiveLanguage, loadPreferences } from "../src/lib/preferences";
import { setupStatus, type SetupStatus } from "../src/features/auth/bootstrap/flow";
import { WindowStrip } from "../src/components/page/WindowStrip";
import { Alert, Button, UIStringsContext } from "lumilio-ui";
import { onSessionExpired, restoreSession, session } from "../src/lib/session";
import { CredentialError } from "../src/platform/auth";
import { desktop } from "../src/platform/desktop";
import { readPreference, writePreference } from "../src/platform/storage";
import { t } from "nsh/i18n";
import { DesktopApp } from "./desktop";
import { parse } from "./router/router";
// The signed-in shell loads with import(): the signed-out login stays at the
// runtime floor, and the shell's parts warm up while it shows (P8).
type ShellModule = typeof import("./Shell");
const shellModule = signal<ShellModule | null>(null);
let shellLoading: Promise<ShellModule> | undefined;
const loadShell = () =>
  (shellLoading ??= import("./Shell").then((m) => {
    shellModule.set(m);
    return m;
  }));
// First-run setup, only on a fresh install (setup status says no admin yet).
type BootstrapModule = typeof import("../src/features/auth/bootstrap/BootstrapScreen");
const bootstrapModule = signal<BootstrapModule | null>(null);
const loadBootstrap = () => import("../src/features/auth/bootstrap/BootstrapScreen").then((m) => bootstrapModule.set(m));
// Registration, only from the sign-in screen's link or its own address.
type RegisterModule = typeof import("../src/features/auth/register/RegisterScreen");
const registerModule = signal<RegisterModule | null>(null);
const loadRegister = () => import("../src/features/auth/register/RegisterScreen").then((m) => registerModule.set(m));
// The Primary Repository gate, only when an initialized install lacks one.
type GateModule = typeof import("../src/features/auth/primary/PrimaryRepositoryGate");
const gateModule = signal<GateModule | null>(null);
const loadGate = () => import("../src/features/auth/primary/PrimaryRepositoryGate").then((m) => gateModule.set(m));

// The public share page a recipient opens: no session, no shell.
type PublicShareModule = typeof import("../src/features/share/PublicSharePage");
const publicShareModule = signal<PublicShareModule | null>(null);
const loadPublicShare = () => import("../src/features/share/PublicSharePage").then((m) => publicShareModule.set(m));
const publicShareToken = (path: string) => /^\/s\/([^/?#]+)/.exec(path)?.[1];

/** `signedOutFooter` shows under every screen before sign-in (the desktop app's Server). */
function App(props: { signedOutFooter?: () => JSX.Element }) {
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
  // The Server says whether an account can be registered: the administrator's
  // switch in Users settings. Unknown reads as closed.
  const registrationOpen = () => setup()?.registration_open === true;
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
  // Forward to a popped NavPage arrives as an open, not a same-depth
  // change. Restore the route without pushing another history entry.
  UrlScheme.on("open", ({ url }) => {
    let next: URL;
    try {
      next = new URL(url);
    } catch {
      return;
    }
    if (next.origin === session.origin) path.set(next.pathname + next.search + next.hash);
  });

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
    path.set(to);
    // Let the stack push its page first so nsh can put the address on
    // that entry instead of adding a second one for the same navigation.
    queueMicrotask(() => {
      if (path() === to) UrlScheme.setUrl(new URL(to, session.origin).href, replace ? undefined : { history: "push" });
    });
  }

  // A share link opens its public page whether or not anyone is signed in on
  // this device, and never with the session (web/'s /s/:token sits outside
  // ProtectedRoute).
  // untracked: a read in the body would make every navigation re-run App.
  if (untracked(() => publicShareToken(path()))) void Promise.all([loadPreferences().catch(() => null), loadPublicShare()]);
  // Apply the saved theme and language, and restore the cookie session as
  // web/ does, before the first screen; otherwise sign in.
  else {
    const restored = restoreSession().catch((error: unknown) => {
      if (error instanceof CredentialError) notice.set(t("apiErrors.auth.notKept"));
      return null;
    });
    Promise.all([loadPreferences().catch(() => null), restored, setupStatus().catch(() => null)]).then(async ([, token, initial]) => {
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
      if (!signedIn && onRegister() && registrationOpen()) await loadRegister().catch(() => null);
      status.set(signedIn ? "signedIn" : "signedOut");
      // web/'s /register sits outside ProtectedRoute: it stays where it is
      // while registration is open.
      if (!signedIn && path().startsWith("/register")) {
        if (!registrationOpen()) navigate("/login", true);
      } else if (!signedIn && !path().startsWith("/login")) toLogin();
      // Signed out: fetch the shell a second after the login screen shows.
      if (!signedIn) setTimeout(() => void loadShell(), 1000);
    });
  }

  // Coarse screen discriminator: navigating between signed-in routes or
  // updating query params (search, map viewport) keeps screen() === "shell",
  // so <If> never unmounts <Shell>, <SideBar>, or <SystemStatusLine>.
  const shareToken = computed(() => publicShareToken(path()) ?? null);
  const onLogin = computed(() => path().startsWith("/login"));
  const onRegister = computed(() => path().startsWith("/register"));
  const screen = computed<"publicShare" | "restoring" | "bootstrap" | "primaryGate" | "shell" | "register" | "login">(() => {
    if (shareToken()) return publicShareModule() ? "publicShare" : "restoring";
    if (status() === "restoring") return "restoring";
    if (status() === "bootstrap" && bootstrapModule()) return "bootstrap";
    if (status() === "signedIn" && !onLogin() && primaryMissing()) {
      return gateModule() ? "primaryGate" : "restoring";
    }
    if (status() === "signedIn" && !onLogin() && shellModule()) return "shell";
    return onRegister() && registrationOpen() && registerModule() ? "register" : "login";
  });
  // Signing out: the administrator may have switched registration since setup
  // was read.
  let shown = untracked(screen);
  effect(() => {
    const next = screen();
    if (shown === "shell" && next === "login") void Promise.resolve().then(refreshSetup);
    shown = next;
  });
  // Back to its address after a reload: the page is not there yet.
  effect(() => {
    if (status() === "signedOut" && onRegister() && registrationOpen() && !registerModule()) void loadRegister().catch(() => null);
  });
  const signedOut = computed(() => props.signedOutFooter !== undefined && ["bootstrap", "register", "login"].includes(screen()));
  const route = computed(() => parse(path()));

  return (
    <ErrorBoundary
      fallback={(error) => (
        <View class="flex-1 bg-bg">
          <WindowStrip />
          <Text role="alert" class="m-6 text-sm text-danger">
            {String(error)}
          </Text>
        </View>
      )}
    >
      <UIStringsContext.Provider value={() => ({ close: t("common.close") })}>
        <View class="flex-1 bg-bg text-fg">
          {/* <html lang> follows the language shown (frozen language-switch spec). */}
          <Head lang={effectiveLanguage()} />
          <If when={screen() !== "shell" || setup()?.runtime_state === "degraded"}>
            <WindowStrip />
          </If>
          <If when={screen() === "publicShare"}>
            {() => {
              const { PublicSharePage } = publicShareModule()!;
              return <PublicSharePage token={decodeURIComponent(shareToken()!)} />;
            }}
          </If>
          <If when={screen() === "bootstrap"}>
            {() => {
              const { BootstrapScreen } = bootstrapModule()!;
              return (
                <BootstrapScreen
                  onFinished={() =>
                    void Promise.all([loadShell(), refreshSetup()]).then(() => {
                      status.set("signedIn");
                      navigate("/", true);
                    })
                  }
                />
              );
            }}
          </If>
          <If when={screen() === "primaryGate"}>
            {() => {
              const { PrimaryRepositoryGate } = gateModule()!;
              return <PrimaryRepositoryGate onCompleted={() => void refreshSetup()} />;
            }}
          </If>
          <If when={screen() === "shell"}>
            {() => {
              const { Shell } = shellModule()!;
              return (
                <View class="flex-1">
                  <If when={setup()?.runtime_state === "degraded"}>
                    <View class="m-4">
                      <Alert
                        tone="warning"
                        title={t("auth.storageRecovery.title")}
                        action={<Button size="sm" leadingIcon="lucide/refresh-cw" label={t("auth.storageRecovery.checkAgain")} disabled={checkingSetup()} onPress={() => void refreshSetup()} />}
                      >
                        {t("auth.storageRecovery.description")}
                      </Alert>
                    </View>
                  </If>
                  <Shell path={path()} route={route()} navigate={navigate} />
                </View>
              );
            }}
          </If>
          <If when={screen() === "register" || screen() === "login"}>
            <View class="flex-1">
              <If
                when={screen() === "register"}
                else={
                  <LoginScreen
                    notice={notice() || undefined}
                    onRegister={
                      registrationOpen()
                        ? () => {
                            // After signing out too: the address alone would open the shell.
                            if (!session.signedIn()) status.set("signedOut");
                            navigate("/register");
                          }
                        : undefined
                    }
                    onSignedIn={() =>
                      void Promise.all([loadShell(), primaryMissing() ? loadGate() : null]).then(() => {
                        notice.set("");
                        status.set("signedIn");
                        void afterSignIn();
                      })
                    }
                  />
                }
              >
                {() => {
                  const { RegisterScreen } = registerModule()!;
                  return (
                    <RegisterScreen
                      onSignIn={() => navigate("/login")}
                      onFinished={() =>
                        void Promise.all([loadShell(), primaryMissing() ? loadGate() : null]).then(() => {
                          status.set("signedIn");
                          navigate("/", true);
                        })
                      }
                    />
                  );
                }}
              </If>
              <If when={shellModule()}>
                {(mod) => {
                  const { Warm } = mod();
                  return <Warm />;
                }}
              </If>
            </View>
          </If>
          <If when={signedOut()}>{props.signedOutFooter?.()}</If>
        </View>
      </UIStringsContext.Provider>
    </ErrorBoundary>
  );
}

mount(() => (desktop ? <DesktopApp app={App} /> : <Window id="main">{() => <App />}</Window>));
