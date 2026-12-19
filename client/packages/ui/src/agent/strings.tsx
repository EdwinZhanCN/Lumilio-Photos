// Product copy boundary for lumilio-ui/agent (contract 6):
// packages/ui holds no translations; the app fills AgentStringsProvider from
// nsh/i18n, and defaultAgentStrings supplies English fallbacks for tests and
// the gallery.
import { computed, context, type Accessor } from "nsh";
import type { JSX } from "nsh/jsx-runtime";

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
  activate: "Ask Lumilio",
  deactivate: "Back to search",
  prompt: "Ask Lumilio",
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
  openInPanel: "Open in the Agent panel",
  composer: "Message to Lumilio Agent",
  composerMode: (mode) => `Continue in ${mode} mode`,
  pickMode: "Modes",
  pickMention: "Mention",
  navigate: "Navigate",
  select: "Select",
  steps: (count) => `${count} steps`,
};

const AgentStringsContext = context<Accessor<AgentStrings>>(() => defaultAgentStrings);

export function AgentStringsProvider(props: {
  strings: Partial<AgentStrings> | Accessor<Partial<AgentStrings>>;
  children?: JSX.Element;
}) {
  const merged = computed<AgentStrings>(() => {
    const partial = typeof props.strings === "function" ? props.strings() : props.strings;
    return { ...defaultAgentStrings, ...partial };
  });
  return <AgentStringsContext.Provider value={merged}>{props.children}</AgentStringsContext.Provider>;
}

/** Reactive accessor for the active AgentStrings. */
export function useAgentStrings(): Accessor<AgentStrings> {
  return AgentStringsContext();
}
