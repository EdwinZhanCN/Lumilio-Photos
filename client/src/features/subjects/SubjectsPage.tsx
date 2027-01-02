// `/collections/subjects`: the person's collection as Lumi understands it.
// The map fills the page; the panel beside it (under it on a phone) lists the
// subjects, or shows the chosen one, which the address names (`?subject=`).
// An asset opens in its subject's wall and closes back to the map.
import { computed, locale, signal, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Spinner } from "lumilio-ui";
import { EmptyState } from "../../components/collection";
import { StatusSentence } from "../../components/ledger";
import { SidePanel, WorkbenchPage } from "../../components/page";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { tn } from "../../lib/i18n";
import { user } from "../auth/state";
import { readMeaningMap } from "./data";
import { MeaningMap } from "./MeaningMap";
import { assetOnMap, chosenIn, subjectOnMap, subjectWall } from "./paths";
import { countsIn, inside, outside, readCovers, readRegions, stepInto, withInner, type Region } from "./regions";
import { SIDE, type Points } from "./scene";
import { NoSubjects, SubjectDetail, SubjectList } from "./SubjectPanel";

/** From about here on the Server divides a collection into subjects. */
const ENOUGH = 150;
const EVERYWHERE = { left: -SIDE, top: -SIDE, right: 2 * SIDE, bottom: 2 * SIDE };

/** The rows of the regions in `within`, the nearest to the middle of `region` first. */
function rowsOf(points: Points, within: Set<number>, region: Region): number[] {
  const away = (row: number) => Math.hypot(points.x[row]! - region.x, points.y[row]! - region.y);
  return points.ids
    .map((_, row) => row)
    .filter((row) => within.has(points.regions[row]!))
    .sort((a, b) => away(a) - away(b));
}

export function SubjectsPage(props: { narrow: boolean; path: string; navigate: (path: string, replace?: boolean) => void }) {
  useBreadcrumbs(() => [{ label: t("shell.nav.subjects") }]);
  const map = readMeaningMap();
  const regions = computed(() => readRegions(map.regions(), locale()));
  /** Counts the times assets joined the map's points. */
  const joined = signal(0);
  const points = () => {
    joined();
    return map.points();
  };
  const totals = computed(() => (points() ? countsIn(points()!, regions(), EVERYWHERE) : []));
  const covers = computed(() => (points() ? readCovers(points()!, regions()) : []));
  const chosen = computed(() => regions().findIndex(({ id }) => id === chosenIn(props.path)));
  const choose = (region: Region | null) => props.navigate(subjectOnMap(region?.id ?? null), true);
  const coverOf = (region: Region) => map.points()?.ids[covers()[regions().indexOf(region)] ?? -1];
  const assets = computed(() => {
    const all = points();
    if (!all) return [];
    const region = regions()[chosen()];
    if (!region) return [...all.ids];
    return rowsOf(
      all,
      withInner(regions(), (other) => other === region),
      region,
    ).map((row) => all.ids[row]!);
  });
  const empty = () => map.status() === "none";
  function openAsset(asset: string) {
    const all = map.points()!;
    const deepest = all.regions[all.rows.get(asset)!]!;
    const region = regions()[chosen()];
    // In the chosen subject, else, as for one of the dimmed assets, in its own.
    const within = region && withInner(regions(), (other) => other === region).has(deepest) ? region : regions()[stepInto(regions(), deepest, -1)];
    props.navigate(within ? assetOnMap(within.id, asset, region?.id ?? null) : `/assets/${asset}`);
  }
  /** What is read of the person's own assets, while some are not. */
  const reading = () => {
    const counts = map.counts();
    return counts?.unread ? tn("subjects.reading", counts.read + counts.unread, { read: counts.read.toLocaleString(), total: (counts.read + counts.unread).toLocaleString() }) : null;
  };
  /** How much of the map's lower edge that sentence takes. */
  const foot = signal(0);

  const panelBody = () => (
    <View class="pt-4">
      <If
        when={regions().length > 0}
        else={
          <NoSubjects assets={assets()} onOpenAsset={openAsset}>
            {assets().length < ENOUGH ? tn("subjects.few", assets().length) : t("subjects.soon")}
          </NoSubjects>
        }
      >
        <If when={chosen() >= 0} else={<SubjectList regions={regions()} totals={totals()} cover={coverOf} onChoose={choose} />}>
          {/* Another subject has an editor of its own: what was typed for one never goes to another. */}
          <Each of={[regions()[chosen()]!]} key={(region) => region.id}>
            {(region) => (
              <SubjectDetail
                region={region()}
                parent={regions()[outside(regions(), regions().indexOf(region()))] ?? null}
                inner={inside(regions(), regions().indexOf(region()))}
                assets={assets()}
                correct={map.correct}
                onChoose={choose}
                onOpen={() => props.navigate(subjectWall(region().id))}
                onOpenAsset={openAsset}
                navigate={props.navigate}
              />
            )}
          </Each>
        </If>
      </If>
    </View>
  );
  // Each choice has a panel of its own, which starts at its top.
  const panel = () => (
    <Each of={[regions()[chosen()]?.id ?? ""]} key={(id) => id}>
      {() => (
        <SidePanel width={320} stacked={props.narrow} label={t("shell.nav.subjects")}>
          {panelBody()}
        </SidePanel>
      )}
    </Each>
  );
  const ready = () => map.status() === "ready";

  return (
    <WorkbenchPage surround={ready() ? "canvas" : "page"} panel={ready() && !props.narrow ? panel() : null} footer={ready() && props.narrow ? panel() : null}>
      <If when={map.status() === "loading"}>
        <View class="p-6">
          <Spinner label={t("common.loading")} />
        </View>
      </If>
      <If when={map.status() === "error"}>
        <View class="p-6">
          <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={map.retry} />}>
            {t("subjects.error")}
          </Alert>
        </View>
      </If>
      <If when={empty()}>
        <View class="px-6">
          <EmptyState
            icon="subjects"
            part="explore"
            title={t("subjects.emptyTitle")}
            sentence={t("subjects.emptySentence")}
            action={user()?.role === "admin" ? <Button label={t("subjects.openSettings")} onPress={() => props.navigate("/settings/ai")} /> : undefined}
          />
        </View>
      </If>
      <If when={ready()}>
        <MeaningMap
          points={map.points()!}
          arrived={map.arrived()}
          regions={regions()}
          totals={totals()}
          covers={covers()}
          waiting={map.waiting()}
          chosen={chosen()}
          foot={reading() ? foot() : 0}
          label={t("subjects.map.label")}
          onChoose={(at) => choose(regions()[at] ?? null)}
          onOpen={openAsset}
          onJoined={() => joined.set(joined() + 1)}
        />
        {/* The foot: the sentence on a raised chip. */}
        <View class="absolute inset-x-0 bottom-0 flex-row px-3 py-3" style={{ pointerEvents: "none" }} onLayout={({ bounds }) => foot.set(bounds.size.height)}>
          <If when={reading()}>
            <View testID="subjects-reading" class="min-w-0 max-w-full shrink rounded-md border border-border bg-bg-raised px-2 py-1">
              <StatusSentence tone="ok">{reading()!}</StatusSentence>
            </View>
          </If>
        </View>
      </If>
    </WorkbenchPage>
  );
}
