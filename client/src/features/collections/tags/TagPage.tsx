// web/'s tag page (TagDetailsFlow): the assets with the tag, from that
// source, under a PageHeader with the tag's name, how many assets carry it
// (in the browse scope) and who added it.
import { Text } from "nsh";
import { t } from "nsh/i18n";
import { PageHeader } from "../../../components/page";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { AssetsPage } from "../../assets";
import { decodeTagKey } from "../model/keys";
import { useTagAssetCount } from "./api";

export function TagPage(props: { tagKey: string; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const identity = decodeTagKey(props.tagKey);
  useBreadcrumbs(() => (identity ? [{ label: t("collections.sections.tags"), to: "/collections/tags" }, { label: identity.tagName }] : []));
  if (!identity) return <Text class="text-sm text-fg-muted">{t("notFound.title")}</Text>;
  const count = useTagAssetCount(identity.tagName, identity.source);
  const facts = () => (identity.source === "zeroshot" ? t("collections.tags.byAnalysis") : identity.source ? t("collections.tags.byYou") : undefined);
  return (
    <AssetsPage
      path={props.path}
      assetId={props.assetId}
      navigate={props.navigate}
      constraint={{ base: `/collections/tags/${props.tagKey}`, filter: { tag_name: identity.tagName, tag_source: identity.source || undefined } }}
      header={() => <PageHeader named title={identity.tagName} count={count()} facts={facts()} />}
    />
  );
}
