import { lazy, Suspense, useCallback, useMemo, useState, type ReactNode, type Ref } from "react";
import {
  AgentIsland,
  type AgentIslandHandle,
  type AgentIslandSubmit,
  type IslandPhase,
  type IslandTraceBlock,
} from "@lumilio/ui";
import { useContextStore } from "@/lib/agent";
import { useCapabilities } from "@/lib/capabilities/useCapabilities";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import type { AgentMode } from "../../model/chatTypes";
import { islandTrace, runningStep } from "../../model/trace";
import { LumilioAgentStrings } from "../../modules/agentStrings";
import {
  toMentionPayload,
  useMentionCandidates,
} from "../../modules/mentions/useMentionCandidates";
import { useSlashMacros } from "../../modules/slash/slashMacros";
import { useLumilioChatStore } from "../../state/chatStore";
import { useIslandStore } from "../../state/islandStore";
import { openAgentPanel } from "../../state/panelStore";
import { useTraceCopy } from "../chat/useTraceCopy";
import { IslandResultBody } from "./IslandResultBody";

// The island is always in the top bar; the markdown chunk loads only when a
// trace with an answer is opened.
const Markdown = lazy(() =>
  import("../chat/markdown/Markdown").then((module) => ({ default: module.Markdown })),
);

export interface LumilioIslandSearch {
  value: string;
  /** The field's name and placeholder ("Search assets", "Search music"). */
  label: string;
  onChange: (value: string) => void;
  onSubmit: (value: string) => void;
  /** Shown at the right of the empty field. */
  hint?: ReactNode;
}

export interface LumilioIslandProps {
  ref?: Ref<AgentIslandHandle>;
  search: LumilioIslandSearch;
  className?: string;
}

/**
 * The top bar's one field, as the Search / Agent Island. Searching stays the
 * shell's (it owns where a query goes); the agent toggle turns the field
 * into a prompt that talks to the same conversation as the panel, so a run
 * started here can be followed, stopped, approved, or continued in either.
 */
export function LumilioIsland(props: LumilioIslandProps) {
  return (
    <LumilioAgentStrings>
      <Island {...props} />
    </LumilioAgentStrings>
  );
}

function Island({ ref, search, className }: LumilioIslandProps) {
  const { t } = useI18n();
  const copy = useTraceCopy();
  const quickActions = useSlashMacros();
  const mode = useIslandStore((s) => s.mode);
  const setMode = useIslandStore((s) => s.setMode);
  const [expanded, setExpanded] = useState(false);
  const [selectedTraceId, setSelectedTraceId] = useState<string | null>(null);

  const { capabilities } = useCapabilities();
  const agentAvailable = capabilities?.llm.availability === "ready";

  const threadId = useLumilioChatStore((s) => s.threadId);
  const messages = useLumilioChatStore((s) => s.messages);
  const isGenerating = useLumilioChatStore((s) => s.isGenerating);
  const awaitingConfirmation = useLumilioChatStore((s) => s.awaitingConfirmation);
  const connectionError = useLumilioChatStore((s) => s.connectionError);
  const sendMessage = useLumilioChatStore((s) => s.sendMessage);
  const stopGeneration = useLumilioChatStore((s) => s.stopGeneration);
  const confirmInterrupt = useLumilioChatStore((s) => s.confirmInterrupt);

  const contributions = useContextStore((s) => s.contributions);
  const excluded = useContextStore((s) => s.excluded);
  const exclude = useContextStore((s) => s.exclude);
  const snapshotForSend = useContextStore((s) => s.snapshotForSend);
  const clearExclusions = useContextStore((s) => s.clearExclusions);
  const context = useMemo(
    () =>
      [...contributions.values()]
        .filter((item) => !excluded.has(item.id))
        .map((item) => ({ id: item.id, label: item.label })),
    [contributions, excluded],
  );

  const agentOn = mode === "agent" && agentAvailable;
  const mentions = useMentionCandidates(agentOn);
  const modes = useMemo(
    () =>
      quickActions.map((action) => ({
        id: action.mode,
        label: action.label,
        description: action.description,
      })),
    [quickActions],
  );

  const last = messages[messages.length - 1];
  const lastAssistant = last?.role === "assistant" ? last : undefined;
  const blocks = useMemo(() => {
    const trace = islandTrace(lastAssistant, copy);
    if (connectionError && !isGenerating) {
      const failure: IslandTraceBlock = {
        id: "connection-error",
        kind: "answer",
        label: copy.answer,
        status: "failed",
        body: localizeAPIProblem(connectionError, t, copy.failed),
      };
      return [...trace, failure];
    }
    return trace;
  }, [lastAssistant, copy, connectionError, isGenerating, t]);

  const phase: IslandPhase = !agentOn
    ? "search"
    : isGenerating
      ? "running"
      : awaitingConfirmation
        ? "approval"
        : blocks.length > 0
          ? "done"
          : "agent";

  const submitPrompt = useCallback(
    ({ prompt, mode: turnMode, mentions: picked }: AgentIslandSubmit) => {
      setExpanded(false);
      setSelectedTraceId(null);
      void sendMessage(prompt, {
        context: snapshotForSend(),
        mentions: picked.map(toMentionPayload),
        mode: (turnMode as Exclude<AgentMode, "free"> | null) ?? "free",
      });
      clearExclusions();
    },
    [sendMessage, snapshotForSend, clearExclusions],
  );

  const renderBody = useCallback(
    (block: IslandTraceBlock) => {
      if (block.kind === "result" && threadId) {
        const widgetBlock = lastAssistant?.blocks.find(
          (item) => item.kind === "widget" && item.id === block.id,
        );
        if (widgetBlock?.kind === "widget") {
          return (
            <IslandResultBody
              block={widgetBlock}
              threadId={threadId}
              onNavigate={() => setExpanded(false)}
              onOpenPanel={() => {
                setExpanded(false);
                openAgentPanel();
              }}
            />
          );
        }
      }
      if (block.kind === "answer" || block.kind === "think") {
        return (
          <Suspense fallback={<p className="whitespace-pre-line">{block.body}</p>}>
            <Markdown content={block.body} className="text-body text-fg" />
          </Suspense>
        );
      }
      return <p className="whitespace-pre-line">{block.body}</p>;
    },
    [lastAssistant, threadId],
  );

  return (
    <AgentIsland
      ref={ref}
      className={className}
      phase={phase}
      expanded={expanded}
      agentAvailable={agentAvailable}
      searchQuery={search.value}
      searchLabel={search.label}
      searchHint={search.hint}
      onSearchChange={search.onChange}
      onSubmitSearch={search.onSubmit}
      modes={modes}
      mentionOptions={mentions.candidates}
      context={context}
      onRemoveContext={exclude}
      blocks={blocks}
      runningStep={isGenerating ? runningStep(blocks, lastAssistant, copy) : null}
      selectedTraceId={selectedTraceId}
      renderBody={renderBody}
      onPhaseChange={(next) => {
        setMode(next === "search" ? "search" : "agent");
        if (next === "search") setExpanded(false);
      }}
      onExpandedChange={setExpanded}
      onSubmitPrompt={submitPrompt}
      onStop={() => void stopGeneration()}
      onSelectTrace={setSelectedTraceId}
      onApprove={(id, approved) => void confirmInterrupt(id, approved)}
      onOpenFull={() => {
        setExpanded(false);
        openAgentPanel();
      }}
    />
  );
}
