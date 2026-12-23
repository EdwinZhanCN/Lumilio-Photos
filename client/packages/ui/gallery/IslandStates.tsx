// Every discrete Agent Island state side by side, in the order, captions and
// data of web/src/ui/gallery/AgentGallery.tsx ("Pill form", "Expand form"),
// so the two galleries can be compared state by state.
import { Text, View, windowSize } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Heading } from "lumilio-ui";
import { AgentIsland, Lumi, type LumiPose } from "lumilio-ui/agent";
import { SAMPLE_APPROVAL, SAMPLE_MENTIONS, SAMPLE_MODES, SAMPLE_TRACE } from "./agentSamples";

const POSES: LumiPose[] = ["idle", "curious", "jump", "surprised", "happy", "sleep"];

type State = { caption: string; island: () => JSX.Element };

const PILL: State[] = [
  { caption: "Search (default, no magnifying glass)", island: () => <AgentIsland inline phase="search" /> },
  { caption: "Search only (agent unavailable)", island: () => <AgentIsland inline phase="search" agentAvailable={false} /> },
  {
    caption: "Agent active (with inline chips + Send)",
    island: () => (
      <AgentIsland modes={SAMPLE_MODES} mentionOptions={SAMPLE_MENTIONS} inline phase="agent" initialMode="curate" initialMentions={[SAMPLE_MENTIONS[0]]} initialPrompt="best autumn frames" />
    ),
  },
  {
    caption: "Running (disabled input + Stop)",
    island: () => (
      <AgentIsland
        modes={SAMPLE_MODES}
        mentionOptions={SAMPLE_MENTIONS}
        inline
        phase="running"
        runningStep={{ ...SAMPLE_TRACE[1], meta: undefined, status: "running" }}
        stepProgress={{ current: 2, total: 4 }}
        blocks={SAMPLE_TRACE.slice(0, 2)}
      />
    ),
  },
  {
    caption: "Done (click to expand)",
    island: () => <AgentIsland modes={SAMPLE_MODES} mentionOptions={SAMPLE_MENTIONS} inline phase="done" expanded={false} blocks={SAMPLE_TRACE} />,
  },
];

const EXPAND: State[] = [
  { caption: "Trigger / (mode picker)", island: () => <AgentIsland inline phase="agent" initialPrompt="/" modes={SAMPLE_MODES} /> },
  { caption: "Trigger @ (mention picker)", island: () => <AgentIsland inline phase="agent" initialPrompt="@" mentionOptions={SAMPLE_MENTIONS} /> },
  {
    caption: "Approval (approve? + two actions)",
    island: () => <AgentIsland modes={SAMPLE_MODES} mentionOptions={SAMPLE_MENTIONS} inline phase="approval" expanded blocks={[SAMPLE_TRACE[0], SAMPLE_TRACE[1], SAMPLE_APPROVAL]} />,
  },
  {
    caption: "Done expanded (follow-up input + last trace, scroll to collapse)",
    island: () => <AgentIsland modes={SAMPLE_MODES} mentionOptions={SAMPLE_MENTIONS} inline phase="done" expanded initialTraceView="detail" blocks={SAMPLE_TRACE} />,
  },
  {
    caption: "Trace collapsed list (scrollable pills, click any pill to expand)",
    island: () => <AgentIsland modes={SAMPLE_MODES} mentionOptions={SAMPLE_MENTIONS} inline phase="done" expanded initialTraceView="list" blocks={SAMPLE_TRACE} />,
  },
];

function Grid(props: { label: string; testID: string; states: State[] }) {
  // web: grid-cols-1, two columns from md (768 px).
  const columns = () => (windowSize().width >= 768 ? "repeat(2, minmax(0, 1fr))" : "minmax(0, 1fr)");
  return (
    <View class="gap-2">
      <Text class="text-xs font-medium text-fg-subtle">{props.label}</Text>
      <View testID={props.testID} style={{ display: "grid", gridTemplateColumns: columns(), columnGap: 16, rowGap: 16 }}>
        {props.states.map((state) => (
          <View class="min-w-0 gap-2 rounded-lg border border-border bg-bg-sunken p-4">
            <Text class="text-xs text-fg-subtle">{state.caption}</Text>
            {state.island()}
          </View>
        ))}
      </View>
    </View>
  );
}

export function IslandStates() {
  return (
    <View testID="island-states" class="gap-8">
      <Heading level={3}>Lumi</Heading>
      <View testID="lumi-poses" class="flex-row flex-wrap gap-4 rounded-lg border border-border bg-bg p-4">
        {POSES.map((pose) => (
          <View class="w-20 items-center gap-2">
            <Lumi pose={pose} />
            <Text class="text-xs text-fg-subtle">{pose}</Text>
          </View>
        ))}
      </View>
      <Heading level={3}>Agent Island states</Heading>
      <Grid label="Pill form (single-line)" testID="island-pill-states" states={PILL} />
      <Grid label="Expand form (fixed height)" testID="island-expand-states" states={EXPAND} />
    </View>
  );
}
