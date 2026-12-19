// The trace inside the expanded AgentIsland: one scrollable card (`detail`) or
// a scrollable list of step pills (`list`) (mirrors web/src/ui/agent/TraceStage.tsx).
import { Button as BaseButton } from "nsh/base";
import { computed, createMotion, effect, reduceMotion, Scroll, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Badge, Icon } from "../index";
import { motion } from "../motion";
import { traceIcon, type IslandTraceBlock, type TraceView } from "./model";
import { useAgentStrings } from "./strings";

const focusRing = "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

export interface TraceStageProps {
  blocks: IslandTraceBlock[];
  selectedId: string | null;
  view: TraceView;
  onSelect: (id: string) => void;
  onViewChange: (view: TraceView) => void;
  /** Draws a step's body; plain text when absent. */
  renderBody?: (block: IslandTraceBlock) => JSX.Element;
  /** Offers to continue in the full agent surface. */
  onOpenFull?: () => void;
}

export function TraceStage(props: TraceStageProps) {
  const strings = useAgentStrings();
  const stageMotion = createMotion();

  const selected = computed<IslandTraceBlock | null>(() => {
    const list = props.blocks;
    if (list.length === 0) return null;
    if (props.selectedId) {
      const found = list.find((block) => block.id === props.selectedId);
      if (found) return found;
    }
    return list[list.length - 1] ?? null;
  });

  const canCollapse = computed(() => props.blocks.length > 1);

  let initialized = false;
  effect(() => {
    const currentView = props.view;
    const currentId = selected()?.id ?? "";
    void currentView;
    void currentId;
    if (!initialized) {
      initialized = true;
      return;
    }
    if (reduceMotion()) return;
    stageMotion.opacity.set(0.35);
    stageMotion.scale.set(0.985);
    void stageMotion.play(
      { keyframes: { opacity: [0.35, 1], scale: [0.985, 1] }, spring: { stiffness: 320, damping: 28 } },
    );
  });

  return (
    <View style={stageMotion.style} class="min-h-0 flex-1">
      <If
        when={props.view === "list"}
        else={
          <Scroll class="min-h-0 flex-1">
            <View class="p-3.5">
              <If when={selected()}>
                {(block) => (
                  <TraceDetail
                    block={block()}
                    count={props.blocks.length}
                    canCollapse={canCollapse()}
                    onCollapse={() => props.onViewChange("list")}
                    renderBody={props.renderBody}
                    onOpenFull={props.onOpenFull}
                  />
                )}
              </If>
            </View>
          </Scroll>
        }
      >
        <Scroll class="min-h-0 flex-1">
          <View class="gap-1.5 p-3">
            <Each of={props.blocks} key={(item) => item.id}>
              {(item) => {
                const isCurrent = () => item().id === selected()?.id;
                return (
                  <BaseButton
                    accessibilityLabel={item().meta ? `${item().label} (${item().meta})` : item().label}
                    selected={isCurrent()}
                    onPress={() => {
                      props.onSelect(item().id);
                      props.onViewChange("detail");
                    }}
                    class={`h-9 shrink-0 flex-row items-center gap-2 rounded-full border px-3 ${motion.colors} ${
                      isCurrent()
                        ? "border-accent bg-accent-soft"
                        : "border-border bg-bg-sunken hover:border-border-strong hover:bg-hover active:bg-active"
                    } ${focusRing}`}
                  >
                    <View class="size-4 shrink-0 items-center justify-center">
                      {traceIcon(item(), isCurrent(), strings().working)}
                    </View>
                    <Text
                      class={`min-w-0 flex-1 truncate text-sm font-medium ${isCurrent() ? "text-accent-text" : "text-fg"}`}
                    >
                      {item().label}
                    </Text>
                    <If when={Boolean(item().meta)}>
                      <Text class="shrink-0 tabular-nums text-xs text-fg-subtle">{item().meta!}</Text>
                    </If>
                  </BaseButton>
                );
              }}
            </Each>
          </View>
        </Scroll>
      </If>
    </View>
  );
}

function TraceDetail(props: {
  block: IslandTraceBlock;
  count: number;
  canCollapse: boolean;
  onCollapse: () => void;
  renderBody?: (block: IslandTraceBlock) => JSX.Element;
  onOpenFull?: () => void;
}) {
  const strings = useAgentStrings();
  const chipClass = `h-6 shrink-0 flex-row items-center gap-1 rounded-full border border-border px-2 ${motion.colors} hover:bg-hover active:bg-active ${focusRing}`;

  return (
    <View class="gap-2">
      <View class="flex-row items-center justify-between gap-2">
        <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
          <View class="size-4 shrink-0 items-center justify-center">
            {traceIcon(props.block, false, strings().working)}
          </View>
          <Text class="truncate text-xs font-medium text-fg">
            {props.block.label}
          </Text>
          <If when={Boolean(props.block.meta)}>
            <Badge>{props.block.meta!}</Badge>
          </If>
        </View>
        <View class="shrink-0 flex-row items-center gap-1">
          <If when={props.canCollapse}>
            <BaseButton
              accessibilityLabel={strings().showAllSteps}
              tooltip={<Text>{strings().showAllSteps}</Text>}
              onPress={props.onCollapse}
              class={chipClass}
            >
              <View class="text-fg-subtle">
                <Icon name="lucide/layers" size={12} />
              </View>
              <Text class="tabular-nums text-xs text-fg-subtle">{String(props.count)}</Text>
            </BaseButton>
          </If>
          <If when={Boolean(props.onOpenFull)}>
            <BaseButton
              accessibilityLabel={strings().openInPanel}
              tooltip={<Text>{strings().openInPanel}</Text>}
              onPress={() => props.onOpenFull?.()}
              class={chipClass}
            >
              <View class="text-fg-subtle">
                <Icon name="lucide/panel-right-open" size={12} />
              </View>
            </BaseButton>
          </If>
        </View>
      </View>

      <If
        when={Boolean(props.renderBody)}
        else={<Text class="text-sm text-fg">{props.block.body}</Text>}
      >
        {props.renderBody?.(props.block)}
      </If>

      <If when={Boolean(props.block.params && props.block.params.length > 0)}>
        <View class="mt-1 gap-1 rounded-md border border-border bg-bg-sunken px-3 py-2">
          <Each of={props.block.params ?? []} key={(entry) => entry.key}>
            {(entry) => (
              <View class="flex-row items-center gap-4">
                <Text class="font-mono text-xs text-fg-subtle">{entry().key}</Text>
                <Text class="min-w-0 flex-1 truncate font-mono text-xs text-fg">
                  {entry().value}
                </Text>
              </View>
            )}
          </Each>
        </View>
      </If>
    </View>
  );
}
