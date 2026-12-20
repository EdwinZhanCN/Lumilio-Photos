// web/'s MessageCenter: the top bar's Notifications, a popover of the newest
// messages (20) as Ledger rows, each with its Timestamp, and the unread count
// on the bell. Closing it marks what was shown
// as read; See all opens Processing.
import { Scroll, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Icon, IconButton, LabelText } from "lumilio-ui";
import { Popover } from "lumilio-ui/overlays";
import { tn } from "../../src/lib/i18n";
import { Timestamp } from "../../src/components/ledger";
import { clearNotifications, markAllNotificationsRead, notifications } from "../../src/lib/notifications";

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
          icon={
            <View class="relative">
              <Icon name="lucide/bell" />
              <If when={unread() > 0}>
                {/* web/'s badge: 4 px outside the 32 px button's corner (the 16 px icon sits 8 px in). */}
                <View accessibilityElementsHidden class="h-4 min-w-4 items-center justify-center rounded-full bg-fg px-1" style={{ position: "absolute", top: -12, right: -12 }}>
                  <LabelText tone="ink" numeric>
                    {unread() > 99 ? "99+" : String(unread())}
                  </LabelText>
                </View>
              </If>
            </View>
          }
          pressed={open()}
          onPress={() => undefined}
        />
      }
    >
      <View accessibilityLabel={t("notifications.title")} class="w-80 gap-1">
        <View class="h-8 flex-row items-center gap-2">
          <Text role="header" accessibilityLevel={3} class="min-w-0 flex-1 text-sm font-medium text-fg">
            {t("notifications.title")}
          </Text>
          <IconButton size="sm" label={t("notifications.markAllRead")} icon={<Icon name="lucide/check-check" />} disabled={unread() === 0} onPress={markAllNotificationsRead} />
          <IconButton size="sm" label={t("notifications.clear")} icon={<Icon name="lucide/trash-2" />} disabled={notifications().length === 0} onPress={clearNotifications} />
        </View>
        <If when={notifications().length > 0} else={<Text class="py-6 text-sm text-fg-muted">{t("notifications.empty")}</Text>}>
          {/* web/'s list bleeds to the popover's edges; the outline hides the last row's hairline. */}
          <Scroll class="-mx-3 mt-1 max-h-80 border-y border-border">
            <View web={{ element: "ul" }} style={{ marginBottom: -1 }}>
              <Each of={notifications().slice(0, 20)} key={(item) => item.id}>
                {(item) => (
                  <View web={{ element: "li" }} class="flex-row items-start justify-between gap-3 border-b border-border px-3 py-2">
                    <Text class={`min-w-0 flex-1 text-sm ${item().read ? "text-fg-muted" : "font-medium text-fg"}`}>{item().message}</Text>
                    <View class="shrink-0 pt-0.5">
                      <Timestamp value={item().createdAt} size="caption" />
                    </View>
                  </View>
                )}
              </Each>
            </View>
          </Scroll>
        </If>
        <View class="flex-row justify-end pt-2">
          <Button
            size="sm"
            variant="link"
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
