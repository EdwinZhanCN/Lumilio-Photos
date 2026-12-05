import { useMemo, useState } from "react";
import { ErrorBoundary } from "react-error-boundary";
import { Ban, Clock, Copy, Trash2 } from "lucide-react";
import {
  Badge,
  Button,
  ConfirmDialog,
  MenuItem,
  MenuSeparator,
  Tabs,
  type TabItem,
} from "@lumilio/ui";
import { LedgerPage, PageHeader } from "@/components/page";
import { Group, Row, Timestamp, type GroupColumn } from "@/components/ledger";
import { CollectionState, EmptyState } from "@/components/collection";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useMessage } from "@/features/notifications";
import { copyText } from "@/lib/clipboard";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { shareLinkAddress } from "../../api/shareLinkAddress";
import { useShareLinks, type ShareLinkDTO } from "../../api/useShareLinks";
import { shareLinkState, type ShareLinkState } from "../../model/shareLinkState";

type StateFilter = "all" | ShareLinkState;
type PendingAction = { kind: "revoke" | "delete"; link: ShareLinkDTO };

const SOURCE_LABEL_KEYS: Record<string, string> = {
  asset_snapshot: "share.manage.source.assetSnapshot",
  album: "share.manage.source.album",
  person: "share.manage.source.person",
  utility_query: "share.manage.source.utilityQuery",
  pin: "share.manage.source.pin",
};

function SharedLinksContent() {
  const { t } = useI18n();
  const showMessage = useMessage();
  useBreadcrumbs([
    { label: t("collections.sections.utilities", "Utilities"), to: "/collections/utilities" },
    { label: t("share.manage.pageTitle", "Shared links") },
  ]);

  const { links, isLoading, error, refetch, revokeShareLink, deleteShareLink, updateShareLink } =
    useShareLinks();
  const [filter, setFilter] = useState<StateFilter>("all");
  const [pendingId, setPendingId] = useState<string | null>(null);
  const [confirming, setConfirming] = useState<PendingAction | null>(null);
  const [confirmError, setConfirmError] = useState<string | null>(null);

  const rows = useMemo(() => links.map((link) => ({ link, state: shareLinkState(link) })), [links]);
  const counts = useMemo(() => {
    const result: Record<StateFilter, number> = {
      all: rows.length,
      active: 0,
      expired: 0,
      revoked: 0,
    };
    for (const row of rows) result[row.state] += 1;
    return result;
  }, [rows]);
  const visible = useMemo(
    () => (filter === "all" ? rows : rows.filter((row) => row.state === filter)),
    [rows, filter],
  );
  const addressesKnown = useMemo(() => links.some((link) => shareLinkAddress(link)), [links]);

  const tabs: TabItem[] = [
    { value: "all", label: t("share.manage.filters.all", "All"), count: counts.all },
    { value: "active", label: t("share.manage.filters.active", "Active"), count: counts.active },
    {
      value: "expired",
      label: t("share.manage.filters.expired", "Expired"),
      count: counts.expired,
    },
    {
      value: "revoked",
      label: t("share.manage.filters.revoked", "Revoked"),
      count: counts.revoked,
    },
  ];

  const status = isLoading
    ? "loading"
    : error
      ? "error"
      : links.length === 0
        ? "empty"
        : visible.length === 0
          ? "filtered-empty"
          : "ready";

  const nameOf = (link: ShareLinkDTO) => link.title || t("share.manage.untitled", "Untitled link");

  const handleCopy = async (link: ShareLinkDTO) => {
    const address = shareLinkAddress(link);
    if (!address) return;
    try {
      await copyText(address);
      showMessage("success", t("share.create.copied", "Link copied"));
    } catch (copyError) {
      console.error("Failed to copy share link:", copyError);
      showMessage("error", t("share.create.copyError", "Could not copy the link."));
    }
  };

  const handleExtend = async (link: ShareLinkDTO) => {
    if (!link.share_id) return;
    setPendingId(link.share_id);
    try {
      await updateShareLink(link.share_id, { extend_days: 30 });
      showMessage("success", t("share.manage.extendSuccess", "Extended by 30 days."));
    } catch (extendError) {
      console.error("Failed to extend share link:", extendError);
      showMessage(
        "error",
        localizeAPIProblem(
          extendError,
          t,
          t("share.manage.extendError", "Failed to extend share link."),
        ),
      );
    } finally {
      setPendingId(null);
    }
  };

  const handleConfirm = async () => {
    if (!confirming?.link.share_id) return;
    const { kind, link } = confirming;
    setPendingId(link.share_id!);
    setConfirmError(null);
    try {
      if (kind === "revoke") {
        await revokeShareLink(link.share_id!);
        showMessage("success", t("share.manage.revokeSuccess", "Share link revoked."));
      } else {
        await deleteShareLink(link.share_id!);
        showMessage("success", t("share.manage.deleteSuccess", "Share link deleted."));
      }
      setConfirming(null);
    } catch (actionError) {
      console.error(`Failed to ${kind} share link:`, actionError);
      setConfirmError(
        localizeAPIProblem(
          actionError,
          t,
          kind === "revoke"
            ? t("share.manage.revokeError", "Failed to revoke share link.")
            : t("share.manage.deleteError", "Failed to delete share link."),
        ),
      );
    } finally {
      setPendingId(null);
    }
  };

  const columns: GroupColumn[] = [
    { label: t("share.manage.columns.kind", "Kind") },
    { label: t("share.manage.columns.assets", "Assets"), align: "right", width: 72 },
    ...(addressesKnown ? [{ label: t("share.manage.columns.link", "Link"), width: 220 }] : []),
    { label: t("share.manage.columns.expires", "Expires"), width: 120 },
  ];

  return (
    <LedgerPage
      header={
        <PageHeader
          title={t("share.manage.pageTitle", "Shared links")}
          count={isLoading ? undefined : links.length}
        />
      }
    >
      <div className="flex flex-col gap-4">
        {links.length > 0 ? (
          <Tabs
            aria-label={t("share.manage.filters.label", "Link state")}
            value={filter}
            onValueChange={(value) => setFilter(value as StateFilter)}
            tabs={tabs}
          />
        ) : null}
        <CollectionState
          status={status}
          empty={
            <EmptyState
              icon="shared-links"
              title={t("share.manage.emptyTitle", "No shared links yet")}
              sentence={t(
                "share.manage.emptyDescription",
                "Choose assets, an album or a person and share them to create a link.",
              )}
            />
          }
          filteredEmpty={{
            onClear: () => setFilter("all"),
            title: t("share.manage.filteredEmptyTitle", "No links in this state"),
            sentence: t("share.manage.filteredEmptySentence", "No shared link is in this state."),
          }}
          error={{
            message: localizeAPIProblem(
              error,
              t,
              t("share.manage.loadError", "Shared links could not be loaded."),
            ),
            onRetry: () => void refetch(),
          }}
        >
          <Group
            columns={columns}
            nameLabel={t("share.manage.columns.shared", "Shared")}
            aria-label={t("share.manage.pageTitle", "Shared links")}
          >
            {visible.map(({ link, state }) => {
              const address = shareLinkAddress(link);
              const sourceKey = link.source_kind ? SOURCE_LABEL_KEYS[link.source_kind] : undefined;
              const cells = [
                sourceKey ? <Badge>{t(sourceKey, String(link.source_kind))}</Badge> : null,
                <span className="tabular-nums" key="assets">
                  {(link.asset_count ?? 0).toLocaleString()}
                </span>,
                ...(addressesKnown
                  ? [
                      address ? (
                        <span className="min-w-0 truncate font-mono text-mono" key="link">
                          {address}
                        </span>
                      ) : null,
                    ]
                  : []),
                link.expires_at ? (
                  <Timestamp value={link.expires_at} key="expires" />
                ) : (
                  <span className="text-fg-muted" key="expires">
                    {t("share.manage.never", "Never")}
                  </span>
                ),
              ];
              const pending = pendingId === link.share_id;
              return (
                <Row
                  key={link.share_id}
                  name={nameOf(link)}
                  cells={cells}
                  state={
                    state === "expired" ? (
                      <Badge tone="warning" icon={<Clock />}>
                        {t("share.manage.filters.expired", "Expired")}
                      </Badge>
                    ) : state === "revoked" ? (
                      <Badge icon={<Ban />}>{t("share.manage.filters.revoked", "Revoked")}</Badge>
                    ) : undefined
                  }
                  action={
                    address && state === "active" ? (
                      <Button
                        size="sm"
                        leadingIcon={<Copy />}
                        onClick={() => void handleCopy(link)}
                      >
                        {t("common.copy", "Copy")}
                      </Button>
                    ) : undefined
                  }
                  menu={
                    <>
                      {state === "active" ? (
                        <MenuItem
                          icon={<Clock />}
                          disabled={pending}
                          onSelect={() => void handleExtend(link)}
                        >
                          {t("share.manage.actions.extend", "Extend by 30 days")}
                        </MenuItem>
                      ) : null}
                      {state === "active" ? <MenuSeparator /> : null}
                      {state === "active" ? (
                        <MenuItem
                          danger
                          icon={<Ban />}
                          onSelect={() => {
                            setConfirmError(null);
                            setConfirming({ kind: "revoke", link });
                          }}
                        >
                          {t("share.manage.actions.revoke", "Revoke")}
                        </MenuItem>
                      ) : (
                        <MenuItem
                          danger
                          icon={<Trash2 />}
                          onSelect={() => {
                            setConfirmError(null);
                            setConfirming({ kind: "delete", link });
                          }}
                        >
                          {t("share.manage.actions.delete", "Delete")}
                        </MenuItem>
                      )}
                    </>
                  }
                />
              );
            })}
          </Group>
          {!addressesKnown ? (
            <p className="pt-3 text-caption text-fg-muted">
              {t(
                "share.manage.addressNote",
                "A link is shown once, when it is created. To share it again, create a new link.",
              )}
            </p>
          ) : null}
        </CollectionState>
      </div>

      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(open) => {
          if (!open) setConfirming(null);
        }}
        tone="danger"
        pending={pendingId !== null && confirming?.link.share_id === pendingId}
        title={
          confirming?.kind === "delete"
            ? t("share.manage.delete.title", {
                name: confirming ? nameOf(confirming.link) : "",
                defaultValue: "Delete the link to {{name}}?",
              })
            : t("share.manage.revoke.title", {
                name: confirming ? nameOf(confirming.link) : "",
                defaultValue: "Revoke the link to {{name}}?",
              })
        }
        description={
          confirming?.kind === "delete"
            ? t("share.manage.delete.description", "It will be removed from this list.")
            : t(
                "share.manage.revoke.description",
                "People with the link will no longer be able to open it.",
              )
        }
        confirmLabel={
          confirming?.kind === "delete"
            ? t("share.manage.delete.confirm", "Delete link")
            : t("share.manage.revoke.confirm", "Revoke link")
        }
        error={
          confirmError ? (
            <p role="alert" className="text-caption text-danger">
              {confirmError}
            </p>
          ) : undefined
        }
        onConfirm={() => void handleConfirm()}
      />
    </LedgerPage>
  );
}

export default function SharedLinks() {
  const { t } = useI18n();
  return (
    <ErrorBoundary
      fallbackRender={({ resetErrorBoundary }) => (
        <LedgerPage header={<PageHeader title={t("share.manage.pageTitle", "Shared links")} />}>
          <EmptyState
            title={t("share.manage.crashTitle", "This page could not be shown.")}
            action={<Button onClick={resetErrorBoundary}>{t("common.retry", "Retry")}</Button>}
          />
        </LedgerPage>
      )}
    >
      <SharedLinksContent />
    </ErrorBoundary>
  );
}
