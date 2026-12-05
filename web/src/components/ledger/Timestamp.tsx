import { cx, Tooltip } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { formatRelativeTime, toDate } from "./relativeTime";

export interface TimestampProps {
  value: Date | string | number | null | undefined;
  /** Text for an absent value ("Never"). Without it a dash is drawn. */
  absent?: string;
  className?: string;
}

/** When something happened: relative text, the exact time on hover. It does not tick. */
export function Timestamp({ value, absent, className }: TimestampProps) {
  const { i18n } = useI18n();
  const date = toDate(value);
  if (!date) {
    return <span className={className ?? "text-fg-faint"}>{absent ?? "—"}</span>;
  }
  const exact = new Intl.DateTimeFormat(i18n.language, {
    dateStyle: "medium",
    timeStyle: "short",
  }).format(date);
  return (
    <Tooltip content={exact}>
      <time dateTime={date.toISOString()} className={cx("tabular-nums", className)}>
        {formatRelativeTime(date, i18n.language)}
      </time>
    </Tooltip>
  );
}
