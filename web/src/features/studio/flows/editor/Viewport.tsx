import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useI18n } from "@/lib/i18n";
import { type ViewportZoom, MAX_ZOOM, MIN_ZOOM } from "./useViewportZoom";

const VIEWPORT_PAD = 48;

type ViewportProps = {
  /**
   * Receives the preview canvas element once, so the editor can hand its
   * control to the render worker via `transferControlToOffscreen`.
   */
  onCanvasReady: (canvas: HTMLCanvasElement) => void;
  /**
   * Identity of the current photo. A change remounts the canvas, because
   * `transferControlToOffscreen` may be called only once per element, so each
   * asset needs a fresh one to hand to its worker.
   */
  canvasKey: string;
  /** Untouched original object URL, shown while "Before" is held. */
  originalUrl: string | null;
  showOriginal: boolean;
  /** Aspect (w/h) of the composed preview the worker draws; sizes the canvas box. */
  outputAspect: number;
  /** Aspect (w/h) of the untouched original; sizes the "Before" image box. */
  originalAspect: number;
  /** True once the worker has drawn at least one frame. */
  ready: boolean;
  zoom: ViewportZoom;
  fileName: string;
  /** Rendered over the canvas box (e.g. the crop overlay), aligned to the image. */
  overlay?: React.ReactNode;
};

/**
 * The object of the Workbench: the photograph on the surround. It draws
 * nothing but the picture, so it carries no frame, shadow or backdrop; zoom
 * controls and status live in the status bar.
 */
export function Viewport({
  onCanvasReady,
  canvasKey,
  originalUrl,
  showOriginal,
  outputAspect,
  originalAspect,
  ready,
  zoom,
  fileName,
  overlay,
}: ViewportProps): React.JSX.Element {
  const { t } = useI18n();
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const [box, setBox] = useState({ w: 0, h: 0 });

  const displayedAr = showOriginal ? originalAspect : outputAspect;

  const canvasCallback = useCallback(
    (node: HTMLCanvasElement | null) => {
      if (node) onCanvasReady(node);
    },
    [onCanvasReady],
  );

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    setBox({ w: el.clientWidth, h: el.clientHeight });
    const ro = new ResizeObserver((entries) => {
      const cr = entries[0].contentRect;
      setBox({ w: cr.width, h: cr.height });
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const fit = useMemo(() => {
    const availW = Math.max(0, box.w - VIEWPORT_PAD * 2);
    const availH = Math.max(0, box.h - VIEWPORT_PAD * 2);
    if (availW <= 0 || availH <= 0 || !Number.isFinite(displayedAr) || displayedAr <= 0) {
      return { w: 0, h: 0 };
    }
    let w = availW;
    let h = w / displayedAr;
    if (h > availH) {
      h = availH;
      w = h * displayedAr;
    }
    return { w, h };
  }, [box, displayedAr]);

  const boxW = fit.w * zoom.scale;
  const boxH = fit.h * zoom.scale;

  const { zoomTo, toggle, fitMode, scale } = zoom;
  const onWheel = useCallback(
    (e: React.WheelEvent) => {
      if (!(e.ctrlKey || e.metaKey)) return;
      e.preventDefault();
      const factor = e.deltaY < 0 ? 1.12 : 1 / 1.12;
      zoomTo(Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, scale * factor)));
    },
    [scale, zoomTo],
  );

  return (
    <div className="relative isolate flex min-w-0 flex-1">
      <div
        ref={scrollRef}
        onWheel={onWheel}
        onDoubleClick={toggle}
        className="absolute inset-0 overflow-auto"
      >
        <div
          className="flex min-h-full min-w-full items-center justify-center"
          style={{ padding: `${VIEWPORT_PAD}px` }}
        >
          <div
            className={`relative shrink-0 ${fitMode ? "" : "cursor-zoom-out"}`}
            style={{ width: `${boxW}px`, height: `${boxH}px` }}
          >
            {/* The worker owns this canvas after transferControlToOffscreen; we
                never touch its backing size, only its CSS display size. */}
            <canvas
              key={canvasKey}
              ref={canvasCallback}
              className="absolute inset-0 h-full w-full"
              style={{ display: showOriginal ? "none" : "block" }}
            />
            {showOriginal && originalUrl ? (
              <img
                src={originalUrl}
                alt={fileName}
                className="absolute inset-0 h-full w-full object-contain"
                draggable={false}
              />
            ) : null}
            {overlay}
          </div>
        </div>
      </div>

      {!ready && !showOriginal ? (
        <p className="pointer-events-none absolute inset-0 grid place-items-center text-body text-on-media-muted">
          {t("studio.editor.waiting", { defaultValue: "Waiting for preview" })}
        </p>
      ) : null}
    </div>
  );
}
