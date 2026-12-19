// Agent Island, AgentSteps, ApprovalCard, and AgentComposer specimen for the
// lumilio-ui gallery (mirrors web/src/ui/gallery/AgentGallery.tsx).
import { signal, Text, View } from "nsh";
import { Heading, Kbd, Surface } from "lumilio-ui";
import {
  AgentComposer,
  AgentIsland,
  AgentSteps,
  ApprovalCard,
  type AgentModeOption,
  type ApprovalState,
  type IslandMention,
  type IslandPhase,
  type IslandTraceBlock,
} from "lumilio-ui/agent";

const MODES: AgentModeOption[] = [
  { id: "review", label: "Review", description: "Compare shots and shortlist the best." },
  { id: "organize", label: "Organize", description: "Group into albums or apply tags." },
  { id: "analyze", label: "Analyze", description: "Inspect capture patterns and lenses." },
];

const MENTIONS: IslandMention[] = [
  { id: "person:1", kind: "person", kindLabel: "Person", label: "Ada" },
  { id: "album:2", kind: "album", kindLabel: "Album", label: "Kyoto 2025" },
];

const BLOCKS: IslandTraceBlock[] = [
  { id: "t1", kind: "think", label: "Planning query", status: "done", body: "Filter Kyoto 2025 photos." },
  {
    id: "t2",
    kind: "tool",
    label: "search_assets",
    meta: "14 matches",
    status: "done",
    body: "Matched 14 assets.",
    params: [{ key: "album", value: "Kyoto 2025" }],
  },
  { id: "t3", kind: "answer", label: "Found 14 photos", meta: "14 photos", status: "done", body: "Here are the Kyoto highlights." },
];

export function AgentSpecimen() {
  const phase = signal<IslandPhase>("search");
  const expanded = signal(false);
  const query = signal("");
  const lastEvent = signal("idle");
  const composerMode = signal<string | null>(null);
  const composerMentions = signal<IslandMention[]>([]);
  const approvalState = signal<ApprovalState>("pending");

  return (
    <Surface testID="agent-specimen">
      <View class="gap-4">
        <Heading level={3}>Agent Island, Steps, Approval & Composer</Heading>
        <View class="w-96 max-w-full">
          <AgentIsland
            inline
            phase={phase()}
            expanded={expanded()}
            searchQuery={query()}
            searchHint={<Kbd>⌘K</Kbd>}
            modes={MODES}
            mentionOptions={MENTIONS}
            blocks={BLOCKS}
            runningStep={BLOCKS[1]}
            stepProgress={{ current: 2, total: 3 }}
            onPhaseChange={(next) => {
              phase.set(next);
              lastEvent.set(`phase:${next}`);
            }}
            onExpandedChange={(open) => expanded.set(open)}
            onSearchChange={(val) => query.set(val)}
            onSubmitSearch={(val) => lastEvent.set(`search:${val}`)}
            onSubmitPrompt={({ prompt, mode }) => {
              lastEvent.set(`prompt:${mode ?? "free"}:${prompt}`);
              phase.set("done");
              expanded.set(true);
            }}
            onStop={() => {
              phase.set("done");
              lastEvent.set("stopped");
            }}
            onOpenFull={() => lastEvent.set("open-panel")}
          />
        </View>
        <Text class="text-xs text-fg-muted">{`Island ${lastEvent()}`}</Text>

        <AgentSteps steps={BLOCKS} animate={false} />

        <ApprovalCard
          heading="Move 14 assets to Kyoto 2025?"
          message="This will add 14 assets to the album."
          state={approvalState()}
          outcome={approvalState() === "committed" ? "Added 14 assets." : undefined}
          confirmLabel="Confirm move"
          cancelLabel="Cancel"
          onConfirm={() => approvalState.set("committed")}
          onCancel={() => approvalState.set("rejected")}
        />

        <View class="w-96 max-w-full">
          <AgentComposer
            modes={MODES}
            mode={composerMode()}
            onModeChange={(next) => composerMode.set(next)}
            mentionOptions={MENTIONS}
            mentions={composerMentions()}
            onMentionsChange={(next) => composerMentions.set(next)}
            state="idle"
            onSubmit={(text) => lastEvent.set(`composer:${text}`)}
            onStop={() => lastEvent.set("composer-stop")}
          />
        </View>
      </View>
    </Surface>
  );
}
