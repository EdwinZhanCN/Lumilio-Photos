import { create } from "zustand";

/**
 * Whether the top-bar island is a search field or the assistant's prompt.
 * It outlives the island itself, so the narrow top bar can fold the island
 * away and bring it back in the same mode; a run is never tied to it.
 */
interface IslandStore {
  mode: "search" | "agent";
  setMode: (mode: "search" | "agent") => void;
}

export const useIslandStore = create<IslandStore>((set) => ({
  mode: "search",
  setMode: (mode) => set({ mode }),
}));
