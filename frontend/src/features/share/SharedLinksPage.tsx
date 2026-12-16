// web/'s Shared links page: the owner's links with their state, extended,
// revoked or deleted from each row's menu. A link's address is shown once,
// when it is created (the Server keeps an HMAC of the token), so the list has
// no Link column and no Copy action, as in web/.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Empty, Heading, Icon, IconButton, Spinner } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { ConfirmDialog, Menu } from "lumilio-ui/overlays";
import { effectiveLanguage } from "../../lib/preferences";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { formatDateTime } from "../repositories/storage/time";
import { deleteShareLink, extendShareLink, listShareLinks, revokeShareLink, shareLinkState, type ShareLink, type ShareLinkState } from "./api";

const SOURCE_LABEL_KEYS = {
  asset_snapshot: "share.manage.source.assetSnapshot",
  album: "share.manage.source.album",
  person: "share.manage.source.person",
  utility_query: "share.manage.source.utilityQuery",
  pin: "share.manage.source.pin",
} as const;

export function SharedLinksPage() {
  const links = signal<ShareLink[] | null>(null);
  const failure = signal("");
  const filter = signal<"all" | ShareLinkState>("all");
  const confirming = signal<{ kind: "revoke" | "delete"; link: ShareLink } | null>(null);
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

  async function run(action: () => Promise<void>, success: string, fallback: string) {
    try {
      await action();
      toast(success, { tone: "success" });
    } catch (error) {
      toast(localizeAPIProblem(error, fallback), { tone: "danger" });
    }
    refresh();
  }
  function confirm() {
    const target = confirming();
    if (!target) return;
    if (target.kind === "revoke") void run(() => revokeShareLink(target.link.share_id), t("share.manage.revokeSuccess"), t("share.manage.revokeError"));
    else void run(() => deleteShareLink(target.link.share_id), t("share.manage.deleteSuccess"), t("share.manage.deleteError"));
  }

  return (
    <View class="flex-1 gap-4">
      <View class="flex-row items-center gap-2">
        <View class="flex-1">
          <Heading level={1}>{t("share.manage.pageTitle")}</Heading>
        </View>
        {(links() ?? []).length > 0 ? (
          <SegmentedControl
            label={t("share.manage.filters.label")}
            value={filter()}
            onChange={(value) => filter.set(value as "all" | ShareLinkState)}
            options={[
              { value: "all", title: `${t("share.manage.filters.all")} ${rows().length}` },
              { value: "active", title: `${t("share.manage.filters.active")} ${count("active")}` },
              { value: "expired", title: `${t("share.manage.filters.expired")} ${count("expired")}` },
              { value: "revoked", title: `${t("share.manage.filters.revoked")} ${count("revoked")}` },
            ]}
          />
        ) : null}
      </View>
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={refresh} />}>{failure()}</Alert>
      ) : links() === null ? (
        <Spinner label={t("common.loading")} />
      ) : links()!.length === 0 ? (
        <Empty icon="shared-links" title={t("share.manage.emptyTitle")} description={t("share.manage.emptyDescription")} />
      ) : visible().length === 0 ? (
        <Empty title={t("share.manage.filteredEmptyTitle")} description={t("share.manage.filteredEmptySentence")} />
      ) : (
        <View class="gap-3">
          <View role="table" accessibilityLabel={t("share.manage.pageTitle")} class="overflow-hidden rounded-lg border border-border">
            <View role="row" class="flex-row items-center gap-4 bg-bg-sunken px-3.5 py-2">
              <View role="columnheader" class="min-w-0 flex-1"><Text class="text-xs text-fg-subtle">{t("share.manage.columns.shared")}</Text></View>
              <View role="columnheader" class="w-32"><Text class="text-xs text-fg-subtle">{t("share.manage.columns.kind")}</Text></View>
              <View role="columnheader" class="w-16 items-end"><Text class="text-xs text-fg-subtle">{t("share.manage.columns.assets")}</Text></View>
              <View role="columnheader" class="w-40"><Text class="text-xs text-fg-subtle">{t("share.manage.columns.expires")}</Text></View>
              <View role="columnheader" class="w-7" />
            </View>
            {visible().map(({ link, state }) => (
              <View role="row" testID={`share-link-${link.share_id}`} class="flex-row items-center gap-4 border-t border-border px-3.5 py-2.5">
                <View role="cell" class="min-w-0 flex-1 flex-row items-center gap-2">
                  <Text class="text-sm font-medium text-fg">{nameOf(link)}</Text>
                  {state === "expired" ? <Badge>{t("share.manage.filters.expired")}</Badge> : null}
                  {state === "revoked" ? <Badge>{t("share.manage.filters.revoked")}</Badge> : null}
                </View>
                <View role="cell" class="w-32">
                  <Badge>{t(SOURCE_LABEL_KEYS[link.source_kind])}</Badge>
                </View>
                <View role="cell" class="w-16 items-end">
                  <Text class="text-sm text-fg">{String(link.asset_count ?? 0)}</Text>
                </View>
                <View role="cell" class="w-40">
                  <Text class="text-sm text-fg-muted">{link.expires_at ? formatDateTime(link.expires_at, effectiveLanguage()) : t("share.manage.never")}</Text>
                </View>
                <View role="cell" class="w-7">
                  <Menu
                    trigger={<IconButton size="sm" label={t("common.moreActions")} icon={<Icon name="lucide/ellipsis" />} onPress={() => undefined} />}
                    items={[
                      ...(state === "revoked" ? [] : [{ id: "extend", label: t("share.manage.actions.extend") }]),
                      ...(state === "active" ? [{ id: "revoke", label: t("share.manage.actions.revoke") }] : []),
                      { id: "delete", label: t("share.manage.actions.delete"), destructive: true, separatorBefore: true },
                    ]}
                    onSelect={(id) => {
                      if (id === "extend") void run(() => extendShareLink(link.share_id), t("share.manage.extendSuccess"), t("share.manage.extendError"));
                      else confirming.set({ kind: id as "revoke" | "delete", link });
                    }}
                  />
                </View>
              </View>
            ))}
          </View>
          <Text class="text-xs text-fg-muted">{t("share.manage.addressNote")}</Text>
        </View>
      )}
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
        onConfirm={confirm}
        onClose={() => confirming.set(null)}
      />
    </View>
  );
}
