// Lumi on this computer, in Settings, Desktop app: installs it, chooses what it
// does, starts and stops it, and shows its models and its log. It is the
// computer user's own program, the same one the `lumi` command controls, so it
// asks for no role in Photos and is there with any Server.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button } from "lumilio-ui";
import { Progress } from "lumilio-ui/controls";
import { ConfirmDialog, Dialog } from "lumilio-ui/overlays";
import { Group, Row } from "../../../components/ledger";
import { Section } from "../../../components/page";
import { formatBytes } from "../../../lib/format";
import { PageActive } from "../../../lib/pageActive";
import { effectiveLanguage, region } from "../../../lib/preferences";
import { repeat } from "../../../lib/repeat";
import { toast } from "../../../lib/toast";
import { lumiOnThisComputer, type LumiModel, type LumiSettings, type LumiState } from "../../../platform/desktop";
import { LumiSetup, capabilityName } from "./LumiSetup";

/** Between two looks: soon while Lumi gets ready. */
const LOOK_AGAIN_MS = { busy: 1_500, still: 3_000 };

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));
const lumi = () => lumiOnThisComputer(effectiveLanguage());

/** What Lumi starts with where nobody chose: its own defaults, with the region of the app. */
const firstSettings = (): LumiSettings => ({
  siglip: true,
  siglipModel: "siglip2-base-patch16-224",
  face: true,
  ocr: true,
  bioclip: false,
  region: region() === "china" ? "cn" : "other",
  runtime: "auto",
});

const gettingReady = (state: LumiState) => state.phase === "starting" || state.phase === "stopping" || state.models.some((model) => model.phase !== "ready" && model.phase !== "failed");

function stateName(state: LumiState): string {
  if (!state.running) return t("desktop.lumi.state.stopped");
  if (state.models.some((model) => model.phase === "failed")) return t("desktop.lumi.state.failed");
  switch (state.phase) {
    case "ready":
      return gettingReady(state) ? t("desktop.lumi.state.starting") : t("desktop.lumi.state.ready");
    case "starting":
      return t("desktop.lumi.state.starting");
    case "stopping":
      return t("desktop.lumi.state.stopping");
    case "failed":
      return t("desktop.lumi.state.failed");
    default:
      return t("desktop.lumi.state.silent");
  }
}

function modelState(model: LumiModel): string {
  switch (model.phase) {
    case "ready":
      return t("desktop.lumi.model.ready");
    case "failed":
      return t("desktop.lumi.model.failed");
    case "downloading":
      return model.bytesTotal ? t("desktop.lumi.model.downloadingOf", { done: formatBytes(model.bytesDone, 0), total: formatBytes(model.bytesTotal, 0) }) : t("desktop.lumi.model.downloading");
    case "waiting":
      return t("desktop.lumi.model.waiting");
    default:
      return t("desktop.lumi.model.loading");
  }
}

// Of the module, not the page: an installation goes on while the page is left.
const state = signal<LumiState | null>(null);
/** Why Lumi cannot be looked at now. */
const unread = signal<string | null>(null);
/** Why it did not do what it was last told. */
const refused = signal<string | null>(null);
const busy = signal(false);
/** What the dialog that sets Lumi up begins with, while it shows. */
const choosing = signal<LumiSettings | null>(null);

async function read() {
  try {
    state.set(await (await lumi()).state());
    unread.set(null);
  } catch (error) {
    unread.set(message(error));
  }
}

async function run(work: (on: Awaited<ReturnType<typeof lumi>>) => Promise<unknown>): Promise<boolean> {
  if (busy()) return false;
  busy.set(true);
  refused.set(null);
  try {
    await work(await lumi());
    return true;
  } catch (error) {
    refused.set(message(error));
    return false;
  } finally {
    await read();
    busy.set(false);
  }
}

export function LumiSection() {
  const installing = signal(false);
  const log = signal<string | null>(null);

  repeat(() => (state() && gettingReady(state()!) ? LOOK_AGAIN_MS.busy : LOOK_AGAIN_MS.still), read, PageActive());

  async function install() {
    if ((await run((on) => on.install())) && !state()?.settings) choosing.set(firstSettings());
  }
  async function update() {
    if (await run((on) => on.update())) toast(t("desktop.lumi.update.done"), { tone: "success" });
  }
  async function applied() {
    refused.set(null);
    await read();
  }
  const showLog = () => run(async (on) => log.set(await on.logs()));
  const settings = () => state()?.settings;
  const enabled = (chosen: LumiSettings) =>
    (["siglip", "face", "ocr", "bioclip"] as const)
      .filter((capability) => chosen[capability])
      .map(capabilityName)
      .join(", ");

  return (
    <Section label={t("desktop.lumi.title")} description={t("desktop.lumi.description")}>
      <If when={refused() ?? unread()}>
        {(detail) => (
          <Alert tone="danger" title={t("desktop.lumi.refused")}>
            {detail()}
          </Alert>
        )}
      </If>
      <If when={state()}>
        {(now) => (
          <If
            when={now().installed}
            else={
              <Group>
                <Row
                  name={busy() ? t("desktop.lumi.install.running") : t("desktop.lumi.install.missing")}
                  action={<Button size="sm" label={t("desktop.lumi.install.action")} pending={busy()} onPress={() => installing.set(true)} />}
                />
              </Group>
            }
          >
            <Group>
              <If when={settings()}>
                <Row
                  name={stateName(now())}
                  description={now().error ?? undefined}
                  mono={now().version ? `lumid ${now().version}` : undefined}
                  action={
                    <Button
                      size="sm"
                      label={now().running ? t("desktop.lumi.stop") : t("desktop.lumi.start")}
                      pending={busy()}
                      onPress={() => void run((on) => (now().running ? on.stop() : on.start()))}
                    />
                  }
                />
              </If>
              <Each of={now().models} key={(model) => model.id}>
                {(model) => <ModelRow model={model()} />}
              </Each>
              <Row
                name={t("desktop.lumi.setup.row")}
                description={settings() ? enabled(settings()!) : t("desktop.lumi.setup.missing")}
                action={
                  <Button
                    size="sm"
                    label={settings() ? t("desktop.lumi.setup.change") : t("desktop.lumi.setup.choose")}
                    disabled={busy()}
                    onPress={() => choosing.set(settings() ?? firstSettings())}
                  />
                }
              />
              <If when={settings()}>
                <Row name={t("desktop.lumi.log.row")} action={<Button size="sm" label={t("desktop.lumi.log.show")} disabled={busy()} onPress={() => void showLog()} />} />
                <Row
                  name={t("desktop.lumi.update.row")}
                  description={t("desktop.lumi.update.hint")}
                  action={<Button size="sm" label={t("desktop.lumi.update.action")} disabled={busy()} onPress={() => void update()} />}
                />
              </If>
            </Group>
          </If>
        )}
      </If>
      <ConfirmDialog
        open={installing()}
        title={t("desktop.lumi.install.title")}
        description={t("desktop.lumi.install.description")}
        confirmLabel={t("desktop.lumi.install.action")}
        cancelLabel={t("common.cancel")}
        onConfirm={() => void install()}
        onClose={() => installing.set(false)}
      />
      <If when={choosing()}>{(from) => <LumiSetup from={from()} lumi={lumi} start={!settings() || state()?.running === true} onApplied={applied} onClose={() => choosing.set(null)} />}</If>
      <Dialog title={t("desktop.lumi.log.row")} size="lg" open={log() !== null} onClose={() => log.set(null)}>
        <View selectable>
          <Text class="font-mono text-xs text-fg">{log() || t("desktop.lumi.log.empty")}</Text>
        </View>
      </Dialog>
    </Section>
  );
}

function ModelRow(props: { model: LumiModel }) {
  const name = () => capabilityName(props.model.capability);
  return (
    <Row
      name={name()}
      mono={props.model.id}
      description={props.model.error ?? undefined}
      action={
        <View class="w-52 gap-1">
          <Text class="text-right tabular-nums text-xs text-fg-muted">{modelState(props.model)}</Text>
          <If when={props.model.phase === "downloading"}>
            <Progress label={name()} value={props.model.bytesTotal ? props.model.bytesDone : undefined} max={props.model.bytesTotal ?? undefined} />
          </If>
        </View>
      }
    />
  );
}
