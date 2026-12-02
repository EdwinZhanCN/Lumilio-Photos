import { createContext, useContext, useMemo, type ReactNode } from "react";

/**
 * The copy of the agent surfaces. `src/ui` holds no product copy: the
 * assistant feature fills this provider from its translations, and the
 * English values are the fallback outside a provider (tests, the gallery).
 */
export interface AgentStrings {
  /** The island's search field: its placeholder and accessible name. */
  search: string;
  clearSearch: string;
  activate: string;
  deactivate: string;
  /** Placeholder and accessible name of the island prompt. */
  prompt: string;
  followUp: string;
  working: string;
  approvalRequired: string;
  done: string;
  expand: string;
  collapse: string;
  send: string;
  stop: string;
  modes: string;
  mentions: string;
  noModes: string;
  noMentions: string;
  removeChip: (label: string) => string;
  approve: string;
  cancel: string;
  showAllSteps: string;
  pullToCollapse: string;
  releaseToCollapse: string;
  openInPanel: string;
  /** The panel composer. */
  composer: string;
  composerMode: (mode: string) => string;
  pickMode: string;
  pickMention: string;
  navigate: string;
  select: string;
  steps: (count: number) => string;
}

export const defaultAgentStrings: AgentStrings = {
  search: "Search assets",
  clearSearch: "Clear search",
  activate: "Ask the assistant",
  deactivate: "Back to search",
  prompt: "Ask the assistant",
  followUp: "Follow up",
  working: "Working",
  approvalRequired: "Waiting for you",
  done: "Done",
  expand: "Show the steps",
  collapse: "Collapse",
  send: "Send",
  stop: "Stop generation",
  modes: "Modes",
  mentions: "Mention",
  noModes: "No matching modes",
  noMentions: "No matching entities",
  removeChip: (label) => `Remove ${label}`,
  approve: "Confirm",
  cancel: "Cancel",
  showAllSteps: "Show all steps",
  pullToCollapse: "Pull to collapse",
  releaseToCollapse: "Release to collapse",
  openInPanel: "Open in the assistant panel",
  composer: "Message to the assistant",
  composerMode: (mode) => `Continue in ${mode} mode`,
  pickMode: "Modes",
  pickMention: "Mention",
  navigate: "Navigate",
  select: "Select",
  steps: (count) => `${count} steps`,
};

const AgentStringsContext = createContext<AgentStrings>(defaultAgentStrings);

export function AgentStringsProvider({
  strings,
  children,
}: {
  strings: Partial<AgentStrings>;
  children: ReactNode;
}) {
  const value = useMemo(() => ({ ...defaultAgentStrings, ...strings }), [strings]);
  return <AgentStringsContext.Provider value={value}>{children}</AgentStringsContext.Provider>;
}

export function useAgentStrings(): AgentStrings {
  return useContext(AgentStringsContext);
}
