// The Storage page (web/'s StoragePanelFlow): a status Ledger. web/'s status
// sentence (only facts the view and diagnostics carry; free space only when
// every reachable Location was measured, shared storage counted once) and its
// Attention group, each row with its one action; then one Group per Storage
// Location (web/'s StorageLocationSection: its folder, capacity bar and spec
// strip, its menu, then its Repositories), the Repositories without a Storage
// Location, and the Activity (web/'s ActivityLog). A Repository row is web/'s
// RepositoryRows: assets and last scan in fixed columns, a state badge only
// when it is not normal, one visible action (web/'s RepositoryRowAction) and
// the rest in its menu (web/'s RepositoryMenuItems). Remove missing items and
// Empty trash act on the whole Repository after a confirmation that keeps its
// error inside. Adding a Storage Location, opening a Repository in one that is
// not the default and Reconnect need a folder on the Server's computer: they are here
// only while its desktop app can ask for one.
import { computed, resource, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Badge, Button, Count, Icon, IconButton, Link, type BadgeTone, type IconName } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import { ConfirmDialog, Menu, type MenuEntry } from "lumilio-ui/overlays";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { CollectionState, EmptyState, type CollectionStatus } from "../../../components/collection";
import { AttentionGroup, CapacityBar, DefinitionList, formatRelativeTime, Group, Row, SpecStrip, StatusSentence, Timestamp, type GroupColumn } from "../../../components/ledger";
import { effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { toast } from "../../../lib/toast";
import { AddRepositoryWizard, locationName } from "./AddRepositoryWizard";
import { RemoveRepositoryDialog, RenameRepositoryDialog } from "./RepositoryDialogs";
import { CandidatesDialog } from "./CandidatesDialog";
import { RecoveryDialog } from "./RecoveryDialog";
import { ScanHistoryDialog } from "./ScanHistoryDialog";
import { NativeTaskDialog } from "./NativeTaskDialog";
import { canChooseFolders, type NativeRequest } from "./native";
import { DetailsDialog } from "./DetailsDialog";
import { ActivityLog } from "./ActivityLog";
import {
  removeStorageLocation,
  cancelScan,
  detectDuplicates,
  detectStacks,
  emptyRepositoryTrash,
  latestScanAt,
  loadStorageView,
  rebuildEvents,
  rebuildLocations,
  rebuildPeople,
  removeRepositoryMissing,
  scanRepository,
} from "./api";
import { downloadAuthenticated } from "../../../platform/download";
import { tn } from "../../../lib/i18n";
import { storageActionLabel, storageStateLabel } from "./stateCopy";
import { locationFactsFrom, summarizeStorage, type LocationFacts, type StorageDiagnostic } from "./storageStatus";
import { repositoryAttentionCopy } from "./attentionCopy";
import { formatBytes } from "../../../lib/format";
import { api, session } from "../../../lib/session";
import { EMPTY_STORAGE_VIEW, type RepositoryRow, type RepositoryState, type StorageLocationGroup, type StorageView } from "./viewModel";

function LastScan(props: { repositoryId: string; version: number }) {
  // Again whenever the page refreshes its facts (a scan, a reload); the
  // previous time stays while it reloads, as web/'s query does.
  const at = resource(
    () => `${props.repositoryId}:${props.version}`,
    () => latestScanAt(props.repositoryId).catch(() => null),
  );
  return (
    <If when={at.state() !== "pending" && at.state() !== "unresolved"} else={<Text class="text-sm text-fg-faint">—</Text>}>
      <Timestamp value={at()} absent={t("storagePanel.lastScan.never")} />
    </If>
  );
}

type Command =
  | "scan"
  | "cancelScan"
  | "history"
  | "details"
  | "reviewMissing"
  | "removeMissing"
  | "emptyTrash"
  | "detectStacks"
  | "detectDuplicates"
  | "rebuildLocations"
  | "cloudSources"
  | "rename"
  | "remove"
  | "recovery"
  | "reconnect";

/** web/'s RepositoryMenuItems: Rename and Remove only when the Server lists them; the destructive entry last. */
function repositoryMenu(row: RepositoryRow, native: boolean): MenuEntry[] {
  return [
    row.state === "scanning"
      ? { id: "cancelScan", label: t("storagePanel.action.cancelVerification"), icon: "lucide/circle-x" }
      : { id: "scan", label: t("storagePanel.action.scan"), icon: "lucide/scan-search" },
    { id: "history", label: t("storagePanel.action.verificationHistory"), icon: "lucide/history" },
    { id: "details", label: t("storagePanel.action.details"), icon: "lucide/info" },
    { id: "removeMissing", label: t("assets.lifecycle.removeMissing"), icon: "lucide/trash-2", separatorBefore: true },
    { id: "emptyTrash", label: t("assets.lifecycle.emptyTrash"), icon: "lucide/trash-2" },
    { id: "detectStacks", label: t("storagePanel.action.stacks"), icon: "lucide/layers" },
    { id: "detectDuplicates", label: t("storagePanel.action.detectDuplicates"), icon: "lucide/copy" },
    { id: "rebuildLocations", label: t("storagePanel.action.rebuild"), icon: "lucide/map-pin" },
    { id: "recovery", label: t("storagePanel.action.recovery"), icon: "lucide/archive" },
    ...(native && row.actions.includes("reconnect") ? [{ id: "reconnect", label: t("storagePanel.action.reconnect"), icon: "lucide/unplug" as const }] : []),
    ...(row.actions.includes("rename") ? [{ id: "rename", label: t("storagePanel.action.rename"), icon: "lucide/pencil" as const, separatorBefore: true }] : []),
    { id: "cloudSources", label: t("storagePanel.action.cloudSources"), icon: "lucide/cloud", separatorBefore: !row.actions.includes("rename") },
    ...(row.actions.includes("detach") ? [{ id: "remove", label: t("storagePanel.action.remove"), icon: "lucide/trash-2" as const, destructive: true, separatorBefore: true }] : []),
  ];
}

/**
 * A secondary `sm` button that goes somewhere (web/'s `<Button render={<Link>}>`):
 * the link role, with the button's outline, hover, pressed and focus states.
 */
function LinkButton(props: { label: string; onPress: () => void }) {
  return (
    <Link
      label={props.label}
      onPress={props.onPress}
      feedback="none"
      class={`h-7 flex-row items-center justify-center rounded-md border border-border-strong px-2.5 ${motion.colors} hover:bg-hover active:bg-active`}
    >
      <Text class="text-sm font-medium text-fg">{props.label}</Text>
    </Link>
  );
}

/** web/'s RepositoryRowAction: Cancel scan while scanning, Reconnect when its folder is gone, Review missing when files are missing, else Scan. */
function repositoryAction(row: RepositoryRow, scanning: boolean, native: boolean, onCommand: (command: Command, row: RepositoryRow) => void) {
  if (row.state === "scanning") return <Button size="sm" label={t("storagePanel.action.cancelVerification")} onPress={() => onCommand("cancelScan", row)} />;
  if (native && row.actions.includes("reconnect")) return <Button size="sm" label={t("storagePanel.action.reconnect")} onPress={() => onCommand("reconnect", row)} />;
  if ((row.missingCount ?? 0) > 0) return <LinkButton label={t("storagePanel.action.reviewMissing")} onPress={() => onCommand("reviewMissing", row)} />;
  if (row.actions.includes("verify")) return <Button size="sm" label={storageActionLabel("verify")} pending={scanning} onPress={() => onCommand("scan", row)} />;
  return null;
}

/** web/'s RepositoryStateBadge: one look per state; a healthy Repository has none. */
const STATE_LOOKS: Record<Exclude<RepositoryState, "available">, { tone: BadgeTone; icon: IconName }> = {
  scanning: { tone: "accent", icon: "lucide/scan-search" },
  importing: { tone: "accent", icon: "lucide/download" },
  maintenance: { tone: "neutral", icon: "lucide/wrench" },
  paused: { tone: "neutral", icon: "lucide/pause" },
  low_space: { tone: "warning", icon: "lucide/triangle-alert" },
  read_only: { tone: "warning", icon: "lucide/lock" },
  offline: { tone: "warning", icon: "lucide/unplug" },
  recovery_required: { tone: "warning", icon: "lucide/triangle-alert" },
  identity_error: { tone: "danger", icon: "lucide/circle-alert" },
};

function stateBadge(state: RepositoryState) {
  if (state === "available") return null;
  const look = STATE_LOOKS[state];
  return (
    <Badge tone={look.tone} variant="plain" icon={look.icon}>
      {storageStateLabel(state)}
    </Badge>
  );
}

/** The facts every Repository has, one column each (web/'s useRepositoryColumns). */
const repositoryColumns = (): GroupColumn[] => [
  { label: t("storagePanel.column.assets"), align: "right", width: 64 },
  { label: t("storagePanel.column.lastScan"), width: 104 },
];
const repositoryName = (row: RepositoryRow) => (row.role === "primary" ? t("productTerms.primaryRepository") : row.name);

/** web/'s RepositoryRows: the Repositories of one group. */
function RepositoryRows(props: { rows: RepositoryRow[]; version: number; scanning: ReadonlySet<string>; native: boolean; onCommand: (command: Command, row: RepositoryRow) => void }) {
  return (
    <Each of={props.rows} key={(row) => row.id}>
      {(row) => (
        <Row
          testID={`repository-row-${row().id}`}
          icon="repository"
          name={repositoryName(row())}
          cells={[<Count value={row().assetCount} zeroMuted />, <LastScan repositoryId={row().id} version={props.version} />]}
          state={stateBadge(row().state)}
          action={repositoryAction(row(), props.scanning.has(row().id), props.native, props.onCommand)}
          menu={repositoryMenu(row(), props.native)}
          menuLabel={t("storagePanel.actionsFor", { name: row().name })}
          onMenuSelect={(id) => props.onCommand(id as Command, row())}
        />
      )}
    </Each>
  );
}

/** web/'s StorageLocationSection: a Group whose lead is the location (name, kind, folder, capacity, its menu) over its Repositories. */
function LocationGroup(props: {
  group: StorageLocationGroup;
  facts: LocationFacts;
  version: number;
  scanning: ReadonlySet<string>;
  native: boolean;
  onCommand: (command: Command, row: RepositoryRow) => void;
  onAddRepository: () => void;
  onReconnect: () => void;
  onRemove: () => void;
}) {
  const name = () => locationName(props.group);
  const size = (bytes: number | null) => (bytes === null ? null : formatBytes(bytes, 1));
  const measured = () => props.facts.usedBytes !== null && props.facts.totalBytes !== null;
  const lead = () => (
    <View class="gap-3">
      <View class="flex-row items-start gap-3">
        <View class="pt-0.5 text-fg-muted">
          <Icon name="storage-location" size={16} />
        </View>
        <View class="min-w-0 flex-1">
          <View class="min-w-0 flex-row items-center gap-2">
            <Text role="header" accessibilityLevel={3} class="min-w-0 shrink truncate text-sm font-medium text-fg">
              {name()}
            </Text>
            <If when={props.group.kind === "external"}>
              <Badge>{t("storagePanel.kind.external")}</Badge>
            </If>
          </View>
          <Text class={`truncate font-mono text-xs ${props.facts.path ? "text-fg-muted" : "text-fg-faint"}`}>{props.facts.path ?? "—"}</Text>
        </View>
        <Menu
          trigger={<IconButton size="sm" label={t("storagePanel.locationActions", { name: name() })} icon={<Icon name="lucide/ellipsis" />} onPress={() => undefined} />}
          items={[
            { id: "add", label: t("storagePanel.action.addRepository"), icon: "lucide/folder-plus" },
            ...(props.native && props.group.actions.includes("reconnect") ? [{ id: "reconnect", label: t("storagePanel.action.reconnectLocation"), icon: "lucide/unplug" as const }] : []),
            // Withheld while it holds Repositories (web/ adds the reason under the entry).
            { id: "remove", label: t("storagePanel.action.removeLocation"), icon: "lucide/trash-2", destructive: true, separatorBefore: true, disabled: !props.group.canRemove },
          ]}
          onSelect={(id) => (id === "add" ? props.onAddRepository() : id === "reconnect" ? props.onReconnect() : props.onRemove())}
        />
      </View>
      <If when={measured()}>
        <CapacityBar label={t("storagePanel.capacityBar", { name: name() })} used={props.facts.usedBytes ?? 0} total={props.facts.totalBytes ?? 0} />
      </If>
      <SpecStrip
        items={[
          { label: t("storagePanel.capacity.used"), value: size(props.facts.usedBytes) },
          { label: t("storagePanel.capacity.free"), value: size(props.facts.freeBytes) },
          { label: t("storagePanel.capacity.total"), value: size(props.facts.totalBytes) },
        ]}
      />
    </View>
  );
  return (
    <Group label={name()} lead={lead()} nameLabel={t("storagePanel.column.name")} columns={repositoryColumns()}>
      <If
        when={props.group.repositories.length > 0}
        else={
          <View class="px-3.5 py-3">
            <Text class="text-xs text-fg-muted">{t("storagePanel.emptyLocationFacts")}</Text>
          </View>
        }
      >
        <RepositoryRows rows={props.group.repositories} version={props.version} scanning={props.scanning} native={props.native} onCommand={props.onCommand} />
      </If>
    </Group>
  );
}

/** web/'s RemoveStorageLocationModal: the registration only; the folder, its marker and every file stay. */
function RemoveLocationDialog(props: { group: StorageLocationGroup; facts: LocationFacts; onClose: () => void; onDone: () => void }) {
  const failure = signal("");
  const name = locationName(props.group);
  async function remove() {
    failure.set("");
    try {
      await removeStorageLocation(props.group.id);
      toast(t("manage.repositories.storageLocationRemoved"), { tone: "success" });
      props.onDone();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("manage.repositories.storageLocationRemoveFailed")));
      throw error;
    }
  }
  return (
    <ConfirmDialog
      open
      destructive
      title={t("manage.repositories.storageLocationRemoveTitle", { name })}
      description={t("manage.repositories.storageLocationRemoveConfirmation")}
      confirmLabel={t("manage.repositories.storageLocationRemove", { name })}
      cancelLabel={t("common.cancel")}
      confirmDisabled={!props.group.canRemove}
      error={failure() || undefined}
      onConfirm={remove}
      onClose={props.onClose}
    >
      {/* A Storage Location owns registration, never capacity (web/'s note). */}
      <DefinitionList
        items={[
          {
            label: t("manage.repositories.storageLocationFolder"),
            value: props.facts.path ? (
              <View selectable>
                <Text class="font-mono text-xs text-fg">{props.facts.path}</Text>
              </View>
            ) : null,
          },
          { label: t("manage.repositories.storageLocationRepositories"), value: props.group.repositories.length.toLocaleString() },
        ]}
      />
    </ConfirmDialog>
  );
}

/** web/'s status sentence: the first clause leads, the rest follow; then when it was checked. */
function StorageStatus(props: { view: StorageView | null; failed: boolean; diagnostics: StorageDiagnostic[] | undefined }) {
  const content = (): { tone: "ok" | "busy" | "attention"; clauses: string[]; caption?: string } => {
    if (props.failed) return { tone: "attention", clauses: [t("storagePanel.status.unknown")] };
    if (!props.view) return { tone: "busy", clauses: [t("storagePanel.status.checking")] };
    const view = props.view;
    const caption = view.observedAt ? t("storagePanel.status.checked", { time: formatRelativeTime(new Date(view.observedAt), effectiveLanguage()) }) : undefined;
    if (view.locations.length === 0 && view.unlinked.length === 0) return { tone: "ok", clauses: [t("storagePanel.status.none")], caption };
    const summary = summarizeStorage(view, (id) => locationFactsFrom(props.diagnostics, id));
    const clauses: string[] = [];
    if (summary.unreachableLocations.length > 0) clauses.push(tn("storagePanel.status.locationsUnreachable", summary.unreachableLocations.length));
    if (summary.offlineRepositories.length > 0) clauses.push(tn("storagePanel.status.repositoriesOffline", summary.offlineRepositories.length));
    if (summary.attentionRepositories.length > 0) clauses.push(tn("storagePanel.status.repositoriesNeedAttention", summary.attentionRepositories.length));
    if (summary.missingAssets > 0) clauses.push(tn("storagePanel.status.assetsMissing", summary.missingAssets));
    const unreachable = summary.unreachableLocations.length + summary.offlineRepositories.length > 0;
    const attention = clauses.length > 0;
    if (!unreachable) clauses.push(summary.freeBytes !== null ? t("storagePanel.status.reachableWithFree", { free: formatBytes(summary.freeBytes, 1) }) : t("storagePanel.status.reachable"));
    return { tone: attention ? "attention" : "ok", clauses, caption };
  };
  return (
    <View testID="storage-status">
      <StatusSentence tone={content().tone} caption={content().caption}>
        <Text class="text-sm text-fg-muted">
          <Text class={content().tone === "attention" ? "font-medium text-fg" : "text-fg-muted"}>{content().clauses[0]}</Text>
          {content().clauses.length > 1 ? ` ${content().clauses.slice(1).join(" ")}` : ""}
        </Text>
      </StatusSentence>
    </View>
  );
}

type AttentionItem = { key: string; danger: boolean; title: string; description: string; action?: { label: string; run: () => void; link?: boolean } };

/** web/'s Attention group: only what needs the person, each row with its one action. */
function attentionItems(
  view: StorageView,
  diagnostics: StorageDiagnostic[] | undefined,
  onCommand: (command: Command, row: RepositoryRow) => void,
  onReconnect: ((group: StorageLocationGroup) => void) | null,
): AttentionItem[] {
  const summary = summarizeStorage(view, (id) => locationFactsFrom(diagnostics, id));
  const out: AttentionItem[] = [];
  for (const group of summary.unreachableLocations)
    out.push({
      key: `location-${group.id}`,
      danger: false,
      title: t("storagePanel.attention.locationUnreachable", { name: locationName(group) }),
      description: t("storagePanel.attention.locationUnreachableHint"),
      action: onReconnect && group.actions.includes("reconnect") ? { label: t("storagePanel.action.reconnect"), run: () => onReconnect(group) } : undefined,
    });
  for (const row of [...summary.offlineRepositories, ...summary.attentionRepositories]) {
    const copy = repositoryAttentionCopy(row.state, repositoryName(row));
    out.push({
      key: `repository-${row.id}`,
      danger: row.state === "identity_error",
      title: copy.title,
      description: copy.description,
      action:
        row.state === "recovery_required"
          ? { label: t("storagePanel.attention.reviewRecovery"), run: () => onCommand("recovery", row) }
          : onReconnect && row.actions.includes("reconnect")
            ? { label: t("storagePanel.action.reconnect"), run: () => onCommand("reconnect", row) }
            : { label: t("storagePanel.action.details"), run: () => onCommand("details", row) },
    });
  }
  for (const row of summary.missingRepositories)
    out.push({
      key: `missing-${row.id}`,
      danger: false,
      title: tn("storagePanel.attention.missing", row.missingCount ?? 0, { name: repositoryName(row) }),
      description: t("storagePanel.attention.missingHint"),
      action: { label: t("storagePanel.action.reviewMissing"), run: () => onCommand("reviewMissing", row), link: true },
    });
  return out;
}

export function StoragePage(props: { navigate: (path: string) => void }) {
  const view = signal<StorageView | null>(null);
  const failed = signal(false);
  const adding = signal(false);
  const addingAt = signal<string | undefined>(undefined);
  const removingLocation = signal<StorageLocationGroup | null>(null);
  const openingCandidates = signal(false);
  // Whether the Server's computer can be asked for a folder, and what for.
  const native = signal(false);
  const asking = signal<NativeRequest | null>(null);
  void canChooseFolders().then(
    (can) => native.set(can),
    () => null,
  );
  const reconnectLocation = (group: StorageLocationGroup) => asking.set({ kind: "locate_storage_location", storageLocationId: group.id });
  const dialog = signal<{ command: "rename" | "remove" | "recovery" | "history" | "details"; row: RepositoryRow } | null>(null);
  const lifecycleAction = signal<{ kind: "removeMissing" | "emptyTrash"; row: RepositoryRow } | null>(null);
  const lifecycleFailure = signal("");
  const version = signal(0);
  const diagnostics = signal<StorageDiagnostic[] | undefined>(undefined);
  // Scan requests in flight (web/'s scanningIds): the row's Scan waits on its own.
  const scanning = signal<ReadonlySet<string>>(new Set());
  const bundling = signal(false);
  const rebuildingEvents = signal(false);
  const rebuildingPeople = signal(false);
  async function refresh() {
    void api.GET("/api/v1/storage/diagnostics" as never, {} as never).then(
      ({ data }: { data?: unknown }) => diagnostics.set((data as { items?: StorageDiagnostic[] } | undefined)?.items ?? []),
      () => null,
    );
    try {
      view.set(await loadStorageView());
      failed.set(false);
      version.set(version() + 1);
    } catch {
      failed.set(true);
    }
  }
  void refresh();
  async function scan(row: RepositoryRow) {
    if (scanning().has(row.id)) return;
    scanning.update((ids) => new Set([...ids, row.id]));
    try {
      const result = await scanRepository(row.id);
      toast((result as { coalesced?: boolean }).coalesced ? t("manage.repositories.scanCoalesced", { name: row.name }) : t("manage.repositories.scanQueued", { name: row.name }), {
        tone: (result as { coalesced?: boolean }).coalesced ? "neutral" : "success",
      });
      void refresh();
    } catch (error) {
      toast(localizeAPIProblem(error, t("manage.repositories.scanFailed")), { tone: "danger" });
    } finally {
      scanning.update((ids) => new Set([...ids].filter((id) => id !== row.id)));
    }
  }
  // web/'s runCommand for the commands without a dialog: each reports its
  // outcome in a toast.
  async function run(task: () => Promise<string>, failure: string) {
    try {
      toast(await task(), { tone: "success" });
      void refresh();
    } catch (error) {
      toast(localizeAPIProblem(error, failure), { tone: "danger" });
    }
  }
  // web/'s Maintenance entries, disabled while their request runs. web/
  // reports neither outcome; here each says how it went.
  async function maintain(pending: typeof rebuildingEvents, task: () => Promise<unknown>) {
    if (pending()) return;
    pending.set(true);
    await run(async () => (await task(), t("assets.lifecycle.actionComplete")), t("assets.lifecycle.actionFailed"));
    pending.set(false);
  }
  async function downloadBundle() {
    if (bundling()) return;
    bundling.set(true);
    // web/ fetched the bundle and never saved it; here it is a download.
    try {
      await downloadAuthenticated(`${session.origin}/api/v1/storage/support-bundle`, session.authHeaders(), `lumilio-support-bundle-${new Date().toISOString().slice(0, 10)}.json`);
    } catch (error) {
      toast(localizeAPIProblem(error, t("storagePanel.loadFailed")), { tone: "danger" });
    } finally {
      bundling.set(false);
    }
  }
  function command(name: Command, row: RepositoryRow) {
    switch (name) {
      case "scan":
        return void scan(row);
      case "cancelScan":
        return void run(async () => (await cancelScan(row.id), t("storagePanel.cancelVerificationSuccess", { name: row.name })), t("storagePanel.cancelVerificationFailed"));
      case "detectStacks":
        return void run(async () => tn("manage.repositories.detectStacksCompleted", await detectStacks(row.id), { name: row.name }), t("manage.repositories.detectStacksFailed"));
      case "detectDuplicates":
        return void run(async () => t("storagePanel.detectDuplicatesCompleted", { name: row.name, groups: await detectDuplicates(row.id) }), t("storagePanel.detectDuplicatesFailed"));
      case "rebuildLocations":
        return void run(async () => (await rebuildLocations(row.id), t("manage.repositories.locationRebuildQueued", { name: row.name })), t("manage.repositories.locationRebuildFailed"));
      case "reconnect":
        return asking.set({ kind: "locate_repository", repositoryId: row.id });
      case "reviewMissing":
        return props.navigate(`/storage/${row.id}/missing`);
      case "cloudSources":
        // web/ opens its CloudSourcesModal here; the Cloud sources live in Settings.
        return props.navigate("/settings/cloud-import");
      case "removeMissing":
      case "emptyTrash":
        lifecycleFailure.set("");
        return lifecycleAction.set({ kind: name, row });
      default:
        return dialog.set({ command: name, row });
    }
  }
  // web/'s confirmLifecycle: the dialog waits on the request and keeps a
  // failure inside, above its buttons.
  async function confirmLifecycle() {
    const action = lifecycleAction();
    if (!action) return;
    lifecycleFailure.set("");
    try {
      if (action.kind === "emptyTrash") await emptyRepositoryTrash(action.row.id);
      else await removeRepositoryMissing(action.row.id);
    } catch (error) {
      lifecycleFailure.set(localizeAPIProblem(error, t("assets.lifecycle.actionFailed")));
      throw error;
    }
    toast(t("assets.lifecycle.actionComplete"), { tone: "success" });
    void refresh();
  }
  const attention = computed(() => (view() ? attentionItems(view()!, diagnostics(), command, native() ? reconnectLocation : null) : []));
  const sectionStatus = computed<CollectionStatus>(() => (failed() ? "error" : !view() ? "loading" : view()!.locations.length === 0 && view()!.unlinked.length === 0 ? "empty" : "ready"));
  return (
    <LedgerPage
      kind="status"
      header={
        <PageHeader
          title={t("storagePanel.title")}
          actions={
            <>
              <Menu
                trigger={<IconButton label={t("storagePanel.moreActions")} icon={<Icon name="lucide/ellipsis" />} onPress={() => undefined} />}
                items={[
                  { id: "open", label: t("manage.repositories.openExisting"), icon: "lucide/folder-open" },
                  ...(native() ? [{ id: "authorize", label: t("manage.repositories.hostAction.addLocation"), icon: "lucide/folder-check" as const }] : []),
                  { id: "bundle", label: t("storagePanel.action.supportBundle"), icon: "lucide/download", disabled: bundling() },
                  {
                    id: "events",
                    label: t("manage.repositories.rebuildEvents"),
                    icon: "lucide/calendar-range",
                    separatorBefore: true,
                    heading: t("storagePanel.maintenance"),
                    disabled: rebuildingEvents(),
                  },
                  { id: "people", label: t("manage.repositories.rebuildPeople"), icon: "lucide/users", disabled: rebuildingPeople() },
                ]}
                onSelect={(id) => {
                  if (id === "open") openingCandidates.set(true);
                  else if (id === "authorize") asking.set({ kind: "authorize_storage_location" });
                  else if (id === "bundle") void downloadBundle();
                  else if (id === "events") void maintain(rebuildingEvents, rebuildEvents);
                  else if (id === "people") void maintain(rebuildingPeople, rebuildPeople);
                }}
              />
              <Button variant="primary" leadingIcon="lucide/folder-plus" label={t("storagePanel.action.addRepository")} onPress={() => adding.set(true)} />
            </>
          }
        />
      }
      status={<StorageStatus view={view()} failed={failed()} diagnostics={diagnostics()} />}
      attention={
        <AttentionGroup show={attention().length > 0}>
          <Each of={attention()} key={(item) => item.key}>
            {(item) => (
              <Row
                leading={
                  <View class={item().danger ? "text-danger" : "text-warning"}>
                    <Icon name={item().danger ? "lucide/circle-alert" : "lucide/triangle-alert"} size={16} />
                  </View>
                }
                name={item().title}
                description={item().description || undefined}
                action={
                  item().action ? (
                    item().action!.link ? (
                      <LinkButton label={item().action!.label} onPress={item().action!.run} />
                    ) : (
                      <Button size="sm" label={item().action!.label} onPress={item().action!.run} />
                    )
                  ) : null
                }
              />
            )}
          </Each>
        </AttentionGroup>
      }
    >
      <Section label={t("storagePanel.locations.label")} description={t("storagePanel.locations.description")}>
        <CollectionState
          status={sectionStatus()}
          empty={<EmptyState icon="storage-location" title={t("storagePanel.empty.title")} sentence={t("storagePanel.empty.sentence")} />}
          error={{ message: t("storagePanel.loadFailed"), onRetry: () => void refresh() }}
        >
          <View class="gap-4">
            <Each of={view()?.locations ?? []} key={(group) => group.id}>
              {(group) => (
                <LocationGroup
                  group={group()}
                  facts={locationFactsFrom(diagnostics(), group().id)}
                  version={version()}
                  scanning={scanning()}
                  native={native()}
                  onCommand={command}
                  onAddRepository={() => {
                    addingAt.set(group().id);
                    adding.set(true);
                  }}
                  onReconnect={() => reconnectLocation(group())}
                  onRemove={() => removingLocation.set(group())}
                />
              )}
            </Each>
          </View>
        </CollectionState>
      </Section>
      {/* web/'s Repositories whose Storage Location is not registered here. */}
      <If when={sectionStatus() === "ready" && (view()?.unlinked.length ?? 0) > 0}>
        <Section label={t("storagePanel.unlinked.title")} description={t("storagePanel.unlinked.description")}>
          <Group label={t("storagePanel.unlinked.title")} nameLabel={t("storagePanel.column.name")} columns={repositoryColumns()}>
            <RepositoryRows rows={view()?.unlinked ?? []} version={version()} scanning={scanning()} native={native()} onCommand={command} />
          </Group>
        </Section>
      </If>
      {/* web/'s Activity section: the storage audit trail, loading with the page. */}
      <Section label={t("storagePanel.activity.label")}>
        <ActivityLog view={view() ?? EMPTY_STORAGE_VIEW} version={version()} />
      </Section>
      {dialog()?.command === "remove" ? (
        <RemoveRepositoryDialog
          row={dialog()!.row}
          onClose={() => dialog.set(null)}
          onDone={() => {
            dialog.set(null);
            void refresh();
          }}
        />
      ) : dialog()?.command === "recovery" ? (
        <RecoveryDialog repositoryId={dialog()!.row.id} name={dialog()!.row.name} navigate={props.navigate} onClose={() => dialog.set(null)} />
      ) : dialog()?.command === "details" ? (
        <DetailsDialog row={dialog()!.row} displayName={repositoryName(dialog()!.row)} onClose={() => dialog.set(null)} />
      ) : dialog()?.command === "history" ? (
        <ScanHistoryDialog repositoryId={dialog()!.row.id} name={dialog()!.row.name} onClose={() => dialog.set(null)} />
      ) : dialog()?.command === "rename" ? (
        <RenameRepositoryDialog
          row={dialog()!.row}
          onClose={() => dialog.set(null)}
          onDone={() => {
            dialog.set(null);
            void refresh();
          }}
        />
      ) : null}
      <ConfirmDialog
        open={lifecycleAction() !== null}
        destructive
        title={
          lifecycleAction()?.kind === "emptyTrash"
            ? t("storagePanel.lifecycle.emptyTrashTitle", { name: lifecycleAction()!.row.name })
            : t("storagePanel.lifecycle.removeMissingTitle", { name: lifecycleAction()?.row.name ?? "" })
        }
        description={lifecycleAction()?.kind === "emptyTrash" ? t("assets.lifecycle.emptyWarning") : t("assets.lifecycle.missingWarning")}
        confirmLabel={
          lifecycleAction()?.kind === "emptyTrash"
            ? t("storagePanel.lifecycle.emptyTrashConfirm", { name: lifecycleAction()!.row.name })
            : t("storagePanel.lifecycle.removeMissingConfirm", { name: lifecycleAction()?.row.name ?? "" })
        }
        cancelLabel={t("common.cancel")}
        error={lifecycleFailure() || undefined}
        onConfirm={confirmLifecycle}
        onClose={() => lifecycleAction.set(null)}
      />
      {openingCandidates() ? (
        <CandidatesDialog
          onClose={() => openingCandidates.set(false)}
          onDone={() => {
            openingCandidates.set(false);
            void refresh();
          }}
          onChooseFolder={
            native()
              ? () => {
                  openingCandidates.set(false);
                  asking.set({ kind: "open_repository" });
                }
              : undefined
          }
        />
      ) : null}
      <If when={asking()}>
        {(request) => (
          <NativeTaskDialog
            request={request()}
            onClose={() => asking.set(null)}
            onDone={() => {
              asking.set(null);
              void refresh();
            }}
          />
        )}
      </If>
      {removingLocation() ? (
        <RemoveLocationDialog
          group={removingLocation()!}
          facts={locationFactsFrom(diagnostics(), removingLocation()!.id)}
          onClose={() => removingLocation.set(null)}
          onDone={() => {
            removingLocation.set(null);
            void refresh();
          }}
        />
      ) : null}
      <AddRepositoryWizard
        open={adding()}
        initialLocationId={addingAt()}
        locations={view()?.locations ?? []}
        onClose={() => {
          adding.set(false);
          addingAt.set(undefined);
        }}
        onCreated={() => {
          adding.set(false);
          addingAt.set(undefined);
          void refresh();
        }}
      />
    </LedgerPage>
  );
}
