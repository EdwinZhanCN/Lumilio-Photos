// web/'s Folders: a LedgerPage with one Section per Repository, its top
// folders as tree rows with their counts, a folder
// opening its assets (recursive) with its subfolders. Folders come from the
// files' paths: there is no folder entity, so a key packs the Repository and
// path. A row's chevron opens its subfolders in place (web/'s FolderNode),
// loaded only then.
import { computed, resource, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Count, Icon, IconButton, Skeleton } from "lumilio-ui";
import { Menu } from "lumilio-ui/overlays";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { Group, Row } from "../../../components/ledger";
import { CollectionState, EmptyState, type CollectionStatus } from "../../../components/collection";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { localizeAPIProblem } from "../../../lib/problem";
import { api, bounded } from "../../../lib/session";
import { onLibraryChange } from "../../../lib/libraryVersion";
import { browseRepositoryId, effectiveLanguage } from "../../../lib/preferences";
import { ScopeSelect } from "../../repositories";
import { AssetsPage } from "../../assets";
import { decodeFolderKey, encodeFolderKey } from "../model/keys";

export type Folder = { repository_id: string; repository_name: string; folder_path: string; display_name: string; asset_count: number; depth: number };

export async function listFolders(repositoryId?: string, path?: string, signal?: AbortSignal): Promise<Folder[]> {
  const { data, error } = await api.GET("/api/v1/assets/folders", { params: { query: { repository_id: repositoryId, path } }, signal: signal && bounded(signal) } as never);
  if (!data) throw error ?? new Error("folders failed");
  return ((data as { folders?: Folder[] }).folders ?? []) as Folder[];
}

const INDENT = 20;
const folderLink = (folder: Folder) => `/collections/folders/${encodeFolderKey({ repositoryId: folder.repository_id, folderPath: folder.folder_path })}`;

/** One folder row (web/'s FolderNode): a link to its wall; its chevron opens its subfolders in place, loaded only then. */
function FolderNode(props: { folder: Folder; depth: number; navigate: (path: string) => void }) {
  const open = signal(false);
  const name = () => props.folder.display_name || props.folder.folder_path || t("collections.folders.root");
  return (
    <>
      <Row
        name={name()}
        mono={props.folder.folder_path}
        onPress={() => props.navigate(folderLink(props.folder))}
        leading={
          <View class="flex-row items-center" style={{ paddingLeft: props.depth * INDENT }}>
            <IconButton
              size="sm"
              expanded={open()}
              label={open() ? t("collections.folders.hideSubfolders", { name: name() }) : t("collections.folders.showSubfolders", { name: name() })}
              icon={<Icon name={open() ? "lucide/chevron-down" : "lucide/chevron-right"} />}
              onPress={() => open.set(!open())}
            />
          </View>
        }
        cells={[<Count value={props.folder.asset_count ?? 0} zeroMuted />]}
      />
      <If when={open()}>
        <FolderBranch repositoryId={props.folder.repository_id} parentPath={props.folder.folder_path} depth={props.depth + 1} navigate={props.navigate} />
      </If>
    </>
  );
}

/** The subfolders of one folder, as rows indented under it (web/'s FolderBranch). */
function FolderBranch(props: { repositoryId: string; parentPath: string; depth: number; navigate: (path: string) => void }) {
  // Loads when the branch opens; closing it aborts the load.
  const folders = resource(({ signal }) => listFolders(props.repositoryId, props.parentPath, signal));
  onLibraryChange(folders.refetch);
  const failure = computed(() => (folders.state() === "errored" && !folders() ? localizeAPIProblem(folders.error(), t("collections.folders.subfoldersError")) : ""));
  // web/ indents a note past the chevron (28 px button + 4 px).
  const indent = () => <View style={{ width: props.depth * INDENT + 32 }} />;
  return (
    <>
      <If when={failure()}>
        <Row name={failure()} nameTone="danger" leading={indent()} action={<Button size="sm" label={t("common.retry")} onPress={folders.refetch} />} />
      </If>
      <If when={!failure() && !folders()}>
        <Row
          name=""
          leading={
            <View class="flex-row items-center">
              {indent()}
              <Skeleton width={128} height={16} />
            </View>
          }
        />
      </If>
      <If when={!failure() && folders()?.length === 0}>
        <Row name={t("collections.folders.noSubfolders")} nameTone="muted" leading={indent()} />
      </If>
      <Each of={folders() ?? []} key={(folder) => `${folder.repository_id}:${folder.folder_path}`}>
        {(folder) => <FolderNode folder={folder()} depth={props.depth} navigate={props.navigate} />}
      </Each>
    </>
  );
}

export function FoldersPage(props: { navigate: (path: string) => void }) {
  useBreadcrumbs(() => [{ label: t("collections.sections.folders") }]);
  // web/'s useFolders keys on the browse scope: a new scope loads again, and
  // aborts the load it replaces, so an older scope's folders never land over
  // the newer scope's.
  const folders = computed(async ({ signal }) => {
    const scope = browseRepositoryId() ?? undefined;
    return { scope, list: await listFolders(scope, undefined, signal) };
  });
  onLibraryChange(folders.refetch);
  // A new scope shows the loading state, never the previous scope's folders
  // (the resource keeps them while it loads again); the same scope read again
  // leaves them, also when that fails.
  const current = () => (folders()?.scope === (browseRepositoryId() ?? undefined) ? folders()?.list : undefined);
  const failure = computed(() => (folders.state() === "errored" && !current() ? localizeAPIProblem(folders.error(), t("collections.folders.loadError")) : ""));
  // Grouped by Repository, in the order the Server lists them.
  const groups = computed(() => {
    const map = new Map<string, { id: string; name: string; folders: Folder[] }>();
    for (const folder of current() ?? []) {
      const group = map.get(folder.repository_id) ?? { id: folder.repository_id, name: folder.repository_name || folder.repository_id, folders: [] };
      group.folders.push(folder);
      map.set(folder.repository_id, group);
    }
    return [...map.values()];
  });
  const status = (): CollectionStatus => (failure() ? "error" : !current() ? "loading" : current()!.length === 0 ? "empty" : "ready");
  return (
    <LedgerPage header={<PageHeader title={t("collections.sections.folders")} actions={<ScopeSelect />} />}>
      <CollectionState
        status={status()}
        empty={<EmptyState icon="folders" part="collections" title={t("collections.emptyFolders")} sentence={t("collections.folders.empty")} />}
        error={{ message: failure(), onRetry: folders.refetch }}
      >
        <Each of={groups()} key={(group) => group.id}>
          {(group) => (
            <Section label={group().name}>
              <Group label={group().name} nameLabel={t("collections.folders.nameColumn")} columns={[{ label: t("collections.folders.assetsColumn"), align: "right", width: 96 }]}>
                <Each of={group().folders} key={(folder) => `${folder.repository_id}:${folder.folder_path}`}>
                  {(folder) => <FolderNode folder={folder()} depth={0} navigate={props.navigate} />}
                </Each>
              </Group>
            </Section>
          )}
        </Each>
      </CollectionState>
    </LedgerPage>
  );
}

type FolderSummary = { display_name?: string; repository_name?: string; asset_count?: number; date_start?: string; date_end?: string };

/** web/'s formatDateRange: "Mar 2024 – Jun 2025", one month alone when both ends agree. */
function formatDateRange(start?: string, end?: string): string {
  if (!start && !end) return "";
  const format = (value: string) => new Intl.DateTimeFormat(effectiveLanguage(), { year: "numeric", month: "short" }).format(new Date(value));
  if (start && end) {
    const from = format(start);
    const to = format(end);
    return from === to ? from : `${from} – ${to}`;
  }
  return format(start ?? end ?? "");
}

/**
 * web/'s folder page (FolderDetailsFlow): its assets (recursive) under a
 * PageHeader with the Repository's name above the folder's, its count and
 * dates, and a Subfolders menu when it has any. The trail names every folder
 * of its path, each a link but the last.
 */
export function FolderPage(props: { folderKey: string; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const identity = decodeFolderKey(props.folderKey);
  const segments = identity && identity.folderPath !== "" ? identity.folderPath.split("/").map((label, index, parts) => ({ label, folderPath: parts.slice(0, index + 1).join("/") })) : [];
  useBreadcrumbs(() =>
    identity
      ? [
          { label: t("collections.sections.folders"), to: "/collections/folders" },
          ...segments.map((segment, index) => ({
            label: segment.label,
            to: index === segments.length - 1 ? undefined : `/collections/folders/${encodeFolderKey({ repositoryId: identity.repositoryId, folderPath: segment.folderPath })}`,
          })),
        ]
      : [],
  );
  if (!identity) return <Text class="text-sm text-fg-muted">{t("notFound.title")}</Text>;
  const children = signal<Folder[]>([]);
  const summary = signal<FolderSummary | null>(null);
  void listFolders(identity.repositoryId, identity.folderPath).then(
    (list) => children.set(list.filter((f) => f.folder_path !== identity.folderPath)),
    () => null,
  );
  void api.GET("/api/v1/assets/folders/summary", { params: { query: { repository_id: identity.repositoryId, path: identity.folderPath } } } as never).then(
    ({ data }) => summary.set((data as FolderSummary | undefined) ?? null),
    () => null,
  );
  const title = () => summary()?.display_name || identity.folderPath || t("collections.folders.root");
  const childKey = (child: Folder) => encodeFolderKey({ repositoryId: child.repository_id || identity.repositoryId, folderPath: child.folder_path });
  return (
    <AssetsPage
      path={props.path}
      assetId={props.assetId}
      navigate={props.navigate}
      constraint={{ base: `/collections/folders/${props.folderKey}`, filter: { repository_id: identity.repositoryId, folder_path: identity.folderPath, folder_recursive: true } }}
      header={() => (
        <PageHeader
          eyebrow={summary()?.repository_name || undefined}
          named
          title={title()}
          count={summary()?.asset_count}
          facts={formatDateRange(summary()?.date_start, summary()?.date_end) || undefined}
          actions={
            children().length > 0 ? (
              <Menu
                trigger={<Button size="sm" trailingIcon="lucide/chevron-down" label={t("collections.folders.subfolders")} onPress={() => undefined} />}
                items={children().map((child) => ({ id: childKey(child), label: child.display_name || child.folder_path }))}
                onSelect={(key) => props.navigate(`/collections/folders/${key}`)}
              />
            ) : undefined
          }
        />
      )}
    />
  );
}
