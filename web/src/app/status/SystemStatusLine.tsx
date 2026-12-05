import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { cx } from "@lumilio/ui";
import { useAuth } from "@/features/auth";
import { useI18n } from "@/lib/i18n.tsx";
import {
  resolveSystemStatus,
  useProcessingState,
  useReachability,
  type SystemStatus,
} from "./useSystemStatus";

const dotClass: Record<SystemStatus["tone"], string> = {
  idle: "bg-fg-faint",
  busy: "bg-accent",
  attention: "bg-warning",
};

/** One status as a line; a link to Processing for an administrator. */
export function SystemStatusView({ status }: { status: SystemStatus }): ReactNode {
  const { t } = useI18n();
  const { user } = useAuth();
  const isAdmin = user?.role === "admin";

  const text = {
    upToDate: () => t("shell.status.upToDate", "Up to date"),
    processing: (s: Extract<SystemStatus, { kind: "processing" }>) =>
      s.count > 0
        ? t("shell.status.processing", {
            count: s.count,
            defaultValue_one: "Processing {{count}} asset",
            defaultValue_other: "Processing {{count}} assets",
          })
        : t("shell.status.processingActive", "Processing assets"),
    needsAttention: (s: Extract<SystemStatus, { kind: "needsAttention" }>) =>
      t("shell.status.needsAttention", {
        count: s.count,
        defaultValue_one: "{{count}} asset needs attention",
        defaultValue_other: "{{count}} assets need attention",
      }),
    unreachable: () => t("shell.status.unreachable", "Server not reachable"),
  }[status.kind] as (s: SystemStatus) => string;

  const body = (
    <>
      <span
        aria-hidden="true"
        className={cx("size-1.5 shrink-0 rounded-full", dotClass[status.tone])}
      />
      <span className={cx("min-w-0 truncate", status.tone === "attention" && "text-warning")}>
        {text(status)}
      </span>
    </>
  );
  const row = "flex min-h-8 items-center gap-2 rounded-md px-2 text-caption text-fg-subtle";

  return (
    <div role="status">
      {isAdmin ? (
        <Link
          to="/settings/processing"
          className={cx(row, "transition-colors duration-fast hover:bg-hover")}
        >
          {body}
        </Link>
      ) : (
        <div className={row}>{body}</div>
      )}
    </div>
  );
}

function AdminStatusLine(): ReactNode {
  const reachability = useReachability();
  const processing = useProcessingState();
  const status = resolveSystemStatus(reachability, processing);
  return status ? <SystemStatusView status={status} /> : null;
}

function MemberStatusLine(): ReactNode {
  // Processing totals are an administration read; a member sees only that the Server is down.
  const status = resolveSystemStatus(useReachability(), {
    state: "unknown",
    waiting: 0,
    failed: 0,
  });
  return status ? <SystemStatusView status={status} /> : null;
}

/** The one ambient operational signal: one line in the sidebar that links to Processing. */
export default function SystemStatusLine(): ReactNode {
  const { user } = useAuth();
  return user?.role === "admin" ? <AdminStatusLine /> : <MemberStatusLine />;
}
