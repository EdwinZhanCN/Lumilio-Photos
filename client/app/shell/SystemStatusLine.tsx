// web/'s SystemStatusLine: the one ambient operational signal, a line in the
// sidebar. Unreachable wins; then processing (up to date, processing N, N need
// attention, N wait for Lumi): the whole Server's for an administrator, whose
// line opens Processing or the AI settings, and their own files' for anyone
// else. Nothing is shown until something true can be said. Announced politely.
import { cleanup, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Link } from "lumilio-ui";
import { pollHealth, reachability, type Reachability } from "../../src/lib/health";
import { tn } from "../../src/lib/i18n";
import { pollProcessing, processingState, type ProcessingState } from "../../src/features/monitor";

export type SystemStatus =
  | { kind: "upToDate"; tone: "idle" }
  | { kind: "processing"; tone: "busy"; count: number }
  | { kind: "needsAttention"; tone: "attention"; count: number }
  | { kind: "awaitingLumi"; tone: "attention"; count: number }
  | { kind: "unreachable"; tone: "attention" };

/** web/'s resolveSystemStatus: one state for the line, or null when nothing true can be said yet. */
export function resolveSystemStatus(reach: Reachability, processing: ProcessingState): SystemStatus | null {
  if (reach === "unreachable") return { kind: "unreachable", tone: "attention" };
  switch (processing.state) {
    case "attention":
      return processing.failed === 0 && processing.awaitingLumi
        ? { kind: "awaitingLumi", tone: "attention", count: processing.awaitingLumi }
        : { kind: "needsAttention", tone: "attention", count: processing.failed };
    case "busy":
      return { kind: "processing", tone: "busy", count: processing.waiting };
    case "idle":
      return { kind: "upToDate", tone: "idle" };
    default:
      return null;
  }
}

const dot = { idle: "bg-fg-faint", busy: "bg-accent", attention: "bg-warning" } as const;
function text(status: SystemStatus): string {
  switch (status.kind) {
    case "upToDate":
      return t("shell.status.upToDate");
    case "processing":
      return status.count > 0 ? tn("shell.status.processing", status.count) : t("shell.status.processingActive");
    case "needsAttention":
      return tn("shell.status.needsAttention", status.count);
    case "awaitingLumi":
      return tn("shell.status.awaitingLumi", status.count);
    case "unreachable":
      return t("shell.status.unreachable");
  }
}

export function SystemStatusLine(props: { isAdmin: boolean; navigate: (path: string) => void }) {
  cleanup(pollHealth());
  // Read once: a body read would track the user and restart the pollers.
  cleanup(pollProcessing(untracked(() => props.isAdmin)));
  const status = () => resolveSystemStatus(reachability(), processingState());
  return (
    <View role="status" accessibilityLiveRegion="polite">
      <If when={status()}>
        {(current) => {
          const line = () => (
            <>
              <View class={`size-1.5 rounded-full ${dot[current().tone]}`} />
              <Text class={`truncate text-xs ${current().tone === "attention" ? "text-warning" : "text-fg-subtle"}`}>{text(current())}</Text>
            </>
          );
          return (
            <If when={props.isAdmin} else={<View class="min-h-8 flex-row items-center gap-2 rounded-md px-2">{line()}</View>}>
              <Link
                label={text(current())}
                onPress={() => props.navigate(current().kind === "awaitingLumi" ? "/settings/ai" : "/settings/processing")}
                class="min-h-8 flex-row items-center gap-2 rounded-md px-2"
              >
                {line()}
              </Link>
            </If>
          );
        }}
      </If>
    </View>
  );
}
