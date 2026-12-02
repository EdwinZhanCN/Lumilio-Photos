import { Link } from "react-router-dom";
import type { GroupColumn } from "@/components/ledger";
import { Row, Timestamp } from "@/components/ledger";
import { missingLabel, trashLabel } from "@/lib/assets/lifecycleCopy";
import { useI18n } from "@/lib/i18n";
import { useRepositoryLatestScan } from "../../api/useRepositoryLatestScan";
import { getStorageEntityDisplayName } from "../../model/storageEntities";
import RepositoryStateBadge from "./RepositoryStateBadge";
import {
  RepositoryMenuItems,
  RepositoryRowAction,
  type RepositoryCommand,
} from "./RepositoryRowActions";
import type { RepositoryRow } from "./storageViewModel";

/** The facts every Repository has, one column each, shared by every group of Repositories. */
export function useRepositoryColumns(): GroupColumn[] {
  const { t } = useI18n();
  return [
    { label: t("storagePanel.column.assets", "Assets"), align: "right", width: 64 },
    { label: t("storagePanel.column.lastScan", "Last scan"), width: 104 },
  ];
}

function LastScan({ repositoryId }: { repositoryId: string }) {
  const { t } = useI18n();
  const { at, isLoading } = useRepositoryLatestScan(repositoryId);
  if (isLoading) return <span className="text-fg-faint">—</span>;
  return <Timestamp value={at} absent={t("storagePanel.lastScan.never", "Never")} />;
}

type Props = {
  rows: RepositoryRow[];
  onCommand: (command: RepositoryCommand, row: RepositoryRow) => void;
  nativeHostAvailable: boolean;
  scanningIds: ReadonlySet<string>;
};

/**
 * Repository rows for one group. Missing and trash counts appear under the name
 * only while they are above zero, and each links to its view. The state is a
 * badge only when it is not normal; one contextual action sits on the right and
 * the rest are in the overflow menu.
 */
export default function RepositoryRows({
  rows,
  onCommand,
  nativeHostAvailable,
  scanningIds,
}: Props) {
  const { t } = useI18n();
  return (
    <>
      {rows.map((row) => {
        const displayName = getStorageEntityDisplayName(
          { entityType: "repository", role: row.role, rawName: row.name, path: "" },
          t,
        );
        const missing = row.missingCount ?? 0;
        const trashed = row.trashCount ?? 0;
        const props = {
          row,
          onCommand,
          nativeHostAvailable,
          isScanning: scanningIds.has(row.id),
        };
        return (
          <Row
            key={row.id}
            data-testid="repository-row"
            data-repository-id={row.id}
            icon="repository"
            name={displayName}
            description={
              missing > 0 || trashed > 0 ? (
                <span className="flex flex-wrap gap-x-3">
                  {missing > 0 ? (
                    <Link
                      to={`/storage/${row.id}/missing`}
                      className="relative text-accent-text hover:underline"
                    >
                      {missingLabel(t)}{" "}
                      <span className="tabular-nums">{missing.toLocaleString()}</span>
                    </Link>
                  ) : null}
                  {trashed > 0 ? (
                    <Link
                      to={`/storage/${row.id}/trash`}
                      className="relative text-accent-text hover:underline"
                    >
                      {trashLabel(t)}{" "}
                      <span className="tabular-nums">{trashed.toLocaleString()}</span>
                    </Link>
                  ) : null}
                </span>
              ) : undefined
            }
            cells={[
              <span
                key="assets"
                className={
                  row.assetCount === 0 ? "text-fg-faint tabular-nums" : "text-fg tabular-nums"
                }
              >
                {row.assetCount.toLocaleString()}
              </span>,
              <LastScan key="scan" repositoryId={row.id} />,
            ]}
            state={<RepositoryStateBadge state={row.state} />}
            action={<RepositoryRowAction {...props} />}
            menuLabel={t("storagePanel.actionsFor", "Actions for {{name}}", { name: row.name })}
            menu={<RepositoryMenuItems {...props} />}
          />
        );
      })}
    </>
  );
}
