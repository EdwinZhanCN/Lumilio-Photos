// The dialog that chooses what Lumi on this computer does. Lumi says what the
// choice would download, need and change before anything is done.
import { platform, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button } from "lumilio-ui";
import { Checkbox, Select } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { formatBytes } from "../../../lib/format";
import { chooseFolder, type LumiPlan, type LumiSettings, type lumiOnThisComputer } from "../../../platform/desktop";

const CAPABILITIES = ["siglip", "face", "ocr", "bioclip"] as const;

/** Lumi's capability by its registered name in Photos. */
export function capabilityName(capability: string): string {
  switch (capability) {
    case "siglip":
      return t("settings.aiSettings.taskNames.semantic");
    case "face":
      return t("settings.aiSettings.taskNames.face");
    case "ocr":
      return t("settings.aiSettings.taskNames.ocr");
    case "bioclip":
      return t("settings.aiSettings.taskNames.bioclip");
    default:
      return capability;
  }
}

/** Why Lumi did not do something, as Lumi says it, unless it could not run at all. */
export function refusal(error: unknown): string {
  const message = error instanceof Error ? error.message : String(error);
  return message.includes("visual_c_missing") ? t("desktop.lumi.visualCMissing") : message;
}

function checkText(check: string): string {
  switch (check) {
    case "disk_full":
      return t("desktop.lumi.check.diskFull");
    case "memory_high":
      return t("desktop.lumi.check.memoryHigh");
    case "firewall":
      return t("desktop.lumi.check.firewall");
    case "unsafe_cache":
      return t("desktop.lumi.check.unsafeCache");
    default:
      return check;
  }
}

const RUNTIMES: Record<string, string> = { cpu: "CPU", metal: "Metal", cuda: "CUDA", vulkan: "Vulkan" };
const runtimes = platform.os === "macos" ? ["metal", "cpu"] : ["cuda", "vulkan", "cpu"];

export function LumiSetup(props: {
  from: LumiSettings;
  lumi: () => ReturnType<typeof lumiOnThisComputer>;
  /** Runs Lumi with the choice, rather than only keeping it: as it was when the dialog opened. */
  start: boolean;
  onApplied: () => Promise<void>;
  onClose: () => void;
}) {
  const start = untracked(() => props.start);
  const open = signal(true);
  const choice = signal<LumiSettings>({ ...props.from });
  const plan = signal<LumiPlan | null>(null);
  const busy = signal(false);
  const error = signal("");
  const set = (change: Partial<LumiSettings>) => {
    choice.set({ ...choice(), ...change });
    plan.set(null);
    error.set("");
  };
  const none = () => !CAPABILITIES.some((capability) => choice()[capability]);

  async function next() {
    busy.set(true);
    error.set("");
    try {
      const lumi = await props.lumi();
      if (!plan()) {
        plan.set(await lumi.plan(choice()));
        return;
      }
      await lumi.apply(choice(), start);
      await props.onApplied();
      open.set(false);
    } catch (reason) {
      error.set(refusal(reason));
    } finally {
      busy.set(false);
    }
  }
  async function chooseCache() {
    try {
      const folder = await chooseFolder(t("desktop.lumi.setup.cacheDialog"), t("desktop.settings.location.use"));
      if (folder !== null) set({ cacheDir: folder });
    } catch (reason) {
      error.set(reason instanceof Error ? reason.message : String(reason));
    }
  }
  const blocked = () => (plan()?.blocking.length ?? 0) > 0;

  return (
    <Dialog
      title={t("desktop.lumi.setup.title")}
      description={t("desktop.lumi.setup.description")}
      open={open()}
      dismissible={!busy()}
      error={error() || undefined}
      onClose={() => open.set(false)}
      onClosed={props.onClose}
      footer={
        <>
          <Button label={t("common.cancel")} disabled={busy()} onPress={() => open.set(false)} />
          <Button
            variant="primary"
            label={!plan() ? t("desktop.lumi.setup.next") : start ? t("desktop.lumi.setup.applyAndStart") : t("common.save")}
            pending={busy()}
            disabled={none() || blocked()}
            onPress={() => void next()}
          />
        </>
      }
    >
      <View class="gap-4">
        <View class="gap-2">
          <Each of={CAPABILITIES} key={(capability) => capability}>
            {(capability) => <Checkbox label={capabilityName(capability())} checked={choice()[capability()]} disabled={busy()} onChange={(on) => set({ [capability()]: on })} />}
          </Each>
        </View>
        <If when={choice().siglip}>
          <Choice
            label={t("desktop.lumi.setup.model")}
            value={choice().siglipModel}
            disabled={busy()}
            options={[
              { value: "siglip2-base-patch16-224", title: t("desktop.lumi.setup.modelBase") },
              { value: "siglip2-so400m-patch14-384", title: t("desktop.lumi.setup.modelLarge") },
            ]}
            onChange={(siglipModel) => set({ siglipModel })}
          />
        </If>
        <Choice
          label={t("desktop.lumi.setup.source")}
          value={choice().region}
          disabled={busy()}
          options={[
            { value: "other", title: "Hugging Face" },
            { value: "cn", title: t("desktop.lumi.setup.sourceChina") },
          ]}
          onChange={(region) => set({ region })}
        />
        <Choice
          label={t("desktop.lumi.setup.runtime")}
          value={choice().runtime}
          disabled={busy()}
          options={[{ value: "auto", title: t("desktop.lumi.setup.runtimeAuto") }, ...runtimes.map((value) => ({ value, title: RUNTIMES[value]! }))]}
          onChange={(runtime) => set({ runtime })}
        />
        <View class="gap-1.5">
          <Text class="text-sm font-medium text-fg">{t("desktop.lumi.setup.cache")}</Text>
          <View class="flex-row items-center gap-2">
            <Text class="min-w-0 flex-1 truncate font-mono text-xs text-fg-muted">{choice().cacheDir ?? t("desktop.lumi.setup.cacheDefault")}</Text>
            <Button size="sm" label={t("folderRequests.agree")} disabled={busy()} onPress={() => void chooseCache()} />
          </View>
        </View>
        <If when={plan()}>{(found) => <PlanSummary plan={found()} />}</If>
      </View>
    </Dialog>
  );
}

function Choice(props: { label: string; value: string; disabled: boolean; options: { value: string; title: string }[]; onChange: (value: string) => void }) {
  return (
    <View class="gap-1.5">
      <Text class="text-sm font-medium text-fg">{props.label}</Text>
      <Select label={props.label} value={props.value} disabled={props.disabled} options={props.options} onChange={(value) => value !== null && props.onChange(value)} />
    </View>
  );
}

function PlanSummary(props: { plan: LumiPlan }) {
  const lines = () => [
    props.plan.downloadBytes > 0 ? t("desktop.lumi.plan.download", { size: formatBytes(props.plan.downloadBytes, 1) }) : t("desktop.lumi.plan.noDownload"),
    t("desktop.lumi.plan.memory", { size: formatBytes(props.plan.memoryBytes, 1) }),
    ...(props.plan.reindex ? [t("desktop.lumi.plan.reindex")] : []),
  ];
  return (
    <View class="gap-2">
      <Alert title={props.plan.unchanged ? t("desktop.lumi.plan.unchanged") : t("desktop.lumi.plan.title")}>{lines().join("\n")}</Alert>
      <Each of={[...props.plan.blocking, ...props.plan.warnings]} key={(check) => check}>
        {(check) => <Alert tone={props.plan.blocking.includes(check()) ? "danger" : "warning"}>{checkText(check())}</Alert>}
      </Each>
    </View>
  );
}
