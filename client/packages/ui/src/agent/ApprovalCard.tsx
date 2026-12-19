// A paused consequential action in the Agent panel (mirrors
// web/src/ui/agent/ApprovalCard.tsx). While pending, its rim breathes amber.
import { computed, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Alert, Button, Icon, Spinner } from "../index";
import { motion } from "../motion";
import { RimLight } from "./RimLight";
import { useAgentStrings } from "./strings";

export type ApprovalState =
  | "pending"
  | "submitting_approval"
  | "submitting_rejection"
  | "committed"
  | "rejected"
  | "failed"
  | "cancelled";

export interface ApprovalCardProps {
  /** The card's heading, a short question ("Confirm action"). */
  heading: string;
  /** What will happen, naming the object and the count. */
  message?: string | JSX.Element;
  state: ApprovalState;
  /** The outcome line once the Server has answered (its receipt), or while it works. */
  outcome?: string | JSX.Element;
  /** The failure, shown inside the card with the retry. */
  error?: string | JSX.Element;
  confirmLabel: string;
  cancelLabel?: string;
  onConfirm: () => void;
  onCancel: () => void;
  /** Extra content between the message and the actions (a preview, a link). */
  children?: JSX.Element;
}

export function ApprovalCard(props: ApprovalCardProps) {
  const strings = useAgentStrings();
  const waiting = computed(() => props.state === "pending" || props.state === "failed");
  const submitting = computed(
    () => props.state === "submitting_approval" || props.state === "submitting_rejection",
  );
  const lit = computed(() => props.state === "pending");

  const statusIcon = () => {
    if (props.state === "committed") {
      return (
        <View class="text-success">
          <Icon name="lucide/check" size={14} />
        </View>
      );
    }
    if (props.state === "rejected") {
      return (
        <View class="text-fg-muted">
          <Icon name="lucide/x" size={14} />
        </View>
      );
    }
    if (props.state === "cancelled") {
      return (
        <View class="text-fg-subtle">
          <Icon name="lucide/ban" size={14} />
        </View>
      );
    }
    if (submitting()) return <Spinner size={12} label={strings().working} />;
    return (
      <View class="text-warning">
        <Icon name="lucide/shield-alert" size={14} />
      </View>
    );
  };

  return (
    <View
      accessibilityLabel={props.heading}
      class="relative my-1.5 rounded-lg"
    >
      <RimLight mode={lit() ? "wait" : "off"} radius={10} />
      <View
        class={`gap-2 rounded-lg border bg-bg-sunken p-3 ${motion.colorsSlow} ${
          lit() ? "border-transparent" : "border-border-strong"
        }`}
      >
        <View class="flex-row items-center gap-2">
          <View class="size-6 shrink-0 items-center justify-center rounded-full border border-border bg-bg">
            {statusIcon()}
          </View>
          <Text class="min-w-0 flex-1 text-sm font-medium text-fg">{props.heading}</Text>
        </View>
        <If when={Boolean(props.message)}>
          {typeof props.message === "string" ? (
            <Text class="text-sm text-fg">{props.message}</Text>
          ) : (
            props.message
          )}
        </If>
        {props.children ?? null}
        <If when={props.state === "failed" && Boolean(props.error)}>
          <Alert tone="danger">{props.error}</Alert>
        </If>
        <If
          when={waiting()}
          else={
            <If when={Boolean(props.outcome)}>
              <View accessibilityLiveRegion="polite">
                {typeof props.outcome === "string" ? (
                  <Text
                    class={`text-xs ${props.state === "committed" ? "text-fg" : "text-fg-muted"}`}
                  >
                    {props.outcome}
                  </Text>
                ) : (
                  props.outcome
                )}
              </View>
            </If>
          }
        >
          <View class="flex-row flex-wrap gap-2 pt-1">
            <Button size="sm" variant="primary" label={props.confirmLabel} onPress={props.onConfirm} />
            <Button
              size="sm"
              variant="secondary"
              label={props.cancelLabel ?? strings().cancel}
              onPress={props.onCancel}
            />
          </View>
        </If>
      </View>
    </View>
  );
}
