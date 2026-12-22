// The desktop app's outermost screen. The app itself mounts once a Server is
// decided, because its session belongs to that one Server; another choice
// restarts the app. The app stays mounted under the address form, so going
// back loses nothing.
import { signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Spinner, TextLink } from "lumilio-ui";
import { loadPreferences } from "../../lib/preferences";
import { EntryShell } from "../auth/EntryShell";
import { chooseServer, connection, isServer, openConnection, originOf } from "./server";

/** `restart` ends the app, its Server first, and starts it again. */
export function ConnectionGate(props: { app: (props: { signedOutFooter: () => JSX.Element }) => JSX.Element; restart: () => Promise<void> }) {
  const failure = signal("");
  const choosing = signal(false);

  const open = () =>
    openConnection().catch((error: unknown) => {
      failure.set(error instanceof Error ? error.message : String(error));
    });
  const retry = () => {
    failure.set("");
    void open();
  };
  const use = async (origin: string | null) => {
    await chooseServer(origin);
    await props.restart();
  };
  void loadPreferences()
    .catch(() => null)
    .then(open);

  const footer = () => (
    <View class="flex-row flex-wrap items-center justify-center gap-x-3 gap-y-1 border-t border-border px-4 py-3">
      <Text class="text-xs text-fg-muted">{connection()?.local ? t("connection.footer.local") : t("connection.footer.remote")}</Text>
      <Text class="font-mono text-xs text-fg">{connection()?.origin ?? ""}</Text>
      <TextLink size="xs" label={t("connection.footer.change")} onPress={() => choosing.set(true)} />
    </View>
  );

  return (
    <View class="flex-1 bg-bg text-fg">
      <If when={choosing()}>
        <AddressScreen onUse={use} onBack={() => choosing.set(false)} />
      </If>
      <View class="min-h-0 flex-1" style={{ display: choosing() ? "none" : "flex" }}>
        <If
          when={connection()}
          else={
            <If when={failure()} else={<Starting />}>
              <EntryShell title={t("connection.failed.title")} description={t("connection.failed.description")}>
                <Alert tone="danger">{failure()}</Alert>
                <View class="gap-2">
                  <Button variant="primary" size="lg" fullWidth label={t("common.retry")} onPress={retry} />
                  <Button variant="ghost" fullWidth label={t("connection.useAnother")} onPress={() => choosing.set(true)} />
                </View>
              </EntryShell>
            </If>
          }
        >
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
  return (
    <View class="flex-1 items-center justify-center gap-3">
      <Spinner label={t("connection.starting")} />
      <Text class="text-sm text-fg-muted">{t("connection.starting")}</Text>
    </View>
  );
}

function AddressScreen(props: { onUse: (origin: string | null) => Promise<void>; onBack: () => void }) {
  const address = signal(connection()?.local === false ? connection()!.origin : "");
  const error = signal("");
  const busy = signal(false);
  const submit = async () => {
    if (busy()) return;
    const origin = originOf(address());
    if (!origin) return error.set(t("connection.address.invalid"));
    busy.set(true);
    error.set("");
    if (await isServer(origin)) await props.onUse(origin);
    else error.set(t("connection.address.unreachable", { origin }));
    busy.set(false);
  };
  return (
    <EntryShell title={t("connection.address.title")} description={t("connection.address.description")}>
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
        <If when={connection()?.local === false}>
          <Button fullWidth label={t("connection.useThisComputer")} onPress={() => void props.onUse(null)} />
        </If>
        <Button variant="ghost" fullWidth label={t("common.back")} onPress={props.onBack} />
      </View>
    </EntryShell>
  );
}
