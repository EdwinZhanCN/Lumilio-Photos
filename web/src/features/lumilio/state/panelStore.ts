import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";
import { useDockStore } from "@/lib/agent";

export const PANEL_MIN_WIDTH = 320;
export const PANEL_MAX_WIDTH = 640;
export const PANEL_DEFAULT_WIDTH = 400;

/** Client-only preference: the docked panel's width in px. */
export const AGENT_PANEL_STORAGE_KEY = "lumilio.agent.panel";
export const ASSISTANT_PANEL_STORAGE_VERSION = 1 as const;

export function clampPanelWidth(width: number): number {
  if (!Number.isFinite(width)) return PANEL_DEFAULT_WIDTH;
  return Math.min(PANEL_MAX_WIDTH, Math.max(PANEL_MIN_WIDTH, Math.round(width)));
}

interface PanelStore {
  /** Docked width in px, remembered across visits. */
  width: number;
  /** The panel fills the content area. Session only; closing resets it. */
  maximised: boolean;
  setWidth: (width: number) => void;
  setMaximised: (maximised: boolean) => void;
}

/**
 * Presentation state of the agent panel. Whether the panel is open stays
 * with {@link useDockStore} (`collapsedOverride === false`), so the shell's
 * shortcut and viewer button keep working through the same store.
 */
export const usePanelStore = create<PanelStore>()(
  persist(
    (set) => ({
      width: PANEL_DEFAULT_WIDTH,
      maximised: false,
      setWidth: (width) => set({ width: clampPanelWidth(width) }),
      setMaximised: (maximised) => set({ maximised }),
    }),
    {
      name: AGENT_PANEL_STORAGE_KEY,
      version: ASSISTANT_PANEL_STORAGE_VERSION,
      storage: createJSONStorage(() => localStorage),
      partialize: (state) => ({ width: state.width }),
      merge: (persisted, current) => {
        const stored = (persisted as Partial<PanelStore> | undefined)?.width;
        return {
          ...current,
          width: typeof stored === "number" ? clampPanelWidth(stored) : current.width,
        };
      },
    },
  ),
);

/** Open the agent panel, optionally maximised. */
export function openAgentPanel(options: { maximised?: boolean } = {}): void {
  const panel = usePanelStore.getState();
  if (options.maximised !== undefined) panel.setMaximised(options.maximised);
  useDockStore.getState().setCollapsed(false);
}

export function closeAgentPanel(): void {
  useDockStore.getState().setCollapsed(true);
}

/** Whether the panel is open. */
export function useAgentPanelOpen(): boolean {
  return useDockStore((state) => state.collapsedOverride === false);
}
