// web/'s Insights (collections/flows/insights): a LedgerPage of shooting
// statistics, each Section a tabular Group of rows, each with one neutral bar scaled to the section's
// largest value and its count, under the Repository scope (web/'s
// ScopeSelect, drawn only when there is more than one Repository).
import { computed, Text, untracked, View, type Resource } from "nsh";
import { t } from "nsh/i18n";
import { Count, Skeleton } from "lumilio-ui";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { Group, Row } from "../../../components/ledger";
import { CollectionState, type CollectionStatus } from "../../../components/collection";
import { Progress } from "lumilio-ui/controls";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { onLibraryChange } from "../../../lib/libraryVersion";
import { browseRepositoryId, effectiveLanguage } from "../../../lib/preferences";
import { ScopeSelect } from "../../repositories";
import { loadCameras, loadFocal, loadHours, loadYears, type InsightRow } from "./insights";

type State = { rows: InsightRow[] } | { error: true } | null;

function InsightSection(props: { label: string; description: string; nameLabel: string; empty: string; state: State; onRetry: () => void }) {
  const rows = () => (props.state && "rows" in props.state ? props.state.rows : []);
  const max = () => rows().reduce((largest, item) => Math.max(largest, item.value), 0);
  const status = (): CollectionStatus => (props.state === null ? "loading" : "error" in props.state ? "error" : props.state.rows.length === 0 ? "empty" : "ready");
  return (
    <Section label={props.label} description={props.description}>
      <CollectionState
        status={status()}
        loading={
          <View class="gap-2">
            <Skeleton height={44} />
            <Skeleton height={44} />
            <Skeleton height={44} />
          </View>
        }
        empty={<Text class="py-2 text-sm text-fg-muted">{props.empty}</Text>}
        error={{ message: t("collections.insights.loadError"), onRetry: props.onRetry }}
      >
        <Group
          label={props.label}
          nameLabel={props.nameLabel}
          columns={[
            { label: t("collections.insights.barColumn"), width: 200 },
            { label: t("collections.insights.countColumn"), align: "right", width: 96 },
          ]}
        >
          <Each of={rows()} key={(row) => `${row.name}:${row.qualifier ?? ""}`}>
            {(row) => (
              <Row
                name={row().name}
                description={row().qualifier || undefined}
                cells={[
                  <View class="w-full">
                    <Progress label={row().name} tone="neutral" value={max() > 0 ? row().value / max() : 0} />
                  </View>,
                  <Count value={row().value} zeroMuted format={(value) => new Intl.NumberFormat(effectiveLanguage()).format(value)} />,
                ]}
              />
            )}
          </Each>
        </Group>
      </CollectionState>
    </Section>
  );
}

export function InsightsPage() {
  useBreadcrumbs(() => [{ label: t("collections.sections.utilities"), to: "/collections/utilities" }, { label: t("collections.utilities.insights.title") }]);
  // Every section loads in the browse scope and again when it changes; a new
  // scope aborts the loads it replaces, so an older scope's figures never
  // land over the newer scope's. Retry loads one section again.
  const inScope = (load: (scope: string | null, signal: AbortSignal) => Promise<InsightRow[]>) =>
    computed(async ({ signal }) => {
      const scope = browseRepositoryId();
      return { scope, rows: await load(scope, signal) };
    });
  const focal = inScope(loadFocal);
  const cameras = inScope(loadCameras);
  // The hours are named in the language of the load (not a reason to load again).
  const hours = inScope((scope, signal) => loadHours(scope, untracked(effectiveLanguage), signal));
  const years = inScope(loadYears);
  onLibraryChange(() => [focal, cameras, hours, years].forEach((section) => section.refetch()));
  // A section shows its skeleton until its scope's rows are there, not the
  // previous scope's, which the resource keeps meanwhile; the same scope read
  // again leaves them, also when that fails.
  const stateOf = (section: Resource<{ scope: string | null; rows: InsightRow[] }>): State => {
    const loaded = section();
    if (loaded && loaded.scope === browseRepositoryId()) return { rows: loaded.rows };
    return section.state() === "errored" ? { error: true } : null;
  };
  return (
    <LedgerPage header={<PageHeader title={t("collections.utilities.insights.title")} actions={<ScopeSelect />} />}>
      <InsightSection
        label={t("collections.insights.focalLengths.title")}
        description={t("collections.insights.focalLengths.sentence")}
        nameLabel={t("collections.insights.focalLengths.name")}
        empty={t("collections.insights.focalLengths.empty")}
        state={stateOf(focal)}
        onRetry={focal.refetch}
      />
      <InsightSection
        label={t("collections.insights.bodies.title")}
        description={t("collections.insights.bodies.sentence")}
        nameLabel={t("collections.insights.bodies.name")}
        empty={t("collections.insights.bodies.empty")}
        state={stateOf(cameras)}
        onRetry={cameras.refetch}
      />
      <InsightSection
        label={t("collections.insights.hours.title")}
        description={t("collections.insights.hours.sentence")}
        nameLabel={t("collections.insights.hours.name")}
        empty={t("collections.insights.hours.empty")}
        state={stateOf(hours)}
        onRetry={hours.refetch}
      />
      <InsightSection
        label={t("collections.insights.years.title")}
        description={t("collections.insights.years.sentence")}
        nameLabel={t("collections.insights.years.name")}
        empty={t("collections.insights.years.empty")}
        state={stateOf(years)}
        onRetry={years.refetch}
      />
    </LedgerPage>
  );
}
