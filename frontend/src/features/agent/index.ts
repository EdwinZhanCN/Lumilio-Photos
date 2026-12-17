// The Agent: the top bar's island and the right-edge panel, over one thread.
export { Island, IslandSlot } from "./Island";
export { AgentPanel, resizingPanel } from "./Panel";
export { LumilioAgentStrings } from "./strings";
export { askAbout, resetAgentSession, islandActive, setAgentNavigator, viewerHostsPanel } from "./store";
export { PinboardPage } from "./PinboardPage";
/** Settings → AI calls it after a save (web/ invalidates the capability query). */
export { refreshAgentAvailability } from "./composer";
