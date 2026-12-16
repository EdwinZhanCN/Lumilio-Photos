// web/'s SystemStatusLine: the one ambient operational signal, a line in the
// sidebar. Unreachable wins; an administrator also sees processing (up to
// date, processing N, N need attention) and the line opens Processing. A
// member sees only that the Server is down. Nothing is shown until something
// true can be said. Announced politely (nsh has no status role).
import { cleanup, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { pollHealth, reachability, type Reachability } from "../../src/lib/health";
import { tn } from "../../src/lib/i18n";
import { pollProcessing, processingState, type ProcessingState } from "../../src/features/monitor";

export type SystemStatus =
  | { kind: "upToDate"; tone: "idle" }
  | { kind: "processing"; tone: "busy"; count: number }
  | { kind: "needsAttention"; tone: "attention"; count: number }
  | { kind: "unreachable"; tone: "attention" };

/** web/'s resolveSystemStatus: one state for the line, or null when nothing true can be said yet. */
export function resolveSystemStatus(reach: Reachability, processing: ProcessingState): SystemStatus | null {
  if (reach === "unreachable") return { kind: "unreachable", tone: "attention" };
  switch (processing.state) {
    case "attention":
      return { kind: "needsAttention", tone: "attention", count: processing.failed };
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
    case "unreachable":
      return t("shell.status.unreachable");
  }
}

export function SystemStatusLine(props: { isAdmin: boolean; navigate: (path: string) => void }) {
  cleanup(pollHealth());
  // Read once: a body read would track the user and restart the pollers.
  if (untracked(() => props.isAdmin)) cleanup(pollProcessing());
  const status = () => resolveSystemStatus(reachability(), props.isAdmin ? processingState() : { state: "unknown", waiting: 0, failed: 0 });
  return (
    <View accessibilityLiveRegion="polite">
      {status() ? (
        <View
          role={props.isAdmin ? "link" : undefined}
          accessibilityLabel={props.isAdmin ? text(status()!) : undefined}
          onPress={props.isAdmin ? () => props.navigate("/settings/processing") : undefined}
          class="min-h-8 flex-row items-center gap-2 rounded-md px-2"
        >
          <View class={`size-1.5 rounded-full ${dot[status()!.tone]}`} />
          <Text class={`truncate text-xs ${status()!.tone === "attention" ? "text-warning" : "text-fg-subtle"}`}>
            {text(status()!)}
          </Text>
        </View>
      ) : null}
    </View>
  );
}
