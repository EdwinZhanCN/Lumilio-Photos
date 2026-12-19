// Relative timestamp with exact date/time tooltip (mirrors web/src/components/ledger/Timestamp.tsx).
import { Text } from "nsh";
import { Tooltip } from "lumilio-ui/overlays";
import { effectiveLanguage } from "../../lib/preferences";
import { formatRelativeTime, toDate } from "./relativeTime";

export { formatRelativeTime, toDate };

export interface TimestampProps {
  value: Date | string | number | null | undefined;
  /** Text for an absent value ("Never"). Without it a dash is drawn. */
  absent?: string;
  /** `caption`: 12 px (a notification's time); a row cell's body type otherwise. */
  size?: "body" | "caption";
  /** The colour: `muted` by default in body type, `subtle` in caption type. */
  tone?: "muted" | "subtle";
}

export function Timestamp(props: TimestampProps) {
  const date = () => toDate(props.value);
  const lang = () => effectiveLanguage();
  const exact = () =>
    date()
      ? new Intl.DateTimeFormat(lang(), { dateStyle: "medium", timeStyle: "short" }).format(date()!)
      : "";
  const relative = () => (date() ? formatRelativeTime(date()!, lang()) : "");
  const type = () => (props.size === "caption" ? "text-xs" : "text-sm");

  return (
    <If
      when={date()}
      else={<Text class={`${type()} text-fg-faint`}>{props.absent ?? "—"}</Text>}
    >
      <Tooltip text={exact()}>
        <Text class={`tabular-nums ${type()} ${(props.tone ?? (props.size === "caption" ? "subtle" : "muted")) === "subtle" ? "text-fg-subtle" : "text-fg-muted"}`}>{relative()}</Text>
      </Tooltip>
    </If>
  );
}
