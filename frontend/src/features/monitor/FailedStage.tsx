// web/'s FailedStage and FailureDetails: a failing stage with Retry all, then
// a row per failed file (five at a time, up to fifty) with its reason, Retry
// (the file's task, where the stage has one) and Details: stage, reason,
// attempts, last attempt and asset.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { tn } from "../../lib/i18n";
import { effectiveLanguage } from "../../lib/preferences";
import { api } from "../../lib/session";
import { toast } from "../../lib/toast";
import { isRetryableStage, reasonLabel, STAGE_TASK, stageCount, stageLabel, type ProcessingItem, type ProcessingStage } from "./processing";

const PAGE = 5;
const when = (value?: string) => (value ? new Intl.DateTimeFormat(effectiveLanguage(), { dateStyle: "medium", timeStyle: "short" }).format(new Date(value)) : "—");

export function FailedStage(props: { stage: ProcessingStage; onChanged: () => void }) {
  const limit = signal(PAGE);
  const items = signal<ProcessingItem[] | null>(null);
  const more = signal(false);
  const listFailed = signal(false);
  const details = signal<ProcessingItem | null>(null);
  const busy = signal(false);
  const task = STAGE_TASK[props.stage.id];
  const load = () =>
    void api.GET("/api/v1/admin/processing/stages/{stage}/items", { params: { path: { stage: props.stage.id }, query: { state: "failed", limit: limit() } } } as never).then(
      ({ data }) => {
        const page = data as { items?: ProcessingItem[]; next_cursor?: string } | undefined;
        if (!page) return listFailed.set(true);
        items.set(page.items ?? []);
        more.set(Boolean(page.next_cursor));
        listFailed.set(false);
      },
      () => listFailed.set(true),
    );
  load();
  async function attempt(work: () => Promise<Response>, success?: string) {
    busy.set(true);
    try {
      const response = await work();
      if (!response.ok) throw new Error("retry");
      if (success) toast(success, { tone: "success" });
      props.onChanged();
      load();
    } catch {
      toast(t("monitor.processing.retryFailed"), { tone: "danger" });
    } finally {
      busy.set(false);
    }
  }
  const retryAll = () =>
    attempt(async () => {
      const { data, response } = await api.POST("/api/v1/admin/processing/stages/{stage}/retry", { params: { path: { stage: props.stage.id } } } as never);
      if (response.ok) toast(tn("monitor.processing.retryAccepted", (data as { accepted?: number } | undefined)?.accepted ?? 0), { tone: "success" });
      return response;
    });
  const retryOne = (item: ProcessingItem) => attempt(async () => (await api.POST("/api/v1/assets/{id}/reprocess", { params: { path: { id: item.asset_id! } }, body: { tasks: [task!] } } as never)).response);

  const row = (content: unknown) => <View class="flex-row items-center gap-3 border-t border-border py-2.5">{content as never}</View>;
  return (
    <View web={{ element: "li" }}>
      {row(
        <>
          <View class="min-w-0 flex-1">
            <Text class="text-sm font-medium text-fg">{stageLabel(props.stage.id)}</Text>
            <Text class="text-xs text-fg-muted">{t("monitor.processing.stageFailed", { what: stageCount(props.stage.unit, props.stage.failed ?? 0) })}</Text>
          </View>
          {props.stage.retryable && isRetryableStage(props.stage.id) ? <Button size="sm" leadingIcon="lucide/refresh-ccw" label={t("monitor.processing.retryAll")} disabled={busy()} onPress={() => void retryAll()} /> : null}
        </>,
      )}
      {listFailed() ? (
        row(
          <>
            <Text class="flex-1 text-sm text-fg-muted">{t("monitor.processing.itemsFailed")}</Text>
            <Button size="sm" label={t("common.retry")} onPress={load} />
          </>,
        )
      ) : items() === null ? (
        row(<Text class="text-sm text-fg-muted">{t("common.loading")}</Text>)
      ) : (
        <View web={{ element: "ul" }} accessibilityLabel={stageLabel(props.stage.id)} class="pl-4">
          {items()!.map((item) => (
            <View web={{ element: "li" }} class="flex-row items-center gap-3 border-t border-border py-2">
              <View class="min-w-0 flex-1">
                <Text class="text-sm text-fg">{item.label}</Text>
                <Text class="text-xs text-fg-muted">{reasonLabel(item.reason_code)}</Text>
              </View>
              {task && item.asset_id ? <Button size="sm" label={t("common.retry")} disabled={busy()} onPress={() => void retryOne(item)} /> : null}
              <Button size="sm" variant="ghost" label={t("monitor.processing.detailsAction")} onPress={() => details.set(item)} />
            </View>
          ))}
        </View>
      )}
      {more()
        ? row(
            <>
              <Text class="flex-1 text-sm text-fg-muted">{t("monitor.processing.moreFailed")}</Text>
              <Button
                size="sm"
                variant="ghost"
                label={t("monitor.processing.showMore")}
                onPress={() => {
                  limit.set(Math.min(limit() + PAGE, 50));
                  load();
                }}
              />
            </>,
          )
        : null}
      {details() ? (
        <Dialog open title={details()!.label} description={t("monitor.processing.details.description")} onClose={() => details.set(null)} footer={<Button variant="ghost" label={t("common.close")} onPress={() => details.set(null)} />}>
          <View web={{ element: "ul" }} accessibilityLabel={details()!.label}>
            {[
              [t("monitor.processing.details.stage"), stageLabel(props.stage.id)],
              [t("monitor.processing.details.reason"), reasonLabel(details()!.reason_code)],
              [t("monitor.processing.details.attempts"), details()!.attempts === undefined ? "—" : String(details()!.attempts)],
              [t("monitor.processing.details.lastAttempt"), when(details()!.updated_at)],
              [t("monitor.processing.details.assetId"), details()!.asset_id ?? "—"],
            ].map(([label, value]) => (
              <View web={{ element: "li" }} class="flex-row gap-3 border-t border-border py-1.5">
                <Text class="w-32 text-sm text-fg-muted">{label}</Text>
                <View selectable class="min-w-0 flex-1">
                  <Text class="text-sm text-fg">{value}</Text>
                </View>
              </View>
            ))}
          </View>
        </Dialog>
      ) : null}
    </View>
  );
}
