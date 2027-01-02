// Reading assets again with one capability: by default only those not read yet,
// and every asset when the checkbox says so. While the request runs the dialog
// cannot be dismissed, and a failure stays inside it.
import { signal, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button } from "lumilio-ui";
import { Checkbox } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { tn } from "../../../../lib/i18n";
import { localizeAPIProblem } from "../../../../lib/problem";
import { toast } from "../../../../lib/toast";
import { rebuildIndexes } from "./facts";
import { capabilityLabel } from "./labels";
import type { LumenCapability, LumenCoverage } from "./types";

export function ReindexDialog(props: { capability: LumenCapability; coverage: LumenCoverage | undefined; queuedJobs: number; onClose: () => void; onStarted: () => void }) {
  const everything = signal(false);
  const pending = signal(false);
  const error = signal("");
  const total = () => props.coverage?.total ?? 0;
  const missing = () => Math.max(total() - (props.coverage?.understood ?? 0), 0);

  async function start() {
    pending.set(true);
    error.set("");
    try {
      const disabled = await rebuildIndexes(props.capability, !everything());
      // Turned off by somebody else since the page read the switches.
      if (disabled.length > 0) toast(t("settings.aiSettings.lumi.reindex.disabled", { names: disabled.map((key) => capabilityLabel[key as LumenCapability]?.() ?? key).join(", ") }));
      props.onStarted();
      props.onClose();
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("settings.aiSettings.lumi.reindex.failed")));
    } finally {
      pending.set(false);
    }
  }

  return (
    <Dialog
      open
      size="sm"
      title={t("settings.aiSettings.lumi.reindex.title", { capability: capabilityLabel[props.capability]() })}
      description={everything() ? tn("settings.aiSettings.lumi.reindex.all", total()) : tn("settings.aiSettings.lumi.reindex.missing", missing())}
      dismissible={!pending()}
      error={error() || undefined}
      onClose={() => (pending() ? undefined : props.onClose())}
      footer={
        <>
          <Button label={t("common.cancel")} disabled={pending()} onPress={props.onClose} />
          <Button variant="primary" label={t("settings.aiSettings.lumi.reindex.confirm")} pending={pending()} onPress={() => void start()} />
        </>
      }
    >
      <View class="gap-3">
        <If when={props.queuedJobs > 0}>
          <Alert tone="warning">{tn("settings.aiSettings.lumi.reindex.queued", props.queuedJobs)}</Alert>
        </If>
        <Checkbox label={t("settings.aiSettings.lumi.reindex.everything")} checked={everything()} disabled={pending()} onChange={everything.set} />
      </View>
    </Dialog>
  );
}
