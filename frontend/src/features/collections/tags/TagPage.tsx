// web/'s tag page: the assets with the tag, from that source.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Heading } from "lumilio-ui";
import { AssetsPage } from "../../assets";
import { decodeTagKey } from "../model/keys";

export function TagPage(props: { tagKey: string; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const identity = decodeTagKey(props.tagKey);
  if (!identity) return <Text class="text-sm text-fg-muted">{t("notFound.title")}</Text>;
  return (
    <AssetsPage
      path={props.path}
      assetId={props.assetId}
      navigate={props.navigate}
      constraint={{ base: `/collections/tags/${props.tagKey}`, filter: { tag_name: identity.tagName, tag_source: identity.source || undefined } }}
      header={
        <View class="gap-0.5">
          <Heading level={1}>{identity.tagName}</Heading>
          <Text class="text-sm text-fg-muted">{identity.source === "zeroshot" ? t("collections.tags.byAnalysis") : t("collections.tags.byYou")}</Text>
        </View>
      }
    />
  );
}
