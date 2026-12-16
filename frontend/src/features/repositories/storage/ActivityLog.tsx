// web/'s ActivityLog: the durable storage audit trail (`/storage/audit`, the
// last 100) as sentences, the newest 8 first with Show all. An object's name
// comes from the storage view while it is still registered; the Server names
// neither actor nor object in an event, so a sentence leaves them out when
// they cannot be resolved. A failed or refused action is marked so.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Spinner } from "lumilio-ui";
import { tn } from "../../../lib/i18n";
import { effectiveLanguage } from "../../../lib/preferences";
import { api } from "../../../lib/session";
import { locationName } from "./AddRepositoryWizard";
import { activitySentence } from "./activityCopy";
import { formatDateTime } from "./time";
import type { StorageView } from "./viewModel";

const RECENT = 8;
type AuditEvent = { event_id?: string; action?: string; target_id?: string; result?: string; occurred_at?: string };

export function ActivityLog(props: { view: StorageView; version: number }) {
  const events = signal<AuditEvent[] | null>(null);
  const failed = signal(false);
  const showAll = signal(false);
  const load = () => {
    failed.set(false);
    void api.GET("/api/v1/storage/audit" as never, { params: { query: { limit: 100, offset: 0 } } } as never).then(
      ({ data }: { data?: unknown }) => (data ? events.set((data as { events?: AuditEvent[] }).events ?? []) : failed.set(true)),
      () => failed.set(true),
    );
  };
  load();
  const names = () => {
    const byId = new Map<string, string>();
    for (const row of [...props.view.locations.flatMap((group) => group.repositories), ...props.view.unlinked]) byId.set(row.id, row.role === "primary" ? t("productTerms.primaryRepository") : row.name);
    for (const group of props.view.locations) byId.set(group.id, locationName(group));
    return byId;
  };
  // Chosen in JSX: a component body runs once, so a ternary returned from it
  // would never change.
  return (
    <View>
      {failed() ? (
    <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>{t("storagePanel.audit.loadFailed")}</Alert>
  ) : events() === null ? (
    <Spinner label={t("common.loading")} />
  ) : events()!.length === 0 ? (
    <Text class="text-sm text-fg-muted">{t("storagePanel.audit.empty")}</Text>
  ) : (
    <View class="gap-3">
      <View role="table" accessibilityLabel={t("storagePanel.activity.label")} class="overflow-hidden rounded-lg border border-border">
        {(showAll() ? events()! : events()!.slice(0, RECENT)).map((event, index) => (
          <View role="row" class={`flex-row items-center gap-4 px-3.5 py-2.5 ${index > 0 ? "border-t border-border" : ""}`}>
            <View role="cell" class="min-w-0 flex-1">
              <Text class="text-sm text-fg">{activitySentence(event.action ?? "", event.target_id ? (names().get(event.target_id) ?? null) : null)}</Text>
            </View>
            <View role="cell" class="w-24">
              {event.result === "failed" ? <Text class="text-xs text-danger">{t("storagePanel.activity.failed")}</Text> : event.result === "rejected" ? <Text class="text-xs text-warning">{t("storagePanel.activity.refused")}</Text> : null}
            </View>
            <View role="cell" class="w-36 items-end">
              <Text class="text-xs text-fg-muted">{formatDateTime(event.occurred_at, effectiveLanguage())}</Text>
            </View>
          </View>
        ))}
      </View>
      {events()!.length > RECENT ? (
        <Button variant="ghost" size="sm" label={showAll() ? t("storagePanel.activity.showFewer") : tn("storagePanel.activity.showAll", events()!.length)} onPress={() => showAll.set(!showAll())} />
      ) : null}
    </View>
      )}
    </View>
  );
}
