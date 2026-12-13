import { useMemo } from "react";
import { Link, Navigate, useParams } from "react-router-dom";
import { ChevronDown } from "lucide-react";
import { Button, Menu, MenuItem } from "@lumilio/ui";
import { PageHeader, TablePage } from "@/components/page";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { AssetBrowser, AssetBrowserScope, type AssetBrowseConstraint } from "@/features/assets";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useI18n } from "@/lib/i18n";
import { useFolders, useFolderSummary } from "../../api/useFolders";
import { decodeFolderKey, encodeFolderKey } from "../../model/folderKey";
import { formatDateRange } from "../../model/formatDateRange";

export default function FolderDetails() {
  const { folderKey } = useParams<{ folderKey: string }>();
  const { t } = useI18n();
  const identity = useMemo(() => decodeFolderKey(folderKey), [folderKey]);

  const summaryQuery = useFolderSummary(identity?.repositoryId, identity?.folderPath ?? "");
  const childrenQuery = useFolders(identity?.repositoryId, identity?.folderPath ?? "");
  const summary = summaryQuery.data;
  const children = childrenQuery.data?.folders ?? [];

  const constraint: AssetBrowseConstraint = useMemo(
    () => ({
      repository_id: identity?.repositoryId,
      folder_path: identity?.folderPath ?? "",
      folder_recursive: true,
    }),
    [identity?.repositoryId, identity?.folderPath],
  );

  const pathSegments = useMemo(() => {
    if (!identity || identity.folderPath === "") return [];
    const parts = identity.folderPath.split("/");
    return parts.map((part, index) => ({
      label: part,
      folderPath: parts.slice(0, index + 1).join("/"),
    }));
  }, [identity]);

  useBreadcrumbs(
    identity
      ? [
          { label: t("collections.sections.folders", "Folders"), to: "/collections/folders" },
          ...pathSegments.map((segment, index) => ({
            label: segment.label,
            to:
              index === pathSegments.length - 1
                ? undefined
                : `/collections/folders/${encodeFolderKey({
                    repositoryId: identity.repositoryId,
                    folderPath: segment.folderPath,
                  })}`,
          })),
        ]
      : [],
  );

  if (!identity) {
    return <Navigate to="/collections/folders" replace />;
  }

  const basePath = `/collections/folders/${folderKey}`;
  const title =
    summary?.display_name || identity.folderPath || t("collections.folders.root", "Root");
  const dateRangeLabel = formatDateRange(summary?.date_start, summary?.date_end);

  const header = (
    <PageHeader
      eyebrow={summary?.repository_name}
      title={title}
      count={summary?.asset_count}
      facts={dateRangeLabel || undefined}
      actions={
        children.length > 0 ? (
          <Menu
            align="end"
            trigger={
              <Button size="sm" trailingIcon={<ChevronDown />}>
                {t("collections.folders.subfolders", "Subfolders")}
              </Button>
            }
          >
            {children.map((child) => (
              <MenuItem
                key={child.folder_path}
                render={
                  <Link
                    to={`/collections/folders/${encodeFolderKey({
                      repositoryId: child.repository_id ?? identity.repositoryId,
                      folderPath: child.folder_path ?? "",
                    })}`}
                  />
                }
              >
                <span className="truncate">{child.display_name}</span>
                <span className="ml-auto text-fg-muted">
                  {(child.asset_count ?? 0).toLocaleString()}
                </span>
              </MenuItem>
            ))}
          </Menu>
        ) : undefined
      }
    />
  );

  return (
    <TablePage header={header} scroll="content">
      <AssetBrowserScope scopeId={`collections:folders:${folderKey}`} basePath={basePath}>
        <WorkerProvider>
          <AssetBrowser
            embedded
            includeAudio
            constraint={constraint}
            viewKey={`folder:${identity.repositoryId}:${identity.folderPath}`}
          />
        </WorkerProvider>
      </AssetBrowserScope>
    </TablePage>
  );
}
