import { useCallback, useEffect, useMemo, useRef, useState, type RefObject } from "react";
import { useI18n } from "@/lib/i18n";
import type { TimelineHistogram } from "../../../api/useTimelineHistogram";
import {
  groupMonthKey,
  layoutHairlines,
  sectionAtOffset,
  yearMarksFromHairlines,
  yearMarksFromSections,
  type MeasuredSection,
} from "../../../model/timelineRuler";
import type { BrowseGroup, SortByType } from "../../../types";

interface TimeRulerProps {
  /** The element that scrolls the wall. */
  scrollRef: RefObject<HTMLDivElement | null>;
  /** The groups the wall has loaded; each renders a `[data-group-key]` section. */
  groups: BrowseGroup[];
  sortBy: SortByType;
  /** Assets per month, when the Server can say. */
  histogram: TimelineHistogram;
  /** Changes whenever the wall's height can have changed. */
  contentKey: number;
}

interface Measure {
  sections: MeasuredSection[];
  scrollHeight: number;
  clientHeight: number;
}

const EMPTY_MEASURE: Measure = { sections: [], scrollHeight: 0, clientHeight: 0 };

/**
 * Where something centred on `fraction` of the rail may sit: inside the rail
 * by half its own height at both ends, so the first year label and the
 * position marker are never cut by the wall's top edge.
 */
const insetTop = (fraction: number, halfHeight: number) =>
  `clamp(${halfHeight}px, ${fraction * 100}%, calc(100% - ${halfHeight}px))`;

/** The longest hairline, in px, for the busiest month. */
const HAIRLINE_MAX = 20;
const HAIRLINE_MIN = 3;

/**
 * The time ruler: a quiet column of hairlines at the wall's right edge. With
 * month counts each hairline is a month, as long as that month was busy; until
 * the Server provides them it carries year labels taken from the loaded wall.
 * While the pointer is over it, the date rides beside the pointer with the
 * month's count beneath; dragging moves the wall.
 */
export function TimeRuler({ scrollRef, groups, sortBy, histogram, contentKey }: TimeRulerProps) {
  const { t, i18n } = useI18n();
  const locale = i18n.resolvedLanguage || i18n.language;
  const railRef = useRef<HTMLDivElement>(null);
  const [measure, setMeasure] = useState<Measure>(EMPTY_MEASURE);
  const [scrollTop, setScrollTop] = useState(0);
  const [pointer, setPointer] = useState<{ y: number; height: number; dragging: boolean } | null>(
    null,
  );

  const monthByGroup = useMemo(() => {
    const months = new Map<string, string | null>();
    for (const group of groups) months.set(group.key, groupMonthKey(group, sortBy));
    return months;
  }, [groups, sortBy]);

  const measureNow = useCallback(() => {
    const element = scrollRef.current;
    if (!element) return;
    const top = element.getBoundingClientRect().top;
    const sections = Array.from(element.querySelectorAll<HTMLElement>("[data-group-key]")).map(
      (node) => ({
        top: node.getBoundingClientRect().top - top + element.scrollTop,
        month: monthByGroup.get(node.dataset.groupKey ?? "") ?? null,
      }),
    );
    setMeasure((current) =>
      current.scrollHeight === element.scrollHeight &&
      current.clientHeight === element.clientHeight &&
      current.sections.length === sections.length &&
      current.sections.every(
        (section, index) =>
          Math.abs(section.top - sections[index].top) < 1 &&
          section.month === sections[index].month,
      )
        ? current
        : { sections, scrollHeight: element.scrollHeight, clientHeight: element.clientHeight },
    );
    setScrollTop(element.scrollTop);
  }, [monthByGroup, scrollRef]);

  useEffect(() => {
    const element = scrollRef.current;
    if (!element) return;
    let frame = 0;
    const schedule = () => {
      if (frame) return;
      frame = requestAnimationFrame(() => {
        frame = 0;
        measureNow();
      });
    };
    measureNow();
    element.addEventListener("scroll", schedule, { passive: true });
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(schedule);
    observer?.observe(element);
    Array.from(element.children).forEach((child) => observer?.observe(child));
    return () => {
      element.removeEventListener("scroll", schedule);
      observer?.disconnect();
      if (frame) cancelAnimationFrame(frame);
    };
  }, [contentKey, measureNow, scrollRef]);

  const hairlines = useMemo(
    () => (histogram.status === "ready" ? layoutHairlines(histogram.buckets) : []),
    [histogram],
  );
  const marks = useMemo(
    () =>
      histogram.status === "ready"
        ? yearMarksFromHairlines(hairlines)
        : yearMarksFromSections(measure.sections, measure.scrollHeight),
    [hairlines, histogram.status, measure.scrollHeight, measure.sections],
  );

  const maxScroll = Math.max(1, measure.scrollHeight - measure.clientHeight);
  const visible = measure.scrollHeight > measure.clientHeight * 1.5 && marks.length > 0;

  const formatMonth = useCallback(
    (month: string) => {
      const [year, monthNumber] = month.split("-").map(Number);
      return new Intl.DateTimeFormat(locale || undefined, {
        month: "long",
        year: "numeric",
        timeZone: "UTC",
      }).format(new Date(Date.UTC(year, monthNumber - 1, 1)));
    },
    [locale],
  );

  /** What the pointer is over: a month, its count when known, and where the wall goes. */
  const target = useMemo(() => {
    if (!pointer) return null;
    const fraction = Math.min(1, Math.max(0, pointer.y / (pointer.height || 1)));
    if (histogram.status === "ready" && hairlines.length > 0) {
      const hairline = hairlines[Math.round(fraction * (hairlines.length - 1))];
      const section = measure.sections.find(
        (entry) => entry.month && entry.month <= hairline.month,
      );
      return {
        month: hairline.month,
        count: hairline.count,
        scrollTo: section ? section.top : maxScroll,
      };
    }
    const offset = fraction * maxScroll;
    const section = sectionAtOffset(measure.sections, offset);
    return { month: section?.month ?? null, count: undefined, scrollTo: offset };
  }, [hairlines, histogram.status, maxScroll, measure.sections, pointer]);

  const move = (event: React.PointerEvent<HTMLDivElement>, dragging: boolean) => {
    const rail = railRef.current;
    if (!rail) return;
    const y = event.clientY - rail.getBoundingClientRect().top;
    setPointer({ y, height: rail.clientHeight, dragging });
    if (dragging && scrollRef.current) {
      const fraction = Math.min(1, Math.max(0, y / (rail.clientHeight || 1)));
      if (histogram.status === "ready" && hairlines.length > 0) {
        const hairline = hairlines[Math.round(fraction * (hairlines.length - 1))];
        const section = measure.sections.find(
          (entry) => entry.month && entry.month <= hairline.month,
        );
        scrollRef.current.scrollTop = section ? section.top : maxScroll;
      } else {
        scrollRef.current.scrollTop = fraction * maxScroll;
      }
    }
  };

  if (!visible) return null;

  return (
    <div
      ref={railRef}
      aria-hidden="true"
      data-testid="time-ruler"
      className="absolute inset-y-0 right-0 hidden w-12 cursor-pointer touch-none select-none sm:block"
      onPointerEnter={(event) => move(event, false)}
      onPointerMove={(event) => move(event, event.buttons === 1 && pointer?.dragging === true)}
      onPointerDown={(event) => {
        try {
          event.currentTarget.setPointerCapture(event.pointerId);
        } catch {
          // A pointer that is not active cannot be captured; the drag still follows it.
        }
        move(event, true);
      }}
      onPointerUp={(event) => {
        try {
          event.currentTarget.releasePointerCapture(event.pointerId);
        } catch {
          // Nothing was captured.
        }
        setPointer((current) => (current ? { ...current, dragging: false } : current));
      }}
      onPointerLeave={() => setPointer((current) => (current?.dragging ? current : null))}
    >
      {hairlines.map((hairline) => (
        <i
          key={hairline.month}
          className="absolute right-0 h-px bg-fg-faint"
          style={{
            top: `${hairline.at * 100}%`,
            width: Math.max(HAIRLINE_MIN, hairline.length * HAIRLINE_MAX),
          }}
        />
      ))}
      {marks.map((mark) => (
        <span
          key={mark.year}
          className="absolute right-6 flex -translate-y-1/2 items-center gap-1 text-label text-fg-subtle tabular-nums"
          style={{ top: insetTop(mark.at, 8) }}
        >
          {mark.year}
          {histogram.status === "unavailable" ? <i className="block h-px w-2 bg-fg-faint" /> : null}
        </span>
      ))}
      <b
        className="absolute right-0 h-0.5 w-5 -translate-y-1/2 rounded-full bg-accent"
        style={{ top: insetTop(Math.min(1, Math.max(0, scrollTop / maxScroll)), 2) }}
      />
      {pointer && target?.month ? (
        <div
          className="pointer-events-none absolute right-full mr-2 flex -translate-y-1/2 flex-col rounded-md bg-bg-raised px-3 py-2 shadow-overlay"
          style={{ top: insetTop(pointer.y / (pointer.height || 1), 28) }}
        >
          <span className="text-title whitespace-nowrap">{formatMonth(target.month)}</span>
          {target.count !== undefined ? (
            <span className="text-caption text-fg-muted tabular-nums">
              {t("assets.ruler.count", {
                count: target.count,
                defaultValue: "{{count}} assets",
              })}
            </span>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
