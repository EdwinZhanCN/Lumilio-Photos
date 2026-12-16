// web/'s Insights (collections/flows/insights): shooting statistics as
// sections of rows, each with one neutral bar scaled to the section's
// largest value and its count, under the Repository scope (web/'s
// ScopeSelect, drawn only when there is more than one Repository).
import { effect, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Heading, Spinner } from "lumilio-ui";
import { Progress, Select } from "lumilio-ui/controls";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { browseRepositoryId, effectiveLanguage, setBrowseRepositoryId } from "../../../lib/preferences";
import { loadRepositoryOptions, repositoryDisplayName, type RepositoryOption } from "../../repositories";
import { loadCameras, loadFocal, loadHours, loadYears, type InsightRow } from "./insights";

type State = { rows: InsightRow[] } | { error: true } | null;

function InsightSection(props: { label: string; description: string; nameLabel: string; empty: string; state: State; onRetry: () => void }) {
  return (
    <View web={{ element: "section" }} accessibilityLabel={props.label} class="gap-2">
      <View class="gap-0.5">
        <Heading level={2}>{props.label}</Heading>
        <Text class="text-xs text-fg-muted">{props.description}</Text>
      </View>
      {props.state === null ? (
        <Spinner label={t("common.loading")} />
      ) : "error" in props.state ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={props.onRetry} />}>{t("collections.insights.loadError")}</Alert>
      ) : props.state.rows.length === 0 ? (
        <Text class="py-2 text-sm text-fg-muted">{props.empty}</Text>
      ) : (
        <View role="table" accessibilityLabel={props.label} class="overflow-hidden rounded-lg border border-border">
          <View role="row" class="flex-row items-center gap-4 bg-bg-sunken px-3.5 py-2">
            <View role="columnheader" class="min-w-0 flex-1"><Text class="text-xs text-fg-subtle">{props.nameLabel}</Text></View>
            <View role="columnheader" class="w-50"><Text class="text-xs text-fg-subtle">{t("collections.insights.barColumn")}</Text></View>
            <View role="columnheader" class="w-24 items-end"><Text class="text-xs text-fg-subtle">{t("collections.insights.countColumn")}</Text></View>
          </View>
          {props.state.rows.map((row, _, rows) => {
            const max = rows.reduce((largest, item) => Math.max(largest, item.value), 0);
            return (
              <View role="row" class="flex-row items-center gap-4 border-t border-border px-3.5 py-2.5">
                <View role="cell" class="min-w-0 flex-1">
                  <Text class="text-sm text-fg">{row.name}</Text>
                  {row.qualifier ? <Text class="text-xs text-fg-muted">{row.qualifier}</Text> : null}
                </View>
                <View role="cell" class="w-50">
                  <Progress label={row.name} value={max > 0 ? row.value / max : 0} />
                </View>
                <View role="cell" class="w-24 items-end">
                  <Text class={row.value === 0 ? "text-sm text-fg-subtle" : "text-sm text-fg"}>{new Intl.NumberFormat(effectiveLanguage()).format(row.value)}</Text>
                </View>
              </View>
            );
          })}
        </View>
      )}
    </View>
  );
}

export function InsightsPage() {
  useBreadcrumbs(() => [{ label: t("collections.sections.utilities"), to: "/collections/utilities" }, { label: t("collections.utilities.insights.title") }]);
  const repositories = signal<RepositoryOption[]>([]);
  void loadRepositoryOptions().then((options) => repositories.set(options), () => null);
  const focal = signal<State>(null);
  const cameras = signal<State>(null);
  const hours = signal<State>(null);
  const years = signal<State>(null);
  const run = (target: typeof focal, load: () => Promise<InsightRow[]>) => {
    target.set(null);
    void load().then((rows) => target.set({ rows }), () => target.set({ error: true }));
  };
  const loaders = (scope: string | null) => ({
    focal: () => run(focal, () => loadFocal(scope)),
    cameras: () => run(cameras, () => loadCameras(scope)),
    hours: () => run(hours, () => loadHours(scope, effectiveLanguage())),
    years: () => run(years, () => loadYears(scope)),
  });
  // Every section reloads when the scope changes.
  effect(() => {
    const scope = browseRepositoryId();
    untracked(() => Object.values(loaders(scope)).forEach((load) => load()));
  });
  const retry = (key: keyof ReturnType<typeof loaders>) => loaders(browseRepositoryId())[key]();
  return (
    <View class="flex-1 gap-6">
      <View class="flex-row items-center gap-3">
        <View class="flex-1">
          <Heading level={1}>{t("collections.utilities.insights.title")}</Heading>
        </View>
        {repositories().length > 1 ? (
          <Select
            label={t("collections.scope.label")}
            value={browseRepositoryId() ?? "all"}
            options={[{ value: "all", title: t("navbar.repository.all") }, ...repositories().map((r) => ({ value: r.id, title: repositoryDisplayName(r) }))]}
            onChange={(value) => void setBrowseRepositoryId(value === "all" ? null : value)}
          />
        ) : null}
      </View>
      <InsightSection label={t("collections.insights.focalLengths.title")} description={t("collections.insights.focalLengths.sentence")} nameLabel={t("collections.insights.focalLengths.name")} empty={t("collections.insights.focalLengths.empty")} state={focal()} onRetry={() => retry("focal")} />
      <InsightSection label={t("collections.insights.bodies.title")} description={t("collections.insights.bodies.sentence")} nameLabel={t("collections.insights.bodies.name")} empty={t("collections.insights.bodies.empty")} state={cameras()} onRetry={() => retry("cameras")} />
      <InsightSection label={t("collections.insights.hours.title")} description={t("collections.insights.hours.sentence")} nameLabel={t("collections.insights.hours.name")} empty={t("collections.insights.hours.empty")} state={hours()} onRetry={() => retry("hours")} />
      <InsightSection label={t("collections.insights.years.title")} description={t("collections.insights.years.sentence")} nameLabel={t("collections.insights.years.name")} empty={t("collections.insights.years.empty")} state={years()} onRetry={() => retry("years")} />
    </View>
  );
}
