// `/lumen`, Lumi Intelligence: the map of meaning (map/MeaningMap), framed
// like a Group inside the page's inset. The one bar over it holds the title, a
// search of the subjects and the largest of them, which light their regions;
// the foot says how many of the person's own assets Lumi has read. The panel
// holds the subject, or the asset chosen on the map; docked beside the map from
// 640 px, under it below. Running Lumi is Settings → AI.
import { computed, locale, signal, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { WorkbenchPage, SidePanel } from "../../../components/page";
import { StatusSentence } from "../../../components/ledger";
import { Button, LabelText, SearchField } from "lumilio-ui";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { tn } from "../../../lib/i18n";
import { AssetPanel, SubjectName, type Correct } from "./map/AssetPanel";
import { readAsset, readMeaningMap } from "./map/data";
import { MeaningMap } from "./map/MeaningMap";
import { around, readRegions, searchRegions, subjects, withInner, type Region } from "./map/regions";
import type { Box } from "./map/scene";

/** The one subject lit on the map, whose name can be put right. */
function SubjectPanel(props: { stacked: boolean; mapped: boolean; subject: Region | null; correct: Correct }) {
  return (
    <SidePanel width={240} stacked={props.stacked} label={t("monitor.lumen.panel.label")}>
      <View web={{ element: "section" }} class="gap-2 pt-4">
        <LabelText tone="muted" role="header" accessibilityLevel={3}>
          {t("monitor.lumen.subject.label")}
        </LabelText>
        <If when={props.subject} else={<Text class="text-xs text-fg-muted">{props.mapped ? t("monitor.lumen.subject.choose") : t("monitor.lumen.subject.unavailable")}</Text>}>
          {(region) => <SubjectName region={region()} correct={props.correct} />}
        </If>
      </View>
    </SidePanel>
  );
}

export function LumenPage() {
  useBreadcrumbs(() => [{ label: t("shell.nav.lumen") }]);
  const map = readMeaningMap();
  const regions = computed(() => readRegions(map.regions(), locale()));
  const query = signal("");
  /** The subject whose chip is pressed. */
  const chip = signal<string | null>(null);
  const look = signal<Box | null>(null);
  /** How much of the map's lower edge the status sentence takes. */
  const foot = signal(0);
  const selected = signal<string | null>(null);
  const hovered = signal<string | null>(null);
  const chosen = readAsset(selected);
  // A pointer that only passes over an asset does not ask for it.
  const passing = readAsset(hovered, 200);
  const beside = computed(() => {
    const found = hovered() ? passing() : chosen();
    return found && found !== "failed" ? found.neighbours.map((neighbour) => neighbour.asset_id) : [];
  });
  const found = computed(() => (chip() ? regions().filter(({ id }) => id === chip()) : searchRegions(regions(), query())));
  const lit = computed(() => (found().length ? withInner(regions(), (region) => found().includes(region)) : null));
  const noMatch = () => map.status() === "ready" && !chip() && query().trim() !== "" && found().length === 0;
  // A hidden subject keeps its chip while it is lit, so its name can be shown again.
  const chips = computed(() => {
    const offered = subjects(regions());
    const pressed = regions().find(({ id }) => id === chip());
    return !pressed || offered.includes(pressed) ? offered : [...offered, pressed];
  });
  const press = (region: Region) => {
    const next = chip() === region.id ? null : region;
    chip.set(next?.id ?? null);
    query.set("");
    look.set(next && { ...next });
  };
  const correct: Correct = async (id, change) => {
    // A subject that a search found keeps its light under a name the search may not find.
    if (!chip() && found().length === 1 && found()[0]!.id === id) {
      chip.set(id);
      query.set("");
    }
    await map.correct(id, change);
  };
  const regionOf = (id: string): Region | null => {
    const points = map.points();
    const row = points?.rows.get(id) ?? -1;
    return regions()[row < 0 ? -1 : points!.regions[row]!] ?? null;
  };
  const sentence = (): string | null => {
    const counts = map.counts();
    switch (map.status()) {
      case "loading":
        return null;
      case "error":
        return t("monitor.lumen.status.mapError");
      case "none":
        return t("monitor.lumen.status.mapUnavailable");
      case "ready":
        if (!counts) return null;
        return counts.unread ? tn("monitor.lumen.status.some", counts.read + counts.unread, { read: counts.read }) : tn("monitor.lumen.status.all", counts.read);
    }
  };
  // web/'s useWideLayout (640 px) and its `p-3 md:p-4` inset.
  const wide = computed(() => windowSize().width >= 640);
  const inset = computed(() => (windowSize().width >= 768 ? "p-4" : "p-3"));

  const panel = (stacked: boolean) => (
    <If when={selected()} else={<SubjectPanel stacked={stacked} mapped={map.status() === "ready"} subject={found().length === 1 ? found()[0]! : null} correct={correct} />}>
      {(id) => <AssetPanel id={id()} found={chosen()} region={regionOf(id())} stacked={stacked} correct={correct} onBack={() => selected.set(null)} onSelect={selected.set} />}
    </If>
  );
  return (
    // The map sits on the achromatic canvas; inside the page's inset it is
    // framed like a Group (web/'s rounded, hairline-bordered Workbench).
    <View class={`min-h-0 flex-1 ${inset()}`}>
      <View class="min-h-0 flex-1 overflow-hidden rounded-lg border border-border">
        <WorkbenchPage surround="canvas" panel={wide() ? panel(false) : null} footer={wide() ? null : panel(true)}>
          <View class="shrink-0 flex-row flex-wrap items-center gap-x-4 gap-y-2 border-b border-border bg-bg px-4 py-3">
            <Text role="header" accessibilityLevel={1} class="text-base font-semibold text-fg">
              {t("shell.nav.lumen")}
            </Text>
            <View class="w-48 max-w-full">
              <SearchField
                size="sm"
                disabled={map.status() !== "ready"}
                label={t("monitor.lumen.search.label")}
                placeholder={t("monitor.lumen.search.placeholder")}
                value={query()}
                onChange={(next) => {
                  query.set(next);
                  chip.set(null);
                }}
                onSubmit={() => found().length > 0 && look.set(around(found()))}
              />
            </View>
            <If when={chips().length > 0}>
              <View role="group" accessibilityLabel={t("monitor.lumen.chips.label")} class="max-w-full flex-row flex-wrap gap-1">
                <Each of={chips()} key={(region) => region.id}>
                  {(region) => <Button size="sm" variant="ghost" label={region().name!} pressed={chip() === region().id} onPress={() => press(region())} />}
                </Each>
              </View>
            </If>
            <If when={noMatch()}>
              <Text role="status" class="text-xs text-fg-muted">
                {t("monitor.lumen.search.noMatch")}
              </Text>
            </If>
          </View>
          <View class="relative min-h-0 flex-1">
            <If when={map.points()} else={<View role="image" accessibilityLabel={t("monitor.lumen.map.labelUnavailable")} class="absolute inset-0" />}>
              {(points) => (
                <MeaningMap
                  points={points()}
                  arrived={map.arrived()}
                  regions={regions()}
                  waiting={map.waiting()}
                  lit={lit()}
                  look={look()}
                  selected={selected()}
                  beside={beside()}
                  foot={foot()}
                  label={map.status() === "ready" ? t("monitor.lumen.map.label") : t("monitor.lumen.map.labelUnavailable")}
                  onSelect={selected.set}
                  onHover={hovered.set}
                />
              )}
            </If>
            {/* The foot: the status sentence on a raised chip. */}
            <View class="absolute inset-x-0 bottom-0 flex-row px-2 py-3" style={{ pointerEvents: "box-none" }} onLayout={({ bounds }) => foot.set(bounds.size.height)}>
              <If when={sentence()}>
                {(text) => (
                  <View testID="lumen-status" class="min-w-0 max-w-full shrink rounded-md border border-border bg-bg-raised px-2 py-1">
                    <StatusSentence tone={map.status() === "error" ? "attention" : "ok"}>{text()}</StatusSentence>
                  </View>
                )}
              </If>
            </View>
          </View>
        </WorkbenchPage>
      </View>
    </View>
  );
}
