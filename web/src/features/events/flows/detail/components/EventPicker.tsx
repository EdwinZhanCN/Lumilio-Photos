import { useMemo, useState } from "react";
import { Search } from "lucide-react";
import { Alert, Checkbox, Input, RadioGroup, Skeleton } from "@lumilio/ui";
import { LoadMore } from "@/components/collection";
import { useI18n } from "@/lib/i18n";
import { useEvents } from "../../../api/useEvents";
import { eventDateRange, eventName, eventTitle } from "../../../model/event";

type EventPickerProps = {
  selectedIds: string[];
  onChange: (ids: string[]) => void;
  excludeIds?: string[];
  multiSelect?: boolean;
};

/** Owner-wide Event picker used by merge and move correction flows. */
export default function EventPicker({
  selectedIds,
  onChange,
  excludeIds = [],
  multiSelect = false,
}: EventPickerProps) {
  const { t, i18n } = useI18n();
  const locale = i18n.resolvedLanguage || i18n.language;
  const [search, setSearch] = useState("");
  const query = useEvents({ limit: 100, followBrowseScope: false, includeHidden: true });
  const events = query.data?.pages.flatMap((page) => page.events ?? []) ?? [];
  const excluded = useMemo(() => new Set(excludeIds), [excludeIds]);
  const undated = t("events.undated", "Undated");
  const options = useMemo(() => {
    const needle = search.trim().toLocaleLowerCase();
    return events
      .filter((event) => event.event_id && !excluded.has(event.event_id))
      .map((event) => ({
        id: event.event_id ?? "",
        title: eventTitle(event, locale, undated),
        range: eventDateRange(event, locale),
        name: eventName(event),
        count: event.displayable_count ?? event.media_count ?? 0,
      }))
      .filter(
        (option) =>
          !needle ||
          option.title.toLocaleLowerCase().includes(needle) ||
          option.range.toLocaleLowerCase().includes(needle),
      );
  }, [events, excluded, locale, search, undated]);

  const describe = (option: (typeof options)[number]) => (
    <span className="text-fg-muted">
      {option.name && option.range ? `${option.range}. ` : ""}
      {t("events.assetCount", "{{count}} assets", { count: option.count })}
    </span>
  );

  return (
    <div className="flex flex-col gap-3">
      <Input
        type="search"
        size="sm"
        leadingIcon={<Search />}
        aria-label={t("events.picker.searchPlaceholder", "Search Events")}
        placeholder={t("events.picker.searchPlaceholder", "Search Events")}
        value={search}
        onChange={(event) => setSearch(event.target.value)}
      />
      <div className="max-h-80 overflow-y-auto">
        {query.isPending ? (
          <div className="flex flex-col gap-3 py-1" aria-busy="true">
            {Array.from({ length: 4 }, (_, index) => (
              <Skeleton key={index} className="h-9 w-full" />
            ))}
          </div>
        ) : query.isError ? (
          <Alert tone="danger">{t("events.picker.loadError", "Events could not be loaded.")}</Alert>
        ) : options.length === 0 ? (
          <p className="py-4 text-fg-muted">{t("events.picker.empty", "No matching Events")}</p>
        ) : multiSelect ? (
          <div
            className="flex flex-col gap-3"
            role="group"
            aria-label={t("events.title", "Events")}
          >
            {options.map((option) => (
              <Checkbox
                key={option.id}
                label={option.title}
                description={describe(option)}
                checked={selectedIds.includes(option.id)}
                onCheckedChange={(checked) =>
                  onChange(
                    checked
                      ? [...selectedIds, option.id]
                      : selectedIds.filter((id) => id !== option.id),
                  )
                }
              />
            ))}
          </div>
        ) : (
          <RadioGroup
            aria-label={t("events.title", "Events")}
            value={selectedIds[0] ?? ""}
            onValueChange={(next) => onChange([next])}
            options={options.map((option) => ({
              value: option.id,
              label: option.title,
              description: describe(option),
            }))}
          />
        )}
      </div>
      {query.hasNextPage ? (
        <LoadMore
          status={
            query.isFetchNextPageError ? "error" : query.isFetchingNextPage ? "pending" : "idle"
          }
          onLoadMore={() => void query.fetchNextPage()}
        />
      ) : null}
    </div>
  );
}
