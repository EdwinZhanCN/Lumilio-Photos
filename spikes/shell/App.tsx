import { Input } from "nsh/base";
import { mount, signal, Text, UrlScheme, View } from "nsh";
import { Window } from "nsh/desktop";
import { t } from "nsh/i18n";
import { environmentManager, QueryClient, QueryObserver } from "@tanstack/query-core";
import createClient from "openapi-fetch";
import { createSession } from "../session/session";

// The keys of the frozen web/ bundle, converted to _version: 2 YAML.
const copy = {
  get username() { return t("auth.login.username"); },
  get password() { return t("auth.login.password"); },
  get continue() { return t("auth.login.continue"); },
  get signIn() { return t("auth.login.signIn"); },
  get nav() { return t("shell.nav.label"); },
};

const start = new URL(UrlScheme.url() ?? "http://localhost/");
const session = createSession({ origin: start.origin, lock: true, mediaBufferMs: 60000 });
// Bundle the server-state stack the plan fixes (D5, D6) so S14 measures it.
environmentManager.setIsServer(() => false);
const queries = new QueryClient();
const client = createClient({ baseUrl: start.origin, fetch: (request: Request) => session.request(new URL(request.url).pathname + new URL(request.url).search, { method: request.method, headers: Object.fromEntries(request.headers) }) });

function Button(props: { label: string; onPress: () => void; disabled?: boolean }) {
  return (
    <View
      role="button"
      accessibilityLabel={props.label}
      accessibilityState={{ disabled: Boolean(props.disabled) }}
      onPress={() => { if (!props.disabled) props.onPress(); }}
      class="rounded-md bg-primary px-3 py-2"
    >
      <Text class="text-primary-foreground">{props.label}</Text>
    </View>
  );
}

function Login(props: { onSignedIn: () => void }) {
  const username = signal("");
  const password = signal("");
  const step = signal<"username" | "password">("username");
  const error = signal("");
  async function submit() {
    error.set("");
    if (await session.signIn(username(), password())) props.onSignedIn();
    else error.set("Sign-in failed");
  }
  return (
    <View web={{ element: "main" }} style={{ gap: 12, padding: 24, maxWidth: 360 }}>
      <Text role="header" accessibilityLevel={1}>Lumilio Photos</Text>
      <Input
        accessibilityLabel={copy.username}
        autoComplete="username"
        value={username()}
        onChange={({ value }) => username.set(value)}
        onSubmit={() => step.set("password")}
      />
      {step() === "username" ? (
        <Button label={copy.continue} disabled={!username()} onPress={() => step.set("password")} />
      ) : (
        <View style={{ gap: 12 }}>
          <Input
            accessibilityLabel={copy.password}
            autoComplete="current-password"
            masked
            autoFocus
            value={password()}
            onChange={({ value }) => password.set(value)}
            onSubmit={() => void submit()}
          />
          <Button label={copy.signIn} disabled={!password()} onPress={() => void submit()} />
        </View>
      )}
      {error() ? <Text role="alert">{error()}</Text> : null}
    </View>
  );
}

function Shell() {
  const user = signal("");
  const observer = new QueryObserver(queries, {
    queryKey: ["me"],
    queryFn: async () => (await client.GET("/api/v1/auth/me" as never)).data as { username?: string } | undefined,
  });
  observer.subscribe((result) => user.set(result.data?.username ?? ""));
  return (
    <View style={{ flex: 1, flexDirection: "row" }}>
      <View web={{ element: "nav" }} accessibilityLabel={copy.nav} style={{ width: 220, gap: 8, padding: 16 }}>
        {["Assets", "Collections", "Music"].map((name) => <Text>{name}</Text>)}
      </View>
      <View web={{ element: "main" }} style={{ flex: 1, padding: 16 }}>
        <Text role="header" accessibilityLevel={1}>Library</Text>
        <Text>{user() ? `Signed in as ${user()}` : ""}</Text>
      </View>
    </View>
  );
}

function App() {
  const path = signal(new URL(UrlScheme.url() ?? "http://localhost/").pathname);
  const signedIn = signal(false);
  const go = (to: string) => {
    UrlScheme.setUrl(new URL(to, start).href, { history: "push" });
    path.set(to);
  };
  UrlScheme.on("change", () => path.set(new URL(UrlScheme.url() ?? start.href).pathname));
  // Restore a cookie session, as web/ does at bootstrap; otherwise go to /login.
  session.refresh().catch(() => null).then((token) => {
    signedIn.set(Boolean(token));
    if (!token && path() !== "/login") go("/login");
  });
  return (
    <View style={{ flex: 1 }}>
      {signedIn() && path() !== "/login" ? (
        <Shell />
      ) : path() === "/login" ? (
        <Login onSignedIn={() => { signedIn.set(true); go("/"); }} />
      ) : null}
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
