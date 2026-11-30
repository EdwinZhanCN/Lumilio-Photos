import { CircleAlert, TriangleAlert } from "lucide-react";
import { useMemo, useState } from "react";
import { Group, Row, Timestamp } from "@/components/ledger";
import { CollectionState } from "@/components/collection";
import { Badge, Button } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { useLifecycleAudit } from "../../api/useStorageDiagnostics";
import { getStorageEntityDisplayName } from "../../model/storageEntities";
import { activitySentence } from "./activityCopy";
import type { StorageView } from "./storageViewModel";

/** How many entries are shown before the person asks for the rest. */
const RECENT = 8;

/**
 * The durable administrative storage audit trail, written as sentences. The
 * object's name is resolved from the storage view while it is still registered;
 * the Server names neither the actor nor the object in an event, so the
 * sentence is written without them when they cannot be resolved.
 */
export default function ActivityLog({ view }: { view: StorageView }) {
  const { t } = useI18n();
  const audit = useLifecycleAudit(true);
  const [showAll, setShowAll] = useState(false);
  const events = useMemo(() => audit.data?.events ?? [], [audit.data?.events]);

  const names = useMemo(() => {
    const byId = new Map<string, string>();
    const repositories = [
      ...view.locations.flatMap((group) => group.repositories),
      ...view.unlinked,
    ];
    for (const row of repositories) {
      byId.set(
        row.id,
        getStorageEntityDisplayName(
          { entityType: "repository", role: row.role, rawName: row.name, path: "" },
          t,
        ),
      );
    }
    for (const group of view.locations) {
      byId.set(
        group.id,
        getStorageEntityDisplayName(
          { entityType: "storage_location", kind: group.kind, rawName: group.name, path: "" },
          t,
        ),
      );
    }
    return byId;
  }, [t, view.locations, view.unlinked]);

  const shown = showAll ? events : events.slice(0, RECENT);
  const status = audit.isLoading
    ? "loading"
    : audit.isError
      ? "error"
      : events.length === 0
        ? "empty"
        : "ready";

  return (
    <CollectionState
      status={status}
      empty={
        <p className="text-body text-fg-muted">
          {t("storagePanel.audit.empty", "No lifecycle actions have been recorded yet.")}
        </p>
      }
      error={{
        message: t("storagePanel.audit.loadFailed", "Lifecycle history could not be loaded."),
        onRetry: () => void audit.refetch(),
      }}
    >
      <div className="flex flex-col gap-3">
        <Group
          aria-label={t("storagePanel.activity.label", "Activity")}
          columns={[{ label: t("storagePanel.audit.time", "When"), align: "right", width: 128 }]}
        >
          {shown.map((event, index) => {
            const name = event.target_id ? (names.get(event.target_id) ?? null) : null;
            const result = event.result;
            const state =
              result === "failed" ? (
                <Badge tone="danger" variant="plain" icon={<CircleAlert aria-hidden />}>
                  {t("storagePanel.activity.failed", "Failed")}
                </Badge>
              ) : result === "rejected" ? (
                <Badge tone="warning" variant="plain" icon={<TriangleAlert aria-hidden />}>
                  {t("storagePanel.activity.refused", "Refused")}
                </Badge>
              ) : undefined;
            return (
              <Row
                key={event.event_id ?? `${event.occurred_at}-${index}`}
                name={
                  <span className="block whitespace-normal">
                    {activitySentence(t, event.action ?? "", name)}
                  </span>
                }
                cells={[<Timestamp key="when" value={event.occurred_at} />]}
                state={state}
              />
            );
          })}
        </Group>
        {events.length > RECENT ? (
          <Button
            variant="ghost"
            size="sm"
            className="self-start"
            onClick={() => setShowAll((current) => !current)}
          >
            {showAll
              ? t("storagePanel.activity.showFewer", "Show fewer")
              : t("storagePanel.activity.showAll", "Show all {{count}}", { count: events.length })}
          </Button>
        ) : null}
      </div>
    </CollectionState>
  );
}
