// The walls web/ shows for a filter: Favourites (liked), and a utility
// classifier's view (its zero-shot tag). The Assets page with a constraint,
// under the view's name.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Heading } from "lumilio-ui";
import { AssetsPage } from "../../assets";
import { findUtilityClassifier } from "./classifiers";

export function LikedPage(props: { path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  return (
    <AssetsPage
      path={props.path}
      assetId={props.assetId}
      navigate={props.navigate}
      constraint={{ base: "/collections/liked", filter: { liked: true } }}
      header={<Heading level={1}>{t("collections.utilities.liked.title")}</Heading>}
    />
  );
}

export function ClassifierPage(props: { slug: string; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const classifier = findUtilityClassifier(props.slug);
  if (!classifier) return <Text class="text-sm text-fg-muted">{t("notFound.title")}</Text>;
  return (
    <AssetsPage
      path={props.path}
      assetId={props.assetId}
      navigate={props.navigate}
      constraint={{ base: `/collections/utilities/${classifier.slug}`, filter: { tag_name: classifier.tagName, tag_source: "zeroshot" } }}
      header={
        <View class="gap-0.5">
          <Heading level={1}>{t(`collections.utilities.classifiers.${classifier.slug}.title`)}</Heading>
          <Text class="text-sm text-fg-muted">{t(`collections.utilities.classifiers.${classifier.slug}.sentence`)}</Text>
        </View>
      }
    />
  );
}
