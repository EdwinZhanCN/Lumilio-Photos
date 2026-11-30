import { useAssetLifecycle } from "@/lib/assets/useAssetLifecycle";
import { useCallback, useMemo, useState, type ReactNode } from "react";
import {
  CalendarRange,
  CircleAlert,
  Download,
  FolderCheck,
  FolderOpen,
  FolderPlus,
  MoreHorizontal,
  TriangleAlert,
  Users,
} from "lucide-react";
import { Link } from "react-router-dom";
import { CloudSourcesModal } from "@/features/cloud";
import { useMessage } from "@/features/notifications";
import { CollectionState, EmptyState } from "@/components/collection";
import {
  AttentionGroup,
  formatRelativeTime,
  Group,
  Row,
  StatusSentence,
  toDate,
} from "@/components/ledger";
import { LedgerPage, PageHeader, Section } from "@/components/page";
import {
  Alert,
  Button,
  ConfirmDialog,
  IconButton,
  Menu,
  MenuItem,
  MenuLabel,
  MenuSeparator,
} from "@lumilio/ui";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { formatBytes } from "@/lib/utils/formatters";
import {
  type HostActionKind,
  useNativeHostCapability,
  useUnfinishedNativeHostActions,
} from "../../api/useNativeHostActions";
import { useRepositoryDuplicateDetect } from "../../api/useRepositoryDuplicateDetect";
import { useRepositoryScan } from "../../api/useRepositoryScan";
import { useRepositoryVerificationCancel } from "../../api/useRepositoryVerifications";
import { useStorageDiagnostics, useStorageSupportBundle } from "../../api/useStorageDiagnostics";
import { useStorageView } from "../../api/useStorageView";
import { getStorageEntityDisplayName } from "../../model/storageEntities";
import type { RepositoryRef, StorageLocationOption } from "../../types";
import ActivityLog from "./ActivityLog";
import AddRepositoryModal from "./AddRepositoryModal";
import NativeHostActionModal from "./NativeHostActionModal";
import RecoveryInventoryModal from "./RecoveryInventoryModal";
import RemoveRepositoryModal from "./RemoveRepositoryModal";
import RemoveStorageLocationModal from "./RemoveStorageLocationModal";
import RenameRepositoryModal from "./RenameRepositoryModal";
import RepositoryCandidateModal from "./RepositoryCandidateModal";
import { RepositoryDetailsDialog } from "./RepositoryInspector";
import RepositoryRows, { useRepositoryColumns } from "./RepositoryRows";
import type { RepositoryCommand } from "./RepositoryRowActions";
import StorageLocationSection from "./StorageLocationSection";
import VerificationHistoryModal from "./VerificationHistoryModal";
import { repositoryAttentionCopy } from "./attentionCopy";
import { locationFactsFrom, summarizeStorage } from "./storageStatus";
import { buildStorageView, type RepositoryRow } from "./storageViewModel";

export type StorageMaintenanceCommands = {
  rebuildEvents: () => void;
  rebuildPeople: () => void;
  isRebuildingEvents: boolean;
  isRebuildingPeople: boolean;
};

/**
 * Administrator storage page, a status Ledger. It opens with one sentence that
 * answers "does anything need me?", then an attention group while something
 * does, then one group per Storage Location with its Repositories as rows, and
 * last the Activity written as sentences. Capacity belongs to the folder the
 * Server measured it at, so each Location carries its own figures and a figure
 * that was not measured is a dash.
 */
export default function StoragePanelFlow({
  maintenance,
}: {
  maintenance?: StorageMaintenanceCommands;
}) {
  const { t, i18n } = useI18n();
  const showMessage = useMessage();
  const viewQuery = useStorageView();
  const diagnosticsQuery = useStorageDiagnostics(true);
  const lifecycle = useAssetLifecycle();
  const columns = useRepositoryColumns();
  const [lifecycleAction, setLifecycleAction] = useState<{
    row: RepositoryRow;
    kind: "removeMissing" | "emptyTrash";
  } | null>(null);
  const [lifecycleFailure, setLifecycleFailure] = useState<string | null>(null);
  const lifecyclePending = lifecycle.removeMissing.isPending || lifecycle.emptyTrash.isPending;
  const confirmLifecycle = async () => {
    if (!lifecycleAction || lifecyclePending) return;
    setLifecycleFailure(null);
    try {
      const mutation =
        lifecycleAction.kind === "emptyTrash" ? lifecycle.emptyTrash : lifecycle.removeMissing;
      await mutation.mutateAsync({
        body: { repository_id: lifecycleAction.row.id, confirm: true },
      });
      setLifecycleAction(null);
      showMessage("success", t("assets.lifecycle.actionComplete", "Action completed."));
    } catch (error) {
      setLifecycleFailure(
        localizeAPIProblem(
          error,
          t,
          t("assets.lifecycle.actionFailed", "The lifecycle action could not be completed."),
        ),
      );
    }
  };
  const model = useMemo(() => buildStorageView(viewQuery.data), [viewQuery.data]);
  const factsFor = useCallback(
    (locationId: string) => locationFactsFrom(diagnosticsQuery.data?.items, locationId),
    [diagnosticsQuery.data?.items],
  );
  const summary = useMemo(() => summarizeStorage(model, factsFor), [model, factsFor]);

  const { scanRepository, detectStacks, scanningIds } = useRepositoryScan();
  const { cancelVerification } = useRepositoryVerificationCancel();
  const { detectDuplicates } = useRepositoryDuplicateDetect();
  const locationRebuildMutation = $api.useMutation("post", "/api/v1/locations/rebuild");

  const supportBundle = useStorageSupportBundle();
  const nativeHostQuery = useNativeHostCapability();
  const nativeHostAvailable = nativeHostQuery.data?.available === true;
  const pendingHostActions = useUnfinishedNativeHostActions(nativeHostAvailable);

  const [isCreateOpen, setIsCreateOpen] = useState(false);
  const [createStorageLocationId, setCreateStorageLocationId] = useState<string | undefined>();
  const [isCandidateOpen, setIsCandidateOpen] = useState(false);
  const [candidateFocus, setCandidateFocus] = useState<string | undefined>();
  const [removeLocation, setRemoveLocation] = useState<StorageLocationOption | null>(null);
  const [renameRepository, setRenameRepository] = useState<RepositoryRef | null>(null);
  const [removeRepository, setRemoveRepository] = useState<RepositoryRef | null>(null);
  const [cloudRepository, setCloudRepository] = useState<RepositoryRef | null>(null);
  const [detailsRepository, setDetailsRepository] = useState<RepositoryRow | null>(null);
  const [hostAction, setHostAction] = useState<{
    kind: HostActionKind;
    storageLocationId?: string;
    repositoryId?: string;
  } | null>(null);
  const [verificationHistoryRepository, setVerificationHistoryRepository] = useState<{
    id: string;
    name: string;
  } | null>(null);
  const [recoveryRepository, setRecoveryRepository] = useState<{
    id: string;
    name: string;
  } | null>(null);

  const runCommand = useCallback(
    async (command: RepositoryCommand, row: RepositoryRow) => {
      const ref: RepositoryRef = { id: row.id, rawName: row.name, role: row.role };
      switch (command) {
        case "details":
          setDetailsRepository(row);
          return;
        case "removeMissing":
        case "emptyTrash":
          setLifecycleFailure(null);
          setLifecycleAction({ row, kind: command });
          return;
        case "verify":
          try {
            const result = await scanRepository(row.id);
            showMessage(
              result.coalesced ? "info" : "success",
              result.coalesced
                ? t(
                    "manage.repositories.scanCoalesced",
                    "A scan is already active for {{name}}; this request joined the existing operation.",
                    { name: row.name },
                  )
                : t(
                    "manage.repositories.scanQueued",
                    "Scan queued for {{name}}. You can keep using Lumilio while it runs.",
                    { name: row.name },
                  ),
            );
          } catch (error) {
            showMessage("error", localizeAPIProblem(error, t, t("manage.repositories.scanFailed")));
          }
          return;
        case "cancelVerification":
          try {
            await cancelVerification(row.id);
            showMessage(
              "success",
              t("storagePanel.cancelVerificationSuccess", "Cancellation requested for {{name}}.", {
                name: row.name,
              }),
            );
          } catch (error) {
            showMessage(
              "error",
              localizeAPIProblem(
                error,
                t,
                t("storagePanel.cancelVerificationFailed", "The scan could not be cancelled."),
              ),
            );
          }
          return;
        case "verificationHistory":
          setVerificationHistoryRepository({ id: row.id, name: row.name });
          return;
        case "detectStacks":
          try {
            const created = await detectStacks(row.id);
            showMessage(
              "success",
              t("manage.repositories.detectStacksCompleted", {
                name: row.name,
                count: created,
              }),
            );
          } catch (error) {
            showMessage(
              "error",
              localizeAPIProblem(error, t, t("manage.repositories.detectStacksFailed")),
            );
          }
          return;
        case "detectDuplicates":
          try {
            const result = await detectDuplicates(row.id);
            showMessage(
              "success",
              t(
                "storagePanel.detectDuplicatesCompleted",
                "Duplicate scan finished for {{name}}: {{groups}} groups found.",
                { name: row.name, groups: result?.groups ?? 0 },
              ),
            );
          } catch (error) {
            showMessage(
              "error",
              localizeAPIProblem(
                error,
                t,
                t(
                  "storagePanel.detectDuplicatesFailed",
                  "Duplicate detection could not be completed.",
                ),
              ),
            );
          }
          return;
        case "rebuildLocations":
          try {
            await locationRebuildMutation.mutateAsync({ body: { repository_id: row.id } });
            showMessage(
              "success",
              t(
                "manage.repositories.locationRebuildQueued",
                "Location rebuild queued for {{name}}.",
                { name: row.name },
              ),
            );
          } catch (error) {
            showMessage(
              "error",
              localizeAPIProblem(
                error,
                t,
                t(
                  "manage.repositories.locationRebuildFailed",
                  "Location rebuild could not be queued.",
                ),
              ),
            );
          }
          return;
        case "rename":
          setRenameRepository(ref);
          return;
        case "remove":
          setRemoveRepository(ref);
          return;
        case "cloudSources":
          setCloudRepository(ref);
          return;
        case "locate":
          setHostAction({ kind: "locate_repository", repositoryId: row.id });
          return;
        case "recovery":
          setRecoveryRepository({ id: row.id, name: row.name });
          return;
      }
    },
    [
      cancelVerification,
      detectDuplicates,
      detectStacks,
      locationRebuildMutation,
      scanRepository,
      showMessage,
      t,
    ],
  );
  const onCommand = useCallback(
    (command: RepositoryCommand, row: RepositoryRow) => void runCommand(command, row),
    [runCommand],
  );

  const openAuthorizeLocation = () => {
    if (nativeHostAvailable) {
      setHostAction({ kind: "authorize_storage_location" });
    } else {
      showMessage(
        "info",
        t(
          "storagePanel.authorizeNativeOnly",
          "Authorizing a Storage Location requires the Lumilio desktop app. On a Server deployment, mount the directory inside the configured storage path instead.",
        ),
      );
    }
  };

  const repositoryName = (row: RepositoryRow) =>
    getStorageEntityDisplayName(
      { entityType: "repository", role: row.role, rawName: row.name, path: "" },
      t,
    );
  const locationName = (group: (typeof model.locations)[number]) =>
    getStorageEntityDisplayName(
      { entityType: "storage_location", kind: group.kind, rawName: group.name, path: "" },
      t,
    );

  const pendingCount = pendingHostActions.data?.length ?? 0;
  const observed = toDate(model.observedAt);
  const noStorage = model.locations.length === 0 && model.unlinked.length === 0;

  // Attention: only what needs the person, each with its one contextual action.
  const attentionRows: ReactNode[] = [];
  for (const group of summary.unreachableLocations) {
    const reconnectable = nativeHostAvailable && group.actions.includes("reconnect");
    attentionRows.push(
      <Row
        key={`location-${group.id}`}
        leading={<TriangleAlert aria-hidden className="size-4 shrink-0 text-warning" />}
        name={t("storagePanel.attention.locationUnreachable", "{{name}} is unreachable.", {
          name: locationName(group),
        })}
        description={t(
          "storagePanel.attention.locationUnreachableHint",
          "Its folder cannot be found. Files on disk are untouched.",
        )}
        action={
          reconnectable ? (
            <Button
              size="sm"
              onClick={() =>
                setHostAction({ kind: "locate_storage_location", storageLocationId: group.id })
              }
            >
              {t("storagePanel.attention.reconnect", "Reconnect")}
            </Button>
          ) : undefined
        }
      />,
    );
  }
  for (const row of [...summary.offlineRepositories, ...summary.attentionRepositories]) {
    const copy = repositoryAttentionCopy(t, row.state, repositoryName(row));
    const failure = row.state === "identity_error";
    let action: ReactNode;
    if (row.state === "offline" && nativeHostAvailable && row.actions.includes("reconnect")) {
      action = (
        <Button size="sm" onClick={() => onCommand("locate", row)}>
          {t("storagePanel.attention.reconnect", "Reconnect")}
        </Button>
      );
    } else if (row.state === "recovery_required") {
      action = (
        <Button size="sm" onClick={() => onCommand("recovery", row)}>
          {t("storagePanel.attention.reviewRecovery", "Review recovery")}
        </Button>
      );
    } else {
      action = (
        <Button size="sm" onClick={() => onCommand("details", row)}>
          {t("storagePanel.action.details", "Details")}
        </Button>
      );
    }
    attentionRows.push(
      <Row
        key={`repository-${row.id}`}
        leading={
          failure ? (
            <CircleAlert aria-hidden className="size-4 shrink-0 text-danger" />
          ) : (
            <TriangleAlert aria-hidden className="size-4 shrink-0 text-warning" />
          )
        }
        name={copy.title}
        description={copy.description || undefined}
        action={action}
      />,
    );
  }
  for (const row of summary.missingRepositories) {
    attentionRows.push(
      <Row
        key={`missing-${row.id}`}
        leading={<TriangleAlert aria-hidden className="size-4 shrink-0 text-warning" />}
        name={t("storagePanel.attention.missing", "{{name}} has {{count}} missing assets.", {
          name: repositoryName(row),
          count: row.missingCount ?? 0,
        })}
        description={t(
          "storagePanel.attention.missingHint",
          "They were present at the last scan and are no longer on disk. Their details are kept.",
        )}
        action={
          <Button size="sm" render={<Link to={`/storage/${row.id}/missing`} />}>
            {t("storagePanel.action.reviewMissing", "Review missing")}
          </Button>
        }
      />,
    );
  }

  // The status sentence: only facts the served view and diagnostics carry.
  const clauses: string[] = [];
  if (summary.unreachableLocations.length > 0) {
    clauses.push(
      t(
        "storagePanel.status.locationsUnreachable",
        "{{count}} Storage Locations are unreachable.",
        { count: summary.unreachableLocations.length },
      ),
    );
  }
  if (summary.offlineRepositories.length > 0) {
    clauses.push(
      t("storagePanel.status.repositoriesOffline", "{{count}} Repositories are offline.", {
        count: summary.offlineRepositories.length,
      }),
    );
  }
  if (summary.attentionRepositories.length > 0) {
    clauses.push(
      t("storagePanel.status.repositoriesNeedAttention", "{{count}} Repositories need attention.", {
        count: summary.attentionRepositories.length,
      }),
    );
  }
  if (summary.missingAssets > 0) {
    clauses.push(
      t("storagePanel.status.assetsMissing", "{{count}} assets are missing.", {
        count: summary.missingAssets,
      }),
    );
  }
  const unreachable = summary.unreachableLocations.length + summary.offlineRepositories.length > 0;
  const reachableSentence = unreachable
    ? null
    : summary.freeBytes !== null
      ? t(
          "storagePanel.status.reachableWithFree",
          "All storage is reachable, with {{free}} free.",
          {
            free: formatBytes(summary.freeBytes, 1),
          },
        )
      : t("storagePanel.status.reachable", "All storage is reachable.");

  const caption = observed
    ? t("storagePanel.status.checked", "Checked {{time}}.", {
        time: formatRelativeTime(observed, i18n.language),
      })
    : undefined;

  const status = viewQuery.isLoading ? (
    <StatusSentence tone="busy">
      {t("storagePanel.status.checking", "Checking storage.")}
    </StatusSentence>
  ) : viewQuery.isError ? (
    <StatusSentence tone="attention">
      {t("storagePanel.status.unknown", "Storage could not be checked.")}
    </StatusSentence>
  ) : noStorage ? (
    <StatusSentence tone="ok" caption={caption}>
      {t("storagePanel.status.none", "No Storage Location is registered yet.")}
    </StatusSentence>
  ) : (
    <StatusSentence tone={clauses.length > 0 ? "attention" : "ok"} caption={caption}>
      {clauses.length > 0 ? <b>{clauses[0]}</b> : null}
      {clauses.length > 1 ? ` ${clauses.slice(1).join(" ")}` : null}
      {clauses.length > 0 && reachableSentence ? " " : null}
      {reachableSentence}
    </StatusSentence>
  );

  const header = (
    <PageHeader
      title={t("storagePanel.title", "Storage")}
      actions={
        <>
          <Menu
            align="end"
            trigger={
              <IconButton
                label={t("storagePanel.moreActions", "More storage actions")}
                icon={<MoreHorizontal />}
              />
            }
          >
            <MenuItem icon={<FolderOpen aria-hidden />} onSelect={() => setIsCandidateOpen(true)}>
              {t("manage.repositories.openExisting", "Open Existing Repository")}
            </MenuItem>
            <MenuItem icon={<FolderCheck aria-hidden />} onSelect={openAuthorizeLocation}>
              {t("storagePanel.authorize", "Authorize Storage Location")}
            </MenuItem>
            <MenuItem
              icon={<Download aria-hidden />}
              disabled={supportBundle.isFetching}
              onSelect={() => void supportBundle.refetch()}
            >
              {t("storagePanel.action.supportBundle", "Download support bundle")}
            </MenuItem>
            {maintenance ? (
              <>
                <MenuSeparator />
                <MenuLabel>{t("storagePanel.maintenance", "Maintenance")}</MenuLabel>
                <MenuItem
                  icon={<CalendarRange aria-hidden />}
                  disabled={maintenance.isRebuildingEvents}
                  onSelect={maintenance.rebuildEvents}
                >
                  {t("manage.repositories.rebuildEvents", "Rebuild events")}
                </MenuItem>
                <MenuItem
                  icon={<Users aria-hidden />}
                  disabled={maintenance.isRebuildingPeople}
                  onSelect={maintenance.rebuildPeople}
                >
                  {t("manage.repositories.rebuildPeople", "Rebuild people")}
                </MenuItem>
              </>
            ) : null}
          </Menu>
          <Button variant="ink" leadingIcon={<FolderPlus />} onClick={() => setIsCreateOpen(true)}>
            {t("storagePanel.action.addRepository", "Add Repository")}
          </Button>
        </>
      }
    />
  );

  const sectionStatus = viewQuery.isLoading
    ? "loading"
    : viewQuery.isError
      ? "error"
      : noStorage
        ? "empty"
        : "ready";

  return (
    <>
      <LedgerPage
        kind="status"
        header={header}
        status={status}
        attention={
          attentionRows.length > 0 ? <AttentionGroup>{attentionRows}</AttentionGroup> : undefined
        }
      >
        {pendingCount > 0 ? (
          <Alert tone="neutral">
            {t(
              "storagePanel.pendingHostActions",
              "{{count}} storage request(s) are waiting for approval in the Desktop app.",
              { count: pendingCount },
            )}
          </Alert>
        ) : null}

        <Section
          label={t("storagePanel.locations.label", "Storage Locations")}
          description={t(
            "storagePanel.locations.description",
            "Where original files live. Lumilio never moves or alters them.",
          )}
        >
          <CollectionState
            status={sectionStatus}
            empty={
              <EmptyState
                icon="storage-location"
                title={t("storagePanel.empty.title", "No Repositories yet")}
                sentence={t(
                  "storagePanel.empty.sentence",
                  "Add a Repository to choose where your original files live.",
                )}
              />
            }
            error={{
              message: t("storagePanel.loadFailed", "Storage view could not be loaded."),
              onRetry: () => void viewQuery.refetch(),
            }}
          >
            <div className="flex flex-col gap-4">
              {model.locations.map((group) => (
                <StorageLocationSection
                  key={group.id}
                  group={group}
                  facts={factsFor(group.id)}
                  onCommand={onCommand}
                  nativeHostAvailable={nativeHostAvailable}
                  scanningIds={scanningIds}
                  onAddRepository={() => {
                    setCreateStorageLocationId(group.id);
                    setIsCreateOpen(true);
                  }}
                  onRemoveLocation={() =>
                    setRemoveLocation({
                      id: group.id,
                      entityType: "storage_location",
                      kind: group.kind,
                      rawName: group.name,
                      path: factsFor(group.id).path ?? "",
                      repository_count: group.repositories.length,
                      can_remove: group.canRemove,
                    })
                  }
                  onReconnectLocation={() =>
                    setHostAction({ kind: "locate_storage_location", storageLocationId: group.id })
                  }
                />
              ))}
            </div>
          </CollectionState>
        </Section>

        {sectionStatus === "ready" && model.unlinked.length > 0 ? (
          <Section
            label={t("storagePanel.unlinked.title", "Repositories without a Storage Location")}
            description={t(
              "storagePanel.unlinked.description",
              "Their Storage Location is not registered here. Files are untouched; reconnecting or locating them restores access.",
            )}
          >
            <Group
              aria-label={t(
                "storagePanel.unlinked.title",
                "Repositories without a Storage Location",
              )}
              columns={columns}
              nameLabel={t("storagePanel.column.name", "Repository")}
            >
              <RepositoryRows
                rows={model.unlinked}
                onCommand={onCommand}
                nativeHostAvailable={nativeHostAvailable}
                scanningIds={scanningIds}
              />
            </Group>
          </Section>
        ) : null}

        <Section
          label={t("storagePanel.activity.label", "Activity")}
          description={t("storagePanel.activity.description", "What changed, in plain words.")}
        >
          <ActivityLog view={model} />
        </Section>
      </LedgerPage>

      <ConfirmDialog
        open={lifecycleAction !== null}
        onOpenChange={(open) => {
          if (!open) setLifecycleAction(null);
        }}
        tone="danger"
        title={
          lifecycleAction?.kind === "emptyTrash"
            ? t("storagePanel.lifecycle.emptyTrashTitle", "Empty the trash of {{name}}?", {
                name: lifecycleAction.row.name,
              })
            : t(
                "storagePanel.lifecycle.removeMissingTitle",
                "Remove the missing items of {{name}}?",
                { name: lifecycleAction?.row.name ?? "" },
              )
        }
        description={
          lifecycleAction?.kind === "emptyTrash"
            ? t(
                "assets.lifecycle.emptyWarning",
                "All trashed files in this scope will be permanently deleted, including trashed copies of active assets. Other copies are kept. Assets with no remaining entry and their metadata are removed. This cannot be undone.",
              )
            : t(
                "assets.lifecycle.missingWarning",
                "Missing entries will be removed. Assets with no remaining copy and their metadata will be removed. No files are deleted. If a file returns later, it is imported as new.",
              )
        }
        confirmLabel={
          lifecycleAction?.kind === "emptyTrash"
            ? t("storagePanel.lifecycle.emptyTrashConfirm", "Empty trash of {{name}}", {
                name: lifecycleAction.row.name,
              })
            : t("storagePanel.lifecycle.removeMissingConfirm", "Remove missing assets of {{name}}", {
                name: lifecycleAction?.row.name ?? "",
              })
        }
        pending={lifecyclePending}
        error={lifecycleFailure ? <Alert tone="danger">{lifecycleFailure}</Alert> : undefined}
        onConfirm={() => void confirmLifecycle()}
      />

      <AddRepositoryModal
        isOpen={isCreateOpen}
        onClose={() => {
          setIsCreateOpen(false);
          setCreateStorageLocationId(undefined);
        }}
        canRequestStorageLocation={nativeHostAvailable}
        onRequestStorageLocation={() => setHostAction({ kind: "authorize_storage_location" })}
        showServerCandidates={!nativeHostAvailable}
        initialStorageLocationId={createStorageLocationId}
        onRecoveryRequired={(recovery) => {
          // A create found a Repository already at the target. Continue in the
          // journey that can open it, keeping the Storage Location and folder.
          if (recovery.conflictType === "repository_marker_invalid") {
            showMessage(
              "error",
              t(
                "manage.repositories.review.markerInvalid",
                "The folder holds a Repository marker that needs attention. Open the Storage page diagnostics or choose another folder.",
              ),
            );
            return;
          }
          if (nativeHostAvailable) {
            setHostAction({
              kind: "open_repository",
              storageLocationId: recovery.storageLocationId,
              repositoryId: recovery.repositoryId,
            });
            return;
          }
          setCandidateFocus(recovery.directoryName);
          setIsCandidateOpen(true);
        }}
      />
      <RepositoryCandidateModal
        isOpen={isCandidateOpen}
        focusDirectoryName={candidateFocus}
        onClose={() => {
          setIsCandidateOpen(false);
          setCandidateFocus(undefined);
        }}
      />
      <NativeHostActionModal
        isOpen={hostAction != null}
        kind={hostAction?.kind ?? "open_repository"}
        storageLocationId={hostAction?.storageLocationId}
        repositoryId={hostAction?.repositoryId}
        onClose={() => setHostAction(null)}
      />
      <RemoveStorageLocationModal
        root={removeLocation}
        isOpen={removeLocation != null}
        onClose={() => setRemoveLocation(null)}
      />
      {renameRepository ? (
        <RenameRepositoryModal
          repository={renameRepository}
          isOpen
          onClose={() => setRenameRepository(null)}
        />
      ) : null}
      {removeRepository ? (
        <RemoveRepositoryModal
          repository={removeRepository}
          isOpen
          onClose={() => setRemoveRepository(null)}
        />
      ) : null}
      {cloudRepository ? (
        <CloudSourcesModal
          repositoryId={cloudRepository.id}
          repositoryName={cloudRepository.rawName}
          isOpen
          onClose={() => setCloudRepository(null)}
        />
      ) : null}
      {verificationHistoryRepository ? (
        <VerificationHistoryModal
          repositoryId={verificationHistoryRepository.id}
          repositoryName={verificationHistoryRepository.name}
          isOpen
          onClose={() => setVerificationHistoryRepository(null)}
        />
      ) : null}
      {recoveryRepository ? (
        <RecoveryInventoryModal
          repositoryId={recoveryRepository.id}
          repositoryName={recoveryRepository.name}
          isOpen
          onClose={() => setRecoveryRepository(null)}
        />
      ) : null}
      <RepositoryDetailsDialog
        repository={detailsRepository}
        displayName={detailsRepository ? repositoryName(detailsRepository) : ""}
        onClose={() => setDetailsRepository(null)}
      />
    </>
  );
}
