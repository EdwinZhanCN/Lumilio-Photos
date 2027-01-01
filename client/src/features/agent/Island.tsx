// web/'s LumilioIsland: the top bar's one field, drawn as lumilio-ui/agent's
// Search / Agent Island. Searching stays the shell's (it owns where a query
// goes); the island's toggle turns the same pill into the Agent's prompt,
// which talks to the same thread as the panel, so a run started here can be
// followed, stopped, approved, or continued in either. A run lights the rim;
// a paused action breathes amber and asks in the expanded island; a settled
// run folds to "Done" and opens to its steps.
import { computed, signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { AgentIsland, AgentMarkdown, type AgentIslandHandle, type IslandPhase, type IslandTraceBlock } from "lumilio-ui/agent";
import { MusicSelection } from "../music";
import { agentAvailable, isPickedMode, loadAgentAvailability, loadMentionCandidates, mentionCandidates, modeOptions, toMention } from "./composer";
import { activeContext, exclude } from "../../lib/agent/contextStore";
import { currentThreadId, generating, islandActive, islandExpanded, lastTurn, openReplyLink, panelOpen, resume, send, sendSelection, stop } from "./store";
import { ANSWER_ID, islandTrace, runningStep, traceCopy, turnSucceeded } from "./trace";
import { ChatWidget } from "./widgets/WidgetCard";

export interface IslandSearch {
  value: string;
  /** The field's name and placeholder ("Search assets", "Search music"). */
  label: string;
  onChange: (value: string) => void;
  onSubmit: (value: string) => void;
  /** Shown at the right of the empty field (the shortcut that focuses it). */
  hint?: JSX.Element;
}

export function Island(props: { search: IslandSearch; islandRef?: (handle: AgentIslandHandle | null) => void }) {
  loadAgentAvailability();
  const selectedTraceId = signal<string | null>(null);
  const copy = computed(traceCopy);
  const blocks = computed(() => islandTrace(lastTurn(), copy()));
  const agentOn = computed(() => islandActive() && agentAvailable());
  const phase = computed<IslandPhase>(() => {
    if (!agentOn()) return "search";
    if (generating()) return "running";
    if (lastTurn()?.status === "awaiting") return "approval";
    return blocks().length > 0 ? "done" : "agent";
  });

  const renderBody = (block: IslandTraceBlock) => {
    const thread = currentThreadId();
    const widget = block.kind === "result" ? lastTurn()?.widgets.find((candidate) => `widget:${candidate.refId}` === block.id) : undefined;
    if (widget && thread) {
      // web/'s IslandResultBody: the result itself, which opens what it shows.
      if (widget.widget === "music_tracks") return <MusicSelection refId={widget.refId} threadId={thread} title={widget.title} disabled={generating()} onSend={sendSelection(widget.title)} />;
      return <ChatWidget refId={widget.refId} threadId={thread} widget={widget.widget} title={widget.title} />;
    }
    // The answer is Markdown, as in the panel; a failure's message stays plain.
    if (block.id === ANSWER_ID) return <AgentMarkdown markdown={block.body} streaming={lastTurn()?.status === "running"} onLinkPress={openReplyLink} />;
    return <Text class="text-sm text-fg">{block.body}</Text>;
  };

  return (
    <AgentIsland
      islandRef={props.islandRef}
      phase={phase()}
      expanded={islandExpanded()}
      agentAvailable={agentAvailable()}
      searchQuery={props.search.value}
      searchLabel={props.search.label}
      searchHint={props.search.hint}
      onSearchChange={props.search.onChange}
      onSubmitSearch={props.search.onSubmit}
      modes={modeOptions()}
      mentionOptions={mentionCandidates()}
      onOpenMentions={loadMentionCandidates}
      context={activeContext()}
      onRemoveContext={exclude}
      succeeded={turnSucceeded(lastTurn())}
      blocks={blocks()}
      runningStep={generating() ? runningStep(blocks(), lastTurn(), copy()) : null}
      selectedTraceId={selectedTraceId()}
      renderBody={renderBody}
      onPhaseChange={(next) => {
        islandActive.set(next !== "search");
        if (next === "search") islandExpanded.set(false);
      }}
      onExpandedChange={(open) => islandExpanded.set(open)}
      onSubmitPrompt={({ prompt, mode, mentions }) => {
        selectedTraceId.set(null);
        void send(prompt, { mode: isPickedMode(mode) ? mode : undefined, mentions: mentions.map(toMention) });
      }}
      onStop={() => void stop()}
      onSelectTrace={(id) => selectedTraceId.set(id)}
      onApprove={(_, approved) => void resume(approved)}
      onOpenFull={() => {
        islandExpanded.set(false);
        panelOpen.set(true);
      }}
    />
  );
}

/**
 * The island's 36 px slot in the top bar. The island grows down from it over
 * the page (the bar stacks above the page), so opening it never pushes the
 * page or the bar.
 */
export function IslandSlot(props: { class?: string; children?: JSX.Element }) {
  return (
    <View class={`relative h-9 ${props.class ?? ""}`}>
      {/* Over a desktop window's title bar, which otherwise moves the window. */}
      <View desktop={{ windowDrag: false }} style={{ position: "absolute", left: 0, right: 0, top: 0 }}>
        {props.children}
      </View>
    </View>
  );
}
