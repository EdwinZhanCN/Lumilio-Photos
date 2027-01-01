// Settings, Desktop app: which Server the app uses, and what an administrator
// sets for the one on this computer (its network, its Default Storage Location,
// a Lumi node it does not find, its logs), and opening the app at login. Each
// change of that Server restarts it. Loaded in the desktop app only.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Application } from "nsh/desktop";
import { Alert, Button, Field } from "lumilio-ui";
import { Switch } from "lumilio-ui/controls";
import { Group, Row } from "../../../components/ledger";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { QrCode } from "../../../components/QrCode";
import { downloading } from "../../../lib/download";
import { PageActive } from "../../../lib/pageActive";
import { repeat } from "../../../lib/repeat";
import { toast } from "../../../lib/toast";
import { revealServerLogs } from "../../../platform/desktop";
import { user } from "../../auth";
import { changeLocalServer, changing, chooseDefaultLocation, choosing, connection, localServer, lumiNode, readLocalServer, refused, startFailureReason } from "../../connection";
import { overallProgress, uploadJobs } from "../../upload";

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
      <LoginSection />
    </LedgerPage>
  );
}

function LocalServerSections() {
  const settings = () => localServer()?.settings;
  const address = signal<string | null>(null);
  const addressError = signal("");
  // A restart would end what the app is sending or saving.
  const transferring = () => downloading() || overallProgress(uploadJobs()) !== null;
  const busy = () => changing() || transferring();
  repeat(() => LOOK_AGAIN_MS, readLocalServer, PageActive());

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
      <If when={transferring() && !changing()}>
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
            description={t("desktop.settings.network.hint")}
            action={<Switch hideLabel label={lanLabel()} checked={settings()?.lan ?? false} disabled={busy() || !settings()} onChange={(lan) => void changeLocalServer({ lan })} />}
          />
        </Group>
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
            name={changing() ? t("connection.starting") : localServer()?.storage ? t("desktop.settings.status.running") : t("desktop.settings.status.stopped")}
            action={<Button size="sm" label={t("desktop.settings.status.restart")} pending={changing()} disabled={busy()} onPress={() => void changeLocalServer({})} />}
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
  // The system's own settings change it, too.
  const read = () => Application.launchAtLogin().then((on) => atLogin.set(on));
  repeat(() => LOOK_AGAIN_MS, read, PageActive());
  const waiting = signal(false);
  const set = async (on: boolean) => {
    error.set("");
    await Application.setLaunchAtLogin(on).catch((reason: unknown) => error.set(message(reason)));
    await read();
    waiting.set(on && !error());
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
      <If when={waiting() && atLogin() === false}>
        <Alert>{t("desktop.settings.login.approve")}</Alert>
      </If>
      <If when={error()}>{(reason) => <Alert tone="danger">{reason()}</Alert>}</If>
    </Section>
  );
}
