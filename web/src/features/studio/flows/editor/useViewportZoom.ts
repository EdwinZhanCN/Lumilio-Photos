import { useCallback, useState } from "react";

export const MIN_ZOOM = 0.25;
export const MAX_ZOOM = 5;

export type ViewportZoom = {
  /** True while the photo is fitted to the viewport. */
  fitMode: boolean;
  /** The scale relative to the fitted size: 1 when fitted. */
  scale: number;
  zoomTo: (value: number) => void;
  fit: () => void;
  toggle: () => void;
};

const clampZoom = (value: number) => Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, value));

/** Zoom state shared by the canvas and the status bar's zoom controls. */
export function useViewportZoom(): ViewportZoom {
  const [zoom, setZoom] = useState(1);
  const [fitMode, setFitMode] = useState(true);

  const zoomTo = useCallback((value: number) => {
    setFitMode(false);
    setZoom(clampZoom(value));
  }, []);
  const fit = useCallback(() => {
    setFitMode(true);
    setZoom(1);
  }, []);
  const toggle = useCallback(() => {
    if (fitMode) zoomTo(2);
    else fit();
  }, [fitMode, zoomTo, fit]);

  return { fitMode, scale: fitMode ? 1 : zoom, zoomTo, fit, toggle };
}
