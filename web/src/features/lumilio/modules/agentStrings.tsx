import { useMemo, type ReactNode } from "react";
import { AgentStringsProvider, type AgentStrings } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

/** The agent surfaces' copy, from the assistant's translations. */
export function useAgentStringsFromI18n(): Partial<AgentStrings> {
  const { t } = useI18n();
  return useMemo(
    () => ({
      search: t("shell.search.assets", "Search assets"),
      clearSearch: t("lumilio.island.clearSearch", "Clear search"),
      activate: t("lumilio.island.activate", "Ask the assistant"),
      deactivate: t("lumilio.island.deactivate", "Back to search"),
      prompt: t("lumilio.input.prompt", "Ask the assistant"),
      followUp: t("lumilio.island.followUp", "Follow up"),
      working: t("lumilio.dock.busy", "Working"),
      approvalRequired: t("lumilio.island.waiting", "Waiting for you"),
      done: t("lumilio.island.done", "Done"),
      expand: t("lumilio.island.expand", "Show the steps"),
      collapse: t("lumilio.island.collapse", "Collapse"),
      send: t("lumilio.input.send", "Send"),
      stop: t("lumilio.input.stop", "Stop generation"),
      modes: t("lumilio.mention.quickActions", "Quick Actions"),
      mentions: t("lumilio.mention.mention", "Mention"),
      noModes: t("lumilio.mention.noResults", "No results"),
      noMentions: t("lumilio.mention.noResults", "No results"),
      removeChip: (label: string) =>
        t("lumilio.mention.remove", { defaultValue: "Remove {{label}}", label }),
      approve: t("lumilio.chat.confirmation.confirm", "Confirm"),
      cancel: t("common.cancel", "Cancel"),
      showAllSteps: t("lumilio.island.showAllSteps", "Show all steps"),
      pullToCollapse: t("lumilio.island.pullToCollapse", "Pull to collapse"),
      releaseToCollapse: t("lumilio.island.releaseToCollapse", "Release to collapse"),
      openInPanel: t("lumilio.island.openInPanel", "Open in the assistant panel"),
      composer: t("lumilio.input.label", "Message to the assistant"),
      composerMode: (mode: string) =>
        t("lumilio.input.modePrompt", { defaultValue: "Continue in {{mode}} mode…", mode }),
      pickMode: t("lumilio.mention.quickActions", "Quick Actions"),
      pickMention: t("lumilio.mention.mention", "Mention"),
      navigate: t("lumilio.mention.navigate", "Navigate"),
      select: t("lumilio.mention.select", "Select"),
      steps: (count: number) =>
        t("lumilio.steps.count", { defaultValue: "{{count}} steps", count }),
    }),
    [t],
  );
}

/** Fills the agent surfaces' copy for everything inside it. */
export function LumilioAgentStrings({ children }: { children: ReactNode }) {
  const strings = useAgentStringsFromI18n();
  return <AgentStringsProvider strings={strings}>{children}</AgentStringsProvider>;
}
