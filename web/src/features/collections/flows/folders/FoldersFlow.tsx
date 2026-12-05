import { useMemo, useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { Button, Count, IconButton, Skeleton } from "@lumilio/ui";
import { LedgerPage, PageHeader, Section } from "@/components/page";
import { Group, Row, type GroupColumn } from "@/components/ledger";
import { CollectionState, EmptyState } from "@/components/collection";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useBrowseScope } from "@/features/repositories";
import { useI18n } from "@/lib/i18n.tsx";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useFolders, type FolderSummary } from "../../api/useFolders";
import { ScopeSelect } from "../../components/ScopeSelect";
import { encodeFolderKey } from "../../model/folderKey";

const INDENT_PX = 20;

/** One folder row. Its subfolders load only when it is opened. */
function FolderNode({ folder, depth }: { folder: FolderSummary; depth: number }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const name = folder.display_name || folder.folder_path || "";
  const repositoryId = folder.repository_id ?? "";
  const folderPath = folder.folder_path ?? "";

  return (
    <>
      <Row
        to={`/collections/folders/${encodeFolderKey({ repositoryId, folderPath })}`}
        name={name}
        mono={folderPath}
        leading={
          <div className="flex items-center" style={{ paddingLeft: depth * INDENT_PX }}>
            <IconButton
              className="relative z-10"
              size="sm"
              variant="ghost"
              aria-expanded={open}
              label={
                open
                  ? t("collections.folders.hideSubfolders", {
                      name,
                      defaultValue: "Hide subfolders of {{name}}",
                    })
                  : t("collections.folders.showSubfolders", {
                      name,
                      defaultValue: "Show subfolders of {{name}}",
                    })
              }
              icon={open ? <ChevronDown /> : <ChevronRight />}
              onClick={() => setOpen((value) => !value)}
            />
          </div>
        }
        cells={[<Count key="count" value={folder.asset_count ?? 0} zeroMuted />]}
      />
      {open ? (
        <FolderBranch repositoryId={repositoryId} parentPath={folderPath} depth={depth + 1} />
      ) : null}
    </>
  );
}

/** The subfolders of one folder, as rows indented under it. */
function FolderBranch({
  repositoryId,
  parentPath,
  depth,
}: {
  repositoryId: string;
  parentPath: string;
  depth: number;
}) {
  const { t } = useI18n();
  const query = useFolders(repositoryId, parentPath);
  const folders = query.data?.folders ?? [];
  const indent = { paddingLeft: depth * INDENT_PX + 32 };

  if (query.isPending) {
    return (
      <Row
        name={
          <span style={indent} className="block">
            <Skeleton className="h-4 w-32" />
          </span>
        }
      />
    );
  }
  if (query.isError) {
    return (
      <Row
        name={
          <span style={indent} className="block font-normal text-danger">
            {localizeProblem(
              query.error,
              t,
              t("collections.folders.subfoldersError", "Subfolders could not be loaded."),
            )}
          </span>
        }
        action={
          <Button size="sm" onClick={() => void query.refetch()}>
            {t("common.retry", "Retry")}
          </Button>
        }
      />
    );
  }
  if (folders.length === 0) {
    return (
      <Row
        name={
          <span style={indent} className="block font-normal text-fg-muted">
            {t("collections.folders.noSubfolders", "No subfolders.")}
          </span>
        }
      />
    );
  }
  return (
    <>
      {folders.map((folder) => (
        <FolderNode
          key={`${folder.repository_id}:${folder.folder_path}`}
          folder={folder}
          depth={depth}
        />
      ))}
    </>
  );
}

/** Folders index: a Ledger of folder rows grouped by Repository. A folder opens as a Table. */
export default function Folders() {
  const { t } = useI18n();
  const { scopedRepositoryId } = useBrowseScope();
  const query = useFolders(scopedRepositoryId, "");
  const folders = query.data?.folders ?? [];

  useBreadcrumbs([{ label: t("collections.sections.folders", "Folders") }]);

  const groups = useMemo(() => {
    const map = new Map<
      string,
      { repositoryId: string; repositoryName: string; folders: FolderSummary[] }
    >();
    for (const folder of query.data?.folders ?? []) {
      const repositoryId = folder.repository_id ?? "";
      const existing = map.get(repositoryId);
      if (existing) {
        existing.folders.push(folder);
      } else {
        map.set(repositoryId, {
          repositoryId,
          repositoryName: folder.repository_name ?? repositoryId,
          folders: [folder],
        });
      }
    }
    return Array.from(map.values());
  }, [query.data]);

  const status = query.isPending
    ? "loading"
    : query.isError
      ? "error"
      : folders.length === 0
        ? "empty"
        : "ready";

  const columns = [
    { label: t("collections.folders.assetsColumn", "Assets"), align: "right", width: 96 },
  ] satisfies GroupColumn[];

  return (
    <LedgerPage
      header={
        <PageHeader
          title={t("collections.sections.folders", "Folders")}
          actions={<ScopeSelect />}
        />
      }
    >
      <CollectionState
        status={status}
        empty={
          <EmptyState
            icon="folders"
            title={t("collections.emptyFolders", "No folders yet")}
            sentence={t(
              "collections.folders.empty",
              "Uploads are filed by date, so folders appear when you add files to a Repository directly or scan an existing one.",
            )}
          />
        }
        error={{
          message: localizeProblem(
            query.error,
            t,
            t("collections.folders.loadError", "Folders could not be loaded."),
          ),
          onRetry: () => void query.refetch(),
        }}
      >
        {groups.map((group) => (
          <Section key={group.repositoryId} label={group.repositoryName}>
            <Group
              aria-label={group.repositoryName}
              nameLabel={t("collections.folders.nameColumn", "Folder")}
              columns={columns}
            >
              {group.folders.map((folder) => (
                <FolderNode
                  key={`${folder.repository_id}:${folder.folder_path}`}
                  folder={folder}
                  depth={0}
                />
              ))}
            </Group>
          </Section>
        ))}
      </CollectionState>
    </LedgerPage>
  );
}
