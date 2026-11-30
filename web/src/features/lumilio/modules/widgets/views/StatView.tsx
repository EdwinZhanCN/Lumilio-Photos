import { DefinitionList } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { fmt, typeCount } from "../format";
import { widgetDelta, type ViewBodyProps } from "../types";

/** Stat: the counts of the set as a definition list, each with its unit. */
export function StatView({ data }: ViewBodyProps) {
  const { t, i18n } = useI18n();
  const locale = i18n.language;
  const facets = data.facets;
  const delta = widgetDelta(data);

  const total = (
    <span className="tabular-nums">
      {fmt(data.count, locale)}
      {delta > 0 && (
        <span className="ml-2 text-caption font-normal text-fg-subtle">
          {t("lumilio.widgets.stat.newDelta", "+{{count}} new", { count: delta })}
        </span>
      )}
    </span>
  );
  const number = (value: number) => <span className="tabular-nums">{fmt(value, locale)}</span>;

  return (
    <DefinitionList
      className="py-1"
      items={[
        { label: t("lumilio.widgets.fact.assets", "Assets"), value: total },
        {
          label: t("lumilio.widgets.fact.images", "Images"),
          value: number(typeCount(facets?.types, "image") || data.count),
        },
        {
          label: t("lumilio.widgets.fact.videos", "Videos"),
          value: number(typeCount(facets?.types, "video")),
        },
        {
          label: t("lumilio.widgets.fact.liked", "Liked"),
          value: number(facets?.liked_count ?? 0),
        },
      ]}
    />
  );
}
