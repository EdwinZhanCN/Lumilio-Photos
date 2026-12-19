// web/'s FailedStage and FailureDetails: one failing stage in the attention
// group, as Ledger rows. A row for the stage with its whole-stage Retry all,
// then a row per failed file (five at a time, up to fifty, read every 5 s)
// with its reason in plain words, Retry (the file's task, where the stage has
// one) and Details: stage, reason, attempts, last attempt and asset. If the
// files cannot be listed, the stage row still says how many failed.
import { computed, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { DefinitionList, Row } from "../../components/ledger";
import { tn } from "../../lib/i18n";
import { effectiveLanguage } from "../../lib/preferences";
import { api } from "../../lib/session";
import { toast } from "../../lib/toast";
import { poll } from "./poll";
import { diagnosticTime, isRetryableStage, reasonLabel, STAGE_TASK, stageCount, stageLabel, type ProcessingItem, type ProcessingStage } from "./processing";

const PAGE = 5;
type ItemsPage = { items?: ProcessingItem[]; next_cursor?: string };

/** web/'s FailureDetails: what the Server records about one failed file. */
function FailureDetails(props: { stage: ProcessingStage; item: ProcessingItem; onClose: () => void }) {
  return (
    <Dialog
      open
      title={props.item.label}
      description={t("monitor.processing.details.description")}
      onClose={props.onClose}
      footer={<Button label={t("common.close")} onPress={props.onClose} />}
    >
      <DefinitionList
        labelWidth={120}
        items={[
          { label: t("monitor.processing.details.stage"), value: stageLabel(props.stage.id) },
          { label: t("monitor.processing.details.reason"), value: reasonLabel(props.item.reason_code) },
          { label: t("monitor.processing.details.attempts"), value: props.item.attempts ?? null },
          { label: t("monitor.processing.details.lastAttempt"), value: diagnosticTime(props.item.updated_at, effectiveLanguage()) },
          {
            label: t("monitor.processing.details.assetId"),
            value: props.item.asset_id ? (
              <View selectable>
                <Text class="font-mono text-xs text-fg">{props.item.asset_id}</Text>
              </View>
            ) : null,
          },
        ]}
      />
    </Dialog>
  );
}

export function FailedStage(props: { stage: ProcessingStage; onChanged: () => void }) {
  const limit = signal(PAGE);
  const page = signal<ItemsPage | null>(null);
  const listFailed = signal(false);
  const details = signal<ProcessingItem | null>(null);
  // web/'s per-button `pending`: the stage retry, and the file whose retry is running.
  const retryingAll = signal(false);
  const retryingItem = signal<string | null>(null);
  // Computed, so a new snapshot of the same stage does not rebuild its buttons.
  const task = computed(() => STAGE_TASK[props.stage.id]);
  const canRetryAll = computed(() => Boolean(props.stage.retryable) && isRetryableStage(props.stage.id));
  let latest = 0;
  const load = async () => {
    const own = ++latest;
    try {
      const { data } = await api.GET("/api/v1/admin/processing/stages/{stage}/items", { params: { path: { stage: props.stage.id }, query: { state: "failed", limit: limit() } } });
      if (own !== latest) return;
      if (!data) return listFailed.set(true);
      page.set(data as ItemsPage);
      listFailed.set(false);
    } catch {
      if (own === latest) listFailed.set(true);
    }
  };
  poll(5000, load);
  const failedToStart = () => toast(t("monitor.processing.retryFailed"), { tone: "danger" });
  const changed = () => {
    props.onChanged();
    void load();
  };

  async function retryAll() {
    if (!isRetryableStage(props.stage.id)) return;
    retryingAll.set(true);
    try {
      const { data, response } = await api.POST("/api/v1/admin/processing/stages/{stage}/retry", { params: { path: { stage: props.stage.id } } });
      if (!response.ok) throw new Error("retry");
      toast(tn("monitor.processing.retryAccepted", (data as { accepted?: number } | undefined)?.accepted ?? 0), { tone: "success" });
      changed();
    } catch {
      failedToStart();
    } finally {
      retryingAll.set(false);
    }
  }

  async function retryOne(item: ProcessingItem) {
    const stageTask = task();
    if (!stageTask || !item.asset_id) return;
    retryingItem.set(item.asset_id);
    try {
      const { response } = await api.POST("/api/v1/assets/{id}/reprocess", { params: { path: { id: item.asset_id } }, body: { tasks: [stageTask] } });
      if (!response.ok) throw new Error("reprocess");
      changed();
    } catch {
      failedToStart();
    } finally {
      retryingItem.set(null);
    }
  }

  return (
    <>
      <Row
        name={stageLabel(props.stage.id)}
        description={t("monitor.processing.stageFailed", { what: stageCount(props.stage.unit, props.stage.failed ?? 0) })}
        action={
          canRetryAll() ? (
            <Button size="sm" leadingIcon="lucide/refresh-ccw" label={t("monitor.processing.retryAll")} pending={retryingAll()} onPress={() => void retryAll()} />
          ) : null
        }
      />
      {/* web/'s order: a read that failed says so even over an earlier list. */}
      <If
        when={listFailed()}
        else={
          <If when={page()} else={<Row nameTone="muted" name={t("common.loading")} />}>
            {(current) => (
              <Each of={current().items ?? []} key={(item) => item.subject_id}>
                {(item) => {
                  // A file's next snapshot (every 5 s) keeps its Retry button.
                  const retryable = computed(() => Boolean(task() && item().asset_id));
                  return (
                    <Row
                      name={item().label ?? t("common.unknown")}
                      description={reasonLabel(item().reason_code)}
                      action={
                        <>
                          {retryable() ? (
                            <Button size="sm" label={t("common.retry")} pending={retryingItem() === item().asset_id} onPress={() => void retryOne(item())} />
                          ) : null}
                          <Button size="sm" variant="ghost" label={t("monitor.processing.detailsAction")} onPress={() => details.set(item())} />
                        </>
                      }
                    />
                  );
                }}
              </Each>
            )}
          </If>
        }
      >
        <Row nameTone="muted" name={t("monitor.processing.itemsFailed")} action={<Button size="sm" label={t("common.retry")} onPress={() => void load()} />} />
      </If>
      <If when={Boolean(page()?.next_cursor)}>
        <Row
          nameTone="muted"
          name={t("monitor.processing.moreFailed")}
          action={
            <Button
              size="sm"
              variant="ghost"
              label={t("monitor.processing.showMore")}
              onPress={() => {
                limit.set(Math.min(limit() + PAGE, 50));
                void load();
              }}
            />
          }
        />
      </If>
      <If when={details()}>{(item) => <FailureDetails stage={props.stage} item={item()} onClose={() => details.set(null)} />}</If>
    </>
  );
}
