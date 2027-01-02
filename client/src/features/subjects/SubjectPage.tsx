// A subject's wall: its assets under its name, with the way to the map.
import { locale } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { PageHeader } from "../../components/page";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { AssetsPage } from "../assets";
import { readRegion } from "./data";
import { backToMap, subjectOnMap, subjectWall } from "./paths";
import { readRegions } from "./regions";

export function SubjectPage(props: { subjectId: string; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const region = readRegion(props.subjectId);
  const title = () => {
    const found = region();
    if (found === undefined) return t("shell.nav.subjects");
    if (found === null) return t("subjects.gone");
    return readRegions([found], locale())[0]!.name ?? t("subjects.unnamed");
  };
  useBreadcrumbs(() => [{ label: t("shell.nav.subjects"), to: subjectOnMap(props.subjectId) }, { label: title() }]);
  return (
    <AssetsPage
      path={props.path}
      assetId={props.assetId}
      navigate={props.navigate}
      constraint={{ base: subjectWall(props.subjectId), filter: { region_id: props.subjectId } }}
      closeTo={backToMap(props.path)}
      header={(total) => (
        <PageHeader
          named
          title={title()}
          count={total}
          actions={<Button variant="ghost" size="sm" leadingIcon="subjects" label={t("subjects.showOnMap")} onPress={() => props.navigate(subjectOnMap(props.subjectId))} />}
        />
      )}
    />
  );
}
