// web/'s Shared links page (SharedLinksFlow): a LedgerPage with the count of
// the owner's links, Tabs that filter by state (each with its count), and one
// tabular Group of the links with their address, kind, assets and expiry.
// Copy is an active link's action, and its menu extends or revokes it. An
// expired or a revoked one has no address: the first can be extended, which
// gives it back, and both can be deleted.
import { ErrorBoundary, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Badge, Button } from "lumilio-ui";
import { LedgerPage, PageHeader } from "../../components/page";
import { Group, Row, Timestamp } from "../../components/ledger";
import { CollectionState, EmptyState, type CollectionStatus } from "../../components/collection";
import { Tabs } from "lumilio-ui/controls";
import { ConfirmDialog, type MenuEntry } from "lumilio-ui/overlays";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { copyText } from "../../platform/clipboard";
import { LinkReach } from "./LinkReach";
import { deleteShareLink, extendShareLink, listShareLinks, revokeShareLink, shareLinkState, shareUrls, type ShareLink, type ShareLinkState } from "./api";

const SOURCE_LABEL_KEYS = {
  asset_snapshot: "share.manage.source.assetSnapshot",
  album: "share.manage.source.album",
  person: "share.manage.source.person",
  utility_query: "share.manage.source.utilityQuery",
  pin: "share.manage.source.pin",
} as const;

type StateFilter = "all" | ShareLinkState;

function SharedLinksContent() {
  useBreadcrumbs(() => [{ label: t("collections.sections.utilities"), to: "/collections/utilities" }, { label: t("share.manage.pageTitle") }]);
  const links = signal<ShareLink[] | null>(null);
  const failure = signal("");
  const filter = signal<StateFilter>("all");
  const pendingId = signal<string | null>(null);
  const confirming = signal<{ kind: "revoke" | "delete"; link: ShareLink } | null>(null);
  const confirmFailure = signal("");
  const refresh = () =>
    void listShareLinks().then(
      (list) => {
        links.set(list);
        failure.set("");
      },
      (error) => failure.set(localizeAPIProblem(error, t("share.manage.loadError"))),
    );
  refresh();
  const nameOf = (link: ShareLink) => link.title || t("share.manage.untitled");
  const rows = () => (links() ?? []).map((link) => ({ link, state: shareLinkState(link) }));
  const visible = () => rows().filter((row) => filter() === "all" || row.state === filter());
  const count = (state: ShareLinkState) => rows().filter((row) => row.state === state).length;

  async function copy(token: string) {
    const copied = await copyText(shareUrls.publicShareUrl(token)).catch(() => false);
    toast(copied ? t("share.create.copied") : t("share.create.copyError"), { tone: copied ? "success" : "danger" });
  }
  async function extend(link: ShareLink) {
    pendingId.set(link.share_id);
    try {
      await extendShareLink(link.share_id);
      toast(t("share.manage.extendSuccess"), { tone: "success" });
      refresh();
    } catch (error) {
      toast(localizeAPIProblem(error, t("share.manage.extendError")), { tone: "danger" });
    } finally {
      pendingId.set(null);
    }
  }
  /** web/'s handleConfirm: success closes the dialog; a failure stays inside it. */
  async function confirm() {
    const target = confirming();
    if (!target) return;
    pendingId.set(target.link.share_id);
    confirmFailure.set("");
    try {
      if (target.kind === "revoke") {
        await revokeShareLink(target.link.share_id);
        toast(t("share.manage.revokeSuccess"), { tone: "success" });
      } else {
        await deleteShareLink(target.link.share_id);
        toast(t("share.manage.deleteSuccess"), { tone: "success" });
      }
      refresh();
    } catch (error) {
      confirmFailure.set(localizeAPIProblem(error, target.kind === "revoke" ? t("share.manage.revokeError") : t("share.manage.deleteError")));
      throw error;
    } finally {
      pendingId.set(null);
    }
  }
  const menu = (state: ShareLinkState, link: ShareLink): MenuEntry[] =>
    state === "active"
      ? [
          { id: "extend", label: t("share.manage.actions.extend"), icon: "lucide/clock", disabled: pendingId() === link.share_id },
          { id: "revoke", label: t("share.manage.actions.revoke"), icon: "lucide/ban", destructive: true, separatorBefore: true },
        ]
      : [
          ...(state === "expired" ? [{ id: "extend", label: t("share.manage.actions.extend"), icon: "lucide/clock" as const, disabled: pendingId() === link.share_id }] : []),
          { id: "delete", label: t("share.manage.actions.delete"), icon: "lucide/trash-2", destructive: true, separatorBefore: state === "expired" },
        ];

  const status = (): CollectionStatus => (failure() ? "error" : links() === null ? "loading" : links()!.length === 0 ? "empty" : visible().length === 0 ? "filtered-empty" : "ready");
  return (
    <LedgerPage header={<PageHeader title={t("share.manage.pageTitle")} count={links() === null ? undefined : links()!.length} />}>
      <View class="gap-4">
        <If when={(links() ?? []).length > 0}>
          <LinkReach />
          <Tabs
            label={t("share.manage.filters.label")}
            value={filter()}
            onChange={(value) => filter.set(value as StateFilter)}
            options={[
              { value: "all", title: t("share.manage.filters.all"), count: rows().length },
              { value: "active", title: t("share.manage.filters.active"), count: count("active") },
              { value: "expired", title: t("share.manage.filters.expired"), count: count("expired") },
              { value: "revoked", title: t("share.manage.filters.revoked"), count: count("revoked") },
            ]}
          />
        </If>
        <CollectionState
          status={status()}
          empty={<EmptyState icon="shared-links" title={t("share.manage.emptyTitle")} sentence={t("share.manage.emptyDescription")} />}
          filteredEmpty={{ onClear: () => filter.set("all"), title: t("share.manage.filteredEmptyTitle"), sentence: t("share.manage.filteredEmptySentence") }}
          error={{ message: failure(), onRetry: refresh }}
        >
          <View>
            <Group
              label={t("share.manage.pageTitle")}
              nameLabel={t("share.manage.columns.shared")}
              columns={[
                { label: t("share.manage.columns.link"), width: 160 },
                { label: t("share.manage.columns.kind") },
                { label: t("share.manage.columns.assets"), align: "right", width: 72 },
                { label: t("share.manage.columns.expires"), width: 120 },
              ]}
            >
              <Each of={visible()} key={(row) => row.link.share_id}>
                {(row) => (
                  <Row
                    testID={`share-link-${row().link.share_id}`}
                    name={nameOf(row().link)}
                    state={
                      row().state === "expired" ? (
                        <Badge tone="warning" icon="lucide/clock">
                          {t("share.manage.filters.expired")}
                        </Badge>
                      ) : row().state === "revoked" ? (
                        <Badge icon="lucide/ban">{t("share.manage.filters.revoked")}</Badge>
                      ) : row().link.password_set ? (
                        <Badge icon="lucide/lock">{t("share.manage.password")}</Badge>
                      ) : null
                    }
                    cells={[
                      row().link.token ? <Text class="min-w-0 flex-1 truncate font-mono text-xs text-fg-muted">{`/s/${row().link.token}`}</Text> : null,
                      SOURCE_LABEL_KEYS[row().link.source_kind] ? <Badge>{t(SOURCE_LABEL_KEYS[row().link.source_kind])}</Badge> : null,
                      (row().link.asset_count ?? 0).toLocaleString(),
                      row().link.expires_at ? <Timestamp value={row().link.expires_at} /> : <Text class="text-sm text-fg-muted">{t("share.manage.never")}</Text>,
                    ]}
                    action={
                      row().link.token ? <Button size="sm" variant="ghost" leadingIcon="lucide/copy" label={t("share.manage.actions.copy")} onPress={() => void copy(row().link.token!)} /> : null
                    }
                    menu={menu(row().state, row().link)}
                    onMenuSelect={(id) => {
                      const link = row().link;
                      if (id === "extend") void extend(link);
                      else {
                        confirmFailure.set("");
                        confirming.set({ kind: id as "revoke" | "delete", link });
                      }
                    }}
                  />
                )}
              </Each>
            </Group>
          </View>
        </CollectionState>
      </View>
      <ConfirmDialog
        open={confirming() !== null}
        destructive
        title={
          confirming()?.kind === "delete"
            ? t("share.manage.delete.title", { name: confirming() ? nameOf(confirming()!.link) : "" })
            : t("share.manage.revoke.title", { name: confirming() ? nameOf(confirming()!.link) : "" })
        }
        description={confirming()?.kind === "delete" ? t("share.manage.delete.description") : t("share.manage.revoke.description")}
        confirmLabel={confirming()?.kind === "delete" ? t("share.manage.delete.confirm") : t("share.manage.revoke.confirm")}
        cancelLabel={t("common.cancel")}
        error={confirmFailure() || undefined}
        onConfirm={confirm}
        onClose={() => confirming.set(null)}
      />
    </LedgerPage>
  );
}

/** web/'s Shared links route: the page, or a note with Retry when it cannot be shown. */
export function SharedLinksPage() {
  return (
    <ErrorBoundary
      fallback={(_error, reset) => (
        <LedgerPage header={<PageHeader title={t("share.manage.pageTitle")} />}>
          <EmptyState title={t("share.manage.crashTitle")} action={<Button label={t("common.retry")} onPress={reset} />} />
        </LedgerPage>
      )}
    >
      <SharedLinksContent />
    </ErrorBoundary>
  );
}
