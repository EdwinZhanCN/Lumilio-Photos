import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";
import { useDockStore } from "@/lib/assistant";

export const PANEL_MIN_WIDTH = 320;
export const PANEL_MAX_WIDTH = 640;
export const PANEL_DEFAULT_WIDTH = 400;

/** Client-only preference: the docked panel's width in px. */
export const ASSISTANT_PANEL_STORAGE_KEY = "lumilio.assistant.panel";
export const ASSISTANT_PANEL_STORAGE_VERSION = 1 as const;

export type PanelTab = "chat" | "pins";

export function clampPanelWidth(width: number): number {
  if (!Number.isFinite(width)) return PANEL_DEFAULT_WIDTH;
  return Math.min(PANEL_MAX_WIDTH, Math.max(PANEL_MIN_WIDTH, Math.round(width)));
}

interface PanelStore {
  /** Docked width in px, remembered across visits. */
  width: number;
  /** The panel fills the content area. Session only; closing resets it. */
  maximised: boolean;
  tab: PanelTab;
  setWidth: (width: number) => void;
  setMaximised: (maximised: boolean) => void;
  setTab: (tab: PanelTab) => void;
}

/**
 * Presentation state of the assistant panel. Whether the panel is open stays
 * with {@link useDockStore} (`collapsedOverride === false`), so the shell's
 * toggle and shortcut keep working through the same store.
 */
export const usePanelStore = create<PanelStore>()(
  persist(
    (set) => ({
      width: PANEL_DEFAULT_WIDTH,
      maximised: false,
      tab: "chat",
      setWidth: (width) => set({ width: clampPanelWidth(width) }),
      setMaximised: (maximised) => set({ maximised }),
      setTab: (tab) => set({ tab }),
    }),
    {
      name: ASSISTANT_PANEL_STORAGE_KEY,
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

/** Open the panel, optionally on a tab and maximised. */
export function openAssistantPanel(options: { tab?: PanelTab; maximised?: boolean } = {}): void {
  const panel = usePanelStore.getState();
  if (options.tab) panel.setTab(options.tab);
  if (options.maximised !== undefined) panel.setMaximised(options.maximised);
  useDockStore.getState().setCollapsed(false);
}

export function closeAssistantPanel(): void {
  useDockStore.getState().setCollapsed(true);
}

/** Whether the panel is open. */
export function useAssistantPanelOpen(): boolean {
  return useDockStore((state) => state.collapsedOverride === false);
}
