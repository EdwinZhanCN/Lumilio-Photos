import React from "react";
import { Minus, Plus } from "lucide-react";
import { Alert, Button, IconButton, Spinner } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { MAX_ZOOM, MIN_ZOOM, type ViewportZoom } from "./useViewportZoom";

type StatusBarProps = {
  zoom: ViewportZoom;
  /** Output size in pixels once known, as "6000 × 4000". */
  dimensions: string | null;
  engine?: string;
  /** The preview is loading or re-rendering. */
  busy: boolean;
  /** A failure to say in words, with a way to dismiss it. */
  error: string | null;
  onDismissError: () => void;
};

function Fact({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <span className="flex items-baseline gap-1.5 whitespace-nowrap text-caption">
      <span className="text-on-media-muted">{label}</span>
      <span className="tabular-nums text-on-media">{children}</span>
    </span>
  );
}

/**
 * A thin strip docked under the canvas: the zoom, the output size, the render
 * backend, and a sentence while the preview is working. A failure opens a row
 * above it instead of floating over the picture.
 */
export function StatusBar({
  zoom,
  dimensions,
  engine,
  busy,
  error,
  onDismissError,
}: StatusBarProps): React.JSX.Element {
  const { t } = useI18n();

  return (
    <div className="bg-media-panel text-on-media">
      {error ? (
        <div className="border-t border-on-media-border px-3 py-2">
          <Alert
            tone="danger"
            title={t("studio.editor.renderFailed", { defaultValue: "Render failed" })}
            onDismiss={onDismissError}
          >
            {error}
          </Alert>
        </div>
      ) : null}
      <footer className="flex h-8 items-center gap-4 border-t border-on-media-border px-3">
        <p
          className="flex min-w-0 flex-1 items-center gap-2 truncate text-caption text-on-media-muted"
          aria-live="polite"
        >
          {busy ? (
            <>
              <Spinner size={12} label={null} />
              {t("studio.editor.rendering", { defaultValue: "Rendering preview…" })}
            </>
          ) : null}
        </p>
        <div
          className="flex items-center gap-1"
          role="group"
          aria-label={t("studio.editor.zoom", { defaultValue: "Zoom" })}
        >
          <IconButton
            onMedia
            size="sm"
            icon={<Minus />}
            label={t("studio.editor.zoomOut", { defaultValue: "Zoom out" })}
            disabled={zoom.scale <= MIN_ZOOM + 0.001}
            onClick={() => zoom.zoomTo(zoom.scale / 1.25)}
          />
          <Button
            variant="ghost"
            size="sm"
            className="min-w-14 tabular-nums"
            aria-label={t("studio.editor.fitToScreen", { defaultValue: "Fit to screen" })}
            onClick={zoom.fit}
          >
            {zoom.fitMode
              ? t("studio.editor.fit", { defaultValue: "Fit" })
              : `${Math.round(zoom.scale * 100)}%`}
          </Button>
          <IconButton
            onMedia
            size="sm"
            icon={<Plus />}
            label={t("studio.editor.zoomIn", { defaultValue: "Zoom in" })}
            disabled={zoom.scale >= MAX_ZOOM - 0.001}
            onClick={() => zoom.zoomTo(zoom.scale * 1.25)}
          />
        </div>
        <span className="hidden sm:inline">
          <Fact label={t("studio.editor.dimensions", { defaultValue: "Dimensions" })}>
            {dimensions ?? "—"}
          </Fact>
        </span>
        {engine ? (
          <span className="hidden md:inline">
            <Fact label={t("studio.editor.renderer", { defaultValue: "Renderer" })}>{engine}</Fact>
          </span>
        ) : null}
      </footer>
    </div>
  );
}
