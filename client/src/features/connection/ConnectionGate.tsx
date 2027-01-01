// The desktop app's outermost screen. The app itself mounts once a Server is
// decided, because its session belongs to that one Server; another choice
// restarts the app. The app stays mounted under the address form and under
// what is wrong with its Server, so going back loses nothing.
import { effect, Notifications, signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { focusedWindow } from "nsh/desktop";
import { Alert, Button, Field, Spinner, TextLink } from "lumilio-ui";
import { loadPreferences } from "../../lib/preferences";
import { repeat } from "../../lib/repeat";
import { revealServerLogs, localServerEnded } from "../../platform/desktop";
import { WindowStrip } from "../../components/page/WindowStrip";
import { EntryShell } from "../auth/EntryShell";
import { user } from "../auth/state";
import { identify, type Mismatch } from "./identity";
import { changing } from "./local";
import { useNearby } from "./nearby";
import { aboutLocation, startFailureReason } from "./localSettings";
import { asking, chooseServer, choosing, chosen, connection, openConnection, originOf, startElsewhere, trouble, type Trouble } from "./server";

/** This computer's Server can end by itself. */
const LOOK_AGAIN_MS = 2_000;

/** `restart` ends the app, its Server first, and starts it again. */
export function ConnectionGate(props: { app: (props: { signedOutFooter: () => JSX.Element }) => JSX.Element; restart: () => Promise<void> }) {
  const use = async (origin: string | null) => {
    await chooseServer(origin);
    await props.restart();
  };
  void loadPreferences()
    .catch(() => null)
    .then(openConnection);

  // Its own Server ended under the app: said wherever the user is.
  const look = async () => {
    const detail = await localServerEnded();
    // A change being made starts it again itself.
    if (detail === null || changing()) return;
    trouble.set({ kind: "stopped", detail });
    if (!focusedWindow()) void Notifications.show({ id: "server", title: t("connection.stopped.title"), body: t("connection.stopped.notice") }).catch(() => false);
  };
  repeat(
    () => LOOK_AGAIN_MS,
    look,
    () => connection()?.local === true && !trouble(),
  );

  // Said once per start, in the app: it works, and nothing has to be done now.
  let told = false;
  effect(() => {
    if (told || !connection()?.older || !user()) return;
    told = true;
    // The toasts' part loads with the shell, not with the first screen.
    void import("../../lib/toast").then(({ toast }) => toast(t("connection.older.title"), { description: t("connection.older.description") }));
  });

  const footer = () => (
    <View class="flex-row flex-wrap items-center justify-center gap-x-3 gap-y-1 border-t border-border px-4 py-3">
      <Text class="text-xs text-fg-muted">{connection()?.local ? t("connection.footer.local") : t("connection.footer.remote")}</Text>
      <Text class="font-mono text-xs text-fg">{connection()?.origin ?? ""}</Text>
      <TextLink size="xs" label={t("connection.footer.change")} onPress={() => choosing.set(true)} />
    </View>
  );

  return (
    <View class="flex-1 bg-bg text-fg">
      <If when={choosing() || trouble() || !connection()}>
        <WindowStrip />
      </If>
      <If when={choosing()}>
        <AddressScreen onUse={use} onBack={() => choosing.set(false)} />
      </If>
      <If when={choosing() ? null : trouble()}>{(wrong) => <TroubleScreen trouble={wrong()} onRetry={openConnection} onChoose={() => choosing.set(true)} />}</If>
      <View class="min-h-0 flex-1" style={{ display: choosing() || trouble() ? "none" : "flex" }}>
        <If when={connection()} else={<Starting />}>
          {() => {
            const App = props.app;
            return <App signedOutFooter={footer} />;
          }}
        </If>
      </View>
    </View>
  );
}

function Starting() {
  const doing = () => (asking() ? t("connection.asking") : chosen() === null ? t("connection.starting") : t("connection.connecting"));
  return (
    <View class="flex-1 items-center justify-center gap-3 px-4">
      <Spinner label={doing()} />
      <Text class="text-center text-sm text-fg-muted">{doing()}</Text>
    </View>
  );
}

function TroubleScreen(props: { trouble: Trouble; onRetry: () => Promise<void>; onChoose: () => void }) {
  const busy = signal(false);
  const run = async (work: () => Promise<void>) => {
    busy.set(true);
    await work().catch((error: unknown) => console.warn(String(error)));
    busy.set(false);
  };
  const words = (): [title: string, description: string] => {
    switch (props.trouble.kind) {
      case "startFailed":
        return [t("connection.failed.title"), startFailureReason(props.trouble.detail) ?? t("connection.failed.description")];
      case "stopped":
        return [t("connection.stopped.title"), startFailureReason(props.trouble.detail) ?? t("connection.stopped.description")];
      case "signInLocked":
        return [t("connection.signInLocked.title"), t("connection.signInLocked.description")];
      case "unreachable":
        return [t("connection.unreachable.title"), t("connection.unreachable.description")];
      case "notServer":
        return [t("connection.notServer.title"), t("connection.notServer.description")];
      case "updateApp":
        return [t("connection.updateApp.title"), t("connection.updateApp.description")];
      case "updateServer":
        return [t("connection.updateServer.title"), t("connection.updateServer.description")];
    }
  };
  const own = () => ("detail" in props.trouble ? props.trouble.detail : null);
  return (
    <EntryShell title={words()[0]} description={words()[1]} detail={"origin" in props.trouble ? props.trouble.origin : undefined}>
      <If when={own()}>{(detail) => <Alert tone="danger">{detail()}</Alert>}</If>
      <View class="gap-2">
        <Button variant="primary" size="lg" fullWidth disabled={busy()} label={t("common.retry")} onPress={() => void run(props.onRetry)} />
        <If when={own()}>
          {(detail) => (
            <>
              <If when={aboutLocation(detail())}>
                <Button fullWidth disabled={busy()} label={t("connection.chooseFolder")} onPress={() => void run(startElsewhere)} />
              </If>
              <Button variant="ghost" fullWidth label={t("connection.showLogs")} onPress={() => void revealServerLogs().catch((error: unknown) => console.warn(String(error)))} />
            </>
          )}
        </If>
        <Button variant="ghost" fullWidth label={t("connection.useAnother")} onPress={props.onChoose} />
      </View>
    </EntryShell>
  );
}

function refusal({ kind, origin }: Mismatch): string {
  switch (kind) {
    case "unreachable":
      return t("connection.address.unreachable", { origin });
    case "notServer":
      return t("connection.address.notServer", { origin });
    case "updateApp":
      return t("connection.updateApp.description");
    case "updateServer":
      return t("connection.updateServer.description");
  }
}

function AddressScreen(props: { onUse: (origin: string | null) => Promise<void>; onBack: () => void }) {
  const address = signal(chosen() ?? "");
  const error = signal("");
  const busy = signal(false);
  const nearby = useNearby();
  const submit = async () => {
    if (busy()) return;
    const origin = originOf(address());
    if (!origin) return error.set(t("connection.address.invalid"));
    busy.set(true);
    error.set("");
    const found = await identify(origin);
    if ("kind" in found) error.set(refusal(found));
    else await props.onUse(found.origin);
    busy.set(false);
  };
  return (
    <EntryShell title={t("connection.address.title")} description={t("connection.address.description")}>
      <If when={nearby().length > 0}>
        <View class="gap-2" role="group" accessibilityLabel={t("connection.nearby.title")}>
          <Text class="text-sm font-medium text-fg">{t("connection.nearby.title")}</Text>
          <Each of={nearby()} key={(server) => server.origin}>
            {(server) => (
              <Button
                fullWidth
                disabled={busy()}
                label={t("connection.nearby.server", { name: server().name, origin: server().origin })}
                onPress={() => {
                  address.set(server().origin);
                  void submit();
                }}
              />
            )}
          </Each>
        </View>
      </If>
      <Field
        size="lg"
        label={t("connection.address.label")}
        placeholder="http://192.168.1.10:6680"
        value={address()}
        autoComplete="off"
        autoFocus
        error={error() || undefined}
        onChange={(value) => address.set(value)}
        onSubmit={() => void submit()}
      />
      <View class="gap-2">
        <Button variant="primary" size="lg" fullWidth disabled={busy()} label={t("connection.address.connect")} onPress={() => void submit()} />
        <If when={chosen() !== null}>
          <Button fullWidth label={t("connection.useThisComputer")} onPress={() => void props.onUse(null)} />
        </If>
        <Button variant="ghost" fullWidth label={t("common.back")} onPress={props.onBack} />
      </View>
    </EntryShell>
  );
}
