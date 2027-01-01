// Settings, Desktop app: which Server the app uses, and what an administrator
// sets for the one on this computer (its network, its Default Storage Location,
// a Lumi node it does not find, its logs), Lumi on this computer, and opening
// the app at login. Each change of that Server restarts it. Loaded in the
// desktop app only.
import { Notifications, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Application } from "nsh/desktop";
import { Alert, Button, Field } from "lumilio-ui";
import { Switch } from "lumilio-ui/controls";
import { Group, Row } from "../../../components/ledger";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { QrCode } from "../../../components/QrCode";
import { PageActive } from "../../../lib/pageActive";
import { repeat } from "../../../lib/repeat";
import { toast } from "../../../lib/toast";
import { revealServerLogs, windowsFirewall } from "../../../platform/desktop";
import { user } from "../../auth";
import {
  asksFirewall,
  changeable,
  changeLocalServer,
  changing,
  chooseDefaultLocation,
  choosing,
  connection,
  localServer,
  lumiNode,
  notShared,
  readLocalServer,
  refused,
  startFailureReason,
} from "../../connection";
import { LumiSection } from "./LumiSection";

/** The address in the local network changes with the network. */
const LOOK_AGAIN_MS = 10_000;

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));

export function DesktopSection() {
  const local = () => connection()?.local === true;
  return (
    <LedgerPage header={<PageHeader title={t("settings.nav.desktop")} />}>
      <Section label={t("desktop.settings.server.title")} description={local() ? t("desktop.settings.server.local") : t("desktop.settings.server.remote")}>
        <Group>
          <Row
            icon="server"
            name={local() ? t("connection.footer.local") : t("desktop.settings.server.another")}
            mono={connection()?.origin}
            action={<Button size="sm" label={t("connection.footer.change")} onPress={() => choosing.set(true)} />}
          />
        </Group>
      </Section>
      <If when={local() && user()?.role === "admin"}>
        <LocalServerSections />
      </If>
      <LumiSection />
      <LoginSection />
    </LedgerPage>
  );
}

function LocalServerSections() {
  const settings = () => localServer()?.settings;
  const address = signal<string | null>(null);
  const addressError = signal("");
  const busy = () => !changeable();
  const restarting = () => changing() && !asksFirewall();
  repeat(() => LOOK_AGAIN_MS, readLocalServer, PageActive());

  function share(lan: boolean) {
    // Others are then without the Server when it stops, also while nobody looks at the app.
    if (lan) void Notifications.requestPermission().catch(() => null);
    void changeLocalServer({ lan });
  }
  const savedLumi = () => settings()?.lumenNodes[0] ?? "";
  const typedLumi = () => address() ?? savedLumi();
  function saveLumi() {
    const node = typedLumi().trim() ? lumiNode(typedLumi()) : "";
    if (node === null) return addressError.set(t("desktop.settings.lumi.invalid"));
    void changeLocalServer({ lumenNodes: node ? [node] : [] }).then((changed) => changed && address.set(null));
  }
  const lanLabel = () => t("desktop.settings.network.share");
  const lumiLabel = () => t("desktop.settings.lumi.label");

  return (
    <>
      <If when={busy() && !changing()}>
        <Alert>{t("desktop.settings.transferring")}</Alert>
      </If>
      <If when={refused()}>
        {(detail) => (
          <Alert tone="danger" title={t("desktop.settings.refused")}>
            <Text class="text-sm text-fg">{startFailureReason(detail()) ?? detail()}</Text>
          </Alert>
        )}
      </If>
      <Section label={t("desktop.settings.network.title")} description={t("desktop.settings.network.description")}>
        <Group>
          <Row
            name={lanLabel()}
            description={windowsFirewall ? `${t("desktop.settings.network.hint")} ${t("desktop.settings.network.asks")}` : t("desktop.settings.network.hint")}
            action={<Switch hideLabel label={lanLabel()} checked={settings()?.lan ?? false} disabled={busy() || !settings()} onChange={share} />}
          />
        </Group>
        <If when={notShared()}>
          {(why) => (
            <Alert tone="warning" title={t("desktop.settings.network.notShared")}>
              {why().detail ? t("desktop.settings.network.failed", { detail: why().detail! }) : t("desktop.settings.network.declined")}
            </Alert>
          )}
        </If>
        <If when={settings()?.lan && !changing() && localServer()?.storage}>
          <If when={localServer()?.shared} else={<Alert tone="warning">{t("desktop.settings.network.offline")}</Alert>}>
            {(url) => (
              <View class="flex-row flex-wrap items-center gap-4">
                <QrCode value={url()} label={t("desktop.settings.network.qr")} />
                <View class="min-w-0 flex-1 gap-1">
                  <View selectable>
                    <Text class="font-mono text-sm text-fg">{url()}</Text>
                  </View>
                  <Text class="text-xs text-fg-muted">{t("desktop.settings.network.open")}</Text>
                  <If when={windowsFirewall}>
                    <Text class="text-xs text-fg-muted">{t("desktop.settings.network.private")}</Text>
                  </If>
                </View>
              </View>
            )}
          </If>
        </If>
      </Section>
      <Section label={t("desktop.settings.location.title")} description={t("desktop.settings.location.description")}>
        <Group>
          <Row
            icon="storage-location"
            name={t("desktop.settings.location.folder")}
            mono={localServer()?.storage ?? undefined}
            action={
              <Button size="sm" label={t("folderRequests.agree")} disabled={busy()} onPress={() => void chooseDefaultLocation().catch((error: unknown) => toast(message(error), { tone: "danger" }))} />
            }
          />
        </Group>
      </Section>
      <Section label={t("desktop.settings.lumi.title")} description={t("desktop.settings.lumi.description")}>
        <View class="flex-row items-start gap-2">
          <View class="min-w-0 flex-1">
            <Field
              hideLabel
              label={lumiLabel()}
              placeholder="192.168.1.20:50051"
              autoComplete="off"
              disabled={busy()}
              value={typedLumi()}
              error={addressError() || undefined}
              onChange={(value) => {
                addressError.set("");
                address.set(value);
              }}
              onSubmit={saveLumi}
            />
          </View>
          <Button label={t("common.save")} disabled={busy() || typedLumi().trim() === savedLumi()} onPress={saveLumi} />
        </View>
      </Section>
      <Section label={t("desktop.settings.status.title")} description={t("desktop.settings.status.description")}>
        <Group>
          <Row
            name={restarting() ? t("connection.starting") : localServer()?.storage ? t("desktop.settings.status.running") : t("desktop.settings.status.stopped")}
            action={<Button size="sm" label={t("desktop.settings.status.restart")} pending={restarting()} disabled={busy()} onPress={() => void changeLocalServer({})} />}
          />
          <Row
            name={t("desktop.settings.status.logs")}
            action={<Button size="sm" label={t("download.show")} onPress={() => void revealServerLogs().catch((error: unknown) => toast(message(error), { tone: "danger" }))} />}
          />
        </Group>
      </Section>
    </>
  );
}

function LoginSection() {
  const atLogin = signal<boolean | null>(null);
  const error = signal("");
  const waiting = signal(false);
  // The system's own settings change it, too.
  const read = () =>
    Application.launchAtLogin().then((on) => {
      atLogin.set(on);
      if (on) waiting.set(false);
    });
  repeat(() => LOOK_AGAIN_MS, read, PageActive());
  const set = async (on: boolean) => {
    error.set("");
    await Application.setLaunchAtLogin(on).catch((reason: unknown) => error.set(message(reason)));
    await read();
    waiting.set(on && !error() && !atLogin());
  };
  const label = () => t("desktop.settings.login.label");
  return (
    <Section label={t("desktop.settings.login.title")}>
      <Group>
        <Row
          name={label()}
          description={t("desktop.settings.login.hint")}
          action={<Switch hideLabel label={label()} checked={atLogin() ?? false} disabled={atLogin() === null} onChange={(on) => void set(on)} />}
        />
      </Group>
      {/* macOS may ask the user first, and says no until then. */}
      <If when={waiting()}>
        <Alert>{t("desktop.settings.login.approve")}</Alert>
      </If>
      <If when={error()}>{(reason) => <Alert tone="danger">{reason()}</Alert>}</If>
    </Section>
  );
}
