import { afterEach, describe, expect, it } from "vite-plus/test";
import { useDockStore } from "@/lib/assistant";
import {
  ASSISTANT_PANEL_STORAGE_KEY,
  clampPanelWidth,
  closeAssistantPanel,
  openAssistantPanel,
  PANEL_DEFAULT_WIDTH,
  PANEL_MAX_WIDTH,
  PANEL_MIN_WIDTH,
  usePanelStore,
} from "./panelStore";

afterEach(() => {
  usePanelStore.setState({ width: PANEL_DEFAULT_WIDTH, maximised: false, tab: "chat" });
  useDockStore.setState({ collapsedOverride: null });
});

describe("assistant panel store", () => {
  it("clamps the docked width to 320 and 640 px", () => {
    expect(clampPanelWidth(100)).toBe(PANEL_MIN_WIDTH);
    expect(clampPanelWidth(900)).toBe(PANEL_MAX_WIDTH);
    expect(clampPanelWidth(433.4)).toBe(433);
    expect(clampPanelWidth(Number.NaN)).toBe(PANEL_DEFAULT_WIDTH);
  });

  it("remembers only the width as a client preference", () => {
    usePanelStore.getState().setWidth(512);
    usePanelStore.getState().setMaximised(true);
    usePanelStore.getState().setTab("pins");

    const stored = JSON.parse(localStorage.getItem(ASSISTANT_PANEL_STORAGE_KEY) ?? "{}");
    expect(stored.state).toEqual({ width: 512 });
  });

  it("opens on a tab and maximised through the dock store the shell toggles", () => {
    openAssistantPanel({ tab: "pins", maximised: true });
    expect(useDockStore.getState().collapsedOverride).toBe(false);
    expect(usePanelStore.getState()).toMatchObject({ tab: "pins", maximised: true });

    closeAssistantPanel();
    expect(useDockStore.getState().collapsedOverride).toBe(true);
  });
});
