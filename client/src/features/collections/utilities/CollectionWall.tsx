// The walls web/ shows for a filter: Favourites (LikedFlow, liked assets,
// with Remove from Favourites for a selection) and a utility classifier's
// view (UtilityClassifierFlow, its zero-shot tag, with the tag's count in
// the browse scope). The Assets page with a constraint, under a PageHeader.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { ConfirmDialog } from "lumilio-ui/overlays";
import { PageHeader } from "../../../components/page";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { tn } from "../../../lib/i18n";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";
import { AssetsPage } from "../../assets";
import { useTagAssetCount } from "../tags/api";
import { findUtilityClassifier } from "./classifiers";

/** web/'s unlike bulk action: each selected asset leaves Favourites. */
async function unlike(assetIds: string[]): Promise<void> {
  await Promise.all(
    assetIds.map(async (id) => {
      const { response, error } = await api.PUT("/api/v1/assets/{id}/like", { params: { path: { id } }, body: { liked: false } });
      if (!response.ok) throw error ?? new Error("unlike failed");
    }),
  );
}

export function LikedPage(props: { path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const title = () => t("collections.utilities.liked.title");
  useBreadcrumbs(() => [{ label: title() }]);
  const removing = signal<{ ids: string[]; done: () => void } | null>(null);
  async function remove() {
    const target = removing();
    if (!target) return;
    try {
      await unlike(target.ids);
    } catch (error) {
      toast(t("collections.utilities.liked.messages.unlikeError"), { tone: "danger" });
      throw error;
    }
    target.done();
    toast(tn("collections.utilities.liked.messages.unlikeSuccess", target.ids.length), { tone: "success" });
  }
  return (
    <View class="flex-1">
      <AssetsPage
        path={props.path}
        assetId={props.assetId}
        navigate={props.navigate}
        constraint={{ base: "/collections/liked", filter: { liked: true } }}
        header={() => <PageHeader title={title()} />}
        selectionActions={{
          items: (logical) => [{ id: "unlike-assets", label: tn("collections.utilities.liked.bulkActions.unlike.label", logical.length), icon: "lucide/heart-off" }],
          onSelect: (_id, ids, done) => {
            if (ids.length > 0) removing.set({ ids, done });
          },
        }}
      />
      <ConfirmDialog
        open={removing() !== null}
        title={t("collections.utilities.liked.bulkActions.unlike.confirmTitle")}
        description={removing() ? tn("collections.utilities.liked.bulkActions.unlike.confirmMessage", removing()!.ids.length) : ""}
        confirmLabel={t("common.confirm")}
        cancelLabel={t("common.cancel")}
        onConfirm={remove}
        onClose={() => removing.set(null)}
      />
    </View>
  );
}

export function ClassifierPage(props: { slug: string; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const classifier = findUtilityClassifier(props.slug);
  const title = () => (classifier ? t(`collections.utilities.classifiers.${classifier.slug}.title`) : "");
  useBreadcrumbs(() => (classifier ? [{ label: t("collections.sections.utilities"), to: "/collections/utilities" }, { label: title() }] : []));
  if (!classifier) return <Text class="text-sm text-fg-muted">{t("notFound.title")}</Text>;
  const count = useTagAssetCount(classifier.tagName, "zeroshot");
  return (
    <AssetsPage
      path={props.path}
      assetId={props.assetId}
      navigate={props.navigate}
      constraint={{ base: `/collections/utilities/${classifier.slug}`, filter: { tag_name: classifier.tagName, tag_source: "zeroshot" } }}
      header={() => <PageHeader title={title()} count={count()} />}
    />
  );
}
