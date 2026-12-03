import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ArrowRight, Calendar, ChevronDown, CornerUpLeft, Sparkles } from "lucide-react";
import { Button, Kbd, Popover, SegmentedControl } from "..";
import { cx } from "../cx";
import { GallerySection, Specimen } from "./GallerySection";

interface MonthBucket {
  year: number;
  month: number; // 1..12
  count: number;
}

type DatasetPreset = "realistic" | "archive15" | "sparse";
type PlacementMode = "top-float" | "inline" | "bottom-float";

const MONTH_LABELS = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"] as const;

const MONTH_NAMES = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
] as const;

function makeKey(year: number, month: number): string {
  return `${year}-${String(month).padStart(2, "0")}`;
}

function formatMonthLabel(year: number, month: number): string {
  return `${MONTH_NAMES[month - 1]} ${year}`;
}

function formatCompactMonth(year: number, month: number): string {
  return `${year} ${MONTH_NAMES[month - 1].slice(0, 3)}`;
}

/** Deterministic pseudo-random helper so gallery specimens stay stable across renders. */
function seededValue(year: number, month: number, salt: number): number {
  const n = Math.sin(year * 131 + month * 37 + salt * 17) * 10000;
  return n - Math.floor(n);
}

function buildDataset(preset: DatasetPreset): MonthBucket[] {
  const buckets: MonthBucket[] = [];
  if (preset === "sparse") {
    const entries: Array<[number, number, number]> = [
      [2026, 11, 42],
      [2026, 9, 18],
      [2026, 4, 96],
      [2025, 12, 12],
      [2025, 7, 214],
      [2025, 3, 9],
      [2024, 10, 63],
      [2024, 2, 15],
      [2023, 8, 128],
    ];
    for (const [year, month, count] of entries) {
      buckets.push({ year, month, count });
    }
    return buckets;
  }

  const startYear = preset === "archive15" ? 2012 : 2019;
  const endYear = 2026;
  const salt = preset === "archive15" ? 9 : 3;

  for (let year = endYear; year >= startYear; year -= 1) {
    const maxMonth = year === endYear ? 11 : 12;
    for (let month = maxMonth; month >= 1; month -= 1) {
      const r = seededValue(year, month, salt);
      // Earlier years are intentionally sparser to show why linear scrubbers bunch up.
      const recencyBias = (year - startYear + 1) / (endYear - startYear + 1);
      const seasonalBoost = month === 7 || month === 8 || month === 10 || month === 12 ? 1.55 : 1;
      if (r < (year < 2017 ? 0.42 : 0.16)) {
        continue;
      }
      const peak = r > 0.86 ? 3.2 : r > 0.65 ? 1.6 : 0.7;
      const count = Math.max(2, Math.round(r * 190 * recencyBias * seasonalBoost * peak));
      buckets.push({ year, month, count });
    }
  }
  return buckets;
}

/**
 * Maps a month's count to one of four perceptual density levels (1..4) using a
 * square-root curve so sparse early months remain legible alongside huge trips.
 */
function densityLevel(count: number, maxCount: number): 0 | 1 | 2 | 3 | 4 {
  if (count <= 0 || maxCount <= 0) return 0;
  const ratio = Math.sqrt(count / maxCount);
  if (ratio >= 0.78) return 4;
  if (ratio >= 0.52) return 3;
  if (ratio >= 0.28) return 2;
  return 1;
}

const HEAT_CELL_CLASS: Record<0 | 1 | 2 | 3 | 4, string> = {
  0: "bg-bg-sunken/70 border border-border/50 text-fg-faint cursor-default",
  1: "bg-fg/12 hover:bg-fg/22 border border-transparent text-fg-muted cursor-pointer",
  2: "bg-fg/28 hover:bg-fg/38 border border-transparent text-fg cursor-pointer",
  3: "bg-fg/52 hover:bg-fg/65 border border-transparent text-ink-fg cursor-pointer",
  4: "bg-fg/80 hover:bg-fg/92 border border-transparent text-ink-fg cursor-pointer",
};

const LEGEND_SWATCH_CLASS: Record<0 | 1 | 2 | 3 | 4, string> = {
  0: "bg-bg-sunken border border-border/70",
  1: "bg-fg/12",
  2: "bg-fg/28",
  3: "bg-fg/52",
  4: "bg-fg/80",
};

interface YearRow {
  year: number;
  total: number;
  activeMonths: number;
  months: Array<MonthBucket | null>; // index 0..11
}

function groupByYear(buckets: readonly MonthBucket[]): {
  rows: YearRow[];
  maxCount: number;
  totalAssets: number;
  minYear: number;
  maxYear: number;
} {
  const byYear = new Map<number, YearRow>();
  let maxCount = 0;
  let totalAssets = 0;
  for (const bucket of buckets) {
    if (bucket.count <= 0) continue;
    maxCount = Math.max(maxCount, bucket.count);
    totalAssets += bucket.count;
    let row = byYear.get(bucket.year);
    if (!row) {
      row = {
        year: bucket.year,
        total: 0,
        activeMonths: 0,
        months: Array.from({ length: 12 }, () => null),
      };
      byYear.set(bucket.year, row);
    }
    row.months[bucket.month - 1] = bucket;
    row.total += bucket.count;
    row.activeMonths += 1;
  }
  const rows = Array.from(byYear.values()).toSorted((a, b) => b.year - a.year);
  return {
    rows,
    maxCount,
    totalAssets,
    minYear: rows.at(-1)?.year ?? 0,
    maxYear: rows[0]?.year ?? 0,
  };
}

interface HeatmapMatrixProps {
  buckets: readonly MonthBucket[];
  activeKey: string;
  onSelectMonth: (bucket: MonthBucket) => void;
  onSelectLatest: () => void;
}

function YearMonthHeatmapMatrix({
  buckets,
  activeKey,
  onSelectMonth,
  onSelectLatest,
}: HeatmapMatrixProps) {
  const { rows, maxCount, totalAssets, minYear, maxYear } = useMemo(
    () => groupByYear(buckets),
    [buckets],
  );
  const [hovered, setHovered] = useState<
    | { kind: "month"; bucket: MonthBucket }
    | { kind: "year"; year: number; total: number; activeMonths: number }
    | null
  >(null);

  const activeBucket = useMemo(
    () => buckets.find((item) => makeKey(item.year, item.month) === activeKey) ?? buckets[0],
    [activeKey, buckets],
  );
  const isAtLatest =
    activeBucket &&
    makeKey(activeBucket.year, activeBucket.month) === makeKey(buckets[0].year, buckets[0].month);

  return (
    <div className="flex w-80 flex-col gap-3 select-none">
      {/* Header: archive span + quick return to latest */}
      <div className="flex items-center justify-between gap-2">
        <div className="flex flex-col">
          <div className="flex items-center gap-1.5 text-body font-medium tabular-nums">
            <span>{minYear}</span>
            <ArrowRight className="size-3 text-fg-subtle" aria-hidden="true" />
            <span>{maxYear}</span>
          </div>
          <span className="text-caption text-fg-subtle tabular-nums">
            {totalAssets.toLocaleString()} assets across {rows.length} years
          </span>
        </div>
        <Button
          size="sm"
          variant="ghost"
          leadingIcon={<CornerUpLeft className="size-3.5" />}
          disabled={Boolean(isAtLatest)}
          onClick={onSelectLatest}
        >
          Latest
        </Button>
      </div>

      {/* Month column headers */}
      <div className="grid grid-cols-[3rem_repeat(12,minmax(0,1fr))] items-center gap-1 px-1">
        <span className="text-label text-fg-subtle">Year</span>
        {MONTH_LABELS.map((label) => (
          <span key={label} className="text-center text-label text-fg-subtle tabular-nums">
            {label}
          </span>
        ))}
      </div>

      {/* Year rows: scrollable when archive spans many years */}
      <div
        className="flex max-h-56 flex-col gap-1 overflow-y-auto px-1 py-1"
        onMouseLeave={() => setHovered(null)}
      >
        {rows.map((row) => {
          const isCurrentYear = activeBucket?.year === row.year;
          const latestInYear = [...row.months].reverse().find((m): m is MonthBucket => m !== null);
          return (
            <div
              key={row.year}
              className="grid grid-cols-[3rem_repeat(12,minmax(0,1fr))] items-center gap-1"
            >
              <button
                type="button"
                className={cx(
                  "flex h-5 items-center rounded-sm px-1 text-left text-caption tabular-nums transition-colors duration-fast ease-enter hover:bg-hover",
                  isCurrentYear ? "font-semibold text-accent-text" : "font-medium text-fg-muted",
                )}
                onMouseEnter={() =>
                  setHovered({
                    kind: "year",
                    year: row.year,
                    total: row.total,
                    activeMonths: row.activeMonths,
                  })
                }
                onClick={() => {
                  if (latestInYear) onSelectMonth(latestInYear);
                }}
              >
                {row.year}
              </button>

              {row.months.map((bucket, idx) => {
                const monthNumber = idx + 1;
                if (!bucket) {
                  return (
                    <span
                      key={monthNumber}
                      aria-hidden="true"
                      className={cx("h-5 w-full rounded-sm", HEAT_CELL_CLASS[0])}
                    />
                  );
                }
                const key = makeKey(bucket.year, bucket.month);
                const selected = key === activeKey;
                const level = densityLevel(bucket.count, maxCount);
                return (
                  <button
                    key={monthNumber}
                    type="button"
                    aria-label={`${formatMonthLabel(bucket.year, bucket.month)}, ${bucket.count} assets`}
                    aria-pressed={selected}
                    className={cx(
                      "h-5 w-full rounded-sm transition-colors duration-fast ease-enter",
                      selected
                        ? "bg-accent ring-2 ring-accent ring-offset-1 ring-offset-bg-raised"
                        : HEAT_CELL_CLASS[level],
                    )}
                    onMouseEnter={() => setHovered({ kind: "month", bucket })}
                    onFocus={() => setHovered({ kind: "month", bucket })}
                    onClick={() => onSelectMonth(bucket)}
                  />
                );
              })}
            </div>
          );
        })}
      </div>

      {/* Fixed-height live inspector & density legend footer */}
      <div className="flex h-8 items-center justify-between gap-2 border-t border-border pt-2">
        {hovered?.kind === "month" ? (
          <>
            <span className="text-caption font-medium text-fg tabular-nums">
              {formatMonthLabel(hovered.bucket.year, hovered.bucket.month)}
            </span>
            <span className="text-caption text-fg-muted tabular-nums">
              {hovered.bucket.count.toLocaleString()} assets
            </span>
          </>
        ) : hovered?.kind === "year" ? (
          <>
            <span className="text-caption font-medium text-fg tabular-nums">{hovered.year}</span>
            <span className="text-caption text-fg-muted tabular-nums">
              {hovered.total.toLocaleString()} assets in {hovered.activeMonths} months
            </span>
          </>
        ) : (
          <>
            <span className="text-caption text-fg-subtle tabular-nums">
              {activeBucket
                ? `${formatMonthLabel(activeBucket.year, activeBucket.month)}`
                : "Select a month"}
            </span>
            <div className="flex items-center gap-1" aria-label="Density scale">
              <span className="text-label text-fg-subtle">Less</span>
              {([0, 1, 2, 3, 4] as const).map((level) => (
                <span
                  key={level}
                  className={cx("size-2.5 rounded-sm", LEGEND_SWATCH_CLASS[level])}
                />
              ))}
              <span className="text-label text-fg-subtle">More</span>
            </div>
          </>
        )}
      </div>
    </div>
  );
}

interface TimeJumpPillProps {
  year: number;
  month: number;
  count?: number;
  open?: boolean;
  compact?: boolean;
  showShortcut?: boolean;
  onClick?: () => void;
}

function TimeJumpPill({
  year,
  month,
  count,
  open = false,
  compact = false,
  showShortcut = false,
  onClick,
}: TimeJumpPillProps) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cx(
        "group inline-flex items-center gap-2 border text-fg transition-colors duration-fast ease-enter",
        compact
          ? "h-7 rounded-md border-border-strong bg-bg px-2.5 hover:bg-hover"
          : "h-8 rounded-full border-border-strong bg-bg-raised/95 px-3 shadow-overlay backdrop-blur-sm hover:bg-bg-raised",
        open && "border-accent ring-2 ring-accent/25",
      )}
    >
      <Calendar className="size-3.5 shrink-0 text-fg-subtle" aria-hidden="true" />
      <span className="whitespace-nowrap text-body font-medium tabular-nums">
        {compact ? formatCompactMonth(year, month) : formatMonthLabel(year, month)}
      </span>
      {typeof count === "number" ? (
        <span className="text-caption text-fg-subtle tabular-nums">{count}</span>
      ) : null}
      {showShortcut ? <Kbd>G</Kbd> : null}
      <ChevronDown
        className={cx(
          "size-3.5 shrink-0 text-fg-subtle transition-[rotate] duration-fast ease-enter",
          open && "rotate-180 text-accent-text",
        )}
        aria-hidden="true"
      />
    </button>
  );
}

/**
 * Interactive prototype for the Time Jump Pill + Year x Month Heatmap Matrix
 * Popover, plus a quiet scroll-only edge date hint.
 */
export function TimeJumpGallery() {
  const [preset, setPreset] = useState<DatasetPreset>("realistic");
  const [placement, setPlacement] = useState<PlacementMode>("inline");
  const [open, setOpen] = useState(false);

  const buckets = useMemo(() => buildDataset(preset), [preset]);
  const [activeKey, setActiveKey] = useState(() => makeKey(buckets[0].year, buckets[0].month));
  const [scrolling, setScrolling] = useState(false);
  const [scrollFraction, setScrollFraction] = useState(0);
  const [highlightedKey, setHighlightedKey] = useState<string | null>(null);

  const scrollRef = useRef<HTMLDivElement>(null);
  const scrollTimerRef = useRef<number | null>(null);
  const highlightTimerRef = useRef<number | null>(null);

  useEffect(() => {
    const first = buckets[0];
    if (first) {
      setActiveKey(makeKey(first.year, first.month));
      if (scrollRef.current) {
        scrollRef.current.scrollTop = 0;
      }
      setScrollFraction(0);
    }
  }, [buckets]);

  useEffect(() => {
    return () => {
      if (scrollTimerRef.current) window.clearTimeout(scrollTimerRef.current);
      if (highlightTimerRef.current) window.clearTimeout(highlightTimerRef.current);
    };
  }, []);

  const activeBucket = useMemo(
    () => buckets.find((b) => makeKey(b.year, b.month) === activeKey) ?? buckets[0],
    [activeKey, buckets],
  );

  const handleScroll = useCallback(() => {
    const el = scrollRef.current;
    if (!el) return;

    const maxScroll = Math.max(1, el.scrollHeight - el.clientHeight);
    setScrollFraction(Math.min(1, Math.max(0, el.scrollTop / maxScroll)));
    setScrolling(true);
    if (scrollTimerRef.current) window.clearTimeout(scrollTimerRef.current);
    scrollTimerRef.current = window.setTimeout(() => setScrolling(false), 750);

    const containerTop = el.getBoundingClientRect().top;
    const sections = el.querySelectorAll<HTMLElement>("[data-month-key]");
    let current = buckets[0] ? makeKey(buckets[0].year, buckets[0].month) : "";
    for (const node of sections) {
      const offset = node.getBoundingClientRect().top - containerTop;
      if (offset <= 48) {
        current = node.dataset.monthKey ?? current;
      } else {
        break;
      }
    }
    if (current) setActiveKey(current);
  }, [buckets]);

  const jumpToMonth = useCallback((bucket: MonthBucket) => {
    const key = makeKey(bucket.year, bucket.month);
    setActiveKey(key);
    setOpen(false);
    setHighlightedKey(key);
    if (highlightTimerRef.current) window.clearTimeout(highlightTimerRef.current);
    highlightTimerRef.current = window.setTimeout(() => setHighlightedKey(null), 1100);

    const el = scrollRef.current;
    if (!el) return;
    const target = el.querySelector<HTMLElement>(`[data-month-key="${key}"]`);
    if (target) {
      el.scrollTo({
        top: Math.max(0, target.offsetTop - 48),
        behavior: "smooth",
      });
    }
  }, []);

  const pillPopover = (
    <Popover
      open={open}
      onOpenChange={setOpen}
      align={placement === "bottom-float" ? "end" : "center"}
      side={placement === "bottom-float" ? "top" : "bottom"}
      aria-label="Jump to month"
      trigger={
        <TimeJumpPill
          year={activeBucket.year}
          month={activeBucket.month}
          count={activeBucket.count}
          open={open}
          compact={placement === "inline"}
        />
      }
    >
      <YearMonthHeatmapMatrix
        buckets={buckets}
        activeKey={activeKey}
        onSelectMonth={jumpToMonth}
        onSelectLatest={() => jumpToMonth(buckets[0])}
      />
    </Popover>
  );

  return (
    <GallerySection title="Time Jump Pill & Heatmap Matrix">
      {/* Live interactive workbench */}
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-label text-fg-subtle">Archive</span>
            <SegmentedControl
              size="sm"
              aria-label="Archive density preset"
              value={preset}
              onValueChange={(value) => setPreset(value as DatasetPreset)}
              options={[
                { value: "realistic", label: "8 yrs" },
                { value: "archive15", label: "15 yrs" },
                { value: "sparse", label: "Sparse" },
              ]}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-label text-fg-subtle">Placement</span>
            <SegmentedControl
              size="sm"
              aria-label="Pill placement"
              value={placement}
              onValueChange={(value) => setPlacement(value as PlacementMode)}
              options={[
                { value: "top-float", label: "Top pill" },
                { value: "inline", label: "Toolbar" },
                { value: "bottom-float", label: "Bottom right" },
              ]}
            />
          </div>
        </div>

        {/* Simulated scroll surface focusing strictly on the time navigation interaction */}
        <div className="relative overflow-hidden rounded-lg border border-border bg-bg-sunken">
          {/* Minimal header bar when testing inline toolbar placement */}
          {placement === "inline" ? (
            <div className="flex items-center justify-between border-b border-border bg-bg px-4 py-2">
              <span className="text-caption text-fg-muted">
                Scroll the timeline or click the date pill to jump across years
              </span>
              {pillPopover}
            </div>
          ) : null}

          {/* Floating top-center pill */}
          {placement === "top-float" ? (
            <div className="pointer-events-none absolute inset-x-0 top-3 z-sticky flex justify-center">
              <div className="pointer-events-auto">{pillPopover}</div>
            </div>
          ) : null}

          {/* Floating bottom-right pill */}
          {placement === "bottom-float" ? (
            <div className="pointer-events-none absolute right-4 bottom-3 z-sticky">
              <div className="pointer-events-auto">{pillPopover}</div>
            </div>
          ) : null}

          {/* Quiet scroll-only edge hint (invisible at rest, appears only while scrolling) */}
          <div
            aria-hidden="true"
            className={cx(
              "pointer-events-none absolute right-3 z-sticky -translate-y-1/2 rounded-full border border-border bg-bg-raised/95 px-2.5 py-0.5 text-caption font-medium text-fg shadow-overlay transition-opacity duration-base ease-enter",
              scrolling ? "opacity-100" : "opacity-0",
            )}
            style={{
              top: `clamp(24px, ${scrollFraction * 100}%, calc(100% - 24px))`,
            }}
          >
            {formatCompactMonth(activeBucket.year, activeBucket.month)}
          </div>

          {/* Scrollable abstract month bands */}
          <div
            ref={scrollRef}
            onScroll={handleScroll}
            className="h-72 overflow-y-auto px-4 pt-12 pb-12"
          >
            <div className="flex flex-col gap-5">
              {buckets.map((bucket) => {
                const key = makeKey(bucket.year, bucket.month);
                const isTarget = key === highlightedKey;
                const tileCount = Math.min(10, Math.max(3, Math.ceil(bucket.count / 35)));
                return (
                  <div
                    key={key}
                    data-month-key={key}
                    className={cx(
                      "flex flex-col gap-2 rounded-md p-2 transition-colors duration-base ease-enter",
                      isTarget ? "bg-accent-soft" : "bg-transparent",
                    )}
                  >
                    <div className="flex items-baseline justify-between">
                      <span
                        className={cx(
                          "text-label tabular-nums",
                          isTarget ? "text-accent-text" : "text-fg-muted",
                        )}
                      >
                        {formatMonthLabel(bucket.year, bucket.month)}
                      </span>
                      <span className="text-caption text-fg-subtle tabular-nums">
                        {bucket.count}
                      </span>
                    </div>
                    <div className="grid grid-cols-6 gap-1.5 sm:grid-cols-10">
                      {Array.from({ length: tileCount }, (_, tileIdx) => (
                        <div
                          key={tileIdx}
                          className="aspect-square rounded-sm border border-border/60 bg-bg"
                        />
                      ))}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </div>
      </div>

      {/* Discrete component specimens */}
      <Specimen label="Pill states">
        <TimeJumpPill year={2025} month={11} count={186} />
        <TimeJumpPill year={2025} month={11} count={186} open />
        <TimeJumpPill year={2025} month={11} count={186} compact />
        <TimeJumpPill year={2025} month={11} showShortcut />
      </Specimen>

      <Specimen label="Heatmap matrix surface (static inspection)">
        <div className="rounded-lg border border-border bg-bg-raised p-3 shadow-overlay">
          <YearMonthHeatmapMatrix
            buckets={buckets}
            activeKey={activeKey}
            onSelectMonth={jumpToMonth}
            onSelectLatest={() => jumpToMonth(buckets[0])}
          />
        </div>
        <div className="flex max-w-xs flex-col gap-2 text-caption text-fg-muted">
          <div className="flex items-center gap-1.5 font-medium text-fg">
            <Sparkles className="size-3.5 text-accent-text" aria-hidden="true" />
            <span>Why this replaces the right-edge ruler</span>
          </div>
          <p>
            Every year and month of the archive is visible immediately from one lightweight monthly
            count query, with zero label collisions regardless of how sparse older years are.
          </p>
          <p>
            Silver-gelatin density steps communicate shooting rhythm quietly; the warm accent marks
            only the active month.
          </p>
        </div>
      </Specimen>
    </GallerySection>
  );
}
