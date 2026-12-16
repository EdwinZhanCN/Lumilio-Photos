// The time jump (web/'s TimeJumpControl): a toolbar button naming the month
// the wall shows, opening a year-by-month heat matrix built from the
// histogram. A month jumps the wall there; Latest returns to the top.
import { computed, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Icon } from "lumilio-ui";
import { Popover } from "lumilio-ui/overlays";
import { tn } from "../../lib/i18n";
import { effectiveLanguage } from "../../lib/preferences";
import { groupTimelineByYear, parseMonthKey, timelineDensityLevel, type TimelineDensityLevel, type TimelineMonthCell } from "./model/timelineRuler";
import type { TimelineBucket } from "./timeline";

const HEAT: Record<TimelineDensityLevel, string> = {
  0: "bg-bg-sunken border border-border",
  1: "bg-fg/12",
  2: "bg-fg/28",
  3: "bg-fg/52",
  4: "bg-fg/80",
};

export function formatMonth(month: string, compact = false): string {
  const parsed = parseMonthKey(month);
  if (!parsed) return month;
  return new Intl.DateTimeFormat(effectiveLanguage(), { month: compact ? "short" : "long", year: "numeric", timeZone: "UTC" }).format(
    new Date(Date.UTC(parsed.year, parsed.monthNumber - 1, 1)),
  );
}

export function TimeJumpControl(props: {
  buckets: TimelineBucket[];
  /** The month the wall shows (`YYYY-MM`), or null. */
  activeMonth: string | null;
  onJump: (bucket: TimelineBucket) => void;
  onLatest: () => void;
}) {
  const open = signal(false);
  const matrix = computed(() => groupTimelineByYear(props.buckets));
  const active = () => props.activeMonth ?? matrix().latest?.month ?? null;
  const activeCount = () => props.buckets.find((bucket) => bucket.month === active())?.count ?? 0;
  const select = (cell: TimelineMonthCell) => {
    open.set(false);
    props.onJump({ month: cell.month, count: cell.count, offset: cell.offset });
  };
  return (
    <Popover
      open={open()}
      onOpenChange={(next) => open.set(next)}
      trigger={
        <View
          role="button"
          accessibilityLabel={t("assets.timeJump.buttonLabel")}
          testID="time-jump-trigger"
          class={`h-7 flex-row items-center gap-2 rounded-md border px-2.5 ${open() ? "border-accent" : "border-border-strong"}`}
        >
          <View class="text-fg-subtle">
            <Icon name="lucide/calendar" size={14} />
          </View>
          <Text class="text-sm font-medium text-fg">{active() ? formatMonth(active()!, true) : ""}</Text>
          <Text class="text-xs text-fg-subtle">{String(activeCount())}</Text>
          <View class="text-fg-subtle">
            <Icon name="lucide/chevron-down" size={14} />
          </View>
        </View>
      }
    >
      <View testID="time-jump-matrix" class="w-80 gap-3">
        <View class="flex-row items-center justify-between gap-2">
          <View>
            <Text class="text-sm font-medium text-fg">
              {matrix().maxYear !== matrix().minYear ? `${matrix().minYear} → ${matrix().maxYear}` : String(matrix().minYear)}
            </Text>
            <Text class="text-xs text-fg-subtle">{tn("assets.timeJump.summary", matrix().totalAssets, { years: matrix().rows.length })}</Text>
          </View>
          <Button
            size="sm"
            variant="ghost"
            leadingIcon="lucide/corner-up-left"
            label={t("assets.timeJump.latest")}
            onPress={() => {
              open.set(false);
              props.onLatest();
            }}
          />
        </View>
        <View class="flex-row items-center gap-1 px-1">
          <Text class="w-12 text-xs text-fg-subtle">{t("assets.timeJump.year")}</Text>
          {[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12].map((month) => (
            <Text class="flex-1 text-center text-xs text-fg-subtle">{String(month)}</Text>
          ))}
        </View>
        <View class="max-h-56 gap-1 px-1 py-1">
          {matrix().rows.map((row) => (
            <View class="flex-row items-center gap-1">
              <Text class={`w-12 text-xs ${active()?.startsWith(String(row.year)) ? "font-semibold text-accent-text" : "font-medium text-fg-muted"}`}>
                {String(row.year)}
              </Text>
              {row.months.map((cell) =>
                cell ? (
                  <View
                    role="button"
                    accessibilityLabel={`${formatMonth(cell.month)}, ${tn("assets.timeJump.monthCount", cell.count)}`}
                    accessibilityState={{ pressed: cell.month === active() }}
                    onPress={() => select(cell)}
                    class={`h-5 flex-1 rounded-sm ${cell.month === active() ? "bg-accent" : HEAT[timelineDensityLevel(cell.count, matrix().maxCount)]}`}
                  />
                ) : (
                  <View accessibilityElementsHidden class={`h-5 flex-1 rounded-sm ${HEAT[0]}`} />
                ),
              )}
            </View>
          ))}
        </View>
      </View>
    </Popover>
  );
}
