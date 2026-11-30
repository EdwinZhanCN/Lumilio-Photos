import { FolderPlus, FolderSearch, MoreHorizontal, Trash2 } from "lucide-react";
import type { ReactNode } from "react";
import { CapacityBar, Group, SpecStrip } from "@/components/ledger";
import { Badge, Icon, IconButton, Menu, MenuItem, MenuSeparator } from "@lumilio/ui";
import { localizeStorageActionBlockers } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n";
import { formatBytes } from "@/lib/utils/formatters";
import { getStorageEntityDisplayName } from "../../model/storageEntities";
import type { RepositoryCommand } from "./RepositoryRowActions";
import RepositoryRows, { useRepositoryColumns } from "./RepositoryRows";
import type { LocationFacts } from "./storageStatus";
import type { RepositoryRow, StorageLocationGroup } from "./storageViewModel";

type Props = {
  group: StorageLocationGroup;
  /** What the Server measured at this folder; unmeasured figures are dashes. */
  facts: LocationFacts;
  onCommand: (command: RepositoryCommand, row: RepositoryRow) => void;
  nativeHostAvailable: boolean;
  scanningIds: ReadonlySet<string>;
  onAddRepository: () => void;
  onRemoveLocation: () => void;
  /** The Location Reconnect entry needs a Desktop host to choose the folder. */
  onReconnectLocation?: () => void;
};

/** A menu entry the Server withheld: disabled, with its reason on a second line of the entry. */
function WithheldItem({
  icon,
  label,
  reason,
  danger,
}: {
  icon: ReactNode;
  label: string;
  reason: string;
  danger?: boolean;
}) {
  return (
    <MenuItem disabled danger={danger} icon={icon} className="h-auto! min-h-8 items-start py-1.5">
      <span className="flex flex-col">
        <span>{label}</span>
        <span className="max-w-60 whitespace-normal text-caption text-fg-subtle">{reason}</span>
      </span>
    </MenuItem>
  );
}

/**
 * One Storage Location: its name, folder, and capacity with its numbers in
 * fixed slots, then its Repositories as rows. The folder and capacity are what
 * the Server measured there; a figure it did not measure is a dash, never an
 * estimate. The Location's own commands live in its overflow menu, Remove last.
 */
export default function StorageLocationSection({
  group,
  facts,
  onCommand,
  nativeHostAvailable,
  scanningIds,
  onAddRepository,
  onRemoveLocation,
  onReconnectLocation,
}: Props) {
  const { t } = useI18n();
  const columns = useRepositoryColumns();
  const reconnectAllowed = group.actions.includes("reconnect");
  const reconnectBlock = group.unavailableActions.find((block) => block.action === "reconnect");
  const showReconnect = nativeHostAvailable && group.kind === "external" && onReconnectLocation;
  const displayName = getStorageEntityDisplayName(
    { entityType: "storage_location", kind: group.kind, rawName: group.name, path: "" },
    t,
  );
  const measured = facts.usedBytes !== null && facts.totalBytes !== null;
  const size = (bytes: number | null) => (bytes === null ? null : formatBytes(bytes, 1));

  const lead = (
    <div className="flex flex-col gap-3">
      <div className="flex items-start gap-3">
        <Icon name="storage-location" className="mt-0.5 shrink-0 text-fg-muted" />
        <div className="flex min-w-0 flex-1 flex-col">
          <div className="flex items-center gap-2">
            <h3 className="truncate text-body font-medium">{displayName}</h3>
            {group.kind === "external" ? (
              <Badge>{t("storagePanel.kind.external", "External")}</Badge>
            ) : null}
          </div>
          <span
            className="truncate font-mono text-mono text-fg-muted"
            title={facts.path ?? undefined}
          >
            {facts.path ?? <span className="text-fg-faint">—</span>}
          </span>
        </div>
        <Menu
          align="end"
          trigger={
            <IconButton
              label={t("storagePanel.locationActions", "Actions for {{name}}", {
                name: displayName,
              })}
              icon={<MoreHorizontal />}
              size="sm"
            />
          }
        >
          <MenuItem icon={<FolderPlus aria-hidden />} onSelect={onAddRepository}>
            {t("storagePanel.action.addRepository", "Add Repository")}
          </MenuItem>
          {showReconnect ? (
            reconnectAllowed ? (
              <MenuItem icon={<FolderSearch aria-hidden />} onSelect={onReconnectLocation}>
                {t("storagePanel.action.reconnectLocation", "Reconnect Storage Location")}
              </MenuItem>
            ) : (
              <WithheldItem
                icon={<FolderSearch aria-hidden />}
                label={t("storagePanel.action.reconnectLocation", "Reconnect Storage Location")}
                reason={localizeStorageActionBlockers(reconnectBlock?.blockers, t)}
              />
            )
          ) : null}
          <MenuSeparator />
          {group.canRemove ? (
            <MenuItem danger icon={<Trash2 aria-hidden />} onSelect={onRemoveLocation}>
              {t("storagePanel.action.removeLocation", "Remove Storage Location")}
            </MenuItem>
          ) : (
            <WithheldItem
              danger
              icon={<Trash2 aria-hidden />}
              label={t("storagePanel.action.removeLocation", "Remove Storage Location")}
              reason={t("storagePanel.removeBlocked", "Remove its Repositories first.")}
            />
          )}
        </Menu>
      </div>
      {measured ? (
        <CapacityBar
          used={facts.usedBytes ?? 0}
          total={facts.totalBytes ?? 0}
          aria-label={t("storagePanel.capacityBar", "Space used in {{name}}", {
            name: displayName,
          })}
        />
      ) : null}
      <SpecStrip
        items={[
          { label: t("storagePanel.capacity.used", "Used"), value: size(facts.usedBytes) },
          { label: t("storagePanel.capacity.free", "Free"), value: size(facts.freeBytes) },
          { label: t("storagePanel.capacity.total", "Total"), value: size(facts.totalBytes) },
        ]}
      />
    </div>
  );

  return (
    <Group
      aria-label={displayName}
      columns={columns}
      nameLabel={t("storagePanel.column.name", "Repository")}
      lead={lead}
    >
      {group.repositories.length === 0 ? (
        <div role="row" className="px-3.5 py-3 sm:col-span-full">
          <p role="cell" className="text-caption text-fg-muted">
            {t(
              "storagePanel.emptyLocationFacts",
              "Registered Storage Location with no Repositories. Detaching removes the registration only; nothing on disk is deleted.",
            )}
          </p>
        </div>
      ) : (
        <RepositoryRows
          rows={group.repositories}
          onCommand={onCommand}
          nativeHostAvailable={nativeHostAvailable}
          scanningIds={scanningIds}
        />
      )}
    </Group>
  );
}
