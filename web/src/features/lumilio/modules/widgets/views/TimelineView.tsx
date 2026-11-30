import { useI18n } from "@/lib/i18n.tsx";
import { dateRangeLabel, fmt } from "../format";
import type { AgentRefFacetsDTO, ViewBodyProps } from "../types";

type Bucket = NonNullable<AgentRefFacetsDTO["histogram"]>[number];

/** Timeline: the distribution of the set over time as straight bars in one
 * neutral colour. The range and the unit of a bar sit beneath, as words. */
export function TimelineView({ data }: ViewBodyProps) {
  const { t, i18n } = useI18n();
  const locale = i18n.language;
  const facets = data.facets;
  const buckets: Bucket[] = facets?.histogram ?? [];
  const granularity = facets?.histogram_granularity;

  const granularityLabel = (g: string): string => {
    switch (g) {
      case "hour":
        return t("lumilio.widgets.timeline.byHour", "by hour");
      case "day":
        return t("lumilio.widgets.timeline.byDay", "by day");
      case "month":
        return t("lumilio.widgets.timeline.byMonth", "by month");
      case "year":
        return t("lumilio.widgets.timeline.byYear", "by year");
      default:
        return g;
    }
  };

  if (buckets.length === 0) {
    return (
      <p className="py-2 text-body text-fg-muted">
        {t("lumilio.widgets.timeline.noData", "No timeline data.")}
      </p>
    );
  }

  const max = Math.max(1, ...buckets.map((b) => b.count ?? 0));
  const first = buckets[0];
  const last = buckets[buckets.length - 1];
  const range = dateRangeLabel(facets?.date_range);

  return (
    <div className="flex h-full flex-col gap-1">
      <div className="flex min-h-0 flex-1 items-end gap-0.5 border-b border-border">
        {buckets.map((b, i) => {
          const pct = Math.max(4, Math.round(((b.count ?? 0) / max) * 100));
          return (
            <div
              key={`${b.bucket}-${i}`}
              className="min-w-0 flex-1 bg-fg-subtle"
              style={{ height: `${pct}%` }}
              title={`${b.bucket} ${fmt(b.count, locale)}`}
            />
          );
        })}
      </div>
      <div className="flex shrink-0 justify-between text-caption text-fg-subtle tabular-nums">
        <span>{first?.bucket}</span>
        <span>{last?.bucket}</span>
      </div>
      {(range || granularity) && (
        <div className="flex shrink-0 justify-between text-caption text-fg-muted">
          <span className="tabular-nums">{range}</span>
          <span>{granularity ? granularityLabel(granularity) : null}</span>
        </div>
      )}
    </div>
  );
}
