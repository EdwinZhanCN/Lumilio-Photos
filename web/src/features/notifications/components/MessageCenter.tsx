import { useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { Bell, CheckCheck, Trash2 } from "lucide-react";
import { Button, cx, IconButton, Popover } from "@lumilio/ui";
import { Timestamp } from "@/components/ledger";
import { useGlobal } from "@/contexts/GlobalContext";
import { useI18n } from "@/lib/i18n.tsx";

const MAX_ROWS = 20;

/**
 * The top-bar notifications: a popover of rows, newest first, each a sentence
 * and when it happened. Closing it marks what was shown as read; "See all"
 * opens Processing.
 */
export default function MessageCenter(): ReactNode {
  const { t } = useI18n();
  const { notifications, markAllNotificationsRead, clearNotifications } = useGlobal();
  const [open, setOpen] = useState(false);

  const unread = notifications.filter((item) => !item.read).length;
  const rows = notifications.slice(0, MAX_ROWS);

  const onOpenChange = (next: boolean) => {
    setOpen(next);
    if (!next && unread > 0) markAllNotificationsRead();
  };

  const label =
    unread > 0
      ? t("notifications.triggerUnread", {
          count: unread,
          defaultValue_one: "Notifications, {{count}} unread",
          defaultValue_other: "Notifications, {{count}} unread",
        })
      : t("notifications.trigger", "Notifications");

  return (
    <Popover
      open={open}
      onOpenChange={onOpenChange}
      align="end"
      aria-label={t("notifications.title", "Notifications")}
      trigger={
        <IconButton
          label={label}
          tooltip={false}
          icon={
            <>
              <Bell />
              {unread > 0 ? (
                <span
                  aria-hidden="true"
                  className="absolute -top-1 -right-1 flex h-4 min-w-4 items-center justify-center rounded-full bg-fg px-1 text-label text-ink-fg tabular-nums"
                >
                  {unread > 99 ? "99+" : unread}
                </span>
              ) : null}
            </>
          }
          className="relative"
          pressed={open}
        />
      }
    >
      <div className="flex w-80 max-w-full flex-col">
        <div className="flex h-8 items-center justify-between gap-2">
          <h3 className="text-body font-medium">{t("notifications.title", "Notifications")}</h3>
          <div className="-mr-1 flex items-center">
            <IconButton
              size="sm"
              label={t("notifications.markAllRead", "Mark all as read")}
              icon={<CheckCheck />}
              disabled={unread === 0}
              onClick={markAllNotificationsRead}
            />
            <IconButton
              size="sm"
              label={t("notifications.clear", "Clear all")}
              icon={<Trash2 />}
              disabled={notifications.length === 0}
              onClick={clearNotifications}
            />
          </div>
        </div>

        {rows.length === 0 ? (
          <p className="py-6 text-body text-fg-muted">
            {t("notifications.empty", "Nothing has happened yet.")}
          </p>
        ) : (
          <ul className="-mx-3 mt-1 max-h-80 overflow-y-auto border-y border-border">
            {rows.map((item) => (
              <li
                key={item.id}
                className="flex items-start justify-between gap-3 border-b border-border px-3 py-2 last:border-b-0"
              >
                <p className={cx("min-w-0 text-body", item.read ? "text-fg-muted" : "font-medium")}>
                  {item.message}
                </p>
                <Timestamp
                  value={item.createdAt}
                  className="shrink-0 pt-0.5 text-caption text-fg-subtle"
                />
              </li>
            ))}
          </ul>
        )}

        <div className="flex justify-end pt-2">
          <Button
            variant="link"
            size="sm"
            render={<Link to="/settings/processing" onClick={() => onOpenChange(false)} />}
          >
            {t("notifications.seeAll", "See all")}
          </Button>
        </div>
      </div>
    </Popover>
  );
}
