// web/'s Folders: each Repository's top folders with their counts, a folder
// opening its assets (recursive) with its subfolders. Folders come from the
// files' paths: there is no folder entity, so a key packs the Repository and
// path. A row's chevron opens its subfolders in place (web/'s FolderNode),
// loaded only then.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import type { JSX } from "nsh/jsx-runtime";
import { Alert, Button, Empty, Heading, Icon, Spinner } from "lumilio-ui";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { AssetsPage } from "../../assets";
import { decodeFolderKey, encodeFolderKey } from "../model/keys";

export type Folder = { repository_id: string; repository_name: string; folder_path: string; display_name: string; asset_count: number; depth: number };

export async function listFolders(repositoryId?: string, path?: string): Promise<Folder[]> {
  const { data, error } = await api.GET("/api/v1/assets/folders", { params: { query: { repository_id: repositoryId, path } } } as never);
  if (!data) throw error ?? new Error("folders failed");
  return ((data as { folders?: Folder[] }).folders ?? []) as Folder[];
}

const INDENT = 20;
const folderLink = (folder: Folder) => `/collections/folders/${encodeFolderKey({ repositoryId: folder.repository_id, folderPath: folder.folder_path })}`;

/** One folder row (web/'s FolderNode); its subfolders load only when it is opened. */
function FolderNode(props: { folder: Folder; depth: number; navigate: (path: string) => void }) {
  const open = signal(false);
  const name = props.folder.display_name || props.folder.folder_path || t("collections.folders.root");
  return (
    <View>
      <View role="row" class="flex-row items-center gap-4 border-t border-border px-3.5 py-2">
        <View role="cell" class="min-w-0 flex-1 flex-row items-center gap-1" style={{ paddingLeft: props.depth * INDENT }}>
          <View
            role="button"
            accessibilityLabel={open() ? t("collections.folders.hideSubfolders", { name }) : t("collections.folders.showSubfolders", { name })}
            accessibilityState={{ expanded: open() }}
            onPress={() => open.set(!open())}
            class="size-6 items-center justify-center rounded-sm"
          >
            <Icon name={open() ? "lucide/chevron-down" : "lucide/chevron-right"} size={14} />
          </View>
          <View role="link" accessibilityLabel={name} onPress={() => props.navigate(folderLink(props.folder))} class="min-w-0 flex-1">
            <Text class="text-sm font-medium text-fg">{name}</Text>
          </View>
        </View>
        <View role="cell" class="w-24 items-end">
          <Text class={props.folder.asset_count ? "text-sm text-fg" : "text-sm text-fg-subtle"}>{String(props.folder.asset_count ?? 0)}</Text>
        </View>
      </View>
      {open() ? <FolderBranch repositoryId={props.folder.repository_id} parentPath={props.folder.folder_path} depth={props.depth + 1} navigate={props.navigate} /> : null}
    </View>
  );
}

/** The subfolders of one folder, as rows indented under it (web/'s FolderBranch). */
function FolderBranch(props: { repositoryId: string; parentPath: string; depth: number; navigate: (path: string) => void }) {
  const folders = signal<Folder[] | null>(null);
  const failed = signal(false);
  const load = () => {
    failed.set(false);
    folders.set(null);
    void listFolders(props.repositoryId, props.parentPath).then(folders.set, () => failed.set(true));
  };
  load();
  const note = (children: JSX.Element) => (
    <View role="row" class="flex-row items-center gap-4 border-t border-border px-3.5 py-2">
      <View role="cell" class="min-w-0 flex-1 flex-row items-center gap-2" style={{ paddingLeft: props.depth * INDENT + 28 }}>{children}</View>
    </View>
  );
  return (
    <View>
      {failed()
        ? note(
            <>
              <Text class="flex-1 text-sm text-danger">{t("collections.folders.subfoldersError")}</Text>
              <Button size="sm" label={t("common.retry")} onPress={load} />
            </>,
          )
        : folders() === null
          ? note(<Spinner label={t("common.loading")} />)
          : folders()!.length === 0
            ? note(<Text class="text-sm text-fg-muted">{t("collections.folders.noSubfolders")}</Text>)
            : folders()!.map((folder) => <FolderNode folder={folder} depth={props.depth} navigate={props.navigate} />)}
    </View>
  );
}

function FolderRows(props: { folders: Folder[]; navigate: (path: string) => void }) {
  return (
    <View role="table" accessibilityLabel={t("collections.sections.folders")} class="overflow-hidden rounded-lg border border-border">
      <View role="row" class="flex-row items-center gap-4 bg-bg-sunken px-3.5 py-2">
        <View role="columnheader" class="min-w-0 flex-1"><Text class="text-xs text-fg-subtle">{t("collections.folders.nameColumn")}</Text></View>
        <View role="columnheader" class="w-24 items-end"><Text class="text-xs text-fg-subtle">{t("collections.folders.assetsColumn")}</Text></View>
      </View>
      {props.folders.map((folder) => (
        <FolderNode folder={folder} depth={0} navigate={props.navigate} />
      ))}
    </View>
  );
}

export function FoldersPage(props: { navigate: (path: string) => void }) {
  const folders = signal<Folder[] | null>(null);
  const failure = signal("");
  const load = () => void listFolders().then((list) => folders.set(list), (error) => failure.set(localizeAPIProblem(error, t("collections.folders.loadError"))));
  load();
  // Grouped by Repository, in the order the Server lists them.
  const groups = () => {
    const map = new Map<string, { name: string; folders: Folder[] }>();
    for (const folder of folders() ?? []) {
      const group = map.get(folder.repository_id) ?? { name: folder.repository_name || folder.repository_id, folders: [] };
      group.folders.push(folder);
      map.set(folder.repository_id, group);
    }
    return [...map.values()];
  };
  return (
    <View class="flex-1 gap-4">
      <Heading level={1}>{t("collections.sections.folders")}</Heading>
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>{failure()}</Alert>
      ) : folders() === null ? (
        <Spinner label={t("common.loading")} />
      ) : folders()!.length === 0 ? (
        <Empty icon="folders" title={t("collections.sections.folders")} description={t("collections.folders.empty")} />
      ) : (
        <View class="gap-6">
          {groups().map((group) => (
            <View class="gap-2">
              <Heading level={2}>{group.name}</Heading>
              <FolderRows folders={group.folders} navigate={props.navigate} />
            </View>
          ))}
        </View>
      )}
    </View>
  );
}

export function FolderPage(props: { folderKey: string; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const identity = decodeFolderKey(props.folderKey);
  const children = signal<Folder[]>([]);
  if (!identity) return <Text class="text-sm text-fg-muted">{t("notFound.title")}</Text>;
  void listFolders(identity.repositoryId, identity.folderPath).then((list) => children.set(list.filter((f) => f.folder_path !== identity.folderPath)), () => null);
  const name = identity.folderPath.split("/").filter(Boolean).pop() || t("collections.folders.root");
  return (
    <View class="flex-1 gap-3">
      {children().length > 0 ? (
        <View class="gap-1.5">
          <Text class="text-xs font-medium text-fg-muted">{t("collections.folders.subfolders")}</Text>
          <View class="flex-row flex-wrap gap-2">
            {children().map((child) => (
              <Button
                size="sm"
                variant="secondary"
                leadingIcon="folders"
                label={child.display_name || child.folder_path}
                onPress={() => props.navigate(`/collections/folders/${encodeFolderKey({ repositoryId: child.repository_id || identity.repositoryId, folderPath: child.folder_path })}`)}
              />
            ))}
          </View>
        </View>
      ) : null}
      <AssetsPage
        path={props.path}
        assetId={props.assetId}
        navigate={props.navigate}
        constraint={{ base: `/collections/folders/${props.folderKey}`, filter: { repository_id: identity.repositoryId, folder_path: identity.folderPath, folder_recursive: true } }}
        header={<Heading level={1}>{name}</Heading>}
      />
    </View>
  );
}
