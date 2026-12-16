// The Storage page (web/'s StoragePanelFlow, first slice): Add Repository,
// then one table per Storage Location of its Repositories (name, assets, last
// scan, a state badge when not normal, and the row's Actions menu with Scan
// now). The tables are `table` / `row` / `cell` with column headers, as
// web/'s ledger Group. A row's one visible action is web/'s
// RepositoryRowAction (Cancel scan while scanning, Review missing when files
// are missing, else Scan now); its menu is web/'s RepositoryMenuItems. Remove
// missing items and Empty trash act on the whole Repository after a
// confirmation. Above the tables, web/'s status sentence (only facts the view
// and diagnostics carry; free space only when every reachable Location was
// measured, shared storage counted once) and its Attention group, each row
// with its one action. The sentence's "Checked" time is a clock time:
// web/'s relative time needs Intl.RelativeTimeFormat. Below the tables, the
// Activity section (web/'s ActivityLog). Each location's header is web/'s
// StorageLocationSection lead: its folder, capacity, Add Repository there, and
// Remove Storage Location while it holds no Repositories. Not yet here: the
// native host actions (Reconnect, Authorize, reveal), offered by web/ only
// when a Desktop host serves them.
import { effect, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Heading, Icon, IconButton, Spinner } from "lumilio-ui";
import { ConfirmDialog, Dialog, Menu } from "lumilio-ui/overlays";
import { Progress } from "lumilio-ui/controls";
import { effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { toast } from "../../../lib/toast";
import { AddRepositoryWizard, locationName } from "./AddRepositoryWizard";
import { RemoveRepositoryDialog, RenameRepositoryDialog } from "./RepositoryDialogs";
import { CandidatesDialog } from "./CandidatesDialog";
import { RecoveryDialog } from "./RecoveryDialog";
import { ScanHistoryDialog } from "./ScanHistoryDialog";
import { DetailsDialog } from "./DetailsDialog";
import { ActivityLog } from "./ActivityLog";
import { removeStorageLocation, cancelScan, detectDuplicates, detectStacks, emptyRepositoryTrash, latestScanAt, loadStorageView, rebuildEvents, rebuildLocations, rebuildPeople, removeRepositoryMissing, scanRepository } from "./api";
import { downloadAuthenticated } from "../../../platform/download";
import { tn } from "../../../lib/i18n";
import { storageStateLabel } from "./stateCopy";
import { formatClockTime, formatDateTime } from "./time";
import { locationFactsFrom, summarizeStorage, type LocationFacts, type StorageDiagnostic } from "./storageStatus";
import { repositoryAttentionCopy } from "./attentionCopy";
import { formatBytes } from "../../../lib/format";
import { api, session } from "../../../lib/session";
import type { RepositoryRow, StorageLocationGroup, StorageView } from "./viewModel";

function LastScan(props: { repositoryId: string; version: number }) {
  const at = signal<string | null | undefined>(undefined);
  // Again whenever the page refreshes its facts (a scan, a reload).
  effect(() => {
    void props.version;
    void latestScanAt(props.repositoryId).then((value) => at.set(value), () => at.set(null));
  });
  return (
    <Text class={at() ? "text-sm text-fg" : "text-sm text-fg-faint"}>
      {at() === undefined ? "—" : at() ? formatDateTime(at(), effectiveLanguage()) : t("storagePanel.lastScan.never")}
    </Text>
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
  | "recovery";

function RepositoryTableRow(props: { row: RepositoryRow; version: number; onCommand: (command: Command, row: RepositoryRow) => void }) {
  const displayName = () => (props.row.role === "primary" ? t("productTerms.primaryRepository") : props.row.name);
  return (
    <View role="row" testID={`repository-row-${props.row.id}`} class="flex-row items-center gap-4 border-t border-border px-3.5 py-2.5">
      <View role="cell" class="min-w-0 flex-1 flex-row items-center gap-3">
        <Icon name="repository" />
        <Text class="text-sm font-medium text-fg">{displayName()}</Text>
      </View>
      <View role="cell" class="w-16 items-end">
        <Text class={props.row.assetCount === 0 ? "text-sm text-fg-faint" : "text-sm text-fg"}>{String(props.row.assetCount)}</Text>
      </View>
      <View role="cell" class="w-40">
        <LastScan repositoryId={props.row.id} version={props.version} />
      </View>
      <View role="cell" class="w-28">
        {props.row.state !== "available" ? <Text class="text-xs text-fg-muted">{storageStateLabel(props.row.state)}</Text> : null}
      </View>
      <View role="cell" class="w-36 items-end">
        {props.row.state === "scanning" ? (
          <Button size="sm" label={t("storagePanel.action.cancelVerification")} onPress={() => props.onCommand("cancelScan", props.row)} />
        ) : (props.row.missingCount ?? 0) > 0 ? (
          <Button size="sm" label={t("storagePanel.action.reviewMissing")} onPress={() => props.onCommand("reviewMissing", props.row)} />
        ) : props.row.actions.includes("verify") ? (
          <Button size="sm" label={t("storagePanel.action.scan")} onPress={() => props.onCommand("scan", props.row)} />
        ) : null}
      </View>
      <View role="cell">
        <Menu
          trigger={<IconButton size="sm" label={t("storagePanel.actionsFor", { name: props.row.name })} icon={<Icon name="lucide/ellipsis" />} onPress={() => undefined} />}
          items={[
            props.row.state === "scanning"
              ? { id: "cancelScan", label: t("storagePanel.action.cancelVerification") }
              : { id: "scan", label: t("storagePanel.action.scan"), disabled: !props.row.actions.includes("verify") },
            { id: "history", label: t("storagePanel.action.verificationHistory") },
            { id: "details", label: t("storagePanel.action.details") },
            { id: "removeMissing", label: t("assets.lifecycle.removeMissing"), separatorBefore: true },
            { id: "emptyTrash", label: t("assets.lifecycle.emptyTrash") },
            { id: "detectStacks", label: t("storagePanel.action.stacks") },
            { id: "detectDuplicates", label: t("storagePanel.action.detectDuplicates") },
            { id: "rebuildLocations", label: t("storagePanel.action.rebuild") },
            { id: "recovery", label: t("storagePanel.action.recovery") },
            ...(props.row.actions.includes("rename") ? [{ id: "rename", label: t("storagePanel.action.rename"), separatorBefore: true }] : []),
            { id: "cloudSources", label: t("storagePanel.action.cloudSources"), separatorBefore: !props.row.actions.includes("rename") },
            ...(props.row.actions.includes("detach") ? [{ id: "remove", label: t("storagePanel.action.remove"), destructive: true, separatorBefore: true }] : []),
          ]}
          onSelect={(id) => props.onCommand(id as Command, props.row)}
        />
      </View>
    </View>
  );
}

/** web/'s StorageLocationSection: the lead (name, kind, folder, capacity, the location's menu) over its Repositories. */
function LocationTable(props: {
  group: StorageLocationGroup;
  facts: LocationFacts;
  version: number;
  onCommand: (command: Command, row: RepositoryRow) => void;
  onAddRepository: () => void;
  onRemove: () => void;
}) {
  const name = () => locationName(props.group);
  const size = (bytes: number | null) => (bytes === null ? "—" : formatBytes(bytes, 1));
  const measured = () => props.facts.usedBytes !== null && props.facts.totalBytes !== null;
  return (
    <View class="gap-2">
      <View class="flex-row items-start gap-3">
        <Icon name="storage-location" />
        <View class="min-w-0 flex-1">
          <View class="flex-row items-center gap-2">
            <Heading level={2}>{name()}</Heading>
            {props.group.kind === "external" ? <Badge>{t("storagePanel.kind.external")}</Badge> : null}
          </View>
          <Text class="font-mono text-xs text-fg-muted">{props.facts.path ?? "—"}</Text>
        </View>
        <Menu
          trigger={<IconButton size="sm" label={t("storagePanel.locationActions", { name: name() })} icon={<Icon name="lucide/ellipsis" />} onPress={() => undefined} />}
          items={[
            { id: "add", label: t("storagePanel.action.addRepository") },
            {
              id: "remove",
              // Withheld while it holds Repositories, with web/'s reason.
              label: props.group.canRemove ? t("storagePanel.action.removeLocation") : `${t("storagePanel.action.removeLocation")} · ${t("storagePanel.removeBlocked")}`,
              destructive: true,
              separatorBefore: true,
              disabled: !props.group.canRemove,
            },
          ]}
          onSelect={(id) => (id === "add" ? props.onAddRepository() : props.onRemove())}
        />
      </View>
      {measured() ? <Progress label={t("storagePanel.capacityBar", { name: name() })} value={(props.facts.usedBytes ?? 0) / Math.max(1, props.facts.totalBytes ?? 1)} /> : null}
      <View class="flex-row gap-6">
        {(
          [
            [t("storagePanel.capacity.used"), size(props.facts.usedBytes)],
            [t("storagePanel.capacity.free"), size(props.facts.freeBytes)],
            [t("storagePanel.capacity.total"), size(props.facts.totalBytes)],
          ] as const
        ).map(([label, value]) => (
          <View class="flex-row gap-1.5">
            <Text class="text-xs text-fg-muted">{label}</Text>
            <Text class="text-xs text-fg">{value}</Text>
          </View>
        ))}
      </View>
      <View role="table" accessibilityLabel={name()} class="overflow-hidden rounded-lg border border-border">
        <View role="row" class="flex-row items-center gap-4 bg-bg-sunken px-3.5 py-2">
          <View role="columnheader" class="min-w-0 flex-1"><Text class="text-xs text-fg-subtle">{t("storagePanel.column.name")}</Text></View>
          <View role="columnheader" class="w-16 items-end"><Text class="text-xs text-fg-subtle">{t("storagePanel.column.assets")}</Text></View>
          <View role="columnheader" class="w-40"><Text class="text-xs text-fg-subtle">{t("storagePanel.column.lastScan")}</Text></View>
          <View role="columnheader" class="w-28" />
          <View role="columnheader" class="w-36" />
          <View role="columnheader" class="w-7" />
        </View>
        {props.group.repositories.length === 0 ? (
          <View role="row" class="border-t border-border px-3.5 py-3">
            <View role="cell">
              <Text class="text-xs text-fg-muted">{t("storagePanel.emptyLocationFacts")}</Text>
            </View>
          </View>
        ) : (
          props.group.repositories.map((row) => <RepositoryTableRow row={row} version={props.version} onCommand={props.onCommand} />)
        )}
      </View>
    </View>
  );
}

/** web/'s RemoveStorageLocationModal: the registration only; the folder, its marker and every file stay. */
function RemoveLocationDialog(props: { group: StorageLocationGroup; facts: LocationFacts; onClose: () => void; onDone: () => void }) {
  const failure = signal("");
  const busy = signal(false);
  const name = locationName(props.group);
  async function remove() {
    busy.set(true);
    failure.set("");
    try {
      await removeStorageLocation(props.group.id);
      toast(t("manage.repositories.storageLocationRemoved"), { tone: "success" });
      props.onDone();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("manage.repositories.storageLocationRemoveFailed")));
    } finally {
      busy.set(false);
    }
  }
  return (
    <Dialog
      open
      role="alertdialog"
      title={t("manage.repositories.storageLocationRemoveTitle", { name })}
      description={t("manage.repositories.storageLocationRemoveConfirmation")}
      onClose={props.onClose}
      footer={[
        <Button variant="ghost" label={t("common.cancel")} disabled={busy()} onPress={props.onClose} />,
        <Button variant="danger" label={t("manage.repositories.storageLocationRemove", { name })} disabled={busy() || !props.group.canRemove} onPress={() => void remove()} />,
      ]}
    >
      <View class="gap-1.5">
        <View class="flex-row gap-3">
          <Text class="w-28 text-xs text-fg-muted">{t("manage.repositories.storageLocationFolder")}</Text>
          <Text class="flex-1 font-mono text-sm text-fg">{props.facts.path ?? "—"}</Text>
        </View>
        <View class="flex-row gap-3">
          <Text class="w-28 text-xs text-fg-muted">{t("manage.repositories.storageLocationRepositories")}</Text>
          <Text class="flex-1 text-sm text-fg">{String(props.group.repositories.length)}</Text>
        </View>
      </View>
      {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
    </Dialog>
  );
}


const repositoryName = (row: RepositoryRow) => (row.role === "primary" ? t("productTerms.primaryRepository") : row.name);

/** web/'s status sentence: the first clause bold, the rest after it. */
function StatusLine(props: { view: StorageView | null; failed: boolean; diagnostics: StorageDiagnostic[] | undefined }) {
  const content = () => {
    if (props.failed) return { tone: "attention", clauses: [t("storagePanel.status.unknown")], caption: undefined };
    if (!props.view) return { tone: "busy", clauses: [t("storagePanel.status.checking")], caption: undefined };
    const view = props.view;
    const caption = view.observedAt ? t("storagePanel.status.checked", { time: formatClockTime(view.observedAt, effectiveLanguage()) }) : undefined;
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
    return { tone: attention ? "attention" : "ok", clauses, caption, bold: attention };
  };
  return (
    <View testID="storage-status" class="gap-0.5">
      <Text class={`text-sm ${content().tone === "attention" ? "text-fg" : "text-fg-muted"}`}>
        {(content() as { bold?: boolean }).bold ? <Text class="font-semibold">{content().clauses[0]}</Text> : content().clauses[0]}
        {content().clauses.length > 1 ? ` ${content().clauses.slice(1).join(" ")}` : ""}
      </Text>
      {content().caption ? <Text class="text-xs text-fg-subtle">{content().caption}</Text> : null}
    </View>
  );
}

/** web/'s Attention group: only what needs the person, each row with its one action. */
function AttentionGroup(props: { view: StorageView; diagnostics: StorageDiagnostic[] | undefined; onCommand: (command: Command, row: RepositoryRow) => void }) {
  const rows = () => {
    const summary = summarizeStorage(props.view, (id) => locationFactsFrom(props.diagnostics, id));
    const out: { key: string; danger: boolean; title: string; description: string; action?: { label: string; run: () => void } }[] = [];
    for (const group of summary.unreachableLocations)
      out.push({ key: `location-${group.id}`, danger: false, title: t("storagePanel.attention.locationUnreachable", { name: locationName(group) }), description: t("storagePanel.attention.locationUnreachableHint") });
    for (const row of [...summary.offlineRepositories, ...summary.attentionRepositories]) {
      const copy = repositoryAttentionCopy(row.state, repositoryName(row));
      out.push({
        key: `repository-${row.id}`,
        danger: row.state === "identity_error",
        title: copy.title,
        description: copy.description,
        action:
          row.state === "recovery_required"
            ? { label: t("storagePanel.attention.reviewRecovery"), run: () => props.onCommand("recovery", row) }
            : { label: t("storagePanel.action.details"), run: () => props.onCommand("details", row) },
      });
    }
    for (const row of summary.missingRepositories)
      out.push({
        key: `missing-${row.id}`,
        danger: false,
        title: tn("storagePanel.attention.missing", row.missingCount ?? 0, { name: repositoryName(row) }),
        description: t("storagePanel.attention.missingHint"),
        action: { label: t("storagePanel.action.reviewMissing"), run: () => props.onCommand("reviewMissing", row) },
      });
    return out;
  };
  // Chosen in JSX: a component body runs once.
  return <View>{rows().length === 0 ? null : (
    <View role="group" accessibilityLabel={t("ledger.attention.label")} class="overflow-hidden rounded-lg border border-border">
      {rows().map((item, i) => (
        <View class={`flex-row items-center gap-3 px-3.5 py-2.5 ${i > 0 ? "border-t border-border" : ""}`}>
          <Icon name={item.danger ? "lucide/circle-alert" : "lucide/triangle-alert"} size={16} />
          <View class="min-w-0 flex-1">
            <Text class="text-sm font-medium text-fg">{item.title}</Text>
            {item.description ? <Text class="text-xs text-fg-muted">{item.description}</Text> : null}
          </View>
          {item.action ? <Button size="sm" label={item.action.label} onPress={item.action.run} /> : null}
        </View>
      ))}
    </View>)}</View>;
}

export function StoragePage(props: { navigate: (path: string) => void }) {
  const view = signal<StorageView | null>(null);
  const failed = signal(false);
  const adding = signal(false);
  const addingAt = signal<string | undefined>(undefined);
  const removingLocation = signal<StorageLocationGroup | null>(null);
  const openingCandidates = signal(false);
  const dialog = signal<{ command: "rename" | "remove" | "recovery" | "history" | "details"; row: RepositoryRow } | null>(null);
  const lifecycleAction = signal<{ kind: "removeMissing" | "emptyTrash"; row: RepositoryRow } | null>(null);
  const version = signal(0);
  const diagnostics = signal<StorageDiagnostic[] | undefined>(undefined);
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
    try {
      const result = await scanRepository(row.id);
      toast(
        (result as { coalesced?: boolean }).coalesced ? t("manage.repositories.scanCoalesced", { name: row.name }) : t("manage.repositories.scanQueued", { name: row.name }),
        { tone: (result as { coalesced?: boolean }).coalesced ? "neutral" : "success" },
      );
      void refresh();
    } catch (error) {
      toast(localizeAPIProblem(error, t("manage.repositories.scanFailed")), { tone: "danger" });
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
      case "reviewMissing":
        return props.navigate(`/storage/${row.id}/missing`);
      case "cloudSources":
        return props.navigate("/settings/cloud-import");
      case "removeMissing":
      case "emptyTrash":
        return lifecycleAction.set({ kind: name, row });
      default:
        return dialog.set({ command: name, row });
    }
  }
  async function confirmLifecycle() {
    const action = lifecycleAction();
    if (!action) return;
    try {
      if (action.kind === "emptyTrash") await emptyRepositoryTrash(action.row.id);
      else await removeRepositoryMissing(action.row.id);
      toast(t("assets.lifecycle.actionComplete"), { tone: "success" });
      void refresh();
    } catch (error) {
      toast(localizeAPIProblem(error, t("assets.lifecycle.actionFailed")), { tone: "danger" });
    }
  }
  return (
    <View class="flex-1 gap-4">
      <View class="flex-row items-center gap-2">
        <View class="flex-1">
          <Heading level={1}>{t("storagePanel.title")}</Heading>
        </View>
        <Button variant="primary" size="sm" leadingIcon="lucide/plus" label={t("storagePanel.action.addRepository")} onPress={() => adding.set(true)} />
        <Menu
          trigger={<IconButton size="sm" label={t("storagePanel.moreActions")} icon={<Icon name="lucide/ellipsis" />} onPress={() => undefined} />}
          items={[
            { id: "open", label: t("manage.repositories.openExisting") },
            { id: "bundle", label: t("storagePanel.action.supportBundle") },
            { id: "events", label: t("manage.repositories.rebuildEvents"), separatorBefore: true },
            { id: "people", label: t("manage.repositories.rebuildPeople") },
          ]}
          onSelect={(id) => {
            if (id === "open") openingCandidates.set(true);
            // web/ fetched the bundle and never saved it; here it is a download.
            else if (id === "bundle")
              void downloadAuthenticated(`${session.origin}/api/v1/storage/support-bundle`, session.authHeaders(), `lumilio-support-bundle-${new Date().toISOString().slice(0, 10)}.json`).catch((error) =>
                toast(localizeAPIProblem(error, t("storagePanel.loadFailed")), { tone: "danger" }),
              );
            else if (id === "events") void run(async () => (await rebuildEvents(), t("assets.lifecycle.actionComplete")), t("assets.lifecycle.actionFailed"));
            else if (id === "people") void run(async () => (await rebuildPeople(), t("assets.lifecycle.actionComplete")), t("assets.lifecycle.actionFailed"));
          }}
        />
      </View>
      <StatusLine view={view()} failed={failed()} diagnostics={diagnostics()} />
      {view() ? <AttentionGroup view={view()!} diagnostics={diagnostics()} onCommand={command} /> : null}
      {failed() ? (
        <Alert tone="danger">{t("storagePanel.loadFailed")}</Alert>
      ) : !view() ? (
        <Spinner label={t("common.loading")} />
      ) : (
        <View accessibilityLabel={t("storagePanel.locations.label")} class="gap-6">
          {view()!.locations.map((group) => (
            <LocationTable
              group={group}
              facts={locationFactsFrom(diagnostics(), group.id)}
              version={version()}
              onCommand={command}
              onAddRepository={() => {
                addingAt.set(group.id);
                adding.set(true);
              }}
              onRemove={() => removingLocation.set(group)}
            />
          ))}
        </View>
      )}
      {dialog()?.command === "remove" ? (
        <RemoveRepositoryDialog row={dialog()!.row} onClose={() => dialog.set(null)} onDone={() => { dialog.set(null); void refresh(); }} />
      ) : dialog()?.command === "recovery" ? (
        <RecoveryDialog repositoryId={dialog()!.row.id} name={dialog()!.row.name} navigate={props.navigate} onClose={() => dialog.set(null)} />
      ) : dialog()?.command === "details" ? (
        <DetailsDialog row={dialog()!.row} displayName={dialog()!.row.role === "primary" ? t("productTerms.primaryRepository") : dialog()!.row.name} onClose={() => dialog.set(null)} />
      ) : dialog()?.command === "history" ? (
        <ScanHistoryDialog repositoryId={dialog()!.row.id} name={dialog()!.row.name} onClose={() => dialog.set(null)} />
      ) : dialog()?.command === "rename" ? (
        <RenameRepositoryDialog row={dialog()!.row} onClose={() => dialog.set(null)} onDone={() => { dialog.set(null); void refresh(); }} />
      ) : null}
      {/* web/'s Activity section: the storage audit trail. */}
      {view() ? (
        <View web={{ element: "section" }} accessibilityLabel={t("storagePanel.activity.label")} class="gap-2">
          <Heading level={2}>{t("storagePanel.activity.label")}</Heading>
          <ActivityLog view={view()!} version={version()} />
        </View>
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
        onConfirm={() => void confirmLifecycle()}
        onClose={() => lifecycleAction.set(null)}
      />
      {openingCandidates() ? (
        <CandidatesDialog onClose={() => openingCandidates.set(false)} onDone={() => { openingCandidates.set(false); void refresh(); }} />
      ) : null}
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
    </View>
  );
}
