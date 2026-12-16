// web/'s MessageCenter: the top bar's Notifications, a popover of the newest
// messages (20), each with when it happened. Closing it marks what was shown
// as read; See all opens Processing.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Icon, IconButton } from "lumilio-ui";
import { Popover } from "lumilio-ui/overlays";
import { tn } from "../../src/lib/i18n";
import { effectiveLanguage } from "../../src/lib/preferences";
import { clearNotifications, markAllNotificationsRead, notifications } from "../../src/lib/notifications";

const time = (at: number) => new Intl.DateTimeFormat(effectiveLanguage(), { hour: "2-digit", minute: "2-digit" }).format(new Date(at));

export function MessageCenter(props: { navigate: (path: string) => void }) {
  const open = signal(false);
  const unread = () => notifications().filter((item) => !item.read).length;
  const setOpen = (next: boolean) => {
    open.set(next);
    if (!next && unread() > 0) markAllNotificationsRead();
  };
  return (
    <Popover
      open={open()}
      onOpenChange={setOpen}
      trigger={
        <IconButton
          label={unread() > 0 ? tn("notifications.triggerUnread", unread()) : t("notifications.trigger")}
          icon={<Icon name="lucide/bell" />}
          pressed={open()}
          onPress={() => setOpen(!open())}
        />
      }
    >
      <View accessibilityLabel={t("notifications.title")} class="w-80 gap-1">
        <View class="h-8 flex-row items-center gap-2">
          <Text class="flex-1 text-sm font-medium text-fg">{t("notifications.title")}</Text>
          <IconButton size="sm" label={t("notifications.markAllRead")} icon={<Icon name="lucide/check-check" />} disabled={unread() === 0} onPress={markAllNotificationsRead} />
          <IconButton size="sm" label={t("notifications.clear")} icon={<Icon name="lucide/trash-2" />} disabled={notifications().length === 0} onPress={clearNotifications} />
        </View>
        {notifications().length === 0 ? (
          <Text class="py-6 text-sm text-fg-muted">{t("notifications.empty")}</Text>
        ) : (
          <View web={{ element: "ul" }} class="max-h-80 border-y border-border">
            {notifications()
              .slice(0, 20)
              .map((item) => (
                <View web={{ element: "li" }} class="flex-row items-start gap-3 border-b border-border py-2">
                  <Text class={`min-w-0 flex-1 text-sm ${item.read ? "text-fg-muted" : "font-medium text-fg"}`}>{item.message}</Text>
                  <Text class="text-xs text-fg-subtle">{time(item.createdAt)}</Text>
                </View>
              ))}
          </View>
        )}
        <View class="flex-row justify-end pt-1">
          <Button
            size="sm"
            variant="ghost"
            label={t("notifications.seeAll")}
            onPress={() => {
              setOpen(false);
              props.navigate("/settings/processing");
            }}
          />
        </View>
      </View>
    </Popover>
  );
}
