// web/'s ActivityLog: the durable storage audit trail (`/storage/audit`, the
// last 100) as sentences, the newest 8 first with Show all. A registered
// object is named as the page names it, one that has been removed as the event
// recorded it; a person who acted is named under the sentence, and the
// Server's own work has no name. A failed or refused action is marked so.
import { signal, Text, View } from "nsh";
import type { components } from "lumilio-api";
import { t } from "nsh/i18n";
import { Badge, Button } from "lumilio-ui";
import { CollectionState, type CollectionStatus } from "../../../components/collection";
import { Group, Row, Timestamp } from "../../../components/ledger";
import { tn } from "../../../lib/i18n";
import { api } from "../../../lib/session";
import { locationName } from "./AddRepositoryWizard";
import { activitySentence } from "./activityCopy";
import type { StorageView } from "./viewModel";

const RECENT = 8;
type AuditEvent = Partial<components["schemas"]["LifecycleAuditEventDTO"]>;

export function ActivityLog(props: { view: StorageView; version: number }) {
  const events = signal<AuditEvent[] | null>(null);
  const failed = signal(false);
  const showAll = signal(false);
  const load = () => {
    failed.set(false);
    void api.GET("/api/v1/storage/audit", { params: { query: { limit: 100, offset: 0 } } }).then(
      ({ data }) => (data ? events.set(data.events ?? []) : failed.set(true)),
      () => failed.set(true),
    );
  };
  load();
  const names = () => {
    const byId = new Map<string, string>();
    for (const row of [...props.view.locations.flatMap((group) => group.repositories), ...props.view.unlinked])
      byId.set(row.id, row.role === "primary" ? t("productTerms.primaryRepository") : row.name);
    for (const group of props.view.locations) byId.set(group.id, locationName(group));
    return byId;
  };
  const nameOf = (event: AuditEvent) => (event.target_id && names().get(event.target_id)) || event.target_name || null;
  const shown = () => (showAll() ? events()! : events()!.slice(0, RECENT));
  const status = (): CollectionStatus => (failed() ? "error" : events() === null ? "loading" : events()!.length === 0 ? "empty" : "ready");
  return (
    <CollectionState status={status()} empty={<Text class="text-sm text-fg-muted">{t("storagePanel.audit.empty")}</Text>} error={{ message: t("storagePanel.audit.loadFailed"), onRetry: load }}>
      <View class="gap-3">
        <Group label={t("storagePanel.activity.label")} columns={[{ label: t("storagePanel.audit.time"), align: "right", width: 128 }]}>
          <Each of={shown()} key={(event, index) => event.event_id ?? `${event.occurred_at}-${index}`}>
            {(event) => (
              <Row
                sentence
                name={activitySentence(event().action ?? "", nameOf(event()))}
                description={event().actor_name ? t("storagePanel.activity.by", { name: event().actor_name! }) : undefined}
                cells={[<Timestamp value={event().occurred_at} />]}
                state={
                  event().result === "failed" ? (
                    <Badge tone="danger" variant="plain" icon="lucide/circle-alert">
                      {t("storagePanel.activity.failed")}
                    </Badge>
                  ) : event().result === "rejected" ? (
                    <Badge tone="warning" variant="plain" icon="lucide/triangle-alert">
                      {t("storagePanel.activity.refused")}
                    </Badge>
                  ) : undefined
                }
              />
            )}
          </Each>
        </Group>
        <If when={events()!.length > RECENT}>
          <View class="flex-row">
            <Button
              variant="ghost"
              size="sm"
              label={showAll() ? t("storagePanel.activity.showFewer") : tn("storagePanel.activity.showAll", events()!.length)}
              onPress={() => showAll.set(!showAll())}
            />
          </View>
        </If>
      </View>
    </CollectionState>
  );
}
