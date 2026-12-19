// The steps of one agent turn in the panel, as a thread of icons joined by a
// hairline (mirrors web/src/ui/agent/AgentSteps.tsx). From three settled steps
// up, the run folds into one toggleable line.
import { Button as BaseButton } from "nsh/base";
import { computed, signal, Text, View } from "nsh";
import { Icon } from "../index";
import { motion } from "../motion";
import { traceIcon, type IslandTraceBlock } from "./model";
import { useAgentStrings } from "./strings";

/** A run's steps fold into one line from this many up, once they have all settled. */
const FOLD_FROM = 3;
const focusRing = "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

export interface AgentStepsProps {
  steps: IslandTraceBlock[];
  /** False for a transcript restored from an earlier visit: nothing performs. */
  animate?: boolean;
}

export function AgentSteps(props: AgentStepsProps) {
  const strings = useAgentStrings();
  const open = signal(true);
  const settled = computed(() =>
    props.steps.every((step) => step.status !== "running" && step.status !== "pending"),
  );
  const foldable = computed(() => settled() && props.steps.length >= FOLD_FROM);
  const last = computed(() => props.steps[props.steps.length - 1] ?? null);

  const list = () => (
    <View role="list" class="relative">
      <Each of={props.steps} key={(step) => step.id}>
        {(step, index) => (
          <View role="group" class="relative">
            <If when={index() < props.steps.length - 1}>
              <View
                accessibilityElementsHidden
                class="bg-border"
                style={{
                  position: "absolute",
                  top: 24,
                  bottom: 0,
                  left: 11,
                  width: 1,
                }}
              />
            </If>
            <StepRow step={step()} />
          </View>
        )}
      </Each>
    </View>
  );

  return (
    <View class="my-2 gap-1">
      <If when={foldable()} else={list()}>
        <View class="gap-1">
          <BaseButton
            accessibilityLabel={strings().steps(props.steps.length)}
            expanded={open()}
            onPress={() => open.update((v) => !v)}
            class={`h-7 self-start flex-row items-center gap-2 rounded-full pl-1 pr-2.5 ${motion.colors} hover:bg-hover active:bg-active ${focusRing}`}
          >
            <View class="size-5 shrink-0 items-center justify-center rounded-full border border-border bg-bg">
              {traceIcon(last(), false, strings().working)}
            </View>
            <Text class="tabular-nums text-xs text-fg-muted">
              {strings().steps(props.steps.length)}
            </Text>
            <View
              class="text-fg-subtle"
              style={{ transform: [{ rotate: open() ? "90deg" : "0deg" }] }}
            >
              <Icon name="lucide/chevron-right" size={14} />
            </View>
          </BaseButton>
          <If when={open()}>{list()}</If>
        </View>
      </If>
    </View>
  );
}

function StepRow(props: { step: IslandTraceBlock }) {
  const strings = useAgentStrings();
  const open = signal(false);
  const hasDetail = computed(
    () => Boolean(props.step.body) || Boolean(props.step.params && props.step.params.length > 0),
  );
  const tone = computed(() => {
    if (props.step.status === "failed") return "text-danger";
    if (props.step.status === "warning") return "text-warning";
    if (props.step.status === "running") return "text-fg";
    return "text-fg-muted";
  });

  const head = () => (
    <>
      <View class="size-6 shrink-0 items-center justify-center rounded-full border border-border bg-bg">
        {traceIcon(props.step, false, strings().working)}
      </View>
      <Text class={`min-w-0 flex-1 truncate text-xs ${tone()}`}>
        {props.step.label}
      </Text>
      <If when={Boolean(props.step.meta)}>
        <Text class="shrink-0 tabular-nums text-xs text-fg-subtle">{props.step.meta!}</Text>
      </If>
    </>
  );

  return (
    <If
      when={hasDetail()}
      else={<View class="min-h-7 flex-row items-center gap-2 py-0.5">{head()}</View>}
    >
      <View>
        <BaseButton
          accessibilityLabel={props.step.label}
          expanded={open()}
          onPress={() => open.update((v) => !v)}
          class={`min-h-7 flex-row items-center gap-2 rounded-md py-0.5 pr-1 ${motion.colors} hover:bg-hover active:bg-active ${focusRing}`}
        >
          {head()}
          <View
            class="shrink-0 text-fg-subtle"
            style={{ transform: [{ rotate: open() ? "90deg" : "0deg" }] }}
          >
            <Icon name="lucide/chevron-right" size={14} />
          </View>
        </BaseButton>
        <If when={open()}>
          <View class="gap-2 pb-2 pl-8 pt-1">
            <If when={Boolean(props.step.body)}>
              <Text class="text-xs text-fg-muted">{props.step.body}</Text>
            </If>
            <If when={Boolean(props.step.params && props.step.params.length > 0)}>
              <View class="gap-1 rounded-md border border-border bg-bg-sunken px-3 py-2">
                <Each of={props.step.params ?? []} key={(entry) => entry.key}>
                  {(entry) => (
                    <View class="flex-row items-center gap-4">
                      <Text class="font-mono text-xs text-fg-subtle">{entry().key}</Text>
                      <Text
                        class="min-w-0 flex-1 truncate font-mono text-xs text-fg"
                      >
                        {entry().value}
                      </Text>
                    </View>
                  )}
                </Each>
              </View>
            </If>
          </View>
        </If>
      </View>
    </If>
  );
}
