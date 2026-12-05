import { Tooltip as BaseTooltip } from "@base-ui/react/tooltip";
import type { ReactElement, ReactNode } from "react";
import { popupMotion } from "../motion";
import { useThemeScopeProps } from "./layer";

export interface TooltipProps {
  /** One optional sentence. Never something required to proceed. */
  content: ReactNode;
  side?: "top" | "bottom" | "left" | "right";
  align?: "start" | "center" | "end";
  /** The control being described; it must accept a ref and DOM props. */
  children: ReactElement;
  disabled?: boolean;
}

/**
 * Explains a control in one sentence on hover or keyboard focus. Sits on the
 * tooltip layer so it shows above dialogs and the viewer.
 */
export function Tooltip({
  content,
  side = "top",
  align = "center",
  children,
  disabled,
}: TooltipProps) {
  if (disabled || content === null || content === undefined || content === "") return children;
  return (
    <BaseTooltip.Root>
      <BaseTooltip.Trigger render={children as ReactElement<Record<string, unknown>>} />
      <BaseTooltip.Portal {...useThemeScopeProps()}>
        <BaseTooltip.Positioner side={side} align={align} sideOffset={6} className="z-tooltip">
          <BaseTooltip.Popup
            className={`max-w-64 rounded-md bg-fg px-2 py-1 text-caption text-ink-fg shadow-overlay ${popupMotion}`}
          >
            {content}
          </BaseTooltip.Popup>
        </BaseTooltip.Positioner>
      </BaseTooltip.Portal>
    </BaseTooltip.Root>
  );
}

/** Shares hover delay between neighbouring tooltips; mounted once by `app`. */
export const TooltipProvider = BaseTooltip.Provider;
