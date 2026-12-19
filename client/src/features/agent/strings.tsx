// web/'s LumilioAgentStrings: lumilio-ui/agent holds no translations
// (contract 6), so the app fills its copy from Lumilio Agent's translations.
// An accessor, so a language change reaches every agent surface.
import { t } from "nsh/i18n";
import type { JSX } from "nsh/jsx-runtime";
import { AgentStringsProvider, type AgentStrings } from "lumilio-ui/agent";
import { tn } from "../../lib/i18n";

export function agentStrings(): Partial<AgentStrings> {
  return {
    search: t("shell.search.assets"),
    clearSearch: t("lumilio.island.clearSearch"),
    activate: t("lumilio.island.activate"),
    deactivate: t("lumilio.island.deactivate"),
    prompt: t("lumilio.input.prompt"),
    followUp: t("lumilio.island.followUp"),
    working: t("lumilio.dock.busy"),
    approvalRequired: t("lumilio.island.waiting"),
    done: t("lumilio.island.done"),
    expand: t("lumilio.island.expand"),
    collapse: t("lumilio.island.collapse"),
    send: t("lumilio.input.send"),
    stop: t("lumilio.input.stop"),
    modes: t("lumilio.mention.quickActions"),
    mentions: t("lumilio.mention.mention"),
    noModes: t("lumilio.mention.noResults"),
    noMentions: t("lumilio.mention.noResults"),
    removeChip: (label) => t("lumilio.mention.remove", { label }),
    approve: t("lumilio.chat.confirmation.confirm"),
    cancel: t("common.cancel"),
    showAllSteps: t("lumilio.island.showAllSteps"),
    pullToCollapse: t("lumilio.island.pullToCollapse"),
    releaseToCollapse: t("lumilio.island.releaseToCollapse"),
    openInPanel: t("lumilio.island.openInPanel"),
    composer: t("lumilio.input.label"),
    composerMode: (mode) => t("lumilio.input.modePrompt", { mode }),
    pickMode: t("lumilio.mention.quickActions"),
    pickMention: t("lumilio.mention.mention"),
    navigate: t("lumilio.mention.navigate"),
    select: t("lumilio.mention.select"),
    steps: (count) => tn("lumilio.steps.count", count),
  };
}

/** Fills the agent surfaces' copy for everything inside it. */
export function LumilioAgentStrings(props: { children?: JSX.Element }) {
  return <AgentStringsProvider strings={agentStrings}>{props.children}</AgentStringsProvider>;
}
