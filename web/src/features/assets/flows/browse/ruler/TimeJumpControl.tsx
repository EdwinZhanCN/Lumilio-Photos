import { useCallback, useEffect, useMemo, useRef, useState, type RefObject } from "react";
import { ArrowRight, Calendar, ChevronDown, CornerUpLeft } from "lucide-react";
import { Button, IconButton, Popover } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import type { TimelineBucket, TimelineHistogram } from "../../../api/useTimelineHistogram";
import {
  groupMonthKey,
  groupTimelineByYear,
  parseMonthKey,
  sectionAtOffset,
  timelineDensityLevel,
  type MeasuredSection,
  type TimelineDensityLevel,
  type TimelineMonthCell,
} from "../../../model/timelineRuler";
import type { BrowseGroup, SortByType } from "../../../types";

const MONTH_NUMBERS = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12] as const;

const HEAT_CELL_CLASS: Record<TimelineDensityLevel, string> = {
  0: "bg-bg-sunken/70 border border-border/50 text-fg-faint cursor-default",
  1: "bg-fg/12 hover:bg-fg/22 border border-transparent text-fg-muted cursor-pointer",
  2: "bg-fg/28 hover:bg-fg/38 border border-transparent text-fg cursor-pointer",
  3: "bg-fg/52 hover:bg-fg/65 border border-transparent text-ink-fg cursor-pointer",
  4: "bg-fg/80 hover:bg-fg/92 border border-transparent text-ink-fg cursor-pointer",
};

const LEGEND_SWATCH_CLASS: Record<TimelineDensityLevel, string> = {
  0: "bg-bg-sunken border border-border/70",
  1: "bg-fg/12",
  2: "bg-fg/28",
  3: "bg-fg/52",
  4: "bg-fg/80",
};

function formatMonth(monthKey: string, locale: string | undefined, compact: boolean): string {
  const parsed = parseMonthKey(monthKey);
  if (!parsed) return monthKey;
  return new Intl.DateTimeFormat(locale || undefined, {
    month: compact ? "short" : "long",
    year: "numeric",
    timeZone: "UTC",
  }).format(new Date(Date.UTC(parsed.year, parsed.monthNumber - 1, 1)));
}

export interface WallMonthState {
  activeMonth: string | null;
  scrolling: boolean;
  scrollFraction: number;
  sections: MeasuredSection[];
}

/**
 * Tracks the currently visible calendar month and active scroll state of the
 * asset wall so the toolbar date pill stays in sync and the quiet edge date
 * hint fades in only while scrolling.
 */
export function useWallMonthTracker(
  scrollRef: RefObject<HTMLDivElement | null>,
  groups: BrowseGroup[],
  sortBy: SortByType,
  contentKey: number,
): WallMonthState {
  const [state, setState] = useState<WallMonthState>({
    activeMonth: null,
    scrolling: false,
    scrollFraction: 0,
    sections: [],
  });
  const idleTimerRef = useRef<number | null>(null);
  const lastScrollTopRef = useRef(0);

  const monthByGroup = useMemo(() => {
    const map = new Map<string, string | null>();
    for (const group of groups) map.set(group.key, groupMonthKey(group, sortBy));
    return map;
  }, [groups, sortBy]);

  const measure = useCallback(
    (fromScroll: boolean) => {
      const element = scrollRef.current;
      if (!element) return;
      const top = element.getBoundingClientRect().top;
      const sections: MeasuredSection[] = Array.from(
        element.querySelectorAll<HTMLElement>("[data-group-key]"),
      ).map((node) => ({
        top: node.getBoundingClientRect().top - top + element.scrollTop,
        month: monthByGroup.get(node.dataset.groupKey ?? "") ?? null,
      }));

      const maxScroll = Math.max(1, element.scrollHeight - element.clientHeight);
      const scrollFraction = Math.min(1, Math.max(0, element.scrollTop / maxScroll));
      const activeSection = sectionAtOffset(sections, element.scrollTop + 48);
      const activeMonth = activeSection?.month ?? null;
      const moved = Math.abs(element.scrollTop - lastScrollTopRef.current) > 1;
      lastScrollTopRef.current = element.scrollTop;

      const showScrollHint =
        fromScroll && moved && element.scrollHeight > element.clientHeight * 1.35;

      if (showScrollHint) {
        if (idleTimerRef.current) window.clearTimeout(idleTimerRef.current);
        idleTimerRef.current = window.setTimeout(() => {
          setState((current) => (current.scrolling ? { ...current, scrolling: false } : current));
        }, 750);
      }

      setState((current) => {
        const scrolling = showScrollHint ? true : current.scrolling;
        if (
          current.activeMonth === activeMonth &&
          current.scrolling === scrolling &&
          Math.abs(current.scrollFraction - scrollFraction) < 0.005 &&
          current.sections.length === sections.length &&
          current.sections.every(
            (section, index) =>
              Math.abs(section.top - sections[index].top) < 1 &&
              section.month === sections[index].month,
          )
        ) {
          return current;
        }
        return { activeMonth, scrolling, scrollFraction, sections };
      });
    },
    [monthByGroup, scrollRef],
  );

  useEffect(() => {
    const element = scrollRef.current;
    if (!element) return;
    let frame = 0;
    let pendingFromScroll = false;

    const schedule = (fromScroll: boolean) => {
      pendingFromScroll = pendingFromScroll || fromScroll;
      if (frame) return;
      frame = requestAnimationFrame(() => {
        frame = 0;
        const wasScroll = pendingFromScroll;
        pendingFromScroll = false;
        measure(wasScroll);
      });
    };

    measure(false);
    const onScroll = () => schedule(true);
    element.addEventListener("scroll", onScroll, { passive: true });
    const observer =
      typeof ResizeObserver === "undefined" ? null : new ResizeObserver(() => schedule(false));
    observer?.observe(element);
    Array.from(element.children).forEach((child) => observer?.observe(child));

    return () => {
      element.removeEventListener("scroll", onScroll);
      observer?.disconnect();
      if (frame) cancelAnimationFrame(frame);
      if (idleTimerRef.current) window.clearTimeout(idleTimerRef.current);
    };
  }, [contentKey, measure, scrollRef]);

  return state;
}

export interface TimeJumpControlProps {
  histogram: TimelineHistogram;
  activeMonth: string | null;
  jumpedToLatest?: boolean;
  compact?: boolean;
  shortcutEnabled?: boolean;
  onJumpToMonth: (bucket: TimelineBucket) => void;
  onJumpToLatest: () => void;
}

/**
 * Toolbar date pill paired with a Year x 12-Month heatmap matrix Popover.
 * Every year in the collection is visible immediately from the server monthly
 * histogram without vertical label collisions.
 */
export function TimeJumpControl({
  histogram,
  activeMonth,
  jumpedToLatest = true,
  compact = false,
  shortcutEnabled = true,
  onJumpToMonth,
  onJumpToLatest,
}: TimeJumpControlProps) {
  const { t, i18n } = useI18n();
  const locale = i18n.resolvedLanguage || i18n.language;
  const [open, setOpen] = useState(false);
  const [hovered, setHovered] = useState<
    | { kind: "month"; cell: TimelineMonthCell }
    | { kind: "year"; year: number; total: number; activeMonths: number }
    | null
  >(null);

  const matrix = useMemo(
    () => (histogram.status === "ready" ? groupTimelineByYear(histogram.buckets) : null),
    [histogram],
  );

  // Toggle the matrix with the `G` shortcut when not typing in an input.
  useEffect(() => {
    if (!shortcutEnabled || !matrix || matrix.rows.length === 0) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.metaKey || event.ctrlKey || event.altKey) return;
      if (event.key !== "g" && event.key !== "G") return;
      const target = event.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.tagName === "SELECT" ||
          target.isContentEditable)
      ) {
        return;
      }
      event.preventDefault();
      setOpen((current) => !current);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [matrix, shortcutEnabled]);

  if (histogram.status !== "ready" || !matrix || !matrix.latest) {
    return null;
  }

  const resolvedActiveKey = activeMonth ?? matrix.latest.month;
  const activeBucket =
    histogram.buckets.find((bucket) => bucket.month === resolvedActiveKey) ?? matrix.latest;
  const activeYear = parseMonthKey(resolvedActiveKey)?.year ?? matrix.latest.year;
  const isAtLatest = jumpedToLatest && resolvedActiveKey === matrix.latest.month;

  const handleSelectCell = (cell: TimelineMonthCell) => {
    setOpen(false);
    setHovered(null);
    onJumpToMonth({ month: cell.month, count: cell.count, offset: cell.offset });
  };

  const handleSelectLatest = () => {
    setOpen(false);
    setHovered(null);
    onJumpToLatest();
  };

  const triggerLabel = t("assets.timeJump.buttonLabel", "Jump to month");
  const trigger = compact ? (
    <IconButton
      label={triggerLabel}
      icon={<Calendar />}
      tooltip={false}
      pressed={open}
      data-testid="time-jump-trigger"
    />
  ) : (
    <button
      type="button"
      aria-label={triggerLabel}
      data-testid="time-jump-trigger"
      className={`inline-flex h-7 items-center gap-2 rounded-md border px-2.5 text-fg transition-colors duration-fast ease-enter ${
        open
          ? "border-accent bg-bg ring-2 ring-accent/25"
          : "border-border-strong bg-bg hover:bg-hover"
      }`}
    >
      <Calendar className="size-3.5 shrink-0 text-fg-subtle" aria-hidden="true" />
      <span className="whitespace-nowrap text-body font-medium tabular-nums">
        {formatMonth(resolvedActiveKey, locale, true)}
      </span>
      <span className="text-caption text-fg-subtle tabular-nums">{activeBucket.count}</span>
      <ChevronDown
        className={`size-3.5 shrink-0 transition-[rotate] duration-fast ease-enter ${
          open ? "rotate-180 text-accent-text" : "text-fg-subtle"
        }`}
        aria-hidden="true"
      />
    </button>
  );

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setHovered(null);
      }}
      align="end"
      side="bottom"
      aria-label={triggerLabel}
      trigger={trigger}
    >
      <div className="flex w-80 flex-col gap-3 select-none" data-testid="time-jump-matrix">
        {/* Header: archive year span + quick return to latest */}
        <div className="flex items-center justify-between gap-2">
          <div className="flex flex-col">
            <div className="flex items-center gap-1.5 text-body font-medium tabular-nums">
              <span>{matrix.minYear}</span>
              {matrix.maxYear !== matrix.minYear ? (
                <>
                  <ArrowRight className="size-3 text-fg-subtle" aria-hidden="true" />
                  <span>{matrix.maxYear}</span>
                </>
              ) : null}
            </div>
            <span className="text-caption text-fg-subtle tabular-nums">
              {t("assets.timeJump.summary", {
                count: matrix.totalAssets,
                years: matrix.rows.length,
                defaultValue: "{{count}} assets across {{years}} years",
              })}
            </span>
          </div>
          <Button
            size="sm"
            variant="ghost"
            leadingIcon={<CornerUpLeft className="size-3.5" />}
            disabled={isAtLatest}
            onClick={handleSelectLatest}
          >
            {t("assets.timeJump.latest", "Latest")}
          </Button>
        </div>

        {/* Column headers: Year + months 1..12 */}
        <div className="flex items-center gap-1 px-1">
          <span className="w-12 shrink-0 text-label text-fg-subtle">
            {t("assets.timeJump.year", "Year")}
          </span>
          <div className="grid flex-1 grid-cols-12 gap-1">
            {MONTH_NUMBERS.map((monthNum) => (
              <span key={monthNum} className="text-center text-label text-fg-subtle tabular-nums">
                {monthNum}
              </span>
            ))}
          </div>
        </div>

        {/* Year rows: padded vertically and horizontally so active accent ring never clips */}
        <div
          className="flex max-h-56 flex-col gap-1 overflow-y-auto px-1 py-1"
          onMouseLeave={() => setHovered(null)}
        >
          {matrix.rows.map((row) => {
            const isCurrentYear = activeYear === row.year;
            const latestInYear = [...row.months]
              .reverse()
              .find((cell): cell is TimelineMonthCell => cell !== null);
            return (
              <div key={row.year} className="flex items-center gap-1">
                <button
                  type="button"
                  className={`flex h-5 w-12 shrink-0 items-center rounded-sm px-1 text-left text-caption tabular-nums transition-colors duration-fast ease-enter hover:bg-hover ${
                    isCurrentYear ? "font-semibold text-accent-text" : "font-medium text-fg-muted"
                  }`}
                  onMouseEnter={() =>
                    setHovered({
                      kind: "year",
                      year: row.year,
                      total: row.total,
                      activeMonths: row.activeMonths,
                    })
                  }
                  onFocus={() =>
                    setHovered({
                      kind: "year",
                      year: row.year,
                      total: row.total,
                      activeMonths: row.activeMonths,
                    })
                  }
                  onClick={() => {
                    if (latestInYear) handleSelectCell(latestInYear);
                  }}
                >
                  {row.year}
                </button>
                <div className="grid flex-1 grid-cols-12 gap-1">
                  {row.months.map((cell, index) => {
                    const monthNumber = index + 1;
                    if (!cell) {
                      return (
                        <span
                          key={monthNumber}
                          aria-hidden="true"
                          className={`h-5 w-full rounded-sm ${HEAT_CELL_CLASS[0]}`}
                        />
                      );
                    }
                    const selected = cell.month === resolvedActiveKey;
                    const level = timelineDensityLevel(cell.count, matrix.maxCount);
                    const cellLabel = `${formatMonth(cell.month, locale, false)}, ${t(
                      "assets.timeJump.monthCount",
                      {
                        count: cell.count,
                        defaultValue: "{{count}} assets",
                      },
                    )}`;
                    return (
                      <button
                        key={monthNumber}
                        type="button"
                        aria-label={cellLabel}
                        aria-pressed={selected}
                        data-month={cell.month}
                        className={`h-5 w-full rounded-sm transition-colors duration-fast ease-enter ${
                          selected
                            ? "bg-accent ring-2 ring-accent ring-offset-1 ring-offset-bg-raised"
                            : HEAT_CELL_CLASS[level]
                        }`}
                        onMouseEnter={() => setHovered({ kind: "month", cell })}
                        onFocus={() => setHovered({ kind: "month", cell })}
                        onClick={() => handleSelectCell(cell)}
                      />
                    );
                  })}
                </div>
              </div>
            );
          })}
        </div>

        {/* Fixed-height live inspector and density legend footer */}
        <div className="flex h-8 items-center justify-between gap-2 border-t border-border pt-2">
          {hovered?.kind === "month" ? (
            <>
              <span className="text-caption font-medium text-fg tabular-nums">
                {formatMonth(hovered.cell.month, locale, false)}
              </span>
              <span className="text-caption text-fg-muted tabular-nums">
                {t("assets.timeJump.monthCount", {
                  count: hovered.cell.count,
                  defaultValue: "{{count}} assets",
                })}
              </span>
            </>
          ) : hovered?.kind === "year" ? (
            <>
              <span className="text-caption font-medium text-fg tabular-nums">{hovered.year}</span>
              <span className="text-caption text-fg-muted tabular-nums">
                {t("assets.timeJump.yearSummary", {
                  count: hovered.total,
                  months: hovered.activeMonths,
                  defaultValue: "{{count}} assets in {{months}} months",
                })}
              </span>
            </>
          ) : (
            <>
              <span className="text-caption text-fg-subtle tabular-nums">
                {formatMonth(resolvedActiveKey, locale, false)}
              </span>
              <div
                className="flex items-center gap-1"
                aria-label={t("assets.timeJump.densityScale", "Density scale")}
              >
                <span className="text-label text-fg-subtle">
                  {t("assets.timeJump.less", "Less")}
                </span>
                {([0, 1, 2, 3, 4] as const).map((level) => (
                  <span
                    key={level}
                    className={`size-2.5 rounded-sm ${LEGEND_SWATCH_CLASS[level]}`}
                  />
                ))}
                <span className="text-label text-fg-subtle">
                  {t("assets.timeJump.more", "More")}
                </span>
              </div>
            </>
          )}
        </div>
      </div>
    </Popover>
  );
}

interface ScrollDateHintProps {
  month: string | null;
  visible: boolean;
  fraction: number;
}

/**
 * Whisper-quiet floating date tag at the wall's right edge that fades in only
 * while the person is actively scrolling and disappears at rest.
 */
export function ScrollDateHint({ month, visible, fraction }: ScrollDateHintProps) {
  const { i18n } = useI18n();
  const locale = i18n.resolvedLanguage || i18n.language;
  if (!month) return null;

  return (
    <div
      aria-hidden="true"
      data-testid="scroll-date-hint"
      className={`pointer-events-none absolute right-3 z-sticky hidden -translate-y-1/2 rounded-full border border-border bg-bg-raised/95 px-2.5 py-0.5 text-caption font-medium text-fg tabular-nums shadow-overlay transition-opacity duration-base ease-enter sm:block ${
        visible ? "opacity-100" : "opacity-0"
      }`}
      style={{
        top: `clamp(24px, ${fraction * 100}%, calc(100% - 24px))`,
      }}
    >
      {formatMonth(month, locale, true)}
    </div>
  );
}
