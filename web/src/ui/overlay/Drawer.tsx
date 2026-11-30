import { Drawer as BaseDrawer } from "@base-ui/react/drawer";
import { X } from "lucide-react";
import type { ReactNode } from "react";
import { IconButton } from "../button";
import { useUiStrings } from "../strings";
import {
  OverlayLayer,
  modalLayerClass,
  useLayerStack,
  useOverlayLevel,
  useThemeScopeProps,
} from "./layer";

export type DrawerSide = "left" | "right" | "bottom";

export interface DrawerProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  side?: DrawerSide;
  title: ReactNode;
  children?: ReactNode;
}

const sideClass: Record<DrawerSide, string> = {
  left: "inset-y-0 left-0 w-80 max-w-[85vw] border-r data-starting-style:-translate-x-full data-ending-style:-translate-x-full",
  right:
    "inset-y-0 right-0 w-80 max-w-[85vw] border-l data-starting-style:translate-x-full data-ending-style:translate-x-full",
  bottom:
    "inset-x-0 bottom-0 max-h-[85dvh] rounded-t-lg border-t data-starting-style:translate-y-full data-ending-style:translate-y-full",
};

const swipe = { left: "left", right: "right", bottom: "down" } as const;

/** A panel that slides in from an edge. For narrow screens; wide screens use a `SidePanel`. */
export function Drawer({ open, onOpenChange, side = "right", title, children }: DrawerProps) {
  const strings = useUiStrings();
  const level = useOverlayLevel();
  const isTop = useLayerStack(open);
  const layer = modalLayerClass(level);
  return (
    <BaseDrawer.Root
      open={open}
      swipeDirection={swipe[side]}
      onOpenChange={(next, details) => {
        if (
          !next &&
          (details.reason === "escape-key" || details.reason === "outside-press") &&
          !isTop()
        ) {
          return;
        }
        onOpenChange(next);
      }}
    >
      <BaseDrawer.Portal {...useThemeScopeProps()}>
        <BaseDrawer.Backdrop
          className={`fixed inset-0 bg-scrim ${layer} transition-opacity duration-slow ease-enter data-starting-style:opacity-0 data-ending-style:opacity-0 data-ending-style:duration-slow-exit data-ending-style:ease-exit`}
        />
        <BaseDrawer.Viewport className={`pointer-events-none fixed inset-0 ${layer}`}>
          <BaseDrawer.Popup
            className={`pointer-events-auto fixed ${layer} flex flex-col border-border bg-bg-raised text-fg shadow-modal outline-none transition-transform duration-slow ease-enter data-ending-style:duration-slow-exit data-ending-style:ease-exit ${sideClass[side]}`}
          >
            <OverlayLayer level={level === "lightbox" ? "lightbox" : "modal"}>
              <header className="flex items-center justify-between gap-2 px-4 pt-4 pb-2">
                <BaseDrawer.Title className="text-title">{title}</BaseDrawer.Title>
                <BaseDrawer.Close
                  render={<IconButton label={strings.close} icon={<X />} tooltip={false} />}
                />
              </header>
              <div className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">{children}</div>
            </OverlayLayer>
          </BaseDrawer.Popup>
        </BaseDrawer.Viewport>
      </BaseDrawer.Portal>
    </BaseDrawer.Root>
  );
}
