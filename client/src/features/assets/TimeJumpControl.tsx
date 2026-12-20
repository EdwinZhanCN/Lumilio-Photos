// The time jump (web/'s ruler/TimeJumpControl): a toolbar pill naming the
// month the wall shows, opening a year-by-month heat matrix built from the
// histogram, with a live inspector and the density legend under it. A month
// jumps the wall there, a year to its latest month, Latest back to the top;
// `G` opens and closes it while no text field has the focus.
import { computed, Scroll, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Icon, LabelText, Pressable } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import { Popover } from "lumilio-ui/overlays";
import { tn } from "../../lib/i18n";
import { effectiveLanguage } from "../../lib/preferences";
import { registerShortcuts } from "../../lib/shortcuts";
import { groupTimelineByYear, parseMonthKey, timelineDensityLevel, type TimelineDensityLevel, type TimelineMonthCell } from "./model/timelineRuler";
import type { TimelineBucket } from "./timeline";

const MONTH_NUMBERS = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12];

const HEAT: Record<TimelineDensityLevel, string> = {
  0: "bg-bg-sunken/70 border border-border/50",
  1: "bg-fg/12 hover:bg-fg/22 border border-transparent",
  2: "bg-fg/28 hover:bg-fg/38 border border-transparent",
  3: "bg-fg/52 hover:bg-fg/65 border border-transparent",
  4: "bg-fg/80 hover:bg-fg/92 border border-transparent",
};

const SWATCH: Record<TimelineDensityLevel, string> = {
  0: "bg-bg-sunken border border-border/70",
  1: "bg-fg/12",
  2: "bg-fg/28",
  3: "bg-fg/52",
  4: "bg-fg/80",
};

export function formatMonth(month: string, compact = false): string {
  const parsed = parseMonthKey(month);
  if (!parsed) return month;
  return new Intl.DateTimeFormat(effectiveLanguage(), { month: compact ? "short" : "long", year: "numeric", timeZone: "UTC" }).format(new Date(Date.UTC(parsed.year, parsed.monthNumber - 1, 1)));
}

type Hovered = { kind: "month"; cell: TimelineMonthCell } | { kind: "year"; year: number; total: number; activeMonths: number } | null;

export function TimeJumpControl(props: {
  buckets: TimelineBucket[];
  /** The month the wall shows (`YYYY-MM`), or null. */
  activeMonth: string | null;
  /** The wall is at its newest end (web/'s jumpedToLatest): Latest is then disabled on the latest month. Default true. */
  jumpedToLatest?: boolean;
  onJump: (bucket: TimelineBucket) => void;
  onLatest: () => void;
}) {
  const open = signal(false);
  const hovered = signal<Hovered>(null);
  const matrix = computed(() => groupTimelineByYear(props.buckets));
  const active = () => props.activeMonth ?? matrix().latest?.month ?? null;
  const activeCount = () => props.buckets.find((bucket) => bucket.month === active())?.count ?? matrix().latest?.count ?? 0;
  const activeYear = () => (active() ? parseMonthKey(active()!)?.year : undefined) ?? matrix().latest?.year;
  const atLatest = () => (props.jumpedToLatest ?? true) && active() === matrix().latest?.month;
  const setOpen = (next: boolean) => {
    open.set(next);
    if (!next) hovered.set(null);
  };
  const select = (cell: TimelineMonthCell) => {
    setOpen(false);
    props.onJump({ month: cell.month, count: cell.count, offset: cell.offset });
  };
  registerShortcuts([{ id: "assets.timeJump", keys: "g", label: () => t("assets.timeJump.buttonLabel"), when: "notEditing", run: () => matrix().rows.length > 0 && setOpen(!open()) }]);
  return (
    <If when={matrix().latest}>
      <Popover
        open={open()}
        onOpenChange={setOpen}
        align="end"
        placement="bottom"
        trigger={
          <Pressable
            label={t("assets.timeJump.buttonLabel")}
            testID="time-jump-trigger"
            expanded={open()}
            hasPopup
            onPress={() => undefined}
            class={`h-7 flex-row items-center gap-2 rounded-md border bg-bg px-2.5 ${motion.colors} ${open() ? "border-accent" : "border-border-strong hover:bg-hover"}`}
          >
            <View class="text-fg-subtle">
              <Icon name="lucide/calendar" size={14} />
            </View>
            <Text class="tabular-nums text-sm font-medium text-fg">{active() ? formatMonth(active()!, true) : ""}</Text>
            <Text class="tabular-nums text-xs text-fg-subtle">{String(activeCount())}</Text>
            <View class={`${motion.transform} ${open() ? "rotate-180 text-accent-text" : "text-fg-subtle"}`}>
              <Icon name="lucide/chevron-down" size={14} />
            </View>
          </Pressable>
        }
      >
        <View testID="time-jump-matrix" class="w-80 gap-3">
          {/* The archive's year span and the way back to the latest. */}
          <View class="flex-row items-center justify-between gap-2">
            <View>
              <View class="flex-row items-center gap-1.5">
                <Text class="tabular-nums text-sm font-medium text-fg">{String(matrix().minYear)}</Text>
                <If when={matrix().maxYear !== matrix().minYear}>
                  <View class="text-fg-subtle">
                    <Icon name="lucide/arrow-right" size={12} />
                  </View>
                  <Text class="tabular-nums text-sm font-medium text-fg">{String(matrix().maxYear)}</Text>
                </If>
              </View>
              <Text class="tabular-nums text-xs text-fg-subtle">{tn("assets.timeJump.summary", matrix().totalAssets, { years: matrix().rows.length })}</Text>
            </View>
            <Button
              size="sm"
              variant="ghost"
              leadingIcon="lucide/corner-up-left"
              label={t("assets.timeJump.latest")}
              disabled={atLatest()}
              onPress={() => {
                setOpen(false);
                props.onLatest();
              }}
            />
          </View>
          {/* Column heads: Year, then the months 1 to 12, in label type. */}
          <View class="flex-row items-center gap-1 px-1">
            <LabelText class="w-12 shrink-0">{t("assets.timeJump.year")}</LabelText>
            <View class="flex-1 flex-row gap-1">
              {MONTH_NUMBERS.map((month) => (
                <LabelText numeric class="flex-1 text-center">
                  {String(month)}
                </LabelText>
              ))}
            </View>
          </View>
          <Scroll class="max-h-56">
            <View class="gap-1 px-1 py-1" onMouseLeave={() => hovered.set(null)}>
              <Each of={matrix().rows} key={(row) => row.year}>
                {(row) => {
                  const yearHover = () => hovered.set({ kind: "year", year: row().year, total: row().total, activeMonths: row().activeMonths });
                  return (
                    <View class="flex-row items-center gap-1">
                      {/* A year goes to its latest month. */}
                      <View onMouseEnter={yearHover} onFocusIn={yearHover}>
                        <Pressable
                          label={String(row().year)}
                          onPress={() => {
                            const latest = [...row().months].reverse().find((cell): cell is TimelineMonthCell => cell !== null);
                            if (latest) select(latest);
                          }}
                          class={`h-5 w-12 shrink-0 justify-center rounded-sm px-1 ${motion.colors} hover:bg-hover`}
                        >
                          <Text class={`tabular-nums text-xs ${activeYear() === row().year ? "font-semibold text-accent-text" : "font-medium text-fg-muted"}`}>{String(row().year)}</Text>
                        </Pressable>
                      </View>
                      <View class="flex-1 flex-row gap-1">
                        {row().months.map((cell) =>
                          cell ? (
                            <View class="flex-1" onMouseEnter={() => hovered.set({ kind: "month", cell })} onFocusIn={() => hovered.set({ kind: "month", cell })}>
                              <Pressable
                                label={`${formatMonth(cell.month)}, ${tn("assets.timeJump.monthCount", cell.count)}`}
                                pressed={cell.month === active()}
                                onPress={() => select(cell)}
                                class={`h-5 w-full rounded-sm ${motion.colors} ${cell.month === active() ? "bg-accent outline-2 outline-offset-1 outline-accent" : HEAT[timelineDensityLevel(cell.count, matrix().maxCount)]}`}
                              />
                            </View>
                          ) : (
                            <View accessibilityElementsHidden class={`h-5 flex-1 rounded-sm ${HEAT[0]}`} />
                          ),
                        )}
                      </View>
                    </View>
                  );
                }}
              </Each>
            </View>
          </Scroll>
          {/* The live inspector, or the shown month and the density legend. */}
          <View class="h-8 flex-row items-center justify-between gap-2 border-t border-border pt-2">
            {hovered()?.kind === "month" ? (
              <>
                <Text class="tabular-nums text-xs font-medium text-fg">{formatMonth((hovered() as { cell: TimelineMonthCell }).cell.month)}</Text>
                <Text class="tabular-nums text-xs text-fg-muted">{tn("assets.timeJump.monthCount", (hovered() as { cell: TimelineMonthCell }).cell.count)}</Text>
              </>
            ) : hovered()?.kind === "year" ? (
              <>
                <Text class="tabular-nums text-xs font-medium text-fg">{String((hovered() as { year: number }).year)}</Text>
                <Text class="tabular-nums text-xs text-fg-muted">
                  {tn("assets.timeJump.yearSummary", (hovered() as { total: number }).total, { months: (hovered() as { activeMonths: number }).activeMonths })}
                </Text>
              </>
            ) : (
              <>
                <Text class="tabular-nums text-xs text-fg-subtle">{active() ? formatMonth(active()!) : ""}</Text>
                <View accessibilityLabel={t("assets.timeJump.densityScale")} class="flex-row items-center gap-1">
                  <LabelText>{t("assets.timeJump.less")}</LabelText>
                  {([0, 1, 2, 3, 4] as const).map((level) => (
                    <View class={`size-2.5 rounded-sm ${SWATCH[level]}`} />
                  ))}
                  <LabelText>{t("assets.timeJump.more")}</LabelText>
                </View>
              </>
            )}
          </View>
        </View>
      </Popover>
    </If>
  );
}
